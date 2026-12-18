package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	SessionCookieName  = "nastool_session"
	OIDCFlowCookieName = "nastool_oidc_flow"
	sessionTTL         = 30 * 24 * time.Hour
	maxActiveSessions  = 20
	minPasswordLength  = 8
	oidcStateTTL       = 10 * time.Minute
	discoveryTTL       = 5 * time.Minute
)

var (
	ErrAlreadyInitialized = errors.New("管理员账号已完成初始化")
	ErrNotInitialized     = errors.New("尚未初始化管理员账号")
	ErrLocalLoginDisabled = errors.New("已通过环境变量禁用本地账号密码登录，请使用 Authentik 登录")
	ErrInvalidCredentials = errors.New("用户名或密码错误")
)

// SessionInfo describes an authenticated admin session.
type SessionInfo struct {
	ID         string    `json:"id"`
	Username   string    `json:"username"`
	AuthMethod string    `json:"authMethod"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// SessionResult contains a newly created session token and metadata.
type SessionResult struct {
	Token   string
	Session SessionInfo
}

// AdminSummary exposes safe single-admin metadata.
type AdminSummary struct {
	Username  string `json:"username"`
	APIKey    string `json:"apiKey"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Service manages single-admin authentication, sessions, and Authentik OIDC flows.
type Service struct {
	db                *db.DB
	disableLocalLogin bool

	discoveryMu    sync.Mutex
	discoveryCache map[string]cachedDiscovery
}

// NewService constructs an auth Service backed by SQLite.
func NewService(database *db.DB, disableLocalLogin bool) *Service {
	return &Service{
		db:                database,
		disableLocalLogin: disableLocalLogin,
		discoveryCache:    make(map[string]cachedDiscovery),
	}
}

// DisableLocalLogin reports whether password login is disabled by env config.
func (s *Service) DisableLocalLogin() bool {
	return s.disableLocalLogin
}

// NeedsSetup returns true when no admin account has been initialized yet.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(1) FROM admin_account WHERE id = 1`).Scan(&count); err != nil {
		return false, err
	}
	return count == 0, nil
}

// BootstrapFromEnv optionally initializes the admin account from ADMIN_USERNAME/ADMIN_PASSWORD on first boot.
func (s *Service) BootstrapFromEnv(ctx context.Context) error {
	username := strings.TrimSpace(os.Getenv("ADMIN_USERNAME"))
	password := os.Getenv("ADMIN_PASSWORD")
	if username == "" || password == "" {
		return nil
	}
	needs, err := s.NeedsSetup(ctx)
	if err != nil || !needs {
		return err
	}
	return s.createAdmin(ctx, username, password)
}

// SetupAdmin initializes the sole admin account on first launch and starts a session.
func (s *Service) SetupAdmin(ctx context.Context, username, password, userAgent, ip string) (*SessionResult, error) {
	needs, err := s.NeedsSetup(ctx)
	if err != nil {
		return nil, err
	}
	if !needs {
		return nil, ErrAlreadyInitialized
	}
	if err := s.createAdmin(ctx, username, password); err != nil {
		return nil, err
	}
	return s.createSession(ctx, strings.TrimSpace(username), "local", userAgent, ip)
}

