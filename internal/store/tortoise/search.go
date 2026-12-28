package tortoise

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/vss96/punk-records/internal/domain"
	"github.com/vss96/punk-records/internal/store"
)

// maxFilterBytes is how long a filter can be in Tortoise.
const maxFilterBytes = 8 << 10

// hit is a vector that a search found, with the score of its fact.
type hit struct {
	id                                           uuid.UUID
	created                                      int64 // in nanoseconds since 1970
	similarity, scopeWeight, verification, score float64
}

// Search implements store.Store. Tortoise compares every vector of a scope, so
// all searches are exact.
func (s *Store) Search(ctx context.Context, q store.SearchQuery) ([]domain.ScoredFact, error) {
	found, err := s.search(ctx, q)
	if err != nil {
		return nil, err
	}
	return found[0], nil
}

// SearchWithScopeWide implements store.Store.
func (s *Store) SearchWithScopeWide(ctx context.Context, q store.SearchQuery) (ranked, scopeWide []domain.ScoredFact, err error) {
	if limit, _ := q.Limits(); limit < 2 {
		ranked, err = s.Search(ctx, q)
		return ranked, nil, err
	}
	// Both at once, before it is known whether the second one is needed: that is
	// the way to get them from one moment, and few facts are scope-wide.
	wide := q
	wide.ScopeWideOnly = true
	found, err := s.search(ctx, q, wide)
	if err != nil {
		return nil, nil, err
	}
	if !q.Fills(found[0]) {
		return found[0], nil, nil
	}
	return found[0], found[1], nil
}

// search runs queries that differ only in ScopeWideOnly, all at one moment.
func (s *Store) search(ctx context.Context, queries ...store.SearchQuery) ([][]domain.ScoredFact, error) {
	q := queries[0]
	out := make([][]domain.ScoredFact, len(queries))
	if len(q.Scopes) == 0 {
		for i := range out {
			out[i] = []domain.ScoredFact{}
		}
		return out, nil
	}
	if q.Query.IsZero() {
		return nil, fmt.Errorf("query embedding is required: %w", domain.ErrInvalidInput)
	}
	status := cmp.Or(q.Status, domain.StatusActive)
	if status != domain.StatusActive && status != domain.StatusProposed {
		return nil, fmt.Errorf("only active and proposed facts can be searched, not %s: %w", status, domain.ErrInvalidInput)
	}
	match := filter(status, q.Tags, time.Now())
	if len(match) > maxFilterBytes {
		return nil, fmt.Errorf("the tags to search for are too long: %w", domain.ErrInvalidInput)
	}

	limit, perScope := q.Limits()
	vector := vectorBytes(q.Query)
	var commands [][]any
	for _, q := range queries {
		for _, scope := range q.Scopes {
			if scope.IsZero() {
				return nil, fmt.Errorf("query needs a scope: %w", domain.ErrInvalidInput)
			}
			set := vectorSet(q.CompanyID, scope, q.Query.Model(), q.Query.Dim(), q.ScopeWideOnly)
			args := []any{"VSIM", set, "FP32", vector, "WITHSCORES", "WITHATTRIBS", "COUNT", min(perScope, maxPage), "FILTER", match}
			if q.MinSimilarity > -1 {
				args = append(args, "EPSILON", strconv.FormatFloat(epsilon(q.MinSimilarity), 'g', -1, 64))
			}
			commands = append(commands, args)
		}
	}
	replies, err := s.readAll(ctx, commands)
	if err != nil {
		return nil, err
	}

	ranked := make([][]hit, len(queries))
	var ids []uuid.UUID // of all queries, one after the other
	for i, q := range queries {
		for j, scope := range q.Scopes {
			hits, err := parseHits(replies[i*len(q.Scopes)+j], q, q.Weights.WeightFor(scope.Type()))
			if err != nil {
				return nil, err
			}
			ranked[i] = append(ranked[i], hits...)
		}
		slices.SortFunc(ranked[i], rankedFirst)
		ranked[i] = ranked[i][:min(limit, len(ranked[i]))]
		for _, h := range ranked[i] {
			ids = append(ids, h.id)
		}
	}
	facts, err := s.factsAs(ctx, q.CompanyID, ids, status)
	if err != nil {
		return nil, err
	}
	for i, hits := range ranked {
		out[i] = make([]domain.ScoredFact, len(hits))
		for j, h := range hits {
			out[i][j] = domain.ScoredFact{
				Fact: facts[j], Similarity: h.similarity, ScopeWeight: h.scopeWeight,
				VerificationWeight: h.verification, FinalScore: h.score,
			}
		}
		facts = facts[len(hits):]
	}
	return out, nil
}

// epsilon is the EPSILON that leaves out what is less similar than least. It is
// a little too large, so that rounding never drops a fact that parseHits would
// keep, and always above 0, as it must be.
func epsilon(least float64) float64 { return math.Max(0, (1-least)/2) + 1e-9 }

// parseHits reads the answer to VSIM: the name, score, and attributes of each
// vector, one after the other.
func parseHits(reply any, q store.SearchQuery, weight float64) ([]hit, error) {
	fields, ok := reply.([]any)
	if !ok || len(fields)%3 != 0 {
		return nil, fmt.Errorf("unexpected answer to VSIM: %T", reply)
	}
	var out []hit
	for row := range slices.Chunk(fields, 3) {
		name, nameOK := row[0].(string)
		score, scoreOK := row[1].(string)
		raw, rawOK := row[2].(string)
		if !nameOK || !scoreOK || !rawOK {
			return nil, fmt.Errorf("unexpected answer to VSIM: %T, %T, %T", row[0], row[1], row[2])
		}
		number, err := strconv.ParseFloat(score, 64)
		if err != nil {
			return nil, fmt.Errorf("score of %q: %w", name, err)
		}
		var a attributes
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return nil, fmt.Errorf("attributes of %q: %w", name, err)
		}
		id, age, err := parsePosition(name)
		if err != nil {
			return nil, err
		}
		// Scores go from 0 for opposite vectors to 1.
		h := hit{id: id, created: math.MaxInt64 - age, similarity: 2*number - 1, scopeWeight: weight, verification: 1}
		if h.similarity < q.MinSimilarity {
			continue
		}
		if !a.Verified {
			h.verification = q.UnverifiedWeight
		}
		h.score = h.similarity * h.scopeWeight * h.verification
		out = append(out, h)
	}
	return out, nil
}

// rankedFirst orders hits by score, then newest first.
func rankedFirst(a, b hit) int {
	return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.created, a.created), bytes.Compare(a.id[:], b.id[:]))
}
