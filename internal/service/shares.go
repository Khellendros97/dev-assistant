package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/store"
)

const (
	// ShareLinkTTL is how long a collaboration link stays valid.
	ShareLinkTTL = 7 * 24 * time.Hour
	// MaxActiveShareLinks bounds the live links of one project.
	MaxActiveShareLinks = 10
	// MaxShareAnswers bounds the answers accepted in one submission.
	MaxShareAnswers = 200
)

// ShareLinkDTO is the JSON shape of a collaboration link in the owner's list.
// The secret itself is never included; it is only returned when the link is
// created.
type ShareLinkDTO struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Prefix    string     `json:"prefix"`
	Note      string     `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at"`
	Active    bool       `json:"active"`
}

// ShareProject is the project identity a collaborator may see.
type ShareProject struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ShareMapItem lists one map for a collaborator.
type ShareMapItem struct {
	ID            string  `json:"id"`
	Major         int     `json:"major"`
	Title         string  `json:"title"`
	LatestVersion *string `json:"latest_version"`
	DraftRev      int     `json:"draft_rev"`
	QuestionCount int     `json:"question_count"`
	OpenQuestions int     `json:"open_questions"`
}

// ShareView is the entry payload of a collaboration link.
type ShareView struct {
	Project   ShareProject   `json:"project"`
	Maps      []ShareMapItem `json:"maps"`
	ExpiresAt time.Time      `json:"expires_at"`
}

// ShareMapDetail identifies the map a collaborator is filling in.
type ShareMapDetail struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	Major          int       `json:"major"`
	Title          string    `json:"title"`
	DraftRev       int       `json:"draft_rev"`
	DraftUpdatedAt time.Time `json:"draft_updated_at"`
	OpenQuestions  int       `json:"open_questions"`
}

// ShareMapView is the map payload of a collaboration link.
type ShareMapView struct {
	Map       ShareMapDetail     `json:"map"`
	Draft     *mindmap.Tree      `json:"draft"`
	Questions []mindmap.Question `json:"questions"`
}

// ShareAnswer is one answer a collaborator submits.
type ShareAnswer struct {
	NodeID string `json:"node_id"`
	Answer string `json:"answer"`
}

// ShareAnswersInput is the submission payload.
type ShareAnswersInput struct {
	BaseRev int           `json:"base_rev"`
	Answers []ShareAnswer `json:"answers"`
}

func shareLinkDTO(l store.ShareLink, now time.Time) ShareLinkDTO {
	return ShareLinkDTO{
		ID: l.ID, ProjectID: l.ProjectID, Prefix: l.TokenPrefix, Note: l.Note,
		CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt, RevokedAt: l.RevokedAt,
		Active: l.RevokedAt == nil && l.ExpiresAt.After(now),
	}
}

// CreateShareLink issues a collaboration link for one project. The secret is
// returned once and is only stored as a hash.
func (s *Service) CreateShareLink(ctx context.Context, projectID, note string) (*ShareLinkDTO, string, error) {
	note, err := cleanText("分享备注", note, 200, false)
	if err != nil {
		return nil, "", err
	}
	var dto ShareLinkDTO
	var secret string
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		if _, err := mustGetProject(ctx, c, projectID); err != nil {
			return err
		}
		links, err := c.ListShareLinks(ctx, projectID)
		if err != nil {
			return err
		}
		now := s.now()
		active := 0
		for _, l := range links {
			if l.RevokedAt == nil && l.ExpiresAt.After(now) {
				active++
			}
		}
		if active >= MaxActiveShareLinks {
			return apperr.BadRequest("有效分享链接已达上限 %d 个，请先吊销不再使用的链接", MaxActiveShareLinks)
		}
		secret = "sl_" + randomString(32)
		l := store.ShareLink{
			ID: store.NewID("shr"), ProjectID: projectID, TokenHash: sha256hex(secret),
			TokenPrefix: tokenPrefix(secret), Note: note,
			CreatedAt: now, ExpiresAt: now.Add(ShareLinkTTL),
		}
		if err := c.InsertShareLink(ctx, l); err != nil {
			return err
		}
		dto = shareLinkDTO(l, now)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &dto, secret, nil
}

// ListShareLinks returns the collaboration links of a project, newest first.
func (s *Service) ListShareLinks(ctx context.Context, projectID string) ([]ShareLinkDTO, error) {
	c := s.st.C()
	if _, err := mustGetProject(ctx, c, projectID); err != nil {
		return nil, err
	}
	links, err := c.ListShareLinks(ctx, projectID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]ShareLinkDTO, 0, len(links))
	for _, l := range links {
		out = append(out, shareLinkDTO(l, now))
	}
	return out, nil
}

// RevokeShareLink ends a collaboration link early.
func (s *Service) RevokeShareLink(ctx context.Context, id string) error {
	c := s.st.C()
	l, err := c.GetShareLink(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return apperr.NotFound("分享链接不存在：%s", id)
	}
	if err != nil {
		return err
	}
	if l.RevokedAt != nil {
		return apperr.BadRequest("分享链接已被吊销")
	}
	return c.RevokeShareLink(ctx, id, s.now())
}

// resolveShare validates a collaboration token and returns its link.
func (s *Service) resolveShare(ctx context.Context, c *store.Conn, token string) (*store.ShareLink, error) {
	token = strings.TrimSpace(token)
	if len(token) < 12 || len(token) > 200 {
		return nil, apperr.NotFound("分享链接不存在")
	}
	l, err := c.GetShareLinkByHash(ctx, sha256hex(token))
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("分享链接不存在")
	}
	if err != nil {
		return nil, err
	}
	if l.RevokedAt != nil {
		return nil, apperr.New(http.StatusGone, "分享链接已被吊销")
	}
	if !l.ExpiresAt.After(s.now()) {
		return nil, apperr.New(http.StatusGone, "分享链接已过期")
	}
	return l, nil
}

