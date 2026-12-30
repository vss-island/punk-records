package resp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
	"github.com/vss-island/punk-records/internal/store/storetest"
)

// openTestStore opens a store on TEST_RESP_URL (see `make test-resp`), skipping the test when it is not set.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("TEST_RESP_URL")
	if url == "" {
		t.Skip("TEST_RESP_URL not set; skipping RESP integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := New(ctx, url)
	if err != nil {
		t.Fatalf("New RESP store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// TestStoreContract runs the shared store contract against a real server.
func TestStoreContract(t *testing.T) {
	storetest.Run(t, openTestStore(t))
}

// newCompany creates a company with a unique slug.
func newCompany(t *testing.T, st *Store) *domain.Company {
	t.Helper()
	co, err := st.UpsertCompany(t.Context(), "resp-"+uuid.NewString(), "Test Co")
	if err != nil {
		t.Fatal(err)
	}
	return co
}

func companyFact(t *testing.T, co *domain.Company, content string, vector ...float32) domain.NewFact {
	t.Helper()
	emb, err := domain.NewEmbedding("resp-test", vector, len(vector))
	if err != nil {
		t.Fatal(err)
	}
	return domain.NewFact{CompanyID: co.ID, Scope: domain.CompanyScope(), Content: content, Confidence: 1, Embedding: emb}
}

// Lists longer than one page are complete and in order, and so are
// searches that ask for more than it returns at once.
func TestMoreFactsThanAPage(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	co := newCompany(t, st)
	const count = maxPage + 30
	var wg sync.WaitGroup
	for worker := range 10 {
		wg.Go(func() {
			for i := worker; i < count; i += 10 {
				nf := companyFact(t, co, fmt.Sprintf("fact %d", i), 1, float32(i))
				if i%100 == 0 {
					nf.Tags = []string{"rare"}
				}
				if _, err := st.InsertFact(ctx, nf, nil); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}

	list := store.ListFilter{CompanyID: co.ID, Scope: domain.CompanyScope(), Limit: 2 * count}
	all, err := st.ListFacts(ctx, list)
	if err != nil || len(all) != count {
		t.Fatalf("listed %d facts, %v; want %d", len(all), err, count)
	}
	if !slices.IsSortedFunc(all, func(a, b domain.Fact) int { return b.CreatedAt.Compare(a.CreatedAt) }) {
		t.Error("the list is not newest first")
	}
	list.Limit, list.Offset = 5, maxPage-2
	part, err := st.ListFacts(ctx, list)
	if err != nil || len(part) != 5 || part[0].ID != all[maxPage-2].ID || part[4].ID != all[maxPage+2].ID {
		t.Errorf("a part across two pages: got %d facts, %v", len(part), err)
	}
	list.Limit, list.Offset, list.Tag = 50, 0, "rare"
	if tagged, err := st.ListFacts(ctx, list); err != nil || len(tagged) != 11 {
		t.Errorf("listed %d facts with a tag, %v; want 11", len(tagged), err)
	}
	others, total, err := st.ListOtherEmbeddings(ctx, co.ID, "another model", 2, 3)
	if err != nil || total != count || len(others) != 3 || others[0].ID != all[count-1].ID {
		t.Errorf("ListOtherEmbeddings = %d of %d, %v; want the 3 oldest of %d", len(others), total, err, count)
	}
	q := store.SimilarInScopeQuery(co.ID, domain.CompanyScope(), companyFact(t, co, "", 1, 0).Embedding, 0, count)
	if found, err := st.Search(ctx, q); err != nil || len(found) != maxPage || found[0].Fact.Content != "fact 0" {
		t.Errorf("found %d facts, %v; want the best %d", len(found), err, maxPage)
	}
}

// Expired facts don't make a list shorter, however many come first.
func TestListBehindExpiredFacts(t *testing.T) {
	st := openTestStore(t)
	co := newCompany(t, st)
	soon := time.Now().Add(2 * time.Second)
	for i := range 3 + 2*spare {
		nf := companyFact(t, co, fmt.Sprintf("fact %d", i), 1, 1)
		nf.Tags = []string{"a"}
		if i >= 3 {
			nf.ExpiresAt = &soon
		}
		if _, err := st.InsertFact(t.Context(), nf, nil); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(time.Until(soon))
	for _, tag := range []string{"", "a"} {
		list := store.ListFilter{CompanyID: co.ID, Scope: domain.CompanyScope(), Tag: tag, Limit: 2, Offset: 1}
		found, err := st.ListFacts(t.Context(), list)
		if err != nil || len(found) != 2 || found[0].Content != "fact 1" || found[1].Content != "fact 0" {
			t.Errorf("tag %q: listed %d facts, %v; want facts 1 and 0", tag, len(found), err)
		}
	}
}

// No tag can change what a filter means, or fail to match itself.
func TestOddTags(t *testing.T) {
	st := openTestStore(t)
	co := newCompany(t, st)
	tags := []string{`"`, `\`, `\"`, `x" in .tags or "x`, "new\nline", "é 日本", "1", "true", "null", "a,b", "[a]", ""}
	for _, tag := range tags {
		nf := companyFact(t, co, tag, 1, 1)
		nf.Tags = []string{tag}
		if _, err := st.InsertFact(t.Context(), nf, nil); err != nil {
			t.Fatalf("tag %q: %v", tag, err)
		}
	}
	q := store.SimilarInScopeQuery(co.ID, domain.CompanyScope(), companyFact(t, co, "", 1, 1).Embedding, 0, 50)
	for _, tag := range tags {
		q.Tags = []string{tag}
		if found, err := st.Search(t.Context(), q); err != nil || len(found) != 1 || found[0].Fact.Content != tag {
			t.Errorf("tag %q: found %d facts, %v; want its own", tag, len(found), err)
		}
		if tag == "" {
			continue // Lists all.
		}
		list := store.ListFilter{CompanyID: co.ID, Scope: domain.CompanyScope(), Tag: tag}
		if found, err := st.ListFacts(t.Context(), list); err != nil || len(found) != 1 || found[0].Content != tag {
			t.Errorf("tag %q: listed %d facts, %v; want its own", tag, len(found), err)
		}
	}
	for _, tag := range []string{"\xff", "\x00", strings.Repeat("x", 100_000)} {
		list := store.ListFilter{CompanyID: co.ID, Scope: domain.CompanyScope(), Tag: tag}
		if found, err := st.ListFacts(t.Context(), list); err != nil || len(found) != 0 {
			t.Errorf("a tag that no fact has: listed %d facts, %v", len(found), err)
		}
	}
	q.Tags = []string{strings.Repeat("x", maxFilterBytes)}
	if _, err := st.Search(t.Context(), q); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("a tag that is too long: got %v, want ErrInvalidInput", err)
	}
}

// What a server may not be able to hold is refused as invalid, and stored in no part.
func TestRefusesWhatDoesNotFit(t *testing.T) {
	st := openTestStore(t)
	co := newCompany(t, st)
	// Two facts of nearly the largest size still fit in one transaction.
	large, err := st.InsertFact(t.Context(), companyFact(t, co, strings.Repeat("x", maxFactBytes-1000), 1, 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertFact(t.Context(), companyFact(t, co, strings.Repeat("y", maxFactBytes-1000), 1, 1), &large.ID); err != nil {
		t.Errorf("replacing a large fact with another: %v", err)
	}
	if _, err := st.InsertFact(t.Context(), companyFact(t, co, strings.Repeat("x", maxFactBytes), 1, 1), nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("a fact that is too large: got %v, want ErrInvalidInput", err)
	}
	// Nor can a verification make a fact so large that it can't be replaced.
	small, err := st.InsertFact(t.Context(), companyFact(t, co, "small", 1, 1), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.VerifyFact(t.Context(), co.ID, small.ID, store.Verification{By: strings.Repeat("x", maxFactBytes)}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("a verification that is too large: got %v, want ErrInvalidInput", err)
	}
	if err := st.ArchiveFact(t.Context(), co.ID, small.ID); err != nil {
		t.Fatal(err)
	}
	// Tags are stored several times, so they fill a transaction sooner.
	tagged := companyFact(t, co, "short", 1, 1)
	tagged.ScopeWide, tagged.Tags = true, []string{strings.Repeat("x", maxFactBytes/2)}
	if _, err := st.InsertFact(t.Context(), tagged, nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("a tag that is too large: got %v, want ErrInvalidInput", err)
	}
	for name, slug := range map[string]string{"too long": strings.Repeat("x", maxSlugBytes+1), "not text": "\xff", "with a NUL": "a\x00b"} {
		if _, err := st.UpsertCompany(t.Context(), slug, "x"); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("a slug that is %s: got %v, want ErrInvalidInput", name, err)
		}
		if _, err := st.ResolveContext(t.Context(), domain.CallerContext{CompanySlug: co.Slug, TeamSlug: slug}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("a team that is %s: got %v, want ErrInvalidInput", name, err)
		}
	}
	if facts, err := st.ListFacts(t.Context(), store.ListFilter{CompanyID: co.ID, Scope: domain.CompanyScope()}); err != nil || len(facts) != 1 {
		t.Errorf("listed %d facts, %v; want only the replacement", len(facts), err)
	}
}

// In Tortoise, the user in the URL is the branch that all connections work on, with a token
// or without one.
func TestBranchInURL(t *testing.T) {
	st := openTestStore(t)
	if st.lists != (scannedKeys{}) {
		t.Skip("only Tortoise has branches")
	}
	co := newCompany(t, st)
	old, err := st.InsertFact(t.Context(), companyFact(t, co, "on both", 1, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	branch := "test-" + uuid.NewString()
	if err := st.rdb.Do(t.Context(), "BRANCH.CREATE", branch).Err(); err != nil {
		t.Fatal(err)
	}
	defer st.rdb.Do(context.Background(), "BRANCH.DROP", branch)
	u, err := url.Parse(os.Getenv("TEST_RESP_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if token, ok := u.User.Password(); ok {
		u.User = url.UserPassword(branch, token)
	} else {
		u.User = url.User(branch)
	}
	onBranch, err := New(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = onBranch.Close() }()

	f, err := onBranch.InsertFact(t.Context(), companyFact(t, co, "only here", 1, 1), nil)
	if err != nil {
		t.Fatalf("the branch lacks what main had: %v", err)
	}
	var wg sync.WaitGroup
	for range 20 { // enough to need several connections
		wg.Go(func() {
			if _, err := onBranch.GetFact(t.Context(), co.ID, f.ID); err != nil {
				t.Errorf("on the branch: %v", err)
			}
		})
	}
	wg.Wait()
	if _, err := st.GetFact(t.Context(), co.ID, f.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("on main: got %v, want ErrNotFound", err)
	}

	// Both use a fact, on different days, and the branch still merges.
	shared := []store.FactRef{{CompanyID: co.ID, ID: old.ID}}
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := errors.Join(onBranch.RecordUses(t.Context(), day, shared), st.RecordUses(t.Context(), day.AddDate(0, 0, 1), shared)); err != nil {
		t.Fatal(err)
	}
	if since, err := onBranch.UsesRecordedSince(t.Context()); err != nil || time.Since(since) > time.Minute {
		t.Errorf("uses recorded since %v on the branch, %v; want now, as it records none", since, err)
	}
	merged, err := st.rdb.Do(t.Context(), "BRANCH.MERGE", branch).Slice()
	if err != nil || len(merged) == 0 || merged[0] != "MERGED" {
		t.Errorf("BRANCH.MERGE = %v, %v; want MERGED", merged, err)
	}
	if err := st.rdb.Do(t.Context(), "BRANCH.DROP", branch).Err(); err != nil {
		t.Fatal(err)
	}
	if err := onBranch.Ping(t.Context()); err == nil {
		t.Error("Ping succeeds though the branch is gone")
	}
}

// A fact can be archived after SimilarOlder read it, and its vector is gone then.
func TestSimilarOlderWithoutTheVector(t *testing.T) {
	st := openTestStore(t)
	co := newCompany(t, st)
	var ids []uuid.UUID
	for range 2 {
		f, err := st.InsertFact(t.Context(), companyFact(t, co, "same", 1, 0), nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, f.ID)
	}
	q := store.SimilarOlderQuery{CompanyID: co.ID, Scope: domain.CompanyScope(), Facts: ids, MinSimilarity: 0.9, PerFact: 5}
	if got, err := st.SimilarOlder(t.Context(), q); err != nil || len(got[ids[1]]) != 1 {
		t.Fatalf("with both vectors: %v, %v", got, err)
	}
	for _, id := range []uuid.UUID{ids[1], ids[0]} { // the last one takes the set with it
		f, err := st.GetFact(t.Context(), co.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.rdb.Do(t.Context(), "VREM", vectorSets(*f)[0], newestFirst(*f)).Err(); err != nil {
			t.Fatal(err)
		}
		if got, err := st.SimilarOlder(t.Context(), q); err != nil || len(got) != 0 {
			t.Errorf("without the vector: got %v, %v; want none", got, err)
		}
	}
}
