package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/notify"
)

// --- Notification Handlers ---

func (s *Server) handleListNotifyChannels(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.notify.ListChannels(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "notify_list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateNotifyChannel(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body notify.Channel
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	item, err := s.notify.CreateChannel(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "notify_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUpdateNotifyChannel(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body notify.Channel
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	item, err := s.notify.UpdateChannel(r.Context(), r.PathValue("id"), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "notify_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteNotifyChannel(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.notify.DeleteChannel(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "notify_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTestNotifyChannel(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	simplified, err := s.notify.TestChannel(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "notify_test_failed", err.Error())
		return
	}
	msg := "带海报图文测试通知已发送，请在客户端查看效果！"
	if simplified {
		msg = "精简纯文字测试通知已发送，请在客户端查看效果！"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) handleTestDraftNotifyChannel(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body notify.Channel
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	simplified, err := s.notify.TestDraftChannel(r.Context(), body.ID, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "notify_test_failed", err.Error())
		return
	}
	msg := "带海报图文测试通知已发送，请在客户端查看效果！"
	if simplified {
		msg = "精简纯文字测试通知已发送，请在客户端查看效果！"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (s *Server) handleListNotifyLogs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	items, err := s.notify.ListLogs(r.Context(), 80)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "notify_logs_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// --- Backup & Restore Handlers ---

func (s *Server) handleBackupInfo(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	info, err := s.backup.GetInfo(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup_info_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	inc := r.URL.Query().Get("includeHistory")
	includeHistory := inc == "1" || strings.EqualFold(inc, "true")

	tmpFile, err := os.CreateTemp("", "nastool-dl-bk-*.zip")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := s.backup.CreateBackupZip(r.Context(), includeHistory, tmpPath); err != nil {
		writeError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}

	modeTag := "config"
	if includeHistory {
		modeTag = "full"
	}
	dlName := fmt.Sprintf("nastool-backup-%s-%s.zip", modeTag, time.Now().Format("20060102-150405"))
	s.logBus.Info("backup", fmt.Sprintf("已生成备份文件：%s (包含历史=%v)", dlName, includeHistory))

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dlName))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, tmpPath)
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请先选择要恢复的 .zip 备份文件")
		return
	}
	defer func() { _ = file.Close() }()

	tmpZip, err := os.CreateTemp("", "nastool-upload-*.zip")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "restore_failed", err.Error())
		return
	}
	tmpPath := tmpZip.Name()
	defer func() {
		_ = tmpZip.Close()
		_ = os.Remove(tmpPath)
	}()

	written, err := io.Copy(tmpZip, file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}

	res, err := s.backup.RestoreFromZip(r.Context(), tmpZip, written)
	if err != nil {
		s.logBus.Error("backup", fmt.Sprintf("恢复备份失败：%v", err))
		writeError(w, http.StatusBadRequest, "restore_failed", err.Error())
		return
	}
	s.logBus.Info("backup", res.Message)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"message":      res.Message,
		"snapshotFile": res.SnapshotFile,
	})
}

func (s *Server) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	p, err := s.backup.SnapshotPath(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusNotFound, "snapshot_not_found", "快照文件不存在")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(p)))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

func (s *Server) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.backup.DeleteSnapshot(r.PathValue("name")); err != nil {
		writeError(w, http.StatusBadRequest, "snapshot_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Live Logs (SSE) ---

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	level := r.URL.Query().Get("level")
	source := r.URL.Query().Get("source")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.logBus.Recent(level, source, limit),
	})
}

