package store

import (
	"context"
	"time"
)

// Collection groups projects into a category.
type Collection struct {
	ID          string
	Name        string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const collectionCols = `id, name, description, created_at, updated_at`

func scanCollection(s interface{ Scan(...any) error }) (*Collection, error) {
	var c Collection
	var created, updated string
	if err := s.Scan(&c.ID, &c.Name, &c.Description, &created, &updated); err != nil {
		return nil, wrap(err)
	}
	c.CreatedAt, c.UpdatedAt = parseTime(created), parseTime(updated)
	return &c, nil
}

// InsertCollection creates a collection.
func (c *Conn) InsertCollection(ctx context.Context, col Collection) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO collections (`+collectionCols+`) VALUES (?,?,?,?,?)`,
		col.ID, col.Name, col.Description, fmtTime(col.CreatedAt), fmtTime(col.UpdatedAt))
	return err
}

// GetCollection returns one collection.
func (c *Conn) GetCollection(ctx context.Context, id string) (*Collection, error) {
	return scanCollection(c.e.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE id=?`, id))
}

// GetCollectionByName returns the collection with exactly this name.
func (c *Conn) GetCollectionByName(ctx context.Context, name string) (*Collection, error) {
	return scanCollection(c.e.QueryRowContext(ctx, `SELECT `+collectionCols+` FROM collections WHERE name=?`, name))
}

// ListCollections returns every collection, oldest first.
func (c *Conn) ListCollections(ctx context.Context) ([]Collection, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+collectionCols+` FROM collections ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		col, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *col)
	}
	return out, rows.Err()
}

// UpdateCollection renames a collection.
func (c *Conn) UpdateCollection(ctx context.Context, id, name, description string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE collections SET name=?, description=?, updated_at=? WHERE id=?`,
		name, description, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// DeleteCollection removes a collection. Its projects become ungrouped.
func (c *Conn) DeleteCollection(ctx context.Context, id string) error {
	res, err := c.e.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

// CountCollectionProjects counts the projects in a collection.
func (c *Conn) CountCollectionProjects(ctx context.Context, id string) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM projects WHERE collection_id=?`, id)
}

// ListCollectionProjects returns the projects in a collection, newest
// activity first.
func (c *Conn) ListCollectionProjects(ctx context.Context, collectionID string) ([]Project, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+projectCols+` FROM projects WHERE collection_id=? ORDER BY updated_at DESC, id`, collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// SetProjectCollection moves a project into a collection. An empty
// collectionID removes the project from its collection. It does not bump
// updated_at, because sorting a project into a collection is not project
// activity.
func (c *Conn) SetProjectCollection(ctx context.Context, projectID, collectionID string) error {
	res, err := c.e.ExecContext(ctx, `UPDATE projects SET collection_id=? WHERE id=?`, collectionArg(collectionID), projectID)
	if err != nil {
		return err
	}
	return affected(res)
}
