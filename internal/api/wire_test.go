package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/service"
	"github.com/vss-island/punk-records/internal/store/memory"
	"github.com/vss-island/punk-records/internal/version"
)

var (
	wireID     = uuid.MustParse("0190a5b0-0000-7000-8000-000000000001")
	wireCaller = domain.CallerContext{
		CompanySlug: "acme co", TeamSlug: "checkout", UnitSlug: "payments", FunctionSlug: "eng",
		User: "alice", SessionID: "s-1", Agent: "claude",
	}
	// wireContext is wireCaller in a request body.
	wireContext = `{"company":"acme co","team":"checkout","unit":"payments","function":"eng","session_id":"s-1","user":"alice","agent":"claude"}`
)

// TestClientRequests pins what each Client method sends. A newer punk-mcp or
// punk talks to an older punkd, so these must not change by accident, and the
// tests that run the client against this repository's server can't notice.
func TestClientRequests(t *testing.T) {
	ctx := context.Background()
	id := wireID.String()
	for name, tc := range map[string]struct {
		call       func(*Client) error
		request    string // method and URL
		body       string // JSON, or empty for none
		inHeaders  bool   // the caller goes in X-Punk-* headers
		answerWith string // a fact if empty, which other results decode as empty
	}{
		"Health":  {call: func(c *Client) error { return c.Health(ctx) }, request: "GET /healthz", answerWith: `{"status":"ok"}`},
		"Ready":   {call: func(c *Client) error { return c.Ready(ctx) }, request: "GET /readyz", answerWith: `{"status":"ok"}`},
		"Version": {call: func(c *Client) error { _, err := c.Version(ctx); return err }, request: "GET /api/v1/version"},
		"UpsertCompany": {
			call:    func(c *Client) error { _, err := c.UpsertCompany(ctx, "acme", "Acme"); return err },
			request: "POST /api/v1/companies", body: `{"slug":"acme","name":"Acme"}`,
		},
		"ListCompanies": {call: func(c *Client) error { _, err := c.ListCompanies(ctx); return err }, request: "GET /api/v1/companies"},
		"UpsertUnit": {
			call:    func(c *Client) error { _, err := c.UpsertUnit(ctx, " a/b c ", "payments", "Payments"); return err },
			request: "POST /api/v1/companies/a%2Fb%20c/units", body: `{"slug":"payments","name":"Payments"}`,
		},
		"ListUnits": {call: func(c *Client) error { _, err := c.ListUnits(ctx, "acme"); return err }, request: "GET /api/v1/companies/acme/units"},
		"UpsertTeam": {
			call: func(c *Client) error {
				_, err := c.UpsertTeam(ctx, "acme", "payments", "checkout", "Checkout")
				return err
			},
			request: "POST /api/v1/companies/acme/teams", body: `{"slug":"checkout","name":"Checkout","unit_slug":"payments"}`,
		},
		"ListTeams": {call: func(c *Client) error { _, err := c.ListTeams(ctx, "acme"); return err }, request: "GET /api/v1/companies/acme/teams"},
		"UpsertFunction": {
			call:    func(c *Client) error { _, err := c.UpsertFunction(ctx, "acme", "eng", "Engineering"); return err },
			request: "POST /api/v1/companies/acme/functions", body: `{"slug":"eng","name":"Engineering"}`,
		},
		"ListFunctions":   {call: func(c *Client) error { _, err := c.ListFunctions(ctx, "acme"); return err }, request: "GET /api/v1/companies/acme/functions"},
		"GetOrgHierarchy": {call: func(c *Client) error { _, err := c.GetOrgHierarchy(ctx, "acme"); return err }, request: "GET /api/v1/companies/acme/org"},
		"StoreFact": {
			call: func(c *Client) error {
				_, err := c.StoreFact(ctx, domain.StoreFactInput{Context: wireCaller, Content: "x", ScopeType: "team"})
				return err
			},
			request: "POST /api/v1/facts", body: `{"context":` + wireContext + `,"scope_type":"team","content":"x"}`,
		},
		"StoreFacts": {
			call: func(c *Client) error {
				_, err := c.StoreFacts(ctx, []domain.StoreFactInput{{Context: wireCaller, Content: "x", ScopeType: "team"}})
				return err
			},
			request: "POST /api/v1/facts/batch", body: `{"facts":[{"context":` + wireContext + `,"scope_type":"team","content":"x"}]}`,
			answerWith: `{"results":[{}]}`,
		},
		"ReembedFacts": {
			call: func(c *Client) error {
				_, err := c.ReembedFacts(ctx, domain.ReembedInput{Context: wireCaller, Limit: 3, DryRun: true})
				return err
			},
			request: "POST /api/v1/reembed", body: `{"context":` + wireContext + `,"limit":3,"dry_run":true}`,
		},
		"SearchFacts": {
			call: func(c *Client) error {
				_, err := c.SearchFacts(ctx, domain.SearchFactsInput{Context: wireCaller, Query: "x", Limit: 3})
				return err
			},
			request: "POST /api/v1/facts/search", body: `{"context":` + wireContext + `,"query":"x","limit":3}`,
		},
		"ListFacts": {
			call: func(c *Client) error {
				_, err := c.ListFacts(ctx, domain.ListFactsInput{Context: wireCaller, ScopeType: "unit", Tag: "a&b", Limit: 3, Offset: 6})
				return err
			},
			request:   "GET /api/v1/facts?company=acme+co&function=eng&limit=3&offset=6&scope_type=unit&tag=a%26b&team=checkout&unit=payments",
			inHeaders: true,
		},
		"ListFacts without settings": {
			call: func(c *Client) error {
				_, err := c.ListFacts(ctx, domain.ListFactsInput{Limit: 0, Offset: -1})
				return err
			},
			request: "GET /api/v1/facts",
		},
		"Attention": {
			call: func(c *Client) error {
				zero := 0.0
				_, err := c.Attention(ctx, domain.AttentionInput{Context: wireCaller, ScopeType: "unit", Reason: "unused", Limit: 3, MinSimilarity: &zero, After: "x"})
				return err
			},
			request:   "GET /api/v1/facts/attention?after=x&company=acme+co&function=eng&limit=3&min_similarity=0&reason=unused&scope_type=unit&team=checkout&unit=payments",
			inHeaders: true,
		},
		"Attention without settings": {
			call:    func(c *Client) error { _, err := c.Attention(ctx, domain.AttentionInput{}); return err },
			request: "GET /api/v1/facts/attention",
		},
		"GetFact": {
			call:    func(c *Client) error { _, err := c.GetFact(ctx, wireCaller, wireID); return err },
			request: "GET /api/v1/facts/" + id + "?company=acme+co", inHeaders: true,
		},
		"GetFact without a company": {
			call: func(c *Client) error {
				_, err := c.GetFact(ctx, domain.CallerContext{CompanySlug: " "}, wireID)
				return err
			},
			request: "GET /api/v1/facts/" + id,
		},
		"ArchiveFact": {
			call:    func(c *Client) error { return c.ArchiveFact(ctx, wireCaller, wireID) },
			request: "POST /api/v1/facts/" + id + "/archive?company=acme+co", inHeaders: true,
		},
		"VerifyFact": {
			call: func(c *Client) error {
				_, err := c.VerifyFact(ctx, wireID, domain.VerifyFactInput{Context: wireCaller, Commits: map[string]string{"r": "c"}})
				return err
			},
			request: "POST /api/v1/facts/" + id + "/verify", body: `{"context":` + wireContext + `,"commits":{"r":"c"}}`,
		},
		"SetSummary": {
			call: func(c *Client) error {
				_, err := c.SetSummary(ctx, wireID, domain.SetSummaryInput{Context: wireCaller, Summary: "s"})
				return err
			},
			request: "POST /api/v1/facts/" + id + "/summary", body: `{"context":` + wireContext + `,"summary":"s"}`,
		},
		"ListProposals": {
			call: func(c *Client) error {
				_, err := c.ListProposals(ctx, domain.ListProposalsInput{Context: wireCaller, Limit: 3, Offset: 6})
				return err
			},
			request: "GET /api/v1/proposals?company=acme+co&limit=3&offset=6", inHeaders: true,
		},
		"ListProposals without settings": {
			call:    func(c *Client) error { _, err := c.ListProposals(ctx, domain.ListProposalsInput{}); return err },
			request: "GET /api/v1/proposals",
		},
		"ApproveFact": {
			call:    func(c *Client) error { _, err := c.ApproveFact(ctx, wireCaller, wireID); return err },
			request: "POST /api/v1/proposals/" + id + "/approve?company=acme+co", inHeaders: true,
		},
		"RejectFact": {
			call:    func(c *Client) error { _, err := c.RejectFact(ctx, wireCaller, wireID); return err },
			request: "POST /api/v1/proposals/" + id + "/reject?company=acme+co", inHeaders: true,
		},
		"CreateKey": {
			call: func(c *Client) error {
				_, err := c.CreateKey(ctx, domain.CreateKeyInput{Name: "k", Role: "member", CompanySlug: "acme", TeamSlug: "checkout"})
				return err
			},
			request: "POST /api/v1/keys", body: `{"name":"k","role":"member","company":"acme","team":"checkout"}`,
		},
		"ListKeys":  {call: func(c *Client) error { _, err := c.ListKeys(ctx); return err }, request: "GET /api/v1/keys"},
		"RevokeKey": {call: func(c *Client) error { _, err := c.RevokeKey(ctx, " k "); return err }, request: "POST /api/v1/keys/k/revoke"},
	} {
		t.Run(name, func(t *testing.T) {
			var got *http.Request
			var body []byte
			answer := tc.answerWith
			if answer == "" {
				answer = `{"scope_type":"company"}`
			}
			httpClient := newHandlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r
				if r.Body != nil {
					body, _ = io.ReadAll(r.Body)
				}
				_, _ = io.WriteString(w, answer)
			}))
			if err := tc.call(NewClient("http://punkd.test/", " secret ", httpClient)); err != nil {
				t.Fatal(err)
			}
			if sent := got.Method + " " + got.URL.RequestURI(); sent != tc.request {
				t.Errorf("sent %s\nwant %s", sent, tc.request)
			}
			if auth := got.Header.Get("Authorization"); auth != "Bearer secret" {
				t.Errorf("Authorization = %q", auth)
			}
			want := domain.CallerContext{}
			if tc.inHeaders {
				want = wireCaller
			}
			if caller := ContextFromHeaders(got); caller != want {
				t.Errorf("headers name %+v, want %+v", caller, want)
			}
			contentType := got.Header.Get("Content-Type")
			if tc.body == "" {
				if len(body) > 0 || contentType != "" {
					t.Errorf("sent the body %q as %q, want none", body, contentType)
				}
				return
			}
			if contentType != "application/json" || !sameJSON(t, body, tc.body) {
				t.Errorf("sent %s as %q\nwant %s", body, contentType, tc.body)
			}
		})
	}
}

