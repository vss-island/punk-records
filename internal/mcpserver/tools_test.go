package mcpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vss-island/punk-records/internal/api"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/mcpserver"
	"github.com/vss-island/punk-records/internal/service"
	"github.com/vss-island/punk-records/internal/store/memory"
)

// recordingBackend notes each call as a method name and its arguments, and
// answers with fact.
type recordingBackend struct {
	calls []any
	fact  domain.Fact
}

func (b *recordingBackend) StoreFact(_ context.Context, in domain.StoreFactInput) (*domain.StoreFactResult, error) {
	b.calls = append(b.calls, "StoreFact", in)
	return &domain.StoreFactResult{Fact: b.fact}, nil
}

func (b *recordingBackend) SearchFacts(_ context.Context, in domain.SearchFactsInput) ([]domain.ScoredFact, error) {
	b.calls = append(b.calls, "SearchFacts", in)
	return nil, nil
}

func (b *recordingBackend) ListFacts(_ context.Context, in domain.ListFactsInput) ([]domain.Fact, error) {
	b.calls = append(b.calls, "ListFacts", in)
	return nil, nil
}

func (b *recordingBackend) GetFact(_ context.Context, caller domain.CallerContext, id uuid.UUID) (*domain.Fact, error) {
	b.calls = append(b.calls, "GetFact", caller, id)
	return &b.fact, nil
}

func (b *recordingBackend) ArchiveFact(_ context.Context, caller domain.CallerContext, id uuid.UUID) error {
	b.calls = append(b.calls, "ArchiveFact", caller, id)
	return nil
}

func (b *recordingBackend) VerifyFact(_ context.Context, id uuid.UUID, in domain.VerifyFactInput) (*domain.Fact, error) {
	b.calls = append(b.calls, "VerifyFact", id, in)
	return &b.fact, nil
}

func (b *recordingBackend) SetSummary(_ context.Context, id uuid.UUID, in domain.SetSummaryInput) (*domain.Fact, error) {
	b.calls = append(b.calls, "SetSummary", id, in)
	return &b.fact, nil
}

func (b *recordingBackend) GetOrgHierarchy(_ context.Context, company string) (*domain.OrgHierarchy, error) {
	b.calls = append(b.calls, "GetOrgHierarchy", company)
	return &domain.OrgHierarchy{}, nil
}

