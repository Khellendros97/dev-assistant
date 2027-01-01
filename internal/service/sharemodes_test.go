package service_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
)

// publishTestArtifact stores a one-file artifact as the owner and returns the
// publish result.
func publishTestArtifact(t *testing.T, e *testEnv, projectID, name string) *service.PublishArtifactResult {
	t.Helper()
	zip := makeZipBytes(t, map[string]string{"index.html": "<html><body>" + name + "</body></html>"})
	res, err := e.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
		ProjectID: projectID, Name: name, Kind: "doc", PublishedBy: "user",
		Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zip)},
	})
	if err != nil {
		t.Fatalf("PublishArtifact(%s): %v", name, err)
	}
	return res
}

// TestShareModes covers the three collaboration modes of a project link: a
// question-only link may only answer, a read-only link may browse but not
// write, and a read-write link may edit everything inside the shared project
// but nothing outside it.
func TestShareModes(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "模式项目")
	other := createTestProject(t, e, "范围外项目")
	m := createTestMap(t, e, p.ID, "需求")
	om := createTestMap(t, e, other.ID, "别的")
	art := publishTestArtifact(t, e, p.ID, "方案")
	otherArt := publishTestArtifact(t, e, other.ID, "外部方案")

	// A mode outside the three known ones is rejected.
	_, _, err := e.svc.CreateShareLink(ctx, p.ID, "admin", "")
	mustStatus(t, err, http.StatusBadRequest)

	// The owner adds a question so the question-only link has something to
	// answer.
	view, err := e.svc.GetMap(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	ids, rev, err := e.svc.AddNodes(ctx, m.ID, view.Draft.Root.ID, []mindmap.NodeSpec{
		{Type: mindmap.TypeQuestion, Text: "是否上线？", Options: []string{"是", "否"}},
	})
	if err != nil || len(ids) != 1 {
		t.Fatalf("AddNodes = (ids=%v, err=%v)", ids, err)
	}
	qid := ids[0]

	// --- question-only link ---
	qa, qaSecret, err := e.svc.CreateShareLink(ctx, p.ID, "", "问答")
	if err != nil || qa.Mode != "qa" || qa.Scope != "project" || qa.ProjectID != p.ID || !qa.Active {
		t.Fatalf("CreateShareLink(qa) = %+v err=%v", qa, err)
	}
	ov, err := e.svc.ShareOverview(ctx, qaSecret)
	if err != nil || ov.Mode != "qa" || ov.CanWrite || ov.CanGetMCP || ov.Project == nil || ov.Project.ID != p.ID ||
		len(ov.Projects) != 1 || len(ov.Projects[0].Maps) != 1 || len(ov.Projects[0].Artifacts) != 0 {
		t.Fatalf("qa ShareOverview = %+v err=%v", ov, err)
	}
	// It cannot browse maps or artifacts, and cannot write.
	_, err = e.svc.ShareGetMap(ctx, qaSecret, m.ID)
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareListMaps(ctx, qaSecret, p.ID)
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareListArtifacts(ctx, qaSecret, p.ID)
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareSaveDraft(ctx, qaSecret, m.ID, service.SaveDraftInput{BaseRev: rev})
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.SharePublishMap(ctx, qaSecret, m.ID, "越权发布")
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ListShareTokens(ctx, qaSecret)
	mustStatus(t, err, http.StatusForbidden)
	_, _, err = e.svc.CreateShareToken(ctx, qaSecret, "令牌")
	mustStatus(t, err, http.StatusForbidden)
	// Answering is still allowed.
	if _, err := e.svc.SubmitShareAnswers(ctx, qaSecret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: qid, Answer: "是"}},
	}); err != nil {
		t.Fatalf("SubmitShareAnswers(qa): %v", err)
	}

	// --- read-only link ---
	ro, roSecret, err := e.svc.CreateShareLink(ctx, p.ID, "readonly", "只读")
	if err != nil || ro.Mode != "readonly" {
		t.Fatalf("CreateShareLink(readonly) = %+v err=%v", ro, err)
	}
	ov, err = e.svc.ShareOverview(ctx, roSecret)
	if err != nil || ov.Mode != "readonly" || ov.CanWrite || ov.CanGetMCP || len(ov.Projects) != 1 ||
		len(ov.Projects[0].Artifacts) != 1 || ov.Projects[0].Artifacts[0].ID != art.Artifact.ID {
		t.Fatalf("readonly ShareOverview = %+v err=%v", ov, err)
	}
	if _, err := e.svc.ShareGetMap(ctx, roSecret, m.ID); err != nil {
		t.Fatalf("ShareGetMap(readonly): %v", err)
	}
	if maps, err := e.svc.ShareListMaps(ctx, roSecret, p.ID); err != nil || len(maps) != 1 || maps[0].ID != m.ID {
		t.Fatalf("ShareListMaps(readonly) = %+v err=%v", maps, err)
	}
	if list, err := e.svc.ShareListArtifacts(ctx, roSecret, p.ID); err != nil || len(list) != 1 {
		t.Fatalf("ShareListArtifacts(readonly) = %+v err=%v", list, err)
	}
	if _, err := e.svc.ShareGetArtifact(ctx, roSecret, art.Artifact.ID); err != nil {
		t.Fatalf("ShareGetArtifact(readonly): %v", err)
	}
	if url, exp, err := e.svc.ShareRenderURL(ctx, roSecret, art.Artifact.ID, art.Version.Version, ""); err != nil || url == "" || exp.IsZero() {
		t.Fatalf("ShareRenderURL(readonly) = (%q, %v, %v)", url, exp, err)
	}
	if file, name, err := e.svc.ShareDownloadZip(ctx, roSecret, art.Artifact.ID, art.Version.Version); err != nil || file == "" || name == "" {
		t.Fatalf("ShareDownloadZip(readonly) = (%q, %q, %v)", file, name, err)
	}
	// Everything outside the link is reported as missing.
	_, err = e.svc.ShareGetMap(ctx, roSecret, om.ID)
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareListMaps(ctx, roSecret, other.ID)
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareGetArtifact(ctx, roSecret, otherArt.Artifact.ID)
	mustStatus(t, err, http.StatusNotFound)
	// A read-only link cannot write anything, and cannot answer.
	_, err = e.svc.SubmitShareAnswers(ctx, roSecret, m.ID, service.ShareAnswersInput{
		BaseRev: rev, Answers: []service.ShareAnswer{{NodeID: qid, Answer: "否"}},
	})
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareSaveDraft(ctx, roSecret, m.ID, service.SaveDraftInput{BaseRev: rev})
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.SharePublishMap(ctx, roSecret, m.ID, "越权发布")
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareCreateMap(ctx, roSecret, p.ID, service.CreateMapInput{Title: "新导图"})
	mustStatus(t, err, http.StatusForbidden)
	err = e.svc.ShareDeleteMap(ctx, roSecret, m.ID)
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ShareUpdateArtifact(ctx, roSecret, art.Artifact.ID, service.ArtifactInput{Name: "改名"})
	mustStatus(t, err, http.StatusForbidden)
	err = e.svc.ShareDeleteArtifact(ctx, roSecret, art.Artifact.ID)
	mustStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ListShareTokens(ctx, roSecret)
	mustStatus(t, err, http.StatusForbidden)

	// --- read-write link ---
	rw, rwSecret, err := e.svc.CreateShareLink(ctx, p.ID, "readwrite", "读写")
	if err != nil || rw.Mode != "readwrite" {
		t.Fatalf("CreateShareLink(readwrite) = %+v err=%v", rw, err)
	}
	ov, err = e.svc.ShareOverview(ctx, rwSecret)
	if err != nil || ov.Mode != "readwrite" || !ov.CanWrite || !ov.CanGetMCP {
		t.Fatalf("readwrite ShareOverview = %+v err=%v", ov, err)
	}
	cur, err := e.svc.GetMap(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetMap after answers: %v", err)
	}
	rev = cur.Map.DraftRev
	rv, err := e.svc.ShareGetMap(ctx, rwSecret, m.ID)
	if err != nil || rv.Draft == nil || rv.Map.DraftRev != rev {
		t.Fatalf("ShareGetMap(readwrite) = %+v err=%v", rv, err)
	}
	meta, err := e.svc.ShareSaveDraft(ctx, rwSecret, m.ID, service.SaveDraftInput{BaseRev: rv.Map.DraftRev, Tree: rv.Draft})
	if err != nil || meta.DraftRev != rv.Map.DraftRev+1 {
		t.Fatalf("ShareSaveDraft = %+v err=%v", meta, err)
	}
	res, err := e.svc.SharePublishMap(ctx, rwSecret, m.ID, "协作者发布")
	if err != nil || res.Revision.PublishedBy != "user" || res.Revision.Note != "协作者发布" {
		t.Fatalf("SharePublishMap = %+v err=%v", res, err)
	}
	if revs, err := e.svc.ShareListRevisions(ctx, rwSecret, m.ID); err != nil || len(revs) != 1 {
		t.Fatalf("ShareListRevisions = %+v err=%v", revs, err)
	}
	if detail, err := e.svc.ShareGetRevision(ctx, rwSecret, m.ID, res.Revision.Minor); err != nil || detail.Snapshot == nil {
		t.Fatalf("ShareGetRevision = %+v err=%v", detail, err)
	}
	if _, err := e.svc.ShareChanges(ctx, rwSecret, m.ID, nil); err != nil {
		t.Fatalf("ShareChanges: %v", err)
	}
	if _, err := e.svc.SharePreviewChangelog(ctx, rwSecret, m.ID); err != nil {
		t.Fatalf("SharePreviewChangelog: %v", err)
	}
	if _, err := e.svc.ShareRestore(ctx, rwSecret, m.ID, res.Revision.Minor); err != nil {
		t.Fatalf("ShareRestore: %v", err)
	}
	// New maps and artifact edits are allowed inside the project.
	nm, err := e.svc.ShareCreateMap(ctx, rwSecret, p.ID, service.CreateMapInput{Title: "协作者导图"})
	if err != nil || nm.ID == "" {
		t.Fatalf("ShareCreateMap = %+v err=%v", nm, err)
	}
	updated, err := e.svc.ShareUpdateArtifact(ctx, rwSecret, art.Artifact.ID, service.ArtifactInput{Name: "方案 v2", Description: "由协作者改名"})
	if err != nil || updated.Name != "方案 v2" || updated.Description != "由协作者改名" {
		t.Fatalf("ShareUpdateArtifact = %+v err=%v", updated, err)
	}
	// Writes outside the link are reported as missing.
	_, err = e.svc.ShareCreateMap(ctx, rwSecret, other.ID, service.CreateMapInput{Title: "越权导图"})
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareSaveDraft(ctx, rwSecret, om.ID, service.SaveDraftInput{BaseRev: 1})
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareUpdateArtifact(ctx, rwSecret, otherArt.Artifact.ID, service.ArtifactInput{Name: "越权"})
	mustStatus(t, err, http.StatusNotFound)
	// Deleting inside the link works, and the map is gone afterwards.
	if err := e.svc.ShareDeleteMap(ctx, rwSecret, nm.ID); err != nil {
		t.Fatalf("ShareDeleteMap: %v", err)
	}
	_, err = e.svc.ShareGetMap(ctx, rwSecret, nm.ID)
	mustStatus(t, err, http.StatusNotFound)
	if err := e.svc.ShareDeleteArtifact(ctx, rwSecret, art.Artifact.ID); err != nil {
		t.Fatalf("ShareDeleteArtifact: %v", err)
	}
	_, err = e.svc.ShareGetArtifact(ctx, rwSecret, art.Artifact.ID)
	mustStatus(t, err, http.StatusNotFound)
}

