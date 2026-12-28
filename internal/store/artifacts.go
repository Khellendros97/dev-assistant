package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Artifact is a published product such as an architecture diagram.
type Artifact struct {
	ID          string
	ProjectID   string
	Kind        string
	Name        string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const artifactCols = `id, project_id, kind, name, description, created_at, updated_at`

func scanArtifact(s interface{ Scan(...any) error }) (*Artifact, error) {
	var a Artifact
	var c, u string
	if err := s.Scan(&a.ID, &a.ProjectID, &a.Kind, &a.Name, &a.Description, &c, &u); err != nil {
		return nil, wrap(err)
	}
	a.CreatedAt, a.UpdatedAt = parseTime(c), parseTime(u)
	return &a, nil
}

// InsertArtifact creates an artifact.
func (c *Conn) InsertArtifact(ctx context.Context, a Artifact) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO artifacts (`+artifactCols+`) VALUES (?,?,?,?,?,?,?)`,
		a.ID, a.ProjectID, a.Kind, a.Name, a.Description, fmtTime(a.CreatedAt), fmtTime(a.UpdatedAt))
	return err
}

// GetArtifact returns one artifact.
func (c *Conn) GetArtifact(ctx context.Context, id string) (*Artifact, error) {
	return scanArtifact(c.e.QueryRowContext(ctx, `SELECT `+artifactCols+` FROM artifacts WHERE id=?`, id))
}

// FindArtifact looks an artifact up by project, kind and name.
func (c *Conn) FindArtifact(ctx context.Context, projectID, kind, name string) (*Artifact, error) {
	return scanArtifact(c.e.QueryRowContext(ctx,
		`SELECT `+artifactCols+` FROM artifacts WHERE project_id=? AND kind=? AND name=?`, projectID, kind, name))
}

// ListArtifacts returns the artifacts of a project, most recently updated first.
func (c *Conn) ListArtifacts(ctx context.Context, projectID string) ([]Artifact, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+artifactCols+` FROM artifacts WHERE project_id=? ORDER BY updated_at DESC, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Artifact{}
	for rows.Next() {
		a, err := scanArtifact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// UpdateArtifact changes the name and description of an artifact.
func (c *Conn) UpdateArtifact(ctx context.Context, id, name, description string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE artifacts SET name=?, description=?, updated_at=? WHERE id=?`,
		name, description, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// TouchArtifact bumps updated_at.
func (c *Conn) TouchArtifact(ctx context.Context, id string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE artifacts SET updated_at=? WHERE id=?`, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// DeleteArtifact removes an artifact and its versions.
func (c *Conn) DeleteArtifact(ctx context.Context, id string) error {
	res, err := c.e.ExecContext(ctx, `DELETE FROM artifacts WHERE id=?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

// ArtifactIDsOfProject lists the artifact IDs of a project.
func (c *Conn) ArtifactIDsOfProject(ctx context.Context, projectID string) ([]string, error) {
	return c.ids(ctx, `SELECT id FROM artifacts WHERE project_id=?`, projectID)
}

// ArtifactVersion is one uploaded package of an artifact.
type ArtifactVersion struct {
	ID           string
	ArtifactID   string
	Version      int
	Note         string
	Entry        string
	ZipPath      string
	ZipSize      int64
	FileCount    int
	ManifestJSON string
	PublishedBy  string
	PublishedAt  time.Time
}

const versionCols = `id, artifact_id, version, note, entry, zip_path, zip_size, file_count, manifest_json, published_by, published_at`

func scanVersion(s interface{ Scan(...any) error }) (*ArtifactVersion, error) {
	var v ArtifactVersion
	var p string
	if err := s.Scan(&v.ID, &v.ArtifactID, &v.Version, &v.Note, &v.Entry, &v.ZipPath, &v.ZipSize, &v.FileCount, &v.ManifestJSON, &v.PublishedBy, &p); err != nil {
		return nil, wrap(err)
	}
	v.PublishedAt = parseTime(p)
	return &v, nil
}

// NextArtifactVersion returns the next unused version number.
func (c *Conn) NextArtifactVersion(ctx context.Context, artifactID string) (int, error) {
	return count(ctx, c, `SELECT COALESCE(MAX(version),0)+1 FROM artifact_versions WHERE artifact_id=?`, artifactID)
}

// InsertArtifactVersion stores a package.
func (c *Conn) InsertArtifactVersion(ctx context.Context, v ArtifactVersion) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO artifact_versions (`+versionCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID, v.ArtifactID, v.Version, v.Note, v.Entry, v.ZipPath, v.ZipSize, v.FileCount, v.ManifestJSON, v.PublishedBy, fmtTime(v.PublishedAt))
	return err
}

// GetArtifactVersion returns one package.
func (c *Conn) GetArtifactVersion(ctx context.Context, artifactID string, version int) (*ArtifactVersion, error) {
	return scanVersion(c.e.QueryRowContext(ctx,
		`SELECT `+versionCols+` FROM artifact_versions WHERE artifact_id=? AND version=?`, artifactID, version))
}

// LatestArtifactVersion returns the newest package, or nil when none exists.
func (c *Conn) LatestArtifactVersion(ctx context.Context, artifactID string) (*ArtifactVersion, error) {
	v, err := scanVersion(c.e.QueryRowContext(ctx,
		`SELECT `+versionCols+` FROM artifact_versions WHERE artifact_id=? ORDER BY version DESC LIMIT 1`, artifactID))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return v, err
}

// ListArtifactVersions returns the packages of an artifact, newest first.
func (c *Conn) ListArtifactVersions(ctx context.Context, artifactID string) ([]ArtifactVersion, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+versionCols+` FROM artifact_versions WHERE artifact_id=? ORDER BY version DESC`, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArtifactVersion{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

// CountArtifactVersions counts the packages of an artifact.
func (c *Conn) CountArtifactVersions(ctx context.Context, artifactID string) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM artifact_versions WHERE artifact_id=?`, artifactID)
}

// ArtifactZipPaths lists the stored zip files of an artifact.
func (c *Conn) ArtifactZipPaths(ctx context.Context, artifactID string) ([]string, error) {
	return c.ids(ctx, `SELECT zip_path FROM artifact_versions WHERE artifact_id=?`, artifactID)
}

func (c *Conn) ids(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := c.e.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Token is an MCP access token. Only its hash is stored.
type Token struct {
	ID          string
	Name        string
	TokenHash   string
	TokenPrefix string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
}

const tokenCols = `id, name, token_hash, token_prefix, created_at, last_used_at, expires_at, revoked_at`

func scanToken(s interface{ Scan(...any) error }) (*Token, error) {
	var t Token
	var c string
	var l, e, r sql.NullString
	if err := s.Scan(&t.ID, &t.Name, &t.TokenHash, &t.TokenPrefix, &c, &l, &e, &r); err != nil {
		return nil, wrap(err)
	}
	t.CreatedAt, t.LastUsedAt, t.ExpiresAt, t.RevokedAt = parseTime(c), nullTime(l), nullTime(e), nullTime(r)
	return &t, nil
}

// InsertToken stores a new token.
func (c *Conn) InsertToken(ctx context.Context, t Token) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO mcp_tokens (`+tokenCols+`) VALUES (?,?,?,?,?,?,?,?)`,
		t.ID, t.Name, t.TokenHash, t.TokenPrefix, fmtTime(t.CreatedAt), optTime(t.LastUsedAt), optTime(t.ExpiresAt), optTime(t.RevokedAt))
	return err
}

// ListTokens returns all tokens, newest first.
func (c *Conn) ListTokens(ctx context.Context) ([]Token, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+tokenCols+` FROM mcp_tokens ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetTokenByHash looks a token up by its SHA-256 hash.
func (c *Conn) GetTokenByHash(ctx context.Context, hash string) (*Token, error) {
	return scanToken(c.e.QueryRowContext(ctx, `SELECT `+tokenCols+` FROM mcp_tokens WHERE token_hash=?`, hash))
}

// GetTokenByName looks a token up by its unique name.
func (c *Conn) GetTokenByName(ctx context.Context, name string) (*Token, error) {
	return scanToken(c.e.QueryRowContext(ctx, `SELECT `+tokenCols+` FROM mcp_tokens WHERE name=?`, name))
}

// CountTokens counts every token ever created.
func (c *Conn) CountTokens(ctx context.Context) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM mcp_tokens`)
}

// TouchToken records that a token was used.
func (c *Conn) TouchToken(ctx context.Context, id string, now time.Time) error {
	_, err := c.e.ExecContext(ctx, `UPDATE mcp_tokens SET last_used_at=? WHERE id=?`, fmtTime(now), id)
	return err
}

// RevokeToken revokes a token that is not revoked yet.
func (c *Conn) RevokeToken(ctx context.Context, id string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE mcp_tokens SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// Session is a browser login session.
type Session struct {
	TokenHash string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// InsertSession stores a session.
func (c *Conn) InsertSession(ctx context.Context, s Session) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO sessions (token_hash, created_at, expires_at) VALUES (?,?,?)`,
		s.TokenHash, fmtTime(s.CreatedAt), fmtTime(s.ExpiresAt))
	return err
}

// GetSession returns a session by its hash.
func (c *Conn) GetSession(ctx context.Context, hash string) (*Session, error) {
	var s Session
	var created, expires string
	err := c.e.QueryRowContext(ctx, `SELECT token_hash, created_at, expires_at FROM sessions WHERE token_hash=?`, hash).
		Scan(&s.TokenHash, &created, &expires)
	if err != nil {
		return nil, wrap(err)
	}
	s.CreatedAt, s.ExpiresAt = parseTime(created), parseTime(expires)
	return &s, nil
}

// DeleteSession removes a session.
func (c *Conn) DeleteSession(ctx context.Context, hash string) error {
	_, err := c.e.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, hash)
	return err
}

// DeleteExpiredSessions removes sessions that expired before now.
func (c *Conn) DeleteExpiredSessions(ctx context.Context) (int, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT token_hash, expires_at FROM sessions`)
	if err != nil {
		return 0, err
	}
	var expired []string
	for rows.Next() {
		var h, e string
		if err := rows.Scan(&h, &e); err != nil {
			rows.Close()
			return 0, err
		}
		if parseTime(e).Before(time.Now()) {
			expired = append(expired, h)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, h := range expired {
		if err := c.DeleteSession(ctx, h); err != nil {
			return 0, err
		}
	}
	return len(expired), nil
}
