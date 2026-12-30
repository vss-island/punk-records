package service

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

const (
	// maxCompared and maxComparisons keep one request for near-duplicates to a
	// few seconds. Each fact is compared with all others of its scope.
	maxCompared    = 1000
	maxComparisons = 4_000_000
	// similarPerFact is how many facts similar to one are looked at. All but
	// the first only matter if someone decided to keep the first (see domain.KeptApart).
	similarPerFact = 20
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
	if input.After != "" && !slices.Equal(reasons, []domain.AttentionReason{domain.AttentionDuplicate}) {
		return nil, fmt.Errorf("after needs reason %q: %w", domain.AttentionDuplicate, domain.ErrInvalidInput)
	}
	after, err := parsePlace(input.After)
	if err != nil {
		return nil, err
	}
	minSimilarity := domain.AttentionMinSimilarity
	if input.MinSimilarity != nil {
		if err := checkMinSimilarity(*input.MinSimilarity); err != nil {
			return nil, err
		}
		minSimilarity = *input.MinSimilarity
	}
	limit := clamp(input.Limit, domain.AttentionDefaultLimit, domain.AttentionMaxLimit)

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
		group := domain.AttentionGroup{Reason: reason}
		var found []domain.AttentionFact
		if reason == domain.AttentionDuplicate {
			query := store.SimilarOlderQuery{CompanyID: resolved.CompanyID, Scope: scope, MinSimilarity: minSimilarity, PerFact: similarPerFact}
			if found, group.Next, err = s.nearDuplicates(ctx, query, facts, after); err != nil {
				return nil, err
			}
		} else {
			for _, f := range domain.NeedAttention(reason, facts, lastUses, since, now) {
				found = append(found, domain.AttentionFact{Fact: f})
			}
		}
		group.Total = len(found)
		group.Facts = append([]domain.AttentionFact{}, found[:min(limit, len(found))]...)
		for i, item := range group.Facts {
			if day, ok := lastUses[item.Fact.ID]; ok {
				group.Facts[i].LastUsed = day.UTC().Format(time.DateOnly)
			}
		}
		res.Groups = append(res.Groups, group)
	}
	return res, nil
}

// nearDuplicates compares a part of facts, those that come after the given
// place, with every older one. It returns those that resemble one, the most
// similar first, and the place to go on from, or "" if that was the last part.
//
// Comparing only with older facts names each group of n similar facts n-1
// times, which is how many of them are too many.
func (s *Service) nearDuplicates(ctx context.Context, query store.SimilarOlderQuery, facts []domain.Fact, after domain.Fact) ([]domain.AttentionFact, string, error) {
	facts = slices.SortedFunc(slices.Values(facts), store.OldestFirst)
	start, found := slices.BinarySearchFunc(facts, after, store.OldestFirst)
	if found {
		start++
	}
	size := max(1, min(maxCompared, maxComparisons/max(1, len(facts))))
	part := facts[start:min(start+size, len(facts))]
	next := ""
	if start+len(part) < len(facts) {
		next = formatPlace(part[len(part)-1])
	}

	byID := make(map[uuid.UUID]domain.Fact, len(facts))
	for _, f := range facts {
		byID[f.ID] = f
	}
	for _, f := range part {
		query.Facts = append(query.Facts, f.ID)
	}
	similar, err := s.store.SimilarOlder(ctx, query)
	if err != nil {
		return nil, "", err
	}
	var out []domain.AttentionFact
	for _, f := range part {
		for _, other := range similar[f.ID] {
			older, ok := byID[other.ID]
			if !ok || domain.KeptApart(f, older) {
				continue
			}
			out = append(out, domain.AttentionFact{Fact: f, SimilarTo: &older, Similarity: other.Similarity})
			break
		}
	}
	slices.SortStableFunc(out, func(a, b domain.AttentionFact) int { return cmp.Compare(b.Similarity, a.Similarity) })
	return out, next, nil
}

// formatPlace names the place of f among facts in the order they were stored,
// which stays the same if f is archived.
func formatPlace(f domain.Fact) string {
	return f.CreatedAt.UTC().Format(time.RFC3339Nano) + "_" + f.ID.String()
}

// parsePlace returns a fact with the place that formatPlace gave, or the zero
// one, which comes before all others, if raw is empty.
func parsePlace(raw string) (domain.Fact, error) {
	if raw == "" {
		return domain.Fact{}, nil
	}
	created, id, _ := strings.Cut(raw, "_")
	at, timeErr := time.Parse(time.RFC3339Nano, created)
	parsed, idErr := uuid.Parse(id)
	if timeErr != nil || idErr != nil {
		return domain.Fact{}, fmt.Errorf("after must be the next of an earlier answer, got %q: %w", raw, domain.ErrInvalidInput)
	}
	return domain.Fact{ID: parsed, CreatedAt: at}, nil
}
