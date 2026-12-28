package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/config"
	"dev-assistant/internal/httpapi"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
	"dev-assistant/internal/store"
)

const indexHTML = `<!doctype html><html><head><title>SPA</title></head><body><div id="root"></div></body></html>`

type httpEnv struct {
	svc      *service.Service
	arts     *artifacts.Store
	password string
	server   *httptest.Server
	client   *http.Client // carries the session cookie jar
	anon     *http.Client // no cookies
}

func newHTTPEnv(t *testing.T, web fs.FS, opts ...func(*config.Config)) *httpEnv {
	t.Helper()
	cfg := config.Config{
		Addr:         "127.0.0.1:8080",
		DataDir:      t.TempDir(),
		MaxBodyBytes: 64 << 20,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svc := service.New(st, nil, cfg)
	b, err := svc.Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	arts, err := artifacts.NewStore(cfg.ArtifactsDir(), b.Secret)
	if err != nil {
		t.Fatalf("artifacts.NewStore: %v", err)
	}
	svc.SetArtifacts(arts)

	if web == nil {
		web = fstest.MapFS{
			"index.html":    {Data: []byte(indexHTML)},
			"assets/app.js": {Data: []byte(`console.log("app");`)},
		}
	}
	tools := []service.ToolInfo{{Name: "list_projects", Description: "x"}}
	srv := httptest.NewServer(httpapi.New(svc, tools, web, "test"))
	t.Cleanup(srv.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	anon := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &httpEnv{
		svc:      svc,
		arts:     arts,
		password: b.Password,
		server:   srv,
		client:   client,
		anon:     anon,
	}
}

func (e *httpEnv) url(path string) string { return e.server.URL + path }

type rawBody struct {
	data        []byte
	contentType string
}

func doRequest(t *testing.T, client *http.Client, method, fullURL string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case rawBody:
		rdr = bytes.NewReader(b.data)
	case []byte:
		rdr = bytes.NewReader(b)
	case string:
		rdr = strings.NewReader(b)
	default:
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, fullURL, rdr)
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s): %v", method, fullURL, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if rb, ok := body.(rawBody); ok && rb.contentType != "" {
		req.Header.Set("Content-Type", rb.contentType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, fullURL, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body for %s %s: %v", method, fullURL, err)
	}
	return resp, data
}

func doJSON[T any](t *testing.T, client *http.Client, method, fullURL string, body any, wantStatus int, headers map[string]string) T {
	t.Helper()
	resp, data := doRequest(t, client, method, fullURL, body, headers)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d; want %d; body=%s", method, fullURL, resp.StatusCode, wantStatus, data)
	}
	if wantStatus != http.StatusNoContent {
		ct := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("%s %s Content-Type = %q; want application/json", method, fullURL, ct)
		}
	}
	var out T
	if wantStatus != http.StatusNoContent {
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("%s %s unmarshal into %T failed: %v; body=%s", method, fullURL, out, err, data)
		}
	} else if len(bytes.TrimSpace(data)) != 0 {
		t.Fatalf("%s %s 204 response should be empty, got %q", method, fullURL, data)
	}
	return out
}

func expectStatus(t *testing.T, client *http.Client, method, fullURL string, body any, wantStatus int, headers map[string]string) map[string]any {
	t.Helper()
	resp, data := doRequest(t, client, method, fullURL, body, headers)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d; want %d; body=%s", method, fullURL, resp.StatusCode, wantStatus, data)
	}
	if wantStatus != http.StatusNoContent {
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("%s %s error Content-Type = %q; want application/json; body=%s", method, fullURL, ct, data)
		}
	}
	var out map[string]any
	if len(data) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("%s %s unmarshal JSON failed: %v; body=%s", method, fullURL, err, data)
		}
	}
	return out
}

func strptr(s string) *string { return &s }

