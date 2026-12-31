package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

const (
	someID  = "0190a5b0-0000-7000-8000-000000000001"
	otherID = "0190a5b0-0000-7000-8000-000000000002"
)

// request is one that punk made.
type request struct {
	method, host, uri, key string
	headers                domain.CallerContext // from the X-Punk-* headers
	body                   []byte
}

func (r request) String() string { return r.method + " " + r.uri }

// stubPunkd returns an App whose punkd answers with what answer returns, and
// the requests it gets.
func stubPunkd(t *testing.T, env map[string]string, answer func(request) (int, string)) (run func(stdin string, args ...string) (int, string, string), requests *[]request) {
	t.Helper()
	app, stdout, stderr := newTestApp(t, "", env)
	requests = new([]request)
	app.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		req := request{method: r.Method, host: r.URL.Host, uri: r.URL.RequestURI(), key: r.Header.Get("Authorization"), headers: api.ContextFromHeaders(r)}
		if r.Body != nil {
			var err error
			if req.body, err = io.ReadAll(r.Body); err != nil {
				return nil, err
			}
		}
		*requests = append(*requests, req)
		status, body := answer(req)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	return func(stdin string, args ...string) (int, string, string) {
		return runCLI(app, stdout, stderr, stdin, args...)
	}, requests
}

// always answers every request with body.
func always(body string) func(request) (int, string) {
	return func(request) (int, string) { return http.StatusOK, body }
}

// aFact decodes as a fact, and as an empty result of any other kind.
const aFact = `{"scope_type":"company"}`

// commands has a valid call of each command that talks to punkd.
var commands = map[string][]string{
	"doctor":         {"doctor"},
	"org apply":      {"org", "apply", "-f", "-"},
	"org show":       {"org", "show"},
	"keys create":    {"keys", "create", "k"},
	"keys list":      {"keys", "list"},
	"keys revoke":    {"keys", "revoke", "k"},
	"search":         {"search", "x"},
	"store":          {"store", "x"},
	"list":           {"list"},
	"attention":      {"attention"},
	"get":            {"get", someID},
	"archive":        {"archive", someID},
	"review list":    {"review", "list"},
	"review approve": {"review", "approve", someID},
	"review reject":  {"review", "reject", someID},
	"verify":         {"verify", someID},
	"export":         {"export"},
	"pull":           {"pull", "--file", "no-such-directory/facts.jsonl"},
	"import":         {"import", "-f", "-"},
	"reembed":        {"reembed"},
}

// stdinFor is what a command that reads a file gets.
func stdinFor(command string) string {
	switch command {
	case "org apply":
		return "company: {slug: globex, name: Globex}"
	case "import":
		return `{"scope_type":"company","content":"x"}`
	}
	return ""
}

// Where punkd is and which key to use can be given to each command, and win
// over the environment.
func TestConnectionFlagsWorkOnEveryCommand(t *testing.T) {
	env := map[string]string{"PUNK_URL": "http://from-env.test", "PUNK_API_KEY": "env-key", "PUNK_COMPANY": "acme"}
	for name, args := range commands {
		run, requests := stubPunkd(t, env, always(aFact))
		run(stdinFor(name), args...)
		if len(*requests) == 0 || (*requests)[0].host != "from-env.test" || (*requests)[0].key != "Bearer env-key" {
			t.Errorf("%s: sent %+v, want the URL and key of the environment", name, *requests)
		}

		run, requests = stubPunkd(t, env, always(aFact))
		run(stdinFor(name), append(slices.Clone(args), "--url", "http://from-flag.test/", "--api-key", "flag-key")...)
		if len(*requests) == 0 {
			t.Errorf("%s: sent nothing", name)
		}
		for _, r := range *requests {
			if r.host != "from-flag.test" || r.key != "Bearer flag-key" {
				t.Errorf("%s: sent %s to %s with key %q, want the flags' URL and key", name, r, r.host, r.key)
			}
		}
	}
}

