package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/config"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
	"dev-assistant/internal/store"
)

type testEnv struct {
	svc  *service.Service
	st   *store.Store
	arts *artifacts.Store
	cfg  config.Config
	boot service.Bootstrap
}

func newService(t *testing.T, opts ...func(*config.Config)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		Addr:         "127.0.0.1:8080",
		DataDir:      dir,
		MaxBodyBytes: 64 << 20,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	ctx := context.Background()
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc := service.New(st, nil, cfg)
	b, err := svc.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	arts, err := artifacts.NewStore(cfg.ArtifactsDir(), b.Secret)
	if err != nil {
		t.Fatalf("artifacts.NewStore: %v", err)
	}
	svc.SetArtifacts(arts)

	return &testEnv{svc: svc, st: st, arts: arts, cfg: cfg, boot: b}
}

func strptr(s string) *string { return &s }

func intptr(i int) *int { return &i }

func mustStatus(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with status %d, got nil", want)
	}
	if got := apperr.Status(err); got != want {
		t.Fatalf("apperr.Status(%v) = %d; want %d", err, got, want)
	}
}

func makeZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create: %v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip.Write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	return buf.Bytes()
}

func createTestProject(t *testing.T, e *testEnv, name string) *service.ProjectDTO {
	t.Helper()
	p, err := e.svc.CreateProject(context.Background(), service.ProjectInput{Name: name, Description: "测试项目"})
	if err != nil {
		t.Fatalf("CreateProject(%q): %v", name, err)
	}
	return p
}

func createTestMap(t *testing.T, e *testEnv, projectID, title string) *service.MapDTO {
	t.Helper()
	m, err := e.svc.CreateMap(context.Background(), projectID, service.CreateMapInput{Title: title})
	if err != nil {
		t.Fatalf("CreateMap(%q): %v", title, err)
	}
	return m
}

func TestBootstrapIdempotenceAndCredentials(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	if len(e.boot.Secret) < 32 || e.boot.Password == "" || !strings.HasPrefix(e.boot.Token, "da_") {
		t.Fatalf("unexpected first Bootstrap result: secret len=%d pw empty=%v token prefix ok=%v",
			len(e.boot.Secret), e.boot.Password == "", strings.HasPrefix(e.boot.Token, "da_"))
	}

	credPath := e.cfg.CredentialsPath()
	info, err := os.Stat(credPath)
	if err != nil {
		t.Fatalf("stat credentials.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("credentials.json mode = %o; want 600", perm)
	}
	raw, err := os.ReadFile(credPath)
	if err != nil {
		t.Fatalf("read credentials.json: %v", err)
	}
	var creds service.Credentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		t.Fatalf("unmarshal credentials.json: %v", err)
	}
	if creds.Password != e.boot.Password || creds.MCPToken != e.boot.Token || creds.MCPEndpoint == "" {
		t.Fatalf("credentials.json mismatch: %+v", creds)
	}

	// Second Bootstrap is idempotent.
	b2, err := e.svc.Bootstrap(ctx)
	if err != nil {
		t.Fatalf("second Bootstrap: %v", err)
	}
	if !bytes.Equal(b2.Secret, e.boot.Secret) {
		t.Fatal("second Bootstrap changed signing secret")
	}
	if b2.Password != "" || b2.Token != "" {
		t.Fatalf("second Bootstrap should not regenerate secrets, got password=%q token=%q", b2.Password, b2.Token)
	}
	rawAfter, err := os.ReadFile(credPath)
	if err != nil || string(rawAfter) != string(raw) {
		t.Fatalf("credentials.json changed on second Bootstrap: err=%v", err)
	}
	if info, err := os.Stat(credPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials.json mode changed: info=%v err=%v", info, err)
	}

	// Original credentials still authenticate and the token count did not grow.
	tok, _, err := e.svc.Login(ctx, e.boot.Password)
	if err != nil || !e.svc.Authenticate(ctx, tok) {
		t.Fatalf("Login with original password failed: %v", err)
	}
	if _, err := e.svc.VerifyMCPToken(ctx, e.boot.Token); err != nil {
		t.Fatalf("VerifyMCPToken with bootstrap token failed: %v", err)
	}
	tokens, err := e.svc.ListTokens(ctx)
	if err != nil || len(tokens) != 1 || tokens[0].Name != "default" {
		t.Fatalf("ListTokens = %+v, err=%v; want single default token", tokens, err)
	}

	t.Run("configured password and MCP token", func(t *testing.T) {
		ec := newService(t, func(c *config.Config) {
			c.Password = "env-password-123"
			c.MCPToken = "env-mcp-token-12345"
		})
		if ec.boot.Password != "env-password-123" || ec.boot.Token != "env-mcp-token-12345" {
			t.Fatalf("Bootstrap ignored configured secrets: %+v", ec.boot)
		}
		if _, _, err := ec.svc.Login(ctx, "env-password-123"); err != nil {
			t.Fatalf("Login with configured password: %v", err)
		}
		if _, err := ec.svc.VerifyMCPToken(ctx, "env-mcp-token-12345"); err != nil {
			t.Fatalf("VerifyMCPToken with configured token: %v", err)
		}
	})
}