func loginClient(t *testing.T, e *httpEnv) *http.Client {
	t.Helper()
	body := doJSON[map[string]bool](t, e.client, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": e.password}, http.StatusOK, nil)
	if !body["ok"] {
		t.Fatalf("login response ok != true: %v", body)
	}
	return e.client
}

func TestUnauthenticatedAPIAndHealth(t *testing.T) {
	e := newHTTPEnv(t, nil)

	// Health is public without session cookie.
	health := doJSON[map[string]string](t, e.anon, http.MethodGet, e.url("/api/health"), nil, http.StatusOK, nil)
	if health["status"] != "ok" || health["version"] != "test" {
		t.Fatalf("unexpected /api/health payload: %v", health)
	}

	type call struct {
		method, path string
		body         any
	}
	cases := []call{
		{http.MethodGet, "/api/auth/me", nil},
		{http.MethodGet, "/api/mcp-info", nil},
		{http.MethodGet, "/api/mcp-tokens", nil},
		{http.MethodPost, "/api/mcp-tokens", map[string]any{"name": "x"}},
		{http.MethodGet, "/api/projects", nil},
		{http.MethodPost, "/api/projects", map[string]any{"name": "x"}},
		{http.MethodGet, "/api/projects/prj_x", nil},
		{http.MethodGet, "/api/maps/map_x", nil},
		{http.MethodPut, "/api/maps/map_x/draft", map[string]any{"base_rev": 1, "tree": map[string]any{}}},
		{http.MethodGet, "/api/maps/map_x/revisions", nil},
		{http.MethodPost, "/api/maps/map_x/publish", map[string]any{"note": "x"}},
		{http.MethodGet, "/api/artifacts/art_x", nil},
		{http.MethodGet, "/api/artifacts/art_x/versions/1/render-url", nil},
		{http.MethodGet, "/api/artifacts/art_x/versions/1/download", nil},
		{http.MethodGet, "/api/inbox", nil},
		{http.MethodGet, "/api/unknown", nil},
	}
	for _, tc := range cases {
		resp, data := doRequest(t, e.anon, tc.method, e.url(tc.path), tc.body, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("unauthenticated %s %s = %d; want 401 (body=%s)", tc.method, tc.path, resp.StatusCode, data)
			continue
		}
		var body map[string]string
		if err := json.Unmarshal(data, &body); err != nil || body["error"] != "未登录" {
			t.Errorf("unauthenticated %s %s body = %q (err=%v); want {\"error\":\"未登录\"}", tc.method, tc.path, data, err)
		}
	}

	// Forged session cookie is rejected too.
	forged := &http.Client{
		Timeout: 5 * time.Second,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r.Header.Set("Cookie", "da_session=forged-session-value")
			return http.DefaultTransport.RoundTrip(r)
		}),
	}
	expectStatus(t, forged, http.MethodGet, e.url("/api/projects"), nil, http.StatusUnauthorized, nil)

	// Wrong method on POST-only /api route falls through to the /api/ 404 JSON handler.
	loginClient(t, e)
	expectStatus(t, e.client, http.MethodGet, e.url("/api/auth/login"), nil, http.StatusNotFound, nil)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLoginCookieMeLogoutAndPassword(t *testing.T) {
	e := newHTTPEnv(t, nil)

	// Wrong password -> 401 JSON and no cookie.
	body := expectStatus(t, e.client, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": "not-the-password"}, http.StatusUnauthorized, nil)
	if body["error"] != "口令错误" {
		t.Fatalf("wrong password error message = %v; want 口令错误", body["error"])
	}
	if len(e.client.Jar.Cookies(mustParseURL(t, e.url("/")))) != 0 {
		t.Fatal("wrong password login set cookies in jar")
	}

	// Successful login sets da_session HttpOnly cookie.
	resp, raw := doRequest(t, e.client, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": e.password}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d body=%s", resp.StatusCode, raw)
	}
	var okBody map[string]bool
	if err := json.Unmarshal(raw, &okBody); err != nil || !okBody["ok"] {
		t.Fatalf("login body = %s (err=%v)", raw, err)
	}
	setCookies := resp.Header.Values("Set-Cookie")
	foundCookie := false
	for _, sc := range setCookies {
		if strings.HasPrefix(sc, "da_session=") {
			foundCookie = true
			lower := strings.ToLower(sc)
			if !strings.Contains(lower, "httponly") {
				t.Errorf("da_session Set-Cookie missing HttpOnly: %s", sc)
			}
			if !strings.Contains(lower, "path=/") {
				t.Errorf("da_session Set-Cookie missing Path=/: %s", sc)
			}
			if strings.Contains(lower, "secure") {
				t.Errorf("da_session over plain HTTP should not be Secure: %s", sc)
			}
		}
	}
	if !foundCookie {
		t.Fatalf("login did not set da_session cookie: %v", setCookies)
	}
	jarCookies := e.client.Jar.Cookies(mustParseURL(t, e.url("/")))
	jarHasSession := false
	for _, c := range jarCookies {
		if c.Name == "da_session" {
			jarHasSession = true
			// Note: net/http/cookiejar only populates Name and Value on Cookies() results;
			// HttpOnly persistence is asserted via the Set-Cookie header above.
			if c.Value == "" {
				t.Fatalf("jar da_session cookie value empty: %+v", c)
			}
		}
	}
	if !jarHasSession {
		t.Fatal("cookie jar did not store da_session")
	}

	// /api/auth/me
	me := doJSON[map[string]any](t, e.client, http.MethodGet, e.url("/api/auth/me"), nil, http.StatusOK, nil)
	if me["authenticated"] != true {
		t.Fatalf("/api/auth/me authenticated = %v; want true", me["authenticated"])
	}
	endpoint, _ := me["mcp_endpoint"].(string)
	if endpoint != e.url("/mcp") {
		t.Fatalf("mcp_endpoint = %q; want %q", endpoint, e.url("/mcp"))
	}

	// Change password validation and success (204).
	expectStatus(t, e.client, http.MethodPost, e.url("/api/auth/password"), map[string]string{"current": "wrong", "new": "another-secret-123"}, http.StatusUnauthorized, nil)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/auth/password"), map[string]string{"current": e.password, "new": "tiny"}, http.StatusBadRequest, nil)
	doJSON[map[string]any](t, e.client, http.MethodPost, e.url("/api/auth/password"), map[string]string{"current": e.password, "new": "another-secret-123"}, http.StatusNoContent, nil)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": e.password}, http.StatusUnauthorized, nil)
	newPasswordClient := e.server.Client() // no jar
	newJarClient := &http.Client{Jar: mustJar(t)}
	doJSON[map[string]bool](t, newJarClient, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": "another-secret-123"}, http.StatusOK, nil)
	_ = newPasswordClient

	// Logout -> 204, expires cookie, session no longer valid on subsequent /api call.
	doJSON[map[string]any](t, e.client, http.MethodPost, e.url("/api/auth/logout"), nil, http.StatusNoContent, nil)
	expectStatus(t, e.client, http.MethodGet, e.url("/api/auth/me"), nil, http.StatusUnauthorized, nil)
}

func TestLoginRateLimitAndSecureCookie(t *testing.T) {
	e := newHTTPEnv(t, nil)

	// Use an isolated X-Forwarded-For IP so this test does not poison 127.0.0.1.
	hdr := map[string]string{"X-Forwarded-For": "198.51.100.77"}
	for i := 1; i <= 10; i++ {
		expectStatus(t, e.anon, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": "wrong"}, http.StatusUnauthorized, hdr)
	}
	blocked := expectStatus(t, e.anon, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": e.password}, http.StatusTooManyRequests, hdr)
	if blocked["error"] != "尝试过于频繁，请稍后再试" {
		t.Fatalf("429 error message = %v", blocked["error"])
	}
	// A different client IP is unaffected and its cookie is marked Secure behind https proxy.
	freshHdr := map[string]string{"X-Forwarded-For": "198.51.100.78", "X-Forwarded-Proto": "https"}
	resp, data := doRequest(t, e.anon, http.MethodPost, e.url("/api/auth/login"), map[string]string{"password": e.password}, freshHdr)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login from clean IP failed: %d %s", resp.StatusCode, data)
	}
	sc := strings.Join(resp.Header.Values("Set-Cookie"), "; ")
	if !strings.Contains(strings.ToLower(sc), "secure") {
		t.Fatalf("Set-Cookie behind X-Forwarded-Proto: https should be Secure: %s", sc)
	}
}

func TestMCPInfoAndTokensREST(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)

	info := doJSON[struct {
		ServerName string             `json:"server_name"`
		Version    string             `json:"version"`
		Endpoint   string             `json:"endpoint"`
		Tools      []service.ToolInfo `json:"tools"`
		Snippets   map[string]string  `json:"snippets"`
	}](t, e.client, http.MethodGet, e.url("/api/mcp-info"), nil, http.StatusOK, nil)

	if info.ServerName != "dev-assistant" || info.Version != "test" || info.Endpoint != e.url("/mcp") {
		t.Fatalf("unexpected mcp-info meta: %+v", info)
	}
	if len(info.Tools) != 1 || info.Tools[0].Name != "list_projects" || info.Tools[0].Description != "x" {
		t.Fatalf("mcp-info tools mismatch: %+v", info.Tools)
	}
	for _, key := range []string{"generic", "dsh", "curl"} {
		s, ok := info.Snippets[key]
		if !ok || strings.TrimSpace(s) == "" || !strings.Contains(s, info.Endpoint) {
			t.Fatalf("mcp-info snippet %q missing or not containing endpoint: %q", key, s)
		}
	}

	// Token management via REST.
	list := doJSON[struct {
		Tokens []service.TokenDTO `json:"tokens"`
	}](t, e.client, http.MethodGet, e.url("/api/mcp-tokens"), nil, http.StatusOK, nil)
	if len(list.Tokens) != 1 {
		t.Fatalf("initial tokens = %+v; want default token only", list.Tokens)
	}
	created := doJSON[struct {
		Token  service.TokenDTO `json:"token"`
		Secret string           `json:"secret"`
	}](t, e.client, http.MethodPost, e.url("/api/mcp-tokens"), map[string]any{"name": "agent-token", "expires_in_days": 30}, http.StatusCreated, nil)
	if created.Secret == "" || !strings.HasPrefix(created.Secret, created.Token.Prefix) || created.Token.Name != "agent-token" {
		t.Fatalf("unexpected created token response: %+v", created)
	}
	if _, err := e.svc.VerifyMCPToken(context.Background(), created.Secret); err != nil {
		t.Fatalf("created token does not verify: %v", err)
	}

	// Duplicate name -> 409; bad expires_in_days -> 400.
	expectStatus(t, e.client, http.MethodPost, e.url("/api/mcp-tokens"), map[string]any{"name": "agent-token"}, http.StatusConflict, nil)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/mcp-tokens"), map[string]any{"name": "bad-days", "expires_in_days": 0}, http.StatusBadRequest, nil)

	doJSON[map[string]any](t, e.client, http.MethodDelete, e.url("/api/mcp-tokens/"+created.Token.ID), nil, http.StatusNoContent, nil)
	if _, err := e.svc.VerifyMCPToken(context.Background(), created.Secret); err == nil {
		t.Fatal("revoked token still verifies after REST DELETE")
	}
	expectStatus(t, e.client, http.MethodDelete, e.url("/api/mcp-tokens/"+created.Token.ID), nil, http.StatusNotFound, nil)
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return u
}

func mustJar(t *testing.T) http.CookieJar {
	t.Helper()
	j, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	return j
}

type projectResp struct {
	Project service.ProjectDTO `json:"project"`
}

type mapResp struct {
	Map service.MapDTO `json:"map"`
}

type revListResp struct {
	Revisions []service.RevisionDTO `json:"revisions"`
}

type pubResp struct {
	Revision      service.RevisionDTO `json:"revision"`
	OpenQuestions int                 `json:"open_questions"`
}

func TestMainRESTFlow(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)

	// Empty list returns non-nil arrays.
	emptyList := doJSON[struct {
		Projects []service.ProjectDTO `json:"projects"`
	}](t, e.client, http.MethodGet, e.url("/api/projects"), nil, http.StatusOK, nil)
	if emptyList.Projects == nil || len(emptyList.Projects) != 0 {
		t.Fatalf("initial projects = %#v; want empty non-nil slice", emptyList.Projects)
	}

	// Create project validation + success.
	expectStatus(t, e.client, http.MethodPost, e.url("/api/projects"), map[string]any{"name": "  "}, http.StatusBadRequest, nil)
	prj := doJSON[projectResp](t, e.client, http.MethodPost, e.url("/api/projects"), map[string]string{"name": "商城", "description": "电商系统"}, http.StatusCreated, nil)
	if prj.Project.ID == "" || prj.Project.Name != "商城" {
		t.Fatalf("unexpected created project: %+v", prj.Project)
	}
	pid := prj.Project.ID

	pd := doJSON[service.ProjectDetail](t, e.client, http.MethodGet, e.url("/api/projects/"+pid), nil, http.StatusOK, nil)
	if pd.Project.ID != pid || len(pd.Maps) != 0 || len(pd.Artifacts) != 0 {
		t.Fatalf("unexpected project detail: %+v", pd)
	}
	upd := doJSON[projectResp](t, e.client, http.MethodPatch, e.url("/api/projects/"+pid), map[string]string{"name": "商城Pro", "description": "新描述"}, http.StatusOK, nil)
	if upd.Project.Name != "商城Pro" {
		t.Fatalf("PATCH project name = %q", upd.Project.Name)
	}
	expectStatus(t, e.client, http.MethodGet, e.url("/api/projects/prj_missing"), nil, http.StatusNotFound, nil)

	// Create map (root_text defaults to title when omitted, draft_dirty=false, latest_version=null).
	cmRawResp, cmRaw := doRequest(t, e.client, http.MethodPost, e.url("/api/projects/"+pid+"/maps"), map[string]string{"title": "用户登录与注册"}, nil)
	if cmRawResp.StatusCode != http.StatusCreated {
		t.Fatalf("create map status = %d body=%s", cmRawResp.StatusCode, cmRaw)
	}
	var rawMapObj struct {
		Map map[string]any `json:"map"`
	}
	if err := json.Unmarshal(cmRaw, &rawMapObj); err != nil {
		t.Fatal(err)
	}
	if rawMapObj.Map["latest_version"] != nil || rawMapObj.Map["draft_dirty"] != false || rawMapObj.Map["title"] != "用户登录与注册" {
		t.Fatalf("new map JSON mismatch with docs/api.md: %v", rawMapObj.Map)
	}
	mid, _ := rawMapObj.Map["id"].(string)
	if mid == "" {
		t.Fatalf("created map JSON has no id: %v", rawMapObj.Map)
	}

	ml := doJSON[struct {
		Maps []service.MapDTO `json:"maps"`
	}](t, e.client, http.MethodGet, e.url("/api/projects/"+pid+"/maps"), nil, http.StatusOK, nil)
	if len(ml.Maps) != 1 || ml.Maps[0].ID != mid {
		t.Fatalf("ListMaps over REST = %+v", ml.Maps)
	}

	// GetMap -> MapView with draft tree and null latest.
	view := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	if view.Draft == nil || view.Draft.Root == nil || view.Latest != nil || view.Map.Version != nil || view.Map.NextVersion != "v1.0" {
		t.Fatalf("unexpected initial MapView: %+v", view)
	}

	// Save draft with a question + topic node -> draft_rev increments.
	tree := mindmap.NewTree(view.Draft.Root.Text)
	rootID := tree.Root.ID
	if _, err := tree.Add(rootID, []mindmap.NodeSpec{
		{Type: mindmap.TypeQuestion, Text: "是否支持微信登录？", Options: []string{"支持", "不支持"}},
		{Type: mindmap.TypeTopic, Text: "账号密码登录"},
	}); err != nil {
		t.Fatalf("tree.Add: %v", err)
	}
	newTitle := "登录与注册方案"
	meta := doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+mid+"/draft"),
		service.SaveDraftInput{BaseRev: view.Map.DraftRev, Title: &newTitle, Tree: tree}, http.StatusOK, nil)
	if meta.DraftRev != view.Map.DraftRev+1 || !meta.HasUnpublishedChanges || meta.OpenQuestions != 1 {
		t.Fatalf("SaveDraft meta = %+v", meta)
	}
	mmeta := doJSON[service.MapMeta](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/meta"), nil, http.StatusOK, nil)
	if mmeta.DraftRev != meta.DraftRev || mmeta.OpenQuestions != 1 {
		t.Fatalf("GET meta = %+v; want %+v", mmeta, meta)
	}

	// Preview does not create revisions.
	preview := doJSON[service.Preview](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/preview-changelog"), nil, http.StatusOK, nil)
	if preview.NextVersion != "v1.0" || !preview.HasChanges || preview.ChangelogMD == "" || len(preview.OpenQuestions) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	if revs := doJSON[revListResp](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions"), nil, http.StatusOK, nil); len(revs.Revisions) != 0 {
		t.Fatalf("preview created revisions: %+v", revs.Revisions)
	}

	// Publish v1.0 as user (HTTP publish always sets published_by="user").
	pub1 := doJSON[pubResp](t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/publish"), map[string]string{"note": "首次发布"}, http.StatusCreated, nil)
	if pub1.Revision.Version != "v1.0" || pub1.Revision.Minor != 0 || pub1.Revision.PublishedBy != "user" ||
		pub1.Revision.Note != "首次发布" || pub1.Revision.ChangelogMD == "" || pub1.OpenQuestions != 1 {
		t.Fatalf("publish v1.0 result = %+v", pub1)
	}
	// Empty body also accepted by publish (decodeOptional).
	_, _ = doRequest(t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/publish"), nil, nil)

	// Publishing with no changes -> 400 per docs/api.md.
	noChangeErr := expectStatus(t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/publish"), map[string]string{"note": "empty"}, http.StatusBadRequest, nil)
	if msg, _ := noChangeErr["error"].(string); msg == "" {
		t.Fatal("no-change publish 400 response missing error string")
	}

	// Modify draft and publish v1.1.
	viewAfter1 := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	if viewAfter1.Map.Version == nil || *viewAfter1.Map.Version != "v1.0" || viewAfter1.Latest == nil || viewAfter1.Latest.Version != "v1.0" || viewAfter1.Map.HasUnpublishedChanges {
		t.Fatalf("MapView after v1.0 = %+v", viewAfter1.Map)
	}
	treeV11 := viewAfter1.Draft
	qNode := treeV11.Root.Children[0]
	if _, err := treeV11.Update(qNode.ID, mindmap.NodePatch{Answer: strptr("支持")}); err != nil {
		t.Fatalf("Update answer: %v", err)
	}
	if _, err := treeV11.Add(treeV11.Root.ID, []mindmap.NodeSpec{{Text: "手机号验证码登录"}}); err != nil {
		t.Fatalf("Add phone login: %v", err)
	}
	meta2 := doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+mid+"/draft"),
		service.SaveDraftInput{BaseRev: viewAfter1.Map.DraftRev, Tree: treeV11}, http.StatusOK, nil)
	if meta2.OpenQuestions != 0 {
		t.Fatalf("open questions after answering in draft = %d; want 0", meta2.OpenQuestions)
	}
	pub2 := doJSON[pubResp](t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/publish"), map[string]string{"note": "支持微信与手机号"}, http.StatusCreated, nil)
	if pub2.Revision.Version != "v1.1" || pub2.Revision.Minor != 1 || pub2.Revision.PublishedBy != "user" || pub2.OpenQuestions != 0 {
		t.Fatalf("publish v1.1 = %+v", pub2)
	}

	// Revisions list (without changelog_md/changes keys) and single revision (snapshot per docs/api.md).
	_, revsListRaw := doRequest(t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions"), nil, nil)
	revList := doJSON[revListResp](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions"), nil, http.StatusOK, nil)
	if len(revList.Revisions) != 2 || revList.Revisions[0].Version != "v1.1" || revList.Revisions[1].Version != "v1.0" {
		t.Fatalf("revisions list order/content = %+v", revList.Revisions)
	}
	var listObj struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if err := json.Unmarshal(revsListRaw, &listObj); err != nil {
		t.Fatal(err)
	}
	if _, ok := listObj.Revisions[0]["changelog_md"]; ok {
		t.Error("revisions list should omit changelog_md per docs/api.md")
	}
	if _, ok := listObj.Revisions[0]["changes"]; ok {
		t.Error("revisions list should omit changes per docs/api.md")
	}

	var revOneRaw struct {
		Revision map[string]json.RawMessage `json:"revision"`
	}
	_, rawOne := doRequest(t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions/0"), nil, nil)
	if err := json.Unmarshal(rawOne, &revOneRaw); err != nil {
		t.Fatal(err)
	}
	snapRaw, hasSnap := revOneRaw.Revision["snapshot"]
	if !hasSnap {
		t.Fatalf("revision detail missing revision.snapshot per docs/api.md: %s", rawOne)
	}
	var snapTree mindmap.Tree
	if err := json.Unmarshal(snapRaw, &snapTree); err != nil || snapTree.Root == nil {
		t.Fatalf("snapshot in revision is not a valid tree: %v", err)
	}
	revDetail := doJSON[struct {
		Revision service.RevisionDTO `json:"revision"`
	}](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions/0"), nil, http.StatusOK, nil)
	if revDetail.Revision.Version != "v1.0" || revDetail.Revision.ChangelogMD == "" {
		t.Fatalf("GetRevision(0) meta = %+v", revDetail.Revision)
	}
	expectStatus(t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/revisions/99"), nil, http.StatusNotFound, nil)

	// Diff v1.0 -> v1.1 and v1.0 -> draft.
	diff := doJSON[service.DiffResult](t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/maps/%s/diff?from=0&to=1", mid)), nil, http.StatusOK, nil)
	if diff.Summary.Added != 1 || diff.Summary.Answered != 1 || diff.ChangelogMD == "" || len(diff.Changes) == 0 {
		t.Fatalf("diff from=0&to=1 = %+v", diff)
	}
	diffDraft := doJSON[service.DiffResult](t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/maps/%s/diff?from=1&to=draft", mid)), nil, http.StatusOK, nil)
	if len(diffDraft.Changes) != 0 {
		t.Fatalf("clean draft diff should be empty: %+v", diffDraft)
	}
	expectStatus(t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/maps/%s/diff?from=-1", mid)), nil, http.StatusBadRequest, nil)
	expectStatus(t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/maps/%s/diff?from=abc", mid)), nil, http.StatusBadRequest, nil)

	// Changes (does not ack; since filtering).
	changesAll := doJSON[service.MapChanges](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/changes"), nil, http.StatusOK, nil)
	if changesAll.MapID != mid || changesAll.Title != newTitle || changesAll.LatestVersion == nil || *changesAll.LatestVersion != "v1.1" || len(changesAll.Revisions) != 1 {
		t.Fatalf("changes (no since) = %+v", changesAll)
	}
	changesSince := doJSON[service.MapChanges](t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/changes?since=1.0"), nil, http.StatusOK, nil)
	if len(changesSince.Revisions) != 1 || changesSince.Revisions[0].Version != "v1.1" ||
		changesSince.FromVersion == nil || *changesSince.FromVersion != "v1.0" ||
		changesSince.ToVersion == nil || *changesSince.ToVersion != "v1.1" {
		t.Fatalf("changes?since=1.0 = %+v", changesSince)
	}
	if changesSince.Revisions[0].AckedAt != nil {
		t.Fatal("GET /changes modified acked_at")
	}
	expectStatus(t, e.client, http.MethodGet, e.url("/api/maps/"+mid+"/changes?since=bogus"), nil, http.StatusBadRequest, nil)

	// Inbox: open question is now 0 for this map after v1.1 (we answered it); publish an unanswered question to verify Inbox items.
	treeQ := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil).Draft
	if _, err := treeQ.Add(treeQ.Root.ID, []mindmap.NodeSpec{{Type: mindmap.TypeQuestion, Text: "会话有效期多久合适？", Options: []string{"7天", "30天"}}}); err != nil {
		t.Fatal(err)
	}
	viewForQ := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+mid+"/draft"), service.SaveDraftInput{BaseRev: viewForQ.Map.DraftRev, Tree: treeQ}, http.StatusOK, nil)
	pub3 := doJSON[pubResp](t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/publish"), map[string]string{"note": "补充问题"}, http.StatusCreated, nil)
	if pub3.Revision.Version != "v1.2" || pub3.OpenQuestions != 1 {
		t.Fatalf("publish v1.2 = %+v", pub3)
	}

	inbox := doJSON[service.Inbox](t, e.client, http.MethodGet, e.url("/api/inbox"), nil, http.StatusOK, nil)
	if len(inbox.OpenQuestions) != 1 || inbox.OpenQuestions[0].Text != "会话有效期多久合适？" ||
		inbox.OpenQuestions[0].MapVersion != "v1.2" || inbox.OpenQuestions[0].MapID != mid || inbox.OpenQuestions[0].ProjectID != pid {
		t.Fatalf("Inbox.OpenQuestions = %+v", inbox.OpenQuestions)
	}
	if len(inbox.UnackedRevisions) != 1 || inbox.UnackedRevisions[0].Version != "v1.2" || inbox.UnackedRevisions[0].PublishedBy != "user" {
		t.Fatalf("Inbox.UnackedRevisions = %+v", inbox.UnackedRevisions)
	}

	// Restore minor 0 into draft.
	restored := doJSON[service.MapMeta](t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/restore"), map[string]int{"minor": 0}, http.StatusOK, nil)
	if !restored.HasUnpublishedChanges {
		t.Fatalf("restore to v1.0 should mark unpublished changes: %+v", restored)
	}
	afterRestore := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	if afterRestore.Latest == nil || afterRestore.Latest.Version != "v1.2" {
		t.Fatalf("Restore should not change latest published version: %+v", afterRestore.Latest)
	}
	if afterRestore.Draft.OpenQuestionCount() != 1 {
		t.Fatalf("restored draft from v1.0 expected 1 open question, got %d", afterRestore.Draft.OpenQuestionCount())
	}
	expectStatus(t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/restore"), map[string]int{}, http.StatusBadRequest, nil)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/maps/"+mid+"/restore"), map[string]int{"minor": 42}, http.StatusNotFound, nil)

	// DELETE project -> 204, GET afterwards -> 404.
	doJSON[map[string]any](t, e.client, http.MethodDelete, e.url("/api/projects/"+pid), nil, http.StatusNoContent, nil)
	expectStatus(t, e.client, http.MethodGet, e.url("/api/projects/"+pid), nil, http.StatusNotFound, nil)
	expectStatus(t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusNotFound, nil)
}

func TestDraftSaveConflictHTTP(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)

	prj := doJSON[projectResp](t, e.client, http.MethodPost, e.url("/api/projects"), map[string]string{"name": "冲突测试"}, http.StatusCreated, nil)
	cm := doJSON[mapResp](t, e.client, http.MethodPost, e.url("/api/projects/"+prj.Project.ID+"/maps"), map[string]string{"title": "M"}, http.StatusCreated, nil)
	mid := cm.Map.ID

	view := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	baseRev := view.Map.DraftRev
	tree := view.Draft
	if _, err := tree.Add(tree.Root.ID, []mindmap.NodeSpec{{Text: "节点A"}}); err != nil {
		t.Fatal(err)
	}
	meta := doJSON[service.MapMeta](t, e.client, http.MethodPut, e.url("/api/maps/"+mid+"/draft"),
		service.SaveDraftInput{BaseRev: baseRev, Tree: tree}, http.StatusOK, nil)

	// Retry with stale base_rev -> 409 with error and draft_rev matching docs/api.md.
	resp, raw := doRequest(t, e.client, http.MethodPut, e.url("/api/maps/"+mid+"/draft"),
		service.SaveDraftInput{BaseRev: baseRev, Tree: tree}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale draft save status = %d; want 409; body=%s", resp.StatusCode, raw)
	}
	var conflictBody struct {
		Error    string `json:"error"`
		DraftRev *int   `json:"draft_rev"`
	}
	if err := json.Unmarshal(raw, &conflictBody); err != nil {
		t.Fatalf("409 body not JSON: %v", err)
	}
	if conflictBody.Error == "" || conflictBody.DraftRev == nil || *conflictBody.DraftRev != meta.DraftRev {
		t.Fatalf("409 body = %+v; want error non-empty and draft_rev=%d", conflictBody, meta.DraftRev)
	}
	// Draft was not overwritten by the conflicted write.
	after := doJSON[service.MapView](t, e.client, http.MethodGet, e.url("/api/maps/"+mid), nil, http.StatusOK, nil)
	if after.Map.DraftRev != meta.DraftRev {
		t.Fatalf("conflict write modified draft rev: got %d, want %d", after.Map.DraftRev, meta.DraftRev)
	}
}

func TestForeignOriginRejected(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)
	foreign := map[string]string{"Origin": "https://evil.example.com"}
	sameOriginHdr := map[string]string{"Origin": e.server.URL}

	// Foreign Origin on write requests -> 403 even with valid session cookie.
	b := expectStatus(t, e.client, http.MethodPost, e.url("/api/projects"), map[string]string{"name": "CSRF"}, http.StatusForbidden, foreign)
	if msg, _ := b["error"].(string); msg == "" {
		t.Fatalf("foreign Origin 403 body missing error: %v", b)
	}
	// Project not created by rejected request.
	list := doJSON[struct {
		Projects []service.ProjectDTO `json:"projects"`
	}](t, e.client, http.MethodGet, e.url("/api/projects"), nil, http.StatusOK, nil)
	if len(list.Projects) != 0 {
		t.Fatalf("foreign Origin request created project: %+v", list.Projects)
	}

	// Same Origin write succeeds.
	prj := doJSON[projectResp](t, e.client, http.MethodPost, e.url("/api/projects"), map[string]string{"name": "同源项目"}, http.StatusCreated, sameOriginHdr)
	if prj.Project.ID == "" {
		t.Fatal("same-origin write did not create project")
	}

	// Other write verbs also blocked from foreign origins.
	expectStatus(t, e.client, http.MethodPatch, e.url("/api/projects/"+prj.Project.ID), map[string]string{"name": "hack"}, http.StatusForbidden, foreign)
	expectStatus(t, e.client, http.MethodDelete, e.url("/api/projects/"+prj.Project.ID), nil, http.StatusForbidden, foreign)
	expectStatus(t, e.client, http.MethodPost, e.url("/api/auth/logout"), nil, http.StatusForbidden, foreign)

	// Session is still valid after rejected logout.
	doJSON[map[string]any](t, e.client, http.MethodGet, e.url("/api/auth/me"), nil, http.StatusOK, nil)
	// GET with foreign Origin is not a write and passes sameOrigin (still 200).
	doJSON[map[string]any](t, e.client, http.MethodGet, e.url("/api/projects"), nil, http.StatusOK, foreign)
}

func TestArtifactRenderURLFetchAndDownload(t *testing.T) {
	e := newHTTPEnv(t, nil)
	loginClient(t, e)
	ctx := context.Background()

	prj, err := e.svc.CreateProject(ctx, service.ProjectInput{Name: "产物HTTP测试"})
	if err != nil {
		t.Fatal(err)
	}
	htmlBody := `<!doctype html><html><body><script src="assets/app.js"></script>hi-artifact</body></html>`
	jsBody := `window.__loaded = true;`
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, content := range map[string]string{"index.html": htmlBody, "assets/app.js": jsBody} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	pubRes, err := e.svc.PublishArtifact(ctx, service.PublishArtifactInput{
		ProjectID: prj.ID, Name: "架构图", Kind: "architecture", PublishedBy: "agent",
		Source: service.ArtifactSource{ContentBase64: base64.StdEncoding.EncodeToString(zipBuf.Bytes())},
	})
	if err != nil {
		t.Fatalf("PublishArtifact seed: %v", err)
	}
	aid := pubRes.Artifact.ID

	// List artifacts by project.
	alist := doJSON[struct {
		Artifacts []service.ArtifactDTO `json:"artifacts"`
	}](t, e.client, http.MethodGet, e.url("/api/projects/"+prj.ID+"/artifacts"), nil, http.StatusOK, nil)
	if len(alist.Artifacts) != 1 || alist.Artifacts[0].ID != aid {
		t.Fatalf("project artifacts = %+v", alist.Artifacts)
	}
	aview := doJSON[service.ArtifactView](t, e.client, http.MethodGet, e.url("/api/artifacts/"+aid), nil, http.StatusOK, nil)
	if aview.Artifact.ID != aid || len(aview.Versions) != 1 {
		t.Fatalf("artifact view = %+v", aview)
	}

	// render-url returns {"url": "/a/...", "expires_at": ...} per docs/api.md.
	ru := doJSON[struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expires_at"`
	}](t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/artifacts/%s/versions/1/render-url", aid)), nil, http.StatusOK, nil)
	if !strings.HasPrefix(ru.URL, "/a/"+aid+"/1/") || !strings.HasSuffix(ru.URL, "/index.html") {
		t.Fatalf("render-url url = %q; want /a/%s/1/<token>/index.html per docs/api.md", ru.URL, aid)
	}
	if len(aview.Versions[0].Files) != 2 || aview.Versions[0].Entry != "index.html" {
		t.Fatalf("artifact version files/entry missing or wrong per docs/api.md: %+v", aview.Versions[0])
	}
	if ru.ExpiresAt.Before(time.Now()) {
		t.Fatalf("render-url expires_at in the past: %v", ru.ExpiresAt)
	}

	// Signed URL serves entry file even WITHOUT session cookie (iframe/new tab with cookie also fine).
	anonHTML := doRequestString(t, e.anon, http.MethodGet, e.url(ru.URL), http.StatusOK)
	if anonHTML != htmlBody {
		t.Fatalf("GET %s body = %q; want %q", ru.URL, anonHTML, htmlBody)
	}
	respEntry, _ := doRequest(t, e.client, http.MethodGet, e.url(ru.URL), nil, nil)
	if ct := respEntry.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("entry Content-Type = %q; want text/html", ct)
	}

	// Relative asset resolution carries the signed path prefix.
	baseURL := mustParseURL(t, e.url(ru.URL))
	relAsset, err := url.Parse("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	assetURL := baseURL.ResolveReference(relAsset).String()
	if got := doRequestString(t, e.anon, http.MethodGet, assetURL, http.StatusOK); got != jsBody {
		t.Fatalf("relative asset body = %q; want %q", got, jsBody)
	}

	// Bad signature on /a/... -> 403 JSON error, malformed /a/ path -> 404 JSON error.
	parts := strings.Split(strings.TrimPrefix(ru.URL, "/a/"), "/")
	badTokenPath := "/a/" + parts[0] + "/" + parts[1] + "/wrong.token/index.html"
	expectStatus(t, e.anon, http.MethodGet, e.url(badTokenPath), nil, http.StatusForbidden, nil)
	expiredToken := e.arts.Token(aid, 1, time.Now().Add(-time.Minute))
	expectStatus(t, e.anon, http.MethodGet, e.url("/a/"+aid+"/1/"+expiredToken+"/index.html"), nil, http.StatusForbidden, nil)
	expectStatus(t, e.anon, http.MethodGet, e.url("/a/incomplete"), nil, http.StatusNotFound, nil)

	// Download zip.
	respZip, zipBytes := doRequest(t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/artifacts/%s/versions/1/download", aid)), nil, nil)
	if respZip.StatusCode != http.StatusOK {
		t.Fatalf("download status = %d body=%s", respZip.StatusCode, zipBytes)
	}
	if ct := respZip.Header.Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("download Content-Type = %q; want application/zip", ct)
	}
	cd := respZip.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, "-v1.zip") {
		t.Fatalf("download Content-Disposition = %q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("downloaded bytes not a valid zip: %v", err)
	}
	foundEntry := false
	for _, f := range zr.File {
		if f.Name == "index.html" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil || string(b) != htmlBody {
				t.Fatalf("zip index.html content mismatch: %q err=%v", b, err)
			}
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatal("downloaded zip lacks index.html")
	}

	// Nonexistent versions -> 404 JSON.
	expectStatus(t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/artifacts/%s/versions/99/render-url", aid)), nil, http.StatusNotFound, nil)
	respDL404, dl404Bytes := doRequest(t, e.client, http.MethodGet, e.url(fmt.Sprintf("/api/artifacts/%s/versions/99/download", aid)), nil, nil)
	if respDL404.StatusCode != http.StatusNotFound {
		t.Fatalf("download missing version = %d; want 404; body=%s", respDL404.StatusCode, dl404Bytes)
	}
}

func doRequestString(t *testing.T, client *http.Client, method, fullURL string, wantStatus int) string {
	t.Helper()
	resp, data := doRequest(t, client, method, fullURL, nil, nil)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s = %d; want %d; body=%s", method, fullURL, resp.StatusCode, wantStatus, data)
	}
	return string(data)
}

func TestSPAFallbackAndAPIUnknown(t *testing.T) {
	e := newHTTPEnv(t, fstest.MapFS{
		"index.html":    {Data: []byte(indexHTML)},
		"assets/app.js": {Data: []byte(`console.log("app");`)},
	})

	for _, p := range []string{"/", "/dashboard", "/p/prj_123", "/p/prj_123/maps/map_456", "/settings/tokens"} {
		body := doRequestString(t, e.anon, http.MethodGet, e.url(p), http.StatusOK)
		if body != indexHTML {
			t.Fatalf("GET %s body = %q; want index.html", p, body)
		}
	}

	// Static asset served with content-type and immutable cache header.
	respAsset, assetBody := doRequest(t, e.anon, http.MethodGet, e.url("/assets/app.js"), nil, nil)
	if respAsset.StatusCode != http.StatusOK || string(assetBody) != `console.log("app");` {
		t.Fatalf("asset response = %d %q", respAsset.StatusCode, assetBody)
	}
	if ct := respAsset.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("asset Content-Type = %q", ct)
	}
	// Missing asset path with extension -> 404, not index.html.
	bodyMissingAsset := doRequestString(t, e.anon, http.MethodGet, e.url("/assets/missing.js"), http.StatusNotFound)
	if bodyMissingAsset == indexHTML {
		t.Fatal("missing asset with extension fell back to index.html")
	}
	// Non-GET on SPA -> 405.
	respM, _ := doRequest(t, e.anon, http.MethodPost, e.url("/dashboard"), map[string]string{"x": "y"}, nil)
	if respM.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /dashboard = %d; want 405", respM.StatusCode)
	}

	// /api/unknown returns 404 JSON when authenticated (401 before login).
	expectStatus(t, e.anon, http.MethodGet, e.url("/api/unknown"), nil, http.StatusUnauthorized, nil)
	loginClient(t, e)
	notFound := expectStatus(t, e.client, http.MethodGet, e.url("/api/unknown"), nil, http.StatusNotFound, nil)
	if msg, _ := notFound["error"].(string); msg == "" {
		t.Fatalf("/api/unknown 404 body should contain error string: %v", notFound)
	}
	expectStatus(t, e.client, http.MethodPost, e.url("/api/unknown-write"), map[string]string{"a": "b"}, http.StatusNotFound, nil)
}
