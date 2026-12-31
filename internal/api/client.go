package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
)

// Client is a typed HTTP client for the punkd REST API.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// clientTimeout bounds each request. A free host that puts punkd to sleep, such
// as Render, takes about a minute to wake it, and the first request waits for that.
const clientTimeout = 90 * time.Second

// NewClient creates a new punkd HTTP API client.
func NewClient(baseURL, apiKey string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: clientTimeout}
	}
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiKey:     strings.TrimSpace(apiKey),
		httpClient: httpClient,
	}
}

// Health checks punkd's GET /healthz liveness probe.
func (c *Client) Health(ctx context.Context) error {
	return c.checkProbe(ctx, "/healthz")
}

// Ready checks punkd's GET /readyz readiness probe.
func (c *Client) Ready(ctx context.Context) error {
	return c.checkProbe(ctx, "/readyz")
}

// Version returns the version of punkd. One older than v0.4.0 can't tell, which
// is domain.ErrNotFound.
func (c *Client) Version(ctx context.Context) (string, error) {
	var resp struct {
		Version string `json:"version"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/version", nil, nil, &resp)
	return resp.Version, err
}

func (c *Client) checkProbe(ctx context.Context, path string) error {
	var resp struct {
		Status string `json:"status"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return err
	}
	if resp.Status != "ok" {
		return fmt.Errorf("unexpected %s status %q", path, resp.Status)
	}
	return nil
}

func (c *Client) UpsertCompany(ctx context.Context, slug, name string) (*domain.Company, error) {
	return call[domain.Company](ctx, c, http.MethodPost, "/api/v1/companies", slugNameReq{Slug: slug, Name: name}, nil)
}

