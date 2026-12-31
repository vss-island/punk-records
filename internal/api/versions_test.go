package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

func TestFactVersionsOverHTTP(t *testing.T) {
	const rootKey = "root-key"
	h := newInviteServer(t, rootKey, io.Discard)
	const path = "/api/v1/facts/versions?company=acme"

	var versions domain.FactVersions
	rec := request(t, h, "GET", path, rootKey, nil, &versions)
	tag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || versions.Company != "acme" || len(versions.Scopes) == 0 || tag != `"`+versions.Version+`"` {
		t.Fatalf("got %d, ETag %s, %s", rec.Code, tag, rec.Body)
	}

	get := func(key string, known ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		for _, k := range known {
			req.Header.Add("If-None-Match", k)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, known := range [][]string{{tag}, {"W/" + tag}, {`"x", ` + tag}, {`"x"`, tag}, {"*"}} {
		if rec := get(rootKey, known...); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || rec.Header().Get("ETag") != tag {
			t.Errorf("%q: got %d, %s; want 304 and no body", known, rec.Code, rec.Body)
		}
	}
	for _, known := range []string{`"x"`, `"x,*,y"`, versions.Version, ""} {
		if rec := get(rootKey, known); rec.Code != http.StatusOK {
			t.Errorf("%q: got %d, want 200", known, rec.Code)
		}
	}
	if rec := get("wrong", tag); rec.Code != http.StatusUnauthorized {
		t.Errorf("a wrong key: got %d, want 401", rec.Code)
	}

	var checked struct{ Facts []domain.CheckedFact }
	id := uuid.New()
	in := domain.CheckFactsInput{Context: domain.CallerContext{CompanySlug: "acme"}, IDs: []uuid.UUID{id}}
	if rec := request(t, h, "POST", "/api/v1/facts/check", rootKey, in, &checked); rec.Code != http.StatusOK || len(checked.Facts) != 1 || checked.Facts[0] != (domain.CheckedFact{ID: id, State: domain.StateMissing}) {
		t.Errorf("got %d, %s", rec.Code, rec.Body)
	}
	if rec := request(t, h, "POST", "/api/v1/facts/check", "", in, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no key: got %d, want 401", rec.Code)
	}
}
