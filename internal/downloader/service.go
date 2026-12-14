package downloader

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	ConfigKeyDownloader   = "downloader.config"
	DefaultCooldown       = 15 * time.Minute
	SecretUnchangedMarker = "__UNCHANGED__"
)

// Service manages the active downloader client and 15-minute offline reconnect cooldown.
type Service struct {
	db       *db.DB
	cooldown time.Duration
	nowFn    func() time.Time

	mu            sync.Mutex
	client        Client
	cooldownUntil time.Time
	lastError     string
	onOffline     func(reason string)
	onRecovered   func()
}

// SetOfflineHooks registers callbacks fired when entering cooldown or recovering connectivity.
func (s *Service) SetOfflineHooks(onOffline func(reason string), onRecovered func()) {
	s.mu.Lock()
	s.onOffline = onOffline
	s.onRecovered = onRecovered
	s.mu.Unlock()
}

// NewService creates a downloader Service using DefaultCooldown (15 minutes).
func NewService(database *db.DB) *Service {
	return &Service{
		db:       database,
		cooldown: DefaultCooldown,
		nowFn:    time.Now,
	}
}

// GetConfig loads persisted downloader settings.
func (s *Service) GetConfig(ctx context.Context) (Config, error) {
	cfg := Config{Type: ClientTypeQBittorrent}
	_, err := s.db.GetConfig(ctx, ConfigKeyDownloader, &cfg)
	cfg.Type = ClientTypeQBittorrent
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.DefaultSavePath = strings.TrimSpace(cfg.DefaultSavePath)
	cfg.DefaultCategory = strings.TrimSpace(cfg.DefaultCategory)
	cfg.DefaultTags = strings.TrimSpace(cfg.DefaultTags)
	return cfg, err
}

// GetConfigView omits Password for UI consumption.
func (s *Service) GetConfigView(ctx context.Context) (ConfigView, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	return ConfigView{
		Type:               cfg.Type,
		Enable:             cfg.Enable,
		Host:               cfg.Host,
		Username:           cfg.Username,
		HasPassword:        cfg.Password != "",
		InsecureSkipVerify: cfg.InsecureSkipVerify,
		DefaultSavePath:    cfg.DefaultSavePath,
		DefaultCategory:    cfg.DefaultCategory,
		DefaultTags:        cfg.DefaultTags,
		Paused:             cfg.Paused,
	}, nil
}

// SaveConfig validates and saves downloader configuration, resetting client & cooldown state.
func (s *Service) SaveConfig(ctx context.Context, input Config) (ConfigView, error) {
	existing, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}

	next := Config{
		Type:               ClientTypeQBittorrent,
		Enable:             input.Enable,
		Host:               strings.TrimSpace(input.Host),
		Username:           strings.TrimSpace(input.Username),
		InsecureSkipVerify: input.InsecureSkipVerify,
		DefaultSavePath:    strings.TrimSpace(input.DefaultSavePath),
		DefaultCategory:    strings.TrimSpace(input.DefaultCategory),
		DefaultTags:        strings.TrimSpace(input.DefaultTags),
		Paused:             input.Paused,
	}
	if input.Password == SecretUnchangedMarker {
		next.Password = existing.Password
	} else {
		next.Password = input.Password
	}

	if next.Host != "" {
		clean, err := normalizeHostURL(next.Host)
		if err != nil {
			return ConfigView{}, err
		}
		next.Host = clean
	}

	if err := s.db.SetConfig(ctx, ConfigKeyDownloader, next); err != nil {
		return ConfigView{}, err
	}

	s.ResetCooldown()

	return ConfigView{
		Type:               next.Type,
		Enable:             next.Enable,
		Host:               next.Host,
		Username:           next.Username,
		HasPassword:        next.Password != "",
		InsecureSkipVerify: next.InsecureSkipVerify,
		DefaultSavePath:    next.DefaultSavePath,
		DefaultCategory:    next.DefaultCategory,
		DefaultTags:        next.DefaultTags,
		Paused:             next.Paused,
	}, nil
}

