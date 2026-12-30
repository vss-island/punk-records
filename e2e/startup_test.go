//go:build e2e

package e2e

import (
	"context"
	"errors"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
)

// runBinary runs a binary to its end and returns its exit code and output.
func runBinary(t *testing.T, bin string, env []string, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	var out, errOut strings.Builder
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = append(cleanEnv(), env...), strings.NewReader(stdin), &out, &errOut
	err := cmd.Run()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) || ctx.Err() != nil {
		t.Fatalf("%s %v: %v, %v\n%s", bin, args, err, ctx.Err(), errOut.String())
	}
	return cmd.ProcessState.ExitCode(), out.String(), errOut.String()
}

func TestVersionFlag(t *testing.T) {
	for name, tc := range map[string]struct{ bin, arg string }{
		"punkd": {punkdBin, "--version"}, "punk-mcp": {punkMCPBin, "--version"}, "punk": {punkBin, "version"},
	} {
		if code, out, errOut := runBinary(t, tc.bin, nil, "", tc.arg); code != 0 || !strings.HasPrefix(out, name+" ") || strings.Count(out, "\n") != 1 {
			t.Errorf("%s %s: code %d, %q, %q", name, tc.arg, code, out, errOut)
		}
	}
}

// A punkd that can't work as configured exits, and its log says which setting
// is wrong, without the secrets in it.
func TestPunkdRefusesToStart(t *testing.T) {
	const secret = "hunter2"
	busy := strings.TrimPrefix(startPunkd(t, []string{"PUNK_STORAGE=memory"}), "http://")
	for name, tc := range map[string]struct {
		env  []string
		want string
	}{
		"unknown storage":            {[]string{"PUNK_STORAGE=sqlite"}, "sqlite"},
		"no database":                {[]string{"PUNK_STORAGE=postgres"}, "DATABASE_URL"},
		"an unreachable database":    {[]string{"PUNK_STORAGE=postgres", "DATABASE_URL=postgres://punk:" + secret + "@127.0.0.1:1/x?connect_timeout=2"}, "failed to initialize postgres store"},
		"no RESP server":             {[]string{"PUNK_STORAGE=resp"}, "RESP_URL"},
		"an unreachable RESP server": {[]string{"RESP_URL=redis://:" + secret + "@127.0.0.1:1"}, "failed to initialize resp store"},
		"a bad RESP address":         {[]string{"RESP_URL=http://:" + secret + "@127.0.0.1:1"}, "invalid RESP_URL"},
		"unknown provider":           {[]string{"PUNK_STORAGE=memory", "EMBEDDING_PROVIDER=nope"}, "nope"},
		"a provider without key":     {[]string{"PUNK_STORAGE=memory", "EMBEDDING_PROVIDER=openai"}, "OPENAI_API_KEY"},
		"a bad address":              {[]string{"PUNK_STORAGE=memory", "PUNK_ADDR=127.0.0.1:99999"}, "PUNK_ADDR"},
		"an address in use":          {[]string{"PUNK_STORAGE=memory", "PUNK_ADDR=" + busy}, "address already in use"},
	} {
		env := append([]string{"PUNK_ADDR=127.0.0.1:0", "PUNK_API_KEY=" + secret, "EMBEDDING_PROVIDER=localhash"}, tc.env...)
		code, _, logs := runBinary(t, punkdBin, env, "")
		if code != 1 || !strings.Contains(logs, `"level":"ERROR"`) || !strings.Contains(logs, tc.want) || strings.Contains(logs, secret) {
			t.Errorf("%s: code %d, want 1 and an error about %s without the secret:\n%s", name, code, tc.want, logs)
		}
	}
}

// Facts and keys outlive punkd, and a restart that forgets PUNK_API_KEY doesn't
// open them up to everyone.
func TestStoresSurviveARestart(t *testing.T) {
	stores := persistentStores()
	if len(stores) == 0 {
		t.Skip("TEST_DATABASE_URL and TEST_RESP_URL not set")
	}
	for name, storage := range stores {
		t.Run(name, func(t *testing.T) { testRestart(t, storage) })
	}
}

