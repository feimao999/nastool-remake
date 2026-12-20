package downloader

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	ConfigKeyDownloader     = "downloader.config"
	ConfigKeyDownloaders    = "downloader.clients"
	DefaultCooldown         = 15 * time.Minute
	DefaultMonitorSeconds   = 300
	DefaultSpeedPollSeconds = 10
	DefaultTorrentPollSecs  = 120
	SecretUnchangedMarker   = "__UNCHANGED__"
)

// ErrMonitorAlreadyRunning is returned when a downloader monitor run overlaps an active run.
var ErrMonitorAlreadyRunning = errors.New("下载器监控转移正在后台运行中，请稍候")

type clientRuntime struct {
	client        Client
	cooldownUntil time.Time
	lastError     string
}

// Service manages one or more downloader clients, 15-minute cooldowns, isolation filters, and transfer monitoring.
type Service struct {
	db       *db.DB
	cooldown time.Duration
	nowFn    func() time.Time

	mu          sync.Mutex
	runtimes    map[string]*clientRuntime
	onOffline   func(reason string)
	onRecovered func()

	schedMu        sync.Mutex
	lastMonRun     time.Time
	nextMonRun     time.Time
	monitorWake    chan struct{}
	monitorRunning atomic.Bool
}

// IsMonitorRunning reports whether a downloader monitor transfer pass is currently active.
func (s *Service) IsMonitorRunning() bool {
	if s == nil {
		return false
	}
	return s.monitorRunning.Load()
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
		db:          database,
		cooldown:    DefaultCooldown,
		nowFn:       time.Now,
		runtimes:    make(map[string]*clientRuntime),
		monitorWake: make(chan struct{}, 1),
	}
}

// MonitorSchedulerStats returns timestamps for the last and next downloader monitor tick.
func (s *Service) MonitorSchedulerStats() (lastRun, nextRun time.Time) {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	return s.lastMonRun, s.nextMonRun
}

// EffectiveIsolationTag returns the tag required when OnlyNastool tag isolation is enabled.
func EffectiveIsolationTag(cfg Config) string {
	if t := strings.TrimSpace(cfg.IsolationTag); t != "" {
		return firstTagToken(t)
	}
	if t := strings.TrimSpace(cfg.DefaultTags); t != "" {
		return firstTagToken(t)
	}
	return DefaultTagValue
}

func firstTagToken(raw string) string {
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			return p
		}
	}
	return DefaultTagValue
}

func hasTagToken(rawTags, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return true
	}
	for _, part := range strings.Split(rawTags, ",") {
		if strings.EqualFold(strings.TrimSpace(part), target) {
			return true
		}
	}
	return false
}

func normalizeClientConfig(cfg Config) Config {
	cfg.ID = strings.TrimSpace(cfg.ID)
	if cfg.ID == "" {
		cfg.ID = "default"
	}
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		cfg.Name = "qBittorrent"
	}
	cfg.Type = ClientTypeQBittorrent
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.DefaultSavePath = strings.TrimSpace(cfg.DefaultSavePath)
	cfg.DefaultCategory = strings.TrimSpace(cfg.DefaultCategory)
	cfg.DefaultTags = strings.TrimSpace(cfg.DefaultTags)
	cfg.IsolationTag = strings.TrimSpace(cfg.IsolationTag)
	cfg.TransferMode = strings.ToLower(strings.TrimSpace(cfg.TransferMode))
	switch cfg.TransferMode {
	case "link", "softlink", "copy", "move":
	default:
		cfg.TransferMode = "link"
	}
	cleaned := make([]DownloadDirRule, 0, len(cfg.DownloadDirs))
	for _, d := range cfg.DownloadDirs {
		sp := strings.TrimSpace(d.SavePath)
		cp := strings.TrimSpace(d.ContainerPath)
		if sp == "" && cp == "" {
			continue
		}
		cleaned = append(cleaned, DownloadDirRule{
			MediaType:     strings.TrimSpace(d.MediaType),
			Category:      strings.TrimSpace(d.Category),
			SavePath:      sp,
			ContainerPath: cp,
		})
	}
	cfg.DownloadDirs = cleaned
	return cfg
}

func toConfigView(cfg Config) ConfigView {
	norm := normalizeClientConfig(cfg)
	return ConfigView{
		ID:                 norm.ID,
		Name:               norm.Name,
		Type:               norm.Type,
		Enable:             norm.Enable,
		Host:               norm.Host,
		Username:           norm.Username,
		HasPassword:        norm.Password != "",
		InsecureSkipVerify: norm.InsecureSkipVerify,
		DefaultSavePath:    norm.DefaultSavePath,
		DefaultCategory:    norm.DefaultCategory,
		DefaultTags:        norm.DefaultTags,
		Paused:             norm.Paused,
		Monitor:            norm.Monitor,
		TransferMode:       norm.TransferMode,
		OnlyNastool:        norm.OnlyNastool,
		IsolationTag:       norm.IsolationTag,
		MatchPath:          norm.MatchPath,
		DownloadDirs:       norm.DownloadDirs,
	}
}

