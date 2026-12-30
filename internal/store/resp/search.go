package resp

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
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// maxFilterBytes is how long a filter can be, which is the limit of Tortoise.
const maxFilterBytes = 8 << 10

// maxTies is how many more vectors a search reads than it needs. If several are
// just as similar as the last one, Redis returns any of them, and the newest
// have to be chosen here.
const maxTies = 50

// hit is a vector that a search found, with the score of its fact.
type hit struct {
	id                                           uuid.UUID
	verified                                     bool
	created                                      int64 // in nanoseconds since 1970
	similarity, scopeWeight, verification, score float64
}

// Search implements store.Store. All searches are exact: see vectorSearch.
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
			commands = append(commands, vectorSearch(set, "FP32", vector, min(perScope+maxTies, maxPage), match))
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
			slices.SortFunc(hits, mostSimilarFirst)
			ranked[i] = append(ranked[i], hits[:min(perScope, len(hits))]...)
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
			f := facts[j]
			// Like in factsAs, a fact that was verified since is shown as it was scored.
			if !h.verified {
				f.LastVerifiedAt, f.LastVerifiedBy, f.LastVerifiedAgent, f.LastVerifiedCommits = nil, "", "", nil
			}
			out[i][j] = domain.ScoredFact{
				Fact: f, Similarity: h.similarity, ScopeWeight: h.scopeWeight,
				VerificationWeight: h.verification, FinalScore: h.score,
			}
		}
		facts = facts[len(hits):]
	}
	return out, nil
}

// vectorSearch is the command that finds the vectors of set most similar to
// target, which is a vector if kind is FP32 and the name of one if it is ELE.
// TRUTH makes Redis compare all of them, as Tortoise always does, because a
// duplicate that a search misses is stored again (ADR-0011). There is no limit to
// the distance, as EPSILON means another one in Redis 8.2.
func vectorSearch(set, kind string, target any, count int, match string) []any {
	return []any{"VSIM", set, kind, target, "WITHSCORES", "WITHATTRIBS", "COUNT", count, "FILTER", match, "TRUTH"}
}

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
		h := hit{id: id, verified: a.Verified, created: math.MaxInt64 - age, similarity: 2*number - 1, scopeWeight: weight, verification: 1}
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

// mostSimilarFirst orders the hits of one scope by similarity, then newest first.
func mostSimilarFirst(a, b hit) int {
	return cmp.Or(cmp.Compare(b.similarity, a.similarity), cmp.Compare(b.created, a.created), bytes.Compare(a.id[:], b.id[:]))
}

// rankedFirst orders hits by score, then newest first.
func rankedFirst(a, b hit) int {
	return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.created, a.created), bytes.Compare(a.id[:], b.id[:]))
}
