package api

import (
	"context"
	"net/http"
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
	SiteTitle   string `json:"siteTitle"`
	TMDBKey     string `json:"tmdbKey,omitempty"`
	HTTPProxy   string `json:"httpProxy"`
	LogLevel    string `json:"logLevel"`
	StoragePath string `json:"storagePath"`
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
	tmdbKey, _ := s.recognizer.LoadTMDBAndProxy(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"siteTitle":    cfg.SiteTitle,
		"hasTmdbKey":   strings.TrimSpace(tmdbKey) != "",
		"httpProxy":    cfg.HTTPProxy,
		"logLevel":     cfg.LogLevel,
		"storagePath":  cfg.StoragePath,
		"dataDir":      s.cfg.DataDir,
		"port":         s.cfg.Port,
		"disableLocal": s.auth.DisableLocalLogin(),
	})
}

func (s *Server) handleUpdateSystemSettings(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		SiteTitle   string `json:"siteTitle"`
		TMDBKey     string `json:"tmdbKey"`
		HTTPProxy   string `json:"httpProxy"`
		LogLevel    string `json:"logLevel"`
		StoragePath string `json:"storagePath"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}

	existing, err := s.loadSystemBasic(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "读取配置失败")
		return
	}

	next := SystemBasicSettings{
		SiteTitle:   strings.TrimSpace(body.SiteTitle),
		HTTPProxy:   strings.TrimSpace(body.HTTPProxy),
		LogLevel:    strings.ToLower(strings.TrimSpace(body.LogLevel)),
		StoragePath: strings.TrimSpace(body.StoragePath),
		TMDBKey:     existing.TMDBKey,
	}
	if next.SiteTitle == "" {
		next.SiteTitle = "Nastool Remake"
	}
	if next.LogLevel != "debug" && next.LogLevel != "info" && next.LogLevel != "warn" {
		next.LogLevel = "info"
	}
	if body.TMDBKey != "" {
		trimmedKey := strings.TrimSpace(body.TMDBKey)
		if trimmedKey != auth.SecretUnchangedSentinel {
			next.TMDBKey = trimmedKey
		}
	}

	if err := s.db.SetConfig(r.Context(), configKeySystemBasic, next); err != nil {
		writeError(w, http.StatusInternalServerError, "save_failed", "保存基础设置失败")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"message":     "基础设置已保存",
		"siteTitle":   next.SiteTitle,
		"httpProxy":   next.HTTPProxy,
		"logLevel":    next.LogLevel,
		"storagePath": next.StoragePath,
		"port":        s.cfg.Port,
	})
}

// handleRevealSecret returns a single saved API key / password on demand when the admin clicks reveal/copy.
func (s *Server) handleRevealSecret(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		Target string `json:"target"`
		ID     string `json:"id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	ctx := r.Context()
	target := strings.ToLower(strings.TrimSpace(body.Target))
	var val string

	switch target {
	case "tmdb":
		val, _ = s.recognizer.LoadTMDBAndProxy(ctx)
	case "media":
		cfg, err := s.media.GetConfig(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		val = cfg.APIKey
	case "media_webhook":
		key, err := s.media.GetOrCreateWebhookKey(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		val = key
	case "downloader":
		mcfg, err := s.downloader.GetMultiConfig(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		id := strings.TrimSpace(body.ID)
		for _, c := range mcfg.Clients {
			if (id == "" && c.ID == mcfg.DefaultID) || c.ID == id {
				val = c.Password
				break
			}
		}
	case "ai":
		cfg, err := s.recognizer.GetAIConfig(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		val = cfg.APIKey
	case "tavily":
		cfg, err := s.recognizer.GetAIConfig(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		val = cfg.TavilyAPIKey
	case "authentik":
		cfg, err := s.auth.GetAuthentikConfig(ctx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "reveal_failed", err.Error())
			return
		}
		val = cfg.ClientSecret
	case "notify":
		tok, err := s.notify.RevealChannelToken(ctx, body.ID)
		if err != nil {
			writeError(w, http.StatusNotFound, "reveal_failed", "未找到对应通知渠道")
			return
		}
		val = tok
	default:
		writeError(w, http.StatusBadRequest, "invalid_target", "不支持的密钥类型")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"value": val})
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
