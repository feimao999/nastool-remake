package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/mikan"
	"github.com/feimao999/nastool-remake/internal/rss"
	"github.com/feimao999/nastool-remake/internal/subscribe"
)

// --- TMDB Poster Cache Proxy ---

func (s *Server) handleTMDBImageProxy(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.Contains(path, "://") {
		http.Error(w, "invalid tmdb poster path", http.StatusBadRequest)
		return
	}
	if data, ct, ok := s.tmdbImgCache.Get(path); ok {
		serveCachedImage(w, r, data, ct)
		return
	}
	_, proxyURL := s.recognizer.LoadTMDBAndProxy(r.Context())
	target := "https://image.tmdb.org/t/p/w500" + path
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	cli := rss.BuildHTTPClient(proxyURL, 15*time.Second, false)
	resp, err := cli.Do(req)
	if err != nil {
		http.Error(w, "tmdb poster unavailable", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "tmdb poster not found", http.StatusNotFound)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		http.Error(w, "tmdb poster read failed", http.StatusBadGateway)
		return
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	s.tmdbImgCache.Set(path, data, ct)
	serveCachedImage(w, r, data, ct)
}

func serveCachedImage(w http.ResponseWriter, r *http.Request, data []byte, contentType string) {
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("ETag", etag)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// --- Mikan Handlers ---

func (s *Server) handleMikanPush(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	apiKey := strings.TrimSpace(r.URL.Query().Get("apikey"))
	if apiKey == "" {
		apiKey = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	if !s.mikan.VerifyAPIKey(r.Context(), apiKey) {
		writeError(w, http.StatusUnauthorized, "invalid_api_key", "Mikan API Key 无效")
		return
	}

	var payload mikan.UserscriptPayload
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求数据格式无效")
		return
	}
	sub, dup, err := s.mikan.PushFromUserscript(r.Context(), payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, "push_failed", err.Error())
		return
	}
	msg := fmt.Sprintf("已加入追番：%s", sub.Name)
	if dup {
		msg = fmt.Sprintf("《%s》已在追番列表中，无需重复添加", sub.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"duplicate":    dup,
		"message":      msg,
		"subscription": sub,
	})
}

func (s *Server) handleMikanPresets(w http.ResponseWriter, _ *http.Request, _ *auth.SessionInfo) {
	writeJSON(w, http.StatusOK, map[string]any{"presets": mikan.DefaultQuickPresets})
}

func (s *Server) handleGetMikanSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.mikan.GetDefaultSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_settings_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateMikanSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body mikan.DefaultSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	cfg, err := s.mikan.SaveDefaultSettings(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_settings_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleRegenerateMikanAPIKey(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.mikan.RegenerateAPIKey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_apikey_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetMikanUserscript(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.mikan.GetDefaultSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_settings_failed", err.Error())
		return
	}
	origin := s.resolveRequestOrigin(r)
	script := mikan.BuildUserscript(origin, cfg.APIKey, cfg.MikanDomain)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="nastool-remake-mikan.user.js"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(script))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apiKey":     cfg.APIKey,
		"pushUrl":    strings.TrimRight(origin, "/") + "/api/mikan/push?apikey=" + cfg.APIKey,
		"installUrl": "/mikan.user.js?origin=" + url.QueryEscape(origin),
		"script":     script,
	})
}

// handleMikanUserscriptDirect serves /mikan.user.js without attachment header so Tampermonkey opens its one-click install UI.
func (s *Server) handleMikanUserscriptDirect(w http.ResponseWriter, r *http.Request) {
	authorized := false
	if sess, ok := s.currentSession(r); ok && sess != nil {
		authorized = true
	} else if key := strings.TrimSpace(r.URL.Query().Get("apikey")); key != "" && s.mikan.VerifyAPIKey(r.Context(), key) {
		authorized = true
	}
	if !authorized {
		writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录 Nastool Remake 再安装油猴脚本")
		return
	}
	cfg, err := s.mikan.GetDefaultSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_settings_failed", err.Error())
		return
	}
	origin := s.resolveRequestOrigin(r)
	script := mikan.BuildUserscript(origin, cfg.APIKey, cfg.MikanDomain)
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="nastool-remake-mikan.user.js"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(script))
}

func (s *Server) resolveRequestOrigin(r *http.Request) string {
	origin := strings.TrimSpace(r.URL.Query().Get("origin"))
	if origin != "" {
		return strings.TrimRight(origin, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) handleListMikanSubs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.mikan.ListSubscriptions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body mikan.Subscription
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, dup, err := s.mikan.CreateOrPush(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"duplicate": dup, "item": sub})
}

