package service_test

import (
	"context"
	"net/http"
	"testing"

	"dev-assistant/internal/service"
)

func TestCollectionsAndProjectGrouping(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	if list, err := e.svc.ListCollections(ctx); err != nil || len(list) != 0 {
		t.Fatalf("ListCollections on empty database = %+v err=%v", list, err)
	}

	_, err := e.svc.CreateCollection(ctx, service.CollectionInput{Name: "   "})
	mustStatus(t, err, http.StatusBadRequest)

	a, err := e.svc.CreateCollection(ctx, service.CollectionInput{Name: "  内部系统 ", Description: "d"})
	if err != nil || a.Name != "内部系统" || a.ID == "" || a.ProjectCount != 0 {
		t.Fatalf("CreateCollection = %+v err=%v", a, err)
	}
	_, err = e.svc.CreateCollection(ctx, service.CollectionInput{Name: "内部系统"})
	mustStatus(t, err, http.StatusConflict)

	b, err := e.svc.CreateCollection(ctx, service.CollectionInput{Name: "客户项目"})
	if err != nil {
		t.Fatalf("CreateCollection(b): %v", err)
	}

	// A project can be created directly inside a collection.
	p, err := e.svc.CreateProject(ctx, service.ProjectInput{Name: "P1", Description: "d", CollectionID: strptr(a.ID)})
	if err != nil || p.CollectionID != a.ID {
		t.Fatalf("CreateProject in collection = %+v err=%v", p, err)
	}
	_, err = e.svc.CreateProject(ctx, service.ProjectInput{Name: "P2", CollectionID: strptr("col_missing")})
	mustStatus(t, err, http.StatusNotFound)

	p2 := createTestProject(t, e, "P3")
	if p2.CollectionID != "" {
		t.Fatalf("project without collection has collection_id %q", p2.CollectionID)
	}

	list, err := e.svc.ListCollections(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListCollections = %+v err=%v; want 2", list, err)
	}
	counts := map[string]int{list[0].ID: list[0].ProjectCount, list[1].ID: list[1].ProjectCount}
	if counts[a.ID] != 1 || counts[b.ID] != 0 {
		t.Fatalf("project counts = %v; want %s=1 %s=0", counts, a.ID, b.ID)
	}

	// Moving a project does not count as project activity.
	moved, err := e.svc.UpdateProject(ctx, p2.ID, service.ProjectInput{Name: p2.Name, Description: p2.Description, CollectionID: strptr(b.ID)})
	if err != nil || moved.CollectionID != b.ID || !moved.UpdatedAt.Equal(p2.UpdatedAt) {
		t.Fatalf("move project = %+v err=%v; want collection %s and unchanged updated_at", moved, err, b.ID)
	}

	// An omitted collection_id keeps the current collection.
	same, err := e.svc.UpdateProject(ctx, p2.ID, service.ProjectInput{Name: p2.Name, Description: p2.Description})
	if err != nil || same.CollectionID != b.ID {
		t.Fatalf("update without collection_id = %+v err=%v", same, err)
	}

	// Renaming keeps the collection.
	renamed, err := e.svc.UpdateProject(ctx, p2.ID, service.ProjectInput{Name: "P3 改名", Description: p2.Description})
	if err != nil || renamed.Name != "P3 改名" || renamed.CollectionID != b.ID {
		t.Fatalf("rename = %+v err=%v", renamed, err)
	}

	// An empty collection_id removes the project from its collection.
	removed, err := e.svc.UpdateProject(ctx, p2.ID, service.ProjectInput{Name: renamed.Name, Description: p2.Description, CollectionID: strptr("")})
	if err != nil || removed.CollectionID != "" {
		t.Fatalf("remove from collection = %+v err=%v", removed, err)
	}
	_, err = e.svc.UpdateProject(ctx, p2.ID, service.ProjectInput{Name: "x", CollectionID: strptr("col_missing")})
	mustStatus(t, err, http.StatusNotFound)

	upd, err := e.svc.UpdateCollection(ctx, a.ID, service.CollectionInput{Name: "内部系统 v2", Description: "d2"})
	if err != nil || upd.Name != "内部系统 v2" || upd.Description != "d2" || upd.ProjectCount != 1 {
		t.Fatalf("UpdateCollection = %+v err=%v", upd, err)
	}
	if _, err = e.svc.UpdateCollection(ctx, a.ID, service.CollectionInput{Name: "内部系统 v2", Description: "d2"}); err != nil {
		t.Fatalf("UpdateCollection with its own name: %v", err)
	}
	_, err = e.svc.UpdateCollection(ctx, a.ID, service.CollectionInput{Name: "客户项目"})
	mustStatus(t, err, http.StatusConflict)
	_, err = e.svc.UpdateCollection(ctx, "col_missing", service.CollectionInput{Name: "x"})
	mustStatus(t, err, http.StatusNotFound)

	// Deleting a collection keeps its projects and ungroups them.
	if err := e.svc.DeleteCollection(ctx, a.ID); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	detail, err := e.svc.GetProject(ctx, p.ID)
	if err != nil || detail.Project.CollectionID != "" {
		t.Fatalf("project after collection delete = %+v err=%v", detail, err)
	}
	mustStatus(t, e.svc.DeleteCollection(ctx, a.ID), http.StatusNotFound)

	if list, err = e.svc.ListCollections(ctx); err != nil || len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("ListCollections after delete = %+v err=%v", list, err)
	}
}
