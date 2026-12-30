package api

import (
	"net/http"

	"github.com/vss-island/punk-records/internal/domain"
)

func (s *Server) handleAttention(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _, err := pageParams(q)
	if err != nil {
		return err
	}
	res, err := s.as(r).Attention(r.Context(), domain.AttentionInput{
		Context:   listCaller(r),
		ScopeType: domain.ScopeType(q.Get("scope_type")),
		Reason:    domain.AttentionReason(q.Get("reason")),
		Limit:     limit,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}
