package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/service"
)

func (s *Server) handleListProposals(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := pageParams(r.URL.Query())
	if err != nil {
		return err
	}
	facts, err := s.as(r).ListProposals(r.Context(), domain.ListProposalsInput{Context: factCaller(r), Limit: limit, Offset: offset})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"facts": facts})
	return nil
}

// handleReview handles approving or rejecting a proposed fact, whichever decide does.
func (s *Server) handleReview(decide func(*service.Service, context.Context, domain.CallerContext, uuid.UUID) (*domain.Fact, error)) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		fact, err := decide(s.as(r), r.Context(), factCaller(r), id)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, fact)
		return nil
	}
}