func TestLoginAuthenticateLogoutChangePassword(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	if _, _, err := e.svc.Login(ctx, "wrong-password"); err == nil || apperr.Status(err) != http.StatusUnauthorized {
		t.Fatalf("wrong password Login err = %v; want 401", err)
	}

	tok1, expires, err := e.svc.Login(ctx, e.boot.Password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if tok1 == "" || !expires.After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("unexpected token/expires: token len=%d expires=%v", len(tok1), expires)
	}
	if !e.svc.Authenticate(ctx, tok1) {
		t.Fatal("Authenticate failed for fresh session token")
	}
	if e.svc.Authenticate(ctx, "forged-token") || e.svc.Authenticate(ctx, "") {
		t.Fatal("Authenticate accepted invalid token")
	}

	tok2, _, err := e.svc.Login(ctx, e.boot.Password)
	if err != nil {
		t.Fatalf("second Login: %v", err)
	}

	// ChangePassword validation.
	mustStatus(t, e.svc.ChangePassword(ctx, "wrong-current", "new-password-999"), http.StatusUnauthorized)
	mustStatus(t, e.svc.ChangePassword(ctx, e.boot.Password, "short"), http.StatusBadRequest)
	if err := e.svc.ChangePassword(ctx, e.boot.Password, "new-password-999"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, _, err := e.svc.Login(ctx, e.boot.Password); apperr.Status(err) != http.StatusUnauthorized {
		t.Fatalf("old password still works after ChangePassword: err=%v", err)
	}
	if _, _, err := e.svc.Login(ctx, "new-password-999"); err != nil {
		t.Fatalf("new password rejected after ChangePassword: %v", err)
	}

	// Logout revokes only the given session.
	if err := e.svc.Logout(ctx, tok1); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if e.svc.Authenticate(ctx, tok1) {
		t.Fatal("session still valid after Logout")
	}
	if !e.svc.Authenticate(ctx, tok2) {
		t.Fatal("Logout of tok1 invalidated unrelated session tok2")
	}
	if err := e.svc.Logout(ctx, ""); err != nil {
		t.Fatalf("Logout(empty) = %v; want nil", err)
	}
	if err := e.svc.Logout(ctx, tok1); err != nil {
		t.Fatalf("repeated Logout = %v; want nil", err)
	}
}

func TestMCPTokenLifecycle(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	days := 7
	dto, secret, err := e.svc.CreateToken(ctx, "ci-agent", &days)
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	if dto.ID == "" || dto.Name != "ci-agent" || dto.Prefix == "" || !strings.HasPrefix(secret, dto.Prefix) {
		t.Fatalf("unexpected token DTO/prefix: dto=%+v", dto)
	}
	if dto.ExpiresAt == nil || !dto.ExpiresAt.After(time.Now().Add(6*24*time.Hour)) || !dto.ExpiresAt.Before(time.Now().Add(8*24*time.Hour)) {
		t.Fatalf("ExpiresAt not ~7 days out: %+v", dto.ExpiresAt)
	}

	got, err := e.svc.VerifyMCPToken(ctx, secret)
	if err != nil || got.ID != dto.ID || got.Name != "ci-agent" {
		t.Fatalf("VerifyMCPToken = %+v, err=%v", got, err)
	}
	// VerifyMCPToken records LastUsedAt.
	tokens, _ := e.svc.ListTokens(ctx)
	found := false
	for _, tk := range tokens {
		if tk.ID == dto.ID {
			found = true
			if tk.LastUsedAt == nil {
				t.Error("LastUsedAt not updated after VerifyMCPToken")
			}
		}
	}
	if !found {
		t.Fatal("created token missing from ListTokens")
	}

	mustStatus(t, mustErrVerify(e.svc, ctx, "da_totally_invalid_token"), http.StatusUnauthorized)
	mustStatus(t, mustErrVerify(e.svc, ctx, "garbage"), http.StatusUnauthorized)
	if _, err := e.svc.VerifyMCPToken(ctx, e.boot.Token); err != nil {
		t.Fatalf("bootstrap token should verify: %v", err)
	}

	// Duplicate name -> conflict.
	_, _, err = e.svc.CreateToken(ctx, "ci-agent", nil)
	mustStatus(t, err, http.StatusConflict)
	// Invalid expiry days -> bad request.
	for _, badDays := range []int{0, -1, service.MaxTokenDays + 1} {
		_, _, err := e.svc.CreateToken(ctx, "bad-exp-"+dto.ID, &badDays)
		mustStatus(t, err, http.StatusBadRequest)
	}
	// Non-expiring token.
	dto2, secret2, err := e.svc.CreateToken(ctx, "no-expiry", nil)
	if err != nil || dto2.ExpiresAt != nil {
		t.Fatalf("CreateToken without expiry: dto=%+v err=%v", dto2, err)
	}
	if _, err := e.svc.VerifyMCPToken(ctx, secret2); err != nil {
		t.Fatalf("VerifyMCPToken on non-expiring token: %v", err)
	}

	// Revoke makes verification fail and is not repeatable.
	if err := e.svc.RevokeToken(ctx, dto.ID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	mustStatus(t, mustErrVerify(e.svc, ctx, secret), http.StatusUnauthorized)
	mustStatus(t, e.svc.RevokeToken(ctx, dto.ID), http.StatusNotFound)
	mustStatus(t, e.svc.RevokeToken(ctx, "tok_nonexistent"), http.StatusNotFound)
}

func mustErrVerify(s *service.Service, ctx context.Context, secret string) error {
	_, err := s.VerifyMCPToken(ctx, secret)
	return err
}

func TestProjectCRUD(t *testing.T) {
	e := newService(t)
	ctx := context.Background()

	projects, err := e.svc.ListProjects(ctx)
	if err != nil || len(projects) != 0 {
		t.Fatalf("initial ListProjects = %+v, err=%v; want empty", projects, err)
	}

	p, err := e.svc.CreateProject(ctx, service.ProjectInput{Name: "  订单系统  ", Description: "订单域"})
	if err != nil || p.Name != "订单系统" || p.ID == "" || p.Description != "订单域" {
		t.Fatalf("CreateProject = %+v, err=%v", p, err)
	}
	mustStatus(t, mustCreateErr(e.svc, ctx, service.ProjectInput{Name: "   "}), http.StatusBadRequest)

	// Unknown IDs -> 404 on Get/Update/Delete.
	if _, err := e.svc.GetProject(ctx, "prj_missing"); apperr.Status(err) != http.StatusNotFound {
		t.Fatalf("GetProject missing status = %d, err=%v", apperr.Status(err), err)
	}
	_, err = e.svc.UpdateProject(ctx, "prj_missing", service.ProjectInput{Name: "x"})
	mustStatus(t, err, http.StatusNotFound)
	mustStatus(t, e.svc.DeleteProject(ctx, "prj_missing"), http.StatusNotFound)

	m := createTestMap(t, e, p.ID, "下单流程")
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "seq", Kind: "ui", Description: "sequence",
		Source:      service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(makeZipBytes(t, map[string]string{"index.html": "<p>v1</p>"}))},
		PublishedBy: "user",
	})
	if err != nil {
		t.Fatalf("PublishArtifact for project stats: %v", err)
	}
	detail, err := e.svc.GetProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if detail.Project.MapCount != 1 || detail.Project.ArtifactCount != 1 || len(detail.Maps) != 1 || len(detail.Artifacts) != 1 {
		t.Fatalf("unexpected ProjectDetail counts: %+v maps=%d arts=%d", detail.Project, len(detail.Maps), len(detail.Artifacts))
	}
	aid := detail.Artifacts[0].ID
	versionDir := filepath.Join(e.cfg.ArtifactsDir(), aid, "v1")
	if _, err := os.Stat(versionDir); err != nil {
		t.Fatalf("expected artifact v1 directory before delete: %v", err)
	}

	updated, err := e.svc.UpdateProject(ctx, p.ID, service.ProjectInput{Name: "订单系统Pro", Description: "更新描述"})
	if err != nil || updated.Name != "订单系统Pro" || updated.Description != "更新描述" || updated.MapCount != 1 {
		t.Fatalf("UpdateProject = %+v, err=%v", updated, err)
	}

	list, err := e.svc.ListProjects(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "订单系统Pro" {
		t.Fatalf("ListProjects = %+v, err=%v", list, err)
	}

	if err := e.svc.DeleteProject(ctx, p.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if list, _ := e.svc.ListProjects(ctx); len(list) != 0 {
		t.Fatalf("projects still present after delete: %+v", list)
	}
	if _, err := e.svc.GetMap(ctx, m.ID); apperr.Status(err) != http.StatusNotFound {
		t.Fatalf("map not deleted with project: err=%v", err)
	}
	if _, err := os.Stat(versionDir); !os.IsNotExist(err) {
		t.Fatalf("artifact version directory not removed on project delete: err=%v", err)
	}
}

func mustCreateErr(s *service.Service, ctx context.Context, in service.ProjectInput) error {
	_, err := s.CreateProject(ctx, in)
	return err
}

func TestMapNodesChangelogAndPublish(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "导图项目")
	m, err := e.svc.CreateMap(ctx, p.ID, service.CreateMapInput{Title: "登录方案", RootText: "用户登录"})
	if err != nil {
		t.Fatalf("CreateMap: %v", err)
	}
	if m.Major != 1 || m.DraftDirty || m.LatestVersion != nil || m.LatestMinor != nil {
		t.Fatalf("unexpected new MapDTO: %+v", m)
	}
	if _, err := e.svc.CreateMap(ctx, "prj_missing", service.CreateMapInput{Title: "x"}); apperr.Status(err) != http.StatusNotFound {
		t.Fatalf("CreateMap on missing project err = %v; want 404", err)
	}

	view, err := e.svc.GetMap(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetMap: %v", err)
	}
	rootID := view.Draft.Root.ID
	if view.Draft.Root.Text != "用户登录" || view.Map.DraftRev != 1 || view.Map.Version != nil ||
		view.Map.NextVersion != "v1.0" || !view.Map.HasUnpublishedChanges || view.Latest != nil {
		t.Fatalf("unexpected initial MapView: %+v", view.Map)
	}

	// AddNodes: nested specs create parent + child IDs.
	ids, rev, err := e.svc.AddNodes(ctx, m.ID, rootID, []mindmap.NodeSpec{
		{
			Type: mindmap.TypeTopic, Text: "密码登录",
			Children: []mindmap.NodeSpec{
				{Type: mindmap.TypeQuestion, Text: "是否需要短信二次验证？", Options: []string{"需要", "不需要"}},
			},
		},
		{Type: mindmap.TypeTopic, Text: "扫码登录"},
	})
	if err != nil || len(ids) != 3 || rev != 2 {
		t.Fatalf("AddNodes = (ids=%v, rev=%d, err=%v); want 3 ids and rev 2", ids, rev, err)
	}
	idPw, idQuestion, idQR := ids[0], ids[1], ids[2]

	meta, err := e.svc.GetMapMeta(ctx, m.ID)
	if err != nil || meta.OpenQuestions != 1 || meta.DraftRev != rev {
		t.Fatalf("GetMapMeta after AddNodes = %+v, err=%v", meta, err)
	}
	if _, _, err := e.svc.AddNodes(ctx, m.ID, rootID, nil); apperr.Status(err) != http.StatusBadRequest {
		t.Fatalf("AddNodes empty specs err = %v; want 400", err)
	}
	if _, _, err := e.svc.AddNodes(ctx, m.ID, "node_missing", []mindmap.NodeSpec{{Text: "x"}}); apperr.Status(err) != http.StatusBadRequest {
		t.Fatalf("AddNodes missing parent err = %v; want 400", err)
	}

	// UpdateNode text/note and question answer.
	node, rev, err := e.svc.UpdateNode(ctx, m.ID, idQR, mindmap.NodePatch{
		Text: strptr("扫码登录（Web）"), Note: strptr("支持 App 扫码"),
	})
	if err != nil || node.Text != "扫码登录（Web）" || node.Note != "支持 App 扫码" || rev != 3 {
		t.Fatalf("UpdateNode = (%+v, rev=%d, err=%v)", node, rev, err)
	}

	// Answering the question clears it from OpenQuestions; clearing the answer restores it.
	_, rev, err = e.svc.UpdateNode(ctx, m.ID, idQuestion, mindmap.NodePatch{Answer: strptr("需要")})
	if err != nil || rev != 4 {
		t.Fatalf("UpdateNode answer = rev %d, err=%v", rev, err)
	}
	if meta, _ = e.svc.GetMapMeta(ctx, m.ID); meta.OpenQuestions != 0 {
		t.Fatalf("OpenQuestions after answer = %d; want 0", meta.OpenQuestions)
	}
	_, rev, err = e.svc.UpdateNode(ctx, m.ID, idQuestion, mindmap.NodePatch{Answer: strptr("")})
	if err != nil || rev != 5 {
		t.Fatalf("UpdateNode clear answer = rev %d, err=%v", rev, err)
	}
	if meta, _ = e.svc.GetMapMeta(ctx, m.ID); meta.OpenQuestions != 1 {
		t.Fatalf("OpenQuestions after clearing answer = %d; want 1", meta.OpenQuestions)
	}

	// MoveNode reparents and reorders.
	prevRev := rev
	idx := 0
	rev, err = e.svc.MoveNode(ctx, m.ID, idQR, idPw, &idx)
	if err != nil || rev != prevRev+1 {
		t.Fatalf("MoveNode = (rev=%d, err=%v)", rev, err)
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	if len(view.Draft.Root.Children) != 1 || len(view.Draft.Root.Children[0].Children) != 2 ||
		view.Draft.Root.Children[0].Children[0].ID != idQR {
		t.Fatalf("MoveNode structure wrong: %+v", view.Draft.Root)
	}
	// Moving root or moving into own descendant is invalid and leaves rev unchanged.
	if _, err := e.svc.MoveNode(ctx, m.ID, rootID, idPw, nil); apperr.Status(err) != http.StatusBadRequest {
		t.Fatalf("MoveNode root err = %v; want 400", err)
	}
	if _, err := e.svc.MoveNode(ctx, m.ID, idPw, idQuestion, nil); apperr.Status(err) != http.StatusBadRequest {
		t.Fatalf("MoveNode into descendant err = %v; want 400", err)
	}

	// RemoveNode removes subtree; root removal fails.
	tmpIDs, prevRev, err := e.svc.AddNodes(ctx, m.ID, rootID, []mindmap.NodeSpec{{Text: "临时节点"}})
	if err != nil || len(tmpIDs) != 1 {
		t.Fatalf("AddNodes temp: %v %d", tmpIDs, len(tmpIDs))
	}
	rev, err = e.svc.RemoveNode(ctx, m.ID, tmpIDs[0])
	if err != nil || rev != prevRev+1 {
		t.Fatalf("RemoveNode = (rev=%d, err=%v)", rev, err)
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	if view.Draft.Find(tmpIDs[0]) != nil {
		t.Fatal("removed node still in draft tree")
	}
	if _, err := e.svc.RemoveNode(ctx, m.ID, rootID); apperr.Status(err) != http.StatusBadRequest {
		t.Fatalf("RemoveNode root err = %v; want 400", err)
	}

	// PreviewChangelog before first publish.
	preview, err := e.svc.PreviewChangelog(ctx, m.ID)
	if err != nil || preview.NextVersion != "v1.0" || !preview.HasChanges || preview.ChangelogMD == "" || len(preview.OpenQuestions) != 1 {
		t.Fatalf("PreviewChangelog before publish = %+v, err=%v", preview, err)
	}

	// Publish v1.0.
	pub1, err := e.svc.Publish(ctx, m.ID, "首次发布", "user")
	if err != nil || pub1.Revision.Version != "v1.0" || pub1.Revision.Minor != 0 ||
		pub1.Revision.PublishedBy != "user" || pub1.Revision.Note != "首次发布" || pub1.Revision.ChangelogMD == "" ||
		pub1.OpenQuestions != 1 || pub1.Revision.AckedAt != nil {
		t.Fatalf("Publish v1.0 = %+v, err=%v", pub1, err)
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	if view.Map.Version == nil || *view.Map.Version != "v1.0" || view.Map.LatestMinor == nil || *view.Map.LatestMinor != 0 ||
		view.Latest == nil || view.Latest.Version != "v1.0" || view.Map.HasUnpublishedChanges ||
		view.Map.NextVersion != "v1.1" {
		t.Fatalf("MapView after v1.0 publish wrong: map=%+v", view.Map)
	}
	if detail, err := e.svc.GetProject(ctx, p.ID); err != nil || len(detail.Maps) != 1 || detail.Maps[0].DraftDirty || detail.Maps[0].UnackedRevisions != 1 {
		t.Fatalf("MapDTO after v1.0 publish wrong: %+v err=%v", detail.Maps, err)
	}

	// Publishing with no changes is rejected with 400.
	_, err = e.svc.Publish(ctx, m.ID, "空发布", "user")
	mustStatus(t, err, http.StatusBadRequest)
	if pv, _ := e.svc.PreviewChangelog(ctx, m.ID); pv.HasChanges || len(pv.Changes) != 0 {
		t.Fatalf("expected clean draft after publish, got %+v", pv)
	}
	_, err = e.svc.Publish(ctx, m.ID, "x", "robot")
	mustStatus(t, err, http.StatusBadRequest)

	// Change draft -> v1.1 with a real changelog.
	if _, _, err := e.svc.AddNodes(ctx, m.ID, rootID, []mindmap.NodeSpec{{Text: "生物识别登录"}}); err != nil {
		t.Fatalf("AddNodes after v1.0: %v", err)
	}
	preview, err = e.svc.PreviewChangelog(ctx, m.ID)
	if err != nil || preview.NextVersion != "v1.1" || !preview.HasChanges || len(preview.Changes) == 0 {
		t.Fatalf("PreviewChangelog before v1.1 = %+v, err=%v", preview, err)
	}
	if preview.Summary.Added != 1 {
		t.Fatalf("preview Summary.Added = %d; want 1", preview.Summary.Added)
	}
	pub2, err := e.svc.Publish(ctx, m.ID, "新增生物识别", "agent")
	if err != nil || pub2.Revision.Version != "v1.1" || pub2.Revision.Minor != 1 || pub2.Revision.PublishedBy != "agent" ||
		pub2.Revision.ChangelogMD == "" || len(pub2.Revision.Changes) == 0 {
		t.Fatalf("Publish v1.1 = %+v, err=%v", pub2, err)
	}
	if !strings.Contains(pub2.Revision.ChangelogMD, "生物识别登录") {
		t.Fatalf("v1.1 changelog missing added node text: %q", pub2.Revision.ChangelogMD)
	}
}

func TestSaveDraftConflict(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "P")
	m := createTestMap(t, e, p.ID, "原始标题")

	tree := mindmap.NewTree("手工编辑")
	meta, err := e.svc.SaveDraft(ctx, m.ID, service.SaveDraftInput{
		BaseRev: 1, Title: strptr("手工标题"), Tree: tree,
	})
	if err != nil || meta.DraftRev != 2 {
		t.Fatalf("SaveDraft rev 1->2 = %+v, err=%v", meta, err)
	}
	view, _ := e.svc.GetMap(ctx, m.ID)
	if view.Map.Title != "手工标题" || view.Draft.Root.Text != "手工编辑" {
		t.Fatalf("draft not saved: %+v", view)
	}

	// Stale base_rev -> DraftConflict carrying current DraftRev; draft untouched.
	staleTree := mindmap.NewTree("过期写入")
	_, err = e.svc.SaveDraft(ctx, m.ID, service.SaveDraftInput{BaseRev: 1, Tree: staleTree})
	var conflict *service.DraftConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("stale SaveDraft err = %T %v; want *service.DraftConflict", err, err)
	}
	if conflict.DraftRev != 2 {
		t.Fatalf("DraftConflict.DraftRev = %d; want 2", conflict.DraftRev)
	}
	if conflict.Error() == "" {
		t.Fatal("DraftConflict.Error() empty")
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	if view.Draft.Root.Text != "手工编辑" || view.Map.DraftRev != 2 {
		t.Fatalf("conflicted SaveDraft modified draft: text=%q rev=%d", view.Draft.Root.Text, view.Map.DraftRev)
	}

	// Ahead-of-server base_rev also conflicts.
	_, err = e.svc.SaveDraft(ctx, m.ID, service.SaveDraftInput{BaseRev: 99, Tree: staleTree})
	if !errors.As(err, &conflict) || conflict.DraftRev != 2 {
		t.Fatalf("future base_rev err = %v; want DraftConflict{2}", err)
	}

	// Nil tree -> 400; missing map -> 404.
	_, err = e.svc.SaveDraft(ctx, m.ID, service.SaveDraftInput{BaseRev: 2, Tree: nil})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.SaveDraft(ctx, "map_missing", service.SaveDraftInput{BaseRev: 1, Tree: mindmap.NewTree("x")})
	mustStatus(t, err, http.StatusNotFound)
}

func TestRestoreAndDiff(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "P")
	m := createTestMap(t, e, p.ID, "DiffMap")
	view, _ := e.svc.GetMap(ctx, m.ID)
	rootID := view.Draft.Root.ID

	ids, _, err := e.svc.AddNodes(ctx, m.ID, rootID, []mindmap.NodeSpec{{Text: "A1"}})
	if err != nil {
		t.Fatal(err)
	}
	a1 := ids[0]
	if _, err := e.svc.Publish(ctx, m.ID, "v1", "user"); err != nil {
		t.Fatal(err)
	}

	// Modify draft for v1.1: change root text and add A2.
	if _, _, err := e.svc.UpdateNode(ctx, m.ID, rootID, mindmap.NodePatch{Text: strptr("新根")}); err != nil {
		t.Fatal(err)
	}
	ids2, _, err := e.svc.AddNodes(ctx, m.ID, rootID, []mindmap.NodeSpec{{Text: "A2"}})
	if err != nil {
		t.Fatal(err)
	}
	a2 := ids2[0]
	if _, err := e.svc.Publish(ctx, m.ID, "v2", "user"); err != nil {
		t.Fatal(err)
	}

	// Diff minor 0 -> minor 1 and minor 0 -> draft.
	d, err := e.svc.Diff(ctx, m.ID, 0, "1")
	if err != nil || d.Summary.Added != 1 || d.Summary.TextChanged != 1 || len(d.Changes) != 2 || d.ChangelogMD == "" {
		t.Fatalf("Diff(0, 1) = %+v, err=%v", d, err)
	}
	dDraft, err := e.svc.Diff(ctx, m.ID, 1, "draft")
	if err != nil || len(dDraft.Changes) != 0 { // draft currently equals v1.1
		t.Fatalf("Diff(1, draft) on clean draft = %+v, err=%v", dDraft, err)
	}
	_, err = e.svc.Diff(ctx, m.ID, 1, "0")
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.Diff(ctx, m.ID, 0, "abc")
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.Diff(ctx, m.ID, 0, "99")
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.Diff(ctx, m.ID, 99, "draft")
	mustStatus(t, err, http.StatusNotFound)

	// ListRevisions (newest first, no changelog/snapshot detail) and GetRevision (with snapshot).
	revs, err := e.svc.ListRevisions(ctx, m.ID)
	if err != nil || len(revs) != 2 || revs[0].Version != "v1.1" || revs[1].Version != "v1.0" ||
		revs[0].ChangelogMD != "" || revs[0].Changes != nil {
		t.Fatalf("ListRevisions = %+v, err=%v", revs, err)
	}
	revDetail, err := e.svc.GetRevision(ctx, m.ID, 0)
	if err != nil || revDetail.Revision.Version != "v1.0" || revDetail.Snapshot == nil ||
		revDetail.Snapshot.Find(a1) == nil || revDetail.Snapshot.Find(a2) != nil || revDetail.Snapshot.Root.Text != "DiffMap" {
		t.Fatalf("GetRevision(0) wrong snapshot: %+v, err=%v", revDetail, err)
	}
	_, err = e.svc.GetRevision(ctx, m.ID, 42)
	mustStatus(t, err, http.StatusNotFound)

	// Restore v1.0 (minor 0) back into draft without changing published version.
	view, _ = e.svc.GetMap(ctx, m.ID)
	prevDraftRev := view.Map.DraftRev
	meta, err := e.svc.Restore(ctx, m.ID, 0)
	if err != nil || meta.DraftRev != prevDraftRev+1 || !meta.HasUnpublishedChanges ||
		meta.LatestMinor == nil || *meta.LatestMinor != 1 {
		t.Fatalf("Restore meta = %+v, err=%v", meta, err)
	}
	view, _ = e.svc.GetMap(ctx, m.ID)
	if view.Draft.Root.Text != "DiffMap" || view.Draft.Find(a1) == nil || view.Draft.Find(a2) != nil ||
		view.Latest == nil || view.Latest.Version != "v1.1" || view.Map.Version == nil || *view.Map.Version != "v1.1" {
		t.Fatalf("GetMap after Restore wrong: %+v", view)
	}
	if dDraft, _ := e.svc.Diff(ctx, m.ID, 1, "draft"); dDraft.Summary.Removed != 1 {
		t.Fatalf("after restore, diff draft vs v1.1 should have Removed=1: %+v", dDraft.Summary)
	}
	_, err = e.svc.Restore(ctx, m.ID, 99)
	mustStatus(t, err, http.StatusNotFound)
}

func TestGetChangesAgentChangesAndInbox(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p1 := createTestProject(t, e, "项目一")
	p2 := createTestProject(t, e, "项目二")
	m1 := createTestMap(t, e, p1.ID, "M1")
	m2 := createTestMap(t, e, p1.ID, "M2")
	m3 := createTestMap(t, e, p1.ID, "未发布M3")
	_ = m3
	mOther := createTestMap(t, e, p2.ID, "OtherProjectMap")

	// Empty inbox on fresh project state (nothing published yet).
	inbox, err := e.svc.Inbox(ctx)
	if err != nil || inbox.OpenQuestions == nil || inbox.UnackedRevisions == nil ||
		len(inbox.OpenQuestions) != 0 || len(inbox.UnackedRevisions) != 0 {
		t.Fatalf("initial Inbox = %+v, err=%v", inbox, err)
	}

	publishWithQuestion := func(mapID, qText, note, by string) {
		t.Helper()
		v, err := e.svc.GetMap(ctx, mapID)
		if err != nil {
			t.Fatal(err)
		}
		specs := []mindmap.NodeSpec{
			{Type: mindmap.TypeQuestion, Text: qText, Options: []string{"A", "B"}},
			{Type: mindmap.TypeTopic, Text: "进展-" + note},
		}
		if _, _, err := e.svc.AddNodes(ctx, mapID, v.Draft.Root.ID, specs); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Publish(ctx, mapID, note, by); err != nil {
			t.Fatal(err)
		}
	}

	publishWithQuestion(m1.ID, "M1 是否需要缓存？", "n0", "user")

	// Inbox shows published open questions (not draft-only ones) and the unacked latest revision.
	inbox, err = e.svc.Inbox(ctx)
	if err != nil || len(inbox.OpenQuestions) != 1 || len(inbox.UnackedRevisions) != 1 {
		t.Fatalf("Inbox after v1.0 = %+v, err=%v", inbox, err)
	}
	iq := inbox.OpenQuestions[0]
	if iq.ProjectID != p1.ID || iq.ProjectName != p1.Name || iq.MapID != m1.ID || iq.MapVersion != "v1.0" ||
		iq.Text != "M1 是否需要缓存？" || len(iq.Options) != 2 {
		t.Fatalf("unexpected InboxQuestion: %+v", iq)
	}
	ir := inbox.UnackedRevisions[0]
	if ir.MapID != m1.ID || ir.Version != "v1.0" || ir.Note != "n0" || ir.PublishedBy != "user" || ir.ProjectID != p1.ID {
		t.Fatalf("unexpected InboxRevision: %+v", ir)
	}

	// Draft-only question answer does NOT clear Inbox.OpenQuestions until published.
	v, _ := e.svc.GetMap(ctx, m1.ID)
	qNode := findFirstQuestion(v.Draft.Root)
	if qNode == nil {
		t.Fatal("expected question node in draft")
	}
	if _, _, err := e.svc.UpdateNode(ctx, m1.ID, qNode.ID, mindmap.NodePatch{Answer: strptr("A")}); err != nil {
		t.Fatal(err)
	}
	if inbox, _ = e.svc.Inbox(ctx); len(inbox.OpenQuestions) != 1 {
		t.Fatalf("draft-only answer should not affect Inbox yet: %+v", inbox.OpenQuestions)
	}
	if _, err := e.svc.Publish(ctx, m1.ID, "n1-answered", "agent"); err != nil {
		t.Fatal(err)
	}
	inbox, _ = e.svc.Inbox(ctx)
	if len(inbox.OpenQuestions) != 0 {
		t.Fatalf("Inbox.OpenQuestions not cleared after publishing answer: %+v", inbox.OpenQuestions)
	}
	if len(inbox.UnackedRevisions) != 1 || inbox.UnackedRevisions[0].Version != "v1.1" {
		t.Fatalf("Inbox.UnackedRevisions = %+v; want single entry for latest v1.1", inbox.UnackedRevisions)
	}

	// Publish v1.2 (unacked minors 0, 1, 2 in DB).
	publishWithQuestion(m1.ID, "M1 第二个问题？", "n2", "user")

	// GetChanges does not modify ack state and supports since filtering.
	since10, err := service.ParseVersion("1.0")
	if err != nil {
		t.Fatal(err)
	}
	chAllLatest, err := e.svc.GetChanges(ctx, m1.ID, nil)
	if err != nil || len(chAllLatest.Revisions) != 1 || chAllLatest.Revisions[0].Version != "v1.2" ||
		chAllLatest.FromVersion == nil || *chAllLatest.FromVersion != "v1.1" ||
		chAllLatest.ToVersion == nil || *chAllLatest.ToVersion != "v1.2" ||
		chAllLatest.LatestVersion == nil || *chAllLatest.LatestVersion != "v1.2" {
		t.Fatalf("GetChanges(nil) = %+v, err=%v", chAllLatest, err)
	}
	chSince, err := e.svc.GetChanges(ctx, m1.ID, &since10)
	if err != nil || len(chSince.Revisions) != 2 || chSince.Revisions[0].Version != "v1.1" || chSince.Revisions[1].Version != "v1.2" {
		t.Fatalf("GetChanges(since=1.0) = %+v, err=%v; want [v1.1 v1.2] ascending", chSince, err)
	}
	if chSince.Revisions[0].ChangelogMD == "" {
		t.Fatal("GetChanges revisions should include ChangelogMD")
	}
	since12, _ := service.ParseVersion("v1.2")
	chNone, err := e.svc.GetChanges(ctx, m1.ID, &since12)
	if err != nil || len(chNone.Revisions) != 0 || chNone.Revisions == nil {
		t.Fatalf("GetChanges(since=1.2) = %+v, err=%v; want empty non-nil revisions", chNone, err)
	}
	// Confirm GetChanges left all 3 revisions unacked.
	if revs, _ := e.svc.ListRevisions(ctx, m1.ID); len(revs) != 3 {
		t.Fatalf("ListRevisions len = %d; want 3", len(revs))
	} else {
		for _, r := range revs {
			if r.AckedAt != nil {
				t.Fatalf("GetChanges unexpectedly acked revision %s", r.Version)
			}
		}
	}

	// AgentChanges with since=1.0 returns v1.1 and v1.2 and marks minor > 0 as acked (v1.0 stays unacked).
	agChanges, err := e.svc.AgentChanges(ctx, p1.ID, m1.ID, &since10)
	if err != nil || len(agChanges) != 1 || len(agChanges[0].Revisions) != 2 ||
		agChanges[0].Revisions[0].Version != "v1.1" || agChanges[0].Revisions[1].Version != "v1.2" {
		t.Fatalf("AgentChanges(since=1.0) = %+v, err=%v", agChanges, err)
	}
	if revs, _ := e.svc.ListRevisions(ctx, m1.ID); revs[0].AckedAt == nil || revs[1].AckedAt == nil || revs[2].AckedAt != nil {
		t.Fatalf("after AgentChanges(since=1.0) acks should be minor 1,2 acked and minor 0 unacked: %+v", revs)
	}
	// Since latest revision (v1.2) is acked, Inbox.UnackedRevisions for m1 is empty.
	if inbox, _ := e.svc.Inbox(ctx); len(inbox.UnackedRevisions) != 0 {
		t.Fatalf("Inbox.UnackedRevisions should be empty after acking latest: %+v", inbox.UnackedRevisions)
	}
	// AgentChanges(since=1.2) finds no newer revisions and acks nothing new.
	agEmpty, err := e.svc.AgentChanges(ctx, p1.ID, m1.ID, &since12)
	if err != nil || len(agEmpty) != 1 || len(agEmpty[0].Revisions) != 0 {
		t.Fatalf("AgentChanges(since=1.2) = %+v, err=%v", agEmpty, err)
	}
	if revs, _ := e.svc.ListRevisions(ctx, m1.ID); revs[2].AckedAt != nil {
		t.Fatal("AgentChanges(since=1.2) should not ack minor 0")
	}

	// AgentChanges(since=nil) returns the latest version per map and acks minor >= latest.Minor.
	// Test project-wide mode (mapID="") across m1 and m2, ignoring unpublished m3.
	publishWithQuestion(m2.ID, "M2 问题？", "m2-first", "agent")
	agProject, err := e.svc.AgentChanges(ctx, p1.ID, "", nil)
	if err != nil || len(agProject) != 2 {
		t.Fatalf("AgentChanges project-wide = %+v, err=%v; want 2 published maps", agProject, err)
	}
	seenMaps := map[string]bool{}
	for _, mc := range agProject {
		seenMaps[mc.MapID] = true
		if len(mc.Revisions) != 1 {
			t.Errorf("expected 1 revision per map for since=nil, got %d for %s", len(mc.Revisions), mc.MapID)
		}
	}
	if !seenMaps[m1.ID] || !seenMaps[m2.ID] || seenMaps[m3.ID] {
		t.Fatalf("unexpected map coverage in project-wide AgentChanges: %v", seenMaps)
	}
	if revs, _ := e.svc.ListRevisions(ctx, m2.ID); revs[0].AckedAt == nil {
		t.Fatal("AgentChanges project-wide did not ack m2 latest revision")
	}

	// Project/map mismatch and unknown project errors.
	_, err = e.svc.AgentChanges(ctx, p1.ID, mOther.ID, nil)
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.AgentChanges(ctx, "prj_missing", "", nil)
	mustStatus(t, err, http.StatusNotFound)
}

func findFirstQuestion(n *mindmap.Node) *mindmap.Node {
	if n == nil {
		return nil
	}
	if n.Type == mindmap.TypeQuestion {
		return n
	}
	for _, c := range n.Children {
		if q := findFirstQuestion(c); q != nil {
			return q
		}
	}
	return nil
}

func TestArtifactPublishRenderDownloadAndErrors(t *testing.T) {
	e := newService(t)
	ctx := context.Background()
	p := createTestProject(t, e, "产物项目")

	html1 := `<!doctype html><html><body>artifact v1</body></html>`
	js := `console.log("hello");`
	zip1 := makeZipBytes(t, map[string]string{"index.html": html1, "assets/app.js": js, "data.json": `{"v":1}`})

	res1, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "arch", Kind: "architecture", Description: "系统架构",
		Note: "第一版", PublishedBy: "user", Base: "https://public.example.test",
		Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zip1)},
	})
	if err != nil {
		t.Fatalf("PublishArtifact v1: %v", err)
	}
	if !res1.Created || res1.Version.Version != 1 || res1.Version.Entry != "index.html" ||
		res1.Version.FileCount != 3 || res1.Version.ZipSize != int64(len(zip1)) || res1.Version.PublishedBy != "user" ||
		res1.Artifact.VersionCount != 1 || res1.Artifact.LatestVersion == nil || *res1.Artifact.LatestVersion != 1 {
		t.Fatalf("unexpected PublishArtifact v1 result: %+v", res1)
	}
	if !strings.HasPrefix(res1.RenderURL, "https://public.example.test/a/") {
		t.Fatalf("RenderURL with Base not absolute: %q", res1.RenderURL)
	}
	if !res1.RenderExpiresAt.After(time.Now().Add(24 * time.Hour)) {
		t.Fatalf("RenderExpiresAt too soon: %v", res1.RenderExpiresAt)
	}

	// Same name + kind -> version bump on the same artifact.
	zip2 := makeZipBytes(t, map[string]string{"index.html": "<html><body>artifact v2</body></html>"})
	res2, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "arch", Kind: "architecture", Description: "系统架构（更新）",
		Note: "第二版", PublishedBy: "agent",
		Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zip2)},
	})
	if err != nil {
		t.Fatalf("PublishArtifact v2: %v", err)
	}
	if res2.Created || res2.Artifact.ID != res1.Artifact.ID || res2.Version.Version != 2 ||
		res2.Artifact.VersionCount != 2 || res2.Artifact.Description != "系统架构（更新）" {
		t.Fatalf("expected version bump on existing artifact: %+v", res2)
	}

	// Same name but different kind -> a separate artifact.
	resOtherKind, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "arch", Kind: "ui",
		Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zip1)},
	})
	if err != nil || !resOtherKind.Created || resOtherKind.Artifact.ID == res1.Artifact.ID || resOtherKind.Version.Version != 1 {
		t.Fatalf("different kind should create new artifact: %+v, err=%v", resOtherKind, err)
	}

	arts, err := e.svc.ListArtifacts(ctx, p.ID)
	if err != nil || len(arts) != 2 {
		t.Fatalf("ListArtifacts = %+v, err=%v; want 2", arts, err)
	}
	av, err := e.svc.GetArtifact(ctx, res1.Artifact.ID)
	if err != nil || av.Artifact.VersionCount != 2 || len(av.Versions) != 2 ||
		av.Versions[0].Version != 2 || av.Versions[1].Version != 1 || len(av.Versions[1].Files) != 3 {
		t.Fatalf("GetArtifact = %+v, err=%v", av, err)
	}

	// RenderURL relative and absolute.
	relURL, expRel, err := e.svc.RenderURL(ctx, res1.Artifact.ID, 1, "")
	if err != nil || !strings.HasPrefix(relURL, "/a/"+res1.Artifact.ID+"/1/") {
		t.Fatalf("RenderURL(base='') = (%q, %v)", relURL, err)
	}
	if time.Until(expRel) < time.Hour {
		t.Fatalf("RenderURL expiry not in future: %v", expRel)
	}
	absURL, _, err := e.svc.RenderURL(ctx, res1.Artifact.ID, 1, "http://127.0.0.1:9999/")
	if err != nil || !strings.HasPrefix(absURL, "http://127.0.0.1:9999/a/") {
		t.Fatalf("RenderURL with base = (%q, %v)", absURL, err)
	}
	u, err := url.Parse(relURL)
	if err != nil {
		t.Fatalf("parse relative render URL: %v", err)
	}
	// Extract token from path /a/{id}/{ver}/{token}/{rel}.
	seg := strings.Split(strings.TrimPrefix(u.Path, "/a/"), "/")
	if len(seg) < 4 {
		t.Fatalf("unexpected render path segments: %v", seg)
	}
	token := seg[2]

	// Valid token serves entry file (rel="" defaults to entry) and explicit subfile.
	for _, tc := range []struct{ rel, want, ctPrefix string }{
		{"", html1, "text/html"},
		{"assets/app.js", js, "application/javascript"},
		{"index.html", html1, "text/html"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, u.Path, nil)
		if err := e.svc.ServeRender(rec, req, res1.Artifact.ID, 1, token, tc.rel); err != nil {
			t.Fatalf("ServeRender(rel=%q): %v", tc.rel, err)
		}
		if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
			t.Fatalf("ServeRender(rel=%q) = status %d body %q; want %q", tc.rel, rec.Code, rec.Body.String(), tc.want)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.ctPrefix) {
			// Go's mime table may report text/javascript or application/javascript for .js.
			if tc.ctPrefix == "application/javascript" && strings.HasPrefix(ct, "text/javascript") {
				continue
			}
			t.Fatalf("ServeRender Content-Type = %q; want prefix %q", ct, tc.ctPrefix)
		}
	}

	// Expired token -> 403.
	expiredTok := e.arts.Token(res1.Artifact.ID, 1, time.Now().Add(-time.Hour))
	rec := httptest.NewRecorder()
	err = e.svc.ServeRender(rec, httptest.NewRequest(http.MethodGet, "/", nil), res1.Artifact.ID, 1, expiredTok, "")
	mustStatus(t, err, http.StatusForbidden)
	if rec.Body.Len() != 0 {
		t.Fatalf("ServeRender with expired token wrote body: %q", rec.Body.String())
	}

	// Wrong token / wrong version token -> 403.
	for _, badTok := range []string{"bad", "12345.abcdef", e.arts.Token(res1.Artifact.ID, 2, time.Now().Add(time.Hour))} {
		rec := httptest.NewRecorder()
		err := e.svc.ServeRender(rec, httptest.NewRequest(http.MethodGet, "/", nil), res1.Artifact.ID, 1, badTok, "")
		mustStatus(t, err, http.StatusForbidden)
	}
	// Valid signature for nonexistent artifact/version passes auth and returns 404; bad signature returns 403.
	tokForGhost := e.arts.Token("art_ghost", 1, time.Now().Add(time.Hour))
	err = e.svc.ServeRender(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), "art_ghost", 1, tokForGhost, "")
	mustStatus(t, err, http.StatusNotFound)
	err = e.svc.ServeRender(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), res1.Artifact.ID, 99,
		e.arts.Token(res1.Artifact.ID, 99, time.Now().Add(time.Hour)), "")
	mustStatus(t, err, http.StatusNotFound)

	// Valid token + path traversal -> error, no file leaked.
	err = e.svc.ServeRender(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), res1.Artifact.ID, 1, token, "../../package.zip")
	if err == nil || apperr.Status(err) < 400 || apperr.Status(err) >= 500 {
		t.Fatalf("ServeRender traversal err = %v; want 4xx error", err)
	}

	// DownloadZip.
	zipPath, fileName, err := e.svc.DownloadZip(ctx, res1.Artifact.ID, 1)
	if err != nil || fileName != "arch-v1.zip" {
		t.Fatalf("DownloadZip = (%q, %q, %v)", zipPath, fileName, err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("downloaded zip not readable: %v", err)
	}
	zr.Close()
	_, _, err = e.svc.DownloadZip(ctx, res1.Artifact.ID, 99)
	mustStatus(t, err, http.StatusNotFound)
	_, _, err = e.svc.DownloadZip(ctx, "art_missing", 1)
	mustStatus(t, err, http.StatusNotFound)
	_, _, err = e.svc.RenderURL(ctx, res1.Artifact.ID, 99, "")
	mustStatus(t, err, http.StatusNotFound)

	// Invalid publish inputs.
	b64 := base64.StdEncoding.EncodeToString(zip1)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: strings.Repeat("名", 101), Source: service.ArtifactSource{ContentBase64: b64}})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "x", Kind: "BAD KIND", Source: service.ArtifactSource{ContentBase64: b64}})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: "prj_missing", Name: "x", Source: service.ArtifactSource{ContentBase64: b64}})
	mustStatus(t, err, http.StatusNotFound)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "x", PublishedBy: "invalid",
		Source: service.ArtifactSource{ContentBase64: b64},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{ProjectID: p.ID, Name: "x", Source: service.ArtifactSource{}})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "x",
		Source: service.ArtifactSource{ContentBase64: b64, URL: "https://example.com/x.zip"},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "x", Source: service.ArtifactSource{ContentBase64: "%%%invalid-base64%%%"},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "x", Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString([]byte("not a zip"))},
	})
	mustStatus(t, err, http.StatusBadRequest)
	_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: p.ID, Name: "x", Entry: "missing.html", Source: service.ArtifactSource{ContentBase64: b64},
	})
	mustStatus(t, err, http.StatusBadRequest)
}

