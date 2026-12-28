package domain

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

const (
	// MaxHistoryVersions is how many versions Fact.History holds at most.
	MaxHistoryVersions = 50
	// MaxHistoryContentRunes caps the content of each version in Fact.History.
	MaxHistoryContentRunes = 500
)

// FactVersion is one fact in a chain of replacements: enough to see what
// changed, when, and by whom. The fact itself, by ID, has the rest.
type FactVersion struct {
	ID      uuid.UUID  `json:"id"`
	Status  FactStatus `json:"status"`
	Content string     `json:"content"`
	// ContentTruncated says that Content is only the start of the fact's.
	ContentTruncated bool       `json:"content_truncated,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	CreatedBy        string     `json:"created_by,omitempty"`
	CreatedByKey     string     `json:"created_by_key,omitempty"`
	SourceAgent      string     `json:"source_agent,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
}

// SetHistory fills in f's History from chain, every version from the oldest to
// the current one, f included. A fact that neither replaced another nor was
// replaced has no history. A chain that is too long keeps the current version
// and those nearest to f, so that a reader can go on from any of them.
func (f *Fact) SetHistory(chain []FactVersion) {
	f.History, f.HistoryOmitted = nil, 0
	if len(chain) < 2 {
		return
	}
	kept := chain
	if n := len(chain); n > MaxHistoryVersions {
		at := 0
		for i, v := range chain {
			if v.ID == f.ID {
				at = i
			}
		}
		start := min(max(at-MaxHistoryVersions/2, 0), n-MaxHistoryVersions)
		near := chain[start : start+MaxHistoryVersions-1]
		kept = append(slices.Clip(near), chain[n-1])
	}
	f.HistoryOmitted = len(chain) - len(kept)
	f.History = make([]FactVersion, len(kept))
	for i, v := range kept {
		v.Content, v.ContentTruncated = cutRunes(v.Content, MaxHistoryContentRunes)
		f.History[i] = v
	}
}

// cutRunes returns the first limit runes of s, and whether that left any out.
func cutRunes(s string, limit int) (string, bool) {
	seen := 0
	for i := range s {
		if seen == limit {
			return s[:i], true
		}
		seen++
	}
	return s, false
}
