package service

import (
	"context"
	"time"

	"dev-assistant/internal/store"
)

// ProjectDTO is the JSON shape of a project.
type ProjectDTO struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	CollectionID     string    `json:"collection_id"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	MapCount         int       `json:"map_count"`
	OpenQuestions    int       `json:"open_questions"`
	UnackedRevisions int       `json:"unacked_revisions"`
	ArtifactCount    int       `json:"artifact_count"`
}

// ProjectInput is the create/update payload.
type ProjectInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// CollectionID is optional. On update, a nil value keeps the current
	// collection, an empty string removes the project from its collection and
	// any other value must be the id of an existing collection.
	CollectionID *string `json:"collection_id"`
}

// ProjectDetail is a project with its maps and artifacts.
type ProjectDetail struct {
	Project   ProjectDTO    `json:"project"`
	Maps      []MapDTO      `json:"maps"`
	Artifacts []ArtifactDTO `json:"artifacts"`
}

func projectDTO(p store.Project) ProjectDTO {
	return ProjectDTO{
		ID: p.ID, Name: p.Name, Description: p.Description, CollectionID: p.CollectionID,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// projectStats fills the counters of a project DTO.
func (s *Service) projectStats(ctx context.Context, c *store.Conn, dto *ProjectDTO, projectID string) error {
	maps, err := c.ListMaps(ctx, projectID)
	if err != nil {
		return err
	}
	for _, m := range maps {
		st, err := s.loadState(ctx, c, &m)
		if err != nil {
			return err
		}
		dto.OpenQuestions += st.open
		if st.latest != nil && st.latest.AckedAt == nil {
			dto.UnackedRevisions++
		}
	}
	dto.MapCount = len(maps)
	n, err := c.CountArtifacts(ctx, projectID)
	if err != nil {
		return err
	}
	dto.ArtifactCount = n
	return nil
}

// ListProjects returns every project, most recently active first.
func (s *Service) ListProjects(ctx context.Context) ([]ProjectDTO, error) {
	c := s.st.C()
	projects, err := c.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectDTO, 0, len(projects))
	for _, p := range projects {
		dto := projectDTO(p)
		if err := s.projectStats(ctx, c, &dto, p.ID); err != nil {
			return nil, err
		}
		out = append(out, dto)
	}
	return out, nil
}

func cleanProjectInput(in ProjectInput) (ProjectInput, error) {
	name, err := cleanText("项目名称", in.Name, 100, true)
	if err != nil {
		return ProjectInput{}, err
	}
	desc, err := cleanText("项目描述", in.Description, 2000, false)
	if err != nil {
		return ProjectInput{}, err
	}
	return ProjectInput{Name: name, Description: desc, CollectionID: in.CollectionID}, nil
}

// CreateProject adds a project.
func (s *Service) CreateProject(ctx context.Context, in ProjectInput) (*ProjectDTO, error) {
	in, err := cleanProjectInput(in)
	if err != nil {
		return nil, err
	}
	c := s.st.C()
	collectionID := ""
	if in.CollectionID != nil {
		if collectionID, err = resolveCollection(ctx, c, *in.CollectionID); err != nil {
			return nil, err
		}
	}
	now := s.now()
	p := store.Project{
		ID: store.NewID("prj"), Name: in.Name, Description: in.Description,
		CollectionID: collectionID, CreatedAt: now, UpdatedAt: now,
	}
	if err := c.InsertProject(ctx, p); err != nil {
		return nil, err
	}
	dto := projectDTO(p)
	return &dto, nil
}

// GetProject returns a project with its maps and artifacts.
func (s *Service) GetProject(ctx context.Context, id string) (*ProjectDetail, error) {
	c := s.st.C()
	p, err := mustGetProject(ctx, c, id)
	if err != nil {
		return nil, err
	}
	dto := projectDTO(*p)
	if err := s.projectStats(ctx, c, &dto, id); err != nil {
		return nil, err
	}
	maps, err := s.listMaps(ctx, c, id)
	if err != nil {
		return nil, err
	}
	arts, err := s.listArtifacts(ctx, c, id)
	if err != nil {
		return nil, err
	}
	return &ProjectDetail{Project: dto, Maps: maps, Artifacts: arts}, nil
}

// UpdateProject renames a project and optionally moves it into a collection.
func (s *Service) UpdateProject(ctx context.Context, id string, in ProjectInput) (*ProjectDTO, error) {
	in, err := cleanProjectInput(in)
	if err != nil {
		return nil, err
	}
	c := s.st.C()
	p, err := mustGetProject(ctx, c, id)
	if err != nil {
		return nil, err
	}
	collectionID := p.CollectionID
	if in.CollectionID != nil {
		if collectionID, err = resolveCollection(ctx, c, *in.CollectionID); err != nil {
			return nil, err
		}
	}
	now := s.now()
	switch {
	case in.Name != p.Name || in.Description != p.Description:
		if err := c.UpdateProject(ctx, id, in.Name, in.Description, collectionID, now); err != nil {
			return nil, err
		}
		p.Name, p.Description, p.UpdatedAt = in.Name, in.Description, now
	case collectionID != p.CollectionID:
		// Sorting a project into a collection is not project activity, so the
		// project keeps its place in the recent-activity order.
		if err := c.SetProjectCollection(ctx, id, collectionID); err != nil {
			return nil, err
		}
	}
	p.CollectionID = collectionID
	dto := projectDTO(*p)
	if err := s.projectStats(ctx, c, &dto, id); err != nil {
		return nil, err
	}
	return &dto, nil
}

// DeleteProject removes a project together with its maps and artifact files.
func (s *Service) DeleteProject(ctx context.Context, id string) error {
	var artifactIDs, zips []string
	err := s.st.WithTx(ctx, func(c *store.Conn) error {
		if _, err := mustGetProject(ctx, c, id); err != nil {
			return err
		}
		var err error
		if artifactIDs, err = c.ArtifactIDsOfProject(ctx, id); err != nil {
			return err
		}
		for _, aid := range artifactIDs {
			paths, err := c.ArtifactZipPaths(ctx, aid)
			if err != nil {
				return err
			}
			zips = append(zips, paths...)
		}
		return c.DeleteProject(ctx, id)
	})
	if err != nil {
		return err
	}
	if s.arts != nil {
		for _, path := range zips {
			s.arts.RemoveZip(path)
		}
		for _, aid := range artifactIDs {
			s.arts.RemoveArtifact(aid)
		}
	}
	return nil
}

// requireProject reports a 404 when the project does not exist.
func (s *Service) requireProject(ctx context.Context, id string) error {
	_, err := mustGetProject(ctx, s.st.C(), id)
	return err
}
