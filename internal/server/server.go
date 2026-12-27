// Package server builds Nando's HTTP API.
package server

import (
	"net/http"
	"slices"
	"strings"

	"github.com/feriosch/nando-server/internal/core"
)

// Config is what the HTTP API needs to know about its environment.
type Config struct {
	// AllowedOrigins are the web app origins that may call the API with credentials.
	AllowedOrigins []string
	// LearningOrigin is the lesson pages', which may call only /api/courses/ (ADR 0024). Optional.
	LearningOrigin string
	// Core signs the Owner in and guards every /api/ route. Nil serves only
	// /health, for tests of the API's plumbing.
	Core *core.Core
	// Modules add their routes under /api/<module>/, behind Core's Session.
	Modules []Module
}

// Module is what the API needs from a Module: its routes.
type Module interface {
	Routes(mux *http.ServeMux)
}

// New returns the handler serving the whole API.
func New(cfg Config) http.Handler {
	mux := http.NewServeMux()
	// Not /healthz: Cloud Run reserves paths ending in "z" and answers them itself.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	if cfg.Core == nil {
		return cors(cfg, mux)
	}
	cfg.Core.Routes(mux)
	for _, m := range cfg.Modules {
		m.Routes(mux)
	}
	return cors(cfg, requireSessionForAPI(cfg.Core, mux))
}

// requireSessionForAPI puts every /api/ path behind a Session, whoever
// registered it, so no route there can be served without one.
func requireSessionForAPI(c *core.Core, next http.Handler) http.Handler {
	guarded := c.RequireSession(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			guarded.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// mayCall reports whether pages at origin may call path with the Session cookie.
func (cfg Config) mayCall(origin, path string) bool {
	return slices.Contains(cfg.AllowedOrigins, origin) ||
		origin != "" && origin == cfg.LearningOrigin && strings.HasPrefix(path, "/api/courses/")
}

// cors lets the web app call the API with the Session cookie, and the lesson pages call Courses. No other origin
// changes anything under /api/.
func cors(cfg Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); cfg.mayCall(origin, r.URL.Path) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Add("Vary", "Access-Control-Request-Method")
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.Header().Set("Access-Control-Max-Age", "86400")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		} else if origin != "" && strings.HasPrefix(r.URL.Path, "/api/") && !safe(r.Method) {
			// CORS only hides the answer: a page of the same site sends the Session cookie, preflight or not (ADR 0024).
			http.Error(w, "this origin may not change anything here", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// safe reports whether a request with this method changes nothing.
func safe(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
