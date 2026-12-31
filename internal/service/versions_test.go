package service

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store/memory"
)

func TestFactVersionsAndCheckFacts(t *testing.T) {
	ctx := context.Background()
	svc := New(memory.New(), embedder.NewLocalHash(256))
	for _, co := range []string{"acme", "other"} {
		_, err1 := svc.UpsertCompany(ctx, co, co)
		_, err2 := svc.UpsertUnit(ctx, co, "payments", "Payments")
		_, err3 := svc.UpsertTeam(ctx, co, "payments", "checkout", "Checkout")
		_, err4 := svc.UpsertFunction(ctx, co, "security", "Security")
		if err := errors.Join(err1, err2, err3, err4); err != nil {
			t.Fatal(err)
		}
	}
	acme := domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout", FunctionSlug: "security"}
	member := svc.As(domain.Principal{Role: domain.RoleMember, CompanySlug: "acme", TeamSlug: "checkout"})

	versions := func() *domain.FactVersions {
		t.Helper()
		v, err := member.FactVersions(ctx, domain.CallerContext{})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	last := versions()
	if len(last.Scopes) != 4 || last.Company != "acme" {
		t.Fatalf("got %+v, want the versions of 4 scopes", last)
	}
	// step does something, and checks in which scopes the version changes.
	step := func(name string, do func() error, want ...domain.ScopeType) {
		t.Helper()
		if err := do(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		now := versions()
		var changed []domain.ScopeType
		for i, s := range now.Scopes {
			if s.Version != last.Scopes[i].Version {
				changed = append(changed, s.ScopeType)
			}
		}
		if !slices.Equal(changed, want) || (now.Version != last.Version) != (len(want) > 0) {
			t.Errorf("%s: %v changed, want %v; all together %s, before %s", name, changed, want, now.Version, last.Version)
		}
		last = now
	}
	store := func(as *Service, caller domain.CallerContext, scope domain.ScopeType, content string, replaces *uuid.UUID) (domain.Fact, error) {
		res, err := as.StoreFact(ctx, domain.StoreFactInput{Context: caller, ScopeType: scope, Content: content, SupersedesFactID: replaces})
		if err != nil {
			return domain.Fact{}, err
		}
		return res.Fact, nil
	}

	var first, second, third, wide, gone domain.Fact
	var err error
	step("nothing", func() error { return nil })
	step("a fact", func() error {
		first, err = store(svc, acme, domain.ScopeTeam, "pool size is 10", nil)
		return err
	}, domain.ScopeTeam)
	step("another company", func() error {
		_, err := store(svc, domain.CallerContext{CompanySlug: "other"}, domain.ScopeCompany, "elsewhere", nil)
		return err
	})
	step("a replacement", func() error {
		second, err = store(svc, acme, domain.ScopeTeam, "pool size is 20", &first.ID)
		return err
	}, domain.ScopeTeam)
	step("a replacement of that", func() error {
		third, err = store(svc, acme, domain.ScopeTeam, "pool size is 30", &second.ID)
		return err
	}, domain.ScopeTeam)
	step("a proposal", func() error {
		wide, err = store(member, domain.CallerContext{}, domain.ScopeCompany, "freeze on fridays", nil)
		return err
	})
	step("its approval", func() error { _, err := svc.ApproveFact(ctx, acme, wide.ID); return err }, domain.ScopeCompany)
	step("a verification", func() error {
		_, err := svc.VerifyFact(ctx, third.ID, domain.VerifyFactInput{Context: acme})
		return err
	})
	step("a summary", func() error {
		_, err := svc.SetSummary(ctx, third.ID, domain.SetSummaryInput{Context: acme, Summary: "Pool size"})
		return err
	}, domain.ScopeTeam)
	step("a function's fact", func() error {
		gone, err = store(svc, acme, domain.ScopeFunction, "rotate certificates", nil)
		return err
	}, domain.ScopeFunction)
	step("archiving", func() error { return svc.ArchiveFact(ctx, acme, gone.ID) }, domain.ScopeFunction)

	unknown := uuid.New()
	check := func(ids ...uuid.UUID) []domain.CheckedFact {
		t.Helper()
		got, err := member.CheckFacts(ctx, domain.CheckFactsInput{IDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := check(first.ID, second.ID, third.ID, gone.ID, unknown, first.ID)
	for i, want := range []domain.CheckedFact{
		{ID: first.ID, State: domain.StateSuperseded, ReplacedBy: &third.ID},
		{ID: second.ID, State: domain.StateSuperseded, ReplacedBy: &third.ID},
		{ID: third.ID, State: domain.StateCurrent},
		{ID: gone.ID, State: domain.StateArchived},
		{ID: unknown, State: domain.StateMissing},
		{ID: first.ID, State: domain.StateSuperseded, ReplacedBy: &third.ID},
	} {
		if g := got[i]; g.ID != want.ID || g.State != want.State || (g.ReplacedBy == nil) != (want.ReplacedBy == nil) || g.ReplacedBy != nil && *g.ReplacedBy != *want.ReplacedBy {
			t.Errorf("fact %d: got %+v, want %+v", i, g, want)
		}
	}
	if err := svc.ArchiveFact(ctx, acme, third.ID); err != nil {
		t.Fatal(err)
	}
	if got := check(first.ID); got[0].State != domain.StateSuperseded || got[0].ReplacedBy != nil {
		t.Errorf("got %+v, want no replacement, since it was archived", got[0])
	}

	elsewhere := domain.CallerContext{CompanySlug: "other"}
	if _, err := member.FactVersions(ctx, elsewhere); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("versions of another company: got %v, want ErrForbidden", err)
	}
	if _, err := member.CheckFacts(ctx, domain.CheckFactsInput{Context: elsewhere, IDs: []uuid.UUID{first.ID}}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("checking facts of another company: got %v, want ErrForbidden", err)
	}
	for _, ids := range [][]uuid.UUID{nil, make([]uuid.UUID, domain.MaxCheckedFacts+1)} {
		if _, err := member.CheckFacts(ctx, domain.CheckFactsInput{IDs: ids}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("checking %d facts: got %v, want ErrInvalidInput", len(ids), err)
		}
	}
}
