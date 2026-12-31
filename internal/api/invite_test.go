package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/service"
	"github.com/vss-island/punk-records/internal/store/memory"
)

// request sends body as JSON and decodes the answer into out, if there is one.
func request(t *testing.T, h http.Handler, method, path, key string, body, out any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, r)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body)
		}
	}
	return rec
}

func newInviteServer(t *testing.T, apiKey string, log io.Writer) http.Handler {
	t.Helper()
	svc := service.New(memory.New(), embedder.NewLocalHash(256))
	h := NewServer(svc, apiKey, nil, WithLogger(slog.New(slog.NewTextHandler(log, nil)))).Handler()
	request(t, h, "POST", "/api/v1/companies", apiKey, map[string]string{"slug": "acme", "name": "Acme"}, nil)
	request(t, h, "POST", "/api/v1/companies/acme/units", apiKey, map[string]string{"slug": "payments", "name": "Payments"}, nil)
	rec := request(t, h, "POST", "/api/v1/companies/acme/teams", apiKey, map[string]string{"slug": "checkout", "name": "Checkout", "unit_slug": "payments"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("seed: %s", rec.Body)
	}
	return h
}

func TestInvitesOverHTTP(t *testing.T) {
	var log bytes.Buffer
	h := newInviteServer(t, rootKey, &log)
	if rec := request(t, h, "GET", "/facts", "", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("/facts, which creates no keys: got %d, want 200", rec.Code)
	}
	in := domain.CreateKeyInput{Name: "priya", Role: "member", CompanySlug: "acme", TeamSlug: "checkout"}

	for _, route := range []string{"POST /api/v1/invites", "GET /api/v1/invites", "POST /api/v1/invites/00000000-0000-0000-0000-000000000000/cancel"} {
		method, path, _ := strings.Cut(route, " ")
		if rec := request(t, h, method, path, "", in, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a key: got %d", route, rec.Code)
		}
	}

	var created domain.CreatedInvite
	if rec := request(t, h, "POST", "/api/v1/invites", rootKey, in, &created); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	code := map[string]string{"code": created.Code}
	list := request(t, h, "GET", "/api/v1/invites", rootKey, nil, nil)
	if !strings.Contains(list.Body.String(), `"name":"priya"`) || strings.Contains(list.Body.String(), "punk_invite_") {
		t.Errorf("list: got %s, want the invite without its code", list.Body)
	}

	var seen domain.Invite
	if rec := request(t, h, "POST", "/api/v1/invites/look-up", "", code, &seen); rec.Code != http.StatusOK || seen.TeamSlug != "checkout" {
		t.Errorf("look up: %d %s", rec.Code, rec.Body)
	}
	var key domain.CreatedKey
	if rec := request(t, h, "POST", "/api/v1/invites/use", "", code, &key); rec.Code != http.StatusCreated {
		t.Fatalf("use: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, h, "GET", "/api/v1/facts", key.Secret, nil, nil); rec.Code != http.StatusOK {
		t.Errorf("listing facts with the new key: %d %s", rec.Code, rec.Body)
	}
	for body, want := range map[string]int{created.Code: http.StatusConflict, domain.NewInviteCode(): http.StatusNotFound, "x": http.StatusBadRequest} {
		if rec := request(t, h, "POST", "/api/v1/invites/use", "", map[string]string{"code": body}, nil); rec.Code != want {
			t.Errorf("using %q: got %d %s, want %d", body, rec.Code, rec.Body, want)
		}
	}

	long := map[string]string{"code": strings.Repeat("x", maxInviteCodeBytes)}
	for _, path := range []string{"/api/v1/invites/look-up", "/api/v1/invites/use"} {
		if rec := request(t, h, "POST", path, "", long, nil); rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s with a long body: got %d, want 413", path, rec.Code)
		}
	}

	in.Name = "sam"
	request(t, h, "POST", "/api/v1/invites", rootKey, in, &created)
	if rec := request(t, h, "POST", "/api/v1/invites/"+created.Invite.ID.String()+"/cancel", rootKey, nil, nil); rec.Code != http.StatusOK {
		t.Errorf("cancel: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, h, "POST", "/api/v1/invites/look-up", "", map[string]string{"code": created.Code}, nil); rec.Code != http.StatusConflict {
		t.Errorf("looking up a canceled invite: %d", rec.Code)
	}
	if strings.Contains(log.String(), "punk_") {
		t.Errorf("a code or key is in the log: %s", &log)
	}
}

func TestPages(t *testing.T) {
	h := newInviteServer(t, rootKey, io.Discard)
	for path, contentType := range map[string]string{
		"/keys": "text/html", "/join": "text/html", "/pages/style.css": "text/css",
		"/pages/keys.js": "text/javascript", "/pages/join.js": "text/javascript", "/pages/shared.js": "text/javascript",
		"/facts": "text/html", "/pages/facts.js": "text/javascript", "/pages/format.js": "text/javascript", "/pages/facts.css": "text/css",
	} {
		rec := request(t, h, "GET", path, "", nil, nil)
		head := rec.Header()
		if rec.Code != http.StatusOK || !strings.HasPrefix(head.Get("Content-Type"), contentType) {
			t.Errorf("%s: got %d, %s", path, rec.Code, head.Get("Content-Type"))
		}
		csp := head.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "form-action 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: Content-Security-Policy %q lacks %q", path, csp, want)
			}
		}
		if head.Get("Cache-Control") != "no-store" || head.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: got headers %v", path, head)
		}
	}
}

// Without PUNK_API_KEY anyone could do everything, so a key would mean nothing.
func TestInvitesNeedAuthenticationTurnedOn(t *testing.T) {
	h := newInviteServer(t, "", io.Discard)
	for _, path := range []string{"/keys", "/join"} {
		if rec := request(t, h, "GET", path, "", nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", path, rec.Code)
		}
	}
	in := domain.CreateKeyInput{Name: "priya", Role: "member", CompanySlug: "acme", TeamSlug: "checkout"}
	if rec := request(t, h, "POST", "/api/v1/invites", "", in, nil); rec.Code != http.StatusConflict {
		t.Errorf("create: got %d, want 409", rec.Code)
	}
	if rec := request(t, h, "POST", "/api/v1/invites/use", "", map[string]string{"code": domain.NewInviteCode()}, nil); rec.Code != http.StatusConflict {
		t.Errorf("use: got %d, want 409", rec.Code)
	}
}

func TestFactTreeOverHTTP(t *testing.T) {
	h := newInviteServer(t, rootKey, io.Discard)
	for _, content := range []string{"apple pie", "marble run"} {
		in := domain.StoreFactInput{Context: domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout"}, Content: content}
		if rec := request(t, h, "POST", "/api/v1/facts", rootKey, in, nil); rec.Code != http.StatusCreated {
			t.Fatalf("store: %s", rec.Body)
		}
	}
	var tree domain.FactTree
	rec := request(t, h, "GET", "/api/v1/facts/tree?company=acme&q=PIE", rootKey, nil, &tree)
	if rec.Code != http.StatusOK || tree.Org.Company.Slug != "acme" || len(tree.Facts) != 1 || tree.Facts[0].Content != "apple pie" {
		t.Errorf("got %d, %s", rec.Code, rec.Body)
	}
	if rec := request(t, h, "GET", "/api/v1/facts/tree?company=acme", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a key: got %d, want 401", rec.Code)
	}
}