// TestShareTokens covers the MCP tokens a collaborator of a read-write link
// may issue for itself: they are bound to the link, capped, and stop working
// once the token or the link is revoked.
func TestShareTokens(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "令牌项目")
	rw, rwSecret, err := e.svc.CreateShareLink(ctx, p.ID, "readwrite", "")
	if err != nil {
		t.Fatalf("CreateShareLink(readwrite): %v", err)
	}
	_, roSecret, err := e.svc.CreateShareLink(ctx, p.ID, "readonly", "")
	if err != nil {
		t.Fatalf("CreateShareLink(readonly): %v", err)
	}

	// Only a read-write link may hand out tokens.
	_, err = e.svc.ListShareTokens(ctx, roSecret)
	mustStatus(t, err, http.StatusForbidden)
	_, _, err = e.svc.CreateShareToken(ctx, roSecret, "令牌")
	mustStatus(t, err, http.StatusForbidden)
	err = e.svc.RevokeShareToken(ctx, roSecret, "stk_missing")
	mustStatus(t, err, http.StatusForbidden)

	dto, secret, err := e.svc.CreateShareToken(ctx, rwSecret, "  我的令牌 ")
	if err != nil || dto.Name != "我的令牌" || !strings.HasPrefix(secret, "st_") || dto.ExpiresAt == nil ||
		!dto.ExpiresAt.Equal(rw.ExpiresAt) || dto.RevokedAt != nil {
		t.Fatalf("CreateShareToken = %+v secret=%q err=%v", dto, secret, err)
	}
	if !strings.HasPrefix(secret, dto.Prefix) || dto.Prefix == "" {
		t.Fatalf("prefix %q is not the start of the secret", dto.Prefix)
	}
	_, _, err = e.svc.CreateShareToken(ctx, rwSecret, "我的令牌")
	mustStatus(t, err, http.StatusConflict)
	_, _, err = e.svc.CreateShareToken(ctx, rwSecret, "   ")
	mustStatus(t, err, http.StatusBadRequest)
	if list, err := e.svc.ListShareTokens(ctx, rwSecret); err != nil || len(list) != 1 || list[0].ID != dto.ID {
		t.Fatalf("ListShareTokens = %+v err=%v", list, err)
	}

	// The token authenticates as a restricted access bound to its link.
	access, err := e.svc.VerifyMCPAccess(ctx, secret)
	if err != nil || access == nil || !access.Restricted() || access.Token != nil || access.Link == nil || access.Link.ID != rw.ID {
		t.Fatalf("VerifyMCPAccess(share token) = %+v err=%v", access, err)
	}
	_, err = e.svc.VerifyMCPAccess(ctx, "st_unknown_token_value")
	mustStatus(t, err, http.StatusUnauthorized)

	// An owner token stays unrestricted.
	_, ownerSecret, err := e.svc.CreateToken(ctx, "所有者", nil)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	owner, err := e.svc.VerifyMCPAccess(ctx, ownerSecret)
	if err != nil || owner == nil || owner.Restricted() || owner.Token == nil || owner.Link != nil {
		t.Fatalf("VerifyMCPAccess(owner token) = %+v err=%v", owner, err)
	}

	// The number of live tokens of one link is capped.
	for i := 0; i < service.MaxShareTokens-1; i++ {
		if _, _, err := e.svc.CreateShareToken(ctx, rwSecret, fmt.Sprintf("令牌 %d", i)); err != nil {
			t.Fatalf("CreateShareToken #%d: %v", i+2, err)
		}
	}
	_, _, err = e.svc.CreateShareToken(ctx, rwSecret, "超额")
	mustStatus(t, err, http.StatusBadRequest)

	// Revoking one token kills only that token.
	if err := e.svc.RevokeShareToken(ctx, rwSecret, dto.ID); err != nil {
		t.Fatalf("RevokeShareToken: %v", err)
	}
	_, err = e.svc.VerifyMCPAccess(ctx, secret)
	mustStatus(t, err, http.StatusUnauthorized)
	err = e.svc.RevokeShareToken(ctx, rwSecret, dto.ID)
	mustStatus(t, err, http.StatusNotFound)

	// Revoking the link kills every token it issued.
	_, second, err := e.svc.CreateShareToken(ctx, rwSecret, "第二个")
	if err != nil {
		t.Fatalf("CreateShareToken after revoke: %v", err)
	}
	if err := e.svc.RevokeShareLink(ctx, rw.ID); err != nil {
		t.Fatalf("RevokeShareLink: %v", err)
	}
	_, err = e.svc.VerifyMCPAccess(ctx, second)
	mustStatus(t, err, http.StatusUnauthorized)
	if _, err := e.svc.VerifyMCPAccess(ctx, ownerSecret); err != nil {
		t.Fatalf("owner token after link revoke: %v", err)
	}
}

