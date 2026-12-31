package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

// inviteCodeReq carries an invite's code in the body, since URLs end up in logs.
type inviteCodeReq struct {
	Code string `json:"code"`
}

// Anyone can send a request with an invite's code, so little of it is read, and
// not for long. punkd has no timeout for reading other requests.
const (
	maxInviteCodeBytes  = 1 << 10
	inviteCodeReadLimit = 10 * time.Second
)

// readInviteCode reads the code from the body of a request that needs no key.
func (s *Server) readInviteCode(w http.ResponseWriter, r *http.Request) (string, error) {
	if err := s.checkAuthOn(); err != nil {
		return "", err
	}
	conn := http.NewResponseController(w)
	_ = conn.SetReadDeadline(time.Now().Add(inviteCodeReadLimit)) // not supported by every ResponseWriter
	r.Body = http.MaxBytesReader(unwrapResponseWriter(w), r.Body, maxInviteCodeBytes)
	var req inviteCodeReq
	if err := decodeJSON(w, r, &req); err != nil {
		return "", err
	}
	// Reading goes on while the store works, and failing would cancel that.
	_ = conn.SetReadDeadline(time.Time{})
	return req.Code, nil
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
	code, err := s.readInviteCode(w, r)
	if err != nil {
		return err
	}
	invite, err := s.svc.LookUpInvite(r.Context(), code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, invite)
	return nil
}

func (s *Server) handleUseInvite(w http.ResponseWriter, r *http.Request) error {
	code, err := s.readInviteCode(w, r)
	if err != nil {
		return err
	}
	created, err := s.svc.UseInvite(r.Context(), code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, created)
	return nil
}
