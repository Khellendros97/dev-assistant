package store

import (
	"context"
	"database/sql"
	"time"
)

// ShareLink is a collaboration link row. Only the hash of the secret is
// stored, so the link can be shown exactly once, when it is created.
type ShareLink struct {
	ID          string
	ProjectID   string
	TokenHash   string
	TokenPrefix string
	Note        string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	RevokedAt   *time.Time
}

const shareCols = `id, project_id, token_hash, token_prefix, note, created_at, expires_at, revoked_at`

func scanShareLink(s interface{ Scan(...any) error }) (*ShareLink, error) {
	var l ShareLink
	var created, expires string
	var revoked sql.NullString
	if err := s.Scan(&l.ID, &l.ProjectID, &l.TokenHash, &l.TokenPrefix, &l.Note, &created, &expires, &revoked); err != nil {
		return nil, wrap(err)
	}
	l.CreatedAt, l.ExpiresAt, l.RevokedAt = parseTime(created), parseTime(expires), nullTime(revoked)
	return &l, nil
}

// InsertShareLink creates a collaboration link.
func (c *Conn) InsertShareLink(ctx context.Context, l ShareLink) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO share_links (`+shareCols+`) VALUES (?,?,?,?,?,?,?,?)`,
		l.ID, l.ProjectID, l.TokenHash, l.TokenPrefix, l.Note, fmtTime(l.CreatedAt), fmtTime(l.ExpiresAt), optTime(l.RevokedAt))
	return err
}

// GetShareLink returns one collaboration link by id.
func (c *Conn) GetShareLink(ctx context.Context, id string) (*ShareLink, error) {
	return scanShareLink(c.e.QueryRowContext(ctx, `SELECT `+shareCols+` FROM share_links WHERE id=?`, id))
}

// GetShareLinkByHash returns the collaboration link with this secret hash.
func (c *Conn) GetShareLinkByHash(ctx context.Context, hash string) (*ShareLink, error) {
	return scanShareLink(c.e.QueryRowContext(ctx, `SELECT `+shareCols+` FROM share_links WHERE token_hash=?`, hash))
}

// ListShareLinks returns the collaboration links of a project, newest first.
func (c *Conn) ListShareLinks(ctx context.Context, projectID string) ([]ShareLink, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+shareCols+` FROM share_links WHERE project_id=? ORDER BY created_at DESC, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShareLink{}
	for rows.Next() {
		l, err := scanShareLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// RevokeShareLink marks a link as revoked. It returns ErrNotFound when the
// link does not exist or was already revoked.
func (c *Conn) RevokeShareLink(ctx context.Context, id string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE share_links SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}
