package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
)

// decodeOptional reads a JSON body that may be absent.
func (s *Server) decodeOptional(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.svc.Config().MaxBodyBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return apperr.BadRequest("请求体超过大小限制")
		}
		return apperr.BadRequest("读取请求体失败")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return apperr.BadRequest("请求体不是合法的 JSON")
	}
	return nil
}

// ---- health and authentication -------------------------------------------

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	ip := clientIP(r)
	if s.limiter.blocked(ip) {
		return apperr.New(http.StatusTooManyRequests, "尝试过于频繁，请稍后再试")
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	token, expires, err := s.svc.Login(r.Context(), body.Password)
	if err != nil {
		if apperr.Status(err) == http.StatusUnauthorized {
			s.limiter.fail(ip)
		}
		return err
	}
	s.limiter.reset(ip)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   isSecure(r),
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.Logout(r.Context(), sessionToken(r)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteLaxMode,
	})
	writeNoContent(w)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"mcp_endpoint":  s.endpoint(r),
	})
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	if err := s.svc.ChangePassword(r.Context(), body.Current, body.New); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

// ---- MCP settings ----------------------------------------------------------

func (s *Server) mcpInfo(w http.ResponseWriter, r *http.Request) error {
	endpoint := s.endpoint(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"server_name": ServerName,
		"version":     s.version,
		"endpoint":    endpoint,
		"tools":       s.tools,
		"snippets":    s.snippets(endpoint),
	})
	return nil
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) error {
	tokens, err := s.svc.ListTokens(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": nonNil(tokens)})
	return nil
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name          string `json:"name"`
		ExpiresInDays *int   `json:"expires_in_days"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	dto, secret, err := s.svc.CreateToken(r.Context(), body.Name, body.ExpiresInDays)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": dto, "secret": secret})
	return nil
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RevokeToken(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

// ---- projects --------------------------------------------------------------

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) error {
	projects, err := s.svc.ListProjects(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": nonNil(projects)})
	return nil
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) error {
	var in service.ProjectInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	project, err := s.svc.CreateProject(r.Context(), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": project})
	return nil
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) error {
	detail, err := s.svc.GetProject(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, detail)
	return nil
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) error {
	var in service.ProjectInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	project, err := s.svc.UpdateProject(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
	return nil
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteProject(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

// ---- project collections ---------------------------------------------------

func (s *Server) listCollections(w http.ResponseWriter, r *http.Request) error {
	collections, err := s.svc.ListCollections(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"collections": nonNil(collections)})
	return nil
}

func (s *Server) createCollection(w http.ResponseWriter, r *http.Request) error {
	var in service.CollectionInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	collection, err := s.svc.CreateCollection(r.Context(), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"collection": collection})
	return nil
}

func (s *Server) updateCollection(w http.ResponseWriter, r *http.Request) error {
	var in service.CollectionInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	collection, err := s.svc.UpdateCollection(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"collection": collection})
	return nil
}

func (s *Server) deleteCollection(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteCollection(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

func (s *Server) listMaps(w http.ResponseWriter, r *http.Request) error {
	maps, err := s.svc.ListMaps(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"maps": nonNil(maps)})
	return nil
}

func (s *Server) createMap(w http.ResponseWriter, r *http.Request) error {
	var in service.CreateMapInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	m, err := s.svc.CreateMap(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"map": m})
	return nil
}

func (s *Server) listArtifacts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.svc.ListArtifacts(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": nonNil(list)})
	return nil
}

// ---- maps ------------------------------------------------------------------

func (s *Server) getMap(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.GetMap(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) mapMeta(w http.ResponseWriter, r *http.Request) error {
	meta, err := s.svc.GetMapMeta(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meta)
	return nil
}

func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) error {
	var in service.SaveDraftInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	meta, err := s.svc.SaveDraft(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meta)
	return nil
}

func (s *Server) previewChangelog(w http.ResponseWriter, r *http.Request) error {
	preview, err := s.svc.PreviewChangelog(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, preview)
	return nil
}

func (s *Server) publishMap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Note string `json:"note"`
	}
	if err := s.decodeOptional(w, r, &body); err != nil {
		return err
	}
	result, err := s.svc.Publish(r.Context(), r.PathValue("id"), body.Note, "user")
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, result)
	return nil
}

func (s *Server) restoreMap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Minor *int `json:"minor"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	if body.Minor == nil || *body.Minor < 0 {
		return apperr.BadRequest("缺少有效的版本号 minor")
	}
	meta, err := s.svc.Restore(r.Context(), r.PathValue("id"), *body.Minor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meta)
	return nil
}

func (s *Server) listRevisions(w http.ResponseWriter, r *http.Request) error {
	revisions, err := s.svc.ListRevisions(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": nonNil(revisions)})
	return nil
}

func (s *Server) getRevision(w http.ResponseWriter, r *http.Request) error {
	minor, err := pathInt(r, "minor")
	if err != nil {
		return err
	}
	detail, err := s.svc.GetRevision(r.Context(), r.PathValue("id"), minor)
	if err != nil {
		return err
	}
	// docs/api.md places snapshot inside the revision object.
	writeJSON(w, http.StatusOK, map[string]any{
		"revision": struct {
			service.RevisionDTO
			Snapshot *mindmap.Tree `json:"snapshot"`
		}{RevisionDTO: detail.Revision, Snapshot: detail.Snapshot},
	})
	return nil
}

func (s *Server) diffMap(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	from, err := strconv.Atoi(q.Get("from"))
	if err != nil || from < 0 {
		return apperr.BadRequest("参数 from 不合法")
	}
	to := q.Get("to")
	if to == "" {
		to = "draft"
	}
	result, err := s.svc.Diff(r.Context(), r.PathValue("id"), from, to)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Server) mapChanges(w http.ResponseWriter, r *http.Request) error {
	var since *service.Version
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		v, err := service.ParseVersion(raw)
		if err != nil {
			return err
		}
		since = &v
	}
	changes, err := s.svc.GetChanges(r.Context(), r.PathValue("id"), since)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, changes)
	return nil
}

