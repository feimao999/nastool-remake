package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/backup"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/indexer"
	"github.com/feimao999/nastool-remake/internal/logbus"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/mikan"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/subscribe"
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
	Mikan      *mikan.Service
	Subscribe  *subscribe.Service
	Indexer    *indexer.Service
	Notify     *notify.Service
	Backup     *backup.Service
	LogBus     *logbus.Bus
	StartedAt  time.Time
	WebHandler http.Handler
}

// Server serves REST API endpoints and the embedded SPA.
type Server struct {
	cfg          config.Config
	db           *db.DB
	auth         *auth.Service
	media        *media.Service
	downloader   *downloader.Service
	recognizer   *recognizer.Service
	transfer     *transfer.Service
	mikan        *mikan.Service
	subscribe    *subscribe.Service
	indexer      *indexer.Service
	notify       *notify.Service
	backup       *backup.Service
	logBus       *logbus.Bus
	tmdbImgCache     *media.ImageCache
	startedAt        time.Time
	syncScanRunning  atomic.Bool
	sseActive        atomic.Int32
	loginLimiter     *ipRateLimiter
	webhookLimiter   *ipRateLimiter
	mikanPushLimiter *ipRateLimiter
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
	mikanSvc := deps.Mikan
	if mikanSvc == nil {
		mikanSvc = mikan.NewService(deps.DB, recSvc, dlSvc, mediaSvc)
	}
	idxSvc := deps.Indexer
	if idxSvc == nil {
		idxSvc = indexer.NewService(deps.DB, recSvc)
	}
	subSvc := deps.Subscribe
	if subSvc == nil {
		subSvc = subscribe.NewService(deps.DB, recSvc, dlSvc, mediaSvc)
	}
	subSvc.SetIndexer(idxSvc)
	notifySvc := deps.Notify
	if notifySvc == nil {
		notifySvc = notify.NewService(deps.DB)
	}
	backupSvc := deps.Backup
	if backupSvc == nil {
		backupSvc = backup.NewService(deps.DB, deps.Config.Version, func() {
			dlSvc.ResetCooldown()
		})
	}
	bus := deps.LogBus
	if bus == nil {
		bus = logbus.New(500)
	}

	s := &Server{
		cfg:          deps.Config,
		db:           deps.DB,
		auth:         deps.Auth,
		media:        mediaSvc,
		downloader:   dlSvc,
		recognizer:   recSvc,
		transfer:     xferSvc,
		mikan:        mikanSvc,
		subscribe:    subSvc,
		indexer:      idxSvc,
		notify:       notifySvc,
		backup:       backupSvc,
		logBus:           bus,
		tmdbImgCache:     media.NewImageCache(12<<20, 6*time.Hour),
		startedAt:        deps.StartedAt,
		loginLimiter:     newIPRateLimiter(10, time.Minute),
		webhookLimiter:   newIPRateLimiter(60, time.Minute),
		mikanPushLimiter: newIPRateLimiter(60, time.Minute),
	}

	mux := http.NewServeMux()

	// Public status & authentication routes
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/setup", s.withRateLimit(s.loginLimiter, false, s.handleAuthSetup))
	mux.HandleFunc("POST /api/auth/login", s.withRateLimit(s.loginLimiter, false, s.handleAuthLogin))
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
	mux.HandleFunc("POST /api/settings/secret/reveal", s.requireAuth(s.handleRevealSecret))
	mux.HandleFunc("GET /api/settings/dashboard", s.requireAuth(s.handleGetDashboardDisplay))
	mux.HandleFunc("PUT /api/settings/dashboard", s.requireAuth(s.handleUpdateDashboardDisplay))
	mux.HandleFunc("GET /api/settings/authentik", s.requireAuth(s.handleGetAuthentikSettings))
	mux.HandleFunc("PUT /api/settings/authentik", s.requireAuth(s.handleUpdateAuthentikSettings))
	mux.HandleFunc("POST /api/settings/authentik/test", s.requireAuth(s.handleTestAuthentikSettings))
	mux.HandleFunc("POST /api/settings/authentik/unbind", s.requireAuth(s.handleUnbindAuthentik))

	// Media server & image cache proxy
	mux.HandleFunc("POST /api/media/webhook", s.withRateLimit(s.webhookLimiter, false, s.handleMediaWebhook))
	mux.HandleFunc("GET /api/media/dashboard", s.requireAuth(s.handleMediaDashboard))
	mux.HandleFunc("GET /api/media/image/{itemId}", s.requireAuth(s.handleMediaImage))
	mux.HandleFunc("POST /api/media/refresh", s.requireAuth(s.handleMediaRefresh))
	mux.HandleFunc("GET /api/settings/media", s.requireAuth(s.handleGetMediaSettings))
	mux.HandleFunc("PUT /api/settings/media", s.requireAuth(s.handleUpdateMediaSettings))
	mux.HandleFunc("POST /api/settings/media/test", s.requireAuth(s.handleTestMediaSettings))
	mux.HandleFunc("POST /api/settings/media/webhook-key/regenerate", s.requireAuth(s.handleRegenerateMediaWebhookKey))

	// Downloader & storage
	mux.HandleFunc("GET /api/downloader/stats", s.requireAuth(s.handleDownloaderStats))
	mux.HandleFunc("GET /api/downloader/overview", s.requireAuth(s.handleDownloaderOverview))
	mux.HandleFunc("POST /api/downloader/reconnect", s.requireAuth(s.handleDownloaderReconnect))
	mux.HandleFunc("POST /api/downloader/torrents/action", s.requireAuth(s.handleTorrentAction))
	mux.HandleFunc("POST /api/downloader/torrents/add", s.requireAuth(s.handleAddTorrent))
	mux.HandleFunc("GET /api/settings/downloader", s.requireAuth(s.handleGetDownloaderSettings))
	mux.HandleFunc("PUT /api/settings/downloader", s.requireAuth(s.handleUpdateDownloaderSettings))
	mux.HandleFunc("POST /api/settings/downloader/test", s.requireAuth(s.handleTestDownloaderSettings))
	mux.HandleFunc("GET /api/settings/downloaders", s.requireAuth(s.handleGetMultiDownloaders))
	mux.HandleFunc("PUT /api/settings/downloaders", s.requireAuth(s.handleUpdateMultiDownloaders))
	mux.HandleFunc("POST /api/settings/downloaders/clients", s.requireAuth(s.handleSaveDownloaderClient))
	mux.HandleFunc("DELETE /api/settings/downloaders/clients/{id}", s.requireAuth(s.handleDeleteDownloaderClient))
	mux.HandleFunc("POST /api/settings/downloaders/clients/{id}/default", s.requireAuth(s.handleSetDefaultDownloaderClient))
	mux.HandleFunc("POST /api/settings/downloaders/test", s.requireAuth(s.handleTestDownloaderSettings))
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
	mux.HandleFunc("POST /api/settings/ai/models", s.requireAuth(s.handleListAIModels))

	mux.HandleFunc("GET /api/settings/transfer", s.requireAuth(s.handleGetTransferSettings))
	mux.HandleFunc("PUT /api/settings/transfer", s.requireAuth(s.handleUpdateTransferSettings))
	mux.HandleFunc("POST /api/settings/tmdb/test", s.requireAuth(s.handleTestTMDBKey))
	mux.HandleFunc("GET /api/settings/indexers", s.requireAuth(s.handleGetIndexerSettings))
	mux.HandleFunc("PUT /api/settings/indexers", s.requireAuth(s.handleUpdateIndexerSettings))
	mux.HandleFunc("POST /api/settings/indexers/test", s.requireAuth(s.handleTestIndexerSite))
	mux.HandleFunc("GET /api/settings/categories", s.requireAuth(s.handleGetCategorySettings))
	mux.HandleFunc("PUT /api/settings/categories", s.requireAuth(s.handleUpdateCategorySettings))
	mux.HandleFunc("POST /api/settings/categories/reset", s.requireAuth(s.handleResetCategorySettings))

	mux.HandleFunc("GET /api/tmdb-cache", s.requireAuth(s.handleListTMDBCache))
	mux.HandleFunc("PUT /api/tmdb-cache", s.requireAuth(s.handleUpdateTMDBCacheTitle))
	mux.HandleFunc("DELETE /api/tmdb-cache/item", s.requireAuth(s.handleDeleteTMDBCacheItem))
	mux.HandleFunc("DELETE /api/tmdb-cache", s.requireAuth(s.handleClearTMDBCache))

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

	// TMDB poster proxy
	mux.HandleFunc("GET /api/media/tmdb-image", s.requireAuth(s.handleTMDBImageProxy))

	// Mikan chasing & Tampermonkey webhook
	mux.HandleFunc("GET /mikan.user.js", s.handleMikanUserscriptDirect)
	mux.HandleFunc("POST /api/mikan/push", s.withRateLimit(s.mikanPushLimiter, true, s.handleMikanPush))
	mux.HandleFunc("OPTIONS /api/mikan/push", s.handleMikanPush)
	mux.HandleFunc("GET /api/mikan/presets", s.requireAuth(s.handleMikanPresets))
	mux.HandleFunc("GET /api/mikan/settings", s.requireAuth(s.handleGetMikanSettings))
	mux.HandleFunc("PUT /api/mikan/settings", s.requireAuth(s.handleUpdateMikanSettings))
	mux.HandleFunc("POST /api/mikan/settings/apikey", s.requireAuth(s.handleRegenerateMikanAPIKey))
	mux.HandleFunc("GET /api/mikan/userscript", s.requireAuth(s.handleGetMikanUserscript))
	mux.HandleFunc("GET /api/mikan/subs", s.requireAuth(s.handleListMikanSubs))
	mux.HandleFunc("POST /api/mikan/subs", s.requireAuth(s.handleCreateMikanSub))
	mux.HandleFunc("PUT /api/mikan/subs/{id}", s.requireAuth(s.handleUpdateMikanSub))
	mux.HandleFunc("DELETE /api/mikan/subs/{id}", s.requireAuth(s.handleDeleteMikanSub))
	mux.HandleFunc("POST /api/mikan/subs/batch", s.requireAuth(s.handleBatchMikanSubs))
	mux.HandleFunc("POST /api/mikan/subs/{id}/check", s.requireAuth(s.handleCheckMikanSub))
	mux.HandleFunc("POST /api/mikan/subs/{id}/rescrape", s.requireAuth(s.handleRescrapeMikanSub))
	mux.HandleFunc("GET /api/mikan/subs/{id}/missing", s.requireAuth(s.handleMikanMissing))
	mux.HandleFunc("GET /api/mikan/subs/{id}/tmdb-episodes", s.requireAuth(s.handleGetMikanTMDBEpisodes))
	mux.HandleFunc("POST /api/mikan/subs/{id}/preview", s.requireAuth(s.handlePreviewMikanSub))
	mux.HandleFunc("POST /api/mikan/subs/{id}/download", s.requireAuth(s.handleDownloadMikanItem))
	mux.HandleFunc("POST /api/mikan/subs/{id}/episode", s.requireAuth(s.handleMarkMikanEpisode))
	mux.HandleFunc("POST /api/mikan/preview", s.requireAuth(s.handlePreviewMikanRaw))
	mux.HandleFunc("GET /api/mikan/history", s.requireAuth(s.handleListMikanHistory))
	mux.HandleFunc("DELETE /api/mikan/history/{id}", s.requireAuth(s.handleDeleteMikanHistory))
	mux.HandleFunc("POST /api/mikan/history/{id}/resubscribe", s.requireAuth(s.handleResubscribeMikanHistory))
	mux.HandleFunc("GET /api/mikan/account-sync/config", s.requireAuth(s.handleGetMikanAccountSyncConfig))
	mux.HandleFunc("PUT /api/mikan/account-sync/config", s.requireAuth(s.handleUpdateMikanAccountSyncConfig))
	mux.HandleFunc("GET /api/mikan/account-sync/preview", s.requireAuth(s.handlePreviewMikanAccountSync))
	mux.HandleFunc("POST /api/mikan/account-sync/sync", s.requireAuth(s.handleRunMikanAccountSync))
	mux.HandleFunc("POST /api/mikan/account-sync/ignore", s.requireAuth(s.handleIgnoreMikanAccountSync))

	// Movie/TV subscriptions & custom RSS tasks
	mux.HandleFunc("GET /api/subscribe/presets", s.requireAuth(s.handleSubscribePresets))
	mux.HandleFunc("GET /api/subscribe/defaults", s.requireAuth(s.handleGetSubscribeDefaults))
	mux.HandleFunc("PUT /api/subscribe/defaults", s.requireAuth(s.handleUpdateSubscribeDefaults))
	mux.HandleFunc("GET /api/subscribe/search", s.requireAuth(s.handleSubscribeSearch))
	mux.HandleFunc("GET /api/subscribe/calendar", s.requireAuth(s.handleSubscribeCalendar))
	mux.HandleFunc("GET /api/subscribe/items", s.requireAuth(s.handleListSubscribeItems))
	mux.HandleFunc("POST /api/subscribe/items", s.requireAuth(s.handleCreateSubscribeItem))
	mux.HandleFunc("POST /api/subscribe/items/batch", s.requireAuth(s.handleBatchSubscribeItems))
	mux.HandleFunc("PUT /api/subscribe/items/{id}", s.requireAuth(s.handleUpdateSubscribeItem))
	mux.HandleFunc("DELETE /api/subscribe/items/{id}", s.requireAuth(s.handleDeleteSubscribeItem))
	mux.HandleFunc("POST /api/subscribe/items/{id}/check", s.requireAuth(s.handleCheckSubscribeItem))
	mux.HandleFunc("GET /api/subscribe/items/{id}/missing", s.requireAuth(s.handleSubscribeItemMissing))
	mux.HandleFunc("POST /api/subscribe/items/{id}/preview", s.requireAuth(s.handlePreviewSubscribeItem))
	mux.HandleFunc("POST /api/subscribe/items/{id}/download", s.requireAuth(s.handleDownloadSubscribeItem))
	mux.HandleFunc("POST /api/subscribe/items/{id}/mark", s.requireAuth(s.handleMarkSubscribeEpisode))
	mux.HandleFunc("GET /api/subscribe/history", s.requireAuth(s.handleListSubscribeHistory))
	mux.HandleFunc("DELETE /api/subscribe/history/{id}", s.requireAuth(s.handleDeleteSubscribeHistory))
	mux.HandleFunc("POST /api/subscribe/history/{id}/resubscribe", s.requireAuth(s.handleResubscribeHistory))

	mux.HandleFunc("GET /api/rss/tasks", s.requireAuth(s.handleListRSSTasks))
	mux.HandleFunc("POST /api/rss/tasks", s.requireAuth(s.handleCreateRSSTask))
	mux.HandleFunc("PUT /api/rss/tasks/{id}", s.requireAuth(s.handleUpdateRSSTask))
	mux.HandleFunc("DELETE /api/rss/tasks/{id}", s.requireAuth(s.handleDeleteRSSTask))
	mux.HandleFunc("POST /api/rss/tasks/{id}/run", s.requireAuth(s.handleRunRSSTask))
	mux.HandleFunc("POST /api/rss/tasks/{id}/preview", s.requireAuth(s.handlePreviewRSSTask))
	mux.HandleFunc("POST /api/rss/tasks/{id}/download", s.requireAuth(s.handleDownloadRSSTaskItem))
	mux.HandleFunc("POST /api/rss/preview", s.requireAuth(s.handlePreviewRSSRaw))
	mux.HandleFunc("GET /api/rss/history", s.requireAuth(s.handleListRSSHistory))
	mux.HandleFunc("DELETE /api/rss/history/{id}", s.requireAuth(s.handleDeleteRSSHistory))

	// Notifications, hot backup/restore, live logs (SSE) & scheduler
	mux.HandleFunc("GET /api/notify/channels", s.requireAuth(s.handleListNotifyChannels))
	mux.HandleFunc("POST /api/notify/channels", s.requireAuth(s.handleCreateNotifyChannel))
	mux.HandleFunc("PUT /api/notify/channels/{id}", s.requireAuth(s.handleUpdateNotifyChannel))
	mux.HandleFunc("DELETE /api/notify/channels/{id}", s.requireAuth(s.handleDeleteNotifyChannel))
	mux.HandleFunc("POST /api/notify/channels/{id}/test", s.requireAuth(s.handleTestNotifyChannel))
	mux.HandleFunc("POST /api/notify/test", s.requireAuth(s.handleTestDraftNotifyChannel))
	mux.HandleFunc("GET /api/notify/logs", s.requireAuth(s.handleListNotifyLogs))

	mux.HandleFunc("GET /api/backup/info", s.requireAuth(s.handleBackupInfo))
	mux.HandleFunc("GET /api/backup/download", s.requireAuth(s.handleBackupDownload))
	mux.HandleFunc("POST /api/backup/restore", s.requireAuth(s.handleBackupRestore))
	mux.HandleFunc("GET /api/backup/snapshots/{name}", s.requireAuth(s.handleDownloadSnapshot))
	mux.HandleFunc("DELETE /api/backup/snapshots/{name}", s.requireAuth(s.handleDeleteSnapshot))

	mux.HandleFunc("GET /api/logs", s.requireAuth(s.handleListLogs))
	mux.HandleFunc("GET /api/logs/stream", s.requireAuth(s.handleStreamLogs))
	mux.HandleFunc("GET /api/logs/export", s.requireAuth(s.handleExportLogs))
	mux.HandleFunc("DELETE /api/logs", s.requireAuth(s.handleClearLogs))

	mux.HandleFunc("GET /api/scheduler/tasks", s.requireAuth(s.handleListSchedulerTasks))
	mux.HandleFunc("POST /api/scheduler/tasks/{id}/run", s.requireAuth(s.handleRunSchedulerTask))

	// Reject unknown API paths as JSON 404 instead of falling through to SPA HTML.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "接口不存在")
	})

	if deps.WebHandler != nil {
		mux.Handle("/", deps.WebHandler)
	}

	return securityHeadersMiddleware(mux)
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
