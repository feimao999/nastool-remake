package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/feimao999/nastool-remake/internal/auth"
)

const (
	configKeySystemBasic      = "system.basic"
	configKeyDashboardDisplay = "dashboard.display"
)

// DashboardDisplaySettings controls which cards render on the home dashboard.
type DashboardDisplaySettings struct {
	ShowTopStats   bool `json:"showTopStats"`
	ShowResume     bool `json:"showResume"`
	ShowLatest     bool `json:"showLatest"`
	ShowDownloader bool `json:"showDownloader"`
}

func (s *Server) loadDashboardDisplay(ctx context.Context) (DashboardDisplaySettings, error) {
	cfg := DashboardDisplaySettings{
		ShowTopStats:   true,
		ShowResume:     true,
		ShowLatest:     true,
		ShowDownloader: true,
	}
	if s.db == nil {
		return cfg, nil
	}
	_, err := s.db.GetConfig(ctx, configKeyDashboardDisplay, &cfg)
	return cfg, err
}

func (s *Server) handleGetDashboardDisplay(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.loadDashboardDisplay(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "读取首页显示设置失败")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateDashboardDisplay(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body DashboardDisplaySettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if err := s.db.SetConfig(r.Context(), configKeyDashboardDisplay, body); err != nil {
		writeError(w, http.StatusInternalServerError, "save_failed", "保存首页显示设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  "首页显示设置已保存",
		"settings": body,
	})
}

// SystemBasicSettings stores basic application preferences.
type SystemBasicSettings struct {
	SiteTitle string `json:"siteTitle"`
	TMDBKey   string `json:"tmdbKey,omitempty"`
	HTTPProxy string `json:"httpProxy"`
	LogLevel  string `json:"logLevel"`
	WebPort   int    `json:"webPort,omitempty"`
}

func (s *Server) loadSystemBasic(ctx context.Context) (SystemBasicSettings, error) {
	cfg := SystemBasicSettings{
		SiteTitle: "Nastool Remake",
		LogLevel:  "info",
	}
	_, err := s.db.GetConfig(ctx, configKeySystemBasic, &cfg)
	if strings.TrimSpace(cfg.SiteTitle) == "" {
		cfg.SiteTitle = "Nastool Remake"
	}
	if strings.TrimSpace(cfg.LogLevel) == "" {
		cfg.LogLevel = "info"
	}
	return cfg, err
}

func (s *Server) handleGetSystemSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	cfg, err := s.loadSystemBasic(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "读取基础设置失败")
		return
	}
	webPort := cfg.WebPort
	if webPort <= 0 {
		if p, perr := strconv.Atoi(s.cfg.Port); perr == nil && p > 0 {
			webPort = p
		} else {
			webPort = 3000
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"siteTitle":    cfg.SiteTitle,
		"hasTmdbKey":   strings.TrimSpace(cfg.TMDBKey) != "",
		"httpProxy":    cfg.HTTPProxy,
		"logLevel":     cfg.LogLevel,
		"webPort":      webPort,
		"dataDir":      s.cfg.DataDir,
		"port":         s.cfg.Port,
		"disableLocal": s.auth.DisableLocalLogin(),
	})
}

func (s *Server) handleUpdateSystemSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		SiteTitle string `json:"siteTitle"`
		TMDBKey   string `json:"tmdbKey"`
		HTTPProxy string `json:"httpProxy"`
		LogLevel  string `json:"logLevel"`
		WebPort   int    `json:"webPort"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}

	existing, err := s.loadSystemBasic(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "读取旧配置失败")
		return
	}

	webPort := body.WebPort
	if webPort == 0 {
		webPort = existing.WebPort
	}
	if webPort < 0 || webPort > 65535 {
		writeError(w, http.StatusBadRequest, "invalid_port", "WEB 服务端口必须在 1 ~ 65535 之间")
		return
	}

	next := SystemBasicSettings{
		SiteTitle: strings.TrimSpace(body.SiteTitle),
		HTTPProxy: strings.TrimSpace(body.HTTPProxy),
		LogLevel:  strings.ToLower(strings.TrimSpace(body.LogLevel)),
		WebPort:   webPort,
	}
	if next.SiteTitle == "" {
		next.SiteTitle = "Nastool Remake"
	}
	if next.LogLevel != "debug" && next.LogLevel != "info" && next.LogLevel != "warn" {
		next.LogLevel = "info"
	}
	trimmedKey := strings.TrimSpace(body.TMDBKey)
	if trimmedKey == auth.SecretUnchangedSentinel {
		next.TMDBKey = existing.TMDBKey
	} else {
		next.TMDBKey = trimmedKey
	}

	if err := s.db.SetConfig(r.Context(), configKeySystemBasic, next); err != nil {
		writeError(w, http.StatusInternalServerError, "save_failed", "保存基础设置失败")
		return
	}

	restartRequired := next.WebPort > 0 && strconv.Itoa(next.WebPort) != s.cfg.Port
	msg := "基础设置已保存"
	if restartRequired {
		msg = "基础设置已保存；WEB 服务端口已设为 " + strconv.Itoa(next.WebPort) + "，重启服务或容器后生效"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"message":         msg,
		"restartRequired": restartRequired,
		"siteTitle":       next.SiteTitle,
		"hasTmdbKey":      strings.TrimSpace(next.TMDBKey) != "",
		"httpProxy":       next.HTTPProxy,
		"logLevel":        next.LogLevel,
		"webPort":         next.WebPort,
	})
}

func (s *Server) handleGetAuthentikSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	ctx := r.Context()
	view, err := s.auth.GetAuthentikConfigView(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	binding, err := s.auth.GetBinding(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":            view,
		"binding":           binding,
		"callbackUrl":       s.authentikCallbackURL(r),
		"disableLocalLogin": s.auth.DisableLocalLogin(),
	})
}

func (s *Server) handleUpdateAuthentikSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body auth.AuthentikConfig
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	view, err := s.auth.SaveAuthentikConfig(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "Authentik 配置已保存",
		"config":  view,
	})
}

func (s *Server) handleTestAuthentikSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body auth.AuthentikConfig
	_ = decodeJSON(r, &body)
	msg, err := s.auth.TestAuthentikConnection(r.Context(), &body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": msg,
	})
}

func (s *Server) handleUnbindAuthentik(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	if err := s.auth.ClearBinding(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "unbind_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已解除当前 Authentik 账号绑定",
	})
}
