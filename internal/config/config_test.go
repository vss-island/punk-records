package config

import (
	"strconv"
	"strings"
	"testing"

	"github.com/vss96/punk-records/internal/domain"
	"github.com/vss96/punk-records/internal/embedder"
	"pgregory.net/rapid"
)

func envFromMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// Every setting reaches the embedder that uses it.
func TestEmbedderSettings(t *testing.T) {
	env := map[string]string{
		"EMBEDDING_MODEL": " custom ", "EMBEDDING_DIMENSIONS": "512",
		"OPENAI_API_KEY": " sk-test ", "OPENAI_BASE_URL": "https://openai.test",
		"GEMINI_API_KEY": " gm-test ", "GEMINI_BASE_URL": "https://gemini.test",
		"OLLAMA_URL": "http://ollama.test:11434", "OLLAMA_TASK_PROMPTS": "false",
	}
	want := embedder.Config{
		Model: "custom", Dimensions: 512,
		OpenAIAPIKey: "sk-test", OpenAIBaseURL: "https://openai.test",
		GeminiAPIKey: "gm-test", GeminiBaseURL: "https://gemini.test",
		OllamaURL: "http://ollama.test:11434",
	}
	for _, provider := range []string{"localhash", "openai", "gemini", "ollama"} {
		env["EMBEDDING_PROVIDER"] = provider
		cfg, err := ParseServerConfig(envFromMap(env))
		if err != nil {
			t.Errorf("%s: %v", provider, err)
			continue
		}
		want.Provider = provider
		want.DisableOllamaTaskPrompts = provider == "ollama" // read only for ollama
		if got := cfg.Embedder(); got != want {
			t.Errorf("%s: got %+v\nwant %+v", provider, got, want)
		}
	}
	cfg, err := ParseServerConfig(envFromMap(nil))
	if err != nil {
		t.Fatal(err)
	}
	if e := cfg.Embedder(); e.Provider != "localhash" || e.OpenAIBaseURL != "https://api.openai.com" ||
		e.GeminiBaseURL != "https://generativelanguage.googleapis.com" || e.OllamaURL != "http://localhost:11434" || e.DisableOllamaTaskPrompts {
		t.Errorf("defaults: got %+v", e)
	}
}

func TestDefaultContextFromEnvironment(t *testing.T) {
	env := envFromMap(map[string]string{
		"PUNK_COMPANY": " acme ", "PUNK_TEAM": " checkout ", "PUNK_UNIT": " payments ", "PUNK_FUNCTION": " engineering ",
		"PUNK_USER": " alice ", "PUNK_SESSION_ID": " s-1 ", "PUNK_AGENT": " claude ",
	})
	want := domain.CallerContext{
		CompanySlug: "acme", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "engineering",
		User: "alice", SessionID: "s-1", Agent: "claude",
	}
	if cfg, err := ParseServerConfig(env); err != nil || cfg.DefaultContext != want {
		t.Errorf("punkd: got %+v, %v; want %+v", cfg.DefaultContext, err, want)
	}
	if cfg, err := ParseMCPClientConfig(env); err != nil || cfg.DefaultContext != want {
		t.Errorf("punk-mcp: got %+v, %v; want %+v", cfg.DefaultContext, err, want)
	}
}

func TestPortLimits(t *testing.T) {
	for port, valid := range map[string]bool{"0": true, "65535": true, "65536": false} {
		if _, err := ParseServerConfig(envFromMap(map[string]string{"PUNK_ADDR": "127.0.0.1:" + port})); (err == nil) != valid {
			t.Errorf("PUNK_ADDR with port %s: got %v, want valid = %v", port, err, valid)
		}
	}
	for port, valid := range map[string]bool{"0": false, "1": true, "65535": true, "65536": false} {
		if _, err := ParseMCPClientConfig(envFromMap(map[string]string{"PUNK_URL": "http://punk.test:" + port})); (err == nil) != valid {
			t.Errorf("PUNK_URL with port %s: got %v, want valid = %v", port, err, valid)
		}
	}
}

