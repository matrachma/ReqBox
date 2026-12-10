// Package server wires the ReqBox HTTP API and embedded UI.
package server

import (
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/matrachma/reqbox/internal/config"
	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/interpolate"
	"github.com/matrachma/reqbox/internal/store"
)

// Version is the application version (overridable via -ldflags).
var Version = "0.1.0"

// Server holds dependencies for HTTP handlers.
type Server struct {
	cfg       config.Config
	store     *store.Store
	executors *executor.Registry
	auth      *pinAuth
	mux       *http.ServeMux
	now       func() time.Time
}

// Option configures optional Server dependencies.
type Option func(*Server)

// WithClock overrides the clock used for request execution and variable resolution.
func WithClock(fn func() time.Time) Option {
	return func(s *Server) {
		if fn != nil {
			s.now = fn
		}
	}
}

func (s *Server) resolverFor(env *store.Environment) (*interpolate.Resolver, time.Time) {
	now := s.now()
	return interpolate.NewWithClock(env.VarMap(), func() time.Time { return now }), now
}

// New builds the HTTP handler.
func New(cfg config.Config, st *store.Store, reg *executor.Registry, assets fs.FS, built bool, opts ...Option) (*Server, error) {
	s := &Server{cfg: cfg, store: st, executors: reg, mux: http.NewServeMux(), now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	auth, err := newPinAuth(cfg.PIN, st)
	if err != nil {
		return nil, err
	}
	s.auth = auth
	s.routes(staticHandler(assets, built))
	return s, nil
}

func (s *Server) routes(static http.Handler) {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)

	// auth
	m.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	m.HandleFunc("POST /api/auth/login", s.handleLogin)
	m.HandleFunc("POST /api/auth/logout", s.handleLogout)

	// execution
	m.HandleFunc("POST /api/execute", s.handleExecute)

	// collections / folders / requests
	m.HandleFunc("GET /api/collections", s.handleListTree)
	m.HandleFunc("POST /api/collections", s.handleCreateCollection)
	m.HandleFunc("GET /api/collections/{id}", s.handleGetCollection)
	m.HandleFunc("PUT /api/collections/{id}", s.handleUpdateCollection)
	m.HandleFunc("DELETE /api/collections/{id}", s.handleDeleteCollection)
	m.HandleFunc("GET /api/collections/{id}/export", s.handleExportCollection)
	m.HandleFunc("POST /api/folders", s.handleCreateFolder)
	m.HandleFunc("PUT /api/folders/{id}", s.handleUpdateFolder)
	m.HandleFunc("DELETE /api/folders/{id}", s.handleDeleteFolder)
	m.HandleFunc("POST /api/requests", s.handleCreateRequest)
	m.HandleFunc("GET /api/requests/{id}", s.handleGetRequest)
	m.HandleFunc("PUT /api/requests/{id}", s.handleUpdateRequest)
	m.HandleFunc("DELETE /api/requests/{id}", s.handleDeleteRequest)
	m.HandleFunc("POST /api/requests/{id}/duplicate", s.handleDuplicateRequest)

	// environments
	m.HandleFunc("GET /api/environments", s.handleListEnvironments)
	m.HandleFunc("POST /api/environments", s.handleCreateEnvironment)
	m.HandleFunc("PUT /api/environments/active", s.handleSetActiveEnvironment)
	m.HandleFunc("GET /api/environments/{id}", s.handleGetEnvironment)
	m.HandleFunc("PUT /api/environments/{id}", s.handleUpdateEnvironment)
	m.HandleFunc("DELETE /api/environments/{id}", s.handleDeleteEnvironment)

	// proxies
	m.HandleFunc("GET /api/proxies", s.handleListProxies)
	m.HandleFunc("POST /api/proxies", s.handleCreateProxy)
	m.HandleFunc("GET /api/proxies/default", s.handleGetDefaultProxy)
	m.HandleFunc("PUT /api/proxies/default", s.handleSetDefaultProxy)
	m.HandleFunc("PUT /api/proxies/{id}", s.handleUpdateProxy)
	m.HandleFunc("DELETE /api/proxies/{id}", s.handleDeleteProxy)

	// history
	m.HandleFunc("GET /api/history", s.handleListHistory)
	m.HandleFunc("DELETE /api/history", s.handleClearHistory)
	m.HandleFunc("GET /api/history/{id}", s.handleGetHistory)
	m.HandleFunc("DELETE /api/history/{id}", s.handleDeleteHistory)

	// settings
	m.HandleFunc("GET /api/settings", s.handleGetSettings)
	m.HandleFunc("PUT /api/settings", s.handlePutSettings)

	// import / export
	m.HandleFunc("POST /api/import", s.handleImport)
	m.HandleFunc("POST /api/import/curl", s.handleImportCurl)
	m.HandleFunc("POST /api/export/code", s.handleExportCode)
	m.HandleFunc("GET /api/export/backup", s.handleExportBackup)

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "unknown endpoint")
	})
	m.Handle("/", static)
}

// ServeHTTP applies middleware: logging, security headers, origin checks and
// PIN auth.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w, status: 200}

	h := sw.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")

	isAPI := strings.HasPrefix(r.URL.Path, "/api/")
	if isAPI {
		if !s.checkOrigin(sw, r) {
			return
		}
		if !s.auth.allow(r) {
			writeError(sw, http.StatusUnauthorized, "PIN required")
			s.logRequest(r, sw.status, start)
			return
		}
	}
	s.mux.ServeHTTP(sw, r)
	if isAPI {
		s.logRequest(r, sw.status, start)
	}
}

func (s *Server) logRequest(r *http.Request, status int, start time.Time) {
	log.Printf("%s %s %d %s", r.Method, r.URL.Path, status, time.Since(start).Round(time.Millisecond))
}

// checkOrigin blocks cross-site browser requests to state-changing API
// endpoints. Browsers always send Origin on cross-origin POSTs, and requiring
// a JSON content type forces a CORS preflight that we never approve.
func (s *Server) checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		if r.Method == http.MethodOptions {
			writeError(w, http.StatusForbidden, "cross-origin requests are not allowed")
			return false
		}
		return true
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			writeError(w, http.StatusForbidden, "cross-origin request rejected")
			return false
		}
	} else if origin == "null" {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
		return false
	}
	if r.ContentLength != 0 || r.Header.Get("Content-Type") != "" {
		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if !strings.HasPrefix(ct, "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return false
		}
	}
	return true
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"version":   Version,
		"pin":       s.auth.enabled(),
		"protocols": s.executors.Schemes(),
	})
}
