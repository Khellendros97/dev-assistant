package service

import (
	"context"
	"time"
)

// InboxQuestion is an unanswered question of a published version.
type InboxQuestion struct {
	ProjectID   string   `json:"project_id"`
	ProjectName string   `json:"project_name"`
	MapID       string   `json:"map_id"`
	MapTitle    string   `json:"map_title"`
	MapVersion  string   `json:"map_version"`
	NodeID      string   `json:"node_id"`
	Path        []string `json:"path"`
	Text        string   `json:"text"`
	Options     []string `json:"options"`
}

// InboxRevision is a published version the agent has not read yet.
type InboxRevision struct {
	ProjectID   string    `json:"project_id"`
	ProjectName string    `json:"project_name"`
	MapID       string    `json:"map_id"`
	MapTitle    string    `json:"map_title"`
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"published_at"`
	PublishedBy string    `json:"published_by"`
	Note        string    `json:"note"`
}

// Inbox lists what needs attention across all projects.
type Inbox struct {
	OpenQuestions    []InboxQuestion `json:"open_questions"`
	UnackedRevisions []InboxRevision `json:"unacked_revisions"`
}

// Inbox returns the unanswered questions of the latest published versions and
// the versions the agent has not read yet.
func (s *Service) Inbox(ctx context.Context) (*Inbox, error) {
	c := s.st.C()
	projects, err := c.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := &Inbox{OpenQuestions: []InboxQuestion{}, UnackedRevisions: []InboxRevision{}}
	for _, p := range projects {
		maps, err := c.ListMaps(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		for i := range maps {
			m := &maps[i]
			latest, err := c.LatestRevision(ctx, m.ID)
			if err != nil {
				return nil, err
			}
			if latest == nil {
				continue
			}
			version := VersionString(m.Major, latest.Minor)
			if latest.AckedAt == nil {
				out.UnackedRevisions = append(out.UnackedRevisions, InboxRevision{
					ProjectID: p.ID, ProjectName: p.Name, MapID: m.ID, MapTitle: effectiveTitle(m.Title, p.Name),
					Version: version, PublishedAt: latest.PublishedAt,
					PublishedBy: latest.PublishedBy, Note: latest.Note,
				})
			}
			snapshot, err := parseTree(latest.SnapshotJSON)
			if err != nil {
				return nil, err
			}
			for _, q := range snapshot.OpenQuestions() {
				out.OpenQuestions = append(out.OpenQuestions, InboxQuestion{
					ProjectID: p.ID, ProjectName: p.Name, MapID: m.ID, MapTitle: effectiveTitle(m.Title, p.Name),
					MapVersion: version, NodeID: q.NodeID, Path: q.Path, Text: q.Text, Options: q.Options,
				})
			}
		}
	}
	return out, nil
}
