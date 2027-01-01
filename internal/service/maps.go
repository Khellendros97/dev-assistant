package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/store"
)

// MapDTO is the JSON shape of a map in lists.
type MapDTO struct {
	ID    string `json:"id"`
	Major int    `json:"major"`
	// Title is the effective title: the map's own title, or the project name
	// when the map has none.
	Title string `json:"title"`
	// OwnTitle is the title stored on the map; empty means it inherits.
	OwnTitle          string     `json:"own_title"`
	LatestVersion     *string    `json:"latest_version"`
	LatestMinor       *int       `json:"latest_minor"`
	LatestPublishedAt *time.Time `json:"latest_published_at"`
	DraftDirty        bool       `json:"draft_dirty"`
	OpenQuestions     int        `json:"open_questions"`
	UnackedRevisions  int        `json:"unacked_revisions"`
}

// MapDetail is the JSON shape of a map in the editor view.
type MapDetail struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Major     int    `json:"major"`
	// Title is the effective title: the map's own title, or the project name
	// when the map has none.
	Title string `json:"title"`
	// OwnTitle is the title stored on the map; empty means it inherits.
	OwnTitle string `json:"own_title"`
	// ProjectName is the project title the map falls back to.
	ProjectName           string     `json:"project_name"`
	Version               *string    `json:"version"`
	LatestMinor           *int       `json:"latest_minor"`
	LatestPublishedAt     *time.Time `json:"latest_published_at"`
	DraftRev              int        `json:"draft_rev"`
	DraftUpdatedAt        time.Time  `json:"draft_updated_at"`
	HasUnpublishedChanges bool       `json:"has_unpublished_changes"`
	OpenQuestions         int        `json:"open_questions"`
	NextVersion           string     `json:"next_version"`
}

// MapView is the full editor payload.
type MapView struct {
	Map    MapDetail     `json:"map"`
	Draft  *mindmap.Tree `json:"draft"`
	Latest *RevisionDTO  `json:"latest"`
}

// MapMeta is the lightweight polling payload and the save/restore result.
type MapMeta struct {
	DraftRev              int        `json:"draft_rev"`
	LatestMinor           *int       `json:"latest_minor"`
	LatestPublishedAt     *time.Time `json:"latest_published_at"`
	OpenQuestions         int        `json:"open_questions"`
	HasUnpublishedChanges bool       `json:"has_unpublished_changes"`
}

// CreateMapInput is the create payload.
type CreateMapInput struct {
	Title    string `json:"title"`
	RootText string `json:"root_text"`
}

// SaveDraftInput is the whole-tree save payload.
type SaveDraftInput struct {
	BaseRev int           `json:"base_rev"`
	Title   *string       `json:"title"`
	Tree    *mindmap.Tree `json:"tree"`
}

// Preview is the publish dialog payload.
type Preview struct {
	NextVersion   string             `json:"next_version"`
	HasChanges    bool               `json:"has_changes"`
	ChangelogMD   string             `json:"changelog_md"`
	Changes       []mindmap.Change   `json:"changes"`
	Summary       mindmap.Summary    `json:"summary"`
	OpenQuestions []mindmap.Question `json:"open_questions"`
}

// PublishResult is returned by Publish.
type PublishResult struct {
	Revision      RevisionDTO `json:"revision"`
	OpenQuestions int         `json:"open_questions"`
}

// RevisionDetail is a published version with its snapshot.
type RevisionDetail struct {
	Revision RevisionDTO   `json:"revision"`
	Snapshot *mindmap.Tree `json:"snapshot"`
}

// DiffResult compares two versions of a map.
type DiffResult struct {
	Changes     []mindmap.Change `json:"changes"`
	Summary     mindmap.Summary  `json:"summary"`
	ChangelogMD string           `json:"changelog_md"`
}

// MapChanges lists published versions of one map for the agent.
type MapChanges struct {
	MapID         string        `json:"map_id"`
	Title         string        `json:"title"`
	FromVersion   *string       `json:"from_version"`
	ToVersion     *string       `json:"to_version"`
	LatestVersion *string       `json:"latest_version"`
	HasNewer      bool          `json:"has_newer"`
	Revisions     []RevisionDTO `json:"revisions"`
}