func normalizeMultiConfig(mc MultiConfig) MultiConfig {
	if mc.MonitorIntervalSeconds <= 0 {
		mc.MonitorIntervalSeconds = DefaultMonitorSeconds
	}
	if mc.SpeedPollSeconds < 0 {
		mc.SpeedPollSeconds = DefaultSpeedPollSeconds
	}
	if mc.TorrentPollSeconds < 0 {
		mc.TorrentPollSeconds = DefaultTorrentPollSecs
	}
	if mc.OfflineNotify == nil {
		v := true
		mc.OfflineNotify = &v
	}
	seen := make(map[string]struct{}, len(mc.Clients))
	out := make([]Config, 0, len(mc.Clients))
	for _, c := range mc.Clients {
		nc := normalizeClientConfig(c)
		if _, dup := seen[nc.ID]; dup {
			nc.ID = generateClientID()
		}
		seen[nc.ID] = struct{}{}
		out = append(out, nc)
	}
	mc.Clients = out
	if len(mc.Clients) > 0 {
		found := false
		for _, c := range mc.Clients {
			if c.ID == mc.DefaultID {
				found = true
				break
			}
		}
		if !found {
			mc.DefaultID = mc.Clients[0].ID
		}
	} else {
		mc.DefaultID = ""
	}
	return mc
}

// GetMultiConfig loads multi-downloader settings, auto-migrating legacy single-downloader config if present.
func (s *Service) GetMultiConfig(ctx context.Context) (MultiConfig, error) {
	mc := MultiConfig{
		MonitorIntervalSeconds: DefaultMonitorSeconds,
		SpeedPollSeconds:       DefaultSpeedPollSeconds,
		TorrentPollSeconds:     DefaultTorrentPollSecs,
		Clients:                []Config{},
	}
	if s.db == nil {
		return mc, nil
	}
	ok, err := s.db.GetConfig(ctx, ConfigKeyDownloaders, &mc)
	if err != nil {
		return mc, err
	}
	if ok {
		return normalizeMultiConfig(mc), nil
	}

	// Auto-migrate legacy single config if it exists.
	var legacy Config
	if hasLegacy, lerr := s.db.GetConfig(ctx, ConfigKeyDownloader, &legacy); lerr == nil && hasLegacy {
		if legacy.Host != "" || legacy.Enable || legacy.Username != "" || legacy.Password != "" {
			legacy.ID = "default"
			legacy.Name = "默认 qBittorrent"
			if strings.TrimSpace(legacy.DefaultTags) == "" {
				legacy.DefaultTags = DefaultTagValue
			}
			mc.DefaultID = legacy.ID
			mc.Clients = []Config{normalizeClientConfig(legacy)}
			mc = normalizeMultiConfig(mc)
			_ = s.db.SetConfig(ctx, ConfigKeyDownloaders, mc)
			return mc, nil
		}
	}
	return normalizeMultiConfig(mc), nil
}

// GetMultiConfigView omits passwords for safe UI rendering.
func (s *Service) GetMultiConfigView(ctx context.Context) (MultiConfigView, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return MultiConfigView{}, err
	}
	views := make([]ConfigView, 0, len(mc.Clients))
	for _, c := range mc.Clients {
		views = append(views, toConfigView(c))
	}
	return MultiConfigView{
		DefaultID:              mc.DefaultID,
		MonitorIntervalSeconds: mc.MonitorIntervalSeconds,
		SpeedPollSeconds:       mc.SpeedPollSeconds,
		TorrentPollSeconds:     mc.TorrentPollSeconds,
		OfflineNotify:          EffectiveOfflineNotify(mc),
		Clients:                views,
	}, nil
}

// SaveMultiSettings updates global downloader intervals, offline alert toggle, and default downloader selection.
func (s *Service) SaveMultiSettings(ctx context.Context, defaultID string, monitorIntervalSeconds, speedPollSeconds, torrentPollSeconds int, offlineNotify *bool) (MultiConfigView, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return MultiConfigView{}, err
	}
	if strings.TrimSpace(defaultID) != "" {
		mc.DefaultID = strings.TrimSpace(defaultID)
	}
	if monitorIntervalSeconds > 0 {
		if monitorIntervalSeconds < 10 {
			monitorIntervalSeconds = 10
		}
		mc.MonitorIntervalSeconds = monitorIntervalSeconds
	}
	if speedPollSeconds >= 0 {
		mc.SpeedPollSeconds = speedPollSeconds
	}
	if torrentPollSeconds >= 0 {
		mc.TorrentPollSeconds = torrentPollSeconds
	}
	if offlineNotify != nil {
		v := *offlineNotify
		mc.OfflineNotify = &v
	}
	mc = normalizeMultiConfig(mc)
	if err := s.db.SetConfig(ctx, ConfigKeyDownloaders, mc); err != nil {
		return MultiConfigView{}, err
	}
	s.syncLegacyConfig(ctx, mc)
	s.wakeMonitor()
	return s.GetMultiConfigView(ctx)
}

