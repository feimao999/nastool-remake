package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/transfer"
)

func (s *Server) handleRecognizeTest(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Filename  string               `json:"filename"`
		TMDBID    int                  `json:"tmdbId"`
		MediaType recognizer.MediaType `json:"mediaType"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if strings.TrimSpace(body.Filename) == "" {
		writeError(w, http.StatusBadRequest, "missing_filename", "请输入要识别的文件名或路径")
		return
	}
	res := s.recognizer.RecognizeWithOptions(
		r.Context(),
		body.Filename,
		body.TMDBID,
		body.MediaType,
		nil,
		recognizer.RecognizeOptions{BypassCache: true, NoAIRetry: true},
	)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTestTMDBKey(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		TMDBKey string `json:"tmdbKey"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	msg, err := s.recognizer.TestTMDBKey(r.Context(), body.TMDBKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, "tmdb_test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": msg,
	})
}

func (s *Server) handleRecognizeSearch(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "missing_query", "请输入搜索关键词")
		return
	}
	mtype := recognizer.MediaType(strings.TrimSpace(r.URL.Query().Get("type")))
	year := strings.TrimSpace(r.URL.Query().Get("year"))
	cands, err := s.recognizer.SearchTMDB(r.Context(), q, mtype, year)
	if err != nil {
		writeError(w, http.StatusBadRequest, "search_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": cands,
	})
}

func (s *Server) handleListCustomWords(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.recognizer.ListCustomWords(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if items == nil {
		items = []recognizer.CustomWord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateCustomWord(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body recognizer.CustomWord
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	created, err := s.recognizer.CreateCustomWord(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "自定义识别词已添加",
		"item":    created,
	})
}

func (s *Server) handleToggleCustomWord(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的规则 ID")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if err := s.recognizer.ToggleCustomWord(r.Context(), id, body.Enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "规则不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteCustomWord(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的规则 ID")
		return
	}
	if err := s.recognizer.DeleteCustomWord(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "规则不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	view, err := s.recognizer.GetAIConfigView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUpdateAISettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body recognizer.AIConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.recognizer.SaveAIConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "AI 识别配置已保存",
		"config":  view,
	})
}

func (s *Server) handleTestAISettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body recognizer.AIConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	msg, err := s.recognizer.TestAIConnection(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": msg,
	})
}

func (s *Server) handleListAIModels(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body recognizer.AIConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	models, err := s.recognizer.ListAIModels(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "list_models_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"models": models,
	})
}

func (s *Server) handleGetTransferSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	view, err := s.transfer.GetSettingsView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUpdateTransferSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body transfer.Settings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if _, err := s.transfer.SaveSettings(r.Context(), body); err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	view, _ := s.transfer.GetSettingsView(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "整理与刮削配置已保存",
		"config":  view,
	})
}

func (s *Server) handleListTMDBCache(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 30
	}
	items, total, err := s.recognizer.ListTMDBCache(r.Context(), search, page, pageSize)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if items == nil {
		items = []recognizer.TMDBCacheEntry{}
	}
	policy := s.recognizer.LoadTMDBCachePolicy(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         items,
		"total":         total,
		"page":          page,
		"pageSize":      pageSize,
		"expireEnabled": policy.ExpireEnabled,
		"expireDays":    policy.ExpireDays,
	})
}

func (s *Server) handleUpdateTMDBCacheTitle(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		CacheKey string `json:"cacheKey"`
		Title    string `json:"title"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if err := s.recognizer.UpdateTMDBCacheTitle(r.Context(), body.CacheKey, body.Title); err != nil {
		writeError(w, http.StatusBadRequest, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "TMDB 缓存标题已更新"})
}

func (s *Server) handleDeleteTMDBCacheItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, "missing_key", "缺少缓存键")
		return
	}
	if err := s.recognizer.DeleteTMDBCache(r.Context(), key); err != nil {
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已删除该条 TMDB 缓存"})
}

func (s *Server) handleClearTMDBCache(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.recognizer.ClearTMDBCache(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "clear_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已清空所有 TMDB 与搜索缓存"})
}

func (s *Server) handleGetCategorySettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.recognizer.GetCategoryConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateCategorySettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body recognizer.CategoryConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	saved, err := s.recognizer.SaveCategoryConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "二级分类策略已保存",
		"config":  saved,
	})
}

func (s *Server) handleResetCategorySettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	saved, err := s.recognizer.SaveCategoryConfig(r.Context(), recognizer.DefaultCategoryConfig())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reset_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已恢复默认二级分类策略",
		"config":  saved,
	})
}

func (s *Server) handleRunTransfer(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body transfer.TransferRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	rep, err := s.transfer.TransferPath(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "transfer_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleListTransferHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	q := r.URL.Query().Get("q")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if pageSize <= 0 {
		pageSize, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * pageSize
	if rawOffset, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && rawOffset >= 0 && r.URL.Query().Get("page") == "" {
		offset = rawOffset
		page = offset/pageSize + 1
	}
	items, total, err := s.transfer.ListHistoryPage(r.Context(), q, pageSize, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if items == nil {
		items = []transfer.HistoryRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    items,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	})
}

func (s *Server) handleDeleteTransferHistoryItem(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的记录 ID")
		return
	}
	if err := s.transfer.DeleteHistory(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "记录不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleClearTransferHistory(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.transfer.ClearHistory(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "clear_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "整理历史已清空"})
}

func (s *Server) handleListUnmatched(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	includeResolved := r.URL.Query().Get("all") == "true"
	items, err := s.transfer.ListUnmatched(r.Context(), includeResolved)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if items == nil {
		items = []transfer.UnmatchedRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleResolveUnmatched(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的条目 ID")
		return
	}
	var body struct {
		TMDBID         int                  `json:"tmdbId"`
		MediaType      recognizer.MediaType `json:"mediaType"`
		SeasonOverride *int                 `json:"seasonOverride"`
		TargetDir      string               `json:"targetDir"`
		Mode           transfer.Mode        `json:"mode"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if body.TMDBID <= 0 {
		writeError(w, http.StatusBadRequest, "missing_tmdb", "请填写有效的 TMDB ID")
		return
	}
	rep, err := s.transfer.ResolveUnmatched(r.Context(), id, body.TMDBID, body.MediaType, body.SeasonOverride, body.TargetDir, body.Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, "resolve_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleIgnoreUnmatched(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的条目 ID")
		return
	}
	if err := s.transfer.UpdateUnmatchedStatus(r.Context(), id, "ignored"); err != nil {
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteUnmatched(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的条目 ID")
		return
	}
	if err := s.transfer.UpdateUnmatchedStatus(r.Context(), id, "delete"); err != nil {
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListSyncDirs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.transfer.ListSyncDirs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if items == nil {
		items = []transfer.SyncDir{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateSyncDir(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body transfer.SyncDir
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	created, err := s.transfer.CreateSyncDir(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "同步目录已添加",
		"item":    created,
	})
}

func (s *Server) handleUpdateSyncDir(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的目录 ID")
		return
	}
	var body transfer.SyncDir
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	body.ID = id
	updated, err := s.transfer.UpdateSyncDir(r.Context(), body)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "同步目录不存在")
			return
		}
		writeError(w, http.StatusBadRequest, "update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "同步目录已更新",
		"item":    updated,
	})
}

func (s *Server) handleDeleteSyncDir(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的目录 ID")
		return
	}
	if err := s.transfer.DeleteSyncDir(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "同步目录不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRunSyncDir(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "无效的目录 ID")
		return
	}
	rep, err := s.transfer.RunSyncDir(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}