// TestCollectionShareLink covers a link that follows a collection: it has no
// question-only mode, it covers the projects that are in the collection right
// now, and a project that is moved in or out gains or loses access.
func TestCollectionShareLink(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	col, err := e.svc.CreateCollection(ctx, service.CollectionInput{Name: "客户项目"})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	in, err := e.svc.CreateProject(ctx, service.ProjectInput{Name: "组内", CollectionID: strptr(col.ID)})
	if err != nil {
		t.Fatalf("CreateProject(in collection): %v", err)
	}
	out := createTestProject(t, e, "组外")
	mIn := createTestMap(t, e, in.ID, "组内导图")
	mOut := createTestMap(t, e, out.ID, "组外导图")

	// A collection link has no question-only mode.
	_, _, err = e.svc.CreateCollectionShareLink(ctx, col.ID, "qa", "")
	mustStatus(t, err, http.StatusBadRequest)
	_, _, err = e.svc.CreateCollectionShareLink(ctx, col.ID, "", "")
	mustStatus(t, err, http.StatusBadRequest)
	_, _, err = e.svc.CreateCollectionShareLink(ctx, "col_missing", "readonly", "")
	mustStatus(t, err, http.StatusNotFound)

	dto, secret, err := e.svc.CreateCollectionShareLink(ctx, col.ID, "readonly", "只读")
	if err != nil || dto.Scope != "collection" || dto.CollectionID != col.ID || dto.ProjectID != "" || dto.Mode != "readonly" {
		t.Fatalf("CreateCollectionShareLink = %+v err=%v", dto, err)
	}
	ov, err := e.svc.ShareOverview(ctx, secret)
	if err != nil || ov.Scope != "collection" || ov.Collection == nil || ov.Collection.ID != col.ID || ov.Project != nil ||
		len(ov.Projects) != 1 || ov.Projects[0].Project.ID != in.ID {
		t.Fatalf("collection ShareOverview = %+v err=%v", ov, err)
	}
	if _, err := e.svc.ShareGetMap(ctx, secret, mIn.ID); err != nil {
		t.Fatalf("ShareGetMap(in collection): %v", err)
	}
	_, err = e.svc.ShareGetMap(ctx, secret, mOut.ID)
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.ShareListMaps(ctx, secret, out.ID)
	mustStatus(t, err, http.StatusNotFound)

	// Moving a project into the collection gives the link access to it.
	if _, err := e.svc.UpdateProject(ctx, out.ID, service.ProjectInput{Name: out.Name, CollectionID: strptr(col.ID)}); err != nil {
		t.Fatalf("UpdateProject(move in): %v", err)
	}
	ov, err = e.svc.ShareOverview(ctx, secret)
	if err != nil || len(ov.Projects) != 2 {
		t.Fatalf("ShareOverview after move in = %+v err=%v", ov, err)
	}
	if _, err := e.svc.ShareGetMap(ctx, secret, mOut.ID); err != nil {
		t.Fatalf("ShareGetMap after move in: %v", err)
	}

	// Moving it out again takes the access away.
	if _, err := e.svc.UpdateProject(ctx, out.ID, service.ProjectInput{Name: out.Name, CollectionID: strptr("")}); err != nil {
		t.Fatalf("UpdateProject(move out): %v", err)
	}
	_, err = e.svc.ShareGetMap(ctx, secret, mOut.ID)
	mustStatus(t, err, http.StatusNotFound)

	// A read-write collection link may edit inside the collection only.
	_, rwSecret, err := e.svc.CreateCollectionShareLink(ctx, col.ID, "readwrite", "")
	if err != nil {
		t.Fatalf("CreateCollectionShareLink(readwrite): %v", err)
	}
	rv, err := e.svc.ShareGetMap(ctx, rwSecret, mIn.ID)
	if err != nil {
		t.Fatalf("ShareGetMap(readwrite): %v", err)
	}
	if _, err := e.svc.ShareSaveDraft(ctx, rwSecret, mIn.ID, service.SaveDraftInput{BaseRev: rv.Map.DraftRev, Tree: rv.Draft}); err != nil {
		t.Fatalf("ShareSaveDraft(in collection): %v", err)
	}
	_, err = e.svc.ShareSaveDraft(ctx, rwSecret, mOut.ID, service.SaveDraftInput{BaseRev: 1})
	mustStatus(t, err, http.StatusNotFound)

	if list, err := e.svc.ListCollectionShareLinks(ctx, col.ID); err != nil || len(list) != 2 {
		t.Fatalf("ListCollectionShareLinks = %+v err=%v", list, err)
	}
	_, err = e.svc.ListCollectionShareLinks(ctx, "col_missing")
	mustStatus(t, err, http.StatusNotFound)
}
