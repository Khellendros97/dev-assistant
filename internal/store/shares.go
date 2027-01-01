package store

import (
	"context"
	"database/sql"
	"time"
)

// Collaboration link scopes and modes. The scope says what a link covers;
// the mode says what a visitor may do inside that scope.
const (
	ShareScopeProject    = "project"
	ShareScopeCollection = "collection"

	ShareModeQA        = "qa"
	ShareModeReadonly  = "readonly"
	ShareModeReadwrite = "readwrite"
)

// ShareLink is a collaboration link row. Only the hash of the secret is
// stored, so the link can be shown exactly once, when it is created.
type ShareLink struct {
	ID           string
	Scope        string // project or collection
	ProjectID    string // empty for a collection link
	CollectionID string // empty for a project link
	Mode         string // qa, readonly or readwrite
	TokenHash    string
	TokenPrefix  string
	Note         string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	RevokedAt    *time.Time
}

const shareCols = `id, scope, project_id, collection_id, mode, token_hash, token_prefix, note, created_at, expires_at, revoked_at`

func scanShareLink(s interface{ Scan(...any) error }) (*ShareLink, error) {
	var l ShareLink
	var project, collection, revoked sql.NullString
	var created, expires string
	if err := s.Scan(&l.ID, &l.Scope, &project, &collection, &l.Mode, &l.TokenHash, &l.TokenPrefix, &l.Note, &created, &expires, &revoked); err != nil {
		return nil, wrap(err)
	}
	l.ProjectID, l.CollectionID = project.String, collection.String
	l.CreatedAt, l.ExpiresAt, l.RevokedAt = parseTime(created), parseTime(expires), nullTime(revoked)
	return &l, nil
}

// InsertShareLink creates a collaboration link.
func (c *Conn) InsertShareLink(ctx context.Context, l ShareLink) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO share_links (`+shareCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		l.ID, l.Scope, collectionArg(l.ProjectID), collectionArg(l.CollectionID), l.Mode, l.TokenHash, l.TokenPrefix, l.Note,
		fmtTime(l.CreatedAt), fmtTime(l.ExpiresAt), optTime(l.RevokedAt))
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
	return c.shareLinks(ctx, `WHERE project_id=?`, projectID)
}

// ListCollectionShareLinks returns the collaboration links of a collection,
// newest first.
func (c *Conn) ListCollectionShareLinks(ctx context.Context, collectionID string) ([]ShareLink, error) {
	return c.shareLinks(ctx, `WHERE collection_id=?`, collectionID)
}

func (c *Conn) shareLinks(ctx context.Context, where string, args ...any) ([]ShareLink, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+shareCols+` FROM share_links `+where+` ORDER BY created_at DESC, id`, args...)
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

// ShareToken is an MCP token a collaborator obtained through a read-write
// collaboration link. It stays bound to that link: once the link expires or
// is revoked, the token stops working. Only the hash is stored.
type ShareToken struct {
	ID          string
	ShareID     string
	Name        string
	TokenHash   string
	TokenPrefix string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	ExpiresAt   time.Time
	RevokedAt   *time.Time
}

const shareTokenCols = `id, share_id, name, token_hash, token_prefix, created_at, last_used_at, expires_at, revoked_at`

func scanShareToken(s interface{ Scan(...any) error }) (*ShareToken, error) {
	var t ShareToken
	var created, expires string
	var last, revoked sql.NullString
	if err := s.Scan(&t.ID, &t.ShareID, &t.Name, &t.TokenHash, &t.TokenPrefix, &created, &last, &expires, &revoked); err != nil {
		return nil, wrap(err)
	}
	t.CreatedAt, t.LastUsedAt, t.ExpiresAt, t.RevokedAt = parseTime(created), nullTime(last), parseTime(expires), nullTime(revoked)
	return &t, nil
}

// InsertShareToken stores a new collaboration token.
func (c *Conn) InsertShareToken(ctx context.Context, t ShareToken) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO share_mcp_tokens (`+shareTokenCols+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		t.ID, t.ShareID, t.Name, t.TokenHash, t.TokenPrefix, fmtTime(t.CreatedAt), optTime(t.LastUsedAt), fmtTime(t.ExpiresAt), optTime(t.RevokedAt))
	return err
}

// GetShareTokenByHash looks a collaboration token up by its SHA-256 hash.
func (c *Conn) GetShareTokenByHash(ctx context.Context, hash string) (*ShareToken, error) {
	return scanShareToken(c.e.QueryRowContext(ctx, `SELECT `+shareTokenCols+` FROM share_mcp_tokens WHERE token_hash=?`, hash))
}

// ListShareTokens returns the tokens of one link, newest first.
func (c *Conn) ListShareTokens(ctx context.Context, shareID string) ([]ShareToken, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+shareTokenCols+` FROM share_mcp_tokens WHERE share_id=? ORDER BY created_at DESC, id`, shareID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShareToken{}
	for rows.Next() {
		t, err := scanShareToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// CountActiveShareTokens counts the tokens of one link that are not revoked.
func (c *Conn) CountActiveShareTokens(ctx context.Context, shareID string) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM share_mcp_tokens WHERE share_id=? AND revoked_at IS NULL`, shareID)
}

// TouchShareToken records that a token was used.
func (c *Conn) TouchShareToken(ctx context.Context, id string, now time.Time) error {
	_, err := c.e.ExecContext(ctx, `UPDATE share_mcp_tokens SET last_used_at=? WHERE id=?`, fmtTime(now), id)
	return err
}

// RevokeShareToken revokes a token of a link that is not revoked yet.
func (c *Conn) RevokeShareToken(ctx context.Context, shareID, id string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE share_mcp_tokens SET revoked_at=? WHERE id=? AND share_id=? AND revoked_at IS NULL`, fmtTime(now), id, shareID)
	if err != nil {
		return err
	}
	return affected(res)
}

// RevokeShareTokens revokes every token of a link, used when the link itself
// is revoked.
func (c *Conn) RevokeShareTokens(ctx context.Context, shareID string, now time.Time) error {
	_, err := c.e.ExecContext(ctx, `UPDATE share_mcp_tokens SET revoked_at=? WHERE share_id=? AND revoked_at IS NULL`, fmtTime(now), shareID)
	return err
}
