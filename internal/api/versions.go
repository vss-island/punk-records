package api

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/vss-island/punk-records/internal/domain"
)

// handleFactVersions sends the company's version as the ETag, so a client whose
// copy is up to date gets 304 and no body.
func (s *Server) handleFactVersions(w http.ResponseWriter, r *http.Request) error {
	versions, err := s.as(r).FactVersions(r.Context(), factCaller(r))
	if err != nil {
		return err
	}
	w.Header().Set("ETag", entityTag(versions.Version))
	// Only this caller may keep it, and has to ask each time whether it still holds.
	w.Header().Set("Cache-Control", "private, no-cache")
	if matchesTag(r.Header.Values("If-None-Match"), entityTag(versions.Version)) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	writeJSON(w, http.StatusOK, versions)
	return nil
}

func entityTag(version string) string { return `"` + version + `"` }

// anyTag matches one entity tag. There may be commas inside the quotes.
var anyTag = regexp.MustCompile(`"[^"]*"`)

// matchesTag reports whether an If-None-Match header names tag. A proxy that
// compresses answers may have marked it as weak, which makes no difference here.
func matchesTag(headers []string, tag string) bool {
	for _, header := range headers {
		if strings.TrimSpace(header) == "*" || slices.Contains(anyTag.FindAllString(header, -1), tag) {
			return true
		}
	}
	return false
}

func (s *Server) handleCheckFacts(w http.ResponseWriter, r *http.Request) error {
	var req domain.CheckFactsInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	req.Context = ContextFromHeaders(r).Merge(req.Context)
	facts, err := s.as(r).CheckFacts(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"facts": facts})
	return nil
}

// FactVersions returns the versions of the facts of the caller's company, or nil
// if the one for all of them is still known. Leave known empty to always get them.
func (c *Client) FactVersions(ctx context.Context, caller domain.CallerContext, known string) (*domain.FactVersions, error) {
	header := http.Header{}
	if known != "" {
		header.Set("If-None-Match", entityTag(known))
	}
	var out domain.FactVersions
	status, err := c.send(ctx, http.MethodGet, withCompany("/api/v1/facts/versions", caller, nil), nil, &caller, header, &out)
	if err != nil || status == http.StatusNotModified {
		return nil, err
	}
	return &out, nil
}

// CheckFacts returns the state of each of the given facts, at most domain.MaxCheckedFacts.
func (c *Client) CheckFacts(ctx context.Context, input domain.CheckFactsInput) ([]domain.CheckedFact, error) {
	var resp struct {
		Facts []domain.CheckedFact `json:"facts"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/facts/check", input, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Facts, nil
}