// When punkd refuses or fails, a script must see it in the exit code, and a
// person must see why.
func TestEveryCommandReportsAServerError(t *testing.T) {
	for name, args := range commands {
		for _, extra := range [][]string{nil, {"--json"}} {
			if extra != nil && slices.Contains([]string{"doctor", "org show", "export", "pull"}, name) {
				continue // these have no --json
			}
			run, _ := stubPunkd(t, map[string]string{"PUNK_COMPANY": "globex"}, func(request) (int, string) {
				return http.StatusInternalServerError, `{"error":"the disk is full"}`
			})
			code, out, errOut := run(stdinFor(name), append(slices.Clone(args), extra...)...)
			told := errOut
			if name == "doctor" {
				told = out // it goes on to its other checks
			}
			if code != 1 || !strings.Contains(told, "the disk is full") || !strings.HasPrefix(errOut, "error: ") {
				t.Errorf("%s %v: code %d, %q, %q; want 1 and punkd's error", name, extra, code, out, errOut)
			}
		}
	}
}

func TestEveryCommandHasHelp(t *testing.T) {
	run, requests := stubPunkd(t, nil, always(aFact))
	for name, args := range commands {
		words := strings.Fields(name)
		if len(words) == 1 {
			args = args[:1]
		} else {
			args = args[:2]
		}
		for _, flag := range []string{"-h", "--help"} {
			if code, _, errOut := run("", append(slices.Clone(args), flag)...); code != 0 || !strings.Contains(errOut, "Usage of punk "+name+":") || strings.Contains(errOut, "error") {
				t.Errorf("%s %s: code %d, %q", name, flag, code, errOut)
			}
		}
	}
	for command, want := range map[string]string{"org": "punk org apply -f", "keys": "punk keys create <name>", "review": "punk review approve <fact-id>"} {
		for _, args := range [][]string{{command}, {command, "-h"}, {command, "--help"}, {command, "help"}} {
			if code, out, _ := run("", args...); code != 0 || !strings.Contains(out, want) {
				t.Errorf("%v: code %d, %q", args, code, out)
			}
		}
	}
	for _, args := range [][]string{nil, {"help"}, {"-h"}, {"--help"}} {
		if code, out, _ := run("", args...); code != 0 || !strings.Contains(out, "Usage:\n  punk <command> [flags]") {
			t.Errorf("%v: code %d, %q", args, code, out)
		}
	}
	if len(*requests) > 0 {
		t.Errorf("asking for help sent %v", *requests)
	}
}

