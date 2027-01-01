// Package store is the SQLite data access layer.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Sentinel errors returned by the data access layer.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Store owns the database handle.
type Store struct{ db *sql.DB }

// Execer is implemented by *sql.DB and *sql.Tx.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Conn runs statements against either the database or an open transaction.
type Conn struct{ e Execer }

// C returns a connection bound to the database.
func (s *Store) C() *Conn { return &Conn{e: s.db} }

// WithTx runs fn inside a transaction, committing on success.
func (s *Store) WithTx(ctx context.Context, fn func(c *Conn) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&Conn{e: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

const schema = `
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
` + collectionsTable + `;
CREATE TABLE IF NOT EXISTS projects (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  collection_id TEXT REFERENCES collections(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS maps (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  major INTEGER NOT NULL,
  title TEXT NOT NULL,
  draft_json TEXT NOT NULL,
  draft_rev INTEGER NOT NULL DEFAULT 1,
  draft_updated_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(project_id, major)
);
CREATE TABLE IF NOT EXISTS map_revisions (
  id TEXT PRIMARY KEY,
  map_id TEXT NOT NULL REFERENCES maps(id) ON DELETE CASCADE,
  minor INTEGER NOT NULL,
  snapshot_json TEXT NOT NULL,
  changes_json TEXT NOT NULL,
  changelog_md TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  published_by TEXT NOT NULL,
  published_at TEXT NOT NULL,
  acked_at TEXT,
  UNIQUE(map_id, minor)
);
CREATE TABLE IF NOT EXISTS artifacts (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'architecture',
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(project_id, kind, name)
);
CREATE TABLE IF NOT EXISTS artifact_versions (
  id TEXT PRIMARY KEY,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  entry TEXT NOT NULL DEFAULT 'index.html',
  zip_path TEXT NOT NULL,
  zip_size INTEGER NOT NULL,
  file_count INTEGER NOT NULL,
  manifest_json TEXT NOT NULL,
  published_by TEXT NOT NULL,
  published_at TEXT NOT NULL,
  UNIQUE(artifact_id, version)
);
CREATE TABLE IF NOT EXISTS mcp_tokens (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  token_hash TEXT NOT NULL UNIQUE,
  token_prefix TEXT NOT NULL,
  created_at TEXT NOT NULL,
  last_used_at TEXT,
  expires_at TEXT,
  revoked_at TEXT
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
` + shareLinksTable + `;
CREATE TABLE IF NOT EXISTS share_mcp_tokens (
  id TEXT PRIMARY KEY,
  share_id TEXT NOT NULL REFERENCES share_links(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  token_prefix TEXT NOT NULL,
  created_at TEXT NOT NULL,
  last_used_at TEXT,
  expires_at TEXT NOT NULL,
  revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_maps_project ON maps(project_id);
CREATE INDEX IF NOT EXISTS idx_revisions_map ON map_revisions(map_id, minor);
CREATE INDEX IF NOT EXISTS idx_artifacts_project ON artifacts(project_id);
CREATE INDEX IF NOT EXISTS idx_versions_artifact ON artifact_versions(artifact_id, version);
CREATE INDEX IF NOT EXISTS idx_share_links_project ON share_links(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_share_links_collection ON share_links(collection_id, created_at);
CREATE INDEX IF NOT EXISTS idx_share_tokens_share ON share_mcp_tokens(share_id);
`

// shareLinksDDL is the current shape of share_links: a link covers one project
// or a whole collection, and grants one collaboration mode.
const shareLinksDDL = `(
  id TEXT PRIMARY KEY,
  scope TEXT NOT NULL DEFAULT 'project',
  project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
  collection_id TEXT REFERENCES collections(id) ON DELETE CASCADE,
  mode TEXT NOT NULL DEFAULT 'qa',
  token_hash TEXT NOT NULL UNIQUE,
  token_prefix TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  revoked_at TEXT
)`

const shareLinksTable = `CREATE TABLE IF NOT EXISTS share_links ` + shareLinksDDL

// collectionsTable is also created by the share_links migration, which runs
// before the schema and needs the table the new links refer to.
const collectionsTable = `CREATE TABLE IF NOT EXISTS collections (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`

// collectionIndex is created after the projects.collection_id migration,
// because an older database does not have the column yet.
const collectionIndex = `CREATE INDEX IF NOT EXISTS idx_projects_collection ON projects(collection_id)`

// Open opens (and creates when missing) the SQLite database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A single connection keeps writers serialized and avoids lock contention.
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	// Databases created before collaboration modes lack share_links.scope.
	if err := migrateShareLinks(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("升级协作链接结构失败：%w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化数据库结构失败：%w", err)
	}
	// Databases created before project collections lack projects.collection_id.
	if err := ensureColumn(db, "projects", "collection_id", "TEXT REFERENCES collections(id) ON DELETE SET NULL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("升级数据库结构失败：%w", err)
	}
	if _, err := db.Exec(collectionIndex); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化数据库索引失败：%w", err)
	}
	return &Store{db: db}, nil
}