func testRestart(t *testing.T, storage []string) {
	ctx := t.Context()
	company := "restart-" + uuid.NewString()
	caller := domain.CallerContext{CompanySlug: company, TeamSlug: "checkout"}
	var stored *domain.StoreFactResult
	var secret string

	t.Run("before", func(t *testing.T) { // whose cleanup stops punkd
		admin := api.NewClient(startPunkd(t, storage), apiKey, nil)
		seed(t, ctx, admin, company)
		key, err := admin.CreateKey(ctx, domain.CreateKeyInput{Name: company, Role: "member", CompanySlug: company, TeamSlug: "checkout"})
		if err != nil {
			t.Fatal(err)
		}
		secret = key.Secret
		if stored, err = admin.StoreFact(ctx, domain.StoreFactInput{Context: caller, Content: "Pool size is 20"}); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.SearchFacts(ctx, domain.SearchFactsInput{Context: caller, Query: "Pool size is 20"}); err != nil {
			t.Fatal(err)
		}
	})
	if t.Failed() {
		return
	}
	code, _, logs := runBinary(t, punkdBin, append(storage, "PUNK_ADDR=127.0.0.1:0", "EMBEDDING_PROVIDER=localhash"), "")
	if code != 1 || !strings.Contains(logs, "refusing to start without authentication") {
		t.Errorf("without PUNK_API_KEY: code %d\n%s", code, logs)
	}

	baseURL := startPunkd(t, storage)
	member := api.NewClient(baseURL, secret, nil)
	att, err := member.Attention(ctx, domain.AttentionInput{Context: caller, Reason: domain.AttentionUnverified})
	if err != nil || len(att.Groups) != 1 || att.Groups[0].Total != 1 || att.Groups[0].Facts[0].Fact.ID != stored.Fact.ID {
		t.Errorf("after a restart: %+v, %v need attention; want the fact that was searched for before", att, err)
	}
	found, err := member.SearchFacts(ctx, domain.SearchFactsInput{Context: caller, Query: "Pool size is 20"})
	if err != nil || len(found) != 1 || found[0].Fact.ID != stored.Fact.ID {
		t.Errorf("after a restart: found %+v, %v; want the fact stored before", found, err)
	}
	if _, err := api.NewClient(baseURL, apiKey, nil).RevokeKey(ctx, company); err != nil {
		t.Fatal(err)
	}
	if _, err := member.ListKeys(ctx); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("a revoked key: got %v, want ErrUnauthorized", err)
	}
}

// The punk binary as an operator uses it: seed an org from a file, store,
// export to a file, and import that elsewhere.
func TestPunkCommandLine(t *testing.T) {
	baseURL := startPunkd(t, []string{"PUNK_STORAGE=memory"})
	env := []string{"PUNK_URL=" + baseURL, "PUNK_API_KEY=" + apiKey, "PUNK_COMPANY=acme", "PUNK_TEAM=checkout"}
	punk := func(want int, stdin string, args ...string) string {
		t.Helper()
		code, out, errOut := runBinary(t, punkBin, env, stdin, args...)
		if code != want {
			t.Fatalf("punk %v: code %d, want %d\n%s%s", args, code, want, out, errOut)
		}
		return out + errOut
	}
	const manifest = "company: {slug: acme}\nunits: [{slug: payments, teams: [{slug: checkout}]}]\n"
	if out := punk(1, "", "doctor"); !strings.Contains(out, "[FAIL] org") {
		t.Errorf("doctor before there is an org: %s", out)
	}
	punk(0, manifest, "org", "apply", "-f", "-")
	punk(0, "", "doctor")
	punk(0, "", "store", "Pool size is 20", "--tags", "db")
	file := filepath.Join(t.TempDir(), "facts.jsonl")
	punk(0, "", "export", "--output", file)
	if out := punk(0, "", "import", "-f", file); !strings.Contains(out, "0 stored, 1 deduplicated") {
		t.Errorf("import: %s", out)
	}
	if out := punk(0, "", "search", "Pool size is 20"); !strings.Contains(out, "] Pool size is 20\n") {
		t.Errorf("search: %s", out)
	}
	if out := punk(0, "", "attention"); !strings.Contains(out, "Unused for 90 days: none\n   punkd can't tell before ") {
		t.Errorf("attention: %s", out)
	}
	env[1] = "PUNK_API_KEY=wrong"
	if out := punk(1, "", "list"); !strings.Contains(out, "unauthorized") {
		t.Errorf("a wrong key: %s", out)
	}
	punk(2, "", "nope")

	resp, err := http.Get(baseURL + "/api/v1/facts?company=acme&team=checkout")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a key: got %d, want 401", resp.StatusCode)
	}
}