// mapState holds the derived state of a map.
type mapState struct {
	latest      *store.Revision
	draft       *mindmap.Tree
	snapshot    *mindmap.Tree
	open        int
	dirty       bool
	unpublished bool
}

func (s *Service) loadState(ctx context.Context, c *store.Conn, m *store.Map) (*mapState, error) {
	st := &mapState{}
	var err error
	if st.latest, err = c.LatestRevision(ctx, m.ID); err != nil {
		return nil, err
	}
	if st.draft, err = parseTree(m.DraftJSON); err != nil {
		return nil, err
	}
	st.open = st.draft.OpenQuestionCount()
	if st.latest == nil {
		st.unpublished = true
		return st, nil
	}
	if st.snapshot, err = parseTree(st.latest.SnapshotJSON); err != nil {
		return nil, err
	}
	st.dirty = !mindmap.Equal(st.draft, st.snapshot)
	st.unpublished = st.dirty
	return st, nil
}

func (st *mapState) version(major int) *string {
	if st.latest == nil {
		return nil
	}
	v := VersionString(major, st.latest.Minor)
	return &v
}

func (st *mapState) nextVersion(major int) string {
	minor := 0
	if st.latest != nil {
		minor = st.latest.Minor + 1
	}
	return VersionString(major, minor)
}

func (st *mapState) meta(m *store.Map) MapMeta {
	meta := MapMeta{DraftRev: m.DraftRev, OpenQuestions: st.open, HasUnpublishedChanges: st.unpublished}
	if st.latest != nil {
		minor := st.latest.Minor
		published := st.latest.PublishedAt
		meta.LatestMinor, meta.LatestPublishedAt = &minor, &published
	}
	return meta
}

func mapDTO(m *store.Map, st *mapState, projectName string) MapDTO {
	dto := MapDTO{
		ID: m.ID, Major: m.Major, Title: effectiveTitle(m.Title, projectName), OwnTitle: m.Title,
		LatestVersion: st.version(m.Major),
		DraftDirty:    st.dirty, OpenQuestions: st.open,
	}
	if st.latest != nil {
		minor := st.latest.Minor
		published := st.latest.PublishedAt
		dto.LatestMinor, dto.LatestPublishedAt = &minor, &published
		if st.latest.AckedAt == nil {
			dto.UnackedRevisions = 1
		}
	}
	return dto
}

func (s *Service) listMaps(ctx context.Context, c *store.Conn, projectID string) ([]MapDTO, error) {
	p, err := mustGetProject(ctx, c, projectID)
	if err != nil {
		return nil, err
	}
	maps, err := c.ListMaps(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]MapDTO, 0, len(maps))
	for i := range maps {
		st, err := s.loadState(ctx, c, &maps[i])
		if err != nil {
			return nil, err
		}
		out = append(out, mapDTO(&maps[i], st, p.Name))
	}
	return out, nil
}

// DeleteMap removes a map together with its published versions. It is used by
// the owner and by a read-write collaboration link that covers the map.
func (s *Service) DeleteMap(ctx context.Context, id string) error {
	return s.st.WithTx(ctx, func(c *store.Conn) error {
		m, err := mustGetMap(ctx, c, id)
		if err != nil {
			return err
		}
		if err := c.DeleteMap(ctx, id); err != nil {
			return err
		}
		return c.TouchProject(ctx, m.ProjectID, s.now())
	})
}

// ListMaps returns the maps of a project.
func (s *Service) ListMaps(ctx context.Context, projectID string) ([]MapDTO, error) {
	c := s.st.C()
	if err := s.requireProject(ctx, projectID); err != nil {
		return nil, err
	}
	return s.listMaps(ctx, c, projectID)
}

