// Package store defines the Store interface, with the queries and checks that
// its implementations share.
package store

import (
	"bytes"
	"cmp"
	"context"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

// ListFilter selects facts in one company for ListFacts.
type ListFilter struct {
	CompanyID uuid.UUID
	// Scope restricts the listing to facts in exactly that scope. It is
	// required: a zero Scope is ErrInvalidInput.
	Scope  domain.Scope
	Tag    string
	Status domain.FactStatus
	Limit  int
	Offset int
}

// SearchQuery runs a per-scope top-K vector search over each of Scopes and
// merges the results ranked by similarity * scope weight * verification weight.
// A search of one scope with uniform weights is the near-duplicate lookup: see SimilarInScopeQuery.
//
// Weights are used exactly as given: a zero weight scores that scope's facts
// zero rather than defaulting to anything.
//
// UnverifiedWeight multiplies the score of a fact that was never verified, and
// is also used exactly as given. Like the scope weights it ranks the candidates
// each scope contributes, which are chosen by similarity alone.
//
// Exact ranks every matching fact by exact distance, never through an
// approximate index. SimilarInScopeQuery sets it: dedup decides whether a
// write is a duplicate, so it must not miss a match (ADR-0011). Without it a
// store may use an approximate index for large scopes.
type SearchQuery struct {
	CompanyID uuid.UUID
	Scopes    []domain.Scope
	Query     domain.Embedding
	Tags      []string
	// ScopeWideOnly matches only facts marked ScopeWide.
	ScopeWideOnly bool
	MinSimilarity float64
	PerScopeLimit int
	Limit         int
	Weights       domain.ScopeWeights
	// UnverifiedWeight is 1 to ignore verification.
	UnverifiedWeight float64
	Exact            bool
	// Status is active if empty.
	Status domain.FactStatus
}

// Review is a maintainer's decision on a proposed fact.
type Review struct {
	Approve bool
	// ByKey names the key that decided. It is empty for PUNK_API_KEY.
	ByKey string
}

// Verification records who checked a fact and at which commits, keyed by repository.
type Verification struct {
	By      string
	Agent   string
	Commits map[string]string
}

// Lifecycle is what became of a fact since it was stored.
type Lifecycle struct {
	Status       domain.FactStatus
	SupersededBy *uuid.UUID
	Expired      bool
}

// State is what l means to someone who has a copy of the fact.
func (l Lifecycle) State() domain.FactState { return domain.StateOf(l.Status, l.Expired) }

// FactRef names a fact of a company.
type FactRef struct {
	CompanyID, ID uuid.UUID
}

// SimilarOlderQuery asks for near-duplicates among the active, unexpired facts
// in exactly Scope.
type SimilarOlderQuery struct {
	CompanyID uuid.UUID
	Scope     domain.Scope
	// Facts are the ones to compare with all those stored before them.
	Facts         []uuid.UUID
	MinSimilarity float64
	// PerFact is the most similar facts returned for each of Facts.
	PerFact int
}

// SimilarFact is a fact that says nearly the same as another one.
type SimilarFact struct {
	ID         uuid.UUID
	Similarity float64
}

// OldestFirst orders facts by the time they were stored, then by ID.
func OldestFirst(a, b domain.Fact) int {
	return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), bytes.Compare(a.ID[:], b.ID[:]))
}

