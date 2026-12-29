package httpapi

import (
	"net/http"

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
	}
	if err := s.decodeOptional(w, r, &body); err != nil {
		return err
	}
	dto, secret, err := s.svc.CreateShareLink(r.Context(), r.PathValue("id"), body.Note)
	if err != nil {
		return err
	}
	// The link is returned once; only its hash is stored.
	p := "/s/" + secret
	url := p
	if base := s.svc.BaseURL(r); base != "" {
		url = base + p
	}
	writeJSON(w, http.StatusCreated, map[string]any{"share": dto, "path": p, "url": url})
	return nil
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
// These handlers are reachable without a session. They only expose the project
// the link was created for, and only accept answers to question nodes.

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