// A call punk can't make sense of fails with what is wrong, before anything is sent.
func TestUsageMistakes(t *testing.T) {
	run, requests := stubPunkd(t, nil, always(aFact))
	mistake := func(want string, stdin string, args ...string) {
		t.Helper()
		if code, _, errOut := run(stdin, args...); code != 1 || !strings.Contains(errOut, "error: "+want) {
			t.Errorf("punk %q: code %d, %q; want 1 and %q", args, code, errOut, want)
		}
	}
	for name, args := range commands {
		mistake("flag provided but not defined: -nope", "", append(slices.Clone(args), "--nope")...)
		mistake("flag needs an argument: -company", "", append(slices.Clone(args), "--company")...)
		if name != "import" { // which needs a company first
			mistake("invalid PUNK_URL", stdinFor(name), append(slices.Clone(args), "--url", "ftp://punk.test")...)
		}
		if !slices.Contains([]string{"search", "store"}, name) { // whose words need no quotes
			want := "unexpected argument(s): extra"
			switch {
			case slices.Contains(args, someID):
				want = "fact UUID is required: punk " + name + " [flags] <fact-id>"
			case slices.Contains(args, "k"):
				want = "exactly one key name is required"
			}
			mistake(want, "", append(slices.Clone(args), "extra")...)
		}
	}
	for _, name := range []string{"get", "archive", "verify", "review approve", "review reject"} {
		args := commands[name]
		mistake("fact UUID is required: punk "+name+" [flags] <fact-id>", "", args[:len(args)-1]...)
		mistake("invalid fact UUID", "", append(slices.Clone(args[:len(args)-1]), "nope")...)
	}
	mistake("exactly one key name is required", "", "keys", "create")
	mistake("exactly one key name is required", "", "keys", "revoke")
	mistake("search query is required", "", "search", " ")
	mistake("fact content is required", "", "store", " ")
	mistake("invalid --supersedes UUID", "", "store", "x", "--supersedes", "nope")
	mistake("company slug is required", "", "org", "show")
	mistake("company slug is required", "", "export")
	mistake("company slug is required", "", "pull")
	mistake("-f <file> is required", "", "org", "apply")
	mistake("-f <file> is required", "", "import")
	mistake("read missing.yaml", "", "org", "apply", "-f", "missing.yaml")
	mistake("read missing.yaml", "", "import", "-f", "missing.yaml")
	mistake("company.slug is required", "units: []", "org", "apply", "-f", "-")
	mistake("invalid dedup_mode", stdinFor("import"), "import", "-f", "-", "--dedup", "maybe")
	mistake("fact #1: company slug is required", stdinFor("import"), "import", "-f", "-")
	mistake(`unknown org subcommand "nope"`, "", "org", "nope")
	mistake(`unknown keys subcommand "nope"`, "", "keys", "nope")
	mistake(`unknown review subcommand "nope"`, "", "review", "nope")
	mistake(`unknown --client "emacs"`, "", "init", "--client", "emacs")
	mistake("--name must not be empty", "", "init", "--name", " ")
	mistake("--command must not be empty", "", "init", "--command", " ")
	mistake("invalid PUNK_URL", "", "init", "--url", "punk.test")
	mistake("flag provided but not defined: -nope", "", "init", "--nope")

	if code, _, errOut := run("", "nope"); code != 2 || !strings.HasPrefix(errOut, "unknown command \"nope\"\n") || !strings.Contains(errOut, "Usage:") {
		t.Errorf("unknown command: code %d, %q", code, errOut)
	}
	if len(*requests) > 0 {
		t.Errorf("sent %v", *requests)
	}
}

