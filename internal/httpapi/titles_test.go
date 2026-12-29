package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
)

// TestTitleInheritanceAPI covers creating a map without a title, switching a
// map between its own and the inherited title, and renaming an artifact.
func TestTitleInheritanceAPI(t *testing.T) {
	e := newHTTPEnv(t, nil)
	ctx := context.Background()
	loginClient(t, e)

	p, err := e.svc.CreateProject(ctx, service.ProjectInput{Name: "支付网关", Description: "测试项目"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	type mapBody struct {
		Map struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			OwnTitle string `json:"own_title"`
			DraftRev int    `json:"draft_rev"`
		} `json:"map"`
		Draft *mindmap.Tree `json:"draft"`
	}
	createdID := ""
	loadMap := func() mapBody {
		t.Helper()
		return doJSON[mapBody](t, e.client, http.MethodGet, e.url("/api/maps/"+createdID), nil, http.StatusOK, nil)
	}

	// Creating a map without a title inherits the project title.
	created := doJSON[struct {
		Map service.MapDTO `json:"map"`
	}](t, e.client, http.MethodPost, e.url("/api/projects/"+p.ID+"/maps"), map[string]string{}, http.StatusCreated, nil)
	if created.Map.Title != "支付网关" || created.Map.OwnTitle != "" {
		t.Fatalf("created map = %+v", created.Map)
	}
	createdID = created.Map.ID

	view := loadMap()
	if view.Map.Title != "支付网关" || view.Map.OwnTitle != "" {
		t.Fatalf("map view title = %q/%q", view.Map.Title, view.Map.OwnTitle)
	}
	if view.Draft == nil || view.Draft.Root.Text != "支付网关" {
		t.Fatalf("root node = %+v", view.Draft)
	}

	// A draft save with a title switches the map to its own title.
	doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+createdID+"/draft"), map[string]any{
		"base_rev": view.Map.DraftRev, "title": "接入流程", "tree": view.Draft,
	}, http.StatusOK, nil)
	view = loadMap()
	if view.Map.Title != "接入流程" || view.Map.OwnTitle != "接入流程" {
		t.Fatalf("own title = %q/%q", view.Map.Title, view.Map.OwnTitle)
	}

	// An empty title goes back to inheriting.
	doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+createdID+"/draft"), map[string]any{
		"base_rev": view.Map.DraftRev, "title": "", "tree": view.Draft,
	}, http.StatusOK, nil)
	view = loadMap()
	if view.Map.Title != "支付网关" || view.Map.OwnTitle != "" {
		t.Fatalf("inherited again = %q/%q", view.Map.Title, view.Map.OwnTitle)
	}

	// Artifacts: an unnamed publish inherits the project title and can be renamed.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, err := zw.Create("index.html")
	if err != nil {
		t.Fatalf("zip.Create: %v", err)
	}
	if _, err := w.Write([]byte("<h1>hi</h1>")); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	src := service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zipBuf.Bytes())}
	unnamed, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "", Source: src})
	if err != nil {
		t.Fatalf("PublishArtifact unnamed: %v", err)
	}
	if unnamed.Artifact.Name != "支付网关" || unnamed.Artifact.OwnName != "" {
		t.Fatalf("unnamed artifact = %+v", unnamed.Artifact)
	}
	if _, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "流程图", Source: src}); err != nil {
		t.Fatalf("PublishArtifact named: %v", err)
	}

	type artifactBody struct {
		Artifact service.ArtifactDTO `json:"artifact"`
	}
	patch := func(id string, body map[string]string, want int) artifactBody {
		t.Helper()
		return doJSON[artifactBody](t, e.client, http.MethodPatch, e.url("/api/artifacts/"+id), body, want, nil)
	}
	renamed := patch(unnamed.Artifact.ID, map[string]string{"name": "架构图", "description": "说明"}, http.StatusOK)
	if renamed.Artifact.Name != "架构图" || renamed.Artifact.OwnName != "架构图" || renamed.Artifact.Description != "说明" {
		t.Fatalf("renamed artifact = %+v", renamed.Artifact)
	}
	inherit := patch(unnamed.Artifact.ID, map[string]string{"name": "", "description": "说明"}, http.StatusOK)
	if inherit.Artifact.Name != "支付网关" || inherit.Artifact.OwnName != "" {
		t.Fatalf("inherited artifact = %+v", inherit.Artifact)
	}
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/artifacts/"+unnamed.Artifact.ID), map[string]string{"name": "流程图"}, http.StatusConflict, nil)
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/artifacts/"+unnamed.Artifact.ID), map[string]string{"name": strings.Repeat("名", 101)}, http.StatusBadRequest, nil)
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/artifacts/art_missing"), map[string]string{"name": "x"}, http.StatusNotFound, nil)
	expectStatus(t, e.anon, http.MethodPatch, e.url("/api/artifacts/"+unnamed.Artifact.ID), map[string]string{"name": "x"}, http.StatusUnauthorized, nil)

	// The detail view still reports the effective title.
	detail := doJSON[service.ArtifactView](t, e.client, http.MethodGet, e.url("/api/artifacts/"+unnamed.Artifact.ID), nil, http.StatusOK, nil)
	if detail.Artifact.Name != "支付网关" || detail.Artifact.OwnName != "" {
		t.Fatalf("artifact detail = %+v", detail.Artifact)
	}
}
