package api

import (
	"embed"
	"net/http"
	"path"
)

// webFiles are the pages to create keys in a browser (ADR-0034).
//
//go:embed web
var webFiles embed.FS

// contentSecurityPolicy lets a page run and load only punkd's own files, and
// send requests only to punkd. Without form-action, a script that fails to load
// would let the browser put a typed key in the URL.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (s *Server) pageRoutes() {
	for pattern, name := range map[string]string{
		"GET /keys":            "keys.html",
		"GET /join":            "join.html",
		"GET /pages/keys.js":   "keys.js",
		"GET /pages/join.js":   "join.js",
		"GET /pages/shared.js": "shared.js",
		"GET /pages/style.css": "style.css",
	} {
		s.mux.HandleFunc(pattern, s.handlePage(name))
	}
}

var pageTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
}

func (s *Server) handlePage(name string) http.HandlerFunc {
	content, err := webFiles.ReadFile("web/" + name)
	if err != nil {
		panic(err) // a file missing from the build
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		if s.apiKey == "" {
			http.Error(w, "punkd runs without authentication, so there are no keys to create. Set PUNK_API_KEY on punkd first.", http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Type", pageTypes[path.Ext(name)])
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(content)
	}
}
