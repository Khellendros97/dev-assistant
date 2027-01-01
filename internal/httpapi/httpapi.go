// Package httpapi serves the REST API, the signed artifact renderer and the
// embedded web UI over HTTP.
package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/service"
)

// ServerName is the MCP server name shown on the settings page.
const ServerName = "dev-assistant"

const sessionCookie = "da_session"

// Server wires the HTTP routes onto the application service.
type Server struct {
	svc     *service.Service
	tools   []service.ToolInfo
	web     fs.FS
	version string
	limiter *loginLimiter
	mux     *http.ServeMux
}

// New builds the HTTP server. web may be nil when the frontend is not built;
// tools lists the MCP tools for the settings page.
func New(svc *service.Service, tools []service.ToolInfo, web fs.FS, version string) *Server {
	if tools == nil {
		tools = []service.ToolInfo{}
	}
	s := &Server{
		svc:     svc,
		tools:   tools,
		web:     web,
		version: version,
		limiter: newLoginLimiter(),
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handle(s.health))
	m.HandleFunc("POST /api/auth/login", s.handle(s.login))
	m.HandleFunc("POST /api/auth/logout", s.handle(s.logout))
	m.HandleFunc("GET /api/auth/me", s.handle(s.me))
	m.HandleFunc("POST /api/auth/password", s.handle(s.changePassword))

	m.HandleFunc("GET /api/mcp-info", s.handle(s.mcpInfo))
	m.HandleFunc("GET /api/mcp-tokens", s.handle(s.listTokens))
	m.HandleFunc("POST /api/mcp-tokens", s.handle(s.createToken))
	m.HandleFunc("DELETE /api/mcp-tokens/{id}", s.handle(s.revokeToken))

	m.HandleFunc("GET /api/projects", s.handle(s.listProjects))
	m.HandleFunc("POST /api/projects", s.handle(s.createProject))
	m.HandleFunc("GET /api/projects/{id}", s.handle(s.getProject))
	m.HandleFunc("PATCH /api/projects/{id}", s.handle(s.updateProject))
	m.HandleFunc("DELETE /api/projects/{id}", s.handle(s.deleteProject))
	m.HandleFunc("GET /api/projects/{id}/maps", s.handle(s.listMaps))
	m.HandleFunc("POST /api/projects/{id}/maps", s.handle(s.createMap))
	m.HandleFunc("GET /api/projects/{id}/artifacts", s.handle(s.listArtifacts))
	m.HandleFunc("GET /api/projects/{id}/shares", s.handle(s.listShares))
	m.HandleFunc("POST /api/projects/{id}/shares", s.handle(s.createShare))
	m.HandleFunc("DELETE /api/shares/{id}", s.handle(s.revokeShare))

	m.HandleFunc("GET /api/collections/{id}/shares", s.handle(s.listCollectionShares))
	m.HandleFunc("POST /api/collections/{id}/shares", s.handle(s.createCollectionShare))

	m.HandleFunc("GET /api/collections", s.handle(s.listCollections))
	m.HandleFunc("POST /api/collections", s.handle(s.createCollection))
	m.HandleFunc("PATCH /api/collections/{id}", s.handle(s.updateCollection))
	m.HandleFunc("DELETE /api/collections/{id}", s.handle(s.deleteCollection))

	m.HandleFunc("GET /api/maps/{id}", s.handle(s.getMap))
	m.HandleFunc("GET /api/maps/{id}/meta", s.handle(s.mapMeta))
	m.HandleFunc("PUT /api/maps/{id}/draft", s.handle(s.saveDraft))
	m.HandleFunc("GET /api/maps/{id}/preview-changelog", s.handle(s.previewChangelog))
	m.HandleFunc("POST /api/maps/{id}/publish", s.handle(s.publishMap))
	m.HandleFunc("POST /api/maps/{id}/restore", s.handle(s.restoreMap))
	m.HandleFunc("GET /api/maps/{id}/revisions", s.handle(s.listRevisions))
	m.HandleFunc("GET /api/maps/{id}/revisions/{minor}", s.handle(s.getRevision))
	m.HandleFunc("GET /api/maps/{id}/diff", s.handle(s.diffMap))
	m.HandleFunc("GET /api/maps/{id}/changes", s.handle(s.mapChanges))
	m.HandleFunc("DELETE /api/maps/{id}", s.handle(s.deleteMap))

	m.HandleFunc("GET /api/artifacts/{id}", s.handle(s.getArtifact))
	m.HandleFunc("PATCH /api/artifacts/{id}", s.handle(s.updateArtifact))
	m.HandleFunc("DELETE /api/artifacts/{id}", s.handle(s.deleteArtifact))
	m.HandleFunc("GET /api/artifacts/{id}/versions/{n}/render-url", s.handle(s.renderURL))
	m.HandleFunc("GET /api/artifacts/{id}/versions/{n}/download", s.handle(s.downloadArtifact))

	m.HandleFunc("GET /api/inbox", s.handle(s.inbox))

	// Collaboration links carry their own token and need no session.
	m.HandleFunc("GET /api/share/{token}", s.handle(s.shareOverview))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}", s.handle(s.shareMap))
	m.HandleFunc("PUT /api/share/{token}/maps/{mapID}/answers", s.handle(s.shareAnswers))

	// Reading and writing through a link; the mode of the link gates these.
	m.HandleFunc("GET /api/share/{token}/projects/{projectID}/maps", s.handle(s.shareListMaps))
	m.HandleFunc("POST /api/share/{token}/projects/{projectID}/maps", s.handle(s.shareCreateMap))
	m.HandleFunc("GET /api/share/{token}/projects/{projectID}/artifacts", s.handle(s.shareListArtifacts))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/view", s.handle(s.shareMapView))
	m.HandleFunc("PUT /api/share/{token}/maps/{mapID}/draft", s.handle(s.shareSaveDraft))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/preview-changelog", s.handle(s.sharePreviewChangelog))
	m.HandleFunc("POST /api/share/{token}/maps/{mapID}/publish", s.handle(s.sharePublishMap))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/revisions", s.handle(s.shareListRevisions))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/revisions/{minor}", s.handle(s.shareGetRevision))
	m.HandleFunc("POST /api/share/{token}/maps/{mapID}/restore", s.handle(s.shareRestoreMap))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/diff", s.handle(s.shareDiffMap))
	m.HandleFunc("GET /api/share/{token}/maps/{mapID}/changes", s.handle(s.shareMapChanges))
	m.HandleFunc("DELETE /api/share/{token}/maps/{mapID}", s.handle(s.shareDeleteMap))
	m.HandleFunc("GET /api/share/{token}/artifacts/{id}", s.handle(s.shareGetArtifact))
	m.HandleFunc("PATCH /api/share/{token}/artifacts/{id}", s.handle(s.shareUpdateArtifact))
	m.HandleFunc("DELETE /api/share/{token}/artifacts/{id}", s.handle(s.shareDeleteArtifact))
	m.HandleFunc("GET /api/share/{token}/artifacts/{id}/versions/{n}/render-url", s.handle(s.shareRenderURL))
	m.HandleFunc("GET /api/share/{token}/artifacts/{id}/versions/{n}/download", s.handle(s.shareDownloadArtifact))

	// A read-write link may mint MCP tokens bound to itself.
	m.HandleFunc("GET /api/share/{token}/mcp-info", s.handle(s.shareMCPInfo))
	m.HandleFunc("GET /api/share/{token}/mcp-tokens", s.handle(s.shareListTokens))
	m.HandleFunc("POST /api/share/{token}/mcp-tokens", s.handle(s.shareCreateToken))
	m.HandleFunc("DELETE /api/share/{token}/mcp-tokens/{id}", s.handle(s.shareRevokeToken))

	m.HandleFunc("/api/", s.handle(s.apiNotFound))
	m.HandleFunc("/", s.serveWeb)
}

