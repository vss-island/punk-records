package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/service"
	"github.com/vss-island/punk-records/internal/store/memory"
)

func newSessionServer(t *testing.T, apiKey string) (*Server, *service.Service) {
	t.Helper()
	ctx := context.Background()
	svc := service.New(memory.New(), embedder.NewLocalHash(64))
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
	mcp := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return NewServer(svc, apiKey, mcp), svc
}

func signIn(t *testing.T, s *Server, key string) *http.Cookie {
	t.Helper()
	rec := request(t, s.Handler(), "POST", "/api/v1/session", key, nil, nil)
	cookies := rec.Result().Cookies()
	if rec.Code != http.StatusCreated || len(cookies) != 1 {
		t.Fatalf("sign in: got %d %s, %d cookies", rec.Code, rec.Body, len(cookies))
	}
	return cookies[0]
}

func statusWith(s *Server, target string, cookie *http.Cookie, authorization string) int {
	method, path, _ := strings.Cut(target, " ")
	req := httptest.NewRequest(method, path, nil)
	req.AddCookie(cookie)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code
}

const treePath = "GET /api/v1/facts/tree?company=acme"

func TestSessionOnlyReadsFacts(t *testing.T) {
	s, svc := newSessionServer(t, rootKey)
	stored, err := svc.StoreFact(context.Background(), domain.StoreFactInput{
		Context: domain.CallerContext{CompanySlug: "acme", TeamSlug: "checkout"}, Content: "Pool size is 20",
	})
	if err != nil {
		t.Fatal(err)
	}
	fact := "/api/v1/facts/" + stored.Fact.ID.String()
	cookie := signIn(t, s, rootKey) // the key that may do the most

	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "" || cookie.MaxAge != 7*24*60*60 {
		t.Errorf("got cookie %+v", cookie)
	}
	for _, target := range []string{"GET /api/v1/session", "GET /api/v1/companies", treePath, "GET " + fact + "?company=acme"} {
		if got := statusWith(s, target, cookie, ""); got != http.StatusOK {
			t.Errorf("%s: got %d, want 200", target, got)
		}
	}
	for _, target := range []string{
		"POST /api/v1/session", "GET /api/v1/version", "POST /api/v1/companies", "GET /api/v1/companies/acme/teams",
		"POST /api/v1/facts", "POST /api/v1/facts/batch", "POST /api/v1/facts/search", "GET /api/v1/facts?company=acme",
		"POST " + fact + "/archive", "POST " + fact + "/verify", "POST " + fact + "/summary", "POST /api/v1/reembed",
		"GET /api/v1/proposals", "GET /api/v1/keys", "POST /api/v1/keys", "POST /api/v1/keys/x/revoke",
		"GET /api/v1/invites", "POST /api/v1/invites", "POST /mcp", "GET /mcp",
	} {
		if got := statusWith(s, target, cookie, ""); got != http.StatusUnauthorized {
			t.Errorf("%s: got %d, want 401", target, got)
		}
	}
	if rec := request(t, s.Handler(), "GET", "/api/v1/facts/tree?company=acme", rootKey, nil, nil); rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control of the tree: got %q, want no-store", rec.Header().Get("Cache-Control"))
	}
	if got := statusWith(s, treePath, cookie, "Bearer wrong"); got != http.StatusUnauthorized {
		t.Errorf("a wrong key next to a session: got %d, want 401", got)
	}
}

func TestSessionEndsWithItsKey(t *testing.T) {
	ctx := context.Background()
	s, svc := newSessionServer(t, rootKey)
	created, err := svc.CreateKey(ctx, domain.CreateKeyInput{Name: "priya", Role: "member", CompanySlug: "acme", TeamSlug: "checkout"})
	if err != nil {
		t.Fatal(err)
	}
	cookie := signIn(t, s, created.Secret)
	if strings.Contains(cookie.Value, strings.TrimPrefix(created.Secret, "punk_")) {
		t.Error("the cookie holds the key")
	}
	if got := statusWith(s, treePath, cookie, ""); got != http.StatusOK {
		t.Fatalf("got %d, want 200", got)
	}
	if got := statusWith(s, "GET /api/v1/facts/tree?company=other", cookie, ""); got != http.StatusForbidden {
		t.Errorf("another company: got %d, want 403", got)
	}

	if got := statusWith(NewServer(svc, rootKey, nil), treePath, cookie, ""); got != http.StatusOK {
		t.Errorf("after a restart: got %d, want 200", got)
	}
	if got := statusWith(NewServer(svc, "another root key", nil), treePath, cookie, ""); got != http.StatusUnauthorized {
		t.Errorf("after PUNK_API_KEY changed: got %d, want 401", got)
	}
	if _, err := svc.RevokeKey(ctx, "priya"); err != nil {
		t.Fatal(err)
	}
	if got := statusWith(s, treePath, cookie, ""); got != http.StatusUnauthorized {
		t.Errorf("after the key was revoked: got %d, want 401", got)
	}
}

func TestSessionMustBeSignedAndCurrent(t *testing.T) {
	s, _ := newSessionServer(t, rootKey)
	sign := func(expires time.Time) string {
		value, err := s.signSession(session{expires: expires})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	valid := sign(time.Now().Add(time.Minute))
	if got := statusWith(s, treePath, &http.Cookie{Name: sessionCookie, Value: valid}, ""); got != http.StatusOK {
		t.Fatalf("a valid session: got %d, want 200", got)
	}
	changed := "B" + valid[1:] // moves the end far into the future
	for name, value := range map[string]string{
		"expired": sign(time.Now().Add(-time.Second)), "changed": changed, "cut short": valid[:40], "empty": "", "not base64": "!!",
	} {
		if got := statusWith(s, treePath, &http.Cookie{Name: sessionCookie, Value: value}, ""); got != http.StatusUnauthorized {
			t.Errorf("%s: got %d, want 401", name, got)
		}
	}
}

func TestSignInAndOut(t *testing.T) {
	s, _ := newSessionServer(t, rootKey)
	for _, key := range []string{"", "wrong"} {
		rec := request(t, s.Handler(), "POST", "/api/v1/session", key, nil, nil)
		if rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
			t.Errorf("signing in with %q: got %d, %v", key, rec.Code, rec.Result().Cookies())
		}
	}
	rec := request(t, s.Handler(), "DELETE", "/api/v1/session", "", nil, nil)
	if cookies := rec.Result().Cookies(); rec.Code != http.StatusNoContent || len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Errorf("signing out: got %d, %v", rec.Code, cookies)
	}

	open, _ := newSessionServer(t, "")
	if rec := request(t, open.Handler(), "POST", "/api/v1/session", "", nil, nil); rec.Code != http.StatusConflict {
		t.Errorf("signing in without PUNK_API_KEY: got %d, want 409", rec.Code)
	}
	if rec := request(t, open.Handler(), "GET", "/api/v1/session", "", nil, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "expires_at") {
		t.Errorf("session without PUNK_API_KEY: got %d %s", rec.Code, rec.Body)
	}
}
