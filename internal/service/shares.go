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
	// MaxActiveShareLinks bounds the live links of one project or collection.
	MaxActiveShareLinks = 10
	// MaxShareAnswers bounds the answers accepted in one submission.
	MaxShareAnswers = 200
	// MaxShareTokens bounds the live MCP tokens of one collaboration link.
	MaxShareTokens = 5
)

// ShareLinkDTO is the JSON shape of a collaboration link in the owner's list.
// The secret itself is never included; it is only returned when the link is
// created.
type ShareLinkDTO struct {
	ID           string     `json:"id"`
	Scope        string     `json:"scope"`
	ProjectID    string     `json:"project_id,omitempty"`
	CollectionID string     `json:"collection_id,omitempty"`
	Mode         string     `json:"mode"`
	Prefix       string     `json:"prefix"`
	Note         string     `json:"note"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	RevokedAt    *time.Time `json:"revoked_at"`
	Active       bool       `json:"active"`
}

// ShareProject is the project identity a collaborator may see.
type ShareProject struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ShareCollection is the collection identity a collaborator may see.
type ShareCollection struct {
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

// ShareProjectView is one project of a link with everything a collaborator
// may see in it. Artifacts are empty for a question-only link.
type ShareProjectView struct {
	Project   ShareProject   `json:"project"`
	Maps      []ShareMapItem `json:"maps"`
	Artifacts []ArtifactDTO  `json:"artifacts"`
}

// ShareView is the entry payload of a collaboration link.
type ShareView struct {
	Scope      string             `json:"scope"`
	Mode       string             `json:"mode"`
	CanWrite   bool               `json:"can_write"`
	CanGetMCP  bool               `json:"can_get_mcp_token"`
	Collection *ShareCollection   `json:"collection,omitempty"`
	Projects   []ShareProjectView `json:"projects"`
	// Project and Maps mirror the single project of a project link.
	Project   *ShareProject  `json:"project,omitempty"`
	Maps      []ShareMapItem `json:"maps,omitempty"`
	ExpiresAt time.Time      `json:"expires_at"`
}

// ShareMapDetail identifies the map a collaborator is working on.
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
		ID: l.ID, Scope: l.Scope, ProjectID: l.ProjectID, CollectionID: l.CollectionID,
		Mode: l.Mode, Prefix: l.TokenPrefix, Note: l.Note,
		CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt, RevokedAt: l.RevokedAt,
		Active: l.RevokedAt == nil && l.ExpiresAt.After(now),
	}
}

// cleanShareMode validates a collaboration mode. Collection links never grant
// question-only access, so allowQA is false for them. An empty mode keeps the
// question-only default of project links.
func cleanShareMode(mode string, allowQA bool) (string, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" && allowQA {
		return store.ShareModeQA, nil
	}
	switch mode {
	case store.ShareModeQA:
		if !allowQA {
			return "", apperr.BadRequest("项目集协作链接不支持问答模式")
		}
	case store.ShareModeReadonly, store.ShareModeReadwrite:
	default:
		return "", apperr.BadRequest("协作模式不合法：%s", mode)
	}
	return mode, nil
}

// createShareLink stores a link for one scope after checking the live link
// limit. It returns the secret, which is only stored as a hash. The caller
// passes the connection it already holds, so the insert joins its transaction.
func (s *Service) createShareLink(ctx context.Context, c *store.Conn, l store.ShareLink, links []store.ShareLink) (string, error) {
	now := s.now()
	active := 0
	for _, old := range links {
		if old.RevokedAt == nil && old.ExpiresAt.After(now) {
			active++
		}
	}
	if active >= MaxActiveShareLinks {
		return "", apperr.BadRequest("有效分享链接已达上限 %d 个，请先吊销不再使用的链接", MaxActiveShareLinks)
	}
	secret := "sl_" + randomString(32)
	l.ID = store.NewID("shr")
	l.TokenHash, l.TokenPrefix = sha256hex(secret), tokenPrefix(secret)
	l.CreatedAt, l.ExpiresAt = now, now.Add(ShareLinkTTL)
	if err := c.InsertShareLink(ctx, l); err != nil {
		return "", err
	}
	return secret, nil
}

// CreateShareLink issues a collaboration link for one project. The secret is
// returned once and is only stored as a hash. An empty mode means
// question-only, the mode of links created before modes existed.
func (s *Service) CreateShareLink(ctx context.Context, projectID, mode, note string) (*ShareLinkDTO, string, error) {
	mode, err := cleanShareMode(mode, true)
	if err != nil {
		return nil, "", err
	}
	note, err = cleanText("分享备注", note, 200, false)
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
		l := store.ShareLink{Scope: store.ShareScopeProject, ProjectID: projectID, Mode: mode, Note: note}
		if secret, err = s.createShareLink(ctx, c, l, links); err != nil {
			return err
		}
		stored, err := c.GetShareLinkByHash(ctx, sha256hex(secret))
		if err != nil {
			return err
		}
		dto = shareLinkDTO(*stored, s.now())
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return &dto, secret, nil
}

// CreateCollectionShareLink issues a collaboration link for a whole
// collection. It covers the projects in the collection now and the ones moved
// in later; a project moved out loses access. Collection links have no
// question-only mode.
func (s *Service) CreateCollectionShareLink(ctx context.Context, collectionID, mode, note string) (*ShareLinkDTO, string, error) {
	mode, err := cleanShareMode(mode, false)
	if err != nil {
		return nil, "", err
	}
	note, err = cleanText("分享备注", note, 200, false)
	if err != nil {
		return nil, "", err
	}
	var dto ShareLinkDTO
	var secret string
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		if _, err := mustGetCollection(ctx, c, collectionID); err != nil {
			return err
		}
		links, err := c.ListCollectionShareLinks(ctx, collectionID)
		if err != nil {
			return err
		}
		l := store.ShareLink{Scope: store.ShareScopeCollection, CollectionID: collectionID, Mode: mode, Note: note}
		if secret, err = s.createShareLink(ctx, c, l, links); err != nil {
			return err
		}
		stored, err := c.GetShareLinkByHash(ctx, sha256hex(secret))
		if err != nil {
			return err
		}
		dto = shareLinkDTO(*stored, s.now())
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
	return shareLinkDTOs(links, s.now()), nil
}

// ListCollectionShareLinks returns the collaboration links of a collection,
// newest first.
func (s *Service) ListCollectionShareLinks(ctx context.Context, collectionID string) ([]ShareLinkDTO, error) {
	c := s.st.C()
	if _, err := mustGetCollection(ctx, c, collectionID); err != nil {
		return nil, err
	}
	links, err := c.ListCollectionShareLinks(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	return shareLinkDTOs(links, s.now()), nil
}

func shareLinkDTOs(links []store.ShareLink, now time.Time) []ShareLinkDTO {
	out := make([]ShareLinkDTO, 0, len(links))
	for _, l := range links {
		out = append(out, shareLinkDTO(l, now))
	}
	return out
}

// RevokeShareLink ends a collaboration link early. The MCP tokens issued
// through the link are revoked with it.
func (s *Service) RevokeShareLink(ctx context.Context, id string) error {
	return s.st.WithTx(ctx, func(c *store.Conn) error {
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
		now := s.now()
		if err := c.RevokeShareLink(ctx, id, now); err != nil {
			return err
		}
		return c.RevokeShareTokens(ctx, id, now)
	})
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

// linkCoversProject reports whether a link reaches this project. A collection
// link follows the project wherever it is moved: once it leaves the
// collection, the link no longer covers it.
func linkCoversProject(l *store.ShareLink, p *store.Project) bool {
	if l.Scope == store.ShareScopeCollection {
		return p.CollectionID != "" && p.CollectionID == l.CollectionID
	}
	return p.ID == l.ProjectID
}

// ScopeProjects returns the projects a collaboration link covers.
func (s *Service) ScopeProjects(ctx context.Context, l *store.ShareLink) ([]store.Project, error) {
	c := s.st.C()
	if l.Scope == store.ShareScopeCollection {
		return c.ListCollectionProjects(ctx, l.CollectionID)
	}
	p, err := mustGetProject(ctx, c, l.ProjectID)
	if err != nil {
		return nil, err
	}
	return []store.Project{*p}, nil
}

// ScopeProject returns a project the link covers. A project outside the link
// is reported as missing, so the link never reveals that it exists.
func (s *Service) ScopeProject(ctx context.Context, l *store.ShareLink, projectID string) (*store.Project, error) {
	p, err := mustGetProject(ctx, s.st.C(), projectID)
	if err != nil {
		return nil, err
	}
	if !linkCoversProject(l, p) {
		return nil, apperr.NotFound("项目不存在：%s", projectID)
	}
	return p, nil
}

// ScopeMap returns a map the link covers. A map outside the link is reported
// as missing.
func (s *Service) ScopeMap(ctx context.Context, l *store.ShareLink, mapID string) (*store.Map, error) {
	m, err := mustGetMap(ctx, s.st.C(), mapID)
	if err != nil {
		return nil, err
	}
	if _, err := s.ScopeProject(ctx, l, m.ProjectID); err != nil {
		return nil, apperr.NotFound("导图不存在：%s", mapID)
	}
	return m, nil
}

// ScopeArtifact returns an artifact the link covers. An artifact outside the
// link is reported as missing.
func (s *Service) ScopeArtifact(ctx context.Context, l *store.ShareLink, artifactID string) (*store.Artifact, error) {
	a, err := mustGetArtifact(ctx, s.st.C(), artifactID)
	if err != nil {
		return nil, err
	}
	if _, err := s.ScopeProject(ctx, l, a.ProjectID); err != nil {
		return nil, apperr.NotFound("产物不存在：%s", artifactID)
	}
	return a, nil
}

// shareMap loads a map of the link with its parsed draft.
func (s *Service) shareMap(ctx context.Context, c *store.Conn, l *store.ShareLink, mapID string) (*store.Map, *mindmap.Tree, error) {
	m, err := mustGetMap(ctx, c, mapID)
	if err != nil {
		return nil, nil, err
	}
	p, err := c.GetProject(ctx, m.ProjectID)
	if err != nil || !linkCoversProject(l, p) {
		return nil, nil, apperr.NotFound("导图不存在：%s", mapID)
	}
	tree, err := parseTree(m.DraftJSON)
	if err != nil {
		return nil, nil, err
	}
	return m, tree, nil
}

// ShareOverview returns everything a collaboration link may see.
func (s *Service) ShareOverview(ctx context.Context, token string) (*ShareView, error) {
	c := s.st.C()
	l, err := s.resolveShare(ctx, c, token)
	if err != nil {
		return nil, err
	}
	projects, err := s.ScopeProjects(ctx, l)
	if err != nil {
		return nil, err
	}
	view := &ShareView{
		Scope: l.Scope, Mode: l.Mode, CanWrite: l.Mode == store.ShareModeReadwrite,
		CanGetMCP: l.Mode == store.ShareModeReadwrite, ExpiresAt: l.ExpiresAt,
		Projects: make([]ShareProjectView, 0, len(projects)),
	}
	if l.Scope == store.ShareScopeCollection {
		col, err := mustGetCollection(ctx, c, l.CollectionID)
		if err != nil {
			return nil, err
		}
		view.Collection = &ShareCollection{ID: col.ID, Name: col.Name, Description: col.Description}
	}
	browse := l.Mode != store.ShareModeQA
	for i := range projects {
		p := &projects[i]
		maps, err := c.ListMaps(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		pv := ShareProjectView{
			Project:   ShareProject{ID: p.ID, Name: p.Name, Description: p.Description},
			Maps:      make([]ShareMapItem, 0, len(maps)),
			Artifacts: []ArtifactDTO{},
		}
		for j := range maps {
			m := &maps[j]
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
			pv.Maps = append(pv.Maps, item)
		}
		if browse {
			if pv.Artifacts, err = s.listArtifacts(ctx, c, p.ID); err != nil {
				return nil, err
			}
		}
		view.Projects = append(view.Projects, pv)
	}
	if l.Scope == store.ShareScopeProject && len(view.Projects) == 1 {
		view.Project, view.Maps = &view.Projects[0].Project, view.Projects[0].Maps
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
	p, err := mustGetProject(ctx, c, m.ProjectID)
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

// SubmitShareAnswers writes collaborator answers into the draft of a map the
// link covers. Only answers of question nodes change; the rest of the tree is
// left untouched. It returns *DraftConflict when the draft moved on since
// baseRev.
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
		if err := shareAnswersAllowed(l); err != nil {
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