// Each flag ends up in the request it is there for.
func TestFlagsReachPunkd(t *testing.T) {
	env := map[string]string{
		"PUNK_COMPANY": "acme", "PUNK_TEAM": "checkout", "PUNK_FUNCTION": "eng",
		"PUNK_USER": "alice", "PUNK_SESSION_ID": "s-1", "PUNK_AGENT": "claude",
	}
	const (
		fromEnv = `{"company":"acme","team":"checkout","function":"eng","user":"alice","session_id":"s-1","agent":"claude"}`
		commit  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	for _, tc := range []struct{ command, request, body string }{
		{"search two words", "POST /api/v1/facts/search", `{"context":` + fromEnv + `,"query":"two words","limit":10}`},
		{"search x --team-only --scopes team,,unit --tags a,b --limit 3 --min-similarity 0", "POST /api/v1/facts/search",
			`{"context":` + fromEnv + `,"query":"x","team_only":true,"scopes":["team","unit"],"tags":["a","b"],"limit":3,"min_similarity":0}`},
		{"search x --team web --unit sales --function design --user bob --session-id s-2 --agent cursor", "POST /api/v1/facts/search",
			`{"context":{"company":"acme","team":"web","unit":"sales","function":"design","user":"bob","session_id":"s-2","agent":"cursor"},"query":"x","limit":10}`},
		{"store two words", "POST /api/v1/facts", `{"context":` + fromEnv + `,"content":"two words"}`},
		{"store --scope unit --summary s --tags a,b --confidence 0.5 --scope-wide --ttl-hours 5 --dedup skip --supersedes " + someID +
			" --source github.com/acme/app:a@b.go@" + commit + " --source https://wiki.test/x --source http://wiki.test x", "POST /api/v1/facts",
			`{"context":` + fromEnv + `,"scope_type":"unit","content":"x","summary":"s","tags":["a","b"],"confidence":0.5,"scope_wide":true,"ttl_hours":5,"dedup_mode":"skip","supersedes_fact_id":"` + someID +
				`","sources":[{"repo":"github.com/acme/app","path":"a@b.go","commit":"` + commit + `"},{"url":"https://wiki.test/x"},{"url":"http://wiki.test"}]}`},
		{"store x --ttl-hours 0", "POST /api/v1/facts", `{"context":` + fromEnv + `,"content":"x","ttl_hours":0}`}, // for punkd to refuse
		{"store -- --not-a-flag x", "POST /api/v1/facts", `{"context":` + fromEnv + `,"content":"--not-a-flag x"}`},
		{"store a - b", "POST /api/v1/facts", `{"context":` + fromEnv + `,"content":"a - b"}`},
		{"store --scope-wide=false x --summary=a=b", "POST /api/v1/facts", `{"context":` + fromEnv + `,"content":"x","summary":"a=b"}`},
		{"list", "GET /api/v1/facts?company=acme&function=eng&limit=50&team=checkout", ""},
		{"list --scope unit --tag db --limit 3 --offset 6", "GET /api/v1/facts?company=acme&function=eng&limit=3&offset=6&scope_type=unit&tag=db&team=checkout", ""},
		{"attention", "GET /api/v1/facts/attention?company=acme&function=eng&limit=10&team=checkout", ""},
		{"attention --min-similarity 0", "GET /api/v1/facts/attention?company=acme&function=eng&limit=10&min_similarity=0&team=checkout", ""},
		{"attention --scope company --reason unused --limit 3", "GET /api/v1/facts/attention?company=acme&function=eng&limit=3&reason=unused&scope_type=company&team=checkout", ""},
		{"get " + someID, "GET /api/v1/facts/" + someID + "?company=acme", ""},
		{"archive " + someID, "POST /api/v1/facts/" + someID + "/archive?company=acme", ""},
		{"review list", "GET /api/v1/proposals?company=acme&limit=50", ""},
		{"review list --limit 3 --offset 6", "GET /api/v1/proposals?company=acme&limit=3&offset=6", ""},
		{"review approve " + someID, "POST /api/v1/proposals/" + someID + "/approve?company=acme", ""},
		{"review reject " + someID, "POST /api/v1/proposals/" + someID + "/reject?company=acme", ""},
		{"keys create k", "POST /api/v1/keys", `{"name":"k","role":"member","company":"acme","team":"checkout"}`},
		{"keys create k --role maintainer --team web", "POST /api/v1/keys", `{"name":"k","role":"maintainer","company":"acme","team":"web"}`},
		{"keys create k --role admin", "POST /api/v1/keys", `{"name":"k","role":"admin"}`},
		{"keys create k --role admin --company acme", "POST /api/v1/keys", `{"name":"k","role":"admin","company":"acme"}`}, // for punkd to refuse
		{"keys list", "GET /api/v1/keys", ""},
		{"keys revoke k", "POST /api/v1/keys/k/revoke", ""},
		{"org show", "GET /api/v1/companies/acme/org", ""},
		{"export --tag db", "GET /api/v1/facts?company=acme&function=eng&limit=200&tag=db&team=checkout", ""},
		{"export --scope company", "GET /api/v1/facts?company=acme&function=eng&limit=200&scope_type=company&team=checkout", ""},
		{"reembed", "POST /api/v1/reembed", `{"context":{"company":"acme"}}`},
		{"reembed --dry-run", "POST /api/v1/reembed", `{"context":{"company":"acme"},"dry_run":true}`},
	} {
		run, requests := stubPunkd(t, env, always(aFact))
		code, _, errOut := run("", strings.Fields(tc.command)...)
		if code != 0 || len(*requests) != 1 {
			t.Errorf("punk %s: code %d, %q, sent %v", tc.command, code, errOut, *requests)
			continue
		}
		if got := (*requests)[0]; got.String() != tc.request || !sameJSON(t, got.body, tc.body) {
			t.Errorf("punk %s\nsent %s %s\nwant %s %s", tc.command, got, got.body, tc.request, tc.body)
		}
	}
}

func sameJSON(t *testing.T, got []byte, want string) bool {
	t.Helper()
	if want == "" || len(got) == 0 {
		return string(got) == want
	}
	var g, w any
	if err := errors.Join(json.Unmarshal(got, &g), json.Unmarshal([]byte(want), &w)); err != nil {
		t.Fatalf("%v in %s or %s", err, got, want)
	}
	return reflect.DeepEqual(g, w)
}

// A flag that moves the caller elsewhere drops the settings that only made
// sense where the caller was, or punkd would refuse the mix.
func TestOrgFlagsDropSettingsThatNoLongerFit(t *testing.T) {
	env := map[string]string{"PUNK_COMPANY": "acme", "PUNK_TEAM": "checkout", "PUNK_UNIT": "payments", "PUNK_FUNCTION": "eng", "PUNK_USER": "alice"}
	for flags, want := range map[string]domain.CallerContext{
		"":                          {CompanySlug: "acme", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "eng"},
		"--company globex":          {CompanySlug: "globex"},
		"--company acme":            {CompanySlug: "acme", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "eng"},
		"--company globex --team w": {CompanySlug: "globex", TeamSlug: "w"},
		"--team web":                {CompanySlug: "acme", TeamSlug: "web", FunctionSlug: "eng"},
		"--unit sales":              {CompanySlug: "acme", UnitSlug: "sales", FunctionSlug: "eng"},
		"--unit sales --team web":   {CompanySlug: "acme", TeamSlug: "web", UnitSlug: "sales", FunctionSlug: "eng"},
		"--function design":         {CompanySlug: "acme", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "design"},
	} {
		want.User = "alice"
		run, requests := stubPunkd(t, env, always(aFact))
		if code, _, errOut := run("", append([]string{"list"}, strings.Fields(flags)...)...); code != 0 {
			t.Fatalf("list %s: %s", flags, errOut)
		}
		if got := (*requests)[0].headers; got != want {
			t.Errorf("%q: asked as %+v, want %+v", flags, got, want)
		}
	}
}

// Without streams or an environment of its own, an App still runs.
func TestZeroApp(t *testing.T) {
	t.Setenv("PUNK_URL", "not a URL")
	for want, args := range [][]string{{"version"}, {"org", "apply", "-f", "-"}, {"nope"}} {
		if code := new(App).Run(context.Background(), args); code != want {
			t.Errorf("%v: code %d, want %d", args, code, want)
		}
	}
	if code := new(App).Run(context.Background(), []string{"list"}); code != 1 {
		t.Errorf("list: code %d, want 1 for the PUNK_URL of the environment", code)
	}
}

// pages answers list requests from a store of n facts.
func pages(n int, expires string) func(request) (int, string) {
	return func(r request) (int, string) {
		var limit, offset int
		for _, kv := range strings.Split(r.uri[strings.Index(r.uri, "?")+1:], "&") {
			_, _ = fmt.Sscanf(kv, "limit=%d", &limit)
			_, _ = fmt.Sscanf(kv, "offset=%d", &offset)
		}
		facts := []string{}
		for i := offset; i < min(n, offset+limit); i++ {
			facts = append(facts, fmt.Sprintf(`{"id":"00000000-0000-0000-0000-%012d","scope_type":"company","content":"fact %d"%s}`, i+1, i, expires))
		}
		return http.StatusOK, `{"facts":[` + strings.Join(facts, ",") + `]}`
	}
}