// ensureColumn adds a column to a table when an older database predates it.
// table and column are compile-time constants, never user input.
func ensureColumn(db *sql.DB, table, column, definition string) error {
	cols, err := tableColumns(db, table)
	if err != nil {
		return err
	}
	if cols[column] {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}

// tableColumns returns the column names of a table, or an empty map when the
// table does not exist yet.
func tableColumns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid         int
			name, ctype string
			notNull, pk int
			defaultVal  sql.NullString
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &defaultVal, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

// migrateShareLinks rebuilds share_links for databases created before links
// had a scope, a mode and an optional project. The table cannot be altered in
// place, because project_id has to become nullable. Existing links keep
// working as question-only project links.
func migrateShareLinks(db *sql.DB) error {
	cols, err := tableColumns(db, "share_links")
	if err != nil {
		return err
	}
	if len(cols) == 0 || cols["scope"] {
		return nil
	}
	// The new shape refers to collections, which an older database does not
	// have yet.
	if _, err := db.Exec(collectionsTable); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmts := []string{
		`CREATE TABLE share_links_migrated ` + shareLinksDDL,
		`INSERT INTO share_links_migrated (id, scope, project_id, collection_id, mode, token_hash, token_prefix, note, created_at, expires_at, revoked_at)
		 SELECT id, 'project', project_id, NULL, 'qa', token_hash, token_prefix, note, created_at, expires_at, revoked_at FROM share_links`,
		`DROP TABLE share_links`,
		`ALTER TABLE share_links_migrated RENAME TO share_links`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// NewID returns a prefixed random identifier such as prj_1a2b3c4d5e6f.
func NewID(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

func fmtTime(t time.Time) string { return t.Format(time.RFC3339Nano) }

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullTime(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t := parseTime(s.String)
	return &t
}

func optTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// collectionArg stores an empty collection reference as SQL NULL, because the
// column is a foreign key and the empty string is not a collection id.
func collectionArg(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func wrap(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Project is a project row.
type Project struct {
	ID           string
	Name         string
	Description  string
	CollectionID string // empty when the project is not in a collection
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const projectCols = `id, name, description, collection_id, created_at, updated_at`

func scanProject(s interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var c, u string
	var col sql.NullString
	if err := s.Scan(&p.ID, &p.Name, &p.Description, &col, &c, &u); err != nil {
		return nil, wrap(err)
	}
	p.CollectionID = col.String
	p.CreatedAt, p.UpdatedAt = parseTime(c), parseTime(u)
	return &p, nil
}

// InsertProject creates a project.
func (c *Conn) InsertProject(ctx context.Context, p Project) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO projects (`+projectCols+`) VALUES (?,?,?,?,?,?)`,
		p.ID, p.Name, p.Description, collectionArg(p.CollectionID), fmtTime(p.CreatedAt), fmtTime(p.UpdatedAt))
	return err
}

// GetProject returns one project.
func (c *Conn) GetProject(ctx context.Context, id string) (*Project, error) {
	return scanProject(c.e.QueryRowContext(ctx, `SELECT `+projectCols+` FROM projects WHERE id=?`, id))
}

// ListProjects returns all projects, newest activity first.
func (c *Conn) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+projectCols+` FROM projects ORDER BY updated_at DESC, id`)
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

// UpdateProject renames a project and moves it into a collection. An empty
// collectionID removes the project from its collection.
func (c *Conn) UpdateProject(ctx context.Context, id, name, description, collectionID string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE projects SET name=?, description=?, collection_id=?, updated_at=? WHERE id=?`,
		name, description, collectionArg(collectionID), fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// TouchProject bumps updated_at.
func (c *Conn) TouchProject(ctx context.Context, id string, now time.Time) error {
	res, err := c.e.ExecContext(ctx, `UPDATE projects SET updated_at=? WHERE id=?`, fmtTime(now), id)
	if err != nil {
		return err
	}
	return affected(res)
}

// DeleteProject removes a project and everything that belongs to it.
func (c *Conn) DeleteProject(ctx context.Context, id string) error {
	res, err := c.e.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

func affected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func count(ctx context.Context, c *Conn, query string, args ...any) (int, error) {
	var n int
	if err := c.e.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, wrap(err)
	}
	return n, nil
}

// CountMaps counts the maps of a project.
func (c *Conn) CountMaps(ctx context.Context, projectID string) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM maps WHERE project_id=?`, projectID)
}

// CountArtifacts counts the artifacts of a project.
func (c *Conn) CountArtifacts(ctx context.Context, projectID string) (int, error) {
	return count(ctx, c, `SELECT COUNT(*) FROM artifacts WHERE project_id=?`, projectID)
}

// Map is a mind map row. DraftJSON holds the working tree.
type Map struct {
	ID             string
	ProjectID      string
	Major          int
	Title          string
	DraftJSON      string
	DraftRev       int
	DraftUpdatedAt time.Time
	CreatedAt      time.Time
}

const mapCols = `id, project_id, major, title, draft_json, draft_rev, draft_updated_at, created_at`

func scanMap(s interface{ Scan(...any) error }) (*Map, error) {
	var m Map
	var d, c string
	if err := s.Scan(&m.ID, &m.ProjectID, &m.Major, &m.Title, &m.DraftJSON, &m.DraftRev, &d, &c); err != nil {
		return nil, wrap(err)
	}
	m.DraftUpdatedAt, m.CreatedAt = parseTime(d), parseTime(c)
	return &m, nil
}

// NextMajor returns the next unused major version of a project.
func (c *Conn) NextMajor(ctx context.Context, projectID string) (int, error) {
	return count(ctx, c, `SELECT COALESCE(MAX(major),0)+1 FROM maps WHERE project_id=?`, projectID)
}

// InsertMap creates a map.
func (c *Conn) InsertMap(ctx context.Context, m Map) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO maps (`+mapCols+`) VALUES (?,?,?,?,?,?,?,?)`,
		m.ID, m.ProjectID, m.Major, m.Title, m.DraftJSON, m.DraftRev, fmtTime(m.DraftUpdatedAt), fmtTime(m.CreatedAt))
	return err
}

// GetMap returns one map.
func (c *Conn) GetMap(ctx context.Context, id string) (*Map, error) {
	return scanMap(c.e.QueryRowContext(ctx, `SELECT `+mapCols+` FROM maps WHERE id=?`, id))
}

// ListMaps returns the maps of a project ordered by major.
func (c *Conn) ListMaps(ctx context.Context, projectID string) ([]Map, error) {
	rows, err := c.e.QueryContext(ctx, `SELECT `+mapCols+` FROM maps WHERE project_id=? ORDER BY major`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Map{}
	for rows.Next() {
		m, err := scanMap(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// UpdateDraft replaces the draft when baseRev matches and returns the new rev.
// It returns ErrConflict when the draft moved on.
func (c *Conn) UpdateDraft(ctx context.Context, id, draftJSON string, baseRev int, title *string, now time.Time) (int, error) {
	res, err := c.e.ExecContext(ctx,
		`UPDATE maps SET draft_json=?, draft_rev=draft_rev+1, draft_updated_at=?, title=COALESCE(?, title) WHERE id=? AND draft_rev=?`,
		draftJSON, fmtTime(now), title, id, baseRev)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, ErrConflict
	}
	return c.draftRev(ctx, id)
}

// SetDraft replaces the draft unconditionally and returns the new rev.
func (c *Conn) SetDraft(ctx context.Context, id, draftJSON string, now time.Time) (int, error) {
	res, err := c.e.ExecContext(ctx,
		`UPDATE maps SET draft_json=?, draft_rev=draft_rev+1, draft_updated_at=? WHERE id=?`, draftJSON, fmtTime(now), id)
	if err != nil {
		return 0, err
	}
	if err := affected(res); err != nil {
		return 0, err
	}
	return c.draftRev(ctx, id)
}

func (c *Conn) draftRev(ctx context.Context, id string) (int, error) {
	var rev int
	if err := c.e.QueryRowContext(ctx, `SELECT draft_rev FROM maps WHERE id=?`, id).Scan(&rev); err != nil {
		return 0, wrap(err)
	}
	return rev, nil
}

// DeleteMap removes a map and its revisions.
func (c *Conn) DeleteMap(ctx context.Context, id string) error {
	res, err := c.e.ExecContext(ctx, `DELETE FROM maps WHERE id=?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

// Revision is one published version of a map.
type Revision struct {
	ID           string
	MapID        string
	Minor        int
	SnapshotJSON string
	ChangesJSON  string
	ChangelogMD  string
	Note         string
	PublishedBy  string
	PublishedAt  time.Time
	AckedAt      *time.Time
}

const revisionCols = `id, map_id, minor, snapshot_json, changes_json, changelog_md, note, published_by, published_at, acked_at`

func scanRevision(s interface{ Scan(...any) error }) (*Revision, error) {
	var r Revision
	var p string
	var a sql.NullString
	if err := s.Scan(&r.ID, &r.MapID, &r.Minor, &r.SnapshotJSON, &r.ChangesJSON, &r.ChangelogMD, &r.Note, &r.PublishedBy, &p, &a); err != nil {
		return nil, wrap(err)
	}
	r.PublishedAt, r.AckedAt = parseTime(p), nullTime(a)
	return &r, nil
}

// InsertRevision stores a published version.
func (c *Conn) InsertRevision(ctx context.Context, r Revision) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO map_revisions (`+revisionCols+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.MapID, r.Minor, r.SnapshotJSON, r.ChangesJSON, r.ChangelogMD, r.Note, r.PublishedBy, fmtTime(r.PublishedAt), optTime(r.AckedAt))
	return err
}

// LatestRevision returns the newest published version, or nil when none exists.
func (c *Conn) LatestRevision(ctx context.Context, mapID string) (*Revision, error) {
	r, err := scanRevision(c.e.QueryRowContext(ctx, `SELECT `+revisionCols+` FROM map_revisions WHERE map_id=? ORDER BY minor DESC LIMIT 1`, mapID))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return r, err
}

// ListRevisions returns the published versions, newest first.
func (c *Conn) ListRevisions(ctx context.Context, mapID string) ([]Revision, error) {
	return c.revisions(ctx, `SELECT `+revisionCols+` FROM map_revisions WHERE map_id=? ORDER BY minor DESC`, mapID)
}

// RevisionsAfter returns the published versions with minor greater than
// afterMinor, oldest first.
func (c *Conn) RevisionsAfter(ctx context.Context, mapID string, afterMinor int) ([]Revision, error) {
	return c.revisions(ctx, `SELECT `+revisionCols+` FROM map_revisions WHERE map_id=? AND minor>? ORDER BY minor`, mapID, afterMinor)
}

func (c *Conn) revisions(ctx context.Context, query string, args ...any) ([]Revision, error) {
	rows, err := c.e.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Revision{}
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// GetRevision returns one published version.
func (c *Conn) GetRevision(ctx context.Context, mapID string, minor int) (*Revision, error) {
	return scanRevision(c.e.QueryRowContext(ctx, `SELECT `+revisionCols+` FROM map_revisions WHERE map_id=? AND minor=?`, mapID, minor))
}

// AckRevisions marks every version after afterMinor as read by the agent.
func (c *Conn) AckRevisions(ctx context.Context, mapID string, afterMinor int, now time.Time) error {
	_, err := c.e.ExecContext(ctx,
		`UPDATE map_revisions SET acked_at=? WHERE map_id=? AND minor>? AND acked_at IS NULL`, fmtTime(now), mapID, afterMinor)
	return err
}

// GetSetting returns a setting value.
func (c *Conn) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := c.e.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// SetSetting stores a setting value.
func (c *Conn) SetSetting(ctx context.Context, key, value string) error {
	_, err := c.e.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
