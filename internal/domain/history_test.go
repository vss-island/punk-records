package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"
)

func chainOf(n int) []FactVersion {
	chain := make([]FactVersion, n)
	for i := range chain {
		chain[i] = FactVersion{ID: uuid.New(), Content: "x"}
	}
	return chain
}

// However long the chain is, a reader sees the fact, its neighbours, and the
// current version, in order, and is told how many are missing.
func TestSetHistoryKeepsWhatMatters(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 3*MaxHistoryVersions).Draw(t, "versions")
		at := rapid.IntRange(0, n-1).Draw(t, "position")
		chain := chainOf(n)
		f := Fact{ID: chain[at].ID}
		f.SetHistory(chain)

		if n == 1 {
			if f.History != nil || f.HistoryOmitted != 0 {
				t.Fatalf("a fact that was never replaced has the history %v", f.History)
			}
			return
		}
		if len(f.History) != min(n, MaxHistoryVersions) || len(f.History)+f.HistoryOmitted != n {
			t.Fatalf("%d versions shown and %d omitted of %d", len(f.History), f.HistoryOmitted, n)
		}
		shown := map[uuid.UUID]bool{}
		next := 0
		for _, v := range f.History {
			for next < n && chain[next].ID != v.ID {
				next++
			}
			if next == n {
				t.Fatal("history is out of order")
			}
			shown[v.ID] = true
		}
		for _, i := range []int{at - 1, at, at + 1, n - 1} {
			if i >= 0 && i < n && !shown[chain[i].ID] {
				t.Fatalf("version %d is missing from the history of version %d of %d", i, at, n)
			}
		}
	})
}

func TestSetHistoryCutsLongContent(t *testing.T) {
	chain := chainOf(2)
	fits := strings.Repeat("é", MaxHistoryContentRunes)
	chain[0].Content, chain[1].Content = fits, fits+"é"
	f := Fact{ID: chain[1].ID, Content: chain[1].Content}
	f.SetHistory(chain)
	if h := f.History; h[0].Content != fits || h[0].ContentTruncated || h[1].Content != fits || !h[1].ContentTruncated {
		t.Errorf("contents of %d and %d bytes, truncated %v and %v", len(h[0].Content), len(h[1].Content), h[0].ContentTruncated, h[1].ContentTruncated)
	}
	if chain[1].Content == fits || f.Content == fits {
		t.Error("SetHistory cut the caller's content")
	}
}
