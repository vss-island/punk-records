package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store/memory"
)

func TestFactTree(t *testing.T) {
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
	add := func(co string, scope domain.ScopeType, content string, more func(*domain.StoreFactInput)) *domain.Fact {
		t.Helper()
		in := domain.StoreFactInput{
			Context:   domain.CallerContext{CompanySlug: co, TeamSlug: "checkout", FunctionSlug: "security"},
			ScopeType: scope, Content: content,
		}
		if more != nil {
			more(&in)
		}
		res, err := svc.StoreFact(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return &res.Fact
	}
	add("other", domain.ScopeCompany, "secret of another company", nil)
	add("acme", domain.ScopeCompany, "zebra", nil)
	add("acme", domain.ScopeUnit, "apple pie", nil)
	add("acme", domain.ScopeFunction, "marble run", nil)
	old := add("acme", domain.ScopeTeam, "quantum lock", nil)
	long := add("acme", domain.ScopeTeam, strings.Repeat("é", 200)+" LAST", func(in *domain.StoreFactInput) {
		in.SupersedesFactID = &old.ID
		in.Summary = "Front gate"
		in.Tags = []string{"doors", "keys"}
		in.Sources = []domain.Source{{URL: "https://example.com/a"}, {Repo: "github.com/acme/doors", Path: "a.go", Commit: strings.Repeat("a", 40)}}
	})
	gone := add("acme", domain.ScopeTeam, "velvet rope", nil)
	if err := svc.ArchiveFact(ctx, domain.CallerContext{CompanySlug: "acme"}, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyFact(ctx, long.ID, domain.VerifyFactInput{Context: domain.CallerContext{CompanySlug: "acme"}}); err != nil {
		t.Fatal(err)
	}

	member := svc.As(domain.Principal{Role: domain.RoleMember, CompanySlug: "acme", TeamSlug: "checkout"})
	tree, err := member.FactTree(ctx, domain.FactTreeInput{})
	if err != nil {
		t.Fatal(err)
	}
	if tree.Org.Company.Slug != "acme" || len(tree.Org.Teams) != 1 {
		t.Errorf("got org %+v", tree.Org)
	}
	var got []string
	for _, f := range tree.Facts {
		got = append(got, string(f.ScopeType)+"/"+f.ScopeSlug+" "+strings.TrimLeft(f.Content, "é"))
	}
	want := []string{"company/acme zebra", "function/security marble run", "team/checkout ", "unit/payments apple pie"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("got facts %q, want %q", got, want)
	}
	for _, f := range tree.Facts {
		isLong := f.ID == long.ID
		if f.Replaced != isLong || f.Verified != isLong || f.ContentTruncated != isLong || (f.Repo == "github.com/acme/doors") != isLong || (f.Summary == "Front gate") != isLong {
			t.Errorf("got %+v", f)
		}
	}

	// Words may be in any order and case, in the summary, the tags, and in what was cut off.
	// An ID is found by its start only, not by a few characters somewhere in it.
	for query, want := range map[string]int{"last DOORS": 1, "front last": 1, long.ID.String()[:8]: 1, long.ID.String(): 1, long.ID.String()[:3]: 0, long.ID.String()[9:]: 0, "pie apple": 1, "last pie": 0, " ": 4, "velvet": 0, "quantum": 0} {
		tree, err := member.FactTree(ctx, domain.FactTreeInput{Query: query})
		if err != nil || tree.Facts == nil || len(tree.Facts) != want {
			t.Errorf("%q: got %+v, %v, want %d facts", query, tree, err, want)
		}
	}
	if _, err := member.FactTree(ctx, domain.FactTreeInput{Context: domain.CallerContext{CompanySlug: "other"}}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("another company: got %v, want ErrForbidden", err)
	}
	if _, err := svc.FactTree(ctx, domain.FactTreeInput{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("no company: got %v, want ErrInvalidInput", err)
	}
}