// ServeHTTP applies the authentication and security rules that are common to
// all routes and then dispatches to the router.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	p := r.URL.Path
	switch {
	case p == "/api/auth/login" || p == "/api/health":
		// Public endpoints.
	case strings.HasPrefix(p, "/api/"):
		h.Set("Cache-Control", "no-store")
		if !sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "跨站请求被拒绝"})
			return
		}
		// A collaboration link authorizes itself with the token in its path.
		if !strings.HasPrefix(p, "/api/share/") && !s.svc.Authenticate(r.Context(), sessionToken(r)) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
			return
		}
	case strings.HasPrefix(p, "/a/"):
		s.serveArtifact(w, r)
		return
	default:
		h.Set("X-Frame-Options", "DENY")
	}
	s.mux.ServeHTTP(w, r)
}

type handler func(http.ResponseWriter, *http.Request) error

func (s *Server) handle(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			writeError(w, err)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		log.Printf("响应序列化失败：%v", err)
		http.Error(w, `{"error":"服务器内部错误"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeNoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

func writeError(w http.ResponseWriter, err error) {
	status := apperr.Status(err)
	var conflict *service.DraftConflict
	if errors.As(err, &conflict) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     conflict.Error(),
			"draft_rev": conflict.DraftRev,
		})
		return
	}
	if status >= http.StatusInternalServerError {
		log.Printf("请求失败：%v", err)
	}
	writeJSON(w, status, map[string]string{"error": apperr.Message(err)})
}

// decode reads a JSON request body within the configured size limit.
func (s *Server) decode(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Body == nil {
		return apperr.BadRequest("请求体不能为空")
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.svc.Config().MaxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			return apperr.BadRequest("请求体超过大小限制")
		case errors.Is(err, io.EOF):
			return apperr.BadRequest("请求体不能为空")
		default:
			return apperr.BadRequest("请求体不是合法的 JSON：%v", err)
		}
	}
	return nil
}

func pathInt(r *http.Request, name string) (int, error) {
	v, err := strconv.Atoi(r.PathValue(name))
	if err != nil || v < 0 {
		return 0, apperr.BadRequest("参数 %s 不合法", name)
	}
	return v, nil
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func isSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// sameOrigin rejects state-changing requests that a browser issued from another
// site. Requests without an Origin header (curl, same-origin GETs) pass.
func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	for _, host := range []string{r.Host, strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))} {
		if host != "" && strings.EqualFold(u.Host, host) {
			return true
		}
	}
	return false
}

// clientIP returns the address used for rate limiting. The forwarded header is
// only trusted when the request arrives from a local reverse proxy.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				return last
			}
		}
	}
	return host
}

const (
	loginWindow      = time.Minute
	loginMaxFailures = 10
	limiterMaxSize   = 4096
)

type loginEntry struct {
	failures int
	first    time.Time
}

// loginLimiter counts failed logins per address within a sliding window.
type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginEntry
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: map[string]*loginEntry{}}
}

func (l *loginLimiter) prune(now time.Time) {
	for ip, e := range l.entries {
		if now.Sub(e.first) >= loginWindow {
			delete(l.entries, ip)
		}
	}
}

func (l *loginLimiter) blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.entries) > limiterMaxSize {
		l.prune(now)
	}
	e, ok := l.entries[ip]
	if !ok || now.Sub(e.first) >= loginWindow {
		return false
	}
	return e.failures >= loginMaxFailures
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.entries) > limiterMaxSize {
		l.prune(now)
	}
	e, ok := l.entries[ip]
	if !ok || now.Sub(e.first) >= loginWindow {
		l.entries[ip] = &loginEntry{failures: 1, first: now}
		return
	}
	e.failures++
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

// serveArtifact serves the files of a package version under a signed URL:
// /a/{artifactID}/{version}/{token}/{path...}
func (s *Server) serveArtifact(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/a/"), "/", 4)
	if len(parts) < 3 || parts[0] == "" || parts[2] == "" {
		writeError(w, apperr.NotFound("产物地址不完整"))
		return
	}
	version, err := strconv.Atoi(parts[1])
	if err != nil || version < 0 {
		writeError(w, apperr.NotFound("产物版本不合法"))
		return
	}
	rel := ""
	if len(parts) == 4 {
		rel = parts[3]
	}
	if err := s.svc.ServeRender(w, r, parts[0], version, parts[2], rel); err != nil {
		writeError(w, err)
	}
}

var webContentTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json; charset=utf-8",
	".map": "application/json; charset=utf-8", ".webmanifest": "application/manifest+json",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".txt": "text/plain; charset=utf-8", ".xml": "application/xml; charset=utf-8",
	".wasm": "application/wasm",
}

func webContentType(name string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ct, ok := webContentTypes[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return http.DetectContentType(data)
}

// serveWeb serves the embedded frontend and falls back to index.html for
// client-side routes.
func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.web == nil {
		http.Error(w, "前端尚未构建", http.StatusNotFound)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	data, err := fs.ReadFile(s.web, name)
	if err != nil {
		if path.Ext(name) != "" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		name = "index.html"
		if data, err = fs.ReadFile(s.web, name); err != nil {
			http.Error(w, "前端尚未构建", http.StatusNotFound)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", webContentType(name, data))
	if strings.HasPrefix(name, "assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

// endpoint returns the MCP endpoint for the settings page.
func (s *Server) endpoint(r *http.Request) string {
	if base := s.svc.BaseURL(r); base != "" {
		return base + "/mcp"
	}
	return s.svc.DefaultEndpoint()
}

func (s *Server) snippets(endpoint string) map[string]string {
	generic := fmt.Sprintf(`{
  "mcpServers": {
    "dev-assistant": {
      "type": "streamable-http",
      "url": %q,
      "headers": { "Authorization": "Bearer <令牌>" }
    }
  }
}`, endpoint)
	dsh := fmt.Sprintf(`# cordis.patch.yml（DSH 配置包，package.json 中声明 "dsh": { "bundle": { "patch": "./cordis.patch.yml" } }）
- insert:
    - id: dev-assistant-mcp
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: dev-assistant
        transport: streamable-http
        url: %s
        headers:
          Authorization: 'Bearer <令牌>'
        failOnStartupError: true`, endpoint)
	curl := fmt.Sprintf(`# 1) initialize：协商协议版本，从响应头取 mcp-session-id
curl -sS -D /tmp/mcp-headers -o /tmp/mcp-init.json -X POST %[1]s \
  -H 'Authorization: Bearer <令牌>' \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'
SID=$(awk 'BEGIN{IGNORECASE=1} /^mcp-session-id:/ {gsub(/\r/,"",$2); print $2}' /tmp/mcp-headers)

# 2) notifications/initialized：通知握手完成（返回 202，无响应体）
curl -sS -o /dev/null -X POST %[1]s \
  -H 'Authorization: Bearer <令牌>' -H "Mcp-Session-Id: $SID" -H 'MCP-Protocol-Version: 2025-06-18' \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","method":"notifications/initialized"}'

# 3) tools/list：列出全部工具
curl -sS -X POST %[1]s \
  -H 'Authorization: Bearer <令牌>' -H "Mcp-Session-Id: $SID" -H 'MCP-Protocol-Version: 2025-06-18' \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
# 令牌无效或已吊销返回 HTTP 401；跳过第 1、2 步直接调用会得到 JSON-RPC 错误 -32600`, endpoint)
	return map[string]string{"generic": generic, "dsh": dsh, "curl": curl}
}