func (s *Server) handleUpdateMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body mikan.Subscription
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, err := s.mikan.UpdateSubscription(r.Context(), r.PathValue("id"), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) handleDeleteMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.mikan.DeleteSubscription(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleBatchMikanSubs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	n, err := s.mikan.BatchAction(r.Context(), body.IDs, body.Action)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_batch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "affected": n})
}

func (s *Server) handleCheckMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	n, err := s.mikan.CheckOne(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_check_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "downloaded": n})
}

func (s *Server) handleRescrapeMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		TMDBID int `json:"tmdbId"`
		Season int `json:"season"`
	}
	_ = decodeJSON(r, &body)
	sub, err := s.mikan.RescrapeTMDB(r.Context(), r.PathValue("id"), body.TMDBID, body.Season)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_rescrape_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func parseOptionalSeasonQuery(r *http.Request) int {
	raw := strings.TrimSpace(r.URL.Query().Get("season"))
	if raw == "" {
		return -1
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return -1
	}
	return parsed
}

func (s *Server) handleMikanMissing(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	season := parseOptionalSeasonQuery(r)
	rep, err := s.mikan.CheckMissing(r.Context(), r.PathValue("id"), season)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_missing_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleGetMikanTMDBEpisodes(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	season := parseOptionalSeasonQuery(r)
	forceRefresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	res, err := s.mikan.GetTMDBEpisodes(r.Context(), r.PathValue("id"), season, forceRefresh)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_tmdb_episodes_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePreviewMikanSub(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var override mikan.Subscription
	_ = decodeJSON(r, &override)
	items, err := s.mikan.FetchRSSPreview(r.Context(), r.PathValue("id"), &override)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handlePreviewMikanRaw(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var override mikan.Subscription
	if err := decodeJSON(r, &override); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	items, err := s.mikan.FetchRSSPreview(r.Context(), "", &override)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDownloadMikanItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Enclosure string `json:"enclosure"`
		Title     string `json:"title"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, err := s.mikan.DownloadSingleItem(r.Context(), r.PathValue("id"), body.Enclosure, body.Title)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_download_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": sub})
}

func (s *Server) handleMarkMikanEpisode(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Action      string   `json:"action"`
		EpisodeKey  string   `json:"episodeKey"`
		Enclosure   string   `json:"enclosure"`
		EpisodeKeys []string `json:"episodeKeys"`
		Enclosures  []string `json:"enclosures"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, err := s.mikan.MarkEpisodeStateBulk(r.Context(), r.PathValue("id"), body.Action, body.EpisodeKey, body.Enclosure, body.EpisodeKeys, body.Enclosures)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_mark_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) handleListMikanHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.mikan.ListHistory(r.Context(), 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_history_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDeleteMikanHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.mikan.DeleteHistory(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_history_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResubscribeMikanHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	sub, err := s.mikan.ResubscribeHistory(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_resubscribe_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": sub})
}

func (s *Server) handleGetMikanAccountSyncConfig(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.mikan.GetAccountSyncConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "mikan_account_sync_config_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateMikanAccountSyncConfig(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body mikan.AccountSyncConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	cfg, err := s.mikan.SaveAccountSyncConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_account_sync_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePreviewMikanAccountSync(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	preview, err := s.mikan.PreviewAccountSubscriptions(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_account_sync_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleRunMikanAccountSync(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body mikan.AccountSyncRequest
	if r.Body != nil {
		_ = decodeJSON(r, &body)
	}
	res, err := s.mikan.SyncAccountSubscriptions(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_account_sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIgnoreMikanAccountSync(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Keys    []string `json:"keys"`
		Ignored bool     `json:"ignored"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	cfg, err := s.mikan.SetAccountSyncIgnored(r.Context(), body.Keys, body.Ignored)
	if err != nil {
		writeError(w, http.StatusBadRequest, "mikan_account_sync_ignore_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// --- Media Subscriptions & Custom RSS Handlers ---

func (s *Server) handleSubscribeSearch(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	q := r.URL.Query().Get("q")
	mt := r.URL.Query().Get("type")
	items, err := s.subscribe.SearchToSubscribe(r.Context(), q, mt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_search_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleSubscribeCalendar(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cal, err := s.subscribe.GetCalendar(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "calendar_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cal)
}

func (s *Server) handleListSubscribeItems(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	mt := r.URL.Query().Get("type")
	items, err := s.subscribe.ListSubscriptions(r.Context(), mt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "subscribe_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body subscribe.MediaSubscription
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	item, err := s.subscribe.CreateSubscription(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUpdateSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	var body subscribe.MediaSubscription
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	item, err := s.subscribe.UpdateSubscription(r.Context(), id, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	if err := s.subscribe.DeleteSubscription(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "subscribe_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCheckSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	item, err := s.subscribe.CheckOneSubscription(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_check_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleSubscribePresets(w http.ResponseWriter, _ *http.Request, _ *auth.SessionInfo) {
	writeJSON(w, http.StatusOK, map[string]any{"items": subscribe.DefaultMediaQuickPresets})
}

func (s *Server) handleGetSubscribeDefaults(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.subscribe.GetDefaultSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "subscribe_defaults_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateSubscribeDefaults(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body subscribe.DefaultSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, err := s.subscribe.SaveDefaultSettings(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_defaults_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleBatchSubscribeItems(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	affected, err := s.subscribe.BatchAction(r.Context(), body.IDs, body.Action)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_batch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "affected": affected})
}

func (s *Server) handleSubscribeItemMissing(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	seasonOverride := parseOptionalSeasonQuery(r)
	rep, err := s.subscribe.GetMissingReport(r.Context(), id, seasonOverride)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_missing_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handlePreviewSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	var body struct {
		Force         bool     `json:"force"`
		Subgroup      *string  `json:"subgroup"`
		QuickIncludes []string `json:"quickIncludes"`
		IncludeRule   *string  `json:"includeRule"`
		ExcludeRule   *string  `json:"excludeRule"`
		MinSizeMB     *int64   `json:"minSizeMb"`
		MaxSizeMB     *int64   `json:"maxSizeMb"`
	}
	_ = decodeJSON(r, &body)
	res, err := s.subscribe.PreviewIndexerResources(r.Context(), id, body.Force, body.Subgroup, body.QuickIncludes, body.IncludeRule, body.ExcludeRule, body.MinSizeMB, body.MaxSizeMB)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDownloadSubscribeItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	var body struct {
		Enclosure string `json:"enclosure"`
		Title     string `json:"title"`
		SiteName  string `json:"siteName"`
		SizeBytes int64  `json:"sizeBytes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, err := s.subscribe.DownloadIndexerItem(r.Context(), id, body.Enclosure, body.Title, body.SiteName, body.SizeBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_download_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": sub})
}

func (s *Server) handleMarkSubscribeEpisode(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "订阅 ID 无效")
		return
	}
	var body struct {
		Action  string `json:"action"`
		Episode int    `json:"episode"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	sub, err := s.subscribe.MarkEpisodeState(r.Context(), id, body.Action, body.Episode)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_mark_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": sub})
}

func (s *Server) handleListSubscribeHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.subscribe.ListCompletedHistory(r.Context(), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "subscribe_history_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDeleteSubscribeHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "记录 ID 无效")
		return
	}
	if err := s.subscribe.DeleteCompletedHistory(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "subscribe_history_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResubscribeHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "记录 ID 无效")
		return
	}
	sub, err := s.subscribe.ResubscribeHistory(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "subscribe_resubscribe_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) handleListRSSTasks(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.subscribe.ListRSSTasks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rss_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateRSSTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body subscribe.RSSTask
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	body.ID = 0
	item, err := s.subscribe.SaveRSSTask(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUpdateRSSTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "任务 ID 无效")
		return
	}
	var body subscribe.RSSTask
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	body.ID = id
	item, err := s.subscribe.SaveRSSTask(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteRSSTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "任务 ID 无效")
		return
	}
	if err := s.subscribe.DeleteRSSTask(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "rss_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRunRSSTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "任务 ID 无效")
		return
	}
	n, err := s.subscribe.RunRSSTask(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_run_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pushed": n})
}

func (s *Server) handlePreviewRSSTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "任务 ID 无效")
		return
	}
	task, err := s.subscribe.GetRSSTask(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_not_found", err.Error())
		return
	}
	skipRec := r.URL.Query().Get("skipRecognize") == "1" || r.URL.Query().Get("fast") == "1"
	runRec := task.RecognizeEnabled && !skipRec
	items, err := s.subscribe.PreviewRSSTaskWithOptions(r.Context(), task, runRec)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "task": task})
}

func (s *Server) handleDownloadRSSTaskItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "任务 ID 无效")
		return
	}
	var body struct {
		Title     string `json:"title"`
		Enclosure string `json:"enclosure"`
		Link      string `json:"link"`
		SizeBytes int64  `json:"sizeBytes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.subscribe.DownloadRSSTaskItem(r.Context(), id, body.Title, body.Enclosure, body.Link, body.SizeBytes); err != nil {
		writeError(w, http.StatusBadRequest, "rss_download_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已推送到下载器"})
}

func (s *Server) handlePreviewRSSRaw(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body subscribe.RSSTask
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	items, err := s.subscribe.PreviewRSSTask(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "rss_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListRSSHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.subscribe.ListRSSHistory(r.Context(), 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rss_history_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleDeleteRSSHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "历史记录 ID 无效")
		return
	}
	if err := s.subscribe.DeleteRSSHistory(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "rss_history_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
