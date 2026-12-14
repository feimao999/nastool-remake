package api

import (
	"net/http"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/downloader"
)

func (s *Server) handleDownloaderOverview(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	filter := r.URL.Query().Get("filter")
	ov := s.downloader.Overview(r.Context(), filter)
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleDownloaderReconnect(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	st := s.downloader.Reconnect(r.Context())
	if !st.Online {
		msg := st.Error
		if msg == "" {
			msg = "下载器重连失败"
		}
		writeError(w, http.StatusBadGateway, "reconnect_failed", msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "下载器重连成功",
		"status":  st,
	})
}

func (s *Server) handleTorrentAction(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Action      string   `json:"action"`
		Hashes      []string `json:"hashes"`
		DeleteFiles bool     `json:"deleteFiles"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if len(body.Hashes) == 0 {
		writeError(w, http.StatusBadRequest, "missing_hashes", "请选择要操作的下载任务")
		return
	}
	if err := s.downloader.ControlTorrents(r.Context(), body.Action, body.Hashes, body.DeleteFiles); err != nil {
		writeError(w, http.StatusBadRequest, "action_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "操作已执行",
	})
}

func (s *Server) handleAddTorrent(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body downloader.AddTorrentRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if err := s.downloader.AddWithDefaults(r.Context(), body); err != nil {
		writeError(w, http.StatusBadRequest, "add_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已推送至下载器",
	})
}

func (s *Server) handleGetDownloaderSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	view, err := s.downloader.GetConfigView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config": view,
	})
}

func (s *Server) handleUpdateDownloaderSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body downloader.Config
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.downloader.SaveConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "下载器配置已保存",
		"config":  view,
	})
}

func (s *Server) handleTestDownloaderSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body downloader.Config
	_ = decodeJSON(r, &body)
	st, err := s.downloader.TestConnection(r.Context(), &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": st.Message,
		"status":  st,
	})
}

func (s *Server) handleSystemStorage(w http.ResponseWriter, _ *http.Request, _ *auth.SessionInfo) {
	freeBytes, totalBytes := queryDiskSpace(s.cfg.DataDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":       s.cfg.DataDir,
		"freeBytes":  freeBytes,
		"totalBytes": totalBytes,
	})
}
