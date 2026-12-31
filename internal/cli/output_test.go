package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

const (
	plainFact = `{"id":"` + someID + `","scope_type":"company","scope_slug":"acme","status":"active","content":"Pool size is 20"}`
	oldFact   = `{"id":"` + otherID + `","scope_type":"company","scope_slug":"acme","status":"active","content":"Pool size is 10","tags":["db"],"created_by":"bob"}`
	fullFact  = `{"id":"` + someID + `","scope_type":"company","scope_slug":"acme","status":"superseded","content":"Pool size is 20","tags":["db","limits"],
		"summary":"Pool","created_by":"alice","created_at":"2026-12-21T09:00:00Z","superseded_by":"` + otherID + `","supersedes_fact_id":"` + otherID + `",
		"sources":[{"url":"https://wiki.test/a"},{"url":"https://wiki.test/b"}]}`
)

// What each command prints for an answer of punkd's.
func TestCommandOutput(t *testing.T) {
	proposed := strings.Replace(plainFact, `"active"`, `"proposed"`, 1)
	for name, tc := range map[string]struct {
		command, answer, want string
	}{
		"search": {"search x", `{"results":[{"fact":` + plainFact + `,"similarity":0.5,"final_score":0.25},{"fact":` + oldFact + `,"similarity":0.4,"final_score":0.2}]}`,
			"1. [company:acme | score=0.250 sim=0.500] Pool size is 20\n   id=" + someID + "\n" +
				"2. [company:acme | score=0.200 sim=0.400] Pool size is 10\n   id=" + otherID + " tags=db\n   by=bob\n"},
		"search without a match": {"search x", `{}`, "No matching facts found.\n"},
		"list": {"list", `{"facts":[` + plainFact + `,` + oldFact + `]}`,
			"1. [company:acme] Pool size is 20\n   id=" + someID + "\n2. [company:acme] Pool size is 10\n   id=" + otherID + " tags=db\n   by=bob\n"},
		"list without a fact": {"list", `{}`, "No active facts found.\n"},
		"attention": {"attention", `{"uses_recorded_since":"2026-12-30T09:00:00Z","groups":[
			{"reason":"unverified","total":3,"facts":[{"fact":` + plainFact + `,"last_used":"2026-12-29"},{"fact":` + oldFact + `}]},
			{"reason":"unused","total":1,"facts":[{"fact":` + oldFact + `}]},
			{"reason":"expiring","total":0,"facts":[]}]}`,
			"Used but never verified: 3, showing 2\n" +
				"Searches return these. Check each one, then run punk verify <fact-id> --confirm, or replace or archive it.\n" +
				"1. [company:acme] Pool size is 20\n   id=" + someID + " used=2026-12-29\n2. [company:acme] Pool size is 10\n   id=" + otherID + " tags=db\n   by=bob\n" +
				"\nUnused for 90 days: 1\nArchive what nobody needs. To keep a fact, check it and run punk verify <fact-id> --confirm.\n" +
				"1. [company:acme] Pool size is 10\n   id=" + otherID + " tags=db\n   by=bob\n" +
				"\nExpiring within 14 days: none\n"},
		"attention for near-duplicates": {"attention --reason duplicate", `{"groups":[{"reason":"duplicate","total":1,"facts":[{"fact":` + plainFact + `,"similar_to":` + oldFact + `,"similarity":0.95}]}]}`,
			"Near-duplicates of older facts: 1\nArchive one of the two, or store a merged fact with --supersedes <fact-id> and archive the other. To keep both, verify both.\n" +
				"1. [company:acme] Pool size is 20\n   id=" + someID + "\n   0.950 similar to: Pool size is 10\n   id=" + otherID + " tags=db\n   by=bob\n"},
		"attention too early to tell": {"attention --reason unused", `{"uses_recorded_since":"2999-01-01T09:00:00Z","groups":[{"reason":"unused","total":0,"facts":[]}]}`,
			"Unused for 90 days: none\n   punkd can't tell before 2999-04-01: it has recorded uses since 2999-01-01.\n"},
		"store": {"store x", `{"fact":` + plainFact + `}`, "Stored " + someID + " [company:acme]: Pool size is 20\n"},
		"store a replacement": {"store x", `{"fact":` + plainFact + `,"superseded_id":"` + otherID + `"}`,
			"Stored " + someID + " [company:acme]: Pool size is 20 (superseded " + otherID + ")\n"},
		"store a known fact": {"store x", `{"fact":` + plainFact + `,"deduplicated":true}`, "Deduplicated against " + someID + " [company:acme]: Pool size is 20\n"},
		"store a proposal": {"store x", `{"fact":` + proposed + `}`,
			"Proposed " + someID + " [company:acme]: Pool size is 20\nIt waits for a maintainer's review (punk review), and searches leave it out until then.\n"},
		"store a known proposal": {"store x", `{"fact":` + proposed + `,"deduplicated":true}`,
			"Not stored: nearly the same fact already waits for review: " + someID + " [company:acme]: Pool size is 20\n"},
		"get": {"get " + someID, plainFact, "[company:acme | active] Pool size is 20\n   id=" + someID + "\n"},
		"get with everything": {"get " + someID, fullFact,
			"[company:acme | superseded] Pool size is 20\n   id=" + someID + " tags=db,limits\n   created=2026-12-21 by=alice source=https://wiki.test/a (+1 more)\n" +
				"   summary: Pool\n   superseded by " + otherID + "\n   superseded " + otherID + "\n   source: https://wiki.test/a\n   source: https://wiki.test/b\n"},
		"get with a history": {"get " + someID, strings.TrimSuffix(plainFact, "}") + `,"history_omitted":3,"history":[
			{"id":"` + otherID + `","status":"superseded","content":"Pool size is 10","content_truncated":true,"created_at":"2026-12-20T09:00:00Z","created_by":"bob"},
			{"id":"` + someID + `","status":"active","content":"Pool size is 20","created_at":"2026-12-21T09:00:00Z"}]}`,
			"[company:acme | active] Pool size is 20\n   id=" + someID + "\n" +
				"\nHistory, oldest first (3 left out, before the first or between the last two):\n" +
				"- [superseded] Pool size is 10...\n   id=" + otherID + "\n   created=2026-12-20 by=bob\n" +
				"- [active] (this one) Pool size is 20\n   id=" + someID + "\n   created=2026-12-21\n"},
		"archive":             {"archive " + someID, `{"status":"archived"}`, "Archived fact " + someID + "\n"},
		"archive as JSON":     {"archive " + someID + " --json", `{"status":"archived"}`, "{\n  \"id\": \"" + someID + "\",\n  \"status\": \"archived\"\n}\n"},
		"no keys":             {"keys list", `{}`, "No keys.\n"},
		"revoke":              {"keys revoke k", `{"name":"k"}`, "Revoked key k\n"},
		"nothing to review":   {"review list", `{}`, "No facts wait for review.\n"},
		"nothing to re-embed": {"reembed --company acme", `{"model":"m","dimensions":8}`, "acme: re-embedded 0 fact(s) with m (8 dimensions)\n"},
		"org show": {"org show --company acme", `{"company":{"slug":"acme","name":"Acme"},"units":[{"slug":"payments","name":"Payments"},{"slug":"growth","name":"Growth"}],
			"teams":[{"slug":"checkout","name":"Checkout","unit_slug":"payments"}],"functions":[{"slug":"eng","name":"Engineering"}]}`,
			"Acme (acme)\nUnits (2):\n  - payments (Payments)\n      • team checkout (Checkout)\n  - growth (Growth)\nFunctions (1):\n  - eng (Engineering)\n"},
		"org show as YAML": {"org show --company acme --format YAML", `{"company":{"slug":"acme","name":"Acme"},"units":[{"slug":"payments","name":"Payments"}],
			"teams":[{"slug":"checkout","name":"Checkout","unit_slug":"payments"}]}`,
			"company:\n  slug: acme\n  name: Acme\nunits:\n  - slug: payments\n    name: Payments\n    teams:\n      - slug: checkout\n        name: Checkout\n"},
	} {
		run, _ := stubPunkd(t, nil, always(tc.answer))
		if code, out, errOut := run("", strings.Fields(tc.command)...); code != 0 || out != tc.want || errOut != "" {
			t.Errorf("%s: code %d, stderr %q, printed\n%s\nwant\n%s", name, code, errOut, out, tc.want)
		}
	}
}

