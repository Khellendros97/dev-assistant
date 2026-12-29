package httpapi_test

import (
	"net/http"
	"testing"
)

type collectionBody struct {
	Collection struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		ProjectCount int    `json:"project_count"`
	} `json:"collection"`
}

type projectBody struct {
	Project struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		CollectionID string `json:"collection_id"`
	} `json:"project"`
}

type collectionListBody struct {
	Collections []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		ProjectCount int    `json:"project_count"`
	} `json:"collections"`
}

func TestCollectionsAPI(t *testing.T) {
	e := newHTTPEnv(t, nil)

	// Unauthenticated access is rejected like every other /api route.
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/collections"), nil, http.StatusUnauthorized, nil)
	expectStatus(t, e.anon, http.MethodPost, e.url("/api/collections"), map[string]any{"name": "x"}, http.StatusUnauthorized, nil)

	loginClient(t, e)

	// An empty list is an array, not null.
	empty := doJSON[collectionListBody](t, e.client, http.MethodGet, e.url("/api/collections"), nil, http.StatusOK, nil)
	if empty.Collections == nil || len(empty.Collections) != 0 {
		t.Fatalf("empty collection list = %+v; want []", empty.Collections)
	}

	expectStatus(t, e.client, http.MethodPost, e.url("/api/collections"), map[string]any{"name": " "}, http.StatusBadRequest, nil)

	created := doJSON[collectionBody](t, e.client, http.MethodPost, e.url("/api/collections"),
		map[string]any{"name": "  内部系统 ", "description": "d"}, http.StatusCreated, nil)
	colID := created.Collection.ID
	if colID == "" || created.Collection.Name != "内部系统" || created.Collection.Description != "d" || created.Collection.ProjectCount != 0 {
		t.Fatalf("created collection = %+v", created.Collection)
	}
	expectStatus(t, e.client, http.MethodPost, e.url("/api/collections"), map[string]any{"name": "内部系统"}, http.StatusConflict, nil)

	// A project can be created inside a collection.
	proj := doJSON[projectBody](t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "P1", "collection_id": colID}, http.StatusCreated, nil)
	if proj.Project.ID == "" || proj.Project.CollectionID != colID {
		t.Fatalf("project created in collection = %+v", proj.Project)
	}
	expectStatus(t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "P2", "collection_id": "col_missing"}, http.StatusNotFound, nil)

	proj2 := doJSON[projectBody](t, e.client, http.MethodPost, e.url("/api/projects"),
		map[string]any{"name": "P3"}, http.StatusCreated, nil)
	if proj2.Project.CollectionID != "" {
		t.Fatalf("project without collection has collection_id %q", proj2.Project.CollectionID)
	}

	list := doJSON[collectionListBody](t, e.client, http.MethodGet, e.url("/api/collections"), nil, http.StatusOK, nil)
	if len(list.Collections) != 1 || list.Collections[0].ID != colID || list.Collections[0].ProjectCount != 1 {
		t.Fatalf("collection list = %+v", list.Collections)
	}

	// PATCH moves a project; an omitted collection_id keeps the current one.
	moved := doJSON[projectBody](t, e.client, http.MethodPatch, e.url("/api/projects/"+proj2.Project.ID),
		map[string]any{"name": "P3", "description": "", "collection_id": colID}, http.StatusOK, nil)
	if moved.Project.CollectionID != colID {
		t.Fatalf("moved project = %+v; want collection %s", moved.Project, colID)
	}
	kept := doJSON[projectBody](t, e.client, http.MethodPatch, e.url("/api/projects/"+proj2.Project.ID),
		map[string]any{"name": "P3 改名", "description": ""}, http.StatusOK, nil)
	if kept.Project.Name != "P3 改名" || kept.Project.CollectionID != colID {
		t.Fatalf("renamed project = %+v; want collection %s", kept.Project, colID)
	}
	removed := doJSON[projectBody](t, e.client, http.MethodPatch, e.url("/api/projects/"+proj2.Project.ID),
		map[string]any{"name": "P3 改名", "description": "", "collection_id": ""}, http.StatusOK, nil)
	if removed.Project.CollectionID != "" {
		t.Fatalf("project removed from collection = %+v", removed.Project)
	}
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/projects/"+proj2.Project.ID),
		map[string]any{"name": "P3 改名", "collection_id": "col_missing"}, http.StatusNotFound, nil)

	renamed := doJSON[collectionBody](t, e.client, http.MethodPatch, e.url("/api/collections/"+colID),
		map[string]any{"name": "内部系统 v2", "description": "d2"}, http.StatusOK, nil)
	if renamed.Collection.Name != "内部系统 v2" || renamed.Collection.Description != "d2" || renamed.Collection.ProjectCount != 1 {
		t.Fatalf("renamed collection = %+v", renamed.Collection)
	}
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/collections/col_missing"),
		map[string]any{"name": "x"}, http.StatusNotFound, nil)
	other := doJSON[collectionBody](t, e.client, http.MethodPost, e.url("/api/collections"),
		map[string]any{"name": "客户项目"}, http.StatusCreated, nil)
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/collections/"+colID),
		map[string]any{"name": "客户项目"}, http.StatusConflict, nil)

	// Deleting a collection keeps its projects and ungroups them.
	doJSON[struct{}](t, e.client, http.MethodDelete, e.url("/api/collections/"+colID), nil, http.StatusNoContent, nil)
	detail := doJSON[struct {
		Project struct {
			CollectionID string `json:"collection_id"`
		} `json:"project"`
	}](t, e.client, http.MethodGet, e.url("/api/projects/"+proj.Project.ID), nil, http.StatusOK, nil)
	if detail.Project.CollectionID != "" {
		t.Fatalf("project after collection delete has collection_id %q", detail.Project.CollectionID)
	}
	expectStatus(t, e.client, http.MethodDelete, e.url("/api/collections/"+colID), nil, http.StatusNotFound, nil)

	list = doJSON[collectionListBody](t, e.client, http.MethodGet, e.url("/api/collections"), nil, http.StatusOK, nil)
	if len(list.Collections) != 1 || list.Collections[0].ID != other.Collection.ID {
		t.Fatalf("collection list after delete = %+v", list.Collections)
	}
}
