package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"dev-assistant/internal/apperr"
	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/service"
)

// ---- collaboration links: owner side ---------------------------------------

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) error {
	shares, err := s.svc.ListShareLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": nonNil(shares)})
	return nil
}

func (s *Server) createShare(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Note string `json:"note"`
		Mode string `json:"mode"`
	}
	if err := s.decodeOptional(w, r, &body); err != nil {
		return err
	}
	dto, secret, err := s.svc.CreateShareLink(r.Context(), r.PathValue("id"), body.Mode, body.Note)
	if err != nil {
		return err
	}
	s.writeShareCreated(w, r, dto, secret)
	return nil
}

func (s *Server) listCollectionShares(w http.ResponseWriter, r *http.Request) error {
	shares, err := s.svc.ListCollectionShareLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": nonNil(shares)})
	return nil
}

func (s *Server) createCollectionShare(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Note string `json:"note"`
		Mode string `json:"mode"`
	}
	if err := s.decodeOptional(w, r, &body); err != nil {
		return err
	}
	dto, secret, err := s.svc.CreateCollectionShareLink(r.Context(), r.PathValue("id"), body.Mode, body.Note)
	if err != nil {
		return err
	}
	s.writeShareCreated(w, r, dto, secret)
	return nil
}

// writeShareCreated answers a link creation. The link is returned once; only
// its hash is stored.
func (s *Server) writeShareCreated(w http.ResponseWriter, r *http.Request, dto *service.ShareLinkDTO, secret string) {
	p := "/s/" + secret
	link := p
	if base := s.svc.BaseURL(r); base != "" {
		link = base + p
	}
	writeJSON(w, http.StatusCreated, map[string]any{"share": dto, "path": p, "url": link})
}

