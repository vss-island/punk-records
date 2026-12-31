package cli

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Facts that change while the pages are read must not cost an export any other
// fact. Changes made while it reads the last listing may be missing from it.
func TestExportHasEveryFactThoughFactsChange(t *testing.T) {
	const oldest = `"alpha0 beta0 gamma0"` // on the last page
	export := func(f *changingFacts) []string {
		f.t.Helper()
		f.runChanging(0, "export", "--scope", "company", "--output", f.path)
		return strings.Split(strings.TrimSuffix(f.read(), "\n"), "\n")
	}
	// check wants the export to be the same as one made when nothing changes.
	check := func(f *changingFacts, got []string) {
		f.t.Helper()
		if want := export(f); !slices.Equal(got, want) {
			f.t.Errorf("exported %d facts; want the %d current ones", len(got), len(want))
		}
	}

	t.Run("archived", func(t *testing.T) {
		f := newChangingFacts(t)
		id := f.store("a passing fact")
		f.beforePage = func(page int) {
			if page == 2 {
				f.run(0, "archive", id)
			}
		}
		got := export(f)
		if len(got) != 450 {
			t.Errorf("exported %d facts, want 450", len(got))
		}
		check(f, got)
	})
	t.Run("replaced while another is archived, so that no page moves", func(t *testing.T) {
		f := newChangingFacts(t)
		id, passing := f.idOf(oldest), f.store("a passing fact")
		f.beforePage = func(page int) {
			if page == 2 {
				f.run(0, "archive", passing)
				f.run(0, "store", "the replacement", "--scope", "company", "--supersedes", id)
			}
		}
		got := export(f)
		if all := strings.Join(got, "\n"); len(got) != 450 || !strings.Contains(all, "the replacement") || strings.Contains(all, oldest) {
			t.Errorf("exported %d facts; want 450 with the replacement and without the fact it replaced", len(got))
		}
		check(f, got)
	})
	t.Run("without end", func(t *testing.T) {
		f := newChangingFacts(t)
		if err := os.WriteFile(f.path, []byte("earlier"), 0o600); err != nil {
			t.Fatal(err)
		}
		id, pages := f.store("a passing fact"), 0
		f.beforePage = func(page int) {
			if pages = page; page%3 == 2 {
				f.run(0, "archive", id)
				id = f.store("a passing fact")
			}
		}
		out := f.runChanging(1, "export", "--scope", "company", "--output", f.path)
		if !strings.Contains(out, "run it again") || pages != 3*maxListings || f.read() != "earlier" {
			t.Errorf("printed %q after %d pages; want an error, and the earlier export left alone", out, pages)
		}
	})
}
