package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// Upserting an entity again renames it and keeps its ID, and every way of
// listing shows the new name, sorted by slug, for that company alone.
func testOrgRenames(t *testing.T, st store.Store) {
	ctx := context.Background()
	o, other := newOrg(t, st), newOrg(t, st)
	slug := o.company.Slug

	co, err := st.UpsertCompany(ctx, slug, "New Co")
	if err != nil {
		t.Fatal(err)
	}
	unit, err := st.UpsertUnit(ctx, slug, "payments", "New Payments")
	if err != nil {
		t.Fatal(err)
	}
	team, err := st.UpsertTeam(ctx, slug, "payments", "checkout", "New Checkout")
	if err != nil {
		t.Fatal(err)
	}
	fn, err := st.UpsertFunction(ctx, slug, "engineering", "New Engineering")
	if err != nil {
		t.Fatal(err)
	}
	if co.ID != o.company.ID || unit.ID != o.units[0].ID || team.ID != o.teams[0].ID || fn.ID != o.functions[0].ID {
		t.Error("a rename changed an ID")
	}
	if co.Name != "New Co" || unit.Name != "New Payments" || team.Name != "New Checkout" || fn.Name != "New Engineering" {
		t.Errorf("returned the old names: %+v %+v %+v %+v", co, unit, team, fn)
	}
	// Sorts before every other slug, though it was added last.
	for _, err := range []error{
		second(st.UpsertUnit(ctx, slug, "aa", "aa")),
		second(st.UpsertTeam(ctx, slug, "growth", "aa", "aa")),
		second(st.UpsertFunction(ctx, slug, "aa", "aa")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	unitName := func(u domain.Unit) string { return u.Slug + ":" + u.Name }
	teamName := func(t domain.Team) string { return t.UnitSlug + "/" + t.Slug + ":" + t.Name }
	fnName := func(f domain.Function) string { return f.Slug + ":" + f.Name }
	const (
		wantUnits = "[aa:aa growth:growth payments:New Payments]"
		wantTeams = "[growth/aa:aa payments/checkout:New Checkout growth/onboarding:onboarding payments/refunds:refunds]"
		wantFuncs = "[aa:aa engineering:New Engineering product:product]"
	)
	units, uErr := st.ListUnits(ctx, slug)
	teams, tErr := st.ListTeams(ctx, slug)
	funcs, fErr := st.ListFunctions(ctx, slug)
	h, hErr := st.GetOrgHierarchy(ctx, slug)
	if err := errors.Join(uErr, tErr, fErr, hErr); err != nil {
		t.Fatal(err)
	}
	if h.Company.ID != co.ID || h.Company.Name != "New Co" {
		t.Errorf("hierarchy is of %+v, want %+v", h.Company, co)
	}
	for name, got := range map[string][3]string{
		"lists":     {slugs(units, unitName), slugs(teams, teamName), slugs(funcs, fnName)},
		"hierarchy": {slugs(h.Units, unitName), slugs(h.Teams, teamName), slugs(h.Functions, fnName)},
	} {
		if want := [3]string{wantUnits, wantTeams, wantFuncs}; got != want {
			t.Errorf("%s:\n%v\nwant\n%v", name, got, want)
		}
	}

	// The store may hold other tests' companies too.
	all, err := st.ListCompanies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	find := func(id uuid.UUID) domain.Company {
		if i := slices.IndexFunc(all, func(c domain.Company) bool { return c.ID == id }); i >= 0 {
			return all[i]
		}
		return domain.Company{}
	}
	if find(co.ID).Name != "New Co" || find(other.company.ID).Name != other.company.Name {
		t.Error("ListCompanies lacks a company, or its new name")
	}
}

func second[T any](_ T, err error) error { return err }

// Retiring or reviewing a fact updates it, for every fact involved.
func testUpdatedAt(t *testing.T, st store.Store) {
	ctx := context.Background()
	o := newOrg(t, st)
	emb := embedding(t, mainModel, 1, 0, 0, 0)
	add := func(content string) domain.Fact {
		t.Helper()
		return insert(t, st, newFact(o, domain.CompanyScope(), content, emb), nil)
	}
	propose := func(content string, supersedes *uuid.UUID) domain.Fact {
		t.Helper()
		f, err := st.ProposeFact(ctx, newFact(o, domain.CompanyScope(), content, emb), supersedes)
		if err != nil {
			t.Fatal(err)
		}
		return *f
	}
	replaced, archived, outdated := add("replaced"), add("archived"), add("outdated")
	approved, rejected := propose("approved", &outdated.ID), propose("rejected", nil)
	time.Sleep(2 * time.Millisecond) // past the resolution of either store's clock

	insert(t, st, newFact(o, domain.CompanyScope(), "replacement", emb), &replaced.ID)
	if err := st.ArchiveFact(ctx, o.company.ID, archived.ID); err != nil {
		t.Fatal(err)
	}
	for id, approve := range map[uuid.UUID]bool{approved.ID: true, rejected.ID: false} {
		got, err := st.ReviewFact(ctx, o.company.ID, id, store.Review{Approve: approve})
		if err != nil {
			t.Fatal(err)
		}
		if got.ReviewedAt == nil || !got.UpdatedAt.Equal(*got.ReviewedAt) {
			t.Errorf("reviewed at %v, but updated at %v", got.ReviewedAt, got.UpdatedAt)
		}
	}
	for _, f := range []domain.Fact{replaced, archived, outdated, approved, rejected} {
		got, err := st.GetFact(ctx, o.company.ID, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !got.UpdatedAt.After(f.UpdatedAt) || !got.CreatedAt.Equal(f.CreatedAt) {
			t.Errorf("%s fact: created %v and updated %v, was %v and %v; want only the update to move",
				f.Content, got.CreatedAt, got.UpdatedAt, f.CreatedAt, f.UpdatedAt)
		}
	}
}

// A fact a caller gets is its own: changing any part of it, or of what was
// passed in, changes nothing in the store.
func testFactsAreCopies(t *testing.T, st store.Store) {
	ctx := context.Background()
	o := newOrg(t, st)
	emb := embedding(t, mainModel, 1, 0, 0, 0)
	const repo = "github.com/acme/app"
	commit := func(digit string) string { return strings.Repeat(digit, 40) }
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)

	old := insert(t, st, newFact(o, domain.CompanyScope(), "old", emb), nil)
	nf := newFact(o, domain.CompanyScope(), "full", emb)
	nf.Tags = []string{"a", "b"}
	nf.Metadata = map[string]any{"list": []any{"x", map[string]any{"deep": "y"}}}
	nf.Sources = []domain.Source{{Repo: repo, Path: "a.go", Commit: commit("1")}}
	nf.ExpiresAt = &expires
	proposed, err := st.ProposeFact(ctx, nf, &old.ID)
	if err != nil {
		t.Fatal(err)
	}
	nf.Tags[0], nf.Sources[0].Path = "changed", "changed"
	nf.Metadata["list"].([]any)[0] = "changed"
	expires = expires.Add(time.Hour)
	if _, err := st.ReviewFact(ctx, o.company.ID, proposed.ID, store.Review{Approve: true}); err != nil {
		t.Fatal(err)
	}
	commits := map[string]string{repo: commit("2")}
	if _, err := st.VerifyFact(ctx, o.company.ID, proposed.ID, store.Verification{By: "alice", Commits: commits}); err != nil {
		t.Fatal(err)
	}
	commits[repo] = commit("3")

	get := func(id uuid.UUID) *domain.Fact {
		t.Helper()
		f, err := st.GetFact(ctx, o.company.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	snapshot := func(f *domain.Fact) string {
		t.Helper()
		raw, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	f := get(proposed.ID)
	if !slices.Equal(f.Tags, []string{"a", "b"}) || f.Sources[0].Path != "a.go" || f.ExpiresAt.Equal(expires) || f.LastVerifiedCommits[repo] != commit("2") ||
		!reflect.DeepEqual(f.Metadata, map[string]any{"list": []any{"x", map[string]any{"deep": "y"}}}) {
		t.Errorf("changing what was passed in changed the fact: %+v", f)
	}

	before, beforeOld := snapshot(f), snapshot(get(old.ID))
	f.Tags[0], f.Sources[0].Path, f.LastVerifiedCommits[repo] = "changed", "changed", "changed"
	list := f.Metadata["list"].([]any)
	list[0], list[1].(map[string]any)["deep"] = "changed", "changed"
	*f.Supersedes = uuid.New()
	*f.ExpiresAt, *f.ReviewedAt, *f.LastVerifiedAt = time.Time{}, time.Time{}, time.Time{}
	*get(old.ID).SupersededBy = uuid.New()
	if after := snapshot(get(proposed.ID)); after != before {
		t.Errorf("changing a fact that was read changed the stored one:\n%s\nwas\n%s", after, before)
	}
	if after := snapshot(get(old.ID)); after != beforeOld {
		t.Errorf("changing the replaced fact changed the stored one:\n%s\nwas\n%s", after, beforeOld)
	}
}

// Metadata that JSON can't hold is refused, not stored in part.
func testUnstorableMetadata(t *testing.T, st store.Store) {
	ctx := context.Background()
	o := newOrg(t, st)
	nf := newFact(o, domain.CompanyScope(), "odd metadata", embedding(t, mainModel, 1, 0, 0, 0))
	nf.Metadata = map[string]any{"ratio": math.NaN()}
	if _, err := st.InsertFact(ctx, nf, nil); err == nil {
		t.Error("stored metadata that holds NaN")
	}
	if facts, err := st.ListFacts(ctx, store.ListFilter{CompanyID: o.company.ID, Scope: domain.CompanyScope()}); err != nil || len(facts) != 0 {
		t.Errorf("after the refusal: %v, %v; want no facts", ids(facts), err)
	}
}