func (s *Server) handleClearLogs(w http.ResponseWriter, _ *http.Request, _ *auth.SessionInfo) {
	s.logBus.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleExportLogs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	level := r.URL.Query().Get("level")
	source := r.URL.Query().Get("source")
	entries := s.logBus.Recent(level, source, 2000)

	var sb strings.Builder
	sb.WriteString("# Nastool Remake 诊断日志导出\n")
	sb.WriteString(fmt.Sprintf("# 版本: %s | 导出时间: %s\n", s.cfg.Version, time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("# 筛选条件: level=%s source=%s | 共 %d 条\n",
		defaultIfEmpty(strings.TrimSpace(level), "ALL"),
		defaultIfEmpty(strings.TrimSpace(source), "all"),
		len(entries),
	))
	sb.WriteString("# ============================================================\n\n")
	for _, e := range entries {
		sb.WriteString(fmt.Sprintf("%s [%s] [%s] %s\n", e.Time, e.Level, e.Source, e.Message))
	}

	filename := fmt.Sprintf("nastool-remake-logs-%s.txt", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(sb.String()))
}

func defaultIfEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func (s *Server) tryAcquireSSE() bool {
	for {
		cur := s.sseActive.Load()
		if cur >= maxSSEConnections {
			return false
		}
		if s.sseActive.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

func (s *Server) handleStreamLogs(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "当前连接不支持实时流推送")
		return
	}
	if !s.tryAcquireSSE() {
		writeError(w, http.StatusServiceUnavailable, "sse_limit_reached", "实时日志连接数已达上限，请关闭多余页面后重试")
		return
	}
	defer s.sseActive.Add(-1)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	levelFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level")))
	sourceFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))

	// Subscribe before reading recent snapshot so no entry in between is dropped.
	ch, unsub := s.logBus.Subscribe()
	defer unsub()

	recent := s.logBus.Recent(levelFilter, sourceFilter, 250)
	var lastSentID int64
	for _, entry := range recent {
		if encoded, err := json.Marshal(entry); err == nil {
			_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", encoded)
			lastSentID = entry.ID
		}
	}
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case entry, open := <-ch:
			if !open {
				return
			}
			if entry.ID <= lastSentID {
				continue
			}
			if levelFilter != "" && levelFilter != "ALL" && entry.Level != levelFilter {
				continue
			}
			if sourceFilter != "" && sourceFilter != "all" && strings.ToLower(entry.Source) != sourceFilter {
				continue
			}
			if encoded, err := json.Marshal(entry); err == nil {
				_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", encoded)
				flusher.Flush()
			}
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// --- Scheduler Console ---

type schedulerTaskView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Interval    string `json:"interval"`
	LastRunAt   string `json:"lastRunAt"`
	NextRunAt   string `json:"nextRunAt"`
}

