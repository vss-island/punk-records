package domain

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// MaxCheckedFacts is the most facts that one CheckFactsInput may name.
const MaxCheckedFacts = 500

// CurrentFact is what tells one state of a current fact, which is active and
// unexpired, from another. Its text never changes: a correction is a new fact.
type CurrentFact struct {
	ID    uuid.UUID
	Scope Scope
	// SummaryAddedAt is the only thing about its text that can change.
	SummaryAddedAt *time.Time
}

// ScopeVersion names the current facts of one scope. Version differs whenever
// one is added, retired, expires, or gets a summary, and in nothing else that
// happens to a fact, such as a verification (ADR-0039).
type ScopeVersion struct {
	ScopeType ScopeType `json:"scope_type"`
	ScopeSlug string    `json:"scope_slug"`
	Version   string    `json:"version"`
	// Facts is how many current facts the scope has.
	Facts int `json:"facts"`
}

// FactVersions has the version of every scope of a company, and one for all of
// them together. A client that has a copy of the facts compares them with those
// it got along with the copy. How they are made may change between releases.
type FactVersions struct {
	Company string         `json:"company"`
	Version string         `json:"version"`
	Scopes  []ScopeVersion `json:"scopes"`
}

// VersionsOf returns the versions for the current facts of org's company, in
// any order. Facts in a scope that org doesn't have are left out.
func VersionsOf(org OrgHierarchy, current []CurrentFact) *FactVersions {
	byScope := map[Scope][]CurrentFact{}
	for _, f := range current {
		byScope[f.Scope] = append(byScope[f.Scope], f)
	}
	out := &FactVersions{Company: org.Company.Slug}
	all := sha256.New()
	add := func(scope Scope, slug string) {
		facts := byScope[scope]
		slices.SortFunc(facts, func(a, b CurrentFact) int { return bytes.Compare(a.ID[:], b.ID[:]) })
		h := sha256.New()
		for _, f := range facts {
			var added int64
			if f.SummaryAddedAt != nil {
				added = f.SummaryAddedAt.UnixMicro() // as exact as every store keeps it
			}
			_, _ = fmt.Fprintf(h, "%s %d\n", f.ID, added)
		}
		v := ScopeVersion{ScopeType: scope.Type(), ScopeSlug: slug, Version: shortHash(h.Sum(nil)), Facts: len(facts)}
		out.Scopes = append(out.Scopes, v)
		_, _ = fmt.Fprintf(all, "%s %q %s\n", v.ScopeType, v.ScopeSlug, v.Version)
	}

	add(CompanyScope(), org.Company.Slug)
	// Stores needn't list these in the same order each time.
	units, teams, functions := slices.Clone(org.Units), slices.Clone(org.Teams), slices.Clone(org.Functions)
	slices.SortFunc(units, func(a, b Unit) int { return cmp.Compare(a.Slug, b.Slug) })
	slices.SortFunc(teams, func(a, b Team) int { return cmp.Compare(a.Slug, b.Slug) })
	slices.SortFunc(functions, func(a, b Function) int { return cmp.Compare(a.Slug, b.Slug) })
	for _, u := range units {
		add(UnitScope(u.ID), u.Slug)
	}
	for _, t := range teams {
		add(TeamScope(t.ID), t.Slug)
	}
	for _, f := range functions {
		add(FunctionScope(f.ID), f.Slug)
	}
	out.Version = shortHash(all.Sum(nil))
	return out
}

// shortHash is enough of a SHA-256 sum to tell states apart.
func shortHash(sum []byte) string { return hex.EncodeToString(sum[:16]) }

// FactState says whether a fact can still be relied on.
type FactState string

const (
	StateCurrent    FactState = "current"
	StateProposed   FactState = "proposed"
	StateSuperseded FactState = "superseded"
	StateArchived   FactState = "archived"
	StateExpired    FactState = "expired"
	// StateMissing is also that of another company's fact.
	StateMissing FactState = "missing"
)

// StateOf is the state of a fact with this status, and whether its expiry has passed.
func StateOf(status FactStatus, expired bool) FactState {
	switch {
	case status == StatusSuperseded:
		return StateSuperseded
	case status == StatusArchived:
		return StateArchived
	case expired:
		return StateExpired
	case status == StatusProposed:
		return StateProposed
	default:
		return StateCurrent
	}
}

// CheckFactsInput asks which of some facts of a company are still current.
type CheckFactsInput struct {
	Context CallerContext `json:"context"`
	IDs     []uuid.UUID   `json:"ids"`
}

// CheckedFact is the state of one fact.
type CheckedFact struct {
	ID    uuid.UUID `json:"id"`
	State FactState `json:"state"`
	// ReplacedBy is the current fact at the end of the chain of replacements of
	// a superseded one. It is nil if that has been retired too.
	ReplacedBy *uuid.UUID `json:"replaced_by,omitempty"`
}
