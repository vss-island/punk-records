package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// What a client needs to find out which facts of its copy are out of date.
func testCurrentFacts(t *testing.T, st store.Store) {
	ctx := context.Background()
	o, other := newOrg(t, st), newOrg(t, st)
	emb := embedding(t, mainModel, 1, 0, 0, 0)
	team := domain.TeamScope(o.teams[0].ID)

	kept := insert(t, st, newFact(o, domain.CompanyScope(), "kept", emb), nil)
	old := insert(t, st, newFact(o, team, "old", emb), nil)
	replacement := insert(t, st, newFact(o, team, "new", emb), &old.ID)
	archived := insert(t, st, newFact(o, team, "archived", emb), nil)
	if err := st.ArchiveFact(ctx, o.company.ID, archived.ID); err != nil {
		t.Fatal(err)
	}
	past := newFact(o, team, "expired", emb)
	past.ExpiresAt = new(time.Now().Add(-time.Hour))
	expired := insert(t, st, past, nil)
	proposed, err := st.ProposeFact(ctx, newFact(o, domain.CompanyScope(), "proposed", emb), &kept.ID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := insert(t, st, newFact(other, domain.CompanyScope(), "foreign", emb), nil)
	titled, err := st.SetSummary(ctx, o.company.ID, replacement.ID, "New", "")
	if err != nil {
		t.Fatal(err)
	}

	current, err := st.ListCurrent(ctx, o.company.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]domain.CurrentFact{}
	for _, f := range current {
		got[f.ID] = f
	}
	if len(current) != 2 || got[kept.ID].Scope != domain.CompanyScope() || got[replacement.ID].Scope != team {
		t.Errorf("ListCurrent = %+v, want %s and %s", current, kept.ID, replacement.ID)
	}
	if at := got[replacement.ID].SummaryAddedAt; got[kept.ID].SummaryAddedAt != nil || at == nil || !at.Equal(*titled.SummaryAddedAt) {
		t.Errorf("ListCurrent = %+v, want only a time for the summary added at %v", current, titled.SummaryAddedAt)
	}
	if none, err := st.ListCurrent(ctx, uuid.New()); err != nil || none == nil || len(none) != 0 {
		t.Errorf("ListCurrent of an unknown company = %v, %v; want none", none, err)
	}

	want := map[uuid.UUID]domain.FactState{
		kept.ID: domain.StateCurrent, old.ID: domain.StateSuperseded, replacement.ID: domain.StateCurrent,
		archived.ID: domain.StateArchived, expired.ID: domain.StateExpired, proposed.ID: domain.StateProposed,
	}
	ids := []uuid.UUID{foreign.ID, uuid.New()}
	for id := range want {
		ids = append(ids, id)
	}
	lives, err := st.Lifecycles(ctx, o.company.ID, ids)
	if err != nil || len(lives) != len(want) {
		t.Fatalf("Lifecycles = %+v, %v; want those of %v", lives, err, want)
	}
	for id, state := range want {
		if l := lives[id]; l.State() != state || (l.SupersededBy != nil) != (id == old.ID) {
			t.Errorf("Lifecycles[%s] = %+v, want it to be %s", id, l, state)
		}
	}
	if by := lives[old.ID].SupersededBy; by != nil && *by != replacement.ID {
		t.Errorf("%s was superseded by %s, want %s", old.ID, by, replacement.ID)
	}
	if none, err := st.Lifecycles(ctx, o.company.ID, nil); err != nil || len(none) != 0 {
		t.Errorf("Lifecycles of no facts = %v, %v; want none", none, err)
	}
}
