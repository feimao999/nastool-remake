package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/db"
)

type healthPayload struct {
	Status        string `json:"status"`
	Service       string `json:"service"`
	Version       string `json:"version"`
	GoVersion     string `json:"goVersion"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	Timestamp     string `json:"timestamp"`
}

// Dependencies holds shared services wired into HTTP handlers.
type Dependencies struct {
	Config     config.Config
	DB         *db.DB
	Auth       *auth.Service
	StartedAt  time.Time
	WebHandler http.Handler
}

// Server serves REST API endpoints and the embedded SPA.
type Server struct {
	cfg       config.Config
	db        *db.DB
	auth      *auth.Service
	startedAt time.Time
}

type authedHandler func(http.ResponseWriter, *http.Request, *auth.SessionInfo)

// NewRouter builds the root HTTP handler combining /api endpoints and the embedded SPA.
func NewRouter(deps Dependencies) http.Handler {
	s := &Server{
		cfg:       deps.Config,
		db:        deps.DB,
		auth:      deps.Auth,
		startedAt: deps.StartedAt,
	}

	mux := http.NewServeMux()

	// Public status & authentication routes
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("GET /api/auth/authentik/login", s.handleAuthentikLogin)
	mux.HandleFunc("GET /api/auth/authentik/callback", s.handleAuthentikCallback)

	// Protected routes (require valid admin session)
	mux.HandleFunc("GET /api/auth/me", s.requireAuth(s.handleAuthMe))
	mux.HandleFunc("POST /api/auth/password", s.requireAuth(s.handleUpdatePassword))
	mux.HandleFunc("POST /api/auth/apikey/regenerate", s.requireAuth(s.handleRegenerateAPIKey))
	mux.HandleFunc("GET /api/auth/authentik/bind", s.requireAuth(s.handleAuthentikBind))

	mux.HandleFunc("GET /api/settings/system", s.requireAuth(s.handleGetSystemSettings))
	mux.HandleFunc("PUT /api/settings/system", s.requireAuth(s.handleUpdateSystemSettings))
	mux.HandleFunc("GET /api/settings/authentik", s.requireAuth(s.handleGetAuthentikSettings))
	mux.HandleFunc("PUT /api/settings/authentik", s.requireAuth(s.handleUpdateAuthentikSettings))
	mux.HandleFunc("POST /api/settings/authentik/test", s.requireAuth(s.handleTestAuthentikSettings))
	mux.HandleFunc("POST /api/settings/authentik/unbind", s.requireAuth(s.handleUnbindAuthentik))

	// Reject unknown API paths as JSON 404 instead of falling through to SPA HTML.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "接口不存在")
	})

	if deps.WebHandler != nil {
		mux.Handle("/", deps.WebHandler)
	}

	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	uptime := int64(time.Since(s.startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}
	writeJSON(w, http.StatusOK, healthPayload{
		Status:        "ok",
		Service:       "nastool-remake",
		Version:       s.cfg.Version,
		GoVersion:     runtime.Version(),
		UptimeSeconds: uptime,
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) currentSession(r *http.Request) (*auth.SessionInfo, bool) {
	if s.auth == nil {
		return nil, false
	}
	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil {
		return nil, false
	}
	return s.auth.Authenticate(r.Context(), c.Value)
}

func (s *Server) requireAuth(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := s.currentSession(r)
		if !ok || session == nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录后再访问")
			return
		}
		next(w, r, session)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error":   code,
		"message": message,
	})
}
