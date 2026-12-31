package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// maxOutlineRunes caps the content of each fact in a FactTree.
const maxOutlineRunes = 200

// minIDPrefix is how much of an ID someone has to give to find its fact.
const minIDPrefix = 4

// FactTreeInput is the raw request for the facts of a company, in every scope.
type FactTreeInput struct {
	Context CallerContext
	// Query keeps only facts that have each of its words somewhere in their
	// summary, content, or tags, or at the start of their ID, in any case. Empty
	// keeps all.
	Query string
}

// FactOutline is as much of a fact as it takes to place it in a tree and to
// recognize it. The fact itself, by ID, has the rest.
type FactOutline struct {
	ID        uuid.UUID `json:"id"`
	ScopeType ScopeType `json:"scope_type"`
	ScopeSlug string    `json:"scope_slug,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Content   string    `json:"content"`
	// ContentTruncated says that Content is only the start of the fact's.
	ContentTruncated bool     `json:"content_truncated,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	// Repo is the repository of the first file among the fact's sources.
	Repo      string     `json:"repo,omitempty"`
	Verified  bool       `json:"verified,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Replaced says that the fact took the place of an older one.
	Replaced bool `json:"replaced,omitempty"`
}

// FactTree is a company with its units, teams, and functions, and the active
// facts of all of them, newest first in each scope.
type FactTree struct {
	Org   OrgHierarchy  `json:"org"`
	Facts []FactOutline `json:"facts"`
}

// Outline shortens f. replaced says whether it took the place of an older fact.
func (f Fact) Outline(replaced bool) FactOutline {
	out := FactOutline{
		ID:        f.ID,
		ScopeType: f.Scope.Type(),
		ScopeSlug: f.ScopeSlug,
		Tags:      f.Tags,
		Verified:  f.LastVerifiedAt != nil,
		ExpiresAt: f.ExpiresAt,
		Replaced:  replaced,
	}
	out.Summary, _ = cutRunes(f.Summary, maxOutlineRunes)
	out.Content, out.ContentTruncated = cutRunes(f.Content, maxOutlineRunes)
	if i := slices.IndexFunc(f.Sources, Source.IsFile); i >= 0 {
		out.Repo = f.Sources[i].Repo
	}
	return out
}

// HasWords reports whether f has each of words, which are lowercase, somewhere
// in its summary, content, or tags, or is the start of its ID. A word of fewer
// than minIDPrefix characters is not looked for in the ID, since words such as
// "db" and "20" are in many IDs by chance.
func (f Fact) HasWords(words []string) bool {
	id := f.ID.String()
	text := strings.ToLower(strings.Join(append([]string{f.Summary, f.Content}, f.Tags...), "\n"))
	return !slices.ContainsFunc(words, func(w string) bool {
		return !strings.Contains(text, w) && (len(w) < minIDPrefix || !strings.HasPrefix(id, w))
	})
}
