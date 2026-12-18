package auth

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ConfigKeyAuthentik        = "authentik.config"
	ConfigKeyAuthentikBinding = "authentik.binding"
	SecretUnchangedSentinel   = "__UNCHANGED__"
)

// AuthentikConfig holds stored OIDC provider settings.
type AuthentikConfig struct {
	Enable             bool   `json:"enable"`
	Issuer             string `json:"issuer"`
	ClientID           string `json:"clientId"`
	ClientSecret       string `json:"clientSecret,omitempty"`
	ButtonText         string `json:"buttonText"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
}

// AuthentikConfigView returns non-sensitive OIDC settings for API responses.
type AuthentikConfigView struct {
	Enable             bool   `json:"enable"`
	Issuer             string `json:"issuer"`
	ClientID           string `json:"clientId"`
	HasClientSecret    bool   `json:"hasClientSecret"`
	ButtonText         string `json:"buttonText"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
}

// AuthentikBinding stores the sole bound Authentik identity (verified via sub).
type AuthentikBinding struct {
	Sub      string `json:"sub"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	BoundAt  string `json:"boundAt"`
}

// AuthentikClaims represents verified user attributes returned by OIDC.
type AuthentikClaims struct {
	Sub      string `json:"sub"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
}

// AuthentikCallbackResult summarizes a completed bind or login callback.
type AuthentikCallbackResult struct {
	Mode          string
	NextPath      string
	Binding       *AuthentikBinding
	SessionResult *SessionResult
}

