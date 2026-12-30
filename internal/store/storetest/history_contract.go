package storetest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// Every fact of a chain of replacements has the same history, however the
// replacements came about. A proposal joins it only once it is approved.
func testHistory(t *testing.T, st store.Store) {
	ctx := context.Background()
	o, other := newOrg(t, st), newOrg(t, st)
	emb := embedding(t, mainModel, 1, 0, 0, 0)
	scope := domain.CompanyScope()

	history := func(id uuid.UUID) []uuid.UUID {
		t.Helper()
		f, chain, err := st.GetFactWithHistory(ctx, o.company.ID, id)
		if err != nil || f.ID != id || f.ScopeSlug != o.company.Slug {
			t.Fatalf("GetFactWithHistory(%s) = %+v, %v", id, f, err)
		}
		var out []uuid.UUID
		for _, v := range chain {
			out = append(out, v.ID)
			if v.ID == id && (v.Status != f.Status || v.Content != f.Content || !v.CreatedAt.Equal(f.CreatedAt) || v.CreatedBy != f.CreatedBy ||
				v.CreatedByKey != f.CreatedByKey || v.SourceAgent != f.SourceAgent || (v.ExpiresAt == nil) != (f.ExpiresAt == nil)) {
				t.Errorf("version %+v differs from its fact %+v", v, f)
			}
		}
		return out
	}
	check := func(when string, want ...uuid.UUID) {
		t.Helper()
		for _, id := range want {
			if got := history(id); !slices.Equal(got, want) {
				t.Errorf("%s, history of %s = %v, want %v", when, id, got, want)
			}
		}
	}

	nf := newFact(o, scope, "limit is 1", emb)
	nf.CreatedBy, nf.CreatedByKey, nf.SourceAgent = "alice", "agents", "claude-code"
	first := insert(t, st, nf, nil)
	bystander := insert(t, st, newFact(o, scope, "unrelated", emb), nil)
	check("before any replacement", first.ID)

	second := insert(t, st, newFact(o, scope, "limit is 2", emb), &first.ID)
	proposal, err := st.ProposeFact(ctx, newFact(o, scope, "limit is 3", emb), &second.ID)
	if err != nil {
		t.Fatalf("ProposeFact: %v", err)
	}
	rejected, err := st.ProposeFact(ctx, newFact(o, scope, "limit is 4", emb), &second.ID)
	if err != nil {
		t.Fatalf("ProposeFact: %v", err)
	}
	check("while proposals wait", first.ID, second.ID)
	check("while it waits", proposal.ID)

	if _, err := st.ReviewFact(ctx, o.company.ID, proposal.ID, store.Review{Approve: true}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := st.ReviewFact(ctx, o.company.ID, rejected.ID, store.Review{}); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if err := st.ArchiveFact(ctx, o.company.ID, proposal.ID); err != nil {
		t.Fatalf("archive: %v", err)
	}
	check("after the review", first.ID, second.ID, proposal.ID)
	check("after its rejection", rejected.ID)
	check("throughout", bystander.ID)

	long := insert(t, st, newFact(o, scope, strings.Repeat("é", 2*domain.MaxHistoryContentRunes), emb), nil)
	fact, chain, err := st.GetFactWithHistory(ctx, o.company.ID, long.ID)
	if err != nil || len(chain) != 1 || fact.Content != long.Content {
		t.Fatalf("GetFactWithHistory of a long fact = %+v, %+v, %v", fact, chain, err)
	}
	if got := chain[0].Content; !strings.HasPrefix(long.Content, got) || utf8.RuneCountInString(got) <= domain.MaxHistoryContentRunes {
		t.Errorf("a long version has %d characters, want the start of it, longer than %d", utf8.RuneCountInString(got), domain.MaxHistoryContentRunes)
	}

	for name, get := range map[string][2]uuid.UUID{"another company's fact": {other.company.ID, first.ID}, "an unknown fact": {o.company.ID, uuid.New()}} {
		if f, chain, err := st.GetFactWithHistory(ctx, get[0], get[1]); !errors.Is(err, domain.ErrNotFound) || f != nil || chain != nil {
			t.Errorf("%s: got %v, %v, %v; want only ErrNotFound", name, f, chain, err)
		}
	}
}
