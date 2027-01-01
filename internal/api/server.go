// Package api is the REST API of punkd: its HTTP server and a typed client.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/service"
	"github.com/vss-island/punk-records/internal/version"
)

const maxRequestBodyBytes = 2 << 20

var errRequestBodyTooLarge = errors.New("request body too large")

// ServerOption configures optional HTTP server behavior.
type ServerOption func(*Server)

// WithLogger sets the structured logger used for 5xx errors, readiness failures, and panic recovery.
func WithLogger(logger *slog.Logger) ServerOption {
	return func(s *Server) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithReadinessCheck registers a dependency probe (such as a database Ping) for GET /readyz.
func WithReadinessCheck(check func(context.Context) error) ServerOption {
	return func(s *Server) {
		s.readyCheck = check
	}
}

// Server exposes the HTTP REST API (and optional /mcp Streamable HTTP handler) for the fact store.
type Server struct {
	svc        *service.Service
	apiKey     string
	mcpHandler http.Handler
	logger     *slog.Logger
	readyCheck func(context.Context) error
	mux        *http.ServeMux
	sessionKey func() ([]byte, error)
}

// NewServer constructs an HTTP Server with an optional /mcp handler. With an
// apiKey, every API and /mcp request needs that key or a named one (ADR-0021);
// without, anyone may do everything.
func NewServer(svc *service.Service, apiKey string, mcpHandler http.Handler, opts ...ServerOption) *Server {
	s := &Server{
		svc:        svc,
		apiKey:     strings.TrimSpace(apiKey),
		mcpHandler: mcpHandler,
		logger:     slog.Default(),
		mux:        http.NewServeMux(),
	}
	s.sessionKey = sync.OnceValues(func() ([]byte, error) { return deriveSessionKey(s.apiKey) })
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	s.routes()
	return s
}

// Handler returns the root http.Handler with panic recovery and authentication middleware applied.
func (s *Server) Handler() http.Handler {
	return s.recoverPanic(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /readyz", s.handleReady)

	s.route("GET /api/v1/version", s.handleVersion)

	s.route("POST /api/v1/companies", s.handleUpsertCompany)
	s.readRoute("GET /api/v1/companies", s.handleListCompanies)

	s.route("POST /api/v1/companies/{company}/units", s.handleUpsertUnit)
	s.route("GET /api/v1/companies/{company}/units", s.handleListUnits)

	s.route("POST /api/v1/companies/{company}/teams", s.handleUpsertTeam)
	s.route("GET /api/v1/companies/{company}/teams", s.handleListTeams)

	s.route("POST /api/v1/companies/{company}/functions", s.handleUpsertFunction)
	s.route("GET /api/v1/companies/{company}/functions", s.handleListFunctions)

	s.route("GET /api/v1/companies/{company}/org", s.handleGetOrgHierarchy)

	s.route("POST /api/v1/facts", s.handleStoreFact)
	s.route("POST /api/v1/facts/batch", s.handleStoreFacts)
	s.route("POST /api/v1/reembed", s.handleReembed)
	s.route("POST /api/v1/facts/search", s.handleSearchFacts)
	s.route("GET /api/v1/facts", s.handleListFacts)
	s.route("GET /api/v1/facts/attention", s.handleAttention)
	s.readRoute("GET /api/v1/facts/tree", s.handleFactTree)
	s.route("GET /api/v1/facts/versions", s.handleFactVersions)
	s.route("POST /api/v1/facts/check", s.handleCheckFacts)
	s.readRoute("GET /api/v1/facts/{id}", s.handleGetFact)
	s.route("POST /api/v1/facts/{id}/archive", s.handleArchiveFact)
	s.route("POST /api/v1/facts/{id}/verify", s.handleVerifyFact)
	s.route("POST /api/v1/facts/{id}/summary", s.handleSetSummary)

	s.route("GET /api/v1/proposals", s.handleListProposals)
	s.route("POST /api/v1/proposals/{id}/approve", s.handleReview((*service.Service).ApproveFact))
	s.route("POST /api/v1/proposals/{id}/reject", s.handleReview((*service.Service).RejectFact))

	s.route("POST /api/v1/keys", s.handleCreateKey)
	s.route("GET /api/v1/keys", s.handleListKeys)
	s.route("POST /api/v1/keys/{name}/revoke", s.handleRevokeKey)

	s.route("POST /api/v1/invites", s.handleCreateInvite)
	s.route("GET /api/v1/invites", s.handleListInvites)
	s.route("POST /api/v1/invites/{id}/cancel", s.handleCancelInvite)
	// Whoever has an invite has no key yet. The code in the body is the proof.
	s.publicRoute("POST /api/v1/invites/look-up", s.handleLookUpInvite)
	s.publicRoute("POST /api/v1/invites/use", s.handleUseInvite)

	s.route("POST /api/v1/session", s.handleSignIn)
	s.readRoute("GET /api/v1/session", s.handleGetSession)
	s.publicRoute("DELETE /api/v1/session", s.handleSignOut)

	s.pageRoutes()

	if s.mcpHandler != nil {
		s.mux.Handle("/mcp", s.requireAuth(s.mcpHandler))
	}
}

// handlerFunc handles an API request. It either writes the response and returns
// nil, or writes nothing and returns the error for the client.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// route registers h for requests that pass authentication.
func (s *Server) route(pattern string, h handlerFunc) {
	s.mux.Handle(pattern, s.requireAuth(s.handler(h)))
}

// readRoute is route for what /facts reads, which a browser's session may too.
// h must not change anything.
func (s *Server) readRoute(pattern string, h handlerFunc) {
	s.mux.Handle(pattern, s.requireAuthBy(s.authenticateReader, s.handler(func(w http.ResponseWriter, r *http.Request) error {
		// Unlike for a request with a key, a cache could store the answer to one with a cookie.
		w.Header().Set("Cache-Control", "no-store")
		return h(w, r)
	})))
}

// publicRoute registers h for requests from anyone, so h has to check them.
func (s *Server) publicRoute(pattern string, h handlerFunc) {
	s.mux.Handle(pattern, s.handler(h))
}

func (s *Server) handler(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			s.respondError(w, r, err)
		}
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleVersion needs a key if punkd has any, unlike the probes, so that
// strangers can't look up which release it runs.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]string{"version": version.Short()})
	return nil
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.readyCheck != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.readyCheck(ctx); err != nil {
			s.logger.ErrorContext(r.Context(), "readiness check failed", "error", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type slugNameReq struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	UnitSlug string `json:"unit_slug,omitempty"`
}

func (s *Server) handleUpsertCompany(w http.ResponseWriter, r *http.Request) error {
	var req slugNameReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	co, err := s.as(r).UpsertCompany(r.Context(), req.Slug, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, co)
	return nil
}

func (s *Server) handleListCompanies(w http.ResponseWriter, r *http.Request) error {
	cos, err := s.as(r).ListCompanies(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": cos})
	return nil
}

func (s *Server) handleUpsertUnit(w http.ResponseWriter, r *http.Request) error {
	var req slugNameReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	u, err := s.as(r).UpsertUnit(r.Context(), r.PathValue("company"), req.Slug, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, u)
	return nil
}

func (s *Server) handleListUnits(w http.ResponseWriter, r *http.Request) error {
	units, err := s.as(r).ListUnits(r.Context(), r.PathValue("company"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"units": units})
	return nil
}

func (s *Server) handleUpsertTeam(w http.ResponseWriter, r *http.Request) error {
	var req slugNameReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	team, err := s.as(r).UpsertTeam(r.Context(), r.PathValue("company"), req.UnitSlug, req.Slug, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, team)
	return nil
}

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) error {
	teams, err := s.as(r).ListTeams(r.Context(), r.PathValue("company"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": teams})
	return nil
}

func (s *Server) handleUpsertFunction(w http.ResponseWriter, r *http.Request) error {
	var req slugNameReq
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	fn, err := s.as(r).UpsertFunction(r.Context(), r.PathValue("company"), req.Slug, req.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, fn)
	return nil
}

func (s *Server) handleListFunctions(w http.ResponseWriter, r *http.Request) error {
	funcs, err := s.as(r).ListFunctions(r.Context(), r.PathValue("company"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"functions": funcs})
	return nil
}

func (s *Server) handleGetOrgHierarchy(w http.ResponseWriter, r *http.Request) error {
	org, err := s.as(r).GetOrgHierarchy(r.Context(), r.PathValue("company"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, org)
	return nil
}

func (s *Server) handleStoreFact(w http.ResponseWriter, r *http.Request) error {
	var req domain.StoreFactInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	req.Context = ContextFromHeaders(r).Merge(req.Context)
	res, err := s.as(r).StoreFact(r.Context(), req)
	if err != nil {
		return err
	}
	status := http.StatusCreated
	if res.Deduplicated {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
	return nil
}

func (s *Server) handleSearchFacts(w http.ResponseWriter, r *http.Request) error {
	var req domain.SearchFactsInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	req.Context = ContextFromHeaders(r).Merge(req.Context)
	results, err := s.as(r).SearchFacts(r.Context(), req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
	return nil
}

// pathID parses the {id} of the request's path.
func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, domain.ErrInvalidInput
	}
	return id, nil
}

// pageParams reads the limit and offset query parameters, 0 if not given.
func pageParams(q url.Values) (limit, offset int, err error) {
	for name, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if raw := q.Get(name); raw != "" {
			if *dst, err = strconv.Atoi(raw); err != nil {
				return 0, 0, domain.ErrInvalidInput
			}
		}
	}
	return limit, offset, nil
}

// listCaller is who asks for a list of one scope, which the URL can name.
func listCaller(r *http.Request) domain.CallerContext {
	q := r.URL.Query()
	return ContextFromHeaders(r).Merge(domain.CallerContext{
		CompanySlug:  q.Get("company"),
		TeamSlug:     q.Get("team"),
		UnitSlug:     q.Get("unit"),
		FunctionSlug: q.Get("function"),
	})
}

func (s *Server) handleListFacts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, offset, err := pageParams(q)
	if err != nil {
		return err
	}

	facts, err := s.as(r).ListFacts(r.Context(), domain.ListFactsInput{
		Context:   listCaller(r),
		ScopeType: domain.ScopeType(q.Get("scope_type")),
		Tag:       q.Get("tag"),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"facts": facts})
	return nil
}

func (s *Server) handleGetFact(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	fact, err := s.as(r).GetFact(r.Context(), factCaller(r), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, fact)
	return nil
}

func (s *Server) handleArchiveFact(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.as(r).ArchiveFact(r.Context(), factCaller(r), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "archived"})
	return nil
}

func (s *Server) handleVerifyFact(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req domain.VerifyFactInput
	// Everything in the body is optional, so an empty one is fine too.
	if err := decodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	req.Context = factCaller(r).Merge(req.Context)
	fact, err := s.as(r).VerifyFact(r.Context(), id, req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, fact)
	return nil
}

func (s *Server) handleSetSummary(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req domain.SetSummaryInput
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	req.Context = factCaller(r).Merge(req.Context)
	fact, err := s.as(r).SetSummary(r.Context(), id, req)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, fact)
	return nil
}

// factCaller is the caller context of a request for one fact by ID: the
// company comes from the `company` query parameter, else X-Punk-Company.
func factCaller(r *http.Request) domain.CallerContext {
	return ContextFromHeaders(r).Merge(domain.CallerContext{CompanySlug: r.URL.Query().Get("company")})
}

// SetContextHeaders writes non-empty fields of caller onto h as X-Punk-* HTTP
// headers, skipping any value that is not a valid header value.
// It is the inverse of ContextFromHeaders.
func SetContextHeaders(h http.Header, caller domain.CallerContext) {
	for _, kv := range []struct{ key, val string }{
		{"X-Punk-Company", caller.CompanySlug},
		{"X-Punk-Team", caller.TeamSlug},
		{"X-Punk-Unit", caller.UnitSlug},
		{"X-Punk-Function", caller.FunctionSlug},
		{"X-Punk-User", caller.User},
		{"X-Punk-Session-ID", caller.SessionID},
		{"X-Punk-Agent", caller.Agent},
	} {
		if v := strings.TrimSpace(kv.val); v != "" && validHeaderValue(v) {
			h.Set(kv.key, v)
		}
	}
}

// validHeaderValue reports whether net/http will send v as a header value: no
// control characters other than tab. A free-text field such as User may hold
// others (say, a newline); SetContextHeaders leaves it out rather than make
// the request fail before it is sent.
func validHeaderValue(v string) bool {
	for i := range len(v) {
		if b := v[i]; (b < ' ' && b != '\t') || b == 0x7f {
			return false
		}
	}
	return true
}

// ContextFromHeaders extracts optional organizational context from X-Punk-* HTTP headers.
func ContextFromHeaders(r *http.Request) domain.CallerContext {
	return domain.CallerContext{
		CompanySlug:  strings.TrimSpace(r.Header.Get("X-Punk-Company")),
		TeamSlug:     strings.TrimSpace(r.Header.Get("X-Punk-Team")),
		UnitSlug:     strings.TrimSpace(r.Header.Get("X-Punk-Unit")),
		FunctionSlug: strings.TrimSpace(r.Header.Get("X-Punk-Function")),
		User:         strings.TrimSpace(r.Header.Get("X-Punk-User")),
		SessionID:    strings.TrimSpace(r.Header.Get("X-Punk-Session-ID")),
		Agent:        strings.TrimSpace(r.Header.Get("X-Punk-Agent")),
	}
}

type responseRecorder struct {
	http.ResponseWriter
	wroteHeader bool
}

func (rw *responseRecorder) WriteHeader(code int) {
	// 1xx informational responses (such as 103 Early Hints) do not commit the
	// response, except 101 Switching Protocols, after which the connection
	// belongs to another protocol.
	if code >= 200 || code == http.StatusSwitchingProtocols {
		rw.wroteHeader = true
	}
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseRecorder) Write(p []byte) (int, error) {
	rw.wroteHeader = true
	return rw.ResponseWriter.Write(p)
}

func (rw *responseRecorder) Flush() {
	if fl, ok := rw.ResponseWriter.(http.Flusher); ok {
		rw.wroteHeader = true
		fl.Flush()
	}
}

func (rw *responseRecorder) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// isAbortHandler reports whether a recovered panic value is http.ErrAbortHandler.
func isAbortHandler(v any) bool {
	err, ok := v.(error)
	return ok && errors.Is(err, http.ErrAbortHandler)
}

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &responseRecorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				// net/http uses ErrAbortHandler to abort a response silently.
				if isAbortHandler(v) {
					panic(v)
				}
				s.logger.ErrorContext(r.Context(), "http handler panic recovered",
					"method", r.Method,
					"path", r.URL.Path,
					"panic", v,
					"stack", string(debug.Stack()),
				)
				if rec.wroteHeader {
					// The response has started, so a 500 can no longer be sent.
					// Abort the connection rather than let net/http finish a
					// truncated response as if it were complete.
					panic(http.ErrAbortHandler)
				}
				writeJSON(rec, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

func unwrapResponseWriter(w http.ResponseWriter) http.ResponseWriter {
	for {
		unwrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return w
		}
		w = unwrapper.Unwrap()
	}
}

// decodeJSON decodes the request's body, a single JSON value, into dst.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(unwrapResponseWriter(w), r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return bodyError(err, errors.Join(domain.ErrInvalidInput, err))
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return bodyError(err, fmt.Errorf("request body must contain a single JSON value: %w", domain.ErrInvalidInput))
	}
	return nil
}