// CreateMap adds a map with a single root topic. An empty title makes the map
// inherit the project title.
func (s *Service) CreateMap(ctx context.Context, projectID string, in CreateMapInput) (*MapDTO, error) {
	title, err := cleanText("导图标题", in.Title, 200, false)
	if err != nil {
		return nil, err
	}
	var m store.Map
	var tree *mindmap.Tree
	var projectName string
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		p, err := mustGetProject(ctx, c, projectID)
		if err != nil {
			return err
		}
		projectName = p.Name
		rootText := effectiveTitle(title, p.Name)
		if strings.TrimSpace(in.RootText) != "" {
			if rootText, err = cleanText("根节点文本", in.RootText, mindmap.MaxTextLen, true); err != nil {
				return err
			}
		}
		tree = mindmap.NewTree(rootText)
		data, err := marshalTree(tree)
		if err != nil {
			return err
		}
		major, err := c.NextMajor(ctx, projectID)
		if err != nil {
			return err
		}
		now := s.now()
		m = store.Map{
			ID: store.NewID("map"), ProjectID: projectID, Major: major, Title: title,
			DraftJSON: data, DraftRev: 1, DraftUpdatedAt: now, CreatedAt: now,
		}
		if err := c.InsertMap(ctx, m); err != nil {
			return err
		}
		return c.TouchProject(ctx, projectID, now)
	})
	if err != nil {
		return nil, err
	}
	dto := mapDTO(&m, &mapState{draft: tree, unpublished: true}, projectName)
	return &dto, nil
}

// GetMap returns the editor payload of a map.
func (s *Service) GetMap(ctx context.Context, id string) (*MapView, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, m.ProjectID)
	if err != nil {
		return nil, err
	}
	st, err := s.loadState(ctx, c, m)
	if err != nil {
		return nil, err
	}
	view := &MapView{
		Map: MapDetail{
			ID: m.ID, ProjectID: m.ProjectID, Major: m.Major,
			Title: effectiveTitle(m.Title, p.Name), OwnTitle: m.Title, ProjectName: p.Name,
			Version: st.version(m.Major), DraftRev: m.DraftRev, DraftUpdatedAt: m.DraftUpdatedAt,
			HasUnpublishedChanges: st.unpublished, OpenQuestions: st.open,
			NextVersion: st.nextVersion(m.Major),
		},
		Draft: st.draft,
	}
	if st.latest != nil {
		minor := st.latest.Minor
		published := st.latest.PublishedAt
		view.Map.LatestMinor, view.Map.LatestPublishedAt = &minor, &published
		latest := revisionDTO(m.Major, *st.latest, false)
		view.Latest = &latest
	}
	return view, nil
}

// GetMapMeta returns the lightweight state used for polling.
func (s *Service) GetMapMeta(ctx context.Context, id string) (*MapMeta, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	st, err := s.loadState(ctx, c, m)
	if err != nil {
		return nil, err
	}
	meta := st.meta(m)
	return &meta, nil
}

// SaveDraft replaces the whole draft tree. It returns *DraftConflict when the
// draft changed since baseRev.
func (s *Service) SaveDraft(ctx context.Context, id string, in SaveDraftInput) (*MapMeta, error) {
	if in.Tree == nil || in.Tree.Root == nil {
		return nil, apperr.BadRequest("导图内容为空")
	}
	in.Tree.Normalize()
	if err := in.Tree.Validate(); err != nil {
		return nil, err
	}
	data, err := marshalTree(in.Tree)
	if err != nil {
		return nil, err
	}
	var title *string
	if in.Title != nil {
		t, err := cleanText("导图标题", *in.Title, 200, false)
		if err != nil {
			return nil, err
		}
		title = &t
	}
	var meta MapMeta
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		m, err := mustGetMap(ctx, c, id)
		if err != nil {
			return err
		}
		now := s.now()
		_, err = c.UpdateDraft(ctx, id, data, in.BaseRev, title, now)
		if errors.Is(err, store.ErrConflict) {
			return &DraftConflict{DraftRev: m.DraftRev}
		}
		if err != nil {
			return err
		}
		if err := c.TouchProject(ctx, m.ProjectID, now); err != nil {
			return err
		}
		m.DraftJSON, m.DraftRev, m.DraftUpdatedAt = data, m.DraftRev+1, now
		if title != nil {
			m.Title = *title
		}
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

// mutateDraft applies fn to the draft tree inside a transaction and returns the
// new draft revision.
func (s *Service) mutateDraft(ctx context.Context, mapID string, fn func(t *mindmap.Tree) error) (int, error) {
	var rev int
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		m, err := mustGetMap(ctx, c, mapID)
		if err != nil {
			return err
		}
		tree, err := parseTree(m.DraftJSON)
		if err != nil {
			return err
		}
		if err := fn(tree); err != nil {
			return err
		}
		data, err := marshalTree(tree)
		if err != nil {
			return err
		}
		now := s.now()
		if rev, err = c.SetDraft(ctx, mapID, data, now); err != nil {
			return err
		}
		return c.TouchProject(ctx, m.ProjectID, now)
	})
	return rev, err
}

