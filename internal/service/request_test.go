package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store"
)

// spyStore keeps the searches it was asked for.
type spyStore struct {
	store.Store
	searched []store.SearchQuery
}

func (s *spyStore) Search(ctx context.Context, q store.SearchQuery) ([]domain.ScoredFact, error) {
	s.searched = append(s.searched, q)
	return s.Store.Search(ctx, q)
}

func (s *spyStore) SearchWithScopeWide(ctx context.Context, q store.SearchQuery) ([]domain.ScoredFact, []domain.ScoredFact, error) {
	s.searched = append(s.searched, q)
	return s.Store.SearchWithScopeWide(ctx, q)
}

// spyEmbedder keeps every text it was given.
type spyEmbedder struct {
	embedder.Embedder
	mu    sync.Mutex
	texts []string
}

func (e *spyEmbedder) Embed(ctx context.Context, text string, task embedder.TaskType) (domain.Embedding, error) {
	e.mu.Lock()
	e.texts = append(e.texts, string(task)+": "+text)
	e.mu.Unlock()
	return e.Embedder.Embed(ctx, text, task)
}

var checkout = domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout"}

func TestStoredFieldsAreNormalized(t *testing.T) {
	ctx := context.Background()
	svc := setupTestService(t)
	spy := &spyEmbedder{Embedder: svc.embedder}
	svc.embedder = spy
	caller := checkout
	caller.User, caller.Agent, caller.SessionID = " alice ", " claude ", " s-1 "

	res, err := svc.StoreFact(ctx, domain.StoreFactInput{
		Context: caller, Content: " Pool size is 20\n", Summary: " Pool size ", Tags: []string{" db ", "", "pool", "db", "  "},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := res.Fact
	if f.Content != "Pool size is 20" || f.Summary != "Pool size" || !slices.Equal(f.Tags, []string{"db", "pool"}) ||
		f.CreatedBy != "alice" || f.SourceAgent != "claude" || f.SourceSessionID != "s-1" {
		t.Errorf("stored %+v", f)
	}
	if _, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: checkout, Content: "No summary", Tags: []string{" "}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StoreFacts(ctx, []domain.StoreFactInput{{Context: checkout, Content: "Body", Summary: "Head"}}); err != nil {
		t.Fatal(err)
	}
	// Two agents word a title differently, so only the content is embedded, or the
	// same fact would not be found to be a duplicate.
	want := []string{"document: Pool size is 20", "document: No summary", "document: Body"}
	if !slices.Equal(spy.texts, want) {
		t.Errorf("embedded %q, want %q", spy.texts, want)
	}
}

func TestSearchPassesTheRequestOn(t *testing.T) {
	ctx := context.Background()
	svc := setupTestService(t)
	spy := &spyStore{Store: svc.store}
	svc.store = spy
	search := func(in domain.SearchFactsInput) store.SearchQuery {
		t.Helper()
		in.Context, in.Query = checkout, " pool "
		spy.searched = nil
		if _, err := svc.SearchFacts(ctx, in); err != nil {
			t.Fatalf("SearchFacts(%+v): %v", in, err)
		}
		return spy.searched[0]
	}

	q := search(domain.SearchFactsInput{})
	if q.Limit != 10 || q.PerScopeLimit != 20 || q.MinSimilarity != DefaultMinSimilarity || q.Tags != nil ||
		q.Weights != domain.DefaultScopeWeights() || q.UnverifiedWeight != domain.DefaultUnverifiedWeight || len(q.Scopes) != 3 {
		t.Errorf("defaults: searched with %+v", q)
	}

	floor, unverified := 0.5, 0.25
	weights := domain.ScopeWeights{Team: 0.1, Unit: 0.2, Function: 0.3, Company: 0.4}
	q = search(domain.SearchFactsInput{
		Limit: 7, MinSimilarity: &floor, UnverifiedWeight: &unverified, Weights: &weights, Tags: []string{" db ", "db", ""},
		Scopes: []domain.ScopeType{domain.ScopeCompany, " team ", domain.ScopeCompany},
	})
	if q.Limit != 7 || q.PerScopeLimit != 14 || q.MinSimilarity != floor || q.UnverifiedWeight != unverified || q.Weights != weights || !slices.Equal(q.Tags, []string{"db"}) {
		t.Errorf("own settings: searched with %+v", q)
	}
	if len(q.Scopes) != 2 || q.Scopes[0] != domain.CompanyScope() || q.Scopes[1].Type() != domain.ScopeTeam {
		t.Errorf("searched in %v, want each scope asked for once", q.Scopes)
	}

	for limit, want := range map[int]int{-1: 10, 0: 10, 1: 1, 100: 100, 101: 100} {
		if q := search(domain.SearchFactsInput{Limit: limit}); q.Limit != want {
			t.Errorf("limit %d: searched for %d, want %d", limit, q.Limit, want)
		}
	}
	for _, edge := range []float64{0, 1} {
		if q := search(domain.SearchFactsInput{UnverifiedWeight: &edge, MinSimilarity: &edge}); q.UnverifiedWeight != edge || q.MinSimilarity != edge {
			t.Errorf("weight and floor %v: searched with %v and %v", edge, q.UnverifiedWeight, q.MinSimilarity)
		}
	}
	for _, bad := range []float64{-0.01, 1.01} {
		if _, err := svc.SearchFacts(ctx, domain.SearchFactsInput{Context: checkout, Query: "pool", UnverifiedWeight: &bad}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("unverified_weight %v: got %v, want ErrInvalidInput", bad, err)
		}
	}
}

// angled embeds a text that ends in a number as a unit vector whose cosine with
// "1" is that number.
type angled struct{ embedder.Embedder }

func (angled) Embed(_ context.Context, text string, _ embedder.TaskType) (domain.Embedding, error) {
	var cos float64
	if _, err := fmt.Sscanf(text[strings.LastIndex(text, " ")+1:], "%g", &cos); err != nil {
		return domain.Embedding{}, err
	}
	return domain.NewEmbedding("angled", []float32{float32(cos), float32(math.Sqrt(1 - cos*cos))}, 2)
}

// From 0.92 on, a fact is the same one; from 0.90, it is only worth a mention.
func TestDedupThresholds(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		cos             float64
		same, mentioned bool
	}{{0.93, true, true}, {0.91, false, true}, {0.89, false, false}} {
		for _, mode := range []domain.DedupMode{domain.DedupSkip, domain.DedupSupersede} {
			svc := setupTestService(t)
			svc.embedder = angled{svc.embedder}
			first, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: checkout, Content: "at 1"})
			if err != nil {
				t.Fatal(err)
			}
			res, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: checkout, Content: fmt.Sprintf("at %g", tc.cos), DedupMode: mode})
			if err != nil {
				t.Fatal(err)
			}
			skipped := res.Deduplicated && res.Fact.ID == first.Fact.ID
			replaced := res.SupersededID != nil && *res.SupersededID == first.Fact.ID
			if skipped != (tc.same && mode == domain.DedupSkip) || replaced != (tc.same && mode == domain.DedupSupersede) {
				t.Errorf("similarity %v with %s: skipped %v, replaced %v; want it taken for the same fact: %v", tc.cos, mode, skipped, replaced, tc.same)
			}
			if mentioned := len(res.SimilarExisting) == 1; mentioned != tc.mentioned {
				t.Errorf("similarity %v with %s: mentioned %v, want %v", tc.cos, mode, mentioned, tc.mentioned)
			}
		}
	}
}

