package store_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"dev-assistant/internal/store"
)

func openStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, path
}

func fixedTime() time.Time {
	return time.Date(2025, 3, 8, 9, 10, 11, 123456789, time.UTC)
}

func seedProject(t *testing.T, c *store.Conn, id, name string, updatedAt time.Time) {
	t.Helper()
	err := c.InsertProject(context.Background(), store.Project{
		ID: id, Name: name, Description: "desc of " + name, CreatedAt: updatedAt.Add(-time.Hour), UpdatedAt: updatedAt,
	})
	if err != nil {
		t.Fatalf("InsertProject(%s): %v", id, err)
	}
}

func seedMap(t *testing.T, c *store.Conn, projectID, id string, major int) {
	t.Helper()
	now := fixedTime()
	err := c.InsertMap(context.Background(), store.Map{
		ID: id, ProjectID: projectID, Major: major, Title: "Map " + id,
		DraftJSON: `{"root":{"id":"r1","type":"topic","text":"root","note":"","children":[]}}`,
		DraftRev:  1, DraftUpdatedAt: now, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("InsertMap(%s): %v", id, err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()

	if _, ok, err := c.GetSetting(ctx, "missing"); err != nil || ok {
		t.Fatalf("GetSetting(missing) = ok=%v, err=%v; want false, nil", ok, err)
	}
	if err := c.SetSetting(ctx, "theme", "dark"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if v, ok, err := c.GetSetting(ctx, "theme"); err != nil || !ok || v != "dark" {
		t.Fatalf("GetSetting = (%q, %v, %v); want (dark, true, nil)", v, ok, err)
	}
	if err := c.SetSetting(ctx, "theme", "light"); err != nil {
		t.Fatalf("SetSetting overwrite: %v", err)
	}
	if v, ok, err := c.GetSetting(ctx, "theme"); err != nil || !ok || v != "light" {
		t.Fatalf("GetSetting after upsert = (%q, %v, %v); want (light, true, nil)", v, ok, err)
	}
}

func TestProjectsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	base := fixedTime()

	seedProject(t, c, "prj_a", "Alpha", base)
	seedProject(t, c, "prj_b", "Beta", base.Add(time.Minute))

	p, err := c.GetProject(ctx, "prj_a")
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if p.ID != "prj_a" || p.Name != "Alpha" || p.Description != "desc of Alpha" ||
		!p.CreatedAt.Equal(base.Add(-time.Hour)) || !p.UpdatedAt.Equal(base) {
		t.Fatalf("unexpected project: %+v", p)
	}

	list, err := c.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 2 || list[0].ID != "prj_b" || list[1].ID != "prj_a" {
		t.Fatalf("ListProjects order = %+v; want [prj_b prj_a]", list)
	}

	upd := base.Add(2 * time.Hour)
	if err := c.UpdateProject(ctx, "prj_a", "Alpha2", "new desc", "", upd); err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	p, err = c.GetProject(ctx, "prj_a")
	if err != nil || p.Name != "Alpha2" || p.Description != "new desc" || !p.UpdatedAt.Equal(upd) {
		t.Fatalf("after UpdateProject got %+v err=%v", p, err)
	}

	touch := base.Add(3 * time.Hour)
	if err := c.TouchProject(ctx, "prj_a", touch); err != nil {
		t.Fatalf("TouchProject: %v", err)
	}
	if p, _ = c.GetProject(ctx, "prj_a"); !p.UpdatedAt.Equal(touch) || p.Name != "Alpha2" {
		t.Fatalf("after TouchProject got %+v", p)
	}

	if err := c.DeleteProject(ctx, "prj_a"); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := c.GetProject(ctx, "prj_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetProject after delete err = %v; want ErrNotFound", err)
	}
	if list, _ = c.ListProjects(ctx); len(list) != 1 || list[0].ID != "prj_b" {
		t.Fatalf("remaining projects = %+v", list)
	}
}

func TestMapsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()

	seedProject(t, c, "prj_1", "P", fixedTime())
	if n, err := c.NextMajor(ctx, "prj_1"); err != nil || n != 1 {
		t.Fatalf("NextMajor before insert = %d, %v; want 1", n, err)
	}
	seedMap(t, c, "prj_1", "map_b", 2)
	seedMap(t, c, "prj_1", "map_a", 1)
	if n, err := c.NextMajor(ctx, "prj_1"); err != nil || n != 3 {
		t.Fatalf("NextMajor = %d, %v; want 3", n, err)
	}
	if n, err := c.CountMaps(ctx, "prj_1"); err != nil || n != 2 {
		t.Fatalf("CountMaps = %d, %v; want 2", n, err)
	}

	maps, err := c.ListMaps(ctx, "prj_1")
	if err != nil || len(maps) != 2 || maps[0].ID != "map_a" || maps[1].ID != "map_b" {
		t.Fatalf("ListMaps = %+v, err=%v; want [map_a map_b]", maps, err)
	}
	m, err := c.GetMap(ctx, "map_a")
	if err != nil || m.Major != 1 || m.DraftRev != 1 || m.Title != "Map map_a" || m.ProjectID != "prj_1" {
		t.Fatalf("GetMap = %+v, err=%v", m, err)
	}

	now := fixedTime().Add(time.Hour)
	title := "Renamed"
	rev, err := c.UpdateDraft(ctx, "map_a", `{"v":2}`, 1, &title, now)
	if err != nil || rev != 2 {
		t.Fatalf("UpdateDraft = (%d, %v); want (2, nil)", rev, err)
	}
	if m, _ = c.GetMap(ctx, "map_a"); m.Title != "Renamed" || m.DraftJSON != `{"v":2}` || !m.DraftUpdatedAt.Equal(now) {
		t.Fatalf("after UpdateDraft = %+v", m)
	}

	// Nil title keeps the existing title.
	if rev, err = c.UpdateDraft(ctx, "map_a", `{"v":3}`, 2, nil, now); err != nil || rev != 3 {
		t.Fatalf("UpdateDraft nil title = (%d, %v)", rev, err)
	}
	if m, _ = c.GetMap(ctx, "map_a"); m.Title != "Renamed" {
		t.Fatalf("nil title changed title to %q", m.Title)
	}

	// Stale base revision must conflict and leave draft untouched.
	if _, err = c.UpdateDraft(ctx, "map_a", `{"stale":true}`, 1, nil, now); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("stale UpdateDraft err = %v; want ErrConflict", err)
	}
	if m, _ = c.GetMap(ctx, "map_a"); m.DraftRev != 3 || m.DraftJSON != `{"v":3}` {
		t.Fatalf("stale UpdateDraft modified draft: %+v", m)
	}

	// SetDraft ignores baseRev and always bumps the revision.
	if rev, err = c.SetDraft(ctx, "map_a", `{"set":true}`, now); err != nil || rev != 4 {
		t.Fatalf("SetDraft = (%d, %v); want (4, nil)", rev, err)
	}

	if err := c.DeleteMap(ctx, "map_a"); err != nil {
		t.Fatalf("DeleteMap: %v", err)
	}
	if _, err := c.GetMap(ctx, "map_a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetMap after delete err = %v", err)
	}
	if n, _ := c.CountMaps(ctx, "prj_1"); n != 1 {
		t.Fatalf("CountMaps after delete = %d; want 1", n)
	}
}

func TestRevisionsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()

	seedProject(t, c, "prj_1", "P", fixedTime())
	seedMap(t, c, "prj_1", "map_1", 1)

	if latest, err := c.LatestRevision(ctx, "map_1"); err != nil || latest != nil {
		t.Fatalf("LatestRevision before publish = (%+v, %v); want (nil, nil)", latest, err)
	}
	if revs, err := c.RevisionsAfter(ctx, "map_1", 0); err != nil || len(revs) != 0 {
		t.Fatalf("RevisionsAfter on empty = (%+v, %v)", revs, err)
	}

	base := fixedTime()
	seed := func(minor int, by string, acked *time.Time) {
		t.Helper()
		if err := c.InsertRevision(ctx, store.Revision{
			ID: store.NewID("rev"), MapID: "map_1", Minor: minor,
			SnapshotJSON: `{"root":{"id":"r","text":"v"}}`, ChangesJSON: `{"changes":[]}`,
			ChangelogMD: "# changelog", Note: "note", PublishedBy: by,
			PublishedAt: base.Add(time.Duration(minor) * time.Minute), AckedAt: acked,
		}); err != nil {
			t.Fatalf("InsertRevision(%d): %v", minor, err)
		}
	}
	ack0 := base.Add(30 * time.Minute)
	seed(0, "user", &ack0)
	seed(1, "agent", nil)
	seed(2, "agent", nil)

	r0, err := c.GetRevision(ctx, "map_1", 0)
	if err != nil || r0.Minor != 0 || r0.PublishedBy != "user" || r0.AckedAt == nil ||
		!r0.AckedAt.Equal(ack0) || r0.ChangelogMD != "# changelog" || !r0.PublishedAt.Equal(base) {
		t.Fatalf("GetRevision(0) = %+v, err=%v", r0, err)
	}
	latest, err := c.LatestRevision(ctx, "map_1")
	if err != nil || latest == nil || latest.Minor != 2 {
		t.Fatalf("LatestRevision = %+v, err=%v; want minor 2", latest, err)
	}
	all, err := c.ListRevisions(ctx, "map_1")
	if err != nil || len(all) != 3 || all[0].Minor != 2 || all[1].Minor != 1 || all[2].Minor != 0 {
		t.Fatalf("ListRevisions = %+v, err=%v", all, err)
	}
	after, err := c.RevisionsAfter(ctx, "map_1", 0)
	if err != nil || len(after) != 2 || after[0].Minor != 1 || after[1].Minor != 2 {
		t.Fatalf("RevisionsAfter(0) = %+v, err=%v; want minor [1 2] ascending", after, err)
	}

	ackTime := base.Add(time.Hour)
	if err := c.AckRevisions(ctx, "map_1", 0, ackTime); err != nil {
		t.Fatalf("AckRevisions: %v", err)
	}
	if r0, _ = c.GetRevision(ctx, "map_1", 0); r0.AckedAt == nil || !r0.AckedAt.Equal(ack0) {
		t.Fatalf("minor 0 AckedAt changed: %+v", r0.AckedAt)
	}
	for _, minor := range []int{1, 2} {
		r, err := c.GetRevision(ctx, "map_1", minor)
		if err != nil || r.AckedAt == nil || !r.AckedAt.Equal(ackTime) {
			t.Fatalf("minor %d after ack: %+v, err=%v", minor, r, err)
		}
	}
	// Acking again with an older timestamp must not overwrite already-acked rows.
	later := ackTime.Add(time.Hour)
	if err := c.AckRevisions(ctx, "map_1", -1, later); err != nil {
		t.Fatalf("AckRevisions second pass: %v", err)
	}
	if r0, _ = c.GetRevision(ctx, "map_1", 0); !r0.AckedAt.Equal(ack0) {
		t.Fatalf("already-acked revision 0 overwritten at %v", r0.AckedAt)
	}
}

func TestArtifactsAndVersionsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()

	seedProject(t, c, "prj_1", "P", fixedTime())
	base := fixedTime()

	if latest, err := c.LatestArtifactVersion(ctx, "art_1"); err != nil || latest != nil {
		t.Fatalf("LatestArtifactVersion on unknown artifact = (%+v, %v)", latest, err)
	}

	err := c.InsertArtifact(ctx, store.Artifact{
		ID: "art_1", ProjectID: "prj_1", Kind: "architecture", Name: "Diagram",
		Description: "first", CreatedAt: base, UpdatedAt: base,
	})
	if err != nil {
		t.Fatalf("InsertArtifact: %v", err)
	}
	// Same kind+name in another project is allowed by UNIQUE(project_id, kind, name).
	seedProject(t, c, "prj_other", "Other", base)
	if err := c.InsertArtifact(ctx, store.Artifact{
		ID: "art_other_proj", ProjectID: "prj_other", Kind: "architecture", Name: "Diagram",
		Description: "other", CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("InsertArtifact in second project: %v", err)
	}

	found, err := c.FindArtifact(ctx, "prj_1", "architecture", "Diagram")
	if err != nil || found.ID != "art_1" || found.Description != "first" {
		t.Fatalf("FindArtifact = %+v, err=%v", found, err)
	}
	if _, err := c.FindArtifact(ctx, "prj_1", "ui", "Diagram"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("FindArtifact wrong kind err = %v; want ErrNotFound", err)
	}
	if n, err := c.CountArtifacts(ctx, "prj_1"); err != nil || n != 1 {
		t.Fatalf("CountArtifacts = %d, %v; want 1", n, err)
	}
	if list, err := c.ListArtifacts(ctx, "prj_1"); err != nil || len(list) != 1 || list[0].ID != "art_1" {
		t.Fatalf("ListArtifacts = %+v, err=%v", list, err)
	}
	if ids, err := c.ArtifactIDsOfProject(ctx, "prj_1"); err != nil || len(ids) != 1 || ids[0] != "art_1" {
		t.Fatalf("ArtifactIDsOfProject = %+v, err=%v", ids, err)
	}

	if err := c.UpdateArtifact(ctx, "art_1", "Diagram v2", "updated desc", base.Add(time.Minute)); err != nil {
		t.Fatalf("UpdateArtifact: %v", err)
	}
	if a, _ := c.GetArtifact(ctx, "art_1"); a.Name != "Diagram v2" || a.Description != "updated desc" || !a.UpdatedAt.Equal(base.Add(time.Minute)) {
		t.Fatalf("after UpdateArtifact = %+v", a)
	}
	if err := c.TouchArtifact(ctx, "art_1", base.Add(2*time.Minute)); err != nil {
		t.Fatalf("TouchArtifact: %v", err)
	}
	if a, _ := c.GetArtifact(ctx, "art_1"); !a.UpdatedAt.Equal(base.Add(2*time.Minute)) || a.Name != "Diagram v2" {
		t.Fatalf("after TouchArtifact = %+v", a)
	}

	for v := 1; v <= 2; v++ {
		next, err := c.NextArtifactVersion(ctx, "art_1")
		if err != nil || next != v {
			t.Fatalf("NextArtifactVersion = %d, %v; want %d", next, err, v)
		}
		ver := store.ArtifactVersion{
			ID: store.NewID("ver"), ArtifactID: "art_1", Version: v, Note: "build note",
			Entry: "index.html", ZipPath: fmt.Sprintf("/zips/art_1-v%d.zip", v),
			ZipSize: int64(100 * v), FileCount: v + 1, ManifestJSON: `{"files":[{"path":"index.html","size":10}]}`,
			PublishedBy: "user", PublishedAt: base.Add(time.Duration(v) * time.Minute),
		}
		if err := c.InsertArtifactVersion(ctx, ver); err != nil {
			t.Fatalf("InsertArtifactVersion(%d): %v", v, err)
		}
	}
	if n, err := c.CountArtifactVersions(ctx, "art_1"); err != nil || n != 2 {
		t.Fatalf("CountArtifactVersions = %d, %v; want 2", n, err)
	}
	v1, err := c.GetArtifactVersion(ctx, "art_1", 1)
	if err != nil || v1.ZipSize != 100 || v1.FileCount != 2 || v1.Entry != "index.html" ||
		v1.ManifestJSON != `{"files":[{"path":"index.html","size":10}]}` || v1.ZipPath != "/zips/art_1-v1.zip" {
		t.Fatalf("GetArtifactVersion(1) = %+v, err=%v", v1, err)
	}
	if latest, _ := c.LatestArtifactVersion(ctx, "art_1"); latest == nil || latest.Version != 2 {
		t.Fatalf("LatestArtifactVersion = %+v; want version 2", latest)
	}
	if vs, _ := c.ListArtifactVersions(ctx, "art_1"); len(vs) != 2 || vs[0].Version != 2 || vs[1].Version != 1 {
		t.Fatalf("ListArtifactVersions = %+v; want [2 1]", vs)
	}
	if zips, err := c.ArtifactZipPaths(ctx, "art_1"); err != nil || len(zips) != 2 {
		t.Fatalf("ArtifactZipPaths = %+v, err=%v; want 2 paths", zips, err)
	}

	if err := c.DeleteArtifact(ctx, "art_1"); err != nil {
		t.Fatalf("DeleteArtifact: %v", err)
	}
	if _, err := c.GetArtifactVersion(ctx, "art_1", 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetArtifactVersion after cascade delete err = %v; want ErrNotFound", err)
	}
	if n, _ := c.CountArtifactVersions(ctx, "art_1"); n != 0 {
		t.Fatalf("CountArtifactVersions after delete = %d", n)
	}
}