func (s *Service) createAdmin(ctx context.Context, username, password string) error {
	cleanUser := strings.TrimSpace(username)
	if len(cleanUser) < 2 || len(cleanUser) > 64 {
		return errors.New("用户名长度需在 2 到 64 个字符之间")
	}
	if len(password) < minPasswordLength {
		return errors.New("密码长度至少需要 8 位")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	apiKey, err := GenerateAPIKey()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.SQL().ExecContext(
		ctx,
		`INSERT INTO admin_account (id, username, password_hash, api_key, created_at, updated_at) VALUES (1, ?, ?, ?, ?, ?)`,
		cleanUser, hash, apiKey, now, now,
	)
	return err
}

// LoginLocal verifies local username and password unless local login is disabled.
func (s *Service) LoginLocal(ctx context.Context, username, password, userAgent, ip string) (*SessionResult, error) {
	if s.disableLocalLogin {
		return nil, ErrLocalLoginDisabled
	}
	var storedUser, storedHash string
	err := s.db.SQL().QueryRowContext(
		ctx,
		`SELECT username, password_hash FROM admin_account WHERE id = 1`,
	).Scan(&storedUser, &storedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotInitialized
	}
	if err != nil {
		return nil, err
	}

	cleanUser := strings.TrimSpace(username)
	userOK := ConstantTimeEqual(cleanUser, storedUser)
	passOK := VerifyPassword(storedHash, password)
	if !userOK || !passOK {
		return nil, ErrInvalidCredentials
	}
	return s.createSession(ctx, storedUser, "local", userAgent, ip)
}

func (s *Service) createSession(ctx context.Context, username, authMethod, userAgent, ip string) (*SessionResult, error) {
	rawToken, err := GenerateToken(32)
	if err != nil {
		return nil, err
	}
	id, err := GenerateToken(12)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	exp := now.Add(sessionTTL)

	_, err = s.db.SQL().ExecContext(
		ctx,
		`INSERT INTO sessions (id, token_hash, auth_method, user_agent, ip_address, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, SHA256Hex(rawToken), authMethod, truncate(userAgent, 200), truncate(ip, 64),
		exp.Format(time.RFC3339), now.Format(time.RFC3339),
	)
	if err != nil {
		return nil, fmt.Errorf("store session: %w", err)
	}

	// Best-effort cleanup of expired sessions and enforce max active session cap.
	_, _ = s.db.SQL().ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Format(time.RFC3339))
	_, _ = s.db.SQL().ExecContext(
		ctx,
		`DELETE FROM sessions WHERE id NOT IN (SELECT id FROM sessions ORDER BY rowid DESC LIMIT ?)`,
		maxActiveSessions,
	)

	return &SessionResult{
		Token: rawToken,
		Session: SessionInfo{
			ID:         id,
			Username:   username,
			AuthMethod: authMethod,
			ExpiresAt:  exp,
		},
	}, nil
}

// Authenticate validates a raw session token from the session cookie.
func (s *Service) Authenticate(ctx context.Context, rawToken string) (*SessionInfo, bool) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, false
	}
	var id, authMethod, expRaw, username string
	err := s.db.SQL().QueryRowContext(
		ctx,
		`SELECT s.id, s.auth_method, s.expires_at, a.username
		 FROM sessions s
		 JOIN admin_account a ON a.id = 1
		 WHERE s.token_hash = ?`,
		SHA256Hex(rawToken),
	).Scan(&id, &authMethod, &expRaw, &username)
	if err != nil {
		return nil, false
	}
	exp, err := time.Parse(time.RFC3339, expRaw)
	if err != nil || time.Now().UTC().After(exp) {
		_, _ = s.db.SQL().ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id)
		return nil, false
	}
	return &SessionInfo{
		ID:         id,
		Username:   username,
		AuthMethod: authMethod,
		ExpiresAt:  exp,
	}, true
}

// Logout revokes a single session by raw token.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, SHA256Hex(rawToken))
	return err
}

// GetAdminSummary returns non-secret admin metadata.
func (s *Service) GetAdminSummary(ctx context.Context) (*AdminSummary, error) {
	var summary AdminSummary
	err := s.db.SQL().QueryRowContext(
		ctx,
		`SELECT username, api_key, created_at, updated_at FROM admin_account WHERE id = 1`,
	).Scan(&summary.Username, &summary.APIKey, &summary.CreatedAt, &summary.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotInitialized
	}
	if err != nil {
		return nil, err
	}
	return &summary, nil
}

// UpdateCredentials updates username and/or password after verifying currentPassword.
func (s *Service) UpdateCredentials(ctx context.Context, currentPassword, newUsername, newPassword string) error {
	var storedUser, storedHash string
	err := s.db.SQL().QueryRowContext(
		ctx,
		`SELECT username, password_hash FROM admin_account WHERE id = 1`,
	).Scan(&storedUser, &storedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotInitialized
	}
	if err != nil {
		return err
	}
	if !VerifyPassword(storedHash, currentPassword) {
		return errors.New("当前密码不正确")
	}

	targetUser := strings.TrimSpace(newUsername)
	if targetUser == "" {
		targetUser = storedUser
	}
	if len(targetUser) < 2 || len(targetUser) > 64 {
		return errors.New("用户名长度需在 2 到 64 个字符之间")
	}

	targetHash := storedHash
	if newPassword != "" {
		if len(newPassword) < minPasswordLength {
			return errors.New("新密码长度至少需要 8 位")
		}
		targetHash, err = HashPassword(newPassword)
		if err != nil {
			return err
		}
	}

	_, err = s.db.SQL().ExecContext(
		ctx,
		`UPDATE admin_account SET username = ?, password_hash = ?, updated_at = ? WHERE id = 1`,
		targetUser, targetHash, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// RegenerateAPIKey replaces the admin API key used for external integrations like Tampermonkey.
func (s *Service) RegenerateAPIKey(ctx context.Context) (string, error) {
	key, err := GenerateAPIKey()
	if err != nil {
		return "", err
	}
	res, err := s.db.SQL().ExecContext(
		ctx,
		`UPDATE admin_account SET api_key = ?, updated_at = ? WHERE id = 1`,
		key, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return "", err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return "", ErrNotInitialized
	}
	return key, nil
}

// ValidateAPIKey checks whether key matches the stored admin API key.
func (s *Service) ValidateAPIKey(ctx context.Context, key string) bool {
	if strings.TrimSpace(key) == "" {
		return false
	}
	var stored string
	if err := s.db.SQL().QueryRowContext(ctx, `SELECT api_key FROM admin_account WHERE id = 1`).Scan(&stored); err != nil {
		return false
	}
	return ConstantTimeEqual(strings.TrimSpace(key), stored)
}

func truncate(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