// AddNodes appends nodes under parentID and returns the created node IDs and
// the new draft revision.
func (s *Service) AddNodes(ctx context.Context, mapID, parentID string, specs []mindmap.NodeSpec) ([]string, int, error) {
	var ids []string
	rev, err := s.mutateDraft(ctx, mapID, func(t *mindmap.Tree) error {
		var err error
		ids, err = t.Add(parentID, specs)
		return err
	})
	return ids, rev, err
}

// UpdateNode applies a partial update and returns the updated node.
func (s *Service) UpdateNode(ctx context.Context, mapID, nodeID string, patch mindmap.NodePatch) (*mindmap.Node, int, error) {
	var node *mindmap.Node
	rev, err := s.mutateDraft(ctx, mapID, func(t *mindmap.Tree) error {
		var err error
		node, err = t.Update(nodeID, patch)
		return err
	})
	return node, rev, err
}

// MoveNode reparents a node.
func (s *Service) MoveNode(ctx context.Context, mapID, nodeID, newParentID string, index *int) (int, error) {
	return s.mutateDraft(ctx, mapID, func(t *mindmap.Tree) error {
		return t.Move(nodeID, newParentID, index)
	})
}

// RemoveNode deletes a node and its subtree.
func (s *Service) RemoveNode(ctx context.Context, mapID, nodeID string) (int, error) {
	return s.mutateDraft(ctx, mapID, func(t *mindmap.Tree) error {
		return t.Remove(nodeID)
	})
}

// PreviewChangelog renders the release that publishing the current draft would
// produce, without creating a version.
func (s *Service) PreviewChangelog(ctx context.Context, id string) (*Preview, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, m.ProjectID)
	if err != nil {
		return nil, err
	}
	st, err := s.loadState(ctx, c, m)
	if err != nil {
		return nil, err
	}
	diff := mindmap.DiffTrees(st.snapshot, st.draft)
	next := st.nextVersion(m.Major)
	from := ""
	if st.latest != nil {
		from = VersionString(m.Major, st.latest.Minor)
	}
	md := mindmap.RenderChangelog(mindmap.ChangelogMeta{
		Title: effectiveTitle(m.Title, p.Name), FromVersion: from, ToVersion: next,
		PublishedBy: "user", PublishedAt: s.now(),
	}, diff, st.draft)
	return &Preview{
		NextVersion: next, HasChanges: st.unpublished, ChangelogMD: md,
		Changes: diff.Changes, Summary: diff.Summary, OpenQuestions: diff.OpenQuestions,
	}, nil
}