// With --json, stdout is one JSON document that has what punkd answered.
func TestJSONOutput(t *testing.T) {
	for command, answer := range map[string]string{
		"search x":                 `{"results":[{"fact":` + plainFact + `}]}`,
		"store x":                  `{"fact":` + plainFact + `}`,
		"list":                     `{"facts":[` + plainFact + `]}`,
		"get " + someID:            plainFact,
		"review list":              `{"facts":[` + plainFact + `]}`,
		"review approve " + someID: plainFact,
		"keys list":                `{"keys":[{"name":"Pool size is 20"}]}`,
		"keys revoke k":            `{"name":"Pool size is 20"}`,
	} {
		run, _ := stubPunkd(t, nil, always(answer))
		code, out, errOut := run("", append(strings.Fields(command), "--json")...)
		if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, "Pool size is 20") {
			t.Errorf("%s --json: code %d, %q, printed %s", command, code, errOut, out)
		}
	}
}

func TestOrgApplyDryRunCountsWithoutSending(t *testing.T) {
	const manifest = `
company: {slug: acme, name: Acme}
units:
  - {slug: payments, name: P, teams: [{slug: checkout, name: C}, {slug: refunds, name: R}]}
  - {slug: growth, name: G}
teams: [{slug: web, name: W, unit_slug: growth}]
functions: [{slug: eng, name: E}]
`
	run, requests := stubPunkd(t, nil, always(aFact))
	if code, out, errOut := run(manifest, "org", "apply", "-f", "-", "--dry-run"); code != 0 || out != "Valid manifest (dry-run): company=acme units=2 teams=3 functions=1\n" {
		t.Errorf("code %d, %q, %q", code, out, errOut)
	}
	var summary struct {
		Company                 string
		Units, Teams, Functions int
	}
	code, out, errOut := run(manifest, "org", "apply", "-f", "-", "--dry-run", "--json")
	if err := json.Unmarshal([]byte(out), &summary); err != nil || code != 0 || summary.Company != "acme" || summary.Units != 2 || summary.Teams != 3 || summary.Functions != 1 {
		t.Errorf("--json: code %d, %q, %q", code, out, errOut)
	}
	if len(*requests) > 0 {
		t.Fatalf("a dry run sent %v", *requests)
	}
	if code, out, errOut := run(manifest, "org", "apply", "-f", "-", "--json"); code != 0 || len(*requests) != 7 || json.Unmarshal([]byte(out), &summary) != nil || summary.Teams != 3 {
		t.Errorf("for real: code %d, %q, %q, sent %v", code, out, errOut, *requests)
	}
}