// SaveClientConfig creates or updates a downloader entry in MultiConfig.
func (s *Service) SaveClientConfig(ctx context.Context, input Config) (ConfigView, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	id := strings.TrimSpace(input.ID)
	var existing *Config
	existingIdx := -1
	if id != "" {
		for i := range mc.Clients {
			if mc.Clients[i].ID == id {
				existing = &mc.Clients[i]
				existingIdx = i
				break
			}
		}
	}
	if id == "" {
		if len(mc.Clients) == 0 {
			id = "default"
		} else {
			id = generateClientID()
		}
	}

	next := input
	next.ID = id
	if existing != nil && input.Password == SecretUnchangedMarker {
		next.Password = existing.Password
	}
	if next.Host != "" {
		clean, err := normalizeHostURL(next.Host)
		if err != nil {
			return ConfigView{}, err
		}
		next.Host = clean
	}
	next = normalizeClientConfig(next)

	if existingIdx >= 0 {
		mc.Clients[existingIdx] = next
	} else {
		mc.Clients = append(mc.Clients, next)
	}
	if mc.DefaultID == "" {
		mc.DefaultID = next.ID
	}
	mc = normalizeMultiConfig(mc)
	if err := s.db.SetConfig(ctx, ConfigKeyDownloaders, mc); err != nil {
		return ConfigView{}, err
	}
	s.syncLegacyConfig(ctx, mc)
	s.ResetClientCooldown(next.ID)
	s.wakeMonitor()
	return toConfigView(next), nil
}

// DeleteClientConfig removes one downloader configuration by ID.
func (s *Service) DeleteClientConfig(ctx context.Context, id string) (MultiConfigView, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return MultiConfigView{}, errors.New("下载器 ID 不能为空")
	}
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return MultiConfigView{}, err
	}
	filtered := make([]Config, 0, len(mc.Clients))
	removed := false
	for _, c := range mc.Clients {
		if c.ID == id {
			removed = true
			continue
		}
		filtered = append(filtered, c)
	}
	if !removed {
		return MultiConfigView{}, errors.New("未找到指定的下载器配置")
	}
	mc.Clients = filtered
	if mc.DefaultID == id {
		mc.DefaultID = ""
	}
	mc = normalizeMultiConfig(mc)
	if err := s.db.SetConfig(ctx, ConfigKeyDownloaders, mc); err != nil {
		return MultiConfigView{}, err
	}
	s.syncLegacyConfig(ctx, mc)
	s.ResetClientCooldown(id)
	s.wakeMonitor()
	return s.GetMultiConfigView(ctx)
}

// SetDefaultClient changes the active default downloader ID.
func (s *Service) SetDefaultClient(ctx context.Context, id string) (MultiConfigView, error) {
	id = strings.TrimSpace(id)
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return MultiConfigView{}, err
	}
	found := false
	for _, c := range mc.Clients {
		if c.ID == id {
			found = true
			break
		}
	}
	if !found {
		return MultiConfigView{}, errors.New("下载器不存在")
	}
	mc.DefaultID = id
	if err := s.db.SetConfig(ctx, ConfigKeyDownloaders, mc); err != nil {
		return MultiConfigView{}, err
	}
	s.syncLegacyConfig(ctx, mc)
	return s.GetMultiConfigView(ctx)
}

func (s *Service) syncLegacyConfig(ctx context.Context, mc MultiConfig) {
	if s.db == nil {
		return
	}
	if cfg, ok := findClientInMulti(mc, mc.DefaultID); ok {
		_ = s.db.SetConfig(ctx, ConfigKeyDownloader, cfg)
	} else {
		_ = s.db.SetConfig(ctx, ConfigKeyDownloader, Config{Type: ClientTypeQBittorrent})
	}
}

func findClientInMulti(mc MultiConfig, id string) (Config, bool) {
	id = strings.TrimSpace(id)
	if id != "" {
		for _, c := range mc.Clients {
			if c.ID == id {
				return c, true
			}
		}
	}
	if mc.DefaultID != "" {
		for _, c := range mc.Clients {
			if c.ID == mc.DefaultID {
				return c, true
			}
		}
	}
	for _, c := range mc.Clients {
		if c.Enable {
			return c, true
		}
	}
	if len(mc.Clients) > 0 {
		return mc.Clients[0], true
	}
	return Config{Type: ClientTypeQBittorrent}, false
}

// GetConfig loads the default downloader settings (legacy compatibility wrapper).
func (s *Service) GetConfig(ctx context.Context) (Config, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return Config{Type: ClientTypeQBittorrent}, err
	}
	cfg, _ := findClientInMulti(mc, mc.DefaultID)
	return normalizeClientConfig(cfg), nil
}

// GetConfigView omits Password for UI consumption (legacy compatibility wrapper).
func (s *Service) GetConfigView(ctx context.Context) (ConfigView, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	if cfg.Host == "" && !cfg.Enable {
		mc, _ := s.GetMultiConfig(ctx)
		if len(mc.Clients) == 0 {
			return ConfigView{Type: ClientTypeQBittorrent, DefaultTags: DefaultTagValue, TransferMode: "link"}, nil
		}
	}
	return toConfigView(cfg), nil
}