func (s *Server) revokeShare(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RevokeShareLink(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

// ---- collaboration links: collaborator side --------------------------------
//
// These handlers are reachable without a session. The link token in the path
// authorizes the request; the mode of the link decides which of them work and
// the scope of the link decides what they may reach.

func (s *Server) shareOverview(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.ShareOverview(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) shareMap(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.ShareMap(r.Context(), r.PathValue("token"), r.PathValue("mapID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) shareAnswers(w http.ResponseWriter, r *http.Request) error {
	var in service.ShareAnswersInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	meta, err := s.svc.SubmitShareAnswers(r.Context(), r.PathValue("token"), r.PathValue("mapID"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"meta": meta})
	return nil
}

func (s *Server) shareListMaps(w http.ResponseWriter, r *http.Request) error {
	maps, err := s.svc.ShareListMaps(r.Context(), r.PathValue("token"), r.PathValue("projectID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"maps": nonNil(maps)})
	return nil
}

func (s *Server) shareCreateMap(w http.ResponseWriter, r *http.Request) error {
	var in service.CreateMapInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	m, err := s.svc.ShareCreateMap(r.Context(), r.PathValue("token"), r.PathValue("projectID"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"map": m})
	return nil
}

func (s *Server) shareMapView(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.ShareGetMap(r.Context(), r.PathValue("token"), r.PathValue("mapID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) shareSaveDraft(w http.ResponseWriter, r *http.Request) error {
	var in service.SaveDraftInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	meta, err := s.svc.ShareSaveDraft(r.Context(), r.PathValue("token"), r.PathValue("mapID"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meta)
	return nil
}

func (s *Server) sharePreviewChangelog(w http.ResponseWriter, r *http.Request) error {
	preview, err := s.svc.SharePreviewChangelog(r.Context(), r.PathValue("token"), r.PathValue("mapID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, preview)
	return nil
}

func (s *Server) sharePublishMap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Note string `json:"note"`
	}
	if err := s.decodeOptional(w, r, &body); err != nil {
		return err
	}
	result, err := s.svc.SharePublishMap(r.Context(), r.PathValue("token"), r.PathValue("mapID"), body.Note)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, result)
	return nil
}

func (s *Server) shareListRevisions(w http.ResponseWriter, r *http.Request) error {
	revisions, err := s.svc.ShareListRevisions(r.Context(), r.PathValue("token"), r.PathValue("mapID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": nonNil(revisions)})
	return nil
}

func (s *Server) shareGetRevision(w http.ResponseWriter, r *http.Request) error {
	minor, err := pathInt(r, "minor")
	if err != nil {
		return err
	}
	detail, err := s.svc.ShareGetRevision(r.Context(), r.PathValue("token"), r.PathValue("mapID"), minor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revision": struct {
			service.RevisionDTO
			Snapshot *mindmap.Tree `json:"snapshot"`
		}{RevisionDTO: detail.Revision, Snapshot: detail.Snapshot},
	})
	return nil
}

func (s *Server) shareRestoreMap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Minor *int `json:"minor"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	if body.Minor == nil || *body.Minor < 0 {
		return apperr.BadRequest("缺少有效的版本号 minor")
	}
	meta, err := s.svc.ShareRestore(r.Context(), r.PathValue("token"), r.PathValue("mapID"), *body.Minor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meta)
	return nil
}

func (s *Server) shareDiffMap(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	from, err := strconv.Atoi(q.Get("from"))
	if err != nil || from < 0 {
		return apperr.BadRequest("参数 from 不合法")
	}
	to := q.Get("to")
	if to == "" {
		to = "draft"
	}
	result, err := s.svc.ShareDiff(r.Context(), r.PathValue("token"), r.PathValue("mapID"), from, to)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

func (s *Server) shareMapChanges(w http.ResponseWriter, r *http.Request) error {
	var since *service.Version
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		v, err := service.ParseVersion(raw)
		if err != nil {
			return err
		}
		since = &v
	}
	changes, err := s.svc.ShareChanges(r.Context(), r.PathValue("token"), r.PathValue("mapID"), since)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, changes)
	return nil
}

func (s *Server) shareDeleteMap(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.ShareDeleteMap(r.Context(), r.PathValue("token"), r.PathValue("mapID")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

func (s *Server) shareListArtifacts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.svc.ShareListArtifacts(r.Context(), r.PathValue("token"), r.PathValue("projectID"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": nonNil(list)})
	return nil
}

func (s *Server) shareGetArtifact(w http.ResponseWriter, r *http.Request) error {
	view, err := s.svc.ShareGetArtifact(r.Context(), r.PathValue("token"), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) shareUpdateArtifact(w http.ResponseWriter, r *http.Request) error {
	var in service.ArtifactInput
	if err := s.decode(w, r, &in); err != nil {
		return err
	}
	a, err := s.svc.ShareUpdateArtifact(r.Context(), r.PathValue("token"), r.PathValue("id"), in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"artifact": a})
	return nil
}

func (s *Server) shareDeleteArtifact(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.ShareDeleteArtifact(r.Context(), r.PathValue("token"), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}

func (s *Server) shareRenderURL(w http.ResponseWriter, r *http.Request) error {
	version, err := pathInt(r, "n")
	if err != nil {
		return err
	}
	link, expires, err := s.svc.ShareRenderURL(r.Context(), r.PathValue("token"), r.PathValue("id"), version, "")
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": link, "expires_at": expires})
	return nil
}

func (s *Server) shareDownloadArtifact(w http.ResponseWriter, r *http.Request) error {
	version, err := pathInt(r, "n")
	if err != nil {
		return err
	}
	file, name, err := s.svc.ShareDownloadZip(r.Context(), r.PathValue("token"), r.PathValue("id"), version)
	if err != nil {
		return err
	}
	serveZip(w, r, file, name)
	return nil
}

// ---- collaboration links: MCP tokens ---------------------------------------

func (s *Server) shareMCPInfo(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.svc.ListShareTokens(r.Context(), r.PathValue("token")); err != nil {
		return err
	}
	endpoint := s.endpoint(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"server_name": ServerName,
		"endpoint":    endpoint,
		"snippets":    s.snippets(endpoint),
	})
	return nil
}

func (s *Server) shareListTokens(w http.ResponseWriter, r *http.Request) error {
	tokens, err := s.svc.ListShareTokens(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": nonNil(tokens)})
	return nil
}

func (s *Server) shareCreateToken(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := s.decode(w, r, &body); err != nil {
		return err
	}
	dto, secret, err := s.svc.CreateShareToken(r.Context(), r.PathValue("token"), body.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": dto, "secret": secret, "endpoint": s.endpoint(r),
	})
	return nil
}

func (s *Server) shareRevokeToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RevokeShareToken(r.Context(), r.PathValue("token"), r.PathValue("id")); err != nil {
		return err
	}
	writeNoContent(w)
	return nil
}
