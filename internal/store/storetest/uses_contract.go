package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// The latest day of a fact is kept, whatever the order they come in, and only
// its own company sees it.
func testUses(t *testing.T, st store.Store) {
	ctx := context.Background()
	o, other := newOrg(t, st), newOrg(t, st)
	emb := embedding(t, mainModel, 1, 0, 0, 0)
	a := insert(t, st, newFact(o, domain.CompanyScope(), "a", emb), nil)
	b := insert(t, st, newFact(o, domain.CompanyScope(), "b", emb), nil)
	unused := insert(t, st, newFact(o, domain.CompanyScope(), "unused", emb), nil)

	day := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	record := func(at time.Time, facts ...uuid.UUID) {
		t.Helper()
		refs := make([]store.FactRef, len(facts))
		for i, id := range facts {
			refs[i] = store.FactRef{CompanyID: o.company.ID, ID: id}
		}
		if err := st.RecordUses(ctx, at, refs); err != nil {
			t.Fatalf("RecordUses: %v", err)
		}
	}
	record(day.Add(23*time.Hour), a.ID, b.ID)
	// Still the first of March in UTC.
	record(time.Date(2027, 3, 2, 1, 0, 0, 0, time.FixedZone("", 2*60*60)), a.ID)
	record(day.AddDate(0, 0, 2), b.ID, uuid.New())
	record(day.AddDate(0, 0, 1), b.ID)
	record(day)

	ids := []uuid.UUID{a.ID, b.ID, unused.ID, uuid.New()}
	got, err := st.LastUses(ctx, o.company.ID, ids)
	if err != nil {
		t.Fatalf("LastUses: %v", err)
	}
	if len(got) != 2 || !got[a.ID].Equal(day) || !got[b.ID].Equal(day.AddDate(0, 0, 2)) {
		t.Errorf("LastUses = %v, want %s on March 1 and %s on March 3", got, a.ID, b.ID)
	}
	if got, err := st.LastUses(ctx, other.company.ID, ids); err != nil || len(got) != 0 {
		t.Errorf("LastUses of another company = %v, %v; want none", got, err)
	}
	if got, err := st.LastUses(ctx, o.company.ID, nil); err != nil || len(got) != 0 {
		t.Errorf("LastUses of no facts = %v, %v; want none", got, err)
	}

	since, err := st.UsesRecordedSince(ctx)
	if err != nil || since.IsZero() || since.After(time.Now().Add(time.Minute)) {
		t.Errorf("UsesRecordedSince = %v, %v; want a time in the past", since, err)
	}
	if again, err := st.UsesRecordedSince(ctx); err != nil || !again.Equal(since) {
		t.Errorf("UsesRecordedSince = %v, then %v, %v; want the same", since, again, err)
	}
}
