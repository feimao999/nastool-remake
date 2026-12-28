package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/logbus"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/transfer"
)

// NewDownloaderMonitorHandler bridges downloader monitor tasks to the transfer pipeline and log bus.
func NewDownloaderMonitorHandler(xfer *transfer.Service, bus *logbus.Bus) downloader.MonitorTransferFunc {
	return func(ctx context.Context, task downloader.MonitorTask) downloader.MonitorTransferOutcome {
		if xfer == nil {
			return downloader.MonitorTransferOutcome{Message: "文件整理服务未初始化"}
		}
		req := transfer.TransferRequest{
			SourcePath:      task.SourcePath,
			RecognitionRoot: task.SaveRoot,
			Mode:            transfer.Mode(task.TransferMode),
		}
		if task.Hint != nil && task.Hint.TMDBID > 0 {
			req.TMDBID = task.Hint.TMDBID
			req.SourceTitleHint = strings.TrimSpace(task.Hint.TitleRaw)
			if mt := strings.TrimSpace(task.Hint.MediaType); mt != "" {
				req.MediaType = recognizer.MediaType(mt)
			}
			if task.Hint.Season > 0 && req.MediaType != recognizer.MediaTypeMovie {
				req.HintSeason = task.Hint.Season
			}
			if bus != nil {
				bus.Info("transfer", fmt.Sprintf("[监控下载器:%s] 《%s》命中订阅直通记录，直接锁定 TMDB #%d（跳过 AI 盲猜）",
					task.ClientName, task.Name, task.Hint.TMDBID))
			}
		}
		rep, err := xfer.TransferPath(ctx, req)
		if err != nil {
			if bus != nil {
				bus.Warn("transfer", fmt.Sprintf("[监控下载器:%s] 《%s》转移失败：%v", task.ClientName, task.Name, err))
			}
			return downloader.MonitorTransferOutcome{Succeeded: false, Permanent: false, Message: err.Error()}
		}
		if rep.Succeeded > 0 {
			if bus != nil {
				bus.Info("transfer", fmt.Sprintf("[监控下载器:%s] 《%s》整理完成（成功 %d，跳过 %d）", task.ClientName, task.Name, rep.Succeeded, rep.Skipped))
			}
			return downloader.MonitorTransferOutcome{Succeeded: true, Message: "整理完成"}
		}
		if rep.Failed == 0 && (rep.Unmatched > 0 || rep.Skipped > 0) {
			if bus != nil {
				bus.Info("transfer", fmt.Sprintf("[监控下载器:%s] 《%s》无新增可转移文件（跳过 %d，未匹配 %d），标记已整理", task.ClientName, task.Name, rep.Skipped, rep.Unmatched))
			}
			return downloader.MonitorTransferOutcome{Succeeded: false, Permanent: true, Message: "无新增可转移文件"}
		}
		return downloader.MonitorTransferOutcome{Succeeded: false, Permanent: false, Message: "部分文件整理失败"}
	}
}

func (s *Server) handleDownloaderStats(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.URL.Query().Get("id")
	st := s.downloader.LightSpeedStats(r.Context(), id)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDownloaderOverview(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.URL.Query().Get("id")
	filter := r.URL.Query().Get("filter")
	ignoreIso := r.URL.Query().Get("ignoreIsolation") == "1" || r.URL.Query().Get("ignoreIsolation") == "true"
	ov := s.downloader.OverviewForClient(r.Context(), id, filter, ignoreIso)
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleDownloaderReconnect(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.URL.Query().Get("id")
	if id == "" {
		var body struct {
			ID string `json:"id"`
		}
		_ = decodeJSON(r, &body)
		id = body.ID
	}
	st := s.downloader.ReconnectClient(r.Context(), id)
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
		DownloaderID string   `json:"downloaderId"`
		Action       string   `json:"action"`
		Hashes       []string `json:"hashes"`
		DeleteFiles  bool     `json:"deleteFiles"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if len(body.Hashes) == 0 {
		writeError(w, http.StatusBadRequest, "missing_hashes", "请选择要操作的下载任务")
		return
	}
	if err := s.downloader.ControlTorrentsForClient(r.Context(), body.DownloaderID, body.Action, body.Hashes, body.DeleteFiles); err != nil {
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
	st, err := s.downloader.TestClientConnection(r.Context(), body.ID, &body)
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

func (s *Server) handleGetMultiDownloaders(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	view, err := s.downloader.GetMultiConfigView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleUpdateMultiDownloaders(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		DefaultID              string `json:"defaultId"`
		MonitorIntervalSeconds int    `json:"monitorIntervalSeconds"`
		SpeedPollSeconds       int    `json:"speedPollSeconds"`
		TorrentPollSeconds     int    `json:"torrentPollSeconds"`
		OfflineNotify          *bool  `json:"offlineNotify"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.downloader.SaveMultiSettings(r.Context(), body.DefaultID, body.MonitorIntervalSeconds, body.SpeedPollSeconds, body.TorrentPollSeconds, body.OfflineNotify)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  "下载器全局设置已保存",
		"settings": view,
	})
}

func (s *Server) handleSaveDownloaderClient(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body downloader.Config
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.downloader.SaveClientConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": fmt.Sprintf("下载器「%s」已保存", view.Name),
		"client":  view,
	})
}

func (s *Server) handleDeleteDownloaderClient(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.PathValue("id")
	view, err := s.downloader.DeleteClientConfig(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  "下载器已删除",
		"settings": view,
	})
}

func (s *Server) handleSetDefaultDownloaderClient(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.PathValue("id")
	view, err := s.downloader.SetDefaultClient(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "set_default_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  "默认下载器已更新",
		"settings": view,
	})
}

func (s *Server) handleSystemStorage(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	targetPath := s.cfg.DataDir
	customPath := false
	if basic, err := s.loadSystemBasic(r.Context()); err == nil && strings.TrimSpace(basic.StoragePath) != "" {
		targetPath = strings.TrimSpace(basic.StoragePath)
		customPath = true
	}
	freeBytes, totalBytes := queryDiskSpace(targetPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":       targetPath,
		"customPath": customPath,
		"freeBytes":  freeBytes,
		"totalBytes": totalBytes,
	})
}