func TestTokensAndSessionsRoundTrip(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	base := fixedTime()
	exp := base.Add(7 * 24 * time.Hour)

	if n, err := c.CountTokens(ctx); err != nil || n != 0 {
		t.Fatalf("CountTokens initially = %d, %v", n, err)
	}
	if err := c.InsertToken(ctx, store.Token{
		ID: "tok_1", Name: "default", TokenHash: "hash1", TokenPrefix: "da_prefix1234",
		CreatedAt: base, ExpiresAt: &exp,
	}); err != nil {
		t.Fatalf("InsertToken: %v", err)
	}
	if err := c.InsertToken(ctx, store.Token{
		ID: "tok_2", Name: "cursor", TokenHash: "hash2", TokenPrefix: "da_prefix5678", CreatedAt: base.Add(time.Second),
	}); err != nil {
		t.Fatalf("InsertToken second: %v", err)
	}
	if n, _ := c.CountTokens(ctx); n != 2 {
		t.Fatalf("CountTokens = %d; want 2", n)
	}
	tok, err := c.GetTokenByHash(ctx, "hash1")
	if err != nil || tok.ID != "tok_1" || tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(exp) ||
		tok.LastUsedAt != nil || tok.RevokedAt != nil || tok.TokenPrefix != "da_prefix1234" {
		t.Fatalf("GetTokenByHash = %+v, err=%v", tok, err)
	}
	if tok, err = c.GetTokenByName(ctx, "cursor"); err != nil || tok.ID != "tok_2" || tok.ExpiresAt != nil {
		t.Fatalf("GetTokenByName = %+v, err=%v", tok, err)
	}
	if toks, err := c.ListTokens(ctx); err != nil || len(toks) != 2 || toks[0].ID != "tok_2" {
		t.Fatalf("ListTokens = %+v, err=%v", toks, err)
	}

	used := base.Add(time.Hour)
	if err := c.TouchToken(ctx, "tok_1", used); err != nil {
		t.Fatalf("TouchToken: %v", err)
	}
	if tok, _ = c.GetTokenByHash(ctx, "hash1"); tok.LastUsedAt == nil || !tok.LastUsedAt.Equal(used) {
		t.Fatalf("after TouchToken LastUsedAt = %+v", tok.LastUsedAt)
	}

	revokedAt := base.Add(2 * time.Hour)
	if err := c.RevokeToken(ctx, "tok_1", revokedAt); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if tok, _ = c.GetTokenByHash(ctx, "hash1"); tok.RevokedAt == nil || !tok.RevokedAt.Equal(revokedAt) {
		t.Fatalf("RevokedAt = %+v", tok.RevokedAt)
	}
	if err := c.RevokeToken(ctx, "tok_1", revokedAt.Add(time.Minute)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second RevokeToken err = %v; want ErrNotFound", err)
	}

	// Sessions.
	sCreated := time.Now().Add(-time.Hour).Truncate(time.Second)
	sExp := time.Now().Add(time.Hour).Truncate(time.Second)
	if err := c.InsertSession(ctx, store.Session{TokenHash: "s_valid", CreatedAt: sCreated, ExpiresAt: sExp}); err != nil {
		t.Fatalf("InsertSession valid: %v", err)
	}
	if err := c.InsertSession(ctx, store.Session{
		TokenHash: "s_expired", CreatedAt: sCreated.Add(-48 * time.Hour), ExpiresAt: time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("InsertSession expired: %v", err)
	}
	s, err := c.GetSession(ctx, "s_valid")
	if err != nil || !s.ExpiresAt.Equal(sExp) || !s.CreatedAt.Equal(sCreated) {
		t.Fatalf("GetSession = %+v, err=%v", s, err)
	}
	n, err := c.DeleteExpiredSessions(ctx)
	if err != nil || n != 1 {
		t.Fatalf("DeleteExpiredSessions = (%d, %v); want (1, nil)", n, err)
	}
	if _, err := c.GetSession(ctx, "s_expired"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired session still present: err=%v", err)
	}
	if _, err := c.GetSession(ctx, "s_valid"); err != nil {
		t.Fatalf("valid session removed by DeleteExpiredSessions: %v", err)
	}
	if err := c.DeleteSession(ctx, "s_valid"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := c.GetSession(ctx, "s_valid"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetSession after DeleteSession err = %v; want ErrNotFound", err)
	}
	// DeleteSession is idempotent (DELETE with no matching row).
	if err := c.DeleteSession(ctx, "s_valid"); err != nil {
		t.Fatalf("DeleteSession second call = %v; want nil", err)
	}
}

func TestNotFoundErrors(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	now := fixedTime()

	cases := []struct {
		name string
		fn   func() error
	}{
		{"GetProject", func() error { _, err := c.GetProject(ctx, "nope"); return err }},
		{"UpdateProject", func() error { return c.UpdateProject(ctx, "nope", "a", "b", "", now) }},
		{"TouchProject", func() error { return c.TouchProject(ctx, "nope", now) }},
		{"DeleteProject", func() error { return c.DeleteProject(ctx, "nope") }},
		{"GetMap", func() error { _, err := c.GetMap(ctx, "nope"); return err }},
		{"SetDraft", func() error { _, err := c.SetDraft(ctx, "nope", "{}", now); return err }},
		{"DeleteMap", func() error { return c.DeleteMap(ctx, "nope") }},
		{"GetRevision", func() error { _, err := c.GetRevision(ctx, "nope", 0); return err }},
		{"GetArtifact", func() error { _, err := c.GetArtifact(ctx, "nope"); return err }},
		{"UpdateArtifact", func() error { return c.UpdateArtifact(ctx, "nope", "a", "b", now) }},
		{"TouchArtifact", func() error { return c.TouchArtifact(ctx, "nope", now) }},
		{"DeleteArtifact", func() error { return c.DeleteArtifact(ctx, "nope") }},
		{"GetArtifactVersion", func() error { _, err := c.GetArtifactVersion(ctx, "nope", 1); return err }},
		{"RevokeToken", func() error { return c.RevokeToken(ctx, "nope", now) }},
		{"GetTokenByHash", func() error { _, err := c.GetTokenByHash(ctx, "nope"); return err }},
		{"GetTokenByName", func() error { _, err := c.GetTokenByName(ctx, "nope"); return err }},
		{"GetSession", func() error { _, err := c.GetSession(ctx, "nope"); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("%s missing row err = %v; want errors.Is(err, store.ErrNotFound)", tc.name, err)
			}
		})
	}

	// UpdateDraft uses ErrConflict even for an unknown map id (0 rows matched the WHERE clause).
	if _, err := c.UpdateDraft(ctx, "nope", "{}", 1, nil, now); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("UpdateDraft missing map err = %v; want ErrConflict", err)
	}
}

