package resp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// similarPage is how many vectors SimilarOlder reads for a fact at first. Newer
// facts are among them, so it reads maxPage if that isn't enough.
const similarPage = 50

// SimilarOlder implements store.Store with one search for each fact. They are
// not in one transaction, during which Redis would serve nobody else.
func (s *Store) SimilarOlder(ctx context.Context, q store.SimilarOlderQuery) (map[uuid.UUID][]store.SimilarFact, error) {
	if q.Scope.IsZero() {
		return nil, fmt.Errorf("query needs a scope: %w", domain.ErrInvalidInput)
	}
	keys := make([]string, len(q.Facts))
	for i, id := range q.Facts {
		keys[i] = factKey(q.CompanyID, id)
	}
	records, err := loadAll[record](ctx, s, keys)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	match := filter(domain.StatusActive, nil, now)
	out := map[uuid.UUID][]store.SimilarFact{}
	for _, r := range records {
		if r == nil || r.Fact.Scope != q.Scope || r.Fact.Status != domain.StatusActive || expired(r.Fact.ExpiresAt, now) {
			continue
		}
		similar, err := s.similarOlder(ctx, r.Fact, q, match)
		if err != nil {
			return nil, err
		}
		if len(similar) > 0 {
			out[r.Fact.ID] = similar
		}
	}
	return out, nil
}

func (s *Store) similarOlder(ctx context.Context, f domain.Fact, q store.SimilarOlderQuery, match string) ([]store.SimilarFact, error) {
	set := vectorSet(f.CompanyID, f.Scope, f.EmbeddingModel, f.EmbeddingDim, false)
	for count := similarPage; ; count = maxPage {
		reply, err := s.do(ctx, vectorSearch(set, "ELE", newestFirst(f), count, match)...)
		if isMissingVector(err) { // it was archived, replaced, or embedded again since
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		hits, err := parseHits(reply, store.SearchQuery{MinSimilarity: q.MinSimilarity}, 1)
		if err != nil {
			return nil, err
		}
		full := len(hits) == count
		slices.SortFunc(hits, mostSimilarFirst)
		var out []store.SimilarFact
		for _, h := range hits {
			older := domain.Fact{ID: h.id, CreatedAt: time.Unix(0, h.created)}
			if store.OldestFirst(older, f) < 0 && len(out) < q.PerFact {
				out = append(out, store.SimilarFact{ID: h.id, Similarity: h.similarity})
			}
		}
		// Redis returns any of several equally similar vectors, so newer ones
		// may be missing if the page ends among those.
		tied := len(out) > 0 && out[len(out)-1].Similarity == hits[len(hits)-1].similarity
		if !full || count == maxPage || len(out) == q.PerFact && !tied {
			return out, nil
		}
	}
}

// isMissingVector reports whether err is that a search names a vector which
// isn't in the set. Redis and Tortoise say so in the same words.
func isMissingVector(err error) bool {
	var answer redis.Error
	return errors.As(err, &answer) && answer.Error() == "ERR element not found in set"
}
