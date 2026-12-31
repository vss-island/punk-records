package service

import (
	"context"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// FactTree returns the caller's company with the active facts of every scope,
// shortened (ADR-0035). Everyone in the company may read all of them (ADR-0021).
func (s *Service) FactTree(ctx context.Context, input domain.FactTreeInput) (*domain.FactTree, error) {
	org, err := s.GetOrgHierarchy(ctx, input.Context.CompanySlug)
	if err != nil {
		return nil, err
	}
	scopes := []domain.Scope{domain.CompanyScope()}
	for _, u := range org.Units {
		scopes = append(scopes, domain.UnitScope(u.ID))
	}
	for _, t := range org.Teams {
		scopes = append(scopes, domain.TeamScope(t.ID))
	}
	for _, f := range org.Functions {
		scopes = append(scopes, domain.FunctionScope(f.ID))
	}

	words := strings.Fields(strings.ToLower(input.Query))
	tree := &domain.FactTree{Org: *org, Facts: []domain.FactOutline{}}
	for _, scope := range scopes {
		list := store.ListFilter{CompanyID: org.Company.ID, Scope: scope, Status: domain.StatusActive, Limit: math.MaxInt32}
		facts, err := s.store.ListFacts(ctx, list)
		if err != nil {
			return nil, err
		}
		if len(facts) == 0 {
			continue // and nothing that was replaced, except by facts retired since
		}
		// Only the older fact knows what replaced it.
		list.Status = domain.StatusSuperseded
		older, err := s.store.ListFacts(ctx, list)
		if err != nil {
			return nil, err
		}
		replaced := make(map[uuid.UUID]bool, len(older))
		for _, f := range older {
			if f.SupersededBy != nil {
				replaced[*f.SupersededBy] = true
			}
		}
		for _, f := range facts {
			if f.HasWords(words) {
				tree.Facts = append(tree.Facts, f.Outline(replaced[f.ID]))
			}
		}
	}
	return tree, nil
}
