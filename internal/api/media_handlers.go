package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/media"
)

func (s *Server) handleMediaDashboard(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	disp, _ := s.loadDashboardDisplay(r.Context())
	data := s.media.DashboardFiltered(r.Context(), disp.ShowTopStats, disp.ShowResume, disp.ShowLatest)
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleMediaImage(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	itemID := r.PathValue("itemId")
	kind := r.URL.Query().Get("kind")
	tag := r.URL.Query().Get("tag")

	data, contentType, err := s.media.GetImage(r.Context(), itemID, kind, tag)
	if err != nil {
		http.Error(w, "image unavailable", http.StatusNotFound)
		return
	}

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

func (s *Server) handleMediaRefresh(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.media.RefreshLibrary(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, "refresh_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已向媒体服务器发送扫描刷新指令",
	})
}

func (s *Server) handleMediaWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if apiKey == "" {
		if authz := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			apiKey = strings.TrimSpace(authz[7:])
		}
	}
	if apiKey == "" {
		apiKey = strings.TrimSpace(r.URL.Query().Get("apikey"))
	}
	if !s.media.VerifyWebhookKey(r.Context(), apiKey) {
		writeError(w, http.StatusUnauthorized, "invalid_api_key", "Webhook 密钥无效")
		return
	}

	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var payload map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &payload)
	}
	eventName := fmt.Sprint(payload["Event"])
	if eventName == "" || eventName == "<nil>" {
		eventName = fmt.Sprint(payload["NotificationType"])
	}
	if eventName == "<nil>" {
		eventName = "unknown"
	}
	log.Printf("[Webhook] 收到媒体服务器事件: %s", eventName)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "event": eventName})
}

func (s *Server) handleGetMediaSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	view, err := s.media.GetConfigView(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	webhookKey, err := s.media.GetOrCreateWebhookKey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":        view,
		"webhookUrl":    externalOrigin(r) + "/api/media/webhook",
		"hasWebhookKey": webhookKey != "",
	})
}

func (s *Server) handleRegenerateMediaWebhookKey(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	key, err := s.media.RegenerateWebhookKey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "webhook_key_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"webhookKey":    key,
		"hasWebhookKey": key != "",
		"message":       "已重新生成媒体服务器专用 Webhook 密钥",
	})
}

func (s *Server) handleUpdateMediaSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body media.Config
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.media.SaveConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "媒体服务器配置已保存",
		"config":  view,
	})
}

func (s *Server) handleTestMediaSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body media.Config
	_ = decodeJSON(r, &body)
	status, err := s.media.TestConnection(r.Context(), &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": fmt.Sprintf("连接成功！%s (%s)", status.ServerName, status.Version),
		"status":  status,
	})
}