// The whole of what `punk init` writes: with every setting, and with none.
func TestInitOutput(t *testing.T) {
	everything := map[string]string{
		"PUNK_URL": "https://punk.test/", "PUNK_API_KEY": "tok", "PUNK_COMPANY": "acme", "PUNK_TEAM": "checkout", "PUNK_UNIT": "payments",
		"PUNK_FUNCTION": "eng", "PUNK_USER": "Alice O'Neil", "PUNK_SESSION_ID": "s-1", "PUNK_AGENT": "claude",
	}
	envJSON := func(key string) string {
		return `{"PUNK_URL":"https://punk.test","PUNK_API_KEY":"` + key + `","PUNK_COMPANY":"acme","PUNK_TEAM":"checkout","PUNK_UNIT":"payments","PUNK_FUNCTION":"eng","PUNK_USER":"Alice O'Neil","PUNK_SESSION_ID":"s-1","PUNK_AGENT":"claude"}`
	}
	headers := func(key string) string {
		return `{"mcpServers":{"punk-records":{"type":"http","url":"https://punk.test/mcp","headers":{"Authorization":"Bearer ` + key +
			`","X-Punk-Company":"acme","X-Punk-Team":"checkout","X-Punk-Unit":"payments","X-Punk-Function":"eng","X-Punk-User":"Alice O'Neil","X-Punk-Session-ID":"s-1","X-Punk-Agent":"claude"}}}}`
	}
	const (
		placeholder = "<set PUNK_API_KEY or pass --include-api-key>"
		localURL    = `{"PUNK_URL":"http://localhost:8080"}`
		claudeRest  = "  -e PUNK_COMPANY=acme \\\n  -e PUNK_TEAM=checkout \\\n  -e PUNK_UNIT=payments \\\n  -e PUNK_FUNCTION=eng \\\n" +
			"  -e 'PUNK_USER=Alice O'\\''Neil' \\\n  -e PUNK_SESSION_ID=s-1 \\\n  -e PUNK_AGENT=claude \\\n  -- punk-mcp\n"
		codexRest = "PUNK_COMPANY = \"acme\"\nPUNK_TEAM = \"checkout\"\nPUNK_UNIT = \"payments\"\nPUNK_FUNCTION = \"eng\"\nPUNK_USER = \"Alice O'Neil\"\nPUNK_SESSION_ID = \"s-1\"\nPUNK_AGENT = \"claude\"\n"
		codexTop  = "[mcp_servers.punk-records]\ncommand = \"punk-mcp\"\ntool_timeout_sec = 120\n\n[mcp_servers.punk-records.env]\n"
	)
	servers := func(env string) string {
		return `{"mcpServers":{"punk-records":{"command":"punk-mcp","env":` + env + `}}}`
	}
	vscode := func(env, inputs string) string {
		return `{"servers":{"punk-records":{"type":"stdio","command":"punk-mcp","env":` + env + `}}` + inputs + `}`
	}
	const prompt = `,"inputs":[{"id":"punkApiKey","type":"promptString","description":"Punk Records API key","password":true}]`

	for client, want := range map[string]struct{ masked, withKey, bare string }{
		"cursor":      {servers(envJSON(placeholder)), servers(envJSON("tok")), servers(localURL)},
		"json":        {servers(envJSON(placeholder)), servers(envJSON("tok")), servers(localURL)},
		"antigravity": {servers(envJSON(placeholder)), servers(envJSON("tok")), servers(localURL)},
		"vscode":      {vscode(envJSON("${input:punkApiKey}"), prompt), vscode(envJSON("tok"), ""), vscode(localURL, "")},
		"http":        {headers(placeholder), headers("tok"), `{"mcpServers":{"punk-records":{"type":"http","url":"http://localhost:8080/mcp"}}}`},
		"claude": {
			"claude mcp add punk-records \\\n  -e PUNK_URL=https://punk.test \\\n  -e \"PUNK_API_KEY=$PUNK_API_KEY\" \\\n" + claudeRest,
			"claude mcp add punk-records \\\n  -e PUNK_URL=https://punk.test \\\n  -e PUNK_API_KEY=tok \\\n" + claudeRest,
			"claude mcp add punk-records \\\n  -e PUNK_URL=http://localhost:8080 \\\n  -- punk-mcp\n",
		},
		"codex": {
			codexTop + "PUNK_URL = \"https://punk.test\"\nPUNK_API_KEY = \"" + placeholder + "\"\n" + codexRest,
			codexTop + "PUNK_URL = \"https://punk.test\"\nPUNK_API_KEY = \"tok\"\n" + codexRest,
			codexTop + "PUNK_URL = \"http://localhost:8080\"\n",
		},
	} {
		for _, tc := range []struct {
			name string
			env  map[string]string
			args []string
			want string
			warn bool
		}{
			{"without the key", everything, nil, want.masked, false},
			{"with the key", everything, []string{"--include-api-key"}, want.withKey, true},
			{"with nothing set", nil, nil, want.bare, false},
			{"with no key to include", nil, []string{"--include-api-key"}, want.bare, false},
		} {
			run, _ := stubPunkd(t, tc.env, always(aFact))
			code, out, errOut := run("", append([]string{"init", "--client", " " + strings.ToUpper(client)}, tc.args...)...)
			same := out == tc.want
			if strings.HasPrefix(tc.want, "{") {
				same = sameJSON(t, []byte(out), tc.want)
			}
			if code != 0 || !same || strings.Contains(errOut, "do not commit") != tc.warn {
				t.Errorf("%s %s: code %d, %q, printed\n%s\nwant\n%s", client, tc.name, code, errOut, out, tc.want)
			}
		}
	}
}

