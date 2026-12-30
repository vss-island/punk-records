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

// oldStore says that every fact was stored 100 days earlier than it was, and
// that uses were always recorded.
type oldStore struct{ store.Store }

func (s oldStore) ListFacts(ctx context.Context, filter store.ListFilter) ([]domain.Fact, error) {
	facts, err := s.Store.ListFacts(ctx, filter)
	for i := range facts {
		facts[i].CreatedAt = facts[i].CreatedAt.AddDate(0, 0, -100)
	}
	return facts, err
}

func (s oldStore) UsesRecordedSince(context.Context) (time.Time, error) { return time.Unix(0, 0), nil }

func TestAttention(t *testing.T) {
	ctx := context.Background()
	svc := New(oldStore{memory.New()}, embedder.NewLocalHash(256))
	for _, slug := range []string{"acme", "other"} {
		if _, err := svc.UpsertCompany(ctx, slug, slug); err != nil {
			t.Fatal(err)
		}
	}
	caller := domain.CallerContext{CompanySlug: "acme"}
	contents := []string{"zebra", "apple pie", "quantum lock", "marble run", "velvet rope"}
	ids := map[string]uuid.UUID{}
	ttl := 24 * 10
	for i, content := range contents {
		in := domain.StoreFactInput{Context: caller, ScopeType: domain.ScopeCompany, Content: content}
		if i == 0 {
			in.TTLHours = &ttl // with the 100 days, meant to last
		}
		res, err := svc.StoreFact(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		ids[content] = res.Fact.ID
	}
	if _, err := svc.SearchFacts(ctx, domain.SearchFactsInput{Context: caller, Query: "apple pie"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveUses(ctx); err != nil {
		t.Fatal(err)
	}

	attention := func(in domain.AttentionInput) map[domain.AttentionReason]domain.AttentionGroup {
		t.Helper()
		in.Context, in.ScopeType = caller, domain.ScopeCompany
		res, err := svc.Attention(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		out := map[domain.AttentionReason]domain.AttentionGroup{}
		for _, g := range res.Groups {
			out[g.Reason] = g
		}
		return out
	}
	got := attention(domain.AttentionInput{Limit: 2})
	if len(got) != 3 {
		t.Fatalf("got %d reasons, want 3", len(got))
	}
	today := time.Now().UTC().Format(time.DateOnly)
	if g := got[domain.AttentionUnverified]; g.Total != 1 || g.Facts[0].Fact.ID != ids["apple pie"] || g.Facts[0].LastUsed != today {
		t.Errorf("unverified = %+v, want only apple pie, used today", g)
	}
	if g := got[domain.AttentionUnused]; g.Total != 4 || len(g.Facts) != 2 || g.Facts[0].LastUsed != "" {
		t.Errorf("unused = %+v, want 2 of 4", g)
	}
	if g := got[domain.AttentionExpiring]; g.Total != 1 || g.Facts[0].Fact.ID != ids["zebra"] {
		t.Errorf("expiring = %+v, want only zebra", g)
	}

	// Verifying a fact takes it off the lists.
	for _, content := range contents[1:] {
		if _, err := svc.VerifyFact(ctx, ids[content], domain.VerifyFactInput{Context: caller}); err != nil {
			t.Fatal(err)
		}
	}
	got = attention(domain.AttentionInput{Reason: " unused "})
	if g := got[domain.AttentionUnused]; len(got) != 1 || g.Total != 1 || g.Facts[0].Fact.ID != ids["zebra"] {
		t.Errorf("after verifying the rest: %+v, want only zebra", got)
	}
	if g := attention(domain.AttentionInput{})[domain.AttentionUnverified]; g.Total != 0 || g.Facts == nil {
		t.Errorf("unverified = %+v, want an empty list", g)
	}

	other, err := svc.Attention(ctx, domain.AttentionInput{Context: domain.CallerContext{CompanySlug: "other"}, ScopeType: domain.ScopeCompany})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range other.Groups {
		if g.Total != 0 {
			t.Errorf("another company sees %+v", g)
		}
	}
	member := domain.Principal{Role: domain.RoleMember, KeyName: "k", CompanySlug: "other", TeamSlug: "t"}
	if _, err := svc.As(member).Attention(ctx, domain.AttentionInput{Context: caller, ScopeType: domain.ScopeCompany}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("a key of another company: got %v, want ErrForbidden", err)
	}
	if _, err := svc.Attention(ctx, domain.AttentionInput{Context: caller}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("no team and no scope: got %v, want ErrInvalidInput", err)
	}
}

// The list looks at every fact of a scope, however many there are.
func TestAttentionSeesAllFacts(t *testing.T) {
	ctx := context.Background()
	st := oldStore{memory.New()}
	svc := New(st, embedder.NewLocalHash(16))
	co, err := svc.UpsertCompany(ctx, "acme", "Acme")
	if err != nil {
		t.Fatal(err)
	}
	emb, err := domain.NewEmbedding("m", []float32{1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	const n = maxListLimit + 50
	for i := range n {
		if _, err := st.InsertFact(ctx, domain.NewFact{CompanyID: co.ID, Scope: domain.CompanyScope(), Content: fmt.Sprint(i), Confidence: 1, Embedding: emb}, nil); err != nil {
			t.Fatal(err)
		}
	}
	res, err := svc.Attention(ctx, domain.AttentionInput{Context: domain.CallerContext{CompanySlug: "acme"}, ScopeType: domain.ScopeCompany, Reason: domain.AttentionUnused, Limit: 1000})
	if err != nil || res.Groups[0].Total != n || len(res.Groups[0].Facts) != maxAttentionLimit {
		t.Errorf("got %+v, %v; want %d of %d", res.Groups[0].Total, err, maxAttentionLimit, n)
	}
}