// ResetCooldown clears cached client and reconnect cooldown immediately.
func (s *Service) ResetCooldown() {
	s.mu.Lock()
	s.client = nil
	s.cooldownUntil = time.Time{}
	s.lastError = ""
	s.mu.Unlock()
}

// TestConnection tests downloader connectivity (using unsaved override if given).
// A successful test immediately clears any active reconnect cooldown.
func (s *Service) TestConnection(ctx context.Context, override *Config) (Status, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return Status{}, err
	}
	if override != nil {
		if v := strings.TrimSpace(override.Host); v != "" {
			cfg.Host = v
		}
		if v := strings.TrimSpace(override.Username); v != "" {
			cfg.Username = v
		}
		if override.Password != "" && override.Password != SecretUnchangedMarker {
			cfg.Password = override.Password
		}
		cfg.InsecureSkipVerify = override.InsecureSkipVerify
		cfg.Enable = true
	}

	cli, err := newQBittorrentClient(cfg)
	if err != nil {
		return Status{Configured: false, Enabled: cfg.Enable, Type: cfg.Type, Error: err.Error()}, err
	}
	if err := cli.Login(ctx); err != nil {
		return Status{Configured: true, Enabled: cfg.Enable, Type: cfg.Type, Error: err.Error()}, err
	}
	ver, _ := cli.Version(ctx)

	// Clear cooldown on manual test success, and cache client when testing saved config.
	s.mu.Lock()
	s.cooldownUntil = time.Time{}
	s.lastError = ""
	if override == nil {
		s.client = cli
	}
	onRec := s.onRecovered
	s.mu.Unlock()
	if onRec != nil {
		onRec()
	}

	return Status{
		Configured: true,
		Enabled:    cfg.Enable,
		Online:     true,
		Type:       cfg.Type,
		Version:    ver,
		Message:    fmt.Sprintf("连接成功！qBittorrent %s", ver),
	}, nil
}

// Reconnect clears any cooldown and forces an immediate reconnect attempt.
func (s *Service) Reconnect(ctx context.Context) Status {
	s.ResetCooldown()
	return s.Overview(ctx, "").Status
}

// GetClient returns an online Client, honoring the 15-minute cooldown after failures unless force=true.
func (s *Service) GetClient(ctx context.Context, force bool) (Client, Config, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, cfg, err
	}
	if !cfg.Enable || cfg.Host == "" {
		return nil, cfg, errors.New("尚未启用或未配置下载器")
	}

	now := s.nowFn()
	s.mu.Lock()
	if !force && s.client != nil {
		cli := s.client
		s.mu.Unlock()
		return cli, cfg, nil
	}
	if !force && !s.cooldownUntil.IsZero() && now.Before(s.cooldownUntil) {
		rem := time.Until(s.cooldownUntil)
		if s.nowFn != nil {
			rem = s.cooldownUntil.Sub(now)
		}
		lastErr := s.lastError
		s.mu.Unlock()
		return nil, cfg, &CooldownError{Remaining: rem, LastError: lastErr}
	}
	s.mu.Unlock()

	cli, err := newQBittorrentClient(cfg)
	if err != nil {
		s.enterCooldown(err)
		return nil, cfg, err
	}
	if err := cli.Login(ctx); err != nil {
		s.enterCooldown(err)
		return nil, cfg, err
	}

	s.mu.Lock()
	s.client = cli
	s.cooldownUntil = time.Time{}
	s.lastError = ""
	onRec := s.onRecovered
	s.mu.Unlock()
	if onRec != nil {
		onRec()
	}
	return cli, cfg, nil
}

func (s *Service) enterCooldown(err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	s.client = nil
	s.cooldownUntil = s.nowFn().Add(s.cooldown)
	if msg != "" {
		s.lastError = msg
	}
	onOff := s.onOffline
	s.mu.Unlock()
	if onOff != nil {
		onOff(msg)
	}
}

// CooldownError indicates connection attempts are paused during reconnect cooldown.
type CooldownError struct {
	Remaining time.Duration
	LastError string
}