// DayOf returns the start of t's day in UTC, which is how uses are dated.
func DayOf(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

// SimilarInScopeQuery builds the SearchQuery for the active facts most
// similar to query inside one exact scope, scored by plain similarity. It is
// always exact.
func SimilarInScopeQuery(companyID uuid.UUID, scope domain.Scope, query domain.Embedding, minSimilarity float64, limit int) SearchQuery {
	if limit <= 0 {
		limit = 5
	}
	return SearchQuery{
		CompanyID:        companyID,
		Scopes:           []domain.Scope{scope},
		Query:            query,
		MinSimilarity:    minSimilarity,
		PerScopeLimit:    limit,
		Limit:            limit,
		Weights:          domain.UniformScopeWeights(),
		UnverifiedWeight: 1,
		Exact:            true,
	}
}

// SimilarProposalsQuery is SimilarInScopeQuery over the facts that wait for review.
func SimilarProposalsQuery(companyID uuid.UUID, scope domain.Scope, query domain.Embedding, minSimilarity float64, limit int) SearchQuery {
	q := SimilarInScopeQuery(companyID, scope, query, minSimilarity, limit)
	q.Status = domain.StatusProposed
	return q
}

// Limits returns the result limit and the per-scope candidate limit with
// defaults applied: 10 results, and twice the result limit per scope. The
// doubling saturates rather than overflowing.
func (q SearchQuery) Limits() (limit, perScope int) {
	limit = q.Limit
	if limit <= 0 {
		limit = 10
	}
	perScope = q.PerScopeLimit
	if perScope <= 0 {
		perScope = limit
		if limit <= math.MaxInt/2 {
			perScope = 2 * limit
		}
	}
	return limit, perScope
}

// Fills reports whether results leave no room for the matches a search cut off,
// and there is a second place to give to one of them.
func (q SearchQuery) Fills(results []domain.ScoredFact) bool {
	limit, _ := q.Limits()
	return limit >= 2 && len(results) >= limit
}

// Store abstracts persistence for organizational hierarchies and vector-indexed facts.
//
// Org operations are keyed by slug. Slugs are trimmed; a blank required slug
// or name is ErrInvalidInput, and an unknown company, unit, team, or function
// is ErrNotFound. Returned slices are never nil on success.
type Store interface {
	// Org hierarchy
	UpsertCompany(ctx context.Context, slug, name string) (*domain.Company, error)
	ListCompanies(ctx context.Context) ([]domain.Company, error)

	UpsertUnit(ctx context.Context, companySlug, slug, name string) (*domain.Unit, error)
	ListUnits(ctx context.Context, companySlug string) ([]domain.Unit, error)

	// UpsertTeam creates the team under the named unit, or moves an existing team of that slug to it.
	UpsertTeam(ctx context.Context, companySlug, unitSlug, slug, name string) (*domain.Team, error)
	ListTeams(ctx context.Context, companySlug string) ([]domain.Team, error)

	UpsertFunction(ctx context.Context, companySlug, slug, name string) (*domain.Function, error)
	ListFunctions(ctx context.Context, companySlug string) ([]domain.Function, error)

	GetOrgHierarchy(ctx context.Context, companySlug string) (*domain.OrgHierarchy, error)

	// ResolveContext resolves the caller's slugs in one consistent read. The
	// company is required. A team brings its unit with it, and a unit slug
	// that disagrees with the team's unit is ErrInvalidInput.
	ResolveContext(ctx context.Context, caller domain.CallerContext) (domain.ResolvedContext, error)

	// Facts
	// InsertFact stores fact as active and, when supersedeID is set, marks that
	// fact of the same company superseded by the new one in the same transaction.
	// Only a fact in the new fact's exact scope can be superseded, else it is
	// ErrInvalidInput; and only an active one: a superseded or archived one is
	// ErrConflict (see CheckSupersedable), and of concurrent supersedes of one
	// fact exactly one succeeds. A failed supersede stores nothing.
	InsertFact(ctx context.Context, fact domain.NewFact, supersedeID *uuid.UUID) (*domain.Fact, error)
	// ProposeFact stores fact as proposed. supersedeID is recorded as the fact
	// it replaces once approved, under InsertFact's conditions, and is not
	// changed yet.
	ProposeFact(ctx context.Context, fact domain.NewFact, supersedeID *uuid.UUID) (*domain.Fact, error)
	// ReviewFact makes a proposed fact of companyID active or archived and
	// returns it. Approving it supersedes the fact it replaces in the same
	// transaction, and is ErrConflict if that one is no longer active. A fact
	// that isn't proposed is ErrConflict (see CheckReviewable), so of
	// concurrent reviews of one fact exactly one succeeds.
	ReviewFact(ctx context.Context, companyID, id uuid.UUID, review Review) (*domain.Fact, error)
	// ListProposals returns the unexpired facts of companyID, in any scope,
	// that wait for review, oldest first.
	ListProposals(ctx context.Context, companyID uuid.UUID, limit, offset int) ([]domain.Fact, error)
	// GetFact and ArchiveFact see only facts of companyID: a fact of another
	// company is reported as ErrNotFound, exactly like a missing one.
	// Archiving a superseded or proposed fact is ErrConflict (see CheckArchivable);
	// archiving an archived one again succeeds.
	GetFact(ctx context.Context, companyID, id uuid.UUID) (*domain.Fact, error)
	ArchiveFact(ctx context.Context, companyID, id uuid.UUID) error
	// GetFactWithHistory returns what GetFact does, and the chain of
	// replacements the fact is part of: every fact before it, itself, and every
	// fact after it, oldest first. The content of a version may be cut, but not
	// to domain.MaxHistoryContentRunes or less, so that SetHistory can tell.
	// Both see one state of the store. A proposal is no part of the chain of
	// the fact it would replace until it is approved.
	GetFactWithHistory(ctx context.Context, companyID, id uuid.UUID) (*domain.Fact, []domain.FactVersion, error)
	// VerifyFact records that a fact of companyID was checked now and still
	// holds, merging v's commits into the ones already recorded, and returns
	// it. UpdatedAt is left alone, since the fact itself did not change. Only
	// an active, unexpired fact can be verified, and only at commits of
	// repositories it cites (see CheckVerifiable).
	VerifyFact(ctx context.Context, companyID, id uuid.UUID, v Verification) (*domain.Fact, error)
	// SetSummary gives a fact of companyID that has no summary one, records
	// when and with which key (empty for PUNK_API_KEY), and returns the fact (see
	// CheckSummarizable). Nothing else changes, the embedding and UpdatedAt
	// included.
	SetSummary(ctx context.Context, companyID, id uuid.UUID, summary, byKey string) (*domain.Fact, error)
	ListFacts(ctx context.Context, filter ListFilter) ([]domain.Fact, error)
	// ListCurrent returns every active, unexpired fact of companyID, in any
	// scope and order. A fact that changes during the call may be left out, as
	// long as a later call returns something else.
	ListCurrent(ctx context.Context, companyID uuid.UUID) ([]domain.CurrentFact, error)
	// Lifecycles returns what became of these facts of companyID, without those
	// it doesn't have.
	Lifecycles(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Lifecycle, error)
	Search(ctx context.Context, query SearchQuery) ([]domain.ScoredFact, error)
	// SearchWithScopeWide returns what Search does and, if that fills a limit
	// of at least 2, what it does with ScopeWideOnly. Both see one state of the
	// store, so they never hold a fact and its replacement.
	SearchWithScopeWide(ctx context.Context, query SearchQuery) (ranked, scopeWide []domain.ScoredFact, err error)

	// SimilarOlder returns, for each of the query's facts, the facts older than
	// it (see OldestFirst) that are similar enough, the most similar first, and
	// equally similar ones newest first. Facts without any are left out, and so
	// are those that aren't active, unexpired, and in the scope. Only facts
	// embedded with the same model and dimension are compared. A store may miss
	// some of a fact that has 1,000 similar ones or more.
	SimilarOlder(ctx context.Context, query SimilarOlderQuery) (map[uuid.UUID][]SimilarFact, error)

	// ListOtherEmbeddings returns up to limit facts of companyID that a search
	// with this model and dimension misses, oldest first, and how many there are.
	// Only active and proposed, unexpired facts count: no search returns the rest.
	ListOtherEmbeddings(ctx context.Context, companyID uuid.UUID, model string, dim, limit int) ([]domain.Fact, int, error)
	// SetEmbedding replaces the embedding of a fact of companyID and nothing
	// else. UpdatedAt is left alone, since the fact itself did not change.
	SetEmbedding(ctx context.Context, companyID, id uuid.UUID, emb domain.Embedding) error

	// RecordUses notes that facts were used on day, which is cut to a date in
	// UTC (see DayOf). A fact keeps the latest of its days. Facts that don't exist
	// are no error, but LastUses may then return them.
	RecordUses(ctx context.Context, day time.Time, facts []FactRef) error
	// LastUses returns the last day that each of these facts of companyID was
	// used, without those that never were.
	LastUses(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]time.Time, error)
	// UsesRecordedSince is when the store began to keep uses. Nothing is known
	// about the time before.
	UsesRecordedSince(ctx context.Context) (time.Time, error)

	// API keys (ADR-0021)
	// CreateAPIKey stores a new key. A name already used, even by a revoked
	// key, is ErrConflict, and an unknown company or team is ErrNotFound.
	CreateAPIKey(ctx context.Context, key domain.NewAPIKey) (*domain.APIKey, error)
	// ListAPIKeys returns every key, revoked ones included, by name.
	ListAPIKeys(ctx context.Context) ([]domain.APIKey, error)
	// FindAPIKey returns the key with the given secret. An unknown or revoked
	// one is ErrNotFound.
	FindAPIKey(ctx context.Context, hash domain.SecretHash) (*domain.APIKey, error)
	// RevokeAPIKey revokes the named key for good. Revoking it again changes nothing.
	RevokeAPIKey(ctx context.Context, name string) (*domain.APIKey, error)

	// Invites (ADR-0034)
	// CreateInvite stores a new invite. A key name already used, or meant for
	// another open invite, is ErrConflict, and an unknown company or team is
	// ErrNotFound.
	CreateInvite(ctx context.Context, invite domain.NewInvite) (*domain.Invite, error)
	// ListOpenInvites returns the invites that can still be used, oldest first.
	ListOpenInvites(ctx context.Context) ([]domain.Invite, error)
	// FindInvite returns the invite with the given code, open or not.
	FindInvite(ctx context.Context, code domain.SecretHash) (*domain.Invite, error)
	// UseInvite creates the invite's key with the given secret and closes the
	// invite, both or neither. Of several calls at once, one succeeds. An invite
	// that isn't open is ErrConflict, and so is a key name used since.
	UseInvite(ctx context.Context, code, secret domain.SecretHash) (*domain.APIKey, error)
	// CancelInvite closes an open invite for good. One that was used is
	// ErrConflict. Canceling it again changes nothing.
	CancelInvite(ctx context.Context, id uuid.UUID) (*domain.Invite, error)

	// Close releases the store's resources.
	Close() error
}
