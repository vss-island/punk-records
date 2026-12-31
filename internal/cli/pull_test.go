package cli

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPull(t *testing.T) {
	env := map[string]string{"PUNK_COMPANY": "acme", "PUNK_TEAM": "checkout"}
	app, stdout, stderr := newTestApp(t, "", env)
	var sent []string
	server := app.HTTPClient.Transport
	app.HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.Path+" "+r.URL.Query().Get("scope_type"))
		return server.RoundTrip(r)
	})
	run := func(wantCode int, args ...string) string {
		t.Helper()
		code, out, errOut := runCLI(app, stdout, stderr, "", args...)
		if code != wantCode {
			t.Fatalf("punk %q: code %d, want %d\n%s%s", args, code, wantCode, out, errOut)
		}
		return out + errOut
	}
	storedID := regexp.MustCompile(`[0-9a-f-]{36}`)
	store := func(args ...string) string { return storedID.FindString(run(0, append([]string{"store"}, args...)...)) }

	manifest := filepath.Join(t.TempDir(), "org.yaml")
	if err := os.WriteFile(manifest, []byte("company: {slug: acme, name: Acme}\nunits: [{slug: payments, name: P, teams: [{slug: checkout, name: C}]}]\nfunctions: [{slug: eng, name: E}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(0, "org", "apply", "-f", manifest)
	pool := store("Pool size is 10 <per pod> & no more", "--summary", "Pool size")
	freeze := store("Deploys freeze on Friday afternoons", "--scope", "company")
	logs := store("Logs are kept for ninety days", "--scope", "unit")

	path := filepath.Join(t.TempDir(), "facts.jsonl")
	pull := func(wantCode int, more ...string) string {
		t.Helper()
		sent = nil
		return run(wantCode, append([]string{"pull", "--file", path}, more...)...)
	}
	read := func() string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	wants := func(got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("missing %q in\n%s", w, got)
			}
		}
	}

	wants(pull(1, "--check"), "error: there is no copy at "+path+" yet")
	wants(pull(0), "Copied 3 fact(s) of acme to "+path)
	wants(read(), pool, freeze, logs, "Pool size is 10 <per pod> & no more")

	// While nothing changes, one request is enough.
	for _, args := range [][]string{nil, {"--check"}} {
		wants(pull(0, args...), "Up to date: 3 fact(s) of acme in "+path)
		if len(sent) != 1 {
			t.Errorf("sent %q, want one request", sent)
		}
	}

	step2 := store("Pool size is 20", "--supersedes", pool)
	step3 := store("Pool size is 30", "--summary", "New pool size", "--supersedes", step2)
	run(0, "archive", logs)
	added := store("Certificates rotate every quarter")
	before := read()
	report := "Replaced: 1\n- [team:checkout] Pool size\n   id=" + pool + "\n   now: New pool size\n   id=" + step3 + "\n" +
		"Archived: 1\n- [unit:payments] Logs are kept for ninety days\n   id=" + logs + "\n" +
		"Added: 1\n- [team:checkout] Certificates rotate every quarter\n   id=" + added + "\n"
	if got, want := pull(1, "--check"), report+"error: "+path+" is out of date; run punk pull to update it\n"; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	if read() != before {
		t.Error("--check changed the copy")
	}
	if got, want := pull(0), "Updated "+path+": 3 fact(s) of acme\n"+report; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	// The unit has no facts left, and the company's haven't changed.
	if got := strings.Join(sent, ","); got != "/api/v1/facts/versions ,/api/v1/facts team,/api/v1/facts/check " {
		t.Errorf("sent %s, want only the team's facts to be read", got)
	}
	if now := read(); strings.Contains(now, pool) || strings.Contains(now, logs) {
		t.Errorf("the copy still has retired facts:\n%s", now)
	}
	wants(read(), freeze, step3, added)
	wants(pull(0, "--check"), "Up to date: 3 fact(s)")

	// A new team is no change to any fact.
	run(0, "org", "apply", "-f", manifest)
	if err := os.WriteFile(manifest, []byte("company: {slug: acme, name: Acme}\nunits: [{slug: growth, name: G}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(0, "org", "apply", "-f", manifest)
	wants(pull(0, "--check"), "Up to date: 3 fact(s)")

	// A lost line is noticed, though the versions still match.
	lines := strings.SplitAfter(strings.TrimSuffix(read(), "\n"), "\n")
	if err := os.WriteFile(path, []byte(strings.Join(lines[:len(lines)-1], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	wants(pull(0), "Updated ", "Added: 1\n")
	wants(read(), freeze, step3, added)

	wants(pull(1, "--company", "globex"), "has the facts of company acme, not globex")
	for content, want := range map[string]string{
		"":                       "is not a copy made by punk pull",
		"my notes":               "is not a copy made by punk pull",
		`{"content":"exported"}`: "is not a copy made by punk pull",
		`{"punk_copy":2}`:        "was made by another version of punk",
		strings.Replace(read(), `"id":"`, `"id":"x`, 1): "is damaged",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		wants(pull(1), want)
		if read() != content || len(sent) != 0 {
			t.Errorf("%q: the file was changed, or something was sent: %q", content, sent)
		}
	}
}

func TestPullFromAnOldServer(t *testing.T) {
	run, _ := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, func(request) (int, string) {
		return http.StatusBadRequest, `{"error":"invalid input"}`
	})
	if code, _, errOut := run("", "pull", "--file", filepath.Join(t.TempDir(), "x")); code != 1 || !strings.Contains(errOut, "needs punkd v0.10.0 or later") {
		t.Errorf("code %d, %q", code, errOut)
	}
}

// Facts that come and go while the pages are read must not hide that the copy
// lacks another one, though their number and the version are right.
func TestPullNoticesAFactMissedBetweenPages(t *testing.T) {
	const passing = "a passing fact"
	const again = "run punk pull again"
	// comeAndGo makes a fact take the place of a missing one: the first page has
	// the first passing fact, and no page has the second.
	comeAndGo := func(f *changingFacts) {
		var ids []string
		f.beforePage = func(page int) {
			switch page {
			case 1, 2:
				ids = append(ids, f.store(passing))
			case 3:
				f.run(0, "archive", ids[0])
				f.run(0, "archive", ids[1])
			}
		}
	}

	t.Run("in a new copy", func(t *testing.T) {
		f := newChangingFacts(t)
		comeAndGo(f)
		if out := f.pull(0); !strings.Contains(out, "Copied 450 fact(s)") || !strings.Contains(out, again) || !strings.Contains(f.read(), passing) {
			t.Fatalf("got %s; want 450 facts with a passing one", out)
		}
		if out := f.pull(0); !strings.Contains(out, "Archived: 1\n") || !strings.Contains(out, "Added: 1\n") || strings.Contains(out, again) {
			t.Errorf("the copy wasn't repaired:\n%s", out)
		}
		if out := f.pull(0, "--check"); !strings.Contains(out, "Up to date: 450 fact(s)") {
			t.Errorf("got %s", out)
		}
	})
	t.Run("in an old copy", func(t *testing.T) {
		f := newChangingFacts(t)
		f.pull(0)
		f.store("a lasting fact")
		comeAndGo(f)
		if out := f.pull(0); !strings.Contains(out, "Updated ") || !strings.Contains(out, ": 452 fact(s)") || !strings.Contains(out, again) {
			t.Fatalf("got %s; want the old fact that was missed to be kept", out)
		}
		if out := f.pull(0); !strings.Contains(out, "Archived: 1\n") || strings.Contains(out, "Added") {
			t.Errorf("want only the passing fact to be reported:\n%s", out)
		}
		if out := f.pull(0, "--check"); !strings.Contains(out, "Up to date: 451 fact(s)") {
			t.Errorf("got %s", out)
		}
	})
	t.Run("in a check that finds nothing", func(t *testing.T) {
		f := newChangingFacts(t)
		f.pull(0)
		id := f.store(passing)
		f.beforePage = func(page int) {
			switch page {
			case 1, 3:
				f.run(0, "archive", id)
			case 2:
				id = f.store(passing)
			}
		}
		if out := f.pull(1, "--check"); !strings.Contains(out, "run the check again") || strings.Contains(out, "Up to date") {
			t.Errorf("got %s", out)
		}
		if out := f.pull(0, "--check"); !strings.Contains(out, "Up to date: 450 fact(s)") {
			t.Errorf("got %s", out)
		}
	})
}

// changingFacts has a company with 450 facts, and can change them during a pull or an export.
type changingFacts struct {
	t              *testing.T
	app            *App
	stdout, stderr *bytes.Buffer
	path           string
	// beforePage is called before each page of facts that is read.
	beforePage func(page int)
}

func newChangingFacts(t *testing.T) *changingFacts {
	f := &changingFacts{t: t}
	f.app, f.stdout, f.stderr = newTestApp(t, "", map[string]string{"PUNK_COMPANY": "acme"})
	dir := t.TempDir()
	manifest, facts := filepath.Join(dir, "org.yaml"), filepath.Join(dir, "in.jsonl")
	f.path = filepath.Join(dir, "facts.jsonl")
	var lines strings.Builder
	for i := range 450 {
		fmt.Fprintf(&lines, `{"scope_type":"company","content":"alpha%d beta%d gamma%d"}`+"\n", i, i, i)
	}
	if err := errors.Join(os.WriteFile(manifest, []byte("company: {slug: acme, name: Acme}\n"), 0o600), os.WriteFile(facts, []byte(lines.String()), 0o600)); err != nil {
		t.Fatal(err)
	}
	f.run(0, "org", "apply", "-f", manifest)
	f.run(0, "import", "-f", facts)
	return f
}

func (f *changingFacts) run(wantCode int, args ...string) string {
	f.t.Helper()
	code, out, errOut := runCLI(f.app, f.stdout, f.stderr, "", args...)
	if code != wantCode {
		f.t.Fatalf("punk %q: code %d, want %d\n%s%s", args, code, wantCode, out, errOut)
	}
	return out + errOut
}

func (f *changingFacts) store(content string) string {
	f.t.Helper()
	return regexp.MustCompile(`[0-9a-f-]{36}`).FindString(f.run(0, "store", content, "--scope", "company"))
}

// idOf returns the ID of the fact whose content is quoted, from a pulled copy.
func (f *changingFacts) idOf(quoted string) string {
	f.t.Helper()
	f.pull(0)
	for line := range strings.Lines(f.read()) {
		if strings.Contains(line, quoted) {
			return regexp.MustCompile(`[0-9a-f-]{36}`).FindString(line)
		}
	}
	f.t.Fatalf("no fact has the content %s", quoted)
	return ""
}

func (f *changingFacts) read() string {
	f.t.Helper()
	raw, err := os.ReadFile(f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw)
}

func (f *changingFacts) pull(wantCode int, more ...string) string {
	f.t.Helper()
	return f.runChanging(wantCode, append([]string{"pull", "--file", f.path}, more...)...)
}

// runChanging calls beforePage, if it is set, during this command only.
func (f *changingFacts) runChanging(wantCode int, args ...string) string {
	f.t.Helper()
	server, page := f.app.HTTPClient.Transport, 0
	f.app.HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if f.beforePage != nil && r.Method == http.MethodGet && r.URL.Path == "/api/v1/facts" {
			page++
			f.beforePage(page)
			f.stdout.Reset() // what beforePage ran printed there too
		}
		return server.RoundTrip(r)
	})
	defer func() { f.app.HTTPClient.Transport, f.beforePage = server, nil }()
	return f.run(wantCode, args...)
}
