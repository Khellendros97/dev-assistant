package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dev-assistant/internal/store"

	_ "modernc.org/sqlite"
)

// TestShareLinkScopesAndTokens covers collection links, the mode column and
// the MCP tokens that stay bound to one link.
func TestShareLinkScopesAndTokens(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	now := fixedTime()
	week := 7 * 24 * time.Hour

	seedProject(t, c, "prj_a", "Alpha", now)
	if err := c.InsertCollection(ctx, store.Collection{ID: "col_a", Name: "客户", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("InsertCollection: %v", err)
	}

	colLink := store.ShareLink{
		ID: "shr_col", Scope: store.ShareScopeCollection, CollectionID: "col_a", Mode: store.ShareModeReadwrite,
		TokenHash: "hash_col", TokenPrefix: "sl_colcolco", Note: "集合", CreatedAt: now, ExpiresAt: now.Add(week),
	}
	if err := c.InsertShareLink(ctx, colLink); err != nil {
		t.Fatalf("InsertShareLink(collection): %v", err)
	}
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_orphan", Scope: store.ShareScopeCollection, CollectionID: "col_missing", Mode: store.ShareModeReadonly,
		TokenHash: "hash_orphan", TokenPrefix: "sl_orphan00", CreatedAt: now, ExpiresAt: now.Add(week),
	}); err == nil {
		t.Fatal("InsertShareLink accepted an unknown collection")
	}
	got, err := c.GetShareLink(ctx, "shr_col")
	if err != nil || got.Scope != store.ShareScopeCollection || got.CollectionID != "col_a" || got.ProjectID != "" ||
		got.Mode != store.ShareModeReadwrite || got.Note != "集合" || got.RevokedAt != nil {
		t.Fatalf("GetShareLink(collection) = %+v err=%v", got, err)
	}
	if list, err := c.ListCollectionShareLinks(ctx, "col_a"); err != nil || len(list) != 1 || list[0].ID != "shr_col" {
		t.Fatalf("ListCollectionShareLinks = %+v err=%v", list, err)
	}
	// A collection link never shows up in the list of a project.
	if list, err := c.ListShareLinks(ctx, "prj_a"); err != nil || len(list) != 0 {
		t.Fatalf("ListShareLinks = %+v err=%v; want empty", list, err)
	}
	if empty, err := c.ListCollectionShareLinks(ctx, "col_none"); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("ListCollectionShareLinks(empty) = %+v err=%v; want empty slice", empty, err)
	}

	// Tokens of a link.
	if err := c.InsertShareToken(ctx, store.ShareToken{
		ID: "stk_a", ShareID: "shr_col", Name: "我的令牌", TokenHash: "thash_a", TokenPrefix: "st_aaaaaaa",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err != nil {
		t.Fatalf("InsertShareToken: %v", err)
	}
	if err := c.InsertShareToken(ctx, store.ShareToken{
		ID: "stk_dup", ShareID: "shr_col", Name: "重复", TokenHash: "thash_a", TokenPrefix: "st_aaaaaaa",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err == nil {
		t.Fatal("InsertShareToken accepted a duplicate token hash")
	}
	if err := c.InsertShareToken(ctx, store.ShareToken{
		ID: "stk_orphan", ShareID: "shr_missing", Name: "孤儿", TokenHash: "thash_orphan", TokenPrefix: "st_orphan0",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err == nil {
		t.Fatal("InsertShareToken accepted an unknown link")
	}
	if err := c.InsertShareToken(ctx, store.ShareToken{
		ID: "stk_old", ShareID: "shr_col", Name: "旧的", TokenHash: "thash_old", TokenPrefix: "st_oldold0",
		CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(week),
	}); err != nil {
		t.Fatalf("InsertShareToken(old): %v", err)
	}
	byHash, err := c.GetShareTokenByHash(ctx, "thash_a")
	if err != nil || byHash.ID != "stk_a" || byHash.ShareID != "shr_col" || byHash.Name != "我的令牌" ||
		byHash.LastUsedAt != nil || byHash.RevokedAt != nil || !byHash.ExpiresAt.Equal(now.Add(week)) {
		t.Fatalf("GetShareTokenByHash = %+v err=%v", byHash, err)
	}
	if _, err := c.GetShareTokenByHash(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetShareTokenByHash(nope) err = %v; want ErrNotFound", err)
	}
	list, err := c.ListShareTokens(ctx, "shr_col")
	if err != nil || len(list) != 2 || list[0].ID != "stk_a" || list[1].ID != "stk_old" {
		t.Fatalf("ListShareTokens = %+v err=%v; want [stk_a stk_old]", list, err)
	}
	if n, err := c.CountActiveShareTokens(ctx, "shr_col"); err != nil || n != 2 {
		t.Fatalf("CountActiveShareTokens = %d err=%v; want 2", n, err)
	}

	// Usage is recorded.
	usedAt := now.Add(time.Minute)
	if err := c.TouchShareToken(ctx, "stk_a", usedAt); err != nil {
		t.Fatalf("TouchShareToken: %v", err)
	}
	if byHash, err = c.GetShareTokenByHash(ctx, "thash_a"); err != nil || byHash.LastUsedAt == nil || !byHash.LastUsedAt.Equal(usedAt) {
		t.Fatalf("token after touch = %+v err=%v", byHash, err)
	}

	// A token can be revoked once, and only through its own link.
	if err := c.RevokeShareToken(ctx, "shr_other", "stk_a", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RevokeShareToken(other link) err = %v; want ErrNotFound", err)
	}
	if err := c.RevokeShareToken(ctx, "shr_col", "stk_a", now); err != nil {
		t.Fatalf("RevokeShareToken: %v", err)
	}
	if err := c.RevokeShareToken(ctx, "shr_col", "stk_a", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RevokeShareToken twice err = %v; want ErrNotFound", err)
	}
	if n, err := c.CountActiveShareTokens(ctx, "shr_col"); err != nil || n != 1 {
		t.Fatalf("CountActiveShareTokens after revoke = %d err=%v; want 1", n, err)
	}

	// Revoking the link revokes the tokens that are still live.
	if err := c.RevokeShareTokens(ctx, "shr_col", now); err != nil {
		t.Fatalf("RevokeShareTokens: %v", err)
	}
	if n, err := c.CountActiveShareTokens(ctx, "shr_col"); err != nil || n != 0 {
		t.Fatalf("CountActiveShareTokens after link revoke = %d err=%v; want 0", n, err)
	}

	// Deleting the collection removes the link and its tokens.
	if err := c.DeleteCollection(ctx, "col_a"); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	if _, err := c.GetShareLink(ctx, "shr_col"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("link after collection delete err = %v; want ErrNotFound", err)
	}
	if _, err := c.GetShareTokenByHash(ctx, "thash_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("token after collection delete err = %v; want ErrNotFound", err)
	}
}

// TestOpenUpgradesLegacyShareLinksTable covers a database created before
// collaboration links had a scope and a mode: Open must migrate the table
// and keep the existing links as question-only project links.
func TestOpenUpgradesLegacyShareLinksTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-share.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	legacy := "CREATE TABLE projects (id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)"
	if _, err := raw.Exec(legacy); err != nil {
		t.Fatalf("create legacy projects table: %v", err)
	}
	if _, err := raw.Exec("INSERT INTO projects (id, name, description, created_at, updated_at) VALUES ('prj_old', 'Old', 'd', '2025-01-01T00:00:00Z', '2025-01-02T00:00:00Z')"); err != nil {
		t.Fatalf("insert legacy project: %v", err)
	}
	legacyLinks := "CREATE TABLE share_links (id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE, token_hash TEXT NOT NULL UNIQUE, token_prefix TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, expires_at TEXT NOT NULL, revoked_at TEXT)"
	if _, err := raw.Exec(legacyLinks); err != nil {
		t.Fatalf("create legacy share_links table: %v", err)
	}
	if _, err := raw.Exec("INSERT INTO share_links (id, project_id, token_hash, token_prefix, note, created_at, expires_at) VALUES ('shr_old', 'prj_old', 'hash_old', 'sl_oldoldol', '备注', '2025-01-01T00:00:00Z', '2025-02-01T00:00:00Z')"); err != nil {
		t.Fatalf("insert legacy link: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open(legacy): %v", err)
	}
	ctx := context.Background()
	c := st.C()
	l, err := c.GetShareLink(ctx, "shr_old")
	if err != nil || l.Scope != store.ShareScopeProject || l.Mode != store.ShareModeQA || l.CollectionID != "" ||
		l.ProjectID != "prj_old" || l.TokenHash != "hash_old" || l.TokenPrefix != "sl_oldoldol" || l.Note != "备注" ||
		l.RevokedAt != nil || l.ExpiresAt.IsZero() {
		t.Fatalf("legacy link = %+v err=%v", l, err)
	}
	if list, err := c.ListShareLinks(ctx, "prj_old"); err != nil || len(list) != 1 || list[0].ID != "shr_old" {
		t.Fatalf("ListShareLinks(legacy) = %+v err=%v", list, err)
	}
	// The new columns are usable after the migration.
	if err := c.InsertCollection(ctx, store.Collection{ID: "col_x", Name: "N", CreatedAt: fixedTime(), UpdatedAt: fixedTime()}); err != nil {
		t.Fatalf("InsertCollection: %v", err)
	}
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_new", Scope: store.ShareScopeCollection, CollectionID: "col_x", Mode: store.ShareModeReadonly,
		TokenHash: "hash_new", TokenPrefix: "sl_newnewne", CreatedAt: fixedTime(), ExpiresAt: fixedTime().Add(7 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("InsertShareLink(collection) after migration: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Re-opening an already upgraded database is a no-op.
	st2, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open(upgraded): %v", err)
	}
	defer st2.Close()
	if l, err = st2.C().GetShareLink(ctx, "shr_old"); err != nil || l.Scope != store.ShareScopeProject || l.Mode != store.ShareModeQA {
		t.Fatalf("link after reopen = %+v err=%v", l, err)
	}
	if list, err := st2.C().ListCollectionShareLinks(ctx, "col_x"); err != nil || len(list) != 1 || list[0].ID != "shr_new" {
		t.Fatalf("ListCollectionShareLinks after reopen = %+v err=%v", list, err)
	}
}