// The shell must read back exactly what was quoted for it.
func TestShellQuote(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	words := []string{"", "a b", "$HOME", "`id`", `a\b`, "it's", "*", "~", "naïve"}
	for c := '!'; c <= '~'; c++ {
		words = append(words, string(c), "x"+string(c))
	}
	script := `printf '%s\n'`
	for _, w := range words {
		script += " " + shellQuote(w)
	}
	out, err := exec.Command(sh, "-c", script).Output()
	if want := strings.Join(words, "\n") + "\n"; err != nil || string(out) != want {
		t.Errorf("sh read %q, %v; want %q", out, err, want)
	}
	if got := shellQuote("PUNK_URL=http://a-b.test:80/x"); strings.Contains(got, "'") {
		t.Errorf("needless quotes: %s", got)
	}
}

func TestTOMLKey(t *testing.T) {
	for key, want := range map[string]string{"aZ09_-": "aZ09_-", "a.b": `"a.b"`, "a b": `"a b"`, `a"b`: `"a\"b"`, "é": `"é"`} {
		if got := formatTOMLKey(key); got != want {
			t.Errorf("formatTOMLKey(%q) = %s, want %s", key, got, want)
		}
	}
}

// Each problem doctor can find is reported with what to do about it, and the
// checks that still make sense go on.
func TestDoctorFindings(t *testing.T) {
	const (
		org      = `{"company":{"slug":"acme"},"units":[{"slug":"payments"},{"slug":"growth"}],"teams":[{"slug":"web","unit_slug":"growth"},{"slug":"checkout","unit_slug":"payments"}],"functions":[{"slug":"eng"}]}`
		keyHint  = "       hint: Set PUNK_API_KEY (or --api-key) to punkd's PUNK_API_KEY, or to a key from `punk keys create`\n"
		searches = "[OK]   search         embedding provider answers\n"
		found    = "[OK]   org            company=acme (2 units, 2 teams, 1 functions)\n"
	)
	refused := func(path string) func(string) (int, string) {
		return func(got string) (int, string) {
			if strings.HasPrefix(got, path) {
				return http.StatusUnauthorized, `{"error":"unknown key"}`
			}
			return 0, ""
		}
	}
	for name, tc := range map[string]struct {
		flags  string
		answer func(path string) (int, string)
		code   int
		want   string // after the lines for healthz, readyz and version
	}{
		"all is well": {flags: "--company acme --team checkout --unit payments --function eng", want: found +
			"[OK]   team           checkout (unit=payments)\n[OK]   unit           payments\n[OK]   function       eng\n" + searches},
		"a company alone": {flags: "--company acme", want: found + searches},
		"unknown names": {flags: "--company acme --team a --unit b --function c", code: 1, want: found +
			"[FAIL] team           team \"a\" not found in company \"acme\"\n       hint: Add the team via `punk org apply` or update PUNK_TEAM\n" +
			"[FAIL] unit           unit \"b\" not found in company \"acme\"\n       hint: Update PUNK_UNIT or omit it (team implies unit)\n" +
			"[FAIL] function       function \"c\" not found in company \"acme\"\n       hint: Add the function via `punk org apply` or update PUNK_FUNCTION\n" + searches},
		"another unit's team": {flags: "--company acme --team checkout --unit growth", code: 1, want: found + "[OK]   team           checkout (unit=payments)\n" +
			"[FAIL] unit           unit \"growth\" disagrees with team \"checkout\" (unit \"payments\")\n       hint: Unset PUNK_UNIT; it is derived automatically from PUNK_TEAM\n" + searches},
		"a wrong key": {flags: "--company acme", answer: refused("/api/v1/companies/acme/org"), code: 1, want: "[FAIL] org            unauthorized: unknown key\n" + keyHint},
		"no company": {want: "[OK]   auth           authenticated (2 company(ies): acme, globex)\n" +
			"[WARN] context        PUNK_COMPANY is not set; skipping org context and search checks\n"},
		"an empty punkd": {answer: func(path string) (int, string) { return http.StatusOK, `{"status":"ok"}` },
			want: "[OK]   auth           authenticated (no companies seeded yet)\n[WARN] context        PUNK_COMPANY is not set; skipping org context and search checks\n"},
		"no company and a wrong key": {answer: refused("/api/v1/companies"), code: 1,
			want: "[FAIL] auth           unauthorized: unknown key\n" + keyHint + "[WARN] context        PUNK_COMPANY is not set; skipping org context and search checks\n"},
	} {
		run, _ := stubPunkd(t, nil, func(r request) (int, string) {
			if tc.answer != nil {
				if status, body := tc.answer(r.uri); status != 0 {
					return status, body
				}
			}
			switch r.uri {
			case "/api/v1/companies":
				return http.StatusOK, `{"companies":[{"slug":"acme"},{"slug":"globex"}]}`
			case "/api/v1/companies/acme/org":
				return http.StatusOK, org
			}
			return http.StatusOK, `{"status":"ok"}`
		})
		code, out, errOut := run("", append([]string{"doctor"}, strings.Fields(tc.flags)...)...)
		lines := strings.SplitAfterN(out, "\n", 4)
		if code != tc.code || len(lines) != 4 || lines[3] != tc.want || (code != 0) != strings.Contains(errOut, "one or more doctor checks failed") {
			t.Errorf("%s: code %d, %q, printed\n%s\nwant after three lines\n%s", name, code, errOut, out, tc.want)
		}
		if lines[0] != "[OK]   healthz        http://localhost:8080/healthz reachable\n" || lines[1] != "[OK]   readyz         storage backend ready\n" {
			t.Errorf("%s: began with %q", name, lines[:2])
		}
	}

	run, _ := stubPunkd(t, nil, func(r request) (int, string) {
		if r.uri == "/readyz" {
			return http.StatusServiceUnavailable, `{"error":"unavailable"}`
		}
		return http.StatusOK, `{"status":"ok"}`
	})
	if code, out, _ := run("", "doctor"); code != 1 || !strings.Contains(out, "[FAIL] readyz") || !strings.Contains(out, "hint: Check punkd logs and DATABASE_URL connectivity\n") {
		t.Errorf("storage down: code %d, %s", code, out)
	}
}

