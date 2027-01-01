package service_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"dev-assistant/internal/service"
)

// TestTitleInheritance covers maps and artifacts that carry their own title
// and those that fall back to the project title.
func TestTitleInheritance(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "支付网关")

	// A map without a title inherits the project title, and so does its root node.
	inherit, err := e.svc.CreateMap(ctx, p.ID, service.CreateMapInput{})
	if err != nil {
		t.Fatalf("CreateMap without title: %v", err)
	}
	if inherit.Title != "支付网关" || inherit.OwnTitle != "" {
		t.Fatalf("inherited map = %q/%q; want 支付网关 and an empty own title", inherit.Title, inherit.OwnTitle)
	}
	view, err := e.svc.GetMap(ctx, inherit.ID)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	if view.Map.Title != "支付网关" || view.Map.OwnTitle != "" {
		t.Fatalf("GetMap title = %q/%q", view.Map.Title, view.Map.OwnTitle)
	}
	if view.Draft.Root.Text != "支付网关" {
		t.Fatalf("root text = %q; want the project title", view.Draft.Root.Text)
	}

	// A map with its own title keeps it.
	own := createTestMap(t, e, p.ID, "接入流程")
	if own.Title != "接入流程" || own.OwnTitle != "接入流程" {
		t.Fatalf("own map = %q/%q", own.Title, own.OwnTitle)
	}
	ownView, err := e.svc.GetMap(ctx, own.ID)
	if err != nil {
		t.Fatalf("GetMap own: %v", err)
	}
	if ownView.Draft.Root.Text != "接入流程" {
		t.Fatalf("own root text = %q", ownView.Draft.Root.Text)
	}

	// The list reports effective titles.
	maps, err := e.svc.ListMaps(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListMaps: %v", err)
	}
	titles := map[string]string{}
	for _, m := range maps {
		titles[m.ID] = m.Title
	}
	if titles[inherit.ID] != "支付网关" || titles[own.ID] != "接入流程" {
		t.Fatalf("ListMaps titles = %v", titles)
	}

	// Saving a draft with an empty title goes back to inheriting.
	if _, err := e.svc.SaveDraft(ctx, own.ID, service.SaveDraftInput{
		BaseRev: ownView.Map.DraftRev, Title: strptr(""), Tree: ownView.Draft,
	}); err != nil {
		t.Fatalf("SaveDraft empty title: %v", err)
	}
	ownView, err = e.svc.GetMap(ctx, own.ID)
	if err != nil {
		t.Fatalf("GetMap after SaveDraft: %v", err)
	}
	if ownView.Map.Title != "支付网关" || ownView.Map.OwnTitle != "" {
		t.Fatalf("after empty title = %q/%q", ownView.Map.Title, ownView.Map.OwnTitle)
	}

	// Renaming the project moves every inherited title along.
	if _, err := e.svc.UpdateProject(ctx, p.ID, service.ProjectInput{Name: "支付网关 v2", Description: "测试项目"}); err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	view, err = e.svc.GetMap(ctx, inherit.ID)
	if err != nil {
		t.Fatalf("GetMap after rename: %v", err)
	}
	if view.Map.Title != "支付网关 v2" {
		t.Fatalf("title after project rename = %q", view.Map.Title)
	}

	// The agent change list, the inbox and collaboration links use the effective title.
	if _, err := e.svc.Publish(ctx, inherit.ID, "首版", "user"); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	seen := false
	inbox, err := e.svc.Inbox(ctx)
	if err != nil {
		t.Fatalf("Inbox: %v", err)
	}
	for _, r := range inbox.UnackedRevisions {
		if r.MapID == inherit.ID {
			seen = true
			if r.MapTitle != "支付网关 v2" {
				t.Fatalf("Inbox map title = %q", r.MapTitle)
			}
		}
	}
	if !seen {
		t.Fatalf("Inbox did not report the unacked revision")
	}
	// Reading the changes as the agent marks them as read, so it comes after the inbox.
	changes, err := e.svc.AgentChanges(ctx, p.ID, "", nil)
	if err != nil {
		t.Fatalf("AgentChanges: %v", err)
	}
	seen = false
	for _, mc := range changes {
		if mc.MapID == inherit.ID {
			seen = true
			if mc.Title != "支付网关 v2" {
				t.Fatalf("AgentChanges title = %q", mc.Title)
			}
		}
	}
	if !seen {
		t.Fatalf("AgentChanges did not report the published map")
	}
	_, secret, err := e.svc.CreateShareLink(ctx, p.ID, "qa", "协作")
	if err != nil {
		t.Fatalf("CreateShareLink: %v", err)
	}
	overview, err := e.svc.ShareOverview(ctx, secret)
	if err != nil {
		t.Fatalf("ShareOverview: %v", err)
	}
	for _, m := range overview.Maps {
		if m.ID == inherit.ID && m.Title != "支付网关 v2" {
			t.Fatalf("ShareOverview title = %q", m.Title)
		}
	}
	shared, err := e.svc.ShareMap(ctx, secret, inherit.ID)
	if err != nil {
		t.Fatalf("ShareMap: %v", err)
	}
	if shared.Map.Title != "支付网关 v2" {
		t.Fatalf("ShareMap title = %q", shared.Map.Title)
	}

	// Artifacts: an empty name inherits the project title, and every unnamed
	// publish of the same kind adds a version to the same artifact.
	zipBytes := makeZipBytes(t, map[string]string{"index.html": "<h1>hi</h1>"})
	src := service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zipBytes)}
	first, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "", Source: src})
	if err != nil {
		t.Fatalf("PublishArtifact unnamed: %v", err)
	}
	if first.Artifact.Name != "支付网关 v2" || first.Artifact.OwnName != "" || !first.Created {
		t.Fatalf("unnamed artifact = %+v", first.Artifact)
	}
	second, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "  ", Source: src})
	if err != nil {
		t.Fatalf("PublishArtifact unnamed again: %v", err)
	}
	if second.Created || second.Artifact.ID != first.Artifact.ID || second.Version.Version != 2 {
		t.Fatalf("second unnamed publish = %+v v%d", second.Artifact, second.Version.Version)
	}
	artView, err := e.svc.GetArtifact(ctx, first.Artifact.ID)
	if err != nil {
		t.Fatalf("GetArtifact: %v", err)
	}
	if artView.Artifact.Name != "支付网关 v2" || artView.Artifact.OwnName != "" || artView.Artifact.VersionCount != 2 {
		t.Fatalf("GetArtifact = %+v", artView.Artifact)
	}
	arts, err := e.svc.ListArtifacts(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(arts) != 1 || arts[0].Name != "支付网关 v2" || arts[0].OwnName != "" {
		t.Fatalf("ListArtifacts = %+v", arts)
	}
	_, fileName, err := e.svc.DownloadZip(ctx, first.Artifact.ID, 1)
	if err != nil || fileName != "支付网关 v2-v1.zip" {
		t.Fatalf("DownloadZip name = %q, %v", fileName, err)
	}

	// Renaming an artifact: own title, back to inheriting, conflicts and errors.
	// The flowchart kind has no unnamed artifact yet, so it can go back to inheriting.
	named, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "架构图", Kind: "flowchart", Source: src})
	if err != nil {
		t.Fatalf("PublishArtifact named: %v", err)
	}
	upd, err := e.svc.UpdateArtifact(ctx, named.Artifact.ID, service.ArtifactInput{Name: "总览图", Description: "说明"})
	if err != nil || upd.Name != "总览图" || upd.OwnName != "总览图" || upd.Description != "说明" || upd.VersionCount != 1 {
		t.Fatalf("UpdateArtifact own = %+v, %v", upd, err)
	}
	upd, err = e.svc.UpdateArtifact(ctx, named.Artifact.ID, service.ArtifactInput{Name: "", Description: "说明"})
	if err != nil || upd.Name != "支付网关 v2" || upd.OwnName != "" {
		t.Fatalf("UpdateArtifact inherit = %+v, %v", upd, err)
	}
	if _, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "流程图", Kind: "flowchart", Source: src}); err != nil {
		t.Fatalf("PublishArtifact flow: %v", err)
	}
	_, err = e.svc.UpdateArtifact(ctx, named.Artifact.ID, service.ArtifactInput{Name: "流程图", Description: "说明"})
	mustStatus(t, err, http.StatusConflict)
	still, err := e.svc.GetArtifact(ctx, named.Artifact.ID)
	if err != nil || still.Artifact.Name != "支付网关 v2" {
		t.Fatalf("rejected rename changed the artifact: %+v, %v", still.Artifact, err)
	}
	// An architecture artifact cannot inherit while an unnamed one exists.
	other, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "部署图", Source: src})
	if err != nil {
		t.Fatalf("PublishArtifact deploy: %v", err)
	}
	_, err = e.svc.UpdateArtifact(ctx, other.Artifact.ID, service.ArtifactInput{Name: "", Description: "说明"})
	mustStatus(t, err, http.StatusConflict)
	still, err = e.svc.GetArtifact(ctx, other.Artifact.ID)
	if err != nil || still.Artifact.Name != "部署图" {
		t.Fatalf("rejected inherit changed the artifact: %+v, %v", still.Artifact, err)
	}
	_, err = e.svc.UpdateArtifact(ctx, named.Artifact.ID, service.ArtifactInput{Name: strings.Repeat("名", 101)})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.UpdateArtifact(ctx, "art_missing", service.ArtifactInput{Name: "x"})
	mustStatus(t, err, http.StatusNotFound)
}