func TestArtifactUploadRootsAndURLSource(t *testing.T) {
	zipData := makeZipBytes(t, map[string]string{"index.html": "<p>from file</p>"})
	outsideDir := t.TempDir()
	allowedDir := t.TempDir()
	outsideZip := filepath.Join(outsideDir, "outside.zip")
	allowedZip := filepath.Join(allowedDir, "inside.zip")
	if err := os.WriteFile(outsideZip, zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(allowedZip, zipData, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("no AllowedUploadRoots configured rejects file_path", func(t *testing.T) {
		e := newService(t)
		p := createTestProject(t, e, "P")
		_, err := e.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
			ProjectID: p.ID, Name: "f",
			Source: service.ArtifactSource{FilePath: outsideZip},
		})
		mustStatus(t, err, http.StatusForbidden)
	})

	t.Run("AllowedUploadRoots enforced including symlinks", func(t *testing.T) {
		e := newService(t, func(c *config.Config) { c.AllowedUploadRoots = []string{allowedDir} })
		ctx := context.Background()
		p := createTestProject(t, e, "P")

		// Inside root by absolute path works.
		res, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
			ProjectID: p.ID, Name: "ok-abs", Source: service.ArtifactSource{FilePath: allowedZip},
		})
		if err != nil || res.Version.Version != 1 {
			t.Fatalf("FilePath inside root rejected: %v", err)
		}
		// Relative path resolved under root works.
		if _, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
			ProjectID: p.ID, Name: "ok-rel", Source: service.ArtifactSource{FilePath: "inside.zip"},
		}); err != nil {
			t.Fatalf("relative FilePath inside root rejected: %v", err)
		}

		// Outside root (existing file) -> 403.
		_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
			ProjectID: p.ID, Name: "bad-outside", Source: service.ArtifactSource{FilePath: outsideZip},
		})
		mustStatus(t, err, http.StatusForbidden)

		// Traversal path escaping root -> 403 or 400, never succeeds.
		traversal := filepath.Join(allowedDir, "..", filepath.Base(outsideDir), "outside.zip")
		_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
			ProjectID: p.ID, Name: "bad-traversal", Source: service.ArtifactSource{FilePath: traversal},
		})
		if err == nil || apperr.Status(err) < 400 || apperr.Status(err) >= 500 {
			t.Fatalf("traversal outside AllowedUploadRoots err = %v; want 4xx", err)
		}

		// Symlink inside root pointing outside root -> 403 (EvalSymlinks).
		link := filepath.Join(allowedDir, "escape-link.zip")
		if err := os.Symlink(outsideZip, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}
		_, err = e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
			ProjectID: p.ID, Name: "bad-symlink", Source: service.ArtifactSource{FilePath: link},
		})
		mustStatus(t, err, http.StatusForbidden)
	})

	t.Run("URL source offline via httptest with private fetch opt-in", func(t *testing.T) {
		hits := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			if r.URL.Path != "/pkg.zip" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipData)
		}))
		defer ts.Close()

		// Default AllowPrivateFetch=false refuses loopback URL (400 with download failure).
		eBlocked := newService(t)
		pB := createTestProject(t, eBlocked, "P")
		_, err := eBlocked.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
			ProjectID: pB.ID, Name: "from-url", Source: service.ArtifactSource{URL: ts.URL + "/pkg.zip"},
		})
		mustStatus(t, err, http.StatusBadRequest)
		if hits != 0 {
			t.Fatalf("SSRF guard did not block loopback connection (server got %d requests)", hits)
		}

		// AllowPrivateFetch=true allows the httptest server.
		eAllow := newService(t, func(c *config.Config) { c.AllowPrivateFetch = true })
		pA := createTestProject(t, eAllow, "P")
		res, err := eAllow.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
			ProjectID: pA.ID, Name: "from-url", Source: service.ArtifactSource{URL: ts.URL + "/pkg.zip"},
		})
		if err != nil || !res.Created || res.Version.FileCount != 1 {
			t.Fatalf("PublishArtifact via URL with AllowPrivateFetch=true failed: %+v err=%v", res, err)
		}
		if hits != 1 {
			t.Fatalf("expected 1 request to httptest server, got %d", hits)
		}

		// Invalid scheme -> 400; non-200 status -> 400.
		_, err = eAllow.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
			ProjectID: pA.ID, Name: "bad-scheme", Source: service.ArtifactSource{URL: "ftp://127.0.0.1/pkg.zip"},
		})
		mustStatus(t, err, http.StatusBadRequest)
		_, err = eAllow.svc.PublishArtifact(context.Background(), service.PublishArtifactInput{
			ProjectID: pA.ID, Name: "http-404", Source: service.ArtifactSource{URL: ts.URL + "/missing.zip"},
		})
		mustStatus(t, err, http.StatusBadRequest)
	})
}