func (s *Server) handleListSchedulerTasks(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	mLast, mNext := s.mikan.SchedulerStats()
	sLast, sNext := s.subscribe.SchedulerStats()
	dLast, dNext := s.downloader.MonitorSchedulerStats()

	formatTime := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339)
	}

	syncDirs, _ := s.transfer.ListSyncDirs(r.Context())
	enabledSync := 0
	for _, d := range syncDirs {
		if d.Enabled {
			enabledSync++
		}
	}

	dlCfg, _ := s.downloader.GetMultiConfig(r.Context())
	monitoredCount := 0
	for _, c := range dlCfg.Clients {
		if c.Enable && c.Host != "" && c.Monitor {
			monitoredCount++
		}
	}

	tasks := []schedulerTaskView{
		{
			ID:          "downloader_monitor",
			Name:        fmt.Sprintf("下载器监控转移（已开启 %d 台）", monitoredCount),
			Description: "定期检查开启「监控」的下载器已完成任务，按标签/目录隔离规则自动识别入库并打「已整理」标签或删种",
			Interval:    fmt.Sprintf("每 %d 秒巡检一次", dlCfg.MonitorIntervalSeconds),
			LastRunAt:   formatTime(dLast),
			NextRunAt:   formatTime(dNext),
		},
		{
			ID:          "mikan_poll",
			Name:        "Mikan 订阅巡检",
			Description: "定期检查所有已启用的 Mikan 订阅 RSS 与 TMDB 分集状态（单项默认 120 分钟间隔）",
			Interval:    "每 5 分钟唤醒检查到期订阅",
			LastRunAt:   formatTime(mLast),
			NextRunAt:   formatTime(mNext),
		},
		{
			ID:          "subscribe_poll",
			Name:        "影视与通用 RSS 巡检",
			Description: "定期刷新电影/电视剧订阅缺集状态并拉取自定义 RSS 任务（默认 120 分钟间隔）",
			Interval:    "每 5 分钟唤醒检查到期任务",
			LastRunAt:   formatTime(sLast),
			NextRunAt:   formatTime(sNext),
		},
		{
			ID:          "sync_scan",
			Name:        fmt.Sprintf("媒体目录同步扫描（已启用 %d 条规则）", enabledSync),
			Description: "实时监控已启用目录；可随时手动全量扫描已启用的监控目录",
			Interval:    "实时监听 + 30 秒兼容轮询",
			LastRunAt:   "",
			NextRunAt:   "",
		},
	}

	if xferCfg, err := s.transfer.GetSettings(r.Context()); err == nil && xferCfg.MediaRefreshMode == "scheduled" {
		pending := s.transfer.GetPendingMediaRefresh(r.Context())
		desc := fmt.Sprintf("每天 %s 检查：当日有整理入库记录时自动刷新 Emby / Jellyfin，无入库则跳过（当前暂无待刷新记录）", xferCfg.MediaRefreshTime)
		if pending.Dirty {
			desc = fmt.Sprintf("每天 %s 检查：当前已累计 %d 个新整理文件等待刷新", xferCfg.MediaRefreshTime, pending.PendingCount)
		}
		tasks = append(tasks, schedulerTaskView{
			ID:          "media_refresh",
			Name:        "媒体库定时集中刷新",
			Description: desc,
			Interval:    fmt.Sprintf("每日 %s（有入库才触发）", xferCfg.MediaRefreshTime),
			LastRunAt:   pending.LastRefreshAt,
			NextRunAt:   "",
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleRunSchedulerTask(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	switch id {
	case "downloader_monitor":
		if s.downloader.IsMonitorRunning() {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": "下载器监控转移正在后台运行中，可在「实时日志」查看进度",
			})
			return
		}
		go func() {
			rep, err := s.downloader.RunMonitorTransfer(context.Background(), "", NewDownloaderMonitorHandler(s.transfer, s.logBus))
			if err != nil {
				s.logBus.Warn("transfer", "手动触发下载器监控转移异常："+err.Error())
				return
			}
			msg := fmt.Sprintf("下载器监控转移完成：检查 %d 台下载器，处理 %d 个任务（成功 %d，跳过/待确认 %d）",
				rep.CheckedClients, rep.MatchedTasks, rep.Succeeded, rep.Failed)
			s.logBus.Info("transfer", msg)
		}()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已在后台启动下载器监控转移（大体积合集不限时长），可在「实时日志」查看进度",
		})
	case "mikan_poll":
		checked := s.mikan.RunDueChecks(ctx)
		msg := fmt.Sprintf("Mikan 巡检完成，本次检查了 %d 个到期订阅", checked)
		s.logBus.Info("mikan", msg)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	case "subscribe_poll":
		ran := s.subscribe.RunDueTasks(ctx)
		msg := fmt.Sprintf("影视与 RSS 巡检完成，本次执行了 %d 个到期 RSS 任务", ran)
		s.logBus.Info("subscribe", msg)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	case "sync_scan":
		if !s.syncScanRunning.CompareAndSwap(false, true) {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": "目录同步扫描正在后台运行中，可在「实时日志」查看进度",
			})
			return
		}
		go func() {
			defer s.syncScanRunning.Store(false)
			rep, err := s.transfer.RunSyncDir(context.Background(), 0)
			if err != nil {
				s.logBus.Warn("transfer", "手动触发目录同步扫描失败："+err.Error())
				return
			}
			msg := fmt.Sprintf("目录同步扫描完成：共 %d 个文件，成功 %d，跳过 %d，未匹配 %d",
				rep.TotalFiles, rep.Succeeded, rep.Skipped, rep.Unmatched)
			s.logBus.Info("transfer", msg)
		}()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已在后台启动目录同步扫描（大体积合集不限时长），可在「实时日志」查看进度",
		})
	case "media_refresh":
		if err := s.transfer.TriggerScheduledMediaRefreshNow(ctx); err != nil {
			writeError(w, http.StatusBadRequest, "media_refresh_failed", err.Error())
			return
		}
		msg := "已向 Emby / Jellyfin 发送媒体库刷新指令，并清空待刷新标记"
		s.logBus.Info("transfer", msg)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	default:
		writeError(w, http.StatusNotFound, "task_not_found", "计划任务不存在")
	}
}