// The fact a caller names is the one replaced, even if another is nearly the same.
func TestNamedFactIsReplacedWhateverTheDedupMode(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []domain.DedupMode{domain.DedupSkip, domain.DedupSupersede} {
		svc := setupTestService(t)
		facts, err := svc.StoreFacts(ctx, batch("Refunds need two approvals", "Checkout listens on port 8080"))
		if err != nil {
			t.Fatal(err)
		}
		res, err := svc.StoreFact(ctx, domain.StoreFactInput{Context: checkout, Content: "Refunds need two approvals", DedupMode: mode, SupersedesFactID: &facts[1].FactID})
		if err != nil || res.Deduplicated || res.SupersededID == nil || *res.SupersededID != facts[1].FactID {
			t.Errorf("%s: got %+v, %v; want a new fact that replaces %s", mode, res, err, facts[1].FactID)
		}
	}
}

// Two proposals with the same text that replace different facts are both kept.
func TestProposalsThatReplaceDifferentFacts(t *testing.T) {
	ctx := context.Background()
	svc := setupTestService(t)
	member := asKey(t, svc, "agents", domain.RoleMember, "acme", "checkout")
	company := func(s *Service, content string, in domain.StoreFactInput) *domain.StoreFactResult {
		t.Helper()
		in.Context, in.ScopeType, in.Content = checkout, domain.ScopeCompany, content
		res, err := s.StoreFact(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	a, b := company(svc, "Deploys happen on Mondays", domain.StoreFactInput{}), company(svc, "Refunds need two approvals", domain.StoreFactInput{})
	first := company(member, "Ask in the ops channel first", domain.StoreFactInput{SupersedesFactID: &a.Fact.ID})
	second := company(member, "Ask in the ops channel first", domain.StoreFactInput{SupersedesFactID: &b.Fact.ID})
	if second.Deduplicated || second.Fact.ID == first.Fact.ID || second.Fact.Supersedes == nil || *second.Fact.Supersedes != b.Fact.ID {
		t.Errorf("got %+v, want another proposal, which replaces %s", second, b.Fact.ID)
	}
}

func TestBatchSizeLimits(t *testing.T) {
	ctx := context.Background()
	contents := make([]string, domain.MaxBatchFacts+1)
	for i := range contents {
		contents[i] = fmt.Sprintf("Fact %d", i)
	}
	svc := setupTestService(t)
	if res, err := svc.StoreFacts(ctx, batch(contents[1:]...)); err != nil || len(res) != domain.MaxBatchFacts {
		t.Errorf("a full batch: %d stored, %v", len(res), err)
	}
	var failed *domain.BatchError
	if res, err := svc.StoreFacts(ctx, batch(contents...)); !errors.Is(err, domain.ErrInvalidInput) || errors.As(err, &failed) || len(res) != 0 {
		t.Errorf("one too many: %d stored, %v; want ErrInvalidInput for the batch as a whole", len(res), err)
	}
}

// Once a fact fails, the rest of the batch isn't sent to a provider that charges for it.
func TestBatchStopsEmbeddingAfterAFailure(t *testing.T) {
	svc := setupTestService(t)
	spy := &spyEmbedder{Embedder: svc.embedder}
	svc.embedder = spyThenRefuse{spy}
	if _, err := svc.StoreFacts(context.Background(), batch("one", "refused", "three", "four")); !errors.Is(err, domain.ErrEmbeddingFailed) {
		t.Fatalf("got %v, want ErrEmbeddingFailed", err)
	}
	if want := []string{"document: one", "document: refused"}; !slices.Equal(spy.texts, want) {
		t.Errorf("embedded %q, want %q", spy.texts, want)
	}
}

// spyThenRefuse notes each text and then fails for "refused", one text at a time.
type spyThenRefuse struct{ *spyEmbedder }

func (spyThenRefuse) Concurrency() int { return 1 }

func (e spyThenRefuse) Embed(ctx context.Context, text string, task embedder.TaskType) (domain.Embedding, error) {
	emb, err := e.spyEmbedder.Embed(ctx, text, task)
	if text == "refused" {
		return domain.Embedding{}, domain.ErrEmbeddingFailed
	}
	return emb, err
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A batch waits out the provider's rate limit. A single fact, which someone is
// waiting for, fails at once.
func TestOnlyBatchesWaitOutRateLimits(t *testing.T) {
	ctx := context.Background()
	svc := setupTestService(t)
	calls := 0
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		status := http.StatusOK
		if calls == 1 {
			status = http.StatusTooManyRequests
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"0"}}, Body: io.NopCloser(strings.NewReader(`{"embeddings":[[0.6,0.8]]}`))}, nil
	})}
	var err error
	if svc.embedder, err = embedder.NewOllama("", "", 2, false, client); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StoreFact(ctx, batch("one")[0]); !errors.Is(err, domain.ErrEmbeddingFailed) || calls != 1 {
		t.Errorf("one fact: got %v after %d calls, want it to fail at once", err, calls)
	}
	calls = 0
	if _, err := svc.StoreFacts(ctx, batch("one")); err != nil || calls != 2 {
		t.Errorf("a batch: got %v after %d calls, want success on the second", err, calls)
	}
}