// SaveConfig validates and saves the default downloader configuration (legacy compatibility wrapper).
func (s *Service) SaveConfig(ctx context.Context, input Config) (ConfigView, error) {
	mc, _ := s.GetMultiConfig(ctx)
	if strings.TrimSpace(input.ID) == "" {
		if mc.DefaultID != "" {
			input.ID = mc.DefaultID
		} else {
			input.ID = "default"
		}
	}
	return s.SaveClientConfig(ctx, input)
}

// ResetCooldown clears cached clients and reconnect cooldown immediately across all downloaders.
func (s *Service) ResetCooldown() {
	s.mu.Lock()
	s.runtimes = make(map[string]*clientRuntime)
	s.mu.Unlock()
}

// ResetClientCooldown clears cooldown and cached HTTP client for a single downloader.
func (s *Service) ResetClientCooldown(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		s.ResetCooldown()
		return
	}
	s.mu.Lock()
	delete(s.runtimes, id)
	s.mu.Unlock()
}

// TestConnection tests default downloader connectivity (legacy wrapper).
func (s *Service) TestConnection(ctx context.Context, override *Config) (Status, error) {
	return s.TestClientConnection(ctx, "", override)
}

// TestClientConnection tests downloader connectivity (using unsaved override if given).
// A successful test immediately clears any active reconnect cooldown for that downloader.
func (s *Service) TestClientConnection(ctx context.Context, id string, override *Config) (Status, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return Status{}, err
	}
	if id == "" && override != nil {
		id = strings.TrimSpace(override.ID)
	}
	cfg, found := findClientInMulti(mc, id)
	if !found && override == nil {
		return Status{Type: ClientTypeQBittorrent, Error: "尚未配置下载器"}, errors.New("尚未配置下载器")
	}
	if override != nil {
		if v := strings.TrimSpace(override.Name); v != "" {
			cfg.Name = v
		}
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
		return Status{ID: cfg.ID, Name: cfg.Name, Configured: false, Enabled: cfg.Enable, Type: cfg.Type, Error: err.Error()}, err
	}
	if err := cli.Login(ctx); err != nil {
		return Status{ID: cfg.ID, Name: cfg.Name, Configured: true, Enabled: cfg.Enable, Type: cfg.Type, Error: err.Error()}, err
	}
	ver, _ := cli.Version(ctx)

	targetID := cfg.ID
	if targetID != "" {
		s.mu.Lock()
		rt := s.ensureRuntimeLocked(targetID)
		rt.cooldownUntil = time.Time{}
		rt.lastError = ""
		if override == nil {
			rt.client = cli
		}
		onRec := s.onRecovered
		s.mu.Unlock()
		if onRec != nil {
			onRec()
		}
	}

	return Status{
		ID:         cfg.ID,
		Name:       cfg.Name,
		Configured: true,
		Enabled:    cfg.Enable,
		Online:     true,
		Type:       cfg.Type,
		Version:    ver,
		Message:    fmt.Sprintf("连接成功！%s qBittorrent %s", cfg.Name, ver),
	}, nil
}

// Reconnect clears any cooldown and forces an immediate reconnect attempt for the default client.
func (s *Service) Reconnect(ctx context.Context) Status {
	return s.ReconnectClient(ctx, "")
}

// ReconnectClient clears cooldown and reconnects a specific downloader (or default if id is empty).
func (s *Service) ReconnectClient(ctx context.Context, id string) Status {
	if strings.TrimSpace(id) == "" {
		mc, _ := s.GetMultiConfig(ctx)
		if cfg, ok := findClientInMulti(mc, ""); ok {
			id = cfg.ID
		}
	}
	s.ResetClientCooldown(id)
	return s.OverviewForClient(ctx, id, "", false).Status
}

func (s *Service) ensureRuntimeLocked(id string) *clientRuntime {
	if s.runtimes == nil {
		s.runtimes = make(map[string]*clientRuntime)
	}
	rt, ok := s.runtimes[id]
	if !ok {
		rt = &clientRuntime{}
		s.runtimes[id] = rt
	}
	return rt
}

// GetClient returns the default online Client (legacy compatibility wrapper).
func (s *Service) GetClient(ctx context.Context, force bool) (Client, Config, error) {
	return s.GetClientByID(ctx, "", force)
}