type discoveryDoc struct {
	Issuer                           string   `json:"issuer"`
	AuthorizationEndpoint            string   `json:"authorization_endpoint"`
	TokenEndpoint                    string   `json:"token_endpoint"`
	UserinfoEndpoint                 string   `json:"userinfo_endpoint"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

type cachedDiscovery struct {
	expiresAt time.Time
	doc       discoveryDoc
}

// GetAuthentikConfig reads normalized Authentik configuration from system_config.
func (s *Service) GetAuthentikConfig(ctx context.Context) (AuthentikConfig, error) {
	var cfg AuthentikConfig
	_, err := s.db.GetConfig(ctx, ConfigKeyAuthentik, &cfg)
	if err != nil {
		return AuthentikConfig{}, err
	}
	cfg.Issuer = strings.TrimSpace(cfg.Issuer)
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.ButtonText = strings.TrimSpace(cfg.ButtonText)
	if cfg.ButtonText == "" {
		cfg.ButtonText = "使用 Authentik 登录"
	}
	return cfg, nil
}

// GetAuthentikConfigView returns safe settings omitting the actual client secret.
func (s *Service) GetAuthentikConfigView(ctx context.Context) (AuthentikConfigView, error) {
	cfg, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return AuthentikConfigView{}, err
	}
	return AuthentikConfigView{
		Enable:             cfg.Enable,
		Issuer:             cfg.Issuer,
		ClientID:           cfg.ClientID,
		HasClientSecret:    cfg.ClientSecret != "",
		ButtonText:         cfg.ButtonText,
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}, nil
}

// SaveAuthentikConfig stores OIDC configuration while preserving the existing secret when unchanged.
func (s *Service) SaveAuthentikConfig(ctx context.Context, input AuthentikConfig) (AuthentikConfigView, error) {
	existing, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return AuthentikConfigView{}, err
	}

	next := AuthentikConfig{
		Enable:             input.Enable,
		Issuer:             strings.TrimSpace(input.Issuer),
		ClientID:           strings.TrimSpace(input.ClientID),
		ButtonText:         strings.TrimSpace(input.ButtonText),
		InsecureSkipVerify: input.InsecureSkipVerify,
	}
	if next.ButtonText == "" {
		next.ButtonText = "使用 Authentik 登录"
	}
	secretInput := strings.TrimSpace(input.ClientSecret)
	if secretInput == SecretUnchangedSentinel {
		next.ClientSecret = existing.ClientSecret
	} else {
		next.ClientSecret = secretInput
	}

	if next.Issuer != "" {
		if _, _, err := NormalizeDiscoveryURL(next.Issuer); err != nil {
			return AuthentikConfigView{}, err
		}
	}

	if err := s.db.SetConfig(ctx, ConfigKeyAuthentik, next); err != nil {
		return AuthentikConfigView{}, err
	}
	s.ClearDiscoveryCache()

	return AuthentikConfigView{
		Enable:             next.Enable,
		Issuer:             next.Issuer,
		ClientID:           next.ClientID,
		HasClientSecret:    next.ClientSecret != "",
		ButtonText:         next.ButtonText,
		InsecureSkipVerify: next.InsecureSkipVerify,
	}, nil
}

// IsAuthentikEnabled reports whether Authentik login is enabled and minimally configured.
func (s *Service) IsAuthentikEnabled(ctx context.Context) (bool, AuthentikConfig, error) {
	cfg, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return false, AuthentikConfig{}, err
	}
	return cfg.Enable && cfg.Issuer != "" && cfg.ClientID != "", cfg, nil
}

// ClearDiscoveryCache invalidates cached OIDC discovery documents.
func (s *Service) ClearDiscoveryCache() {
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	clear(s.discoveryCache)
}

// NormalizeDiscoveryURL validates and resolves the OpenID Connect discovery URL from an issuer or full URL.
func NormalizeDiscoveryURL(issuer string) (discoveryURL, cleanIssuer string, err error) {
	text := strings.TrimSpace(issuer)
	if text == "" {
		return "", "", errors.New("请先填写 Authentik Issuer / Discovery 地址")
	}
	parsed, parseErr := url.Parse(text)
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", errors.New("Issuer 地址格式无效，必须以 http:// 或 https:// 开头")
	}
	clean := strings.TrimRight(text, "/")
	const suffix = "/.well-known/openid-configuration"
	if strings.HasSuffix(clean, suffix) {
		return clean, strings.TrimRight(strings.TrimSuffix(clean, suffix), "/"), nil
	}
	return clean + suffix, clean, nil
}

func (s *Service) oidcHTTPClient(insecureSkipVerify bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if insecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user-controlled LAN self-signed option
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
	}
}

func (s *Service) discover(ctx context.Context, cfg AuthentikConfig, forceRefresh bool) (discoveryDoc, error) {
	discoveryURL, _, err := NormalizeDiscoveryURL(cfg.Issuer)
	if err != nil {
		return discoveryDoc{}, err
	}

	cacheKey := fmt.Sprintf("%s|insecure=%v", discoveryURL, cfg.InsecureSkipVerify)
	now := time.Now()
	if !forceRefresh {
		s.discoveryMu.Lock()
		if cached, ok := s.discoveryCache[cacheKey]; ok && cached.expiresAt.After(now) {
			s.discoveryMu.Unlock()
			return cached.doc, nil
		}
		s.discoveryMu.Unlock()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return discoveryDoc{}, fmt.Errorf("构造 Discovery 请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.oidcHTTPClient(cfg.InsecureSkipVerify).Do(req)
	if err != nil {
		return discoveryDoc{}, fmt.Errorf("无法连接 Authentik Discovery 地址：%v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return discoveryDoc{}, fmt.Errorf("Authentik Discovery 返回异常状态码 HTTP %d", resp.StatusCode)
	}
	var doc discoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return discoveryDoc{}, errors.New("Authentik Discovery 返回内容不是有效的 JSON")
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return discoveryDoc{}, errors.New("Authentik Discovery 缺少 authorization_endpoint 或 token_endpoint")
	}

	s.discoveryMu.Lock()
	s.discoveryCache[cacheKey] = cachedDiscovery{
		expiresAt: now.Add(discoveryTTL),
		doc:       doc,
	}
	s.discoveryMu.Unlock()
	return doc, nil
}

// TestAuthentikConnection verifies connectivity to an Authentik issuer (saved or unsaved override).
func (s *Service) TestAuthentikConnection(ctx context.Context, override *AuthentikConfig) (string, error) {
	cfg, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return "", err
	}
	if override != nil {
		if v := strings.TrimSpace(override.Issuer); v != "" {
			cfg.Issuer = v
		}
		if v := strings.TrimSpace(override.ClientID); v != "" {
			cfg.ClientID = v
		}
		cfg.InsecureSkipVerify = override.InsecureSkipVerify
	}
	if cfg.Issuer == "" {
		return "", errors.New("请先填写 Authentik Issuer / Discovery 地址")
	}
	if cfg.ClientID == "" {
		return "", errors.New("请先填写 Client ID")
	}

	doc, err := s.discover(ctx, cfg, true)
	if err != nil {
		return "", err
	}
	label := doc.Issuer
	if label == "" {
		label = cfg.Issuer
	}
	return fmt.Sprintf("连接成功！已识别 OIDC 服务：%s", label), nil
}

// StartAuthentikFlow generates PKCE + state/nonce and returns the authorization URL and browser flow cookie token.
func (s *Service) StartAuthentikFlow(ctx context.Context, callbackURL, mode, nextPath string) (authorizeURL, flowToken string, err error) {
	cfg, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return "", "", err
	}
	if cfg.ClientID == "" || cfg.Issuer == "" {
		return "", "", errors.New("尚未完整配置 Authentik Issuer 和 Client ID")
	}
	if mode == "login" && !cfg.Enable {
		return "", "", errors.New("尚未启用 Authentik 登录")
	}

	doc, err := s.discover(ctx, cfg, false)
	if err != nil {
		return "", "", err
	}

	state, err := GenerateToken(24)
	if err != nil {
		return "", "", err
	}
	nonce, err := GenerateToken(24)
	if err != nil {
		return "", "", err
	}
	codeVerifier, err := GenerateToken(48)
	if err != nil {
		return "", "", err
	}
	flowToken, err = GenerateToken(24)
	if err != nil {
		return "", "", err
	}

	now := time.Now().UTC()
	_, _ = s.db.SQL().ExecContext(ctx, `DELETE FROM oidc_states WHERE expires_at <= ?`, now.Format(time.RFC3339))

	_, err = s.db.SQL().ExecContext(
		ctx,
		`INSERT INTO oidc_states (state, flow_hash, nonce, code_verifier, mode, next_path, redirect_uri, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		state,
		SHA256Hex(flowToken),
		nonce,
		codeVerifier,
		mode,
		strings.TrimLeft(nextPath, "/"),
		callbackURL,
		now.Add(oidcStateTTL).Format(time.RFC3339),
		now.Format(time.RFC3339),
	)
	if err != nil {
		return "", "", fmt.Errorf("保存 OIDC 登录状态失败: %w", err)
	}

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", callbackURL)
	q.Set("scope", "openid profile email")
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", pkceS256Challenge(codeVerifier))
	q.Set("code_challenge_method", "S256")

	sep := "?"
	if strings.Contains(doc.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	return doc.AuthorizationEndpoint + sep + q.Encode(), flowToken, nil
}

// CompleteAuthentikFlow consumes the one-time OIDC state, exchanges the code, and executes login or binding.
func (s *Service) CompleteAuthentikFlow(
	ctx context.Context,
	code, state, flowToken, userAgent, ip string,
	isAdminAuthenticated bool,
) (*AuthentikCallbackResult, error) {
	if strings.TrimSpace(state) == "" {
		return nil, errors.New("缺少安全校验参数（state），请重试")
	}

	var flowHash, nonce, codeVerifier, mode, nextPath, redirectURI, expRaw string
	err := s.db.SQL().QueryRowContext(
		ctx,
		`SELECT flow_hash, nonce, code_verifier, mode, next_path, redirect_uri, expires_at
		 FROM oidc_states WHERE state = ?`,
		state,
	).Scan(&flowHash, &nonce, &codeVerifier, &mode, &nextPath, &redirectURI, &expRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("登录会话已过期或无效，请重试")
	}
	if err != nil {
		return nil, err
	}

	// One-time consumption: delete immediately even if downstream checks fail.
	_, _ = s.db.SQL().ExecContext(ctx, `DELETE FROM oidc_states WHERE state = ?`, state)

	exp, parseErr := time.Parse(time.RFC3339, expRaw)
	if parseErr != nil || time.Now().UTC().After(exp) {
		return nil, errors.New("Authentik 登录已超时，请重新发起")
	}
	if flowToken == "" || !ConstantTimeEqual(flowHash, SHA256Hex(flowToken)) {
		return nil, errors.New("安全校验（browser flow）失败，请从当前浏览器重新发起")
	}
	if mode == "bind" && !isAdminAuthenticated {
		return nil, errors.New("绑定 Authentik 账号需要先登录本地管理员")
	}
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("Authentik 未返回授权码（code）")
	}

	cfg, err := s.GetAuthentikConfig(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := s.discover(ctx, cfg, false)
	if err != nil {
		return nil, err
	}

	claims, err := s.exchangeAndFetchClaims(ctx, cfg, doc, code, redirectURI, codeVerifier, nonce)
	if err != nil {
		return nil, err
	}

	if mode == "bind" {
		binding, err := s.SaveBinding(ctx, claims, cfg.Issuer)
		if err != nil {
			return nil, err
		}
		return &AuthentikCallbackResult{
			Mode:     "bind",
			NextPath: nextPath,
			Binding:  &binding,
		}, nil
	}

	if err := s.VerifyBoundUser(ctx, claims); err != nil {
		return nil, err
	}
	admin, err := s.GetAdminSummary(ctx)
	if err != nil {
		return nil, err
	}
	sessionRes, err := s.createSession(ctx, admin.Username, "authentik", userAgent, ip)
	if err != nil {
		return nil, err
	}
	return &AuthentikCallbackResult{
		Mode:          "login",
		NextPath:      nextPath,
		SessionResult: sessionRes,
	}, nil
}

func (s *Service) exchangeAndFetchClaims(
	ctx context.Context,
	cfg AuthentikConfig,
	doc discoveryDoc,
	code, redirectURI, codeVerifier, expectedNonce string,
) (AuthentikClaims, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)

	useBasicAuth := false
	if cfg.ClientSecret != "" {
		if len(doc.TokenEndpointAuthMethodsSupported) == 0 || containsString(doc.TokenEndpointAuthMethodsSupported, "client_secret_basic") {
			useBasicAuth = true
		} else {
			form.Set("client_id", cfg.ClientID)
			form.Set("client_secret", cfg.ClientSecret)
		}
	} else {
		form.Set("client_id", cfg.ClientID)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, doc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return AuthentikClaims{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if useBasicAuth {
		req.SetBasicAuth(cfg.ClientID, cfg.ClientSecret)
	}

	client := s.oidcHTTPClient(cfg.InsecureSkipVerify)
	tokenResp, err := client.Do(req)
	if err != nil {
		return AuthentikClaims{}, fmt.Errorf("向 Authentik 换取 Token 失败：%v", err)
	}
	defer func() { _ = tokenResp.Body.Close() }()

	rawBody, _ := io.ReadAll(io.LimitReader(tokenResp.Body, 1<<20))
	if tokenResp.StatusCode != http.StatusOK {
		var errPayload struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		_ = json.Unmarshal(rawBody, &errPayload)
		detail := errPayload.ErrorDescription
		if detail == "" {
			detail = errPayload.Error
		}
		if detail == "" {
			detail = truncate(string(rawBody), 120)
		}
		return AuthentikClaims{}, fmt.Errorf("Authentik Token 端点拒绝请求（HTTP %d）：%s", tokenResp.StatusCode, detail)
	}

	var tokenData struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.Unmarshal(rawBody, &tokenData); err != nil {
		return AuthentikClaims{}, errors.New("Authentik 返回的 Token 响应不是有效的 JSON")
	}

	idClaims := parseJWTPayload(tokenData.IDToken)
	if len(idClaims) > 0 {
		expectedIssuer := firstNonEmpty(doc.Issuer, cfg.Issuer)
		if err := validateIDTokenClaims(idClaims, expectedIssuer, cfg.ClientID, expectedNonce, time.Now().UTC()); err != nil {
			return AuthentikClaims{}, err
		}
	}

	var userinfoClaims map[string]any
	if doc.UserinfoEndpoint != "" && tokenData.AccessToken != "" {
		uiReq, uiErr := http.NewRequestWithContext(ctx, http.MethodGet, doc.UserinfoEndpoint, nil)
		if uiErr == nil {
			uiReq.Header.Set("Authorization", "Bearer "+tokenData.AccessToken)
			uiReq.Header.Set("Accept", "application/json")
			uiResp, doErr := client.Do(uiReq)
			if doErr == nil {
				defer func() { _ = uiResp.Body.Close() }()
				if uiResp.StatusCode == http.StatusOK {
					_ = json.NewDecoder(io.LimitReader(uiResp.Body, 1<<20)).Decode(&userinfoClaims)
				} else if len(idClaims) == 0 {
					return AuthentikClaims{}, fmt.Errorf("获取 Authentik 用户信息失败：HTTP %d", uiResp.StatusCode)
				}
			} else if len(idClaims) == 0 {
				return AuthentikClaims{}, fmt.Errorf("获取 Authentik 用户信息失败：%v", doErr)
			}
		}
	}

	idSub := stringClaim(idClaims, "sub")
	uiSub := stringClaim(userinfoClaims, "sub")
	if idSub != "" && uiSub != "" && idSub != uiSub {
		return AuthentikClaims{}, errors.New("Authentik 返回的用户身份不一致，请重试")
	}

	merged := make(map[string]any)
	for k, v := range idClaims {
		merged[k] = v
	}
	for k, v := range userinfoClaims {
		merged[k] = v
	}

	sub := stringClaim(merged, "sub")
	if sub == "" {
		return AuthentikClaims{}, errors.New("Authentik 未返回用户唯一标识（sub），请检查 Scope 是否包含 openid")
	}

	username := firstNonEmpty(
		stringClaim(merged, "preferred_username"),
		stringClaim(merged, "nickname"),
		stringClaim(merged, "name"),
		stringClaim(merged, "email"),
		sub,
	)

	return AuthentikClaims{
		Sub:      sub,
		Username: username,
		Email:    stringClaim(merged, "email"),
		Name:     stringClaim(merged, "name"),
	}, nil
}

// GetBinding returns the currently bound Authentik identity if configured.
func (s *Service) GetBinding(ctx context.Context) (*AuthentikBinding, error) {
	var binding AuthentikBinding
	ok, err := s.db.GetConfig(ctx, ConfigKeyAuthentikBinding, &binding)
	if err != nil {
		return nil, err
	}
	if !ok || strings.TrimSpace(binding.Sub) == "" {
		return nil, nil
	}
	return &binding, nil
}

// SaveBinding persists the bound Authentik identity into SQLite.
func (s *Service) SaveBinding(ctx context.Context, claims AuthentikClaims, issuer string) (AuthentikBinding, error) {
	binding := AuthentikBinding{
		Sub:      strings.TrimSpace(claims.Sub),
		Username: strings.TrimSpace(claims.Username),
		Email:    strings.TrimSpace(claims.Email),
		Name:     strings.TrimSpace(claims.Name),
		Issuer:   strings.TrimSpace(issuer),
		BoundAt:  time.Now().Local().Format("2006-01-02 15:04:05"),
	}
	if err := s.db.SetConfig(ctx, ConfigKeyAuthentikBinding, binding); err != nil {
		return AuthentikBinding{}, err
	}
	return binding, nil
}

// ClearBinding removes the currently bound Authentik identity.
func (s *Service) ClearBinding(ctx context.Context) error {
	return s.db.SetConfig(ctx, ConfigKeyAuthentikBinding, AuthentikBinding{})
}

// VerifyBoundUser ensures incoming Authentik claims match the sole bound sub.
func (s *Service) VerifyBoundUser(ctx context.Context, claims AuthentikClaims) error {
	binding, err := s.GetBinding(ctx)
	if err != nil {
		return err
	}
	if binding == nil || binding.Sub == "" {
		hint := "尚未绑定 Authentik 账号，请先使用本地账号登录后在「设置 → Authentik」中完成绑定"
		if s.disableLocalLogin {
			hint += "（当前已禁用本地登录，请先将 DISABLE_LOCAL_LOGIN 改回 false 后完成绑定）"
		}
		return errors.New(hint)
	}
	if claims.Sub == "" || !ConstantTimeEqual(binding.Sub, claims.Sub) {
		return errors.New("该 Authentik 账号与当前系统绑定的账号不匹配，已拒绝登录")
	}
	return nil
}

func pkceS256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func parseJWTPayload(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil
	}
	return claims
}

func validateIDTokenClaims(claims map[string]any, expectedIssuer, expectedClientID, expectedNonce string, now time.Time) error {
	if rawNonce, hasNonce := claims["nonce"]; hasNonce {
		nonceStr := strings.TrimSpace(fmt.Sprint(rawNonce))
		if expectedNonce == "" || !ConstantTimeEqual(expectedNonce, nonceStr) {
			return errors.New("安全校验（nonce）失败，请重试")
		}
	}
	if iss := stringClaim(claims, "iss"); iss != "" && strings.TrimSpace(expectedIssuer) != "" {
		gotIss := strings.TrimRight(iss, "/")
		wantIss := strings.TrimRight(strings.TrimSpace(expectedIssuer), "/")
		if !strings.EqualFold(gotIss, wantIss) {
			return errors.New("Authentik ID Token 签发者（iss）不匹配，请检查配置")
		}
	}
	if rawAud, hasAud := claims["aud"]; hasAud && strings.TrimSpace(expectedClientID) != "" {
		if !audContains(rawAud, strings.TrimSpace(expectedClientID)) {
			return errors.New("Authentik ID Token 受众（aud）与应用 Client ID 不匹配")
		}
	}
	const skewSeconds int64 = 60
	if exp, ok := numericClaim(claims, "exp"); ok {
		if now.Unix() > exp+skewSeconds {
			return errors.New("Authentik ID Token 已过期，请重新登录")
		}
	}
	if nbf, ok := numericClaim(claims, "nbf"); ok {
		if now.Unix()+skewSeconds < nbf {
			return errors.New("Authentik ID Token 尚未生效，请检查服务器系统时间")
		}
	}
	return nil
}

func audContains(raw any, target string) bool {
	switch v := raw.(type) {
	case string:
		return ConstantTimeEqual(strings.TrimSpace(v), target)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && ConstantTimeEqual(strings.TrimSpace(s), target) {
				return true
			}
		}
	case []string:
		for _, s := range v {
			if ConstantTimeEqual(strings.TrimSpace(s), target) {
				return true
			}
		}
	}
	return false
}

func numericClaim(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

func stringClaim(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return strings.TrimSpace(s)
}

func containsString(items []string, target string) bool {
	for _, it := range items {
		if it == target {
			return true
		}
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