// bodyError is the error for a body that failed to decode with err: that it is
// too large, if that is why, or else otherwise.
func bodyError(err, otherwise error) error {
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return fmt.Errorf("request body exceeds %d bytes: %w", tooLarge.Limit, errRequestBodyTooLarge)
	}
	return otherwise
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func statusForError(err error) int {
	switch {
	case errors.Is(err, errRequestBodyTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusBadRequest
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, domain.ErrEmbeddingFailed):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func (s *Server) respondError(w http.ResponseWriter, r *http.Request, err error) {
	s.logServerError(r, err)
	writeError(w, err)
}

// IsServerFailure reports whether err is punkd's failure, which belongs in the
// log, rather than the caller's mistake or a caller that gave up. A provider's
// own cancellation counts: PublicError sends its reader to the log.
func IsServerFailure(ctx context.Context, err error) bool {
	if statusForError(err) < http.StatusInternalServerError || ctx.Err() != nil {
		return false
	}
	return !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrEmbeddingFailed)
}

// logServerError logs err if it is punkd's failure rather than the caller's.
func (s *Server) logServerError(r *http.Request, err error) {
	if IsServerFailure(r.Context(), err) {
		s.logger.ErrorContext(r.Context(), "internal api error",
			"method", r.Method,
			"path", r.URL.Path,
			"error", err,
		)
	}
}

func writeError(w http.ResponseWriter, err error) {
	status, msg := PublicError(err)
	writeJSON(w, status, map[string]string{"error": msg})
}

// PublicError is the status and message a client gets for err.
func PublicError(err error) (status int, msg string) {
	status, msg = statusForError(err), err.Error()
	// The details of a server-side failure go to the log only.
	switch status {
	case http.StatusInternalServerError:
		msg = "internal server error"
	case http.StatusServiceUnavailable:
		msg = "the embedding provider can't be reached, refused the request, or returned an unusable vector; punkd's log says why"
	}
	return status, msg
}