// shareMap loads a map that belongs to the shared project. A map of another
// project is reported as missing, so the link never reveals that it exists.
func (s *Service) shareMap(ctx context.Context, c *store.Conn, l *store.ShareLink, mapID string) (*store.Map, *mindmap.Tree, error) {
	m, err := mustGetMap(ctx, c, mapID)
	if err != nil {
		return nil, nil, err
	}
	if m.ProjectID != l.ProjectID {
		return nil, nil, apperr.NotFound("导图不存在：%s", mapID)
	}
	tree, err := parseTree(m.DraftJSON)
	if err != nil {
		return nil, nil, err
	}
	return m, tree, nil
}

// ShareOverview returns the project and its maps for a collaboration link.
func (s *Service) ShareOverview(ctx context.Context, token string) (*ShareView, error) {
	c := s.st.C()
	l, err := s.resolveShare(ctx, c, token)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, l.ProjectID)
	if err != nil {
		return nil, err
	}
	maps, err := c.ListMaps(ctx, l.ProjectID)
	if err != nil {
		return nil, err
	}
	view := &ShareView{
		Project:   ShareProject{ID: p.ID, Name: p.Name, Description: p.Description},
		Maps:      make([]ShareMapItem, 0, len(maps)),
		ExpiresAt: l.ExpiresAt,
	}
	for i := range maps {
		m := &maps[i]
		tree, err := parseTree(m.DraftJSON)
		if err != nil {
			return nil, err
		}
		latest, err := c.LatestRevision(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		item := ShareMapItem{
			ID: m.ID, Major: m.Major, Title: effectiveTitle(m.Title, p.Name), DraftRev: m.DraftRev,
			QuestionCount: len(tree.Questions()), OpenQuestions: tree.OpenQuestionCount(),
		}
		if latest != nil {
			v := VersionString(m.Major, latest.Minor)
			item.LatestVersion = &v
		}
		view.Maps = append(view.Maps, item)
	}
	return view, nil
}

// ShareMap returns one map with its questions for a collaboration link.
func (s *Service) ShareMap(ctx context.Context, token, mapID string) (*ShareMapView, error) {
	c := s.st.C()
	l, err := s.resolveShare(ctx, c, token)
	if err != nil {
		return nil, err
	}
	m, tree, err := s.shareMap(ctx, c, l, mapID)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, l.ProjectID)
	if err != nil {
		return nil, err
	}
	return &ShareMapView{
		Map: ShareMapDetail{
			ID: m.ID, ProjectID: m.ProjectID, Major: m.Major, Title: effectiveTitle(m.Title, p.Name),
			DraftRev: m.DraftRev, DraftUpdatedAt: m.DraftUpdatedAt,
			OpenQuestions: tree.OpenQuestionCount(),
		},
		Draft:     tree,
		Questions: tree.Questions(),
	}, nil
}

// SubmitShareAnswers writes collaborator answers into the draft of a map that
// belongs to the shared project. Only answers of question nodes change; the
// rest of the tree is left untouched. It returns *DraftConflict when the draft
// moved on since baseRev.
func (s *Service) SubmitShareAnswers(ctx context.Context, token, mapID string, in ShareAnswersInput) (*MapMeta, error) {
	if len(in.Answers) == 0 {
		return nil, apperr.BadRequest("没有要提交的回答")
	}
	if len(in.Answers) > MaxShareAnswers {
		return nil, apperr.BadRequest("一次最多提交 %d 条回答", MaxShareAnswers)
	}
	var meta MapMeta
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		l, err := s.resolveShare(ctx, c, token)
		if err != nil {
			return err
		}
		m, tree, err := s.shareMap(ctx, c, l, mapID)
		if err != nil {
			return err
		}
		seen := make(map[string]bool, len(in.Answers))
		for _, a := range in.Answers {
			id := strings.TrimSpace(a.NodeID)
			if id == "" {
				return apperr.BadRequest("节点 ID 不能为空")
			}
			if seen[id] {
				return apperr.BadRequest("节点重复：%s", id)
			}
			seen[id] = true
			n := tree.Find(id)
			if n == nil {
				return apperr.NotFound("节点不存在：%s", id)
			}
			if n.Type != mindmap.TypeQuestion {
				return apperr.BadRequest("只有问题节点可以填写回答（节点 %s）", id)
			}
			answer, err := cleanText("回答", a.Answer, mindmap.MaxAnswerLen, true)
			if err != nil {
				return err
			}
			n.Answer = answer
		}
		tree.Normalize()
		if err := tree.Validate(); err != nil {
			return err
		}
		data, err := marshalTree(tree)
		if err != nil {
			return err
		}
		now := s.now()
		if _, err := c.UpdateDraft(ctx, m.ID, data, in.BaseRev, nil, now); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return &DraftConflict{DraftRev: m.DraftRev}
			}
			return err
		}
		if err := c.TouchProject(ctx, m.ProjectID, now); err != nil {
			return err
		}
		m.DraftJSON, m.DraftRev, m.DraftUpdatedAt = data, m.DraftRev+1, now
		st, err := s.loadState(ctx, c, m)
		if err != nil {
			return err
		}
		meta = st.meta(m)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &meta, nil
}
