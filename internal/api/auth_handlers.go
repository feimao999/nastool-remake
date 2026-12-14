package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	needsSetup, err := s.auth.NeedsSetup(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "读取系统初始化状态失败")
		return
	}

	akEnabled, akCfg, err := s.auth.IsAuthentikEnabled(ctx)
	if err != nil {
		akEnabled = false
	}
	buttonText := "使用 Authentik 登录"
	if akCfg.ButtonText != "" {
		buttonText = akCfg.ButtonText
	}

	session, ok := s.currentSession(r)
	resp := map[string]any{
		"needsSetup":          needsSetup,
		"authenticated":       ok,
		"disableLocalLogin":   s.auth.DisableLocalLogin(),
		"authentikEnabled":    akEnabled,
		"authentikButtonText": buttonText,
	}
	if ok && session != nil {
		resp["username"] = session.Username
		resp["authMethod"] = session.AuthMethod
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}

	res, err := s.auth.SetupAdmin(r.Context(), body.Username, body.Password, r.UserAgent(), clientIP(r))
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrAlreadyInitialized) {
			status = http.StatusConflict
		}
		writeError(w, status, "setup_failed", err.Error())
		return
	}

	setSessionCookie(w, r, res.Token, res.Session.ExpiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      res.Session.Username,
		"authMethod":    res.Session.AuthMethod,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}

	res, err := s.auth.LoginLocal(r.Context(), body.Username, body.Password, r.UserAgent(), clientIP(r))
	if err != nil {
		status := http.StatusUnauthorized
		switch {
		case errors.Is(err, auth.ErrLocalLoginDisabled):
			status = http.StatusForbidden
		case errors.Is(err, auth.ErrNotInitialized):
			status = http.StatusPreconditionRequired
		}
		writeError(w, status, "login_failed", err.Error())
		return
	}

	setSessionCookie(w, r, res.Token, res.Session.ExpiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      res.Session.Username,
		"authMethod":    res.Session.AuthMethod,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil {
		_ = s.auth.Logout(r.Context(), c.Value)
	}
	clearCookie(w, r, auth.SessionCookieName, "/")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request, session *auth.SessionInfo) {
	summary, err := s.auth.GetAdminSummary(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username":   summary.Username,
		"apiKey":     summary.APIKey,
		"authMethod": session.AuthMethod,
		"createdAt":  summary.CreatedAt,
		"updatedAt":  summary.UpdatedAt,
	})
}

func (s *Server) handleUpdatePassword(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewUsername     string `json:"newUsername"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式无效")
		return
	}
	if err := s.auth.UpdateCredentials(r.Context(), body.CurrentPassword, body.NewUsername, body.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, "update_failed", err.Error())
		return
	}
	summary, _ := s.auth.GetAdminSummary(r.Context())
	resp := map[string]any{"ok": true, "message": "账号密码已更新"}
	if summary != nil {
		resp["username"] = summary.Username
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRegenerateAPIKey(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	key, err := s.auth.RegenerateAPIKey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "regenerate_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apiKey":  key,
		"message": "API Key 已重新生成",
	})
}

func (s *Server) handleAuthentikLogin(w http.ResponseWriter, r *http.Request) {
	callbackURL := s.authentikCallbackURL(r)
	nextPath := sanitizeNextPath(r.URL.Query().Get("next"))
	authorizeURL, flowToken, err := s.auth.StartAuthentikFlow(r.Context(), callbackURL, "login", nextPath)
	if err != nil {
		http.Redirect(w, r, "/login?auth_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	setOIDCFlowCookie(w, r, flowToken)
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (s *Server) handleAuthentikBind(w http.ResponseWriter, r *http.Request, _ *auth.SessionInfo) {
	callbackURL := s.authentikCallbackURL(r)
	authorizeURL, flowToken, err := s.auth.StartAuthentikFlow(r.Context(), callbackURL, "bind", "/settings?tab=authentik")
	if err != nil {
		http.Redirect(w, r, "/settings?tab=authentik&auth_error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	setOIDCFlowCookie(w, r, flowToken)
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (s *Server) handleAuthentikCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		desc := strings.TrimSpace(q.Get("error_description"))
		msg := "Authentik 授权失败：" + errCode
		if desc != "" {
			msg += "（" + desc + "）"
		}
		target := "/login?auth_error=" + url.QueryEscape(msg)
		if _, ok := s.currentSession(r); ok {
			target = "/settings?tab=authentik&auth_error=" + url.QueryEscape(msg)
		}
		clearCookie(w, r, auth.OIDCFlowCookieName, "/api/auth/authentik")
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	flowToken := ""
	if c, err := r.Cookie(auth.OIDCFlowCookieName); err == nil {
		flowToken = c.Value
	}
	clearCookie(w, r, auth.OIDCFlowCookieName, "/api/auth/authentik")

	_, isAdminAuth := s.currentSession(r)
	res, err := s.auth.CompleteAuthentikFlow(
		r.Context(),
		q.Get("code"),
		q.Get("state"),
		flowToken,
		r.UserAgent(),
		clientIP(r),
		isAdminAuth,
	)
	if err != nil {
		target := "/login?auth_error=" + url.QueryEscape(err.Error())
		if isAdminAuth {
			target = "/settings?tab=authentik&auth_error=" + url.QueryEscape(err.Error())
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	if res.Mode == "bind" && res.Binding != nil {
		notice := "已成功绑定 Authentik 账号：" + res.Binding.Username
		http.Redirect(w, r, "/settings?tab=authentik&auth_notice="+url.QueryEscape(notice), http.StatusFound)
		return
	}

	if res.SessionResult != nil {
		setSessionCookie(w, r, res.SessionResult.Token, res.SessionResult.Session.ExpiresAt)
	}
	dest := "/"
	if res.NextPath != "" {
		dest = sanitizeNextPath("/" + res.NextPath)
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) authentikCallbackURL(r *http.Request) string {
	return externalOrigin(r) + "/api/auth/authentik/callback"
}

func externalOrigin(r *http.Request) string {
	scheme := "http"
	if proto := firstHeaderVal(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = strings.ToLower(proto)
	} else if r.TLS != nil {
		scheme = "https"
	}

	host := firstHeaderVal(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host
}

func firstHeaderVal(raw string) string {
	if raw == "" {
		return ""
	}
	part, _, _ := strings.Cut(raw, ",")
	return strings.TrimSpace(part)
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(firstHeaderVal(r.Header.Get("X-Forwarded-Proto")), "https")
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
}

func setOIDCFlowCookie(w http.ResponseWriter, r *http.Request, flowToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.OIDCFlowCookieName,
		Value:    flowToken,
		Path:     "/api/auth/authentik",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
}

func clearCookie(w http.ResponseWriter, r *http.Request, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
}

func sanitizeNextPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	return raw
}

func clientIP(r *http.Request) string {
	if xff := firstHeaderVal(r.Header.Get("X-Forwarded-For")); xff != "" {
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}