// ---- artifacts -------------------------------------------------------------

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.GetArtifact(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) updateArtifact(w http.ResponseWriter, r *http.Request) error {
	var in service.ArtifactInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	a, err := s.svc.UpdateArtifact(r.Context(), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifact": a})
	return nil
}

func (s *Server) deleteMap(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteMap(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

func (s *Server) deleteArtifact(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteArtifact(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

func (s *Server) renderURL(w http.ResponseWriter, r *http.Request) error {
	version, err := pathInt(r, "n")
	if err != nil {
		return err
	}
	// docs/api.md specifies a site-relative /a/... URL for the REST render-url endpoint.
	link, expires, err := s.svc.RenderURL(r.Context(), r.PathValue("id"), version, "")
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": link, "expires_at": expires})
	return nil
}

func (s *Server) downloadArtifact(w http.ResponseWriter, r *http.Request) error {
	version, err := pathInt(r, "n")
	if err != nil {
		return err
	}
	file, name, err := s.svc.DownloadZip(r.Context(), r.PathValue("id"), version)
	if err != nil {
		return err
	}
	serveZip(w, r, file, name)
	return nil
}

// serveZip streams an artifact zip as an attachment. name may hold non-ASCII
// characters, so both an ASCII fallback and a UTF-8 form are sent.
func serveZip(w http.ResponseWriter, r *http.Request, file, name string) {
	ascii := strings.Map(func(c rune) rune {
		if c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return '_'
		}
		return c
	}, name)
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name)))
	http.ServeFile(w, r, file)
}

// ---- inbox and fallbacks ---------------------------------------------------

func (s *Server) inbox(w http.ResponseWriter, r *http.Request) error {
	result, err := s.svc.Inbox(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Server) apiNotFound(w http.ResponseWriter, r *http.Request) error {
	return apperr.NotFound("接口不存在")
}
