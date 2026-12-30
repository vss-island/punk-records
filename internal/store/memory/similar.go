package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

func (s *Store) SimilarOlder(_ context.Context, q store.SimilarOlderQuery) (map[uuid.UUID][]store.SimilarFact, error) {
	if q.Scope.IsZero() {
		return nil, fmt.Errorf("query needs a scope: %w", domain.ErrInvalidInput)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	var scope []factRecord
	for _, rec := range s.facts {
		if f := rec.fact; f.CompanyID == q.CompanyID && f.Scope == q.Scope && f.Status == domain.StatusActive && !expired(f, now) {
			scope = append(scope, rec)
		}
	}
	slices.SortFunc(scope, func(a, b factRecord) int { return store.OldestFirst(a.fact, b.fact) })

	out := map[uuid.UUID][]store.SimilarFact{}
	for i, rec := range scope {
		if !slices.Contains(q.Facts, rec.fact.ID) {
			continue
		}
		var similar []store.SimilarFact
		for _, older := range slices.Backward(scope[:i]) { // so that ties are newest first
			if !older.emb.Comparable(rec.emb) {
				continue
			}
			if sim := older.emb.CosineSimilarity(rec.emb); sim >= q.MinSimilarity {
				similar = append(similar, store.SimilarFact{ID: older.fact.ID, Similarity: sim})
			}
		}
		slices.SortStableFunc(similar, func(a, b store.SimilarFact) int { return cmp.Compare(b.Similarity, a.Similarity) })
		if len(similar) > 0 {
			out[rec.fact.ID] = similar[:min(q.PerFact, len(similar))]
		}
	}
	return out, nil
}
