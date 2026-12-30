package service

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

const (
	defaultAttentionLimit = 10
	maxAttentionLimit     = 200
)

// Attention lists the facts of one scope that someone should verify, replace,
// or archive (ADR-0032). Like any listing, everyone in the company may read it.
func (s *Service) Attention(ctx context.Context, input domain.AttentionInput) (*domain.AttentionResult, error) {
	list, err := parseListFacts(domain.ListFactsInput{ScopeType: input.ScopeType})
	if err != nil {
		return nil, err
	}
	reasons := domain.AttentionReasons()
	if strings.TrimSpace(string(input.Reason)) != "" {
		reason, err := domain.ParseAttentionReason(string(input.Reason))
		if err != nil {
			return nil, err
		}
		reasons = []domain.AttentionReason{reason}
	}
	limit := clamp(input.Limit, defaultAttentionLimit, maxAttentionLimit)

	caller, err := s.principal.Confine(input.Context)
	if err != nil {
		return nil, err
	}
	resolved, err := s.store.ResolveContext(ctx, caller)
	if err != nil {
		return nil, err
	}
	scope, err := targetScope(resolved, list.scopeType)
	if err != nil {
		return nil, err
	}

	// All facts of the scope at once: which ones count depends on dates that
	// the stores keep in different places.
	facts, err := s.store.ListFacts(ctx, store.ListFilter{CompanyID: resolved.CompanyID, Scope: scope, Status: domain.StatusActive, Limit: math.MaxInt32})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(facts))
	for i, f := range facts {
		ids[i] = f.ID
	}
	lastUses, err := s.store.LastUses(ctx, resolved.CompanyID, ids)
	if err != nil {
		return nil, err
	}
	since, err := s.store.UsesRecordedSince(ctx)
	if err != nil {
		return nil, err
	}

	res := &domain.AttentionResult{UsesRecordedSince: since}
	now := time.Now()
	for _, reason := range reasons {
		found := domain.NeedAttention(reason, facts, lastUses, since, now)
		group := domain.AttentionGroup{Reason: reason, Total: len(found), Facts: []domain.AttentionFact{}}
		for _, f := range found[:min(limit, len(found))] {
			item := domain.AttentionFact{Fact: f}
			if day, ok := lastUses[f.ID]; ok {
				item.LastUsed = day.UTC().Format(time.DateOnly)
			}
			group.Facts = append(group.Facts, item)
		}
		res.Groups = append(res.Groups, group)
	}
	return res, nil
}