func TestExportFollowsEveryPage(t *testing.T) {
	// Each page starts with the last fact of the one before, and more than one
	// page is read twice, to see that nothing changed.
	for n, wantRequests := range map[int]int{0: 1, 199: 1, 200: 4, 401: 6} {
		run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, pages(n, ""))
		code, out, errOut := run("", "export", "--scope", "company")
		if got := strings.Count(out, "\n"); code != 0 || got != n || len(*requests) != wantRequests {
			t.Errorf("%d facts: code %d, %q, exported %d in %d requests", n, code, errOut, got, len(*requests))
		}
		if n > 0 && !strings.HasSuffix(out, fmt.Sprintf("\"content\":\"fact %d\"}\n", n-1)) {
			t.Errorf("%d facts: ends with %q", n, out[len(out)-80:])
		}
	}
}

func TestExportAllScopesCoversTheOrg(t *testing.T) {
	run, requests := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme", "PUNK_TEAM": "elsewhere"}, func(r request) (int, string) {
		if strings.HasSuffix(r.uri, "/org") {
			return http.StatusOK, `{"company":{"slug":"acme"},"units":[{"slug":"payments"}],"teams":[{"slug":"checkout"}],"functions":[{"slug":"eng"}]}`
		}
		return http.StatusOK, `{"facts":[` + plainFact + `]}`
	})
	code, out, errOut := run("", "export", "--all-scopes", "--tag", "db")
	if code != 0 || strings.Count(out, "\n") != 4 {
		t.Errorf("code %d, %q, %s", code, errOut, out)
	}
	want := `[GET /api/v1/companies/acme/org GET /api/v1/facts?company=acme&limit=200&scope_type=company&tag=db` +
		` GET /api/v1/facts?company=acme&limit=200&scope_type=unit&tag=db&unit=payments GET /api/v1/facts?company=acme&limit=200&scope_type=team&tag=db&team=checkout` +
		` GET /api/v1/facts?company=acme&function=eng&limit=200&scope_type=function&tag=db]`
	if got := fmt.Sprint(*requests); got != want {
		t.Errorf("sent %s\nwant %s", got, want)
	}
}

