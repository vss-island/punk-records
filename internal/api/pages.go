package api

import (
	"embed"
	"net/http"
	"path"
)

// webFiles are the pages to create keys (ADR-0034) and to look at facts
// (ADR-0035) in a browser.
//
//go:embed web
var webFiles embed.FS

// contentSecurityPolicy lets a page run and load only punkd's own files, and
// send requests only to punkd. Without form-action, a script that fails to load
// would let the browser put a typed key in the URL.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (s *Server) pageRoutes() {
	for pattern, name := range map[string]string{
		"GET /facts":               "facts.html",
		"GET /pages/facts.js":      "facts.js",
		"GET /pages/facts.css":     "facts.css",
		"GET /pages/format.js":     "format.js",
		"GET /pages/shared.js":     "shared.js",
		"GET /pages/style.css":     "style.css",
		"GET /pages/anybody.woff2": "anybody.woff2",
		"GET /pages/geist.woff2":   "geist.woff2",
	} {
		s.mux.HandleFunc(pattern, handlePage(name))
	}
	for pattern, name := range map[string]string{
		"GET /keys":          "keys.html",
		"GET /join":          "join.html",
		"GET /pages/keys.js": "keys.js",
		"GET /pages/join.js": "join.js",
	} {
		s.mux.HandleFunc(pattern, s.needsKeys(handlePage(name)))
	}
}

var pageTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".woff2": "font/woff2",
}

// needsKeys serves the pages that create keys, which mean nothing without authentication.
func (s *Server) needsKeys(page http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.apiKey == "" {
			http.Error(w, "punkd runs without authentication, so there are no keys to create. Set PUNK_API_KEY on punkd first.", http.StatusNotFound)
			return
		}
		page(w, r)
	}
}

func handlePage(name string) http.HandlerFunc {
	content, err := webFiles.ReadFile("web/" + name)
	if err != nil {
		panic(err) // a file missing from the build
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", pageTypes[path.Ext(name)])
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Cache-Control", "no-store")
		if path.Ext(name) == ".woff2" {
			h.Set("Cache-Control", "public, max-age=86400")
		}
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(content)
	}
}
