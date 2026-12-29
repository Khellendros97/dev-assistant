package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/store"
)

// CollectionDTO is the JSON shape of a project collection.
type CollectionDTO struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	ProjectCount int       `json:"project_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CollectionInput is the create/update payload of a collection.
type CollectionInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func collectionDTO(c store.Collection) CollectionDTO {
	return CollectionDTO{
		ID: c.ID, Name: c.Name, Description: c.Description,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func cleanCollectionInput(in CollectionInput) (CollectionInput, error) {
	name, err := cleanText("项目集名称", in.Name, 100, true)
	if err != nil {
		return CollectionInput{}, err
	}
	desc, err := cleanText("项目集描述", in.Description, 2000, false)
	if err != nil {
		return CollectionInput{}, err
	}
	return CollectionInput{Name: name, Description: desc}, nil
}

func mustGetCollection(ctx context.Context, c *store.Conn, id string) (*store.Collection, error) {
	col, err := c.GetCollection(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, apperr.NotFound("项目集不存在：%s", id)
	}
	return col, err
}

// ensureCollectionNameFree rejects a name that another collection already uses.
func ensureCollectionNameFree(ctx context.Context, c *store.Conn, name, exceptID string) error {
	col, err := c.GetCollectionByName(ctx, name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err == nil && col.ID != exceptID {
		return apperr.Conflict("项目集名称已存在：%s", name)
	}
	return nil
}

// resolveCollection turns a requested collection reference into the stored
// value: an empty reference means "no collection", anything else must exist.
func resolveCollection(ctx context.Context, c *store.Conn, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if _, err := mustGetCollection(ctx, c, ref); err != nil {
		return "", err
	}
	return ref, nil
}

// ListCollections returns every collection with its project count.
func (s *Service) ListCollections(ctx context.Context) ([]CollectionDTO, error) {
	c := s.st.C()
	cols, err := c.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CollectionDTO, 0, len(cols))
	for _, col := range cols {
		dto := collectionDTO(col)
		n, err := c.CountCollectionProjects(ctx, col.ID)
		if err != nil {
			return nil, err
		}
		dto.ProjectCount = n
		out = append(out, dto)
	}
	return out, nil
}

// CreateCollection adds a collection.
func (s *Service) CreateCollection(ctx context.Context, in CollectionInput) (*CollectionDTO, error) {
	in, err := cleanCollectionInput(in)
	if err != nil {
		return nil, err
	}
	c := s.st.C()
	if err := ensureCollectionNameFree(ctx, c, in.Name, ""); err != nil {
		return nil, err
	}
	now := s.now()
	col := store.Collection{
		ID: store.NewID("col"), Name: in.Name, Description: in.Description,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := c.InsertCollection(ctx, col); err != nil {
		return nil, err
	}
	dto := collectionDTO(col)
	return &dto, nil
}

// UpdateCollection renames a collection.
func (s *Service) UpdateCollection(ctx context.Context, id string, in CollectionInput) (*CollectionDTO, error) {
	in, err := cleanCollectionInput(in)
	if err != nil {
		return nil, err
	}
	c := s.st.C()
	col, err := mustGetCollection(ctx, c, id)
	if err != nil {
		return nil, err
	}
	if err := ensureCollectionNameFree(ctx, c, in.Name, id); err != nil {
		return nil, err
	}
	now := s.now()
	if err := c.UpdateCollection(ctx, id, in.Name, in.Description, now); err != nil {
		return nil, err
	}
	dto := collectionDTO(store.Collection{
		ID: id, Name: in.Name, Description: in.Description,
		CreatedAt: col.CreatedAt, UpdatedAt: now,
	})
	if dto.ProjectCount, err = c.CountCollectionProjects(ctx, id); err != nil {
		return nil, err
	}
	return &dto, nil
}

// DeleteCollection removes a collection. Its projects are kept and become
// ungrouped.
func (s *Service) DeleteCollection(ctx context.Context, id string) error {
	c := s.st.C()
	if _, err := mustGetCollection(ctx, c, id); err != nil {
		return err
	}
	return c.DeleteCollection(ctx, id)
}