// A failed export must not cost the user the export they already have, nor
// leave its half-written file about.
func TestFailedExportLeavesTheFileAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "facts.jsonl")
	if err := os.WriteFile(path, []byte("earlier"), 0o600); err != nil {
		t.Fatal(err)
	}
	fail := true
	run, _ := stubPunkd(t, map[string]string{"PUNK_COMPANY": "acme"}, func(r request) (int, string) {
		if fail && strings.Contains(r.uri, "offset=199") {
			return http.StatusInternalServerError, `{"error":"gone"}`
		}
		return pages(201, "")(r)
	})
	check := func(want string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || !strings.HasPrefix(string(got), want) {
			t.Errorf("the file holds %.40q, %v; want %q", got, err, want)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Errorf("the directory holds %v, %v; want the export alone", files, err)
		}
	}
	if code, out, errOut := run("", "export", "--output", path); code != 1 || out != "" || !strings.Contains(errOut, "gone") {
		t.Errorf("code %d, %q, %q", code, out, errOut)
	}
	check("earlier")
	fail = false
	if code, out, errOut := run("", "export", "--output", path); code != 0 || out != "Exported 201 fact(s) to "+path+"\n" {
		t.Errorf("code %d, %q, %q", code, out, errOut)
	}
	check(`{"company":"acme"`)
	if code, _, errOut := run("", "export", "--output", filepath.Join(dir, "missing", "x")); code != 1 || !strings.Contains(errOut, "missing") {
		t.Errorf("into a missing directory: code %d, %q", code, errOut)
	}
}