// sameJSON reports whether got and want are the same JSON, in any order of keys.
func sameJSON(t *testing.T, got []byte, want string) bool {
	t.Helper()
	normal := func(raw []byte) string {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("not JSON: %s", raw)
		}
		out, err := json.Marshal(v) // sorts the keys
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	return normal(got) == normal([]byte(want))
}

func TestClientWithoutAKeySendsNone(t *testing.T) {
	c := NewClient("http://punkd.test", " ", newHandlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, sent := r.Header["Authorization"]; sent {
			t.Errorf("sent Authorization %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})))
	if err := c.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBody) Close() error             { return nil }

// Something other than a healthy punkd at the address is an error that says what came back.
func TestClientReportsUnusableAnswers(t *testing.T) {
	ctx := context.Background()
	company := func(c *Client) error { _, err := c.ListCompanies(ctx); return err }
	batch := func(c *Client) error { _, err := c.StoreFacts(ctx, make([]domain.StoreFactInput, 2)); return err }
	for name, tc := range map[string]struct {
		call   func(*Client) error
		status int
		body   string
		want   string
	}{
		"a proxy's error page":       {company, http.StatusBadGateway, "<h1>Bad gateway</h1>\n", "punkd HTTP 502: <h1>Bad gateway</h1>"},
		"punkd's own error":          {company, http.StatusInternalServerError, `{"error":"internal server error"}`, "punkd HTTP 500: internal server error"},
		"a page that isn't JSON":     {company, http.StatusOK, "<h1>Welcome</h1>", "decode response"},
		"an answer over the limit":   {company, http.StatusOK, `{"companies":[]}` + strings.Repeat(" ", maxAnswer), "over 4 MiB"},
		"an unhealthy probe":         {func(c *Client) error { return c.Health(ctx) }, http.StatusOK, `{"status":"starting"}`, `/healthz status "starting"`},
		"a probe without a status":   {func(c *Client) error { return c.Ready(ctx) }, http.StatusOK, "", `/readyz status ""`},
		"a failing probe":            {func(c *Client) error { return c.Ready(ctx) }, http.StatusServiceUnavailable, `{"status":"unavailable"}`, "punkd HTTP 503"},
		"a batch with a result less": {batch, http.StatusOK, `{"results":[{}]}`, "answered for 1 of 2 facts"},
	} {
		err := tc.call(NewClient("http://punkd.test", "", newHandlerHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error that says %q", name, err, tc.want)
		}
	}

	refused := errors.New("connection refused")
	for name, tc := range map[string]struct {
		answer func(*http.Request) (*http.Response, error)
		want   error
	}{
		"no answer": {func(*http.Request) (*http.Response, error) { return nil, refused }, refused},
		"an answer cut short": {func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: brokenBody{}}, nil
		}, io.ErrUnexpectedEOF},
		"an error over the limit": {func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxAnswer+1)))}, nil
		}, domain.ErrUnauthorized},
	} {
		c := NewClient("http://punkd.test", "", &http.Client{Transport: roundTripFunc(tc.answer)})
		if err := company(c); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

// send makes one request of h, as a client of any kind would.
func send(h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func seededServer(t *testing.T, logs io.Writer, emb embedder.Embedder) (http.Handler, *service.Service) {
	t.Helper()
	ctx := context.Background()
	svc := service.New(memory.New(), emb)
	_, err := svc.UpsertCompany(ctx, "acme", "Acme")
	if err == nil {
		_, err = svc.UpsertUnit(ctx, "acme", "payments", "Payments")
	}
	if err == nil {
		_, err = svc.UpsertTeam(ctx, "acme", "payments", "checkout", "Checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(svc, "", nil, WithLogger(slog.New(slog.NewJSONHandler(logs, nil)))).Handler(), svc
}

// Each endpoint refuses a malformed request with 400 and a JSON error, and that
// is not punkd's failure, so it isn't logged.
func TestMalformedRequests(t *testing.T) {
	var logs bytes.Buffer
	h, _ := seededServer(t, &logs, embedder.NewLocalHash(64))
	id := wireID.String()
	for _, target := range []string{
		"POST /api/v1/companies", "POST /api/v1/companies/acme/units", "POST /api/v1/companies/acme/teams", "POST /api/v1/companies/acme/functions",
		"POST /api/v1/facts", "POST /api/v1/facts/batch", "POST /api/v1/facts/search", "POST /api/v1/reembed",
		"POST /api/v1/facts/" + id + "/verify", "POST /api/v1/facts/" + id + "/summary", "POST /api/v1/keys",
		"GET /api/v1/facts?limit=ten", "GET /api/v1/facts?offset=1.5", "GET /api/v1/proposals?limit=ten",
		"GET /api/v1/facts/attention?limit=ten", "GET /api/v1/facts/attention?reason=boring", "GET /api/v1/facts/attention?min_similarity=high", "GET /api/v1/facts/attention?scope_type=planet",
		"GET /api/v1/facts/nope", "POST /api/v1/facts/nope/archive", "POST /api/v1/facts/nope/verify", "POST /api/v1/facts/nope/summary",
		"POST /api/v1/proposals/nope/approve", "POST /api/v1/proposals/nope/reject",
	} {
		method, url, _ := strings.Cut(target, " ")
		rec := send(h, method, url, `{"slug": `, map[string]string{"X-Punk-Company": "acme", "X-Punk-Team": "checkout"})
		var body struct{ Error string }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusBadRequest || body.Error == "" {
			t.Errorf("%s: got %d %s, want 400 with one JSON error", target, rec.Code, rec.Body)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("%s: Content-Type = %q", target, got)
		}
	}
	if logs.Len() > 0 {
		t.Errorf("logged the callers' mistakes: %s", logs.String())
	}
}

func TestUnknownCompanyIs404Everywhere(t *testing.T) {
	h, _ := seededServer(t, io.Discard, embedder.NewLocalHash(64))
	id := wireID.String()
	for target, body := range map[string]string{
		"GET /api/v1/companies/nowhere/units":                      "",
		"GET /api/v1/companies/nowhere/teams":                      "",
		"GET /api/v1/companies/nowhere/functions":                  "",
		"GET /api/v1/companies/nowhere/org":                        "",
		"POST /api/v1/companies/nowhere/units":                     `{"slug":"u","name":"U"}`,
		"GET /api/v1/proposals?company=nowhere":                    "",
		"GET /api/v1/facts/attention?company=nowhere":              "",
		"GET /api/v1/facts/" + id + "?company=nowhere":             "",
		"POST /api/v1/facts/" + id + "/archive?company=nowhere":    "",
		"POST /api/v1/facts/" + id + "/verify?company=nowhere":     "",
		"POST /api/v1/facts/" + id + "/summary?company=nowhere":    `{"summary":"x"}`,
		"POST /api/v1/proposals/" + id + "/reject?company=nowhere": "",
		"POST /api/v1/reembed":                                     `{"context":{"company":"nowhere"}}`,
	} {
		method, url, _ := strings.Cut(target, " ")
		if rec := send(h, method, url, body, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d %s, want 404", target, rec.Code, rec.Body)
		}
	}
}

// A client may name its context in headers, once, instead of in each body. What
// a body says wins.
func TestContextHeadersFillInTheBody(t *testing.T) {
	h, svc := seededServer(t, io.Discard, embedder.NewLocalHash(64))
	headers := map[string]string{"X-Punk-Company": "acme", "X-Punk-Team": "checkout", "X-Punk-User": "alice"}
	ok := func(want int, method, target, body string, out any) {
		t.Helper()
		rec := send(h, method, target, body, headers)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d %s, want %d", method, target, rec.Code, rec.Body, want)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, target, err, rec.Body)
		}
	}

	var stored domain.StoreFactResult
	ok(http.StatusCreated, "POST", "/api/v1/facts", `{"content":"Pool size is 20"}`, &stored)
	if stored.Fact.ScopeSlug != "checkout" || stored.Fact.CreatedBy != "alice" {
		t.Errorf("stored %+v", stored.Fact)
	}
	var again domain.StoreFactResult
	ok(http.StatusOK, "POST", "/api/v1/facts", `{"content":"Pool size is 20","dedup_mode":"skip"}`, &again) // 200: nothing was created
	if !again.Deduplicated || again.Fact.ID != stored.Fact.ID {
		t.Errorf("stored again: %+v", again)
	}
	var bobs domain.StoreFactResult
	ok(http.StatusCreated, "POST", "/api/v1/facts", `{"content":"Refunds need two approvals","context":{"user":"bob"}}`, &bobs)
	if bobs.Fact.CreatedBy != "bob" || bobs.Fact.ScopeSlug != "checkout" {
		t.Errorf("with a user in the body: %+v", bobs.Fact)
	}

	var batch storeFactsResp
	ok(http.StatusOK, "POST", "/api/v1/facts/batch", `{"facts":[{"content":"One"},{"content":"Two","scope_type":"company"}]}`, &batch)
	if len(batch.Results) != 2 || batch.Failed != nil {
		t.Errorf("batch: %+v", batch)
	}
	var found struct{ Results []domain.ScoredFact }
	ok(http.StatusOK, "POST", "/api/v1/facts/search", `{"query":"Pool size is 20"}`, &found)
	if len(found.Results) == 0 || found.Results[0].Fact.ID != stored.Fact.ID {
		t.Errorf("search: %+v", found)
	}
	var verified domain.Fact
	ok(http.StatusOK, "POST", "/api/v1/facts/"+stored.Fact.ID.String()+"/verify", "", &verified) // no body at all
	if verified.LastVerifiedBy != "alice" {
		t.Errorf("verified by %q, want alice", verified.LastVerifiedBy)
	}
	var reembed domain.ReembedResult
	ok(http.StatusOK, "POST", "/api/v1/reembed", `{}`, &reembed)
	var archived struct{ Status string }
	ok(http.StatusOK, "POST", "/api/v1/facts/"+stored.Fact.ID.String()+"/archive", "", &archived)
	if archived.Status != "archived" {
		t.Errorf("archive answered %+v", archived)
	}
	if f, err := svc.GetFact(context.Background(), domain.CallerContext{CompanySlug: "acme"}, stored.Fact.ID); err != nil || f.Status != domain.StatusArchived {
		t.Errorf("after archiving: %+v, %v", f, err)
	}
}

// A batch that a server-side failure ends is logged with the reason, which the
// caller isn't told. One the caller gave up on isn't logged.
func TestFailedBatchIsLogged(t *testing.T) {
	var logs bytes.Buffer
	h, _ := seededServer(t, &logs, failingEmbedder{err: errors.Join(domain.ErrEmbeddingFailed, errors.New("dial tcp 10.0.0.42"))})
	const body = `{"facts":[{"context":{"company":"acme"},"scope_type":"company","content":"x"}]}`
	rec := send(h, "POST", "/api/v1/facts/batch", body, nil)
	var resp storeFactsResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Failed == nil || resp.Failed.Status != http.StatusServiceUnavailable {
		t.Fatalf("got %d %s, want the failure in the answer", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.42") || !strings.Contains(logs.String(), "10.0.0.42") {
		t.Errorf("answered %s and logged %s; want the address in the log alone", rec.Body, logs.String())
	}

	logs.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/facts/batch", strings.NewReader(body)).WithContext(ctx))
	if logs.Len() > 0 {
		t.Errorf("logged a request that its caller cancelled: %s", logs.String())
	}
}

func TestBearerTokenForms(t *testing.T) {
	h := NewServer(service.New(memory.New(), embedder.NewLocalHash(64)), "secret", nil).Handler()
	for header, want := range map[string]int{
		"Bearer secret":   http.StatusOK,
		"Bearer  secret ": http.StatusOK,
		"secret":          http.StatusUnauthorized,
		"Basic secret":    http.StatusUnauthorized,
		"bearer secret":   http.StatusUnauthorized,
		"Bearer ":         http.StatusUnauthorized,
		"":                http.StatusUnauthorized,
	} {
		if rec := send(h, "GET", "/api/v1/companies", "", map[string]string{"Authorization": header}); rec.Code != want {
			t.Errorf("Authorization %q: got %d, want %d", header, rec.Code, want)
		}
	}
}

// Without an MCP handler, /mcp doesn't exist.
func TestNoMCPHandler(t *testing.T) {
	h, _ := seededServer(t, io.Discard, embedder.NewLocalHash(64))
	if rec := send(h, "POST", "/mcp", "{}", nil); rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want 404", rec.Code)
	}
}

// Setting up an org answers with what was stored.
func TestUpsertsAnswerWithTheEntity(t *testing.T) {
	ctx := context.Background()
	h := NewServer(service.New(memory.New(), embedder.NewLocalHash(64)), "", nil).Handler()
	c := NewClient("http://punkd.test", "", newHandlerHTTPClient(h))
	company, err := c.UpsertCompany(ctx, "acme", "Acme")
	if err != nil || company.ID == uuid.Nil || company.Slug != "acme" || company.Name != "Acme" {
		t.Errorf("company: %+v, %v", company, err)
	}
	unit, err := c.UpsertUnit(ctx, "acme", "payments", "Payments")
	if err != nil || unit.ID == uuid.Nil || unit.Slug != "payments" || unit.Name != "Payments" {
		t.Fatalf("unit: %+v, %v", unit, err)
	}
	team, err := c.UpsertTeam(ctx, "acme", "payments", "checkout", "Checkout")
	if err != nil || team.ID == uuid.Nil || team.Slug != "checkout" || team.Name != "Checkout" || team.UnitID != unit.ID || team.UnitSlug != "payments" {
		t.Errorf("team: %+v, %v", team, err)
	}
	fn, err := c.UpsertFunction(ctx, "acme", "eng", "Engineering")
	if err != nil || fn.ID == uuid.Nil || fn.Slug != "eng" || fn.Name != "Engineering" {
		t.Errorf("function: %+v, %v", fn, err)
	}
}

// The version tells an operator what runs, and nobody else.
func TestVersionNeedsTheKey(t *testing.T) {
	h := newHandlerHTTPClient(NewServer(service.New(memory.New(), embedder.NewLocalHash(64)), "secret", nil).Handler())
	if got, err := NewClient("http://punkd.test", "secret", h).Version(context.Background()); err != nil || got != version.Short() {
		t.Errorf("got %q, %v; want %q", got, err, version.Short())
	}
	if _, err := NewClient("http://punkd.test", "", h).Version(context.Background()); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("without a key: got %v, want ErrUnauthorized", err)
	}
}