// Publish creates a new version from the current draft.
func (s *Service) Publish(ctx context.Context, id, note, by string) (*PublishResult, error) {
	note, err := cleanText("发布备注", note, 2000, false)
	if err != nil {
		return nil, err
	}
	if by != "user" && by != "agent" {
		return nil, apperr.BadRequest("发布者不合法")
	}
	var out PublishResult
	err = s.st.WithTx(ctx, func(c *store.Conn) error {
		m, err := mustGetMap(ctx, c, id)
		if err != nil {
			return err
		}
		p, err := mustGetProject(ctx, c, m.ProjectID)
		if err != nil {
			return err
		}
		st, err := s.loadState(ctx, c, m)
		if err != nil {
			return err
		}
		diff := mindmap.DiffTrees(st.snapshot, st.draft)
		if st.latest != nil && len(diff.Changes) == 0 {
			return apperr.BadRequest("草稿与最近一次发布没有差异")
		}
		minor := 0
		from := ""
		if st.latest != nil {
			minor = st.latest.Minor + 1
			from = VersionString(m.Major, st.latest.Minor)
		}
		snapshot, err := marshalTree(st.draft)
		if err != nil {
			return err
		}
		changes, err := json.Marshal(diff)
		if err != nil {
			return apperr.Internal(err)
		}
		now := s.now()
		to := VersionString(m.Major, minor)
		md := mindmap.RenderChangelog(mindmap.ChangelogMeta{
			Title: effectiveTitle(m.Title, p.Name), FromVersion: from, ToVersion: to,
			PublishedBy: by, PublishedAt: now, Note: note,
		}, diff, st.draft)
		rev := store.Revision{
			ID: store.NewID("rev"), MapID: id, Minor: minor, SnapshotJSON: snapshot,
			ChangesJSON: string(changes), ChangelogMD: md, Note: note,
			PublishedBy: by, PublishedAt: now,
		}
		if err := c.InsertRevision(ctx, rev); err != nil {
			return err
		}
		if err := c.TouchProject(ctx, m.ProjectID, now); err != nil {
			return err
		}
		out = PublishResult{Revision: revisionDTO(m.Major, rev, true), OpenQuestions: diff.Summary.OpenQuestions}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListRevisions returns the published versions, newest first.
func (s *Service) ListRevisions(ctx context.Context, id string) ([]RevisionDTO, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	revs, err := c.ListRevisions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]RevisionDTO, 0, len(revs))
	for _, r := range revs {
		out = append(out, revisionDTO(m.Major, r, false))
	}
	return out, nil
}

func (s *Service) getRevision(ctx context.Context, c *store.Conn, m *store.Map, minor int) (*store.Revision, error) {
	r, err := c.GetRevision(ctx, m.ID, minor)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("版本不存在：v%d.%d", m.Major, minor)
	}
	return r, err
}

// GetRevision returns one published version with its snapshot.
func (s *Service) GetRevision(ctx context.Context, id string, minor int) (*RevisionDetail, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	r, err := s.getRevision(ctx, c, m, minor)
	if err != nil {
		return nil, err
	}
	snapshot, err := parseTree(r.SnapshotJSON)
	if err != nil {
		return nil, err
	}
	return &RevisionDetail{Revision: revisionDTO(m.Major, *r, true), Snapshot: snapshot}, nil
}

// Restore writes a published snapshot back to the draft.
func (s *Service) Restore(ctx context.Context, id string, minor int) (*MapMeta, error) {
	var meta MapMeta
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		m, err := mustGetMap(ctx, c, id)
		if err != nil {
			return err
		}
		r, err := s.getRevision(ctx, c, m, minor)
		if err != nil {
			return err
		}
		now := s.now()
		if _, err := c.SetDraft(ctx, id, r.SnapshotJSON, now); err != nil {
			return err
		}
		if err := c.TouchProject(ctx, m.ProjectID, now); err != nil {
			return err
		}
		m.DraftJSON, m.DraftRev, m.DraftUpdatedAt = r.SnapshotJSON, m.DraftRev+1, now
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

// Diff compares two versions. The to argument is a minor number or "draft".
func (s *Service) Diff(ctx context.Context, id string, from int, to string) (*DiffResult, error) {
	if from < 0 {
		return nil, apperr.BadRequest("版本号不合法：%d", from)
	}
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, m.ProjectID)
	if err != nil {
		return nil, err
	}
	fromRev, err := s.getRevision(ctx, c, m, from)
	if err != nil {
		return nil, err
	}
	oldTree, err := parseTree(fromRev.SnapshotJSON)
	if err != nil {
		return nil, err
	}
	var newTree *mindmap.Tree
	meta := mindmap.ChangelogMeta{
		Title: effectiveTitle(m.Title, p.Name), FromVersion: VersionString(m.Major, from),
	}
	if strings.EqualFold(strings.TrimSpace(to), "draft") {
		if newTree, err = parseTree(m.DraftJSON); err != nil {
			return nil, err
		}
		latest, err := c.LatestRevision(ctx, id)
		if err != nil {
			return nil, err
		}
		next := 0
		if latest != nil {
			next = latest.Minor + 1
		}
		meta.ToVersion = VersionString(m.Major, next) + "（草稿）"
		meta.PublishedBy, meta.PublishedAt = "user", s.now()
	} else {
		toMinor, err := strconv.Atoi(strings.TrimSpace(to))
		if err != nil || toMinor < 0 {
			return nil, apperr.BadRequest("目标版本不合法：%q", to)
		}
		if toMinor < from {
			return nil, apperr.BadRequest("目标版本不能早于起始版本")
		}
		toRev, err := s.getRevision(ctx, c, m, toMinor)
		if err != nil {
			return nil, err
		}
		if newTree, err = parseTree(toRev.SnapshotJSON); err != nil {
			return nil, err
		}
		meta.ToVersion = VersionString(m.Major, toMinor)
		meta.PublishedBy, meta.PublishedAt = toRev.PublishedBy, toRev.PublishedAt
		meta.Note = toRev.Note
	}
	diff := mindmap.DiffTrees(oldTree, newTree)
	return &DiffResult{
		Changes: diff.Changes, Summary: diff.Summary,
		ChangelogMD: mindmap.RenderChangelog(meta, diff, newTree),
	}, nil
}

