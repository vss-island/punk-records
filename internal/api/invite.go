package api

import (
	"fmt"
	"net/http"

	"github.com/vss-island/punk-records/internal/domain"
)

// inviteCodeReq carries an invite's code in the body, since URLs end up in logs.
type inviteCodeReq struct {
	Code string `json:"code"`
}

// checkAuthOn reports ErrConflict if punkd asks nobody for a key.
func (s *Server) checkAuthOn() error {
	if s.apiKey == "" {
		return fmt.Errorf("punkd runs without authentication, so a key would protect nothing; set PUNK_API_KEY on punkd first: %w", domain.ErrConflict)
	}
	return nil
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) error {
	var req domain.CreateKeyInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := s.checkAuthOn(); err != nil {
		return err
	}
	created, err := s.as(r).CreateInvite(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, created)
	return nil
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) error {
	invites, err := s.as(r).ListOpenInvites(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites})
	return nil
}

func (s *Server) handleCancelInvite(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	invite, err := s.as(r).CancelInvite(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, invite)
	return nil
}

func (s *Server) handleLookUpInvite(w http.ResponseWriter, r *http.Request) error {
	var req inviteCodeReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := s.checkAuthOn(); err != nil {
		return err
	}
	invite, err := s.svc.LookUpInvite(r.Context(), req.Code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, invite)
	return nil
}

func (s *Server) handleUseInvite(w http.ResponseWriter, r *http.Request) error {
	var req inviteCodeReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	if err := s.checkAuthOn(); err != nil {
		return err
	}
	created, err := s.svc.UseInvite(r.Context(), req.Code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, created)
	return nil
}