func newSession(t *testing.T, backend mcpserver.Backend, defaults domain.CallerContext) *mcp.ClientSession {
	t.Helper()
	server, client := mcp.NewInMemoryTransports()
	go func() { _ = mcpserver.NewServer(backend, defaults).Run(t.Context(), server) }()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil).Connect(t.Context(), client, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestToolArgumentsReachTheBackend gives each tool every argument it has. One
// that got lost would leave an agent with a result it didn't ask for, and no error.
func TestToolArgumentsReachTheBackend(t *testing.T) {
	id := uuid.MustParse("0190a5b0-0000-7000-8000-000000000001")
	fact := domain.Fact{ID: id, Scope: domain.CompanyScope()}
	defaults := domain.CallerContext{
		CompanySlug: "acme", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "eng",
		User: "alice", SessionID: "s-1", Agent: "claude",
	}
	inOrg := defaults
	inOrg.CompanySlug, inOrg.TeamSlug, inOrg.UnitSlug, inOrg.FunctionSlug = "globex", "web", "sales", "design"
	inCompany := defaults
	inCompany.CompanySlug = "globex"
	org := map[string]any{"company": "globex", "team": "web", "unit": "sales", "function": "design"}
	with := func(args map[string]any) map[string]any {
		for k, v := range org {
			args[k] = v
		}
		return args
	}
	hours, similarity, commit := 5, 0.4, strings.Repeat("a", 40)

	for _, tc := range []struct {
		tool string
		args map[string]any
		want []any
	}{
		{"search_facts", map[string]any{"query": "x"},
			[]any{"SearchFacts", domain.SearchFactsInput{Context: defaults, Query: "x", Scopes: []domain.ScopeType{}}}},
		{"search_facts", with(map[string]any{"query": "x", "team_only": true, "scopes": []string{"team", " unit "}, "tags": []string{"db"}, "limit": 3, "min_similarity": similarity}),
			[]any{"SearchFacts", domain.SearchFactsInput{Context: inOrg, Query: "x", TeamOnly: true, Scopes: []domain.ScopeType{"team", "unit"}, Tags: []string{"db"}, Limit: 3, MinSimilarity: &similarity}}},
		{"store_fact", map[string]any{"summary": "A title", "content": "x"}, []any{"StoreFact", domain.StoreFactInput{Context: defaults, Content: "x", Summary: "A title"}}},
		{"store_fact", with(map[string]any{
			"content": "x", "scope_type": " unit ", "summary": "s", "tags": []string{"db"}, "metadata": map[string]any{"k": "v"},
			"sources":    []map[string]any{{"repo": "github.com/acme/app", "path": "a.go", "commit": commit}, {"url": "https://wiki.test"}},
			"confidence": 0.5, "scope_wide": true, "ttl_hours": hours, "supersedes_fact_id": " " + id.String() + " ", "dedup_mode": " skip ",
			"session_id": "s-2", "user": "bob", "agent": "cursor",
		}), []any{"StoreFact", domain.StoreFactInput{
			Context: domain.CallerContext{CompanySlug: "globex", TeamSlug: "web", UnitSlug: "sales", FunctionSlug: "design", User: "bob", SessionID: "s-2", Agent: "cursor"},
			Content: "x", ScopeType: "unit", Summary: "s", Tags: []string{"db"}, Metadata: map[string]any{"k": "v"},
			Sources:    []domain.Source{{Repo: "github.com/acme/app", Path: "a.go", Commit: commit}, {URL: "https://wiki.test"}},
			Confidence: 0.5, ScopeWide: true, TTLHours: &hours, SupersedesFactID: &id, DedupMode: "skip",
		}}},
		{"list_facts", nil, []any{"ListFacts", domain.ListFactsInput{Context: defaults}}},
		{"list_facts", with(map[string]any{"scope_type": "unit", "tag": "db", "limit": 3, "offset": 6}),
			[]any{"ListFacts", domain.ListFactsInput{Context: inOrg, ScopeType: "unit", Tag: "db", Limit: 3, Offset: 6}}},
		{"get_fact", map[string]any{"id": " " + id.String() + " "}, []any{"GetFact", defaults, id}},
		{"get_fact", map[string]any{"id": id.String(), "company": "globex"}, []any{"GetFact", inCompany, id}},
		{"archive_fact", map[string]any{"id": " " + id.String() + " ", "company": "globex"}, []any{"ArchiveFact", inCompany, id}},
		{"verify_fact", map[string]any{"id": " " + id.String() + " ", "company": "globex", "commits": map[string]string{"r": commit}},
			[]any{"VerifyFact", id, domain.VerifyFactInput{Context: inCompany, Commits: map[string]string{"r": commit}}}},
		{"set_summary", map[string]any{"id": " " + id.String() + " ", "summary": "A title", "company": "globex"},
			[]any{"SetSummary", id, domain.SetSummaryInput{Context: inCompany, Summary: "A title"}}},
		{"get_org_hierarchy", nil, []any{"GetOrgHierarchy", "acme"}},
		{"get_org_hierarchy", map[string]any{"company": " globex "}, []any{"GetOrgHierarchy", "globex"}},
	} {
		backend := &recordingBackend{fact: fact}
		if res, text := callTool(t, newSession(t, backend, defaults), tc.tool, tc.args); res.IsError {
			t.Errorf("%s(%v): %s", tc.tool, tc.args, text)
		}
		if !reflect.DeepEqual(backend.calls, tc.want) {
			t.Errorf("%s(%v)\ncalled %+v\nwant   %+v", tc.tool, tc.args, backend.calls, tc.want)
		}
	}
}

func TestEmptyResultsSaySo(t *testing.T) {
	onBothBackends(t, func(t *testing.T, s *mcp.ClientSession) {
		for tool, want := range map[string]string{"search_facts": "No matching facts found.", "list_facts": "No active facts found."} {
			var out map[string]any
			args := map[string]any{}
			if tool == "search_facts" {
				args["query"] = "anything"
			}
			if text := callOK(t, s, tool, args, &out); text != want || out["count"] != 0.0 {
				t.Errorf("%s: got %q and %v, want %q and a count of 0", tool, text, out, want)
			}
		}
	})
}

func TestGetOrgHierarchy(t *testing.T) {
	onBothBackends(t, func(t *testing.T, s *mcp.ClientSession) {
		type entity struct {
			ID, Slug, Name string
			UnitID         string    `json:"unit_id"`
			UnitSlug       string    `json:"unit_slug"`
			CreatedAt      time.Time `json:"created_at"`
		}
		var out struct {
			Hierarchy struct {
				Company                 entity
				Units, Teams, Functions []entity
			}
			DefaultContext domain.CallerContext `json:"default_context"`
		}
		text := callOK(t, s, "get_org_hierarchy", nil, &out)
		if want := `Company acme (acme): 1 unit(s), 1 team(s), 0 function(s). Active defaults: company="acme" team="checkout" unit="" function=""`; text != want {
			t.Errorf("text:\n%s\nwant:\n%s", text, want)
		}
		h := out.Hierarchy
		if h.Company.Slug != "acme" || len(h.Units) != 1 || len(h.Teams) != 1 || len(h.Functions) != 0 {
			t.Fatalf("got %+v", h)
		}
		unit, team := h.Units[0], h.Teams[0]
		if unit.Slug != "payments" || unit.Name != "Payments" || unit.ID == "" || unit.CreatedAt.IsZero() {
			t.Errorf("unit: %+v", unit)
		}
		if team.Slug != "checkout" || team.Name != "Checkout" || team.ID == "" || team.CreatedAt.IsZero() || team.UnitID != unit.ID || team.UnitSlug != "payments" {
			t.Errorf("team: %+v", team)
		}
		if out.DefaultContext.TeamSlug != "checkout" || out.DefaultContext.User != "alice" {
			t.Errorf("default context: %+v", out.DefaultContext)
		}
	})
}

// A maintainer who reads a fact can see what it replaced, who approved it and
// with which key, and that somebody else added its summary.
func TestGetFactShowsItsReview(t *testing.T) {
	id := uuid.MustParse("0190a5b0-0000-7000-8000-000000000001")
	old := uuid.MustParse("0190a5b0-0000-7000-8000-000000000002")
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	backend := &recordingBackend{fact: domain.Fact{
		ID: id, Scope: domain.CompanyScope(), Content: "x", Status: domain.StatusActive,
		Supersedes: &old, ReviewedAt: &at, ReviewedByKey: "lead", CreatedByKey: "agents",
		Summary: "T", SummaryAddedAt: &at, SummaryAddedByKey: "titler",
	}}
	var out struct {
		Fact struct {
			Supersedes    string    `json:"supersedes_fact_id"`
			ReviewedAt    time.Time `json:"reviewed_at"`
			ReviewedByKey string    `json:"reviewed_by_key"`
			CreatedByKey  string    `json:"created_by_key"`
			SummaryAt     time.Time `json:"summary_added_at"`
			SummaryByKey  string    `json:"summary_added_by_key"`
		}
	}
	text := callOK(t, newSession(t, backend, domain.CallerContext{}), "get_fact", map[string]any{"id": id.String()}, &out)
	for _, line := range []string{"supersedes: " + old.String(), "reviewed: 2026-12-21T09:00Z", "reviewed_by_key: lead", "key: agents", "summary_added: 2026-12-21T09:00Z", "summary_added_by_key: titler"} {
		if !strings.Contains(text, "\n"+line+"\n") {
			t.Errorf("text lacks the line %q:\n%s", line, text)
		}
	}
	if f := out.Fact; f.Supersedes != old.String() || !f.ReviewedAt.Equal(at) || f.ReviewedByKey != "lead" || f.CreatedByKey != "agents" || !f.SummaryAt.Equal(at) || f.SummaryByKey != "titler" {
		t.Errorf("structured output: %+v", f)
	}
}

// What a tool error hides from the agent must be in punkd's log, or nobody can
// find out. The agent's own mistakes, and calls it gave up on, are not.
func TestHTTPToolFailuresAreLogged(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	st := memory.New()
	if _, err := st.UpsertCompany(t.Context(), "acme", "Acme"); err != nil {
		t.Fatal(err)
	}
	emb := &switchEmbedder{Embedder: embedder.NewLocalHash(8)}
	svc := service.New(st, emb)
	srv := httptest.NewServer(api.NewServer(svc, "", mcpserver.NewHTTPHandler(svc, domain.CallerContext{CompanySlug: "acme"}), api.WithLogger(slog.New(slog.DiscardHandler))).Handler())
	defer srv.Close()
	session := connect(t, srv.URL, &bearer{})

	for name, tc := range map[string]struct {
		err  error
		args map[string]any
		want string // in the log, or "" for nothing
	}{
		"the provider is down":   {fmt.Errorf("%w: dial tcp 10.0.0.42", domain.ErrEmbeddingFailed), map[string]any{"query": "x"}, "10.0.0.42"},
		"the call was cancelled": {fmt.Errorf("embed: %w", context.Canceled), map[string]any{"query": "x"}, ""},
		"an unknown company":     {nil, map[string]any{"query": "x", "company": "nowhere"}, ""},
	} {
		logs.Reset()
		emb.err = tc.err
		if text, isErr := toolText(t, session, "search_facts", tc.args); !isErr {
			t.Errorf("%s: got %q, want an error", name, text)
		}
		logged := logs.String()
		if tc.want == "" && logged != "" {
			t.Errorf("%s: logged %s", name, logged)
		}
		var line struct{ Level, Error string }
		if tc.want != "" && (json.Unmarshal([]byte(logged), &line) != nil || line.Level != "ERROR" || !strings.Contains(line.Error, tc.want)) {
			t.Errorf("%s: logged %q, want one error that names %s", name, logged, tc.want)
		}
	}
}

// switchEmbedder fails with err while it is set.
type switchEmbedder struct {
	embedder.Embedder
	err error
}

func (e *switchEmbedder) Embed(ctx context.Context, text string, task embedder.TaskType) (domain.Embedding, error) {
	if e.err != nil {
		return domain.Embedding{}, e.err
	}
	return e.Embedder.Embed(ctx, text, task)
}
