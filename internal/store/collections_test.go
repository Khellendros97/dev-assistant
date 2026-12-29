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

func TestCollectionsAndProjectGrouping(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	now := fixedTime()

	col := store.Collection{ID: "col_a", Name: "内部系统", Description: "d", CreatedAt: now, UpdatedAt: now}
	if err := c.InsertCollection(ctx, col); err != nil {
		t.Fatalf("InsertCollection: %v", err)
	}
	if err := c.InsertCollection(ctx, store.Collection{ID: "col_b", Name: "内部系统", CreatedAt: now, UpdatedAt: now}); err == nil {
		t.Fatal("InsertCollection accepted a duplicate name")
	}

	got, err := c.GetCollection(ctx, "col_a")
	if err != nil || got.Name != "内部系统" || got.Description != "d" || !got.CreatedAt.Equal(now) {
		t.Fatalf("GetCollection = %+v err=%v", got, err)
	}
	byName, err := c.GetCollectionByName(ctx, "内部系统")
	if err != nil || byName.ID != "col_a" {
		t.Fatalf("GetCollectionByName = %+v err=%v", byName, err)
	}
	if _, err := c.GetCollection(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetCollection(nope) err = %v; want ErrNotFound", err)
	}
	if _, err := c.GetCollectionByName(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetCollectionByName(nope) err = %v; want ErrNotFound", err)
	}
	if list, err := c.ListCollections(ctx); err != nil || len(list) != 1 {
		t.Fatalf("ListCollections = %+v err=%v; want 1 row", list, err)
	}

	seedProject(t, c, "prj_a", "Alpha", now)
	seedProject(t, c, "prj_b", "Beta", now)
	if p, err := c.GetProject(ctx, "prj_a"); err != nil || p.CollectionID != "" {
		t.Fatalf("new project = %+v err=%v; want empty collection", p, err)
	}

	if err := c.SetProjectCollection(ctx, "prj_a", "col_a"); err != nil {
		t.Fatalf("SetProjectCollection: %v", err)
	}
	p, err := c.GetProject(ctx, "prj_a")
	if err != nil || p.CollectionID != "col_a" || !p.UpdatedAt.Equal(now) {
		t.Fatalf("after SetProjectCollection = %+v err=%v; want col_a and unchanged updated_at", p, err)
	}
	if n, err := c.CountCollectionProjects(ctx, "col_a"); err != nil || n != 1 {
		t.Fatalf("CountCollectionProjects = %d err=%v; want 1", n, err)
	}
	if err := c.SetProjectCollection(ctx, "nope", "col_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("SetProjectCollection(missing project) err = %v; want ErrNotFound", err)
	}
	if err := c.SetProjectCollection(ctx, "prj_a", "col_missing"); err == nil {
		t.Fatal("SetProjectCollection accepted an unknown collection")
	}
	if err := c.SetProjectCollection(ctx, "prj_a", ""); err != nil {
		t.Fatalf("SetProjectCollection(empty): %v", err)
	}
	if p, _ = c.GetProject(ctx, "prj_a"); p.CollectionID != "" {
		t.Fatalf("after removal collection = %q; want empty", p.CollectionID)
	}

	upd := now.Add(time.Hour)
	if err := c.UpdateProject(ctx, "prj_a", "Alpha2", "d2", "col_a", upd); err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	if p, _ = c.GetProject(ctx, "prj_a"); p.Name != "Alpha2" || p.Description != "d2" || p.CollectionID != "col_a" || !p.UpdatedAt.Equal(upd) {
		t.Fatalf("after UpdateProject = %+v", p)
	}

	renamed := now.Add(2 * time.Hour)
	if err := c.UpdateCollection(ctx, "col_a", "外部系统", "d3", renamed); err != nil {
		t.Fatalf("UpdateCollection: %v", err)
	}
	if got, _ = c.GetCollection(ctx, "col_a"); got.Name != "外部系统" || got.Description != "d3" || !got.UpdatedAt.Equal(renamed) {
		t.Fatalf("after UpdateCollection = %+v", got)
	}
	if err := c.UpdateCollection(ctx, "nope", "x", "", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("UpdateCollection(nope) err = %v; want ErrNotFound", err)
	}

	// Deleting a collection keeps its projects and ungroups them.
	if err := c.DeleteCollection(ctx, "col_a"); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	if p, err = c.GetProject(ctx, "prj_a"); err != nil || p.CollectionID != "" {
		t.Fatalf("project after collection delete = %+v err=%v; want ungrouped", p, err)
	}
	if err := c.DeleteCollection(ctx, "col_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("DeleteCollection twice err = %v; want ErrNotFound", err)
	}
}

// TestOpenUpgradesLegacyProjectsTable covers a database created before project
// collections existed: Open must add projects.collection_id and keep the rows.
func TestOpenUpgradesLegacyProjectsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	legacy := `CREATE TABLE projects (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
)`
	if _, err := raw.Exec(legacy); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if _, err := raw.Exec(`INSERT INTO projects (id, name, description, created_at, updated_at)
		VALUES ('prj_old', 'Old', 'd', '2025-01-01T00:00:00Z', '2025-01-02T00:00:00Z')`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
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
	p, err := c.GetProject(ctx, "prj_old")
	if err != nil || p.Name != "Old" || p.CollectionID != "" {
		t.Fatalf("legacy project = %+v err=%v", p, err)
	}
	col := store.Collection{ID: "col_x", Name: "N", CreatedAt: fixedTime(), UpdatedAt: fixedTime()}
	if err := c.InsertCollection(ctx, col); err != nil {
		t.Fatalf("InsertCollection: %v", err)
	}
	if err := c.SetProjectCollection(ctx, "prj_old", "col_x"); err != nil {
		t.Fatalf("SetProjectCollection: %v", err)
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
	if p, err = st2.C().GetProject(ctx, "prj_old"); err != nil || p.CollectionID != "col_x" {
		t.Fatalf("project after reopen = %+v err=%v", p, err)
	}
}
