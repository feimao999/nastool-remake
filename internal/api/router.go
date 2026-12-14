package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/transfer"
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
	Media      *media.Service
	Downloader *downloader.Service
	Recognizer *recognizer.Service
	Transfer   *transfer.Service
	StartedAt  time.Time
	WebHandler http.Handler
}

// Server serves REST API endpoints and the embedded SPA.
type Server struct {
	cfg        config.Config
	db         *db.DB
	auth       *auth.Service
	media      *media.Service
	downloader *downloader.Service
	recognizer *recognizer.Service
	transfer   *transfer.Service
	startedAt  time.Time
}

type authedHandler func(http.ResponseWriter, *http.Request, *auth.SessionInfo)

// NewRouter builds the root HTTP handler combining /api endpoints and the embedded SPA.
func NewRouter(deps Dependencies) http.Handler {
	mediaSvc := deps.Media
	if mediaSvc == nil {
		mediaSvc = media.NewService(deps.DB)
	}
	dlSvc := deps.Downloader
	if dlSvc == nil {
		dlSvc = downloader.NewService(deps.DB)
	}
	recSvc := deps.Recognizer
	if recSvc == nil {
		recSvc = recognizer.NewService(deps.DB)
	}
	xferSvc := deps.Transfer
	if xferSvc == nil {
		xferSvc = transfer.NewService(deps.DB, recSvc, mediaSvc)
	}

	s := &Server{
		cfg:        deps.Config,
		db:         deps.DB,
		auth:       deps.Auth,
		media:      mediaSvc,
		downloader: dlSvc,
		recognizer: recSvc,
		transfer:   xferSvc,
		startedAt:  deps.StartedAt,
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

	// Media server & image cache proxy
	mux.HandleFunc("POST /api/media/webhook", s.handleMediaWebhook)
	mux.HandleFunc("GET /api/media/dashboard", s.requireAuth(s.handleMediaDashboard))
	mux.HandleFunc("GET /api/media/image/{itemId}", s.requireAuth(s.handleMediaImage))
	mux.HandleFunc("POST /api/media/refresh", s.requireAuth(s.handleMediaRefresh))
	mux.HandleFunc("GET /api/settings/media", s.requireAuth(s.handleGetMediaSettings))
	mux.HandleFunc("PUT /api/settings/media", s.requireAuth(s.handleUpdateMediaSettings))
	mux.HandleFunc("POST /api/settings/media/test", s.requireAuth(s.handleTestMediaSettings))

	// Downloader & storage
	mux.HandleFunc("GET /api/downloader/overview", s.requireAuth(s.handleDownloaderOverview))
	mux.HandleFunc("POST /api/downloader/reconnect", s.requireAuth(s.handleDownloaderReconnect))
	mux.HandleFunc("POST /api/downloader/torrents/action", s.requireAuth(s.handleTorrentAction))
	mux.HandleFunc("POST /api/downloader/torrents/add", s.requireAuth(s.handleAddTorrent))
	mux.HandleFunc("GET /api/settings/downloader", s.requireAuth(s.handleGetDownloaderSettings))
	mux.HandleFunc("PUT /api/settings/downloader", s.requireAuth(s.handleUpdateDownloaderSettings))
	mux.HandleFunc("POST /api/settings/downloader/test", s.requireAuth(s.handleTestDownloaderSettings))
	mux.HandleFunc("GET /api/system/storage", s.requireAuth(s.handleSystemStorage))

	// Recognition, AI settings, transfer, categories, unmatched & directory sync
	mux.HandleFunc("POST /api/recognize/test", s.requireAuth(s.handleRecognizeTest))
	mux.HandleFunc("GET /api/recognize/search", s.requireAuth(s.handleRecognizeSearch))
	mux.HandleFunc("GET /api/recognize/words", s.requireAuth(s.handleListCustomWords))
	mux.HandleFunc("POST /api/recognize/words", s.requireAuth(s.handleCreateCustomWord))
	mux.HandleFunc("POST /api/recognize/words/{id}/toggle", s.requireAuth(s.handleToggleCustomWord))
	mux.HandleFunc("DELETE /api/recognize/words/{id}", s.requireAuth(s.handleDeleteCustomWord))

	mux.HandleFunc("GET /api/settings/ai", s.requireAuth(s.handleGetAISettings))
	mux.HandleFunc("PUT /api/settings/ai", s.requireAuth(s.handleUpdateAISettings))
	mux.HandleFunc("POST /api/settings/ai/test", s.requireAuth(s.handleTestAISettings))

	mux.HandleFunc("GET /api/settings/transfer", s.requireAuth(s.handleGetTransferSettings))
	mux.HandleFunc("PUT /api/settings/transfer", s.requireAuth(s.handleUpdateTransferSettings))
	mux.HandleFunc("GET /api/settings/categories", s.requireAuth(s.handleGetCategorySettings))
	mux.HandleFunc("PUT /api/settings/categories", s.requireAuth(s.handleUpdateCategorySettings))
	mux.HandleFunc("POST /api/settings/categories/reset", s.requireAuth(s.handleResetCategorySettings))

	mux.HandleFunc("POST /api/transfer/run", s.requireAuth(s.handleRunTransfer))
	mux.HandleFunc("GET /api/transfer/history", s.requireAuth(s.handleListTransferHistory))
	mux.HandleFunc("DELETE /api/transfer/history/{id}", s.requireAuth(s.handleDeleteTransferHistoryItem))
	mux.HandleFunc("DELETE /api/transfer/history", s.requireAuth(s.handleClearTransferHistory))
	mux.HandleFunc("GET /api/transfer/unmatched", s.requireAuth(s.handleListUnmatched))
	mux.HandleFunc("POST /api/transfer/unmatched/{id}/resolve", s.requireAuth(s.handleResolveUnmatched))
	mux.HandleFunc("POST /api/transfer/unmatched/{id}/ignore", s.requireAuth(s.handleIgnoreUnmatched))
	mux.HandleFunc("DELETE /api/transfer/unmatched/{id}", s.requireAuth(s.handleDeleteUnmatched))

	mux.HandleFunc("GET /api/sync/dirs", s.requireAuth(s.handleListSyncDirs))
	mux.HandleFunc("POST /api/sync/dirs", s.requireAuth(s.handleCreateSyncDir))
	mux.HandleFunc("PUT /api/sync/dirs/{id}", s.requireAuth(s.handleUpdateSyncDir))
	mux.HandleFunc("DELETE /api/sync/dirs/{id}", s.requireAuth(s.handleDeleteSyncDir))
	mux.HandleFunc("POST /api/sync/dirs/{id}/run", s.requireAuth(s.handleRunSyncDir))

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