func (e *CooldownError) Error() string {
	secs := int64(e.Remaining.Seconds())
	if secs < 1 {
		secs = 1
	}
	mins := secs / 60
	remSecs := secs % 60
	return fmt.Sprintf("下载器离线，处于重连冷却中（%d分%02d秒后自动重试，若已启动可点击「立即重连」）", mins, remSecs)
}

// Overview returns status, torrent list, and categories for the dashboard without failing when offline.
func (s *Service) Overview(ctx context.Context, filter string) DashboardData {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return DashboardData{
			Status:     Status{Error: err.Error()},
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}
	if !cfg.Enable || cfg.Host == "" {
		return DashboardData{
			Status: Status{
				Configured: cfg.Host != "",
				Enabled:    cfg.Enable,
				Online:     false,
				Type:       cfg.Type,
			},
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}

	cli, _, err := s.GetClient(ctx, false)
	if err != nil {
		st := Status{
			Configured: true,
			Enabled:    true,
			Online:     false,
			Type:       cfg.Type,
			Error:      err.Error(),
		}
		var cdErr *CooldownError
		if errors.As(err, &cdErr) {
			st.InCooldown = true
			st.RetryAfterSeconds = int64(cdErr.Remaining.Seconds())
		}
		return DashboardData{
			Status:     st,
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}

	torrents, err := cli.ListTorrents(ctx, filter)
	if err != nil {
		s.enterCooldown(err)
		return DashboardData{
			Status: Status{
				Configured:        true,
				Enabled:           true,
				Online:            false,
				InCooldown:        true,
				RetryAfterSeconds: int64(s.cooldown.Seconds()),
				Type:              cfg.Type,
				Error:             err.Error(),
			},
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}

	stats, _ := cli.TransferStats(ctx)
	ver, _ := cli.Version(ctx)
	cats, _ := cli.Categories(ctx)
	if cats == nil {
		cats = []string{}
	}

	activeCount := 0
	for _, t := range torrents {
		if t.DlSpeed > 0 || t.UpSpeed > 0 {
			activeCount++
		}
	}

	return DashboardData{
		Status: Status{
			Configured:    true,
			Enabled:       true,
			Online:        true,
			Type:          cfg.Type,
			Version:       ver,
			DownloadSpeed: stats.DownloadSpeed,
			UploadSpeed:   stats.UploadSpeed,
			FreeDiskBytes: stats.FreeDiskBytes,
			ActiveCount:   activeCount,
			TotalCount:    len(torrents),
		},
		Torrents:   torrents,
		Categories: cats,
	}
}

// ControlTorrents executes pause, resume, or delete on selected torrent hashes.
func (s *Service) ControlTorrents(ctx context.Context, action string, hashes []string, deleteFiles bool) error {
	cli, _, err := s.GetClient(ctx, false)
	if err != nil {
		return err
	}
	switch action {
	case "pause":
		err = cli.PauseTorrents(ctx, hashes)
	case "resume":
		err = cli.ResumeTorrents(ctx, hashes)
	case "delete":
		err = cli.DeleteTorrents(ctx, hashes, deleteFiles)
	default:
		return fmt.Errorf("不支持的操作：%s", action)
	}
	if err != nil {
		s.enterCooldown(err)
	}
	return err
}

// AddWithDefaults adds a torrent URL using default template options when request fields are omitted.
func (s *Service) AddWithDefaults(ctx context.Context, req AddTorrentRequest) error {
	cli, cfg, err := s.GetClient(ctx, false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.SavePath) == "" {
		req.SavePath = cfg.DefaultSavePath
	}
	if strings.TrimSpace(req.Category) == "" {
		req.Category = cfg.DefaultCategory
	}
	if strings.TrimSpace(req.Tags) == "" {
		req.Tags = cfg.DefaultTags
	}
	if !req.Paused && cfg.Paused {
		req.Paused = true
	}
	err = cli.AddTorrent(ctx, req)
	if err != nil {
		s.enterCooldown(err)
	}
	return err
}
