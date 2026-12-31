package resp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// maxFactBytes leaves room for two facts and an embedding in one transaction,
// which can have 4 MiB in Tortoise.
const maxFactBytes = 1_900_000

// InsertFact implements store.Store.
func (s *Store) InsertFact(ctx context.Context, nf domain.NewFact, supersedeID *uuid.UUID) (*domain.Fact, error) {
	return s.addFact(ctx, nf, supersedeID, domain.StatusActive)
}

// ProposeFact implements store.Store.
func (s *Store) ProposeFact(ctx context.Context, nf domain.NewFact, supersedeID *uuid.UUID) (*domain.Fact, error) {
	return s.addFact(ctx, nf, supersedeID, domain.StatusProposed)
}

// addFact stores nf with the given status, active or proposed. An active fact
// supersedes supersedeID, if set, and a proposed one only names it.
func (s *Store) addFact(ctx context.Context, nf domain.NewFact, supersedeID *uuid.UUID, status domain.FactStatus) (*domain.Fact, error) {
	if nf.Scope.IsZero() || nf.Embedding.IsZero() {
		return nil, fmt.Errorf("fact needs a scope and an embedding: %w", domain.ErrInvalidInput)
	}
	// Mirrors the facts.confidence CHECK constraint in PostgreSQL.
	if !(nf.Confidence > 0 && nf.Confidence <= 1) {
		return nil, fmt.Errorf("confidence must be in (0, 1]: %w", domain.ErrInvalidInput)
	}
	if _, err := json.Marshal(nf.Metadata); err != nil {
		return nil, fmt.Errorf("marshal metadata: %w", err)
	}
	scopeSlug, err := s.scopeSlug(ctx, nf.CompanyID, nf.Scope)
	if err != nil {
		return nil, err
	}

	var stored record
	err = s.update(ctx, func(tx *redis.Tx) (change, error) {
		now := time.Now().UTC()
		stored = record{Fact: domain.Fact{
			ID:              uuid.New(),
			CompanyID:       nf.CompanyID,
			Scope:           nf.Scope,
			ScopeSlug:       scopeSlug,
			Content:         nf.Content,
			Summary:         nf.Summary,
			Tags:            nf.Tags,
			Metadata:        nf.Metadata,
			SourceSessionID: nf.SourceSessionID,
			SourceAgent:     nf.SourceAgent,
			CreatedBy:       nf.CreatedBy,
			CreatedByKey:    nf.CreatedByKey,
			Confidence:      nf.Confidence,
			ScopeWide:       nf.ScopeWide,
			Status:          status,
			ExpiresAt:       nf.ExpiresAt,
			Sources:         nf.Sources,
			EmbeddingModel:  nf.Embedding.Model(),
			EmbeddingDim:    nf.Embedding.Dim(),
			CreatedAt:       now,
			UpdatedAt:       now,
		}}
		var old *record
		if supersedeID != nil {
			if old, err = supersedable(ctx, tx, *supersedeID, stored.Fact); err != nil {
				return nil, err
			}
			if status == domain.StatusProposed {
				stored.Fact.Supersedes = supersedeID
				old = nil // only named, and not changed yet
			} else {
				stored.Replaces = supersedeID
			}
		}
		if err := checkSize(stored); err != nil {
			return nil, err
		}
		return func(p redis.Pipeliner) {
			if old != nil {
				s.retire(ctx, p, *old, stored.Fact.ID, now)
			}
			putRecord(ctx, p, stored)
			s.putEntries(ctx, p, stored.Fact)
			putVectors(ctx, p, stored.Fact, nf.Embedding)
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return readBack(stored)
}

// checkSize refuses r if it takes more than maxFactBytes in a transaction, which
// repeats its tags in lists and vector sets. The embedding is small enough to
// leave out.
func checkSize(r record) error {
	size := len(encode(r)) + len(entryNames(r.Fact))*len(encode(entryOf(r.Fact))) + len(vectorSets(r.Fact))*len(attributesOf(r.Fact))
	if size > maxFactBytes {
		return fmt.Errorf("fact takes %d bytes, and the RESP store holds up to %d: %w", size, maxFactBytes, domain.ErrInvalidInput)
	}
	return nil
}

// readBack returns r's fact as the next read of it would, sharing nothing with
// what a caller passed in.
func readBack(r record) (*domain.Fact, error) {
	out, err := decode[record](r.Fact.ID.String(), encode(r))
	if err != nil {
		return nil, err
	}
	return &out.Fact, nil
}

// scopeSlug returns the slug of a scope, or ErrNotFound if the company has no
// such team, unit, or function. None is ever deleted.
func (s *Store) scopeSlug(ctx context.Context, company uuid.UUID, scope domain.Scope) (string, error) {
	var slug string
	err := retryBusy(ctx, func() (err error) {
		slug, err = s.rdb.Get(ctx, scopeSlugKey(company, scope)).Result()
		return err
	})
	if errors.Is(err, redis.Nil) {
		return "", fmt.Errorf("%s of company %s: %w", scope, company, domain.ErrNotFound)
	}
	return slug, err
}

// watchedFact reads the fact id of company, which must not change until the
// transaction is done.
func watchedFact(ctx context.Context, tx *redis.Tx, company, id uuid.UUID) (*record, error) {
	r, err := watched[record](ctx, tx, factKey(company, id))
	if err == nil && r == nil {
		err = fmt.Errorf("fact %s: %w", id, domain.ErrNotFound)
	}
	return r, err
}

// supersedable returns the fact id, which must be one f may supersede.
func supersedable(ctx context.Context, tx *redis.Tx, id uuid.UUID, f domain.Fact) (*record, error) {
	old, err := watchedFact(ctx, tx, f.CompanyID, id)
	if err != nil {
		return nil, fmt.Errorf("supersedes_fact_id: %w", err)
	}
	if err := store.CheckSupersedable(id, old.Fact.Scope, old.Fact.Status, f.Scope); err != nil {
		return nil, err
	}
	return old, nil
}

// retire marks a fact that supersedable returned as superseded by newID.
func (s *Store) retire(ctx context.Context, p redis.Pipeliner, r record, newID uuid.UUID, now time.Time) {
	dropVectors(ctx, p, r.Fact)
	s.dropEntries(ctx, p, r.Fact)
	r.Fact.Status = domain.StatusSuperseded
	r.Fact.SupersededBy = &newID
	r.Fact.UpdatedAt = now
	putRecord(ctx, p, r)
	s.putEntries(ctx, p, r.Fact)
}

// ReviewFact implements store.Store.
func (s *Store) ReviewFact(ctx context.Context, companyID, id uuid.UUID, review store.Review) (*domain.Fact, error) {
	var stored record
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		found, err := watchedFact(ctx, tx, companyID, id)
		if err != nil {
			return nil, err
		}
		before, now := found.Fact, time.Now().UTC()
		if err := store.CheckReviewable(id, before.Status, expired(before.ExpiresAt, now), review.Approve); err != nil {
			return nil, err
		}
		stored = *found
		stored.Fact.Status = domain.StatusArchived
		stored.Fact.ReviewedAt = &now
		stored.Fact.ReviewedByKey = review.ByKey
		stored.Fact.UpdatedAt = now
		var old *record
		if review.Approve {
			stored.Fact.Status = domain.StatusActive
			if stored.Replaces = before.Supersedes; stored.Replaces != nil {
				if old, err = supersedable(ctx, tx, *stored.Replaces, before); err != nil {
					return nil, fmt.Errorf("fact %s cannot be approved: %w", id, err)
				}
			}
		}
		return func(p redis.Pipeliner) {
			if old != nil {
				s.retire(ctx, p, *old, id, now)
			}
			s.dropEntries(ctx, p, before)
			putRecord(ctx, p, stored)
			s.putEntries(ctx, p, stored.Fact)
			if review.Approve {
				putAttributes(ctx, p, stored.Fact)
			} else {
				dropVectors(ctx, p, before)
			}
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return &stored.Fact, nil
}

// GetFact implements store.Store.
func (s *Store) GetFact(ctx context.Context, companyID, id uuid.UUID) (*domain.Fact, error) {
	r, err := s.fact(ctx, companyID, id)
	if err != nil {
		return nil, err
	}
	return &r.Fact, nil
}

func (s *Store) fact(ctx context.Context, companyID, id uuid.UUID) (*record, error) {
	r, err := load[record](ctx, s.rdb, factKey(companyID, id))
	if err == nil && r == nil {
		err = fmt.Errorf("fact %s: %w", id, domain.ErrNotFound)
	}
	return r, err
}

// maxHistorySteps keeps a damaged chain that loops from running forever.
const maxHistorySteps = 10_000

// GetFactWithHistory implements store.Store. It reads one version at a time,
// and still returns one state of the store, that of the last read forward: a
// replaced fact never changes again, so only the end of the chain can have.
func (s *Store) GetFactWithHistory(ctx context.Context, companyID, id uuid.UUID) (*domain.Fact, []domain.FactVersion, error) {
	r, err := s.fact(ctx, companyID, id)
	if err != nil {
		return nil, nil, err
	}
	chain := []domain.FactVersion{version(r.Fact)}
	walk := func(next func(*record) *uuid.UUID) error {
		at := r
		for range maxHistorySteps {
			id := next(at)
			if id == nil {
				return nil
			}
			if at, err = s.fact(ctx, companyID, *id); err != nil {
				return fmt.Errorf("history of fact %s: %w", r.Fact.ID, err)
			}
			chain = append(chain, version(at.Fact))
		}
		return nil
	}
	if err := walk(func(r *record) *uuid.UUID { return r.Replaces }); err != nil {
		return nil, nil, err
	}
	slices.Reverse(chain)
	if err := walk(func(r *record) *uuid.UUID { return r.Fact.SupersededBy }); err != nil {
		return nil, nil, err
	}
	return &r.Fact, chain, nil
}

func version(f domain.Fact) domain.FactVersion {
	content := f.Content
	runes := 0
	for i := range content {
		// One more than is shown, so that SetHistory can tell that it is cut.
		if runes > domain.MaxHistoryContentRunes {
			content = content[:i]
			break
		}
		runes++
	}
	return domain.FactVersion{
		ID: f.ID, Status: f.Status, Content: content, CreatedAt: f.CreatedAt, CreatedBy: f.CreatedBy,
		CreatedByKey: f.CreatedByKey, SourceAgent: f.SourceAgent, ExpiresAt: f.ExpiresAt,
	}
}

// ArchiveFact implements store.Store.
func (s *Store) ArchiveFact(ctx context.Context, companyID, id uuid.UUID) error {
	return s.update(ctx, func(tx *redis.Tx) (change, error) {
		r, err := watchedFact(ctx, tx, companyID, id)
		if err != nil {
			return nil, err
		}
		before := r.Fact
		if err := store.CheckArchivable(id, before.Status); err != nil {
			return nil, err
		}
		r.Fact.Status = domain.StatusArchived
		r.Fact.UpdatedAt = time.Now().UTC()
		return func(p redis.Pipeliner) {
			dropVectors(ctx, p, before)
			s.dropEntries(ctx, p, before)
			putRecord(ctx, p, *r)
			s.putEntries(ctx, p, r.Fact)
		}, nil
	})
}

// VerifyFact implements store.Store.
func (s *Store) VerifyFact(ctx context.Context, companyID, id uuid.UUID, v store.Verification) (*domain.Fact, error) {
	var stored *record
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		r, err := watchedFact(ctx, tx, companyID, id)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		f := &r.Fact
		if err := store.CheckVerifiable(id, f.Status, expired(f.ExpiresAt, now), f.Sources, v.Commits); err != nil {
			return nil, err
		}
		if f.LastVerifiedCommits == nil && len(v.Commits) > 0 {
			f.LastVerifiedCommits = make(map[string]string, len(v.Commits))
		}
		maps.Copy(f.LastVerifiedCommits, v.Commits)
		f.LastVerifiedAt, f.LastVerifiedBy, f.LastVerifiedAgent = &now, v.By, v.Agent
		if err := checkSize(*r); err != nil {
			return nil, err
		}
		stored = r
		return func(p redis.Pipeliner) {
			putRecord(ctx, p, *r)
			putAttributes(ctx, p, *f)
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return &stored.Fact, nil
}

// SetSummary implements store.Store.
func (s *Store) SetSummary(ctx context.Context, companyID, id uuid.UUID, summary, byKey string) (*domain.Fact, error) {
	var stored *record
	err := s.update(ctx, func(tx *redis.Tx) (change, error) {
		r, err := watchedFact(ctx, tx, companyID, id)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		f := &r.Fact
		if err := store.CheckSummarizable(id, f.Status, expired(f.ExpiresAt, now), f.Summary); err != nil {
			return nil, err
		}
		f.Summary, f.SummaryAddedAt, f.SummaryAddedByKey = summary, &now, byKey
		if err := checkSize(*r); err != nil {
			return nil, err
		}
		stored = r
		return func(p redis.Pipeliner) { putRecord(ctx, p, *r) }, nil
	})
	if err != nil {
		return nil, err
	}
	return &stored.Fact, nil
}

// SetEmbedding implements store.Store.
func (s *Store) SetEmbedding(ctx context.Context, companyID, id uuid.UUID, emb domain.Embedding) error {
	if emb.IsZero() {
		return fmt.Errorf("fact needs an embedding: %w", domain.ErrInvalidInput)
	}
	return s.update(ctx, func(tx *redis.Tx) (change, error) {
		r, err := watchedFact(ctx, tx, companyID, id)
		if err != nil {
			return nil, err
		}
		before := r.Fact
		r.Fact.EmbeddingModel, r.Fact.EmbeddingDim = emb.Model(), emb.Dim()
		return func(p redis.Pipeliner) {
			putRecord(ctx, p, *r)
			s.putEntries(ctx, p, r.Fact)
			// No search returns a retired fact, so its embedding isn't kept.
			if isLive(before) {
				dropVectors(ctx, p, before)
				putVectors(ctx, p, r.Fact, emb)
			}
		}, nil
	})
}

func expired(at *time.Time, now time.Time) bool { return at != nil && !at.After(now) }

// ListFacts implements store.Store.
func (s *Store) ListFacts(ctx context.Context, filter store.ListFilter) ([]domain.Fact, error) {
	if filter.Scope.IsZero() {
		return nil, fmt.Errorf("query needs a scope: %w", domain.ErrInvalidInput)
	}
	status := filter.Status
	if status == "" {
		status = domain.StatusActive
	}
	ids, err := s.page(ctx, listPrefix(filter.CompanyID, filter.Scope, status), filter.Tag, filter.Limit, filter.Offset)
	if err != nil {
		return nil, err
	}
	return s.factsAs(ctx, filter.CompanyID, ids, status)
}

// ListProposals implements store.Store.
func (s *Store) ListProposals(ctx context.Context, companyID uuid.UUID, limit, offset int) ([]domain.Fact, error) {
	ids, err := s.page(ctx, proposedPrefix(companyID), "", limit, offset)
	if err != nil {
		return nil, err
	}
	return s.factsAs(ctx, companyID, ids, domain.StatusProposed)
}

// page returns up to limit unexpired facts, 50 if it isn't positive, from
// offset on, of those in list that have tag, if it is set.
func (s *Store) page(ctx context.Context, list, tag string, limit, offset int) ([]uuid.UUID, error) {
	if limit <= 0 {
		limit = 50
	}
	offset = max(offset, 0)
	now := time.Now()
	var ids []uuid.UUID
	enough := min(min(limit, maxPage)+min(offset, maxPage)+spare, maxPage)
	err := s.scan(ctx, pageOf{list: list, tag: tag, limit: enough}, func(it item) (bool, error) {
		e, err := decodeEntry(it)
		if err != nil {
			return false, err
		}
		if expired(e.ExpiresAt, now) || tag != "" && !slices.Contains(e.Tags, tag) {
			return true, nil
		}
		if offset > 0 {
			offset--
			return true, nil
		}
		id, _, err := parsePosition(it.name)
		ids = append(ids, id)
		return len(ids) < limit, err
	})
	return ids, err
}

// ListOtherEmbeddings implements store.Store.
func (s *Store) ListOtherEmbeddings(ctx context.Context, companyID uuid.UUID, model string, dim, limit int) ([]domain.Fact, int, error) {
	now := time.Now()
	var ids []uuid.UUID
	total := 0
	err := s.scan(ctx, pageOf{list: livePrefix(companyID), limit: maxPage}, func(it item) (bool, error) {
		e, err := decodeEntry(it)
		if err != nil {
			return false, err
		}
		if expired(e.ExpiresAt, now) || e.Model == model && e.Dim == dim {
			return true, nil
		}
		total++
		if len(ids) < limit {
			id, _, err := parsePosition(it.name)
			if err != nil {
				return false, err
			}
			ids = append(ids, id)
		}
		return true, nil
	})
	if err != nil {
		return nil, 0, err
	}
	facts, err := s.factsAs(ctx, companyID, ids, "")
	return facts, total, err
}

// factsAs reads facts that a listing or a search has just found with the given
// status. One that was reviewed or retired since is returned as it was found,
// so that a result never holds a fact with its replacement, or a retired one.
func (s *Store) factsAs(ctx context.Context, companyID uuid.UUID, ids []uuid.UUID, status domain.FactStatus) ([]domain.Fact, error) {
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = factKey(companyID, id)
	}
	records, err := loadAll[record](ctx, s, keys)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Fact, len(ids))
	for i, r := range records {
		if r == nil {
			return nil, fmt.Errorf("fact %s is listed but not stored", ids[i])
		}
		f := r.Fact
		if status != "" && f.Status != status {
			f.Status, f.SupersededBy = status, nil
			if status == domain.StatusProposed {
				f.ReviewedAt, f.ReviewedByKey = nil, ""
			}
		}
		out[i] = f
	}
	return out, nil
}