func TestTransactionRollbackAndCommit(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	now := fixedTime()

	seedProject(t, c, "prj_keep", "Original", now)

	boom := errors.New("force rollback")
	err := st.WithTx(ctx, func(tx *store.Conn) error {
		if err := tx.SetSetting(ctx, "in_tx", "yes"); err != nil {
			return err
		}
		if err := tx.UpdateProject(ctx, "prj_keep", "Mutated", "changed", "", now.Add(time.Hour)); err != nil {
			return err
		}
		if err := tx.InsertProject(ctx, store.Project{ID: "prj_tmp", Name: "Temp", CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.InsertMap(ctx, store.Map{
			ID: "map_tmp", ProjectID: "prj_keep", Major: 1, Title: "TempMap",
			DraftJSON: "{}", DraftRev: 1, DraftUpdatedAt: now, CreatedAt: now,
		}); err != nil {
			return err
		}
		// Visible inside the transaction.
		if p, err := tx.GetProject(ctx, "prj_tmp"); err != nil || p.Name != "Temp" {
			return errors.New("expected prj_tmp to be visible inside tx")
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx returned %v; want boom", err)
	}
	if _, ok, err := c.GetSetting(ctx, "in_tx"); err != nil || ok {
		t.Fatalf("setting survived rollback: ok=%v err=%v", ok, err)
	}
	if _, err := c.GetProject(ctx, "prj_tmp"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("inserted project survived rollback: err=%v", err)
	}
	if _, err := c.GetMap(ctx, "map_tmp"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("inserted map survived rollback: err=%v", err)
	}
	p, err := c.GetProject(ctx, "prj_keep")
	if err != nil || p.Name != "Original" || !p.UpdatedAt.Equal(now) {
		t.Fatalf("project update survived rollback: %+v err=%v", p, err)
	}

	// A successful transaction commits every write.
	if err := st.WithTx(ctx, func(tx *store.Conn) error {
		if err := tx.SetSetting(ctx, "committed", "1"); err != nil {
			return err
		}
		return tx.InsertMap(ctx, store.Map{
			ID: "map_ok", ProjectID: "prj_keep", Major: 1, Title: "OK",
			DraftJSON: "{}", DraftRev: 1, DraftUpdatedAt: now, CreatedAt: now,
		})
	}); err != nil {
		t.Fatalf("WithTx commit: %v", err)
	}
	if _, ok, _ := c.GetSetting(ctx, "committed"); !ok {
		t.Fatal("committed setting missing")
	}
	if _, err := c.GetMap(ctx, "map_ok"); err != nil {
		t.Fatalf("committed map missing: %v", err)
	}
}

func TestPersistenceAcrossReopenAndCascade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persist.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	ctx := context.Background()
	now := fixedTime()
	seedProject(t, st.C(), "prj_p", "Persisted", now)
	seedMap(t, st.C(), "prj_p", "map_p", 1)
	if err := st.C().InsertRevision(ctx, store.Revision{
		ID: "rev_p", MapID: "map_p", Minor: 0, SnapshotJSON: "{}", ChangesJSON: "{}",
		ChangelogMD: "md", PublishedBy: "user", PublishedAt: now,
	}); err != nil {
		t.Fatalf("InsertRevision: %v", err)
	}
	if err := st.C().InsertArtifact(ctx, store.Artifact{
		ID: "art_p", ProjectID: "prj_p", Kind: "ui", Name: "Screen", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertArtifact: %v", err)
	}
	if err := st.C().InsertArtifactVersion(ctx, store.ArtifactVersion{
		ID: "ver_p", ArtifactID: "art_p", Version: 1, Entry: "index.html", ZipPath: "/tmp/a.zip",
		ZipSize: 10, FileCount: 1, ManifestJSON: `{"files":[]}`, PublishedBy: "agent", PublishedAt: now,
	}); err != nil {
		t.Fatalf("InsertArtifactVersion: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st2, err := store.Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer st2.Close()
	c := st2.C()
	if p, err := c.GetProject(ctx, "prj_p"); err != nil || p.Name != "Persisted" {
		t.Fatalf("reopened GetProject = %+v, err=%v", p, err)
	}
	if r, err := c.GetRevision(ctx, "map_p", 0); err != nil || r.ChangelogMD != "md" {
		t.Fatalf("reopened GetRevision = %+v, err=%v", r, err)
	}
	if v, err := c.GetArtifactVersion(ctx, "art_p", 1); err != nil || v.ZipPath != "/tmp/a.zip" {
		t.Fatalf("reopened GetArtifactVersion = %+v, err=%v", v, err)
	}
	if err := st2.WithTx(ctx, func(tx *store.Conn) error {
		if err := tx.DeleteMap(ctx, "map_p"); err != nil {
			return err
		}
		// DeleteProject cascades to artifacts and versions.
		return tx.DeleteProject(ctx, "prj_p")
	}); err != nil {
		t.Fatalf("cascade tx: %v", err)
	}
	if _, err := c.GetArtifact(ctx, "art_p"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("artifact not cascaded: %v", err)
	}
	if _, err := c.GetArtifactVersion(ctx, "art_p", 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("artifact version not cascaded: %v", err)
	}
}
