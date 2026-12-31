package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store"
)

var errBroken = errors.New("connection reset")

// faults fails the nth call made through it, counted from 1.
type faults struct{ calls, failAt int }

func (f *faults) next() error {
	if f.calls++; f.calls == f.failAt {
		return errBroken
	}
	return nil
}

// attempt makes one call, unless it is the one to fail.
func attempt[T any](f *faults, call func() (T, error)) (T, error) {
	if err := f.next(); err != nil {
		var zero T
		return zero, err
	}
	return call()
}

// faultyStore is a store whose connection breaks at one call.
type faultyStore struct {
	store.Store
	*faults
}

func (s faultyStore) ListCompanies(ctx context.Context) ([]domain.Company, error) {
	return attempt(s.faults, func() ([]domain.Company, error) { return s.Store.ListCompanies(ctx) })
}

func (s faultyStore) GetOrgHierarchy(ctx context.Context, company string) (*domain.OrgHierarchy, error) {
	return attempt(s.faults, func() (*domain.OrgHierarchy, error) { return s.Store.GetOrgHierarchy(ctx, company) })
}

func (s faultyStore) ResolveContext(ctx context.Context, caller domain.CallerContext) (domain.ResolvedContext, error) {
	return attempt(s.faults, func() (domain.ResolvedContext, error) { return s.Store.ResolveContext(ctx, caller) })
}

func (s faultyStore) InsertFact(ctx context.Context, f domain.NewFact, supersede *uuid.UUID) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.InsertFact(ctx, f, supersede) })
}

func (s faultyStore) ProposeFact(ctx context.Context, f domain.NewFact, supersede *uuid.UUID) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.ProposeFact(ctx, f, supersede) })
}

func (s faultyStore) ReviewFact(ctx context.Context, company, id uuid.UUID, r store.Review) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.ReviewFact(ctx, company, id, r) })
}

func (s faultyStore) ListProposals(ctx context.Context, company uuid.UUID, limit, offset int) ([]domain.Fact, error) {
	return attempt(s.faults, func() ([]domain.Fact, error) { return s.Store.ListProposals(ctx, company, limit, offset) })
}

func (s faultyStore) GetFact(ctx context.Context, company, id uuid.UUID) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.GetFact(ctx, company, id) })
}

func (s faultyStore) GetFactWithHistory(ctx context.Context, company, id uuid.UUID) (*domain.Fact, []domain.FactVersion, error) {
	var chain []domain.FactVersion
	fact, err := attempt(s.faults, func() (f *domain.Fact, err error) {
		f, chain, err = s.Store.GetFactWithHistory(ctx, company, id)
		return f, err
	})
	return fact, chain, err
}

func (s faultyStore) ArchiveFact(ctx context.Context, company, id uuid.UUID) error {
	_, err := attempt(s.faults, func() (struct{}, error) { return struct{}{}, s.Store.ArchiveFact(ctx, company, id) })
	return err
}

func (s faultyStore) VerifyFact(ctx context.Context, company, id uuid.UUID, v store.Verification) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.VerifyFact(ctx, company, id, v) })
}

func (s faultyStore) SetSummary(ctx context.Context, company, id uuid.UUID, summary, byKey string) (*domain.Fact, error) {
	return attempt(s.faults, func() (*domain.Fact, error) { return s.Store.SetSummary(ctx, company, id, summary, byKey) })
}

func (s faultyStore) ListFacts(ctx context.Context, f store.ListFilter) ([]domain.Fact, error) {
	return attempt(s.faults, func() ([]domain.Fact, error) { return s.Store.ListFacts(ctx, f) })
}

func (s faultyStore) Search(ctx context.Context, q store.SearchQuery) ([]domain.ScoredFact, error) {
	return attempt(s.faults, func() ([]domain.ScoredFact, error) { return s.Store.Search(ctx, q) })
}

func (s faultyStore) SearchWithScopeWide(ctx context.Context, q store.SearchQuery) ([]domain.ScoredFact, []domain.ScoredFact, error) {
	if err := s.next(); err != nil {
		return nil, nil, err
	}
	return s.Store.SearchWithScopeWide(ctx, q)
}

func (s faultyStore) ListOtherEmbeddings(ctx context.Context, company uuid.UUID, model string, dim, limit int) ([]domain.Fact, int, error) {
	if err := s.next(); err != nil {
		return nil, 0, err
	}
	return s.Store.ListOtherEmbeddings(ctx, company, model, dim, limit)
}

func (s faultyStore) SetEmbedding(ctx context.Context, company, id uuid.UUID, emb domain.Embedding) error {
	_, err := attempt(s.faults, func() (struct{}, error) { return struct{}{}, s.Store.SetEmbedding(ctx, company, id, emb) })
	return err
}

func (s faultyStore) CreateAPIKey(ctx context.Context, key domain.NewAPIKey) (*domain.APIKey, error) {
	return attempt(s.faults, func() (*domain.APIKey, error) { return s.Store.CreateAPIKey(ctx, key) })
}

func (s faultyStore) FindAPIKey(ctx context.Context, hash domain.SecretHash) (*domain.APIKey, error) {
	return attempt(s.faults, func() (*domain.APIKey, error) { return s.Store.FindAPIKey(ctx, hash) })
}

type faultyEmbedder struct {
	embedder.Embedder
	*faults
}