func TestParseServerConfigDefaultsAndValidOverrides(t *testing.T) {
	cfg, err := ParseServerConfig(envFromMap(nil))
	if err != nil {
		t.Fatalf("empty env: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:8080" || cfg.StorageBackend != "memory" || cfg.EmbeddingProvider != "localhash" ||
		cfg.EmbeddingDimensions != 0 || cfg.ExactSearchMaxFacts != -1 || !cfg.OllamaTaskPrompts {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	pgCfg, err := ParseServerConfig(envFromMap(map[string]string{
		"DATABASE_URL": "postgres://localhost:5432/punk",
	}))
	if err != nil {
		t.Fatalf("postgres auto-select: %v", err)
	}
	if pgCfg.StorageBackend != "postgres" {
		t.Fatalf("StorageBackend = %q, want postgres", pgCfg.StorageBackend)
	}

	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"tortoise by its URL": {map[string]string{"TORTOISE_URL": "redis://localhost:8089"}, "tortoise"},
		"tortoise chosen":     {map[string]string{"TORTOISE_URL": "redis://localhost:8089", "DATABASE_URL": "postgres://x", "PUNK_STORAGE": "Tortoise"}, "tortoise"},
		"postgres chosen":     {map[string]string{"TORTOISE_URL": "redis://localhost:8089", "DATABASE_URL": "postgres://x", "PUNK_STORAGE": "postgres"}, "postgres"},
	} {
		if cfg, err := ParseServerConfig(envFromMap(tc.env)); err != nil || cfg.StorageBackend != tc.want || cfg.TortoiseURL != "redis://localhost:8089" {
			t.Errorf("%s: got %q at %q, %v; want %s", name, cfg.StorageBackend, cfg.TortoiseURL, err, tc.want)
		}
	}

	for raw, want := range map[string]bool{"false": false, " 0 ": false, "TRUE": true, "1": true} {
		cfg, err := ParseServerConfig(envFromMap(map[string]string{"EMBEDDING_PROVIDER": "ollama", "OLLAMA_TASK_PROMPTS": raw}))
		if err != nil || cfg.OllamaTaskPrompts != want {
			t.Fatalf("OLLAMA_TASK_PROMPTS=%q: got %v, %v; want %v", raw, cfg.OllamaTaskPrompts, err, want)
		}
	}

	// An unvalidated URL for an inactive provider must not block startup.
	fullCfg, err := ParseServerConfig(envFromMap(map[string]string{
		"PUNK_ADDR":                   "127.0.0.1:0",
		"PUNK_STORAGE":                "memory",
		"EMBEDDING_PROVIDER":          "OpenAI",
		"OPENAI_API_KEY":              "sk-test",
		"OPENAI_BASE_URL":             "https://proxy.example.com",
		"OLLAMA_URL":                  "host.docker.internal:11434",
		"OLLAMA_TASK_PROMPTS":         "sometimes",
		"EMBEDDING_DIMENSIONS":        "1536",
		"PUNK_EXACT_SEARCH_MAX_FACTS": "0",
		"PUNK_COMPANY":                " acme ",
		"PUNK_TEAM":                   " checkout ",
	}))
	if err != nil {
		t.Fatalf("valid overrides: %v", err)
	}
	if fullCfg.ListenAddr != "127.0.0.1:0" || fullCfg.EmbeddingProvider != "openai" ||
		fullCfg.EmbeddingDimensions != 1536 || fullCfg.ExactSearchMaxFacts != 0 ||
		fullCfg.DefaultContext.CompanySlug != "acme" || fullCfg.DefaultContext.TeamSlug != "checkout" {
		t.Fatalf("unexpected parsed config: %+v", fullCfg)
	}
}

// Without an API key punkd must not listen on the network unless PUNK_ADDR
// asks for it, and then OpenWithoutAuth reports it so punkd can warn.
func TestListenAddrDependsOnAPIKey(t *testing.T) {
	cases := []struct {
		name, addr, apiKey string
		wantAddr           string
		wantOpen           bool
	}{
		{"no key defaults to loopback", "", "", "127.0.0.1:8080", false},
		{"blank key counts as no key", "", "  ", "127.0.0.1:8080", false},
		{"key defaults to all interfaces", "", "secret", ":8080", false},
		{"explicit wildcard without key", ":9000", "", ":9000", true},
		{"explicit IPv4 wildcard without key", "0.0.0.0:9000", "", "0.0.0.0:9000", true},
		{"explicit IPv6 wildcard without key", "[::]:9000", "", "[::]:9000", true},
		{"explicit hostname without key", "punk.internal:9000", "", "punk.internal:9000", true},
		{"explicit wildcard with key", ":9000", "secret", ":9000", false},
		{"explicit localhost without key", "localhost:9000", "", "localhost:9000", false},
		{"explicit loopback without key", "127.0.0.2:9000", "", "127.0.0.2:9000", false},
		{"explicit IPv6 loopback without key", "[::1]:9000", "", "[::1]:9000", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ParseServerConfig(envFromMap(map[string]string{"PUNK_ADDR": tc.addr, "PUNK_API_KEY": tc.apiKey}))
			if err != nil {
				t.Fatalf("ParseServerConfig: %v", err)
			}
			if cfg.ListenAddr != tc.wantAddr || cfg.OpenWithoutAuth() != tc.wantOpen {
				t.Fatalf("ListenAddr = %q, OpenWithoutAuth = %v; want %q, %v", cfg.ListenAddr, cfg.OpenWithoutAuth(), tc.wantAddr, tc.wantOpen)
			}
		})
	}
}

func TestParseServerConfigRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
	}{
		{"invalid addr missing port", map[string]string{"PUNK_ADDR": "8080"}},
		{"invalid addr non-numeric port", map[string]string{"PUNK_ADDR": ":abc"}},
		{"invalid addr port out of range", map[string]string{"PUNK_ADDR": ":99999"}},
		{"invalid addr negative port", map[string]string{"PUNK_ADDR": ":-1"}},
		{"postgres without DATABASE_URL", map[string]string{"PUNK_STORAGE": "postgres"}},
		{"tortoise without TORTOISE_URL", map[string]string{"PUNK_STORAGE": "tortoise"}},
		{"two databases and no choice", map[string]string{"DATABASE_URL": "postgres://x", "TORTOISE_URL": "redis://x"}},
		{"unknown storage backend", map[string]string{"PUNK_STORAGE": "sqlite"}},
		{"unknown embedding provider", map[string]string{"EMBEDDING_PROVIDER": "cohere"}},
		{"openai missing key", map[string]string{"EMBEDDING_PROVIDER": "openai"}},
		{"gemini missing key", map[string]string{"EMBEDDING_PROVIDER": "gemini"}},
		{"non-numeric dimensions", map[string]string{"EMBEDDING_DIMENSIONS": "abc"}},
		{"zero dimensions", map[string]string{"EMBEDDING_DIMENSIONS": "0"}},
		{"negative dimensions", map[string]string{"EMBEDDING_DIMENSIONS": "-5"}},
		{"over-max dimensions", map[string]string{"EMBEDDING_DIMENSIONS": strconv.Itoa(MaxEmbeddingDimensions + 1)}},
		{"negative exact search max facts", map[string]string{"PUNK_EXACT_SEARCH_MAX_FACTS": "-1"}},
		{"non-numeric exact search max facts", map[string]string{"PUNK_EXACT_SEARCH_MAX_FACTS": "many"}},
		{"openai url missing scheme", map[string]string{"EMBEDDING_PROVIDER": "openai", "OPENAI_API_KEY": "sk", "OPENAI_BASE_URL": "api.openai.com"}},
		{"openai url empty hostname", map[string]string{"EMBEDDING_PROVIDER": "openai", "OPENAI_API_KEY": "sk", "OPENAI_BASE_URL": "http://:8080"}},
		{"openai url with query", map[string]string{"EMBEDDING_PROVIDER": "openai", "OPENAI_API_KEY": "sk", "OPENAI_BASE_URL": "https://proxy.example.com?x=1"}},
		{"openai url with fragment", map[string]string{"EMBEDDING_PROVIDER": "openai", "OPENAI_API_KEY": "sk", "OPENAI_BASE_URL": "https://proxy.example.com#frag"}},
		{"gemini url ftp scheme", map[string]string{"EMBEDDING_PROVIDER": "gemini", "GEMINI_API_KEY": "gm", "GEMINI_BASE_URL": "ftp://example.com"}},
		{"ollama malformed url", map[string]string{"EMBEDDING_PROVIDER": "ollama", "OLLAMA_URL": "://bad"}},
		{"ollama task prompts not a bool", map[string]string{"EMBEDDING_PROVIDER": "ollama", "OLLAMA_TASK_PROMPTS": "sometimes"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseServerConfig(envFromMap(tc.env)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestParseServerConfigNumericProperties(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		dim := rapid.IntRange(1, MaxEmbeddingDimensions).Draw(rt, "valid dim")
		exactMax := rapid.IntRange(0, 100000).Draw(rt, "valid exact max")
		cfg, err := ParseServerConfig(envFromMap(map[string]string{
			"EMBEDDING_DIMENSIONS":        strconv.Itoa(dim),
			"PUNK_EXACT_SEARCH_MAX_FACTS": strconv.Itoa(exactMax),
		}))
		if err != nil || cfg.EmbeddingDimensions != dim || cfg.ExactSearchMaxFacts != exactMax {
			rt.Fatalf("valid dim=%d exactMax=%d: got %+v, %v", dim, exactMax, cfg, err)
		}

		badDim := rapid.OneOf(
			rapid.StringMatching(`[a-zA-Z!@#]{1,8}`),
			rapid.Just("0"),
			rapid.Just(strconv.Itoa(rapid.IntRange(-1000, 0).Draw(rt, "non-positive"))),
			rapid.Just(strconv.Itoa(rapid.IntRange(MaxEmbeddingDimensions+1, MaxEmbeddingDimensions+10000).Draw(rt, "too big"))),
		).Draw(rt, "invalid dim")
		if _, err := ParseServerConfig(envFromMap(map[string]string{
			"EMBEDDING_DIMENSIONS": badDim,
		})); err == nil {
			rt.Fatalf("expected error for EMBEDDING_DIMENSIONS=%q", badDim)
		}

		badExact := rapid.OneOf(
			rapid.StringMatching(`[a-zA-Z!@#]{1,8}`),
			rapid.Just(strconv.Itoa(rapid.IntRange(-1000, -1).Draw(rt, "negative exact"))),
		).Draw(rt, "invalid exact max")
		if _, err := ParseServerConfig(envFromMap(map[string]string{
			"PUNK_EXACT_SEARCH_MAX_FACTS": badExact,
		})); err == nil {
			rt.Fatalf("expected error for PUNK_EXACT_SEARCH_MAX_FACTS=%q", badExact)
		}
	})
}

func TestParseMCPClientConfig(t *testing.T) {
	cfg, err := ParseMCPClientConfig(envFromMap(nil))
	if err != nil {
		t.Fatalf("default MCP client config: %v", err)
	}
	if cfg.ServerURL != "http://localhost:8080" {
		t.Fatalf("ServerURL = %q, want http://localhost:8080", cfg.ServerURL)
	}

	cfg, err = ParseMCPClientConfig(envFromMap(map[string]string{
		"PUNK_URL":     "https://punk.internal:8443///",
		"PUNK_API_KEY": " tok ",
		"PUNK_USER":    " alice ",
	}))
	if err != nil {
		t.Fatalf("valid MCP client config: %v", err)
	}
	if cfg.ServerURL != "https://punk.internal:8443" || cfg.APIKey != "tok" || cfg.DefaultContext.User != "alice" {
		t.Fatalf("unexpected MCP config: %+v", cfg)
	}

	for _, bad := range []string{"localhost:8080", "ftp://localhost:8080", "://bad", "http://", "http://:8080", "http://localhost:99999", "http://localhost:8080?x=1", "http://localhost:8080#frag"} {
		if _, err := ParseMCPClientConfig(envFromMap(map[string]string{"PUNK_URL": bad})); err == nil {
			t.Fatalf("expected error for PUNK_URL=%q", bad)
		}
	}
}

// URLs can carry credentials, and punkd logs configuration errors, so a
// validation error must never contain the URL's password.
func TestURLValidationErrorsDoNotLeakPasswords(t *testing.T) {
	const secret = "s3cr3t-pw"
	for _, raw := range []string{
		"htp://alice:" + secret + "@proxy.internal",         // bad scheme
		"https://alice:" + secret + "@proxy.internal/?x=1",  // query
		"https://alice:" + secret + "@proxy.internal:99999", // port out of range
		"https://alice:" + secret + "@proxy.internal:abc",   // unparseable port
		"https://alice:" + secret + "@[::1",                 // unparseable host
		"https:alice:" + secret + "@proxy.internal",         // opaque: url.Redacted keeps it
		"https:/alice:" + secret + "@proxy.internal",        // single slash: no host
	} {
		_, err := ParseServerConfig(envFromMap(map[string]string{
			"EMBEDDING_PROVIDER": "openai", "OPENAI_API_KEY": "sk-test", "OPENAI_BASE_URL": raw,
		}))
		if err == nil {
			t.Errorf("OPENAI_BASE_URL=%q: expected an error", raw)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("OPENAI_BASE_URL=%q: error leaks the password: %v", raw, err)
		}
		if !strings.Contains(err.Error(), "OPENAI_BASE_URL") {
			t.Errorf("OPENAI_BASE_URL=%q: error should name the variable: %v", raw, err)
		}
	}
}

// The embedders append paths to a base URL, so an empty query or fragment
// delimiter would end up in front of them.
func TestBaseURLRejectsEmptyQueryAndFragment(t *testing.T) {
	for _, raw := range []string{"https://proxy.internal?", "https://proxy.internal#", "https://proxy.internal/v1?#"} {
		if _, err := ParseMCPClientConfig(envFromMap(map[string]string{"PUNK_URL": raw})); err == nil {
			t.Errorf("PUNK_URL=%q: expected an error", raw)
		}
	}
	// A percent-encoded delimiter in the path is not a query or fragment.
	if _, err := ParseMCPClientConfig(envFromMap(map[string]string{"PUNK_URL": "https://proxy.internal/a%3Fb%23c"})); err != nil {
		t.Errorf("percent-encoded delimiters in the path: %v", err)
	}
}

// A team's key in the shell must not become the key that opens everything.
func TestNamedKeyCannotBePunkdsOwn(t *testing.T) {
	secret := domain.NewSecret()
	_, err := ParseServerConfig(envFromMap(map[string]string{"PUNK_API_KEY": " " + secret + "\n"}))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("got %v, want an error that doesn't repeat the secret", err)
	}
	if cfg, err := ParseMCPClientConfig(envFromMap(map[string]string{"PUNK_API_KEY": secret})); err != nil || cfg.APIKey != secret {
		t.Fatalf("a client's named key: got %v", err)
	}
}
