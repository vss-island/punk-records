package storetest

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// Each fact is compared with the older ones that a search of the scope would
// find, and never with a newer one or itself.
func testSimilarOlder(t *testing.T, st store.Store) {
	ctx := context.Background()
	o, other := newOrg(t, st), newOrg(t, st)
	scope := domain.TeamScope(o.teams[0].ID)
	near := embedding(t, mainModel, 1, 0, 0, 0)
	insertIn := func(o org, scope domain.Scope, content string, emb domain.Embedding) uuid.UUID {
		return insert(t, st, newFact(o, scope, content, emb), nil).ID
	}
	first := insertIn(o, scope, "first", near)
	second := insertIn(o, scope, "second", embedding(t, mainModel, 3, 4, 0, 0))  // 0.6 of the first
	third := insertIn(o, scope, "third", embedding(t, mainModel, 20, 0, 0, 0))   // same as the first, 0.6 of the second
	fourth := insertIn(o, scope, "fourth", embedding(t, mainModel, 40, 9, 0, 0)) // 0.976 of the first and third

	// None of these count.
	archived := insertIn(o, scope, "archived", near)
	if err := st.ArchiveFact(ctx, o.company.ID, archived); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	gone := newFact(o, scope, "expired", near)
	gone.ExpiresAt = &past
	expired := insert(t, st, gone, nil).ID
	proposal, err := st.ProposeFact(ctx, newFact(o, scope, "proposed", near), nil)
	if err != nil {
		t.Fatal(err)
	}
	insertIn(o, scope, "another model", embedding(t, "old-model", 1, 0, 0, 0))
	wider := insertIn(o, domain.CompanyScope(), "another scope", near)
	foreign := insertIn(other, domain.CompanyScope(), "another company", near)
	last := insertIn(o, scope, "last", near)

	query := store.SimilarOlderQuery{
		CompanyID: o.company.ID, Scope: scope, MinSimilarity: 0.9, PerFact: 5,
		Facts: []uuid.UUID{first, second, third, fourth, last, archived, expired, proposal.ID, wider, foreign, uuid.New()},
	}
	check := func(want map[uuid.UUID][]uuid.UUID) {
		t.Helper()
		got, err := st.SimilarOlder(ctx, query)
		if err != nil {
			t.Fatalf("SimilarOlder: %v", err)
		}
		if len(got) != len(want) {
			t.Errorf("SimilarOlder found some for %d facts, want %d: %v", len(got), len(want), got)
		}
		for id, wantIDs := range want {
			var gotIDs []uuid.UUID
			for _, s := range got[id] {
				gotIDs = append(gotIDs, s.ID)
			}
			if !slices.Equal(gotIDs, wantIDs) {
				t.Errorf("similar to %s: got %v, want %v", id, gotIDs, wantIDs)
			}
		}
	}
	check(map[uuid.UUID][]uuid.UUID{third: {first}, fourth: {third, first}, last: {third, first, fourth}})
	got, err := st.SimilarOlder(ctx, query)
	if err != nil || len(got[last]) != 3 || math.Abs(got[last][2].Similarity-0.97561) > 1e-4 || math.Abs(got[last][0].Similarity-1) > 1e-4 {
		t.Errorf("similarities of the last fact: %v, %v", got[last], err)
	}

	query.PerFact = 1
	query.MinSimilarity = 0.5
	query.Facts = []uuid.UUID{second, last}
	check(map[uuid.UUID][]uuid.UUID{second: {first}, last: {third}})

	query.Scope = domain.Scope{}
	if _, err := st.SimilarOlder(ctx, query); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("without a scope: got %v, want ErrInvalidInput", err)
	}

	// More newer facts than similarPage of the RESP store.
	busy := domain.TeamScope(o.teams[1].ID)
	query = store.SimilarOlderQuery{CompanyID: o.company.ID, Scope: busy, MinSimilarity: 0.9, PerFact: 2}
	var ids []uuid.UUID
	for range 60 {
		ids = append(ids, insertIn(o, busy, "same", near))
	}
	query.Facts = ids[1:2]
	check(map[uuid.UUID][]uuid.UUID{ids[1]: {ids[0]}})
	// The newest of many that are just as similar.
	query.Facts = ids[59:]
	check(map[uuid.UUID][]uuid.UUID{ids[59]: {ids[58], ids[57]}})
}
