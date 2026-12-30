package store

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

func TestSearchLimits(t *testing.T) {
	for _, tc := range []struct{ limit, perScope, wantLimit, wantPerScope int }{
		{0, 0, 10, 20},
		{-1, -1, 10, 20},
		{1, 0, 1, 2},
		{7, 0, 7, 14},
		{7, 3, 7, 3},
		{math.MaxInt / 2, 0, math.MaxInt / 2, math.MaxInt - 1},
		{math.MaxInt/2 + 1, 0, math.MaxInt/2 + 1, math.MaxInt/2 + 1}, // twice that would overflow
		{math.MaxInt, 0, math.MaxInt, math.MaxInt},
	} {
		limit, perScope := SearchQuery{Limit: tc.limit, PerScopeLimit: tc.perScope}.Limits()
		if limit != tc.wantLimit || perScope != tc.wantPerScope {
			t.Errorf("Limits() with %d and %d = %d, %d; want %d, %d", tc.limit, tc.perScope, limit, perScope, tc.wantLimit, tc.wantPerScope)
		}
	}
}

func TestSearchFills(t *testing.T) {
	for _, tc := range []struct {
		limit, results int
		want           bool
	}{
		{1, 1, false}, // no second place to give away
		{2, 1, false},
		{2, 2, true},
		{2, 3, true},
		{0, 9, false}, // the default limit is 10
		{0, 10, true},
	} {
		if got := (SearchQuery{Limit: tc.limit}).Fills(make([]domain.ScoredFact, tc.results)); got != tc.want {
			t.Errorf("limit %d with %d results: Fills = %v, want %v", tc.limit, tc.results, got, tc.want)
		}
	}
}

func TestSimilarQueriesDefaultToFive(t *testing.T) {
	for limit, want := range map[int]int{-1: 5, 0: 5, 1: 1, 6: 6} {
		if q := SimilarInScopeQuery(uuid.Nil, domain.CompanyScope(), domain.Embedding{}, 0.5, limit); q.Limit != want || q.PerScopeLimit != want {
			t.Errorf("limit %d: got %d and %d per scope, want %d", limit, q.Limit, q.PerScopeLimit, want)
		}
	}
}
