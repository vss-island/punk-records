package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store"
	"github.com/vss-island/punk-records/internal/store/memory"
)

// usesStore counts the facts in each RecordUses call, and fails while err is set.
type usesStore struct {
	store.Store
	err   error
	calls []int
}

func (s *usesStore) RecordUses(ctx context.Context, day time.Time, facts []store.FactRef) error {
	if s.err != nil {
		return s.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.calls = append(s.calls, len(facts))
	return s.Store.RecordUses(ctx, day, facts)
}

func TestSearchesRecordTheirFirstResultsAsUsed(t *testing.T) {
	ctx := context.Background()
	st := &usesStore{Store: memory.New()}
	svc := New(st, embedder.NewLocalHash(256))
	co, err := svc.UpsertCompany(ctx, "acme", "Acme")
	if err != nil {
		t.Fatal(err)
	}
	caller := domain.CallerContext{CompanySlug: "acme"}
	var ids []uuid.UUID
	for i := range 6 {
		res, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: caller, ScopeType: domain.ScopeCompany, Content: fmt.Sprintf("connection limit number %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, res.Fact.ID)
	}
	search := func(limit int) []domain.ScoredFact {
		t.Helper()
		// As the handlers do, through a copy for the caller.
		found, err := svc.As(domain.Unauthenticated()).SearchFacts(ctx, domain.SearchFactsInput{Context: caller, Query: "connection limit", Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	uses := func() map[uuid.UUID]time.Time {
		t.Helper()
		got, err := st.LastUses(ctx, co.ID, ids)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	search(1)
	if err := svc.SaveUses(ctx); err != nil || len(st.calls) != 0 {
		t.Errorf("a search for one result was recorded: %v, %v", st.calls, err)
	}

	found := search(0)
	if len(found) != 6 {
		t.Fatalf("found %d facts, want all 6", len(found))
	}
	st.err = errors.New("store is down")
	if err := svc.SaveUses(ctx); !errors.Is(err, st.err) {
		t.Errorf("SaveUses = %v, want the store's error", err)
	}
	st.err = nil
	if err := svc.SaveUses(ctx); err != nil {
		t.Fatal(err)
	}
	got := uses()
	for i, f := range found {
		if _, used := got[f.Fact.ID]; used != (i < usedResults) {
			t.Errorf("result %d: used = %v", i+1, used)
		}
	}

	// The same day again needs no write.
	search(0)
	if err := svc.SaveUses(ctx); err != nil || len(st.calls) != 1 || st.calls[0] != usedResults {
		t.Errorf("wrote %v facts, %v; want %d once", st.calls, err, usedResults)
	}

	// The next day does.
	svc.uses.note(time.Now().AddDate(0, 0, 1), found[:1])
	if err := svc.SaveUses(ctx); err != nil {
		t.Fatal(err)
	}
	if want := store.DayOf(time.Now().AddDate(0, 0, 1)); !uses()[found[0].Fact.ID].Equal(want) {
		t.Errorf("last use = %v, want %v", uses()[found[0].Fact.ID], want)
	}
}

func TestUsesAreSavedOnTheWayOut(t *testing.T) {
	st := &usesStore{Store: memory.New()}
	svc := New(st, embedder.NewLocalHash(256))
	svc.uses.note(time.Now(), []domain.ScoredFact{{Fact: domain.Fact{ID: uuid.New()}}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.KeepSavingUses(ctx, time.Hour, time.Second)
	if len(st.calls) != 1 {
		t.Errorf("%d writes when stopped, want 1", len(st.calls))
	}
}
