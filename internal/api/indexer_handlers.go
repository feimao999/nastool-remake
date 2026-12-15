package api

import (
	"net/http"
	"strings"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/indexer"
)

func (s *Server) handleGetIndexerSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if s.indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable", "索引器服务未初始化")
		return
	}
	cfg, err := s.indexer.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "indexer_settings_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateIndexerSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if s.indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable", "索引器服务未初始化")
		return
	}
	var body indexer.Settings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, err := s.indexer.SaveSettings(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "indexer_save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  "内建索引器站点配置已保存",
		"settings": saved,
	})
}

func (s *Server) handleTestIndexerSite(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if s.indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable", "索引器服务未初始化")
		return
	}
	var body struct {
		SiteID       string `json:"siteId"`
		CustomDomain string `json:"customDomain"`
		UseProxy     bool   `json:"useProxy"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(body.SiteID) == "" {
		writeError(w, http.StatusBadRequest, "missing_site_id", "请指定要测试的索引站点")
		return
	}
	msg, err := s.indexer.TestSite(r.Context(), body.SiteID, body.CustomDomain, body.UseProxy)
	if err != nil {
		writeError(w, http.StatusBadRequest, "indexer_test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": msg,
	})
}