// mapChanges collects the revisions of one map. since, when given, selects
// every revision after that version; otherwise only the latest one is returned.
func mapChanges(m *store.Map, latest *store.Revision, revs []store.Revision, since *Version, title string) MapChanges {
	out := MapChanges{MapID: m.ID, Title: title, Revisions: make([]RevisionDTO, 0, len(revs))}
	if latest != nil {
		v := VersionString(m.Major, latest.Minor)
		out.LatestVersion = &v
	}
	for _, r := range revs {
		out.Revisions = append(out.Revisions, revisionDTO(m.Major, r, true))
	}
	if since != nil {
		from := VersionString(m.Major, since.Minor)
		out.FromVersion = &from
	} else if len(revs) > 0 && revs[0].Minor > 0 {
		from := VersionString(m.Major, revs[0].Minor-1)
		out.FromVersion = &from
	}
	if len(revs) > 0 {
		to := VersionString(m.Major, revs[len(revs)-1].Minor)
		out.ToVersion = &to
	} else {
		out.ToVersion = out.FromVersion
	}
	return out
}

// GetChanges returns published versions without changing the read state.
func (s *Service) GetChanges(ctx context.Context, id string, since *Version) (*MapChanges, error) {
	c := s.st.C()
	m, err := mustGetMap(ctx, c, id)
	if err != nil {
		return nil, err
	}
	p, err := mustGetProject(ctx, c, m.ProjectID)
	if err != nil {
		return nil, err
	}
	latest, err := c.LatestRevision(ctx, id)
	if err != nil {
		return nil, err
	}
	revs, err := s.changesRevisions(ctx, c, id, latest, since)
	if err != nil {
		return nil, err
	}
	out := mapChanges(m, latest, revs, since, effectiveTitle(m.Title, p.Name))
	return &out, nil
}

func (s *Service) changesRevisions(ctx context.Context, c *store.Conn, mapID string, latest *store.Revision, since *Version) ([]store.Revision, error) {
	if latest == nil {
		return nil, nil
	}
	if since != nil {
		return c.RevisionsAfter(ctx, mapID, since.Minor)
	}
	return []store.Revision{*latest}, nil
}

// AgentChanges returns the published versions the agent has not read yet and
// marks them as read. With mapID empty every published map of the project is
// included.
func (s *Service) AgentChanges(ctx context.Context, projectID, mapID string, since *Version) ([]MapChanges, error) {
	out := []MapChanges{}
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		p, err := mustGetProject(ctx, c, projectID)
		if err != nil {
			return err
		}
		var maps []store.Map
		if mapID != "" {
			m, err := mustGetMap(ctx, c, mapID)
			if err != nil {
				return err
			}
			if m.ProjectID != projectID {
				return apperr.BadRequest("导图不属于该项目：%s", mapID)
			}
			maps = []store.Map{*m}
		} else {
			var err error
			if maps, err = c.ListMaps(ctx, projectID); err != nil {
				return err
			}
		}
		now := s.now()
		for i := range maps {
			m := &maps[i]
			latest, err := c.LatestRevision(ctx, m.ID)
			if err != nil {
				return err
			}
			if latest == nil {
				continue
			}
			revs, err := s.changesRevisions(ctx, c, m.ID, latest, since)
			if err != nil {
				return err
			}
			out = append(out, mapChanges(m, latest, revs, since, effectiveTitle(m.Title, p.Name)))
			if len(revs) > 0 {
				if err := c.AckRevisions(ctx, m.ID, revs[0].Minor-1, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