// GetClientByID returns an online Client for downloaderID (or default if empty), honoring 15-minute cooldown unless force=true.
func (s *Service) GetClientByID(ctx context.Context, downloaderID string, force bool) (Client, Config, error) {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return nil, Config{Type: ClientTypeQBittorrent}, err
	}
	cfg, ok := findClientInMulti(mc, downloaderID)
	if !ok || !cfg.Enable || cfg.Host == "" {
		return nil, cfg, errors.New("尚未启用或未配置下载器")
	}

	now := s.nowFn()
	s.mu.Lock()
	rt := s.ensureRuntimeLocked(cfg.ID)
	if !force && rt.client != nil {
		cli := rt.client
		s.mu.Unlock()
		return cli, cfg, nil
	}
	if !force && !rt.cooldownUntil.IsZero() && now.Before(rt.cooldownUntil) {
		rem := rt.cooldownUntil.Sub(now)
		lastErr := rt.lastError
		s.mu.Unlock()
		return nil, cfg, &CooldownError{Remaining: rem, LastError: lastErr}
	}
	s.mu.Unlock()

	cli, err := newQBittorrentClient(cfg)
	if err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return nil, cfg, err
	}
	if err := cli.Login(ctx); err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return nil, cfg, err
	}

	s.mu.Lock()
	rt = s.ensureRuntimeLocked(cfg.ID)
	rt.client = cli
	rt.cooldownUntil = time.Time{}
	rt.lastError = ""
	onRec := s.onRecovered
	s.mu.Unlock()
	if onRec != nil {
		onRec()
	}
	return cli, cfg, nil
}

func (s *Service) enterCooldown(err error) {
	mc, _ := s.GetMultiConfig(context.Background())
	cfg, ok := findClientInMulti(mc, "")
	targetID := "default"
	if ok && cfg.ID != "" {
		targetID = cfg.ID
	}
	s.enterClientCooldown(targetID, err)
}

