package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/vss-island/punk-records/internal/domain"
)

func (s *Server) handleAttention(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _, err := pageParams(q)
	if err != nil {
		return err
	}
	var minSimilarity *float64
	if raw := q.Get("min_similarity"); raw != "" {
		m, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return fmt.Errorf("min_similarity must be a number, got %q: %w", raw, domain.ErrInvalidInput)
		}
		minSimilarity = &m
	}
	res, err := s.as(r).Attention(r.Context(), domain.AttentionInput{
		Context:       listCaller(r),
		ScopeType:     domain.ScopeType(q.Get("scope_type")),
		Reason:        domain.AttentionReason(q.Get("reason")),
		Limit:         limit,
		MinSimilarity: minSimilarity,
		After:         q.Get("after"),
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}
