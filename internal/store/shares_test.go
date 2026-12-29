package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"dev-assistant/internal/store"
)

// TestShareLinks covers the collaboration link rows: unique token hashes, the
// project foreign key, listing order and one-shot revocation.
func TestShareLinks(t *testing.T) {
	st, _ := openStore(t)
	ctx := context.Background()
	c := st.C()
	now := fixedTime()
	week := 7 * 24 * time.Hour

	seedProject(t, c, "prj_a", "Alpha", now)
	seedProject(t, c, "prj_b", "Beta", now)

	link := store.ShareLink{
		ID: "shr_a", ProjectID: "prj_a", TokenHash: "hash_a", TokenPrefix: "sl_abcdefgh",
		Note: "给客户确认", CreatedAt: now, ExpiresAt: now.Add(week),
	}
	if err := c.InsertShareLink(ctx, link); err != nil {
		t.Fatalf("InsertShareLink: %v", err)
	}
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_dup", ProjectID: "prj_b", TokenHash: "hash_a", TokenPrefix: "sl_abcdefgh",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err == nil {
		t.Fatal("InsertShareLink accepted a duplicate token hash")
	}
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_orphan", ProjectID: "prj_missing", TokenHash: "hash_orphan", TokenPrefix: "sl_orphan00",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err == nil {
		t.Fatal("InsertShareLink accepted an unknown project")
	}

	got, err := c.GetShareLink(ctx, "shr_a")
	if err != nil || got.ProjectID != "prj_a" || got.TokenHash != "hash_a" || got.TokenPrefix != "sl_abcdefgh" ||
		got.Note != "给客户确认" || got.RevokedAt != nil || !got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(week)) {
		t.Fatalf("GetShareLink = %+v err=%v", got, err)
	}
	byHash, err := c.GetShareLinkByHash(ctx, "hash_a")
	if err != nil || byHash.ID != "shr_a" {
		t.Fatalf("GetShareLinkByHash = %+v err=%v", byHash, err)
	}
	if _, err := c.GetShareLink(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetShareLink(nope) err = %v; want ErrNotFound", err)
	}
	if _, err := c.GetShareLinkByHash(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetShareLinkByHash(nope) err = %v; want ErrNotFound", err)
	}

	// Listing is scoped to the project and newest first.
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_old", ProjectID: "prj_a", TokenHash: "hash_old", TokenPrefix: "sl_oldoldol",
		CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(week - time.Hour),
	}); err != nil {
		t.Fatalf("InsertShareLink(old): %v", err)
	}
	if err := c.InsertShareLink(ctx, store.ShareLink{
		ID: "shr_b", ProjectID: "prj_b", TokenHash: "hash_b", TokenPrefix: "sl_bbbbbbbb",
		CreatedAt: now, ExpiresAt: now.Add(week),
	}); err != nil {
		t.Fatalf("InsertShareLink(other project): %v", err)
	}
	list, err := c.ListShareLinks(ctx, "prj_a")
	if err != nil || len(list) != 2 || list[0].ID != "shr_a" || list[1].ID != "shr_old" {
		t.Fatalf("ListShareLinks = %+v err=%v; want [shr_a shr_old]", list, err)
	}
	if empty, err := c.ListShareLinks(ctx, "prj_none"); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("ListShareLinks(empty) = %+v err=%v; want empty slice", empty, err)
	}

	// A link can be revoked once.
	revokedAt := now.Add(time.Minute)
	if err := c.RevokeShareLink(ctx, "shr_a", revokedAt); err != nil {
		t.Fatalf("RevokeShareLink: %v", err)
	}
	if got, _ = c.GetShareLink(ctx, "shr_a"); got.RevokedAt == nil || !got.RevokedAt.Equal(revokedAt) {
		t.Fatalf("revoked link = %+v; want revoked_at %s", got, revokedAt)
	}
	if err := c.RevokeShareLink(ctx, "shr_a", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RevokeShareLink twice err = %v; want ErrNotFound", err)
	}
	if err := c.RevokeShareLink(ctx, "nope", now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RevokeShareLink(nope) err = %v; want ErrNotFound", err)
	}

	// Deleting the project removes its links and leaves other projects alone.
	if err := c.DeleteProject(ctx, "prj_a"); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := c.GetShareLink(ctx, "shr_old"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("link after project delete err = %v; want ErrNotFound", err)
	}
	if _, err := c.GetShareLink(ctx, "shr_b"); err != nil {
		t.Fatalf("link of another project removed: %v", err)
	}
}