func (c *Client) ListCompanies(ctx context.Context) ([]domain.Company, error) {
	var resp struct {
		Companies []domain.Company `json:"companies"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/companies", nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Companies, nil
}

func (c *Client) UpsertUnit(ctx context.Context, companySlug, slug, name string) (*domain.Unit, error) {
	path, err := companyPath(companySlug, "/units")
	if err != nil {
		return nil, err
	}
	return call[domain.Unit](ctx, c, http.MethodPost, path, slugNameReq{Slug: slug, Name: name}, nil)
}

func (c *Client) ListUnits(ctx context.Context, companySlug string) ([]domain.Unit, error) {
	path, err := companyPath(companySlug, "/units")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Units []domain.Unit `json:"units"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Units, nil
}

func (c *Client) UpsertTeam(ctx context.Context, companySlug, unitSlug, slug, name string) (*domain.Team, error) {
	path, err := companyPath(companySlug, "/teams")
	if err != nil {
		return nil, err
	}
	return call[domain.Team](ctx, c, http.MethodPost, path, slugNameReq{Slug: slug, Name: name, UnitSlug: unitSlug}, nil)
}

func (c *Client) ListTeams(ctx context.Context, companySlug string) ([]domain.Team, error) {
	path, err := companyPath(companySlug, "/teams")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Teams []domain.Team `json:"teams"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Teams, nil
}

func (c *Client) UpsertFunction(ctx context.Context, companySlug, slug, name string) (*domain.Function, error) {
	path, err := companyPath(companySlug, "/functions")
	if err != nil {
		return nil, err
	}
	return call[domain.Function](ctx, c, http.MethodPost, path, slugNameReq{Slug: slug, Name: name}, nil)
}

func (c *Client) ListFunctions(ctx context.Context, companySlug string) ([]domain.Function, error) {
	path, err := companyPath(companySlug, "/functions")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Functions []domain.Function `json:"functions"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Functions, nil
}

func (c *Client) GetOrgHierarchy(ctx context.Context, companySlug string) (*domain.OrgHierarchy, error) {
	path, err := companyPath(companySlug, "/org")
	if err != nil {
		return nil, err
	}
	return call[domain.OrgHierarchy](ctx, c, http.MethodGet, path, nil, nil)
}

func (c *Client) StoreFact(ctx context.Context, input domain.StoreFactInput) (*domain.StoreFactResult, error) {
	return call[domain.StoreFactResult](ctx, c, http.MethodPost, "/api/v1/facts", input, nil)
}

func (c *Client) SearchFacts(ctx context.Context, input domain.SearchFactsInput) ([]domain.ScoredFact, error) {
	var resp struct {
		Results []domain.ScoredFact `json:"results"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/facts/search", input, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// scopeQuery names the scope that a list is of. See listCaller.
func scopeQuery(caller domain.CallerContext, t domain.ScopeType) url.Values {
	q := url.Values{}
	for name, value := range map[string]string{
		"company": caller.CompanySlug, "team": caller.TeamSlug, "unit": caller.UnitSlug, "function": caller.FunctionSlug, "scope_type": string(t),
	} {
		if value != "" {
			q.Set(name, value)
		}
	}
	return q
}

func (c *Client) ListFacts(ctx context.Context, input domain.ListFactsInput) ([]domain.Fact, error) {
	q := scopeQuery(input.Context, input.ScopeType)
	if input.Tag != "" {
		q.Set("tag", input.Tag)
	}
	if input.Limit > 0 {
		q.Set("limit", strconv.Itoa(input.Limit))
	}
	if input.Offset > 0 {
		q.Set("offset", strconv.Itoa(input.Offset))
	}
	path := "/api/v1/facts"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var resp struct {
		Facts []domain.Fact `json:"facts"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &input.Context, &resp); err != nil {
		return nil, err
	}
	return resp.Facts, nil
}

// Attention lists the facts of one scope that someone should verify, replace, or archive.
func (c *Client) Attention(ctx context.Context, input domain.AttentionInput) (*domain.AttentionResult, error) {
	q := scopeQuery(input.Context, input.ScopeType)
	if input.Reason != "" {
		q.Set("reason", string(input.Reason))
	}
	if input.Limit > 0 {
		q.Set("limit", strconv.Itoa(input.Limit))
	}
	if input.MinSimilarity != nil {
		q.Set("min_similarity", strconv.FormatFloat(*input.MinSimilarity, 'g', -1, 64))
	}
	if input.After != "" {
		q.Set("after", input.After)
	}
	path := "/api/v1/facts/attention"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return call[domain.AttentionResult](ctx, c, http.MethodGet, path, nil, &input.Context)
}

// GetFact fetches a fact of the caller's company by UUID.
func (c *Client) GetFact(ctx context.Context, caller domain.CallerContext, id uuid.UUID) (*domain.Fact, error) {
	path := factPath(caller, id, "")
	return call[domain.Fact](ctx, c, http.MethodGet, path, nil, &caller)
}

// ArchiveFact archives a fact of the caller's company by UUID.
func (c *Client) ArchiveFact(ctx context.Context, caller domain.CallerContext, id uuid.UUID) error {
	return c.doJSON(ctx, http.MethodPost, factPath(caller, id, "/archive"), nil, &caller, nil)
}

// VerifyFact records that a fact of the caller's company was checked and still holds.
func (c *Client) VerifyFact(ctx context.Context, id uuid.UUID, input domain.VerifyFactInput) (*domain.Fact, error) {
	return call[domain.Fact](ctx, c, http.MethodPost, "/api/v1/facts/"+id.String()+"/verify", input, nil)
}

// SetSummary gives a fact of the caller's company that has no summary one.
func (c *Client) SetSummary(ctx context.Context, id uuid.UUID, input domain.SetSummaryInput) (*domain.Fact, error) {
	return call[domain.Fact](ctx, c, http.MethodPost, "/api/v1/facts/"+id.String()+"/summary", input, nil)
}

// ListProposals lists the facts of the caller's company that wait for review.
func (c *Client) ListProposals(ctx context.Context, input domain.ListProposalsInput) ([]domain.Fact, error) {
	q := url.Values{}
	if input.Limit > 0 {
		q.Set("limit", strconv.Itoa(input.Limit))
	}
	if input.Offset > 0 {
		q.Set("offset", strconv.Itoa(input.Offset))
	}
	var resp struct {
		Facts []domain.Fact `json:"facts"`
	}
	if err := c.doJSON(ctx, http.MethodGet, withCompany("/api/v1/proposals", input.Context, q), nil, &input.Context, &resp); err != nil {
		return nil, err
	}
	return resp.Facts, nil
}

// ApproveFact publishes a fact that waits for review.
func (c *Client) ApproveFact(ctx context.Context, caller domain.CallerContext, id uuid.UUID) (*domain.Fact, error) {
	return c.reviewFact(ctx, caller, id, "/approve")
}

// RejectFact archives a fact that waits for review.
func (c *Client) RejectFact(ctx context.Context, caller domain.CallerContext, id uuid.UUID) (*domain.Fact, error) {
	return c.reviewFact(ctx, caller, id, "/reject")
}

func (c *Client) reviewFact(ctx context.Context, caller domain.CallerContext, id uuid.UUID, action string) (*domain.Fact, error) {
	path := withCompany("/api/v1/proposals/"+id.String()+action, caller, nil)
	return call[domain.Fact](ctx, c, http.MethodPost, path, nil, &caller)
}

// CreateKey creates a named API key and returns it with its secret.
func (c *Client) CreateKey(ctx context.Context, input domain.CreateKeyInput) (*domain.CreatedKey, error) {
	return call[domain.CreatedKey](ctx, c, http.MethodPost, "/api/v1/keys", input, nil)
}

// ListKeys lists every named API key, revoked ones included.
func (c *Client) ListKeys(ctx context.Context) ([]domain.APIKey, error) {
	var resp struct {
		Keys []domain.APIKey `json:"keys"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/keys", nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Keys, nil
}

// RevokeKey revokes a named API key.
func (c *Client) RevokeKey(ctx context.Context, name string) (*domain.APIKey, error) {
	name, err := domain.ParseKeyName(name)
	if err != nil {
		return nil, err
	}
	return call[domain.APIKey](ctx, c, http.MethodPost, "/api/v1/keys/"+name+"/revoke", nil, nil)
}

// companyPath builds /api/v1/companies/{company}<suffix>, rejecting a blank
// company slug as ErrInvalidInput so Client matches Service instead of sending
// /api/v1/companies//... (which ServeMux turns into a 404).
func companyPath(companySlug, suffix string) (string, error) {
	slug := strings.TrimSpace(companySlug)
	if slug == "" {
		return "", fmt.Errorf("company slug is required: %w", domain.ErrInvalidInput)
	}
	return "/api/v1/companies/" + url.PathEscape(slug) + suffix, nil
}

// factPath is the URL of one fact (plus suffix), naming the caller's company
// in the query so the server can confine the lookup to it.
func factPath(caller domain.CallerContext, id uuid.UUID, suffix string) string {
	return withCompany("/api/v1/facts/"+id.String()+suffix, caller, nil)
}

// withCompany adds a query of q and the caller's company, if any, to path.
func withCompany(path string, caller domain.CallerContext, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	if company := strings.TrimSpace(caller.CompanySlug); company != "" {
		q.Set("company", company)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

// call sends a request like doJSON and returns the response decoded as a T.
func call[T any](ctx context.Context, c *Client, method, path string, body any, caller *domain.CallerContext) (*T, error) {
	var out T
	if err := c.doJSON(ctx, method, path, body, caller, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// maxAnswer is the most bytes of an answer that the client reads.
const maxAnswer = 4 << 20

// doJSON sends a request and decodes the JSON response into out. caller, when
// set, goes in X-Punk-* headers; requests whose JSON body already carries the
// caller context pass nil, since the server prefers the body's fields anyway
// and headers cannot carry every value the body can.
func (c *Client) doJSON(ctx context.Context, method, path string, body any, caller *domain.CallerContext, out any) error {
	_, err := c.send(ctx, method, path, body, caller, nil, out)
	return err
}

// send is doJSON with more headers, and returns the status too.
func (c *Client) send(ctx context.Context, method, path string, body any, caller *domain.CallerContext, header http.Header, out any) (int, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	maps.Copy(req.Header, header)
	if caller != nil {
		SetContextHeaders(req.Header, *caller)
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return 0, err
	}

	if resp.StatusCode >= 400 {
		var errResp struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errResp)
		msg := errResp.Error
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return resp.StatusCode, statusError(resp.StatusCode, msg)
	}
	if len(raw) > maxAnswer {
		return resp.StatusCode, fmt.Errorf("the answer from punkd is over %d MiB; if you can set a limit, try a lower one", maxAnswer>>20)
	}

	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// statusError is the error for a failed response, matching the domain error that caused it.
func statusError(status int, msg string) error {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %s", domain.ErrInvalidInput, msg)
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %s", domain.ErrUnauthorized, msg)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s", domain.ErrForbidden, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", domain.ErrNotFound, msg)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", domain.ErrConflict, msg)
	default:
		return fmt.Errorf("punkd HTTP %d: %s", status, msg)
	}
}