func TestTTLHoursLeft(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	if got := ttlHoursLeft(nil, now); got != nil {
		t.Errorf("no expiry: %d", *got)
	}
	for left, want := range map[time.Duration]int{
		-time.Hour: 0, 0: 0, // expired, so no TTL
		1: 1, time.Hour: 1, time.Hour + 1: 2, 48 * time.Hour: 48,
		(domain.MaxTTLHours + 5) * time.Hour: domain.MaxTTLHours, // the clocks differ
	} {
		at := now.Add(left)
		got := ttlHoursLeft(&at, now)
		if (got == nil) != (want == 0) || (got != nil && *got != want) {
			t.Errorf("%v left: got %v, want %d", left, got, want)
		}
	}
}

// The parts of the near-duplicates are put together, and limited as one.
func TestAttentionInParts(t *testing.T) {
	item := func(id, similarity string) string {
		return `{"fact":{"id":"` + id + `","scope_type":"company"},"similar_to":` + oldFact + `,"similarity":` + similarity + `}`
	}
	run, requests := stubPunkd(t, nil, func(r request) (int, string) {
		if !strings.Contains(r.uri, "after=") {
			return http.StatusOK, `{"groups":[{"reason":"unused","total":0,"facts":[]},{"reason":"duplicate","total":3,"facts":[` + item(someID, "0.97") + `,` + item(someID, "0.91") + `],"next":"p&2"}]}`
		}
		return http.StatusOK, `{"groups":[{"reason":"duplicate","total":1,"facts":[` + item(otherID, "0.95") + `]}]}`
	})
	code, out, errOut := run("", "attention", "--limit", "2", "--json")
	var res domain.AttentionResult
	if err := json.Unmarshal([]byte(out), &res); code != 0 || err != nil || len(res.Groups) != 2 {
		t.Fatalf("code %d, %v: %s%s", code, err, out, errOut)
	}
	g := res.Groups[1]
	if g.Total != 4 || g.Next != "" || len(g.Facts) != 2 || g.Facts[0].Similarity != 0.97 || g.Facts[1].Similarity != 0.95 {
		t.Errorf("got %+v, want 0.97 and 0.95 of 4", g)
	}
	if uri := (*requests)[1].uri; len(*requests) != 2 || !strings.Contains(uri, "after=p%262") || !strings.Contains(uri, "reason=duplicate") || !strings.Contains(uri, "limit=2") {
		t.Errorf("requests: %+v", *requests)
	}

	// An answer that leads nowhere must not repeat forever.
	run, _ = stubPunkd(t, nil, always(`{"groups":[{"reason":"duplicate","total":0,"facts":[],"next":"x"}]}`))
	if code, _, errOut := run("", "attention"); code != 1 || !strings.Contains(errOut, "unexpected answer from punkd") {
		t.Errorf("the same part again: code %d, %s", code, errOut)
	}
}
