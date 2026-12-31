package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// FactVersions returns versions that tell whether a copy of the current facts
// of the caller's company is out of date, and in which scopes (ADR-0039).
func (s *Service) FactVersions(ctx context.Context, caller domain.CallerContext) (*domain.FactVersions, error) {
	org, err := s.GetOrgHierarchy(ctx, caller.CompanySlug)
	if err != nil {
		return nil, err
	}
	current, err := s.store.ListCurrent(ctx, org.Company.ID)
	if err != nil {
		return nil, err
	}
	return domain.VersionsOf(*org, current), nil
}

// CheckFacts returns the state of each of the given facts, in their order.
func (s *Service) CheckFacts(ctx context.Context, input domain.CheckFactsInput) ([]domain.CheckedFact, error) {
	if n := len(input.IDs); n == 0 || n > domain.MaxCheckedFacts {
		return nil, fmt.Errorf("ids must have 1 to %d facts, got %d: %w", domain.MaxCheckedFacts, n, domain.ErrInvalidInput)
	}
	companyID, err := s.resolveCompany(ctx, input.Context)
	if err != nil {
		return nil, err
	}

	// Each round reads what replaced the facts of the one before. A fact is read
	// once, so this ends even if a damaged chain loops.
	known := map[uuid.UUID]store.Lifecycle{}
	asked := map[uuid.UUID]bool{}
	for next := input.IDs; len(next) > 0; {
		var ids []uuid.UUID
		for _, id := range next {
			if !asked[id] {
				asked[id] = true
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			break
		}
		found, err := s.store.Lifecycles(ctx, companyID, ids)
		if err != nil {
			return nil, err
		}
		next = nil
		for id, l := range found {
			known[id] = l
			if l.SupersededBy != nil {
				next = append(next, *l.SupersededBy)
			}
		}
	}

	out := make([]domain.CheckedFact, len(input.IDs))
	for i, id := range input.IDs {
		out[i] = domain.CheckedFact{ID: id, State: domain.StateMissing}
		l, ok := known[id]
		if !ok {
			continue
		}
		out[i].State = l.State()
		if out[i].State == domain.StateSuperseded {
			out[i].ReplacedBy = lastReplacement(known, l)
		}
	}
	return out, nil
}

// lastReplacement follows the replacements of l to the one that is current, if any.
func lastReplacement(known map[uuid.UUID]store.Lifecycle, l store.Lifecycle) *uuid.UUID {
	for range known {
		if l.SupersededBy == nil {
			return nil
		}
		id := *l.SupersededBy
		l = known[id]
		if l.State() == domain.StateCurrent && l.Status != "" {
			return &id
		}
	}
	return nil
}