func (s *Service) enterClientCooldown(id string, err error) {
	if strings.TrimSpace(id) == "" {
		id = "default"
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	rt := s.ensureRuntimeLocked(id)
	rt.client = nil
	rt.cooldownUntil = s.nowFn().Add(s.cooldown)
	if msg != "" {
		rt.lastError = msg
	}
	onOff := s.onOffline
	s.mu.Unlock()
	if onOff != nil {
		mc, _ := s.GetMultiConfig(context.Background())
		if EffectiveOfflineNotify(mc) {
			onOff(msg)
		}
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

// LightSpeedStats fetches ONLY global download/upload speeds via /api/v2/transfer/info without fetching any torrents.
func (s *Service) LightSpeedStats(ctx context.Context, downloaderID string) SpeedStatsResponse {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return SpeedStatsResponse{Error: err.Error()}
	}
	cfg, ok := findClientInMulti(mc, downloaderID)
	if !ok || !cfg.Enable || cfg.Host == "" {
		return SpeedStatsResponse{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Configured: cfg.Host != "",
			Enabled:    cfg.Enable,
			Online:     false,
		}
	}

	cli, _, err := s.GetClientByID(ctx, cfg.ID, false)
	if err != nil {
		out := SpeedStatsResponse{
			ID:         cfg.ID,
			Name:       cfg.Name,
			Configured: true,
			Enabled:    true,
			Online:     false,
			Error:      err.Error(),
		}
		var cdErr *CooldownError
		if errors.As(err, &cdErr) {
			out.InCooldown = true
			out.RetryAfterSeconds = int64(cdErr.Remaining.Seconds())
		}
		return out
	}

	stats, err := cli.TransferSpeedOnly(ctx)
	if err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return SpeedStatsResponse{
			ID:                cfg.ID,
			Name:              cfg.Name,
			Configured:        true,
			Enabled:           true,
			Online:            false,
			InCooldown:        true,
			RetryAfterSeconds: int64(s.cooldown.Seconds()),
			Error:             err.Error(),
		}
	}

	return SpeedStatsResponse{
		ID:            cfg.ID,
		Name:          cfg.Name,
		Configured:    true,
		Enabled:       true,
		Online:        true,
		DownloadSpeed: stats.DownloadSpeed,
		UploadSpeed:   stats.UploadSpeed,
	}
}

// Overview returns status, torrent list, and categories for the default downloader (legacy wrapper).
func (s *Service) Overview(ctx context.Context, filter string) DashboardData {
	return s.OverviewForClient(ctx, "", filter, false)
}

// OverviewForClient fetches status, categories, and torrents (honoring OnlyNastool & MatchPath unless ignoreIsolation=true).
func (s *Service) OverviewForClient(ctx context.Context, downloaderID, filter string, ignoreIsolation bool) DashboardData {
	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return DashboardData{
			Status:     Status{Error: err.Error()},
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}
	cfg, ok := findClientInMulti(mc, downloaderID)
	if !ok || !cfg.Enable || cfg.Host == "" {
		return DashboardData{
			Status: Status{
				ID:         cfg.ID,
				Name:       cfg.Name,
				Configured: cfg.Host != "",
				Enabled:    cfg.Enable,
				Online:     false,
				Type:       cfg.Type,
			},
			Torrents:   []TorrentItem{},
			Categories: []string{},
		}
	}

	cli, _, err := s.GetClientByID(ctx, cfg.ID, false)
	if err != nil {
		st := Status{
			ID:         cfg.ID,
			Name:       cfg.Name,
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

	tagQuery := ""
	if !ignoreIsolation && cfg.OnlyNastool {
		tagQuery = EffectiveIsolationTag(cfg)
	}

	torrents, err := cli.ListTorrents(ctx, filter, tagQuery)
	if err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return DashboardData{
			Status: Status{
				ID:                cfg.ID,
				Name:              cfg.Name,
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

	if !ignoreIsolation && cfg.MatchPath {
		filtered := make([]TorrentItem, 0, len(torrents))
		for _, t := range torrents {
			if _, matched := MatchDownloadPath(t.SavePath, cfg.DownloadDirs); matched {
				filtered = append(filtered, t)
			}
		}
		torrents = filtered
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
			ID:            cfg.ID,
			Name:          cfg.Name,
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

// ControlTorrents executes pause, resume, or delete on the default downloader.
func (s *Service) ControlTorrents(ctx context.Context, action string, hashes []string, deleteFiles bool) error {
	return s.ControlTorrentsForClient(ctx, "", action, hashes, deleteFiles)
}

// ControlTorrentsForClient executes pause, resume, or delete on a target downloader.
func (s *Service) ControlTorrentsForClient(ctx context.Context, downloaderID, action string, hashes []string, deleteFiles bool) error {
	cli, cfg, err := s.GetClientByID(ctx, downloaderID, false)
	if err != nil {
		return err
	}
	switch action {
	case "pause":
		err = cli.PauseTorrents(ctx, hashes)
	case "resume":
		err = cli.ResumeTorrents(ctx, hashes)
	case "force_start":
		err = cli.SetForceStart(ctx, hashes, true)
	case "unforce_start":
		err = cli.SetForceStart(ctx, hashes, false)
	case "delete":
		err = cli.DeleteTorrents(ctx, hashes, deleteFiles)
	default:
		return fmt.Errorf("不支持的操作：%s", action)
	}
	if err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return err
	}
	waitTorrentActionSettled(ctx, cli, action, hashes)
	return nil
}

var (
	actionSettleInitialDelay = 80 * time.Millisecond
	actionSettlePollInterval = 120 * time.Millisecond
	actionSettleMaxWait      = 1500 * time.Millisecond
)

// waitTorrentActionSettled briefly polls only the affected torrent hashes until qBittorrent/libtorrent
// finishes transitioning state, so the UI's subsequent single refresh never flashes stale state.
func waitTorrentActionSettled(ctx context.Context, cli Client, action string, hashes []string) {
	if cli == nil || len(hashes) == 0 {
		return
	}
	deadline := time.Now().Add(actionSettleMaxWait)
	sleep := actionSettleInitialDelay
	for {
		if sleep > 0 {
			timer := time.NewTimer(sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		items, err := cli.GetTorrentsByHashes(ctx, hashes)
		if err != nil {
			return
		}
		if torrentsSettledForAction(action, hashes, items) {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		sleep = actionSettlePollInterval
	}
}

func isPausedTorrentState(state string) bool {
	s := strings.ToLower(strings.TrimSpace(state))
	return strings.Contains(s, "paused") || strings.Contains(s, "stopped")
}

func isForcedState(state string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(state)), "forced")
}

func isTransientOrErrorTorrentState(state string) bool {
	s := strings.ToLower(strings.TrimSpace(state))
	return strings.Contains(s, "checking") || strings.Contains(s, "error") || strings.Contains(s, "missing") || strings.Contains(s, "moving")
}

func isForceStartSettled(t TorrentItem) bool {
	if !t.ForceStart {
		return false
	}
	if isTransientOrErrorTorrentState(t.State) {
		return true
	}
	return isForcedState(t.State)
}

func isUnforceStartSettled(t TorrentItem) bool {
	return !t.ForceStart && !isForcedState(t.State)
}

func torrentsSettledForAction(action string, hashes []string, items []TorrentItem) bool {
	byHash := make(map[string]TorrentItem, len(items))
	for _, it := range items {
		byHash[strings.ToLower(strings.TrimSpace(it.Hash))] = it
	}
	for _, h := range hashes {
		key := strings.ToLower(strings.TrimSpace(h))
		if key == "" {
			continue
		}
		it, exists := byHash[key]
		switch action {
		case "delete":
			if exists {
				return false
			}
		case "pause":
			if exists && !isPausedTorrentState(it.State) {
				return false
			}
		case "resume":
			if exists && isPausedTorrentState(it.State) {
				return false
			}
		case "force_start":
			if exists && !isForceStartSettled(it) {
				return false
			}
		case "unforce_start":
			if exists && !isUnforceStartSettled(it) {
				return false
			}
		}
	}
	return true
}

// AddWithDefaults adds a torrent URL using default template options from the selected (or default) downloader.
func (s *Service) AddWithDefaults(ctx context.Context, req AddTorrentRequest) error {
	cli, cfg, err := s.GetClientByID(ctx, req.DownloaderID, false)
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
		if req.Tags == "" && cfg.OnlyNastool {
			req.Tags = EffectiveIsolationTag(cfg)
		}
	}
	if !req.Paused && cfg.Paused {
		req.Paused = true
	}
	err = cli.AddTorrent(ctx, req)
	if err != nil {
		s.enterClientCooldown(cfg.ID, err)
		return err
	}
	if req.Hint != nil && req.Hint.TMDBID > 0 {
		h := *req.Hint
		if strings.TrimSpace(h.Enclosure) == "" {
			h.Enclosure = strings.TrimSpace(req.URLs)
		}
		s.RecordDownloadHint(ctx, h)
	}
	return nil
}

// RunMonitorTransfer scans monitored downloaders for completed torrents without the "已整理" tag and invokes handler.
func (s *Service) RunMonitorTransfer(ctx context.Context, clientID string, handler MonitorTransferFunc) (MonitorReport, error) {
	var report MonitorReport
	if handler == nil {
		return report, errors.New("未注册文件整理处理器")
	}
	if !s.monitorRunning.CompareAndSwap(false, true) {
		return report, ErrMonitorAlreadyRunning
	}
	defer s.monitorRunning.Store(false)

	s.schedMu.Lock()
	s.lastMonRun = time.Now()
	s.schedMu.Unlock()

	mc, err := s.GetMultiConfig(ctx)
	if err != nil {
		return report, err
	}

	var targets []Config
	for _, c := range mc.Clients {
		if !c.Enable || c.Host == "" || !c.Monitor {
			continue
		}
		if clientID != "" && c.ID != clientID {
			continue
		}
		targets = append(targets, c)
	}
	if len(targets) == 0 {
		return report, nil
	}

	for _, c := range targets {
		cli, _, err := s.GetClientByID(ctx, c.ID, false)
		if err != nil {
			slog.Warn("downloader monitor skipped offline/cooldown client", "client", c.Name, "err", err)
			continue
		}
		report.CheckedClients++

		tagFilter := ""
		if c.OnlyNastool {
			tagFilter = EffectiveIsolationTag(c)
		}

		torrents, err := cli.ListTorrents(ctx, "completed", tagFilter)
		if err != nil {
			s.enterClientCooldown(c.ID, err)
			slog.Warn("downloader monitor list torrents failed", "client", c.Name, "err", err)
			continue
		}

		for _, t := range torrents {
			if hasTagToken(t.Tags, OrganizedTagName) {
				continue
			}
			// Guard against torrents still incomplete if a mock/client ignored filter=completed.
			if t.Progress < 99.9 && !strings.Contains(strings.ToLower(t.State), "up") && !strings.EqualFold(t.State, "pausedUP") && !strings.EqualFold(t.State, "stoppedUP") {
				continue
			}

			srcPath, matched := ResolveTorrentLocalPath(t, c.DownloadDirs)
			if c.MatchPath && !matched {
				continue
			}
			if srcPath == "" {
				continue
			}

			saveRoot, _ := MatchDownloadPath(t.SavePath, c.DownloadDirs)
			hint := s.ResolveDownloadHint(ctx, t.Hash, t.Name)

			report.MatchedTasks++
			outcome := handler(ctx, MonitorTask{
				ClientID:     c.ID,
				ClientName:   c.Name,
				TransferMode: c.TransferMode,
				Hash:         t.Hash,
				Name:         t.Name,
				SourcePath:   srcPath,
				SaveRoot:     saveRoot,
				Hint:         hint,
			})
			if outcome.Succeeded {
				report.Succeeded++
				tagCtx, tagCancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
				if c.TransferMode == "move" {
					if delErr := cli.DeleteTorrents(tagCtx, []string{t.Hash}, true); delErr != nil {
						slog.Warn("downloader monitor delete torrent after move failed", "client", c.Name, "hash", t.Hash, "err", delErr)
					}
				} else {
					if tagErr := cli.AddTags(tagCtx, []string{t.Hash}, OrganizedTagName); tagErr != nil {
						slog.Warn("downloader monitor add tag failed", "client", c.Name, "hash", t.Hash, "err", tagErr)
					}
				}
				tagCancel()
			} else {
				report.Failed++
				if outcome.Permanent {
					tagCtx, tagCancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
					_ = cli.AddTags(tagCtx, []string{t.Hash}, OrganizedTagName)
					tagCancel()
				}
			}
		}
	}
	return report, nil
}

// StartMonitor launches a background goroutine that periodically runs RunMonitorTransfer for monitored clients.
func (s *Service) StartMonitor(ctx context.Context, handler MonitorTransferFunc) {
	if s == nil || handler == nil {
		return
	}
	go func() {
		// Short initial delay so startup finishes cleanly before first check.
		for {
			mc, _ := s.GetMultiConfig(ctx)
			interval := time.Duration(mc.MonitorIntervalSeconds) * time.Second
			if interval < 10*time.Second {
				interval = DefaultMonitorSeconds * time.Second
			}

			hasMonitored := false
			for _, c := range mc.Clients {
				if c.Enable && c.Host != "" && c.Monitor {
					hasMonitored = true
					break
				}
			}

			s.schedMu.Lock()
			if hasMonitored {
				s.nextMonRun = time.Now().Add(interval)
			} else {
				s.nextMonRun = time.Time{}
			}
			s.schedMu.Unlock()

			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-s.monitorWake:
				timer.Stop()
				continue
			case <-timer.C:
				if hasMonitored {
					rep, err := s.RunMonitorTransfer(ctx, "", handler)
					if err != nil {
						if !errors.Is(err, ErrMonitorAlreadyRunning) {
							slog.Warn("downloader monitor run failed", "err", err)
						}
					} else if rep.MatchedTasks > 0 {
						slog.Info("downloader monitor finished", "clients", rep.CheckedClients, "tasks", rep.MatchedTasks, "succeeded", rep.Succeeded, "failed", rep.Failed)
					}
				}
			}
		}
	}()
}

func (s *Service) wakeMonitor() {
	if s.monitorWake == nil {
		return
	}
	select {
	case s.monitorWake <- struct{}{}:
	default:
	}
}

// MatchDownloadPath checks whether savePath falls inside any DownloadDirRule and returns the mapped path.
func MatchDownloadPath(savePath string, rules []DownloadDirRule) (string, bool) {
	normSave := normalizeCrossPath(savePath)
	if normSave == "" || len(rules) == 0 {
		return savePath, false
	}

	bestLen := -1
	bestOut := ""
	for _, r := range rules {
		ruleSave := normalizeCrossPath(r.SavePath)
		if ruleSave == "" {
			continue
		}
		if !isPathWithin(normSave, ruleSave) {
			continue
		}
		if len(ruleSave) > bestLen {
			bestLen = len(ruleSave)
			targetBase := strings.TrimSpace(r.ContainerPath)
			if targetBase == "" {
				targetBase = r.SavePath
			}
			normTarget := normalizeCrossPath(targetBase)
			suffix := strings.TrimPrefix(normSave, ruleSave)
			bestOut = formatOutputPath(normTarget+suffix, targetBase)
		}
	}
	if bestLen < 0 {
		return savePath, false
	}
	return bestOut, true
}

// ResolveTorrentLocalPath translates a torrent's content/save path using DownloadDirs mappings.
func ResolveTorrentLocalPath(t TorrentItem, rules []DownloadDirRule) (string, bool) {
	rawPath := strings.TrimSpace(t.ContentPath)
	if rawPath == "" {
		rawPath = joinCrossPath(t.SavePath, t.Name)
	}
	normRaw := normalizeCrossPath(rawPath)
	normSave := normalizeCrossPath(t.SavePath)

	_, matched := MatchDownloadPath(t.SavePath, rules)
	if matched && normSave != "" {
		bestLen := -1
		bestOut := ""
		for _, r := range rules {
			ruleSave := normalizeCrossPath(r.SavePath)
			if ruleSave == "" || !isPathWithin(normSave, ruleSave) {
				continue
			}
			if len(ruleSave) > bestLen {
				bestLen = len(ruleSave)
				targetBase := strings.TrimSpace(r.ContainerPath)
				if targetBase == "" {
					targetBase = r.SavePath
				}
				normTarget := normalizeCrossPath(targetBase)
				if isPathWithin(normRaw, ruleSave) {
					suffix := strings.TrimPrefix(normRaw, ruleSave)
					bestOut = formatOutputPath(normTarget+suffix, targetBase)
				} else {
					suffix := strings.TrimPrefix(normSave, ruleSave)
					base := normTarget + suffix
					if t.Name != "" {
						base = strings.TrimRight(base, "/") + "/" + strings.TrimLeft(normalizeCrossPath(t.Name), "/")
					}
					bestOut = formatOutputPath(base, targetBase)
				}
			}
		}
		if bestLen >= 0 {
			return bestOut, true
		}
	}
	return rawPath, matched
}

func normalizeCrossPath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if s == "" {
		return ""
	}
	// Strip trailing slash except root "/" or "C:/".
	if len(s) > 1 && !(len(s) == 3 && s[1] == ':' && s[2] == '/') {
		s = strings.TrimRight(s, "/")
	}
	return path.Clean(s)
}

func isPathWithin(candidate, parent string) bool {
	if candidate == "" || parent == "" {
		return false
	}
	cLower := strings.ToLower(candidate)
	pLower := strings.ToLower(parent)
	if cLower == pLower {
		return true
	}
	if pLower == "/" {
		return strings.HasPrefix(cLower, "/")
	}
	return strings.HasPrefix(cLower, pLower+"/")
}

func joinCrossPath(base, name string) string {
	b := strings.TrimSpace(base)
	n := strings.TrimSpace(name)
	if b == "" {
		return n
	}
	if n == "" {
		return b
	}
	if strings.Contains(b, "\\") && !strings.HasPrefix(b, "/") {
		return filepath.Join(b, n)
	}
	return strings.TrimRight(b, "/") + "/" + strings.TrimLeft(n, "/")
}

func formatOutputPath(posixCombined, originalHint string) string {
	if strings.Contains(originalHint, "\\") && !strings.HasPrefix(strings.TrimSpace(originalHint), "/") {
		return filepath.FromSlash(posixCombined)
	}
	return posixCombined
}

func generateClientID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "qb_" + hex.EncodeToString(b)
}
