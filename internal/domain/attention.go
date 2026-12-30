package domain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AttentionReason is why someone should verify, replace, or archive a fact (ADR-0032).
type AttentionReason string

const (
	// AttentionUnverified is a fact that searches return and nobody ever verified.
	AttentionUnverified AttentionReason = "unverified"
	// AttentionUnused is a fact that nobody stored, approved, used, or verified for a long time.
	AttentionUnused AttentionReason = "unused"
	// AttentionExpiring is a fact that was meant to last, and expires soon.
	AttentionExpiring AttentionReason = "expiring"
	// AttentionDuplicate is a fact that says nearly the same as an older one in its scope.
	AttentionDuplicate AttentionReason = "duplicate"
)

const (
	// AttentionUsedDays is within how many days an unverified fact was used.
	AttentionUsedDays = 30
	// AttentionUnusedDays is after how many days without use a fact counts as unused.
	AttentionUnusedDays = 90
	// AttentionExpiringDays is how many days before its expiry a fact is listed.
	AttentionExpiringDays = 14
	// AttentionLastingDays is how long a fact must have been stored for, so
	// that its expiry is listed. Shorter ones are meant to go.
	AttentionLastingDays = 30
	// AttentionMinSimilarity is how similar two facts must be to count as
	// near-duplicates, unless the caller says otherwise.
	AttentionMinSimilarity = 0.90
	// AttentionDefaultLimit and AttentionMaxLimit are for the facts of each reason.
	AttentionDefaultLimit = 10
	AttentionMaxLimit     = 200
)

// AttentionReasons returns every reason, in the order they are listed.
func AttentionReasons() []AttentionReason {
	return []AttentionReason{AttentionUnverified, AttentionUnused, AttentionExpiring, AttentionDuplicate}
}

// ParseAttentionReason trims raw and returns it as an AttentionReason.
func ParseAttentionReason(raw string) (AttentionReason, error) {
	r := AttentionReason(strings.TrimSpace(raw))
	if !slices.Contains(AttentionReasons(), r) {
		return "", fmt.Errorf("invalid reason %q, want one of %v: %w", raw, AttentionReasons(), ErrInvalidInput)
	}
	return r, nil
}

// AttentionInput is the raw request for the facts in a scope that need attention.
type AttentionInput struct {
	Context   CallerContext
	ScopeType ScopeType
	// Reason is empty for all of them.
	Reason AttentionReason
	// Limit is per reason.
	Limit int
	// MinSimilarity is for near-duplicates, and AttentionMinSimilarity if nil.
	MinSimilarity *float64
	// After is AttentionGroup.Next of the part before the one that is wanted.
	// It needs Reason to be AttentionDuplicate.
	After string
}

// AttentionFact is a fact with the last day it was used, such as 2026-12-30,
// or empty if that isn't known.
type AttentionFact struct {
	Fact     Fact   `json:"fact"`
	LastUsed string `json:"last_used,omitempty"`
	// SimilarTo is the older fact that a near-duplicate resembles most.
	SimilarTo  *Fact   `json:"similar_to,omitempty"`
	Similarity float64 `json:"similarity,omitempty"`
}

// AttentionGroup holds the facts that need attention for one reason, the most
// pressing first. Total also counts those that the limit left out.
type AttentionGroup struct {
	Reason AttentionReason `json:"reason"`
	Total  int             `json:"total"`
	Facts  []AttentionFact `json:"facts"`
	// Next is set if this is only a part of the near-duplicates, since not all
	// facts were compared yet. Total and Facts are then those of this part.
	Next string `json:"next,omitempty"`
}

// AttentionResult is the answer to AttentionInput.
type AttentionResult struct {
	Groups []AttentionGroup `json:"groups"`
	// UsesRecordedSince is when punkd began to record uses. No fact counts as
	// unused until AttentionUnusedDays after it.
	UsesRecordedSince time.Time `json:"uses_recorded_since"`
}

// KeptApart reports whether both facts were verified since the newer one was
// stored, which says that both are wanted although they look alike.
func KeptApart(a, b Fact) bool {
	newer := a.CreatedAt
	if b.CreatedAt.After(newer) {
		newer = b.CreatedAt
	}
	return a.LastVerifiedAt != nil && a.LastVerifiedAt.After(newer) && b.LastVerifiedAt != nil && b.LastVerifiedAt.After(newer)
}

// NeedAttention picks the facts that need attention for reason, the most
// pressing first. facts are active and unexpired, lastUses has the last day of
// those that were used, and since is when uses began to be recorded. It returns
// none for AttentionDuplicate, which isn't a question of dates.
func NeedAttention(reason AttentionReason, facts []Fact, lastUses map[uuid.UUID]time.Time, since, now time.Time) []Fact {
	const day = 24 * time.Hour
	// touched is the last time that anyone showed an interest in f.
	touched := func(f Fact) time.Time {
		last := f.CreatedAt
		if used := lastUses[f.ID]; used.After(last) {
			last = used
		}
		for _, at := range []*time.Time{f.LastVerifiedAt, f.ReviewedAt} {
			if at != nil && at.After(last) {
				last = *at
			}
		}
		return last
	}
	oldestFirst := func(a, b Fact) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), slices.Compare(a.ID[:], b.ID[:]))
	}

	var (
		wanted func(Fact) bool
		order  func(a, b Fact) int
	)
	switch reason {
	case AttentionUnverified:
		from := now.Add(-AttentionUsedDays * day)
		wanted = func(f Fact) bool { return f.LastVerifiedAt == nil && lastUses[f.ID].After(from) }
		order = func(a, b Fact) int { return lastUses[b.ID].Compare(lastUses[a.ID]) }
	case AttentionUnused:
		before := now.Add(-AttentionUnusedDays * day)
		wanted = func(f Fact) bool { return since.Before(before) && touched(f).Before(before) }
		order = func(a, b Fact) int { return touched(a).Compare(touched(b)) }
	case AttentionExpiring:
		until := now.Add(AttentionExpiringDays * day)
		wanted = func(f Fact) bool {
			if f.ExpiresAt == nil || f.ExpiresAt.After(until) {
				return false
			}
			// The expiry is set in hours, from a moment before CreatedAt.
			return f.ExpiresAt.Sub(f.CreatedAt).Round(time.Hour) >= AttentionLastingDays*day
		}
		order = func(a, b Fact) int { return a.ExpiresAt.Compare(*b.ExpiresAt) }
	default:
		return nil
	}
	var out []Fact
	for _, f := range facts {
		if wanted(f) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b Fact) int { return cmp.Or(order(a, b), oldestFirst(a, b)) })
	return out
}