func (e faultyEmbedder) Embed(ctx context.Context, text string, task embedder.TaskType) (domain.Embedding, error) {
	return attempt(e.faults, func() (domain.Embedding, error) { return e.Embedder.Embed(ctx, text, task) })
}

// Whichever call to the store or the embedder breaks, the caller learns that it
// did: no operation reports success, an empty result, or a different problem.
func TestEveryFailureReachesTheCaller(t *testing.T) {
	ctx := context.Background()
	acme := domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout"}
	const rule, ours = "Production deploys freeze in December", "Checkout listens on port 8080"

	// world is a fresh service with facts to act on, before anything breaks.
	type world struct {
		root, member, lead *Service
		secret             string
		rule, ours, waits  uuid.UUID
	}
	companyFact := func(content string, supersedes *uuid.UUID) domain.StoreFactInput {
		return domain.StoreFactInput{Context: acme, ScopeType: domain.ScopeCompany, Content: content, SupersedesFactID: supersedes}
	}
	build := func(t *testing.T) *world {
		t.Helper()
		w := &world{root: setupTestService(t)}
		w.member = asKey(t, w.root, "agents", domain.RoleMember, "acme", "checkout")
		w.lead = asKey(t, w.root, "lead", domain.RoleMaintainer, "acme", "checkout")
		key, err := w.root.CreateKey(ctx, domain.CreateKeyInput{Name: "spare", Role: "admin"})
		if err != nil {
			t.Fatal(err)
		}
		w.secret = key.Secret
		store := func(s *Service, in domain.StoreFactInput) uuid.UUID {
			t.Helper()
			res, err := s.StoreFact(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			return res.Fact.ID
		}
		w.rule = store(w.root, companyFact(rule, nil))
		w.ours = store(w.root, domain.StoreFactInput{Context: acme, Content: ours})
		w.waits = store(w.member, companyFact(rule+" and January", &w.rule))
		return w
	}

	for name, op := range map[string]func(*world) error{
		"Authenticate": func(w *world) error { _, err := w.root.Authenticate(ctx, w.secret); return err },
		"CreateKey": func(w *world) error {
			_, err := w.root.CreateKey(ctx, domain.CreateKeyInput{Name: "new", Role: "admin"})
			return err
		},
		"ListCompanies as admin":  func(w *world) error { _, err := w.root.ListCompanies(ctx); return err },
		"ListCompanies as member": func(w *world) error { _, err := w.member.ListCompanies(ctx); return err },
		"StoreFact": func(w *world) error {
			_, err := w.root.StoreFact(ctx, domain.StoreFactInput{Context: acme, Content: "new"})
			return err
		},
		"StoreFact as a proposal": func(w *world) error {
			_, err := w.member.StoreFact(ctx, companyFact("Never deploy on Fridays", nil))
			return err
		},
		"StoreFact as a repeated proposal": func(w *world) error {
			_, err := w.member.StoreFact(ctx, companyFact(rule+" and January", &w.rule))
			return err
		},
		"StoreFacts": func(w *world) error { _, err := w.root.StoreFacts(ctx, batch("one", "two")); return err },
		"SearchFacts": func(w *world) error {
			_, err := w.root.SearchFacts(ctx, domain.SearchFactsInput{Context: acme, Query: rule + " " + ours, Limit: 2})
			return err
		},
		"ListFacts": func(w *world) error {
			_, err := w.root.ListFacts(ctx, domain.ListFactsInput{Context: acme})
			return err
		},
		"GetFact":     func(w *world) error { _, err := w.root.GetFact(ctx, acme, w.ours); return err },
		"ArchiveFact": func(w *world) error { return w.member.ArchiveFact(ctx, acme, w.ours) },
		"VerifyFact":  func(w *world) error { _, err := w.member.VerifyFact(ctx, w.ours, domain.VerifyFactInput{}); return err },
		"SetSummary": func(w *world) error {
			_, err := w.member.SetSummary(ctx, w.ours, domain.SetSummaryInput{Summary: "x"})
			return err
		},
		"ApproveFact":   func(w *world) error { _, err := w.lead.ApproveFact(ctx, acme, w.waits); return err },
		"RejectFact":    func(w *world) error { _, err := w.lead.RejectFact(ctx, acme, w.waits); return err },
		"ListProposals": func(w *world) error { _, err := w.member.ListProposals(ctx, domain.ListProposalsInput{}); return err },
		"ReembedFacts": func(w *world) error {
			_, err := w.root.ReembedFacts(ctx, domain.ReembedInput{Context: acme})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			// First without a failure, to count the calls; then once for each of them.
			for failAt, calls := 0, 0; failAt <= calls; failAt++ {
				w := build(t)
				f := &faults{failAt: failAt}
				for _, s := range []*Service{w.root, w.member, w.lead} {
					s.store = faultyStore{s.store, f}
					if name == "ReembedFacts" {
						s.embedder = embedder.NewLocalHash(64) // another model, so there is something to do
					}
					s.embedder = faultyEmbedder{s.embedder, f}
				}
				err := op(w)
				if failAt == 0 {
					if err != nil {
						t.Fatalf("with nothing broken: %v", err)
					}
					if calls = f.calls; calls == 0 {
						t.Fatal("made no calls that could fail")
					}
					continue
				}
				if !errors.Is(err, errBroken) || errors.Is(err, domain.ErrUnauthorized) {
					t.Errorf("call %d of %d broke, but the caller got %v", failAt, calls, err)
				}
			}
		})
	}
}
