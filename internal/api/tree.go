package api

import (
	"net/http"

	"github.com/vss-island/punk-records/internal/domain"
)

func (s *Server) handleFactTree(w http.ResponseWriter, r *http.Request) error {
	tree, err := s.as(r).FactTree(r.Context(), domain.FactTreeInput{Context: factCaller(r), Query: r.URL.Query().Get("q")})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tree)
	return nil
}
