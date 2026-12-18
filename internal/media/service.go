package media

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	ConfigKeyMediaServer     = "media.server"
	ConfigKeyMediaWebhookKey = "media.webhook_key"
	SecretUnchangedMarker    = "__UNCHANGED__"
)

type webhookKeyConfig struct {
	Key string `json:"key"`
}

// Service manages configured media server connections and cached poster proxying.
type Service struct {
	db         *db.DB
	imageCache *ImageCache

	mu     sync.Mutex
	client Client
}

// NewService creates a media Service with a 24 MiB / 15m in-memory poster cache.
func NewService(database *db.DB) *Service {
	return &Service{
		db:         database,
		imageCache: NewImageCache(24<<20, 15*time.Minute),
	}
}

// GetConfig reads stored media server configuration.
func (s *Service) GetConfig(ctx context.Context) (Config, error) {
	cfg := Config{Type: ServerTypeEmby}
	_, err := s.db.GetConfig(ctx, ConfigKeyMediaServer, &cfg)
	if cfg.Type != ServerTypeJellyfin {
		cfg.Type = ServerTypeEmby
	}
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.PlayHost = strings.TrimSpace(cfg.PlayHost)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.Username = strings.TrimSpace(cfg.Username)
	return cfg, err
}

// GetConfigView returns non-sensitive configuration for UI rendering.
func (s *Service) GetConfigView(ctx context.Context) (ConfigView, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	return ConfigView{
		Type:               cfg.Type,
		Enable:             cfg.Enable,
		Host:               cfg.Host,
		PlayHost:           cfg.PlayHost,
		HasAPIKey:          cfg.APIKey != "",
		Username:           cfg.Username,
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}, nil
}

// SaveConfig validates and persists media server settings, preserving APIKey when unchanged.
func (s *Service) SaveConfig(ctx context.Context, input Config) (ConfigView, error) {
	existing, err := s.GetConfig(ctx)
	if err != nil {
		return ConfigView{}, err
	}

	next := Config{
		Type:               input.Type,
		Enable:             input.Enable,
		Host:               strings.TrimSpace(input.Host),
		PlayHost:           strings.TrimSpace(input.PlayHost),
		Username:           strings.TrimSpace(input.Username),
		InsecureSkipVerify: input.InsecureSkipVerify,
	}
	if next.Type != ServerTypeJellyfin {
		next.Type = ServerTypeEmby
	}
	keyInput := strings.TrimSpace(input.APIKey)
	if keyInput == SecretUnchangedMarker {
		next.APIKey = existing.APIKey
	} else {
		next.APIKey = keyInput
	}

	if next.Host != "" {
		clean, err := normalizeBaseURL(next.Host)
		if err != nil {
			return ConfigView{}, err
		}
		next.Host = strings.TrimRight(clean, "/")
	}
	if next.PlayHost != "" {
		clean, err := normalizeBaseURL(next.PlayHost)
		if err != nil {
			return ConfigView{}, err
		}
		next.PlayHost = strings.TrimRight(clean, "/")
	}

	if err := s.db.SetConfig(ctx, ConfigKeyMediaServer, next); err != nil {
		return ConfigView{}, err
	}

	s.mu.Lock()
	s.client = nil
	s.mu.Unlock()
	s.imageCache.Clear()

	return ConfigView{
		Type:               next.Type,
		Enable:             next.Enable,
		Host:               next.Host,
		PlayHost:           next.PlayHost,
		HasAPIKey:          next.APIKey != "",
		Username:           next.Username,
		InsecureSkipVerify: next.InsecureSkipVerify,
	}, nil
}

// TestConnection tests connectivity with either unsaved form input or stored settings.
func (s *Service) TestConnection(ctx context.Context, override *Config) (ServerStatus, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return ServerStatus{}, err
	}
	if override != nil {
		if override.Type == ServerTypeEmby || override.Type == ServerTypeJellyfin {
			cfg.Type = override.Type
		}
		if v := strings.TrimSpace(override.Host); v != "" {
			cfg.Host = v
		}
		if v := strings.TrimSpace(override.PlayHost); v != "" {
			cfg.PlayHost = v
		}
		if v := strings.TrimSpace(override.Username); v != "" {
			cfg.Username = v
		}
		keyIn := strings.TrimSpace(override.APIKey)
		if keyIn != "" && keyIn != SecretUnchangedMarker {
			cfg.APIKey = keyIn
		}
		cfg.InsecureSkipVerify = override.InsecureSkipVerify
		cfg.Enable = true
	}

	client, err := newEmbyJellyfinClient(cfg)
	if err != nil {
		return ServerStatus{Configured: false, Enabled: cfg.Enable, Type: cfg.Type, Error: err.Error()}, err
	}
	return client.Status(ctx)
}

func (s *Service) activeClient(ctx context.Context) (Client, Config, error) {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, cfg, err
	}
	if !cfg.Enable || cfg.Host == "" || cfg.APIKey == "" {
		return nil, cfg, errors.New("尚未启用或未配置媒体服务器")
	}

	s.mu.Lock()
	cached := s.client
	s.mu.Unlock()
	if cached != nil {
		return cached, cfg, nil
	}

	cli, err := newEmbyJellyfinClient(cfg)
	if err != nil {
		return nil, cfg, err
	}
	s.mu.Lock()
	s.client = cli
	s.mu.Unlock()
	return cli, cfg, nil
}

// Dashboard fetches counts, resume, and latest items independently (libraries are omitted).
// If the media server is offline or sleeping, it returns Online=false cleanly instead of failing.
func (s *Service) Dashboard(ctx context.Context) DashboardData {
	return s.DashboardFiltered(ctx, true, true, true)
}

// DashboardFiltered selectively queries only the dashboard modules requested by visibility settings.
func (s *Service) DashboardFiltered(ctx context.Context, needCounts, needResume, needLatest bool) DashboardData {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return DashboardData{
			Status: ServerStatus{Error: err.Error()},
		}
	}
	if !cfg.Enable || cfg.Host == "" || cfg.APIKey == "" {
		return DashboardData{
			Status: ServerStatus{
				Configured: cfg.Host != "" && cfg.APIKey != "",
				Enabled:    cfg.Enable,
				Online:     false,
				Type:       cfg.Type,
			},
			Libraries: []LibraryItem{},
			Resume:    []MediaCard{},
			Latest:    []MediaCard{},
		}
	}

	cli, _, err := s.activeClient(ctx)
	if err != nil {
		return DashboardData{
			Status:    ServerStatus{Configured: true, Enabled: true, Online: false, Type: cfg.Type, Error: err.Error()},
			Libraries: []LibraryItem{},
			Resume:    []MediaCard{},
			Latest:    []MediaCard{},
		}
	}

	status, err := cli.Status(ctx)
	if err != nil {
		return DashboardData{
			Status:    status,
			Libraries: []LibraryItem{},
			Resume:    []MediaCard{},
			Latest:    []MediaCard{},
		}
	}

	out := DashboardData{
		Status:    status,
		Libraries: []LibraryItem{},
		Resume:    []MediaCard{},
		Latest:    []MediaCard{},
	}

	var wg sync.WaitGroup
	if needCounts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if counts, err := cli.GetCounts(ctx); err == nil {
				out.Counts = counts
			}
		}()
	}
	if needResume {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if resume, err := cli.GetResume(ctx, 12); err == nil && resume != nil {
				out.Resume = resume
			}
		}()
	}
	if needLatest {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if latest, err := cli.GetLatest(ctx, 18); err == nil && latest != nil {
				out.Latest = latest
			}
		}()
	}

	wg.Wait()
	return out
}

// GetImage serves a media poster from the bounded RAM TTL cache or fetches it from the active media server.
func (s *Service) GetImage(ctx context.Context, itemID, kind, tag string) ([]byte, string, error) {
	if kind != "backdrop" {
		kind = "primary"
	}
	cacheKey := itemID + ":" + kind + ":" + tag
	if data, ct, ok := s.imageCache.Get(cacheKey); ok {
		return data, ct, nil
	}

	cli, _, err := s.activeClient(ctx)
	if err != nil {
		return nil, "", err
	}
	data, ct, err := cli.FetchImage(ctx, itemID, kind, tag)
	if err != nil {
		return nil, "", err
	}
	s.imageCache.Set(cacheKey, data, ct)
	return data, ct, nil
}

// RefreshLibrary triggers a root library scan on the active media server.
func (s *Service) RefreshLibrary(ctx context.Context) error {
	cli, _, err := s.activeClient(ctx)
	if err != nil {
		return err
	}
	return cli.RefreshLibrary(ctx)
}

// CheckMovie reports whether a movie exists in the active media server.
// If the media server is unconfigured or offline, it returns Online=false cleanly.
func (s *Service) CheckMovie(ctx context.Context, tmdbID int, title, year string) LibraryMediaCheck {
	cli, _, err := s.activeClient(ctx)
	if err != nil {
		return LibraryMediaCheck{Online: false}
	}
	res, err := cli.CheckMovie(ctx, tmdbID, title, year)
	if err != nil {
		return LibraryMediaCheck{Online: false}
	}
	return res
}

// CheckSeriesSeason lists existing episode numbers for a TV/anime season on the active media server.
// If the media server is unconfigured or offline, it returns Online=false cleanly.
func (s *Service) CheckSeriesSeason(ctx context.Context, tmdbID int, title, year string, season int) LibraryMediaCheck {
	cli, _, err := s.activeClient(ctx)
	if err != nil {
		return LibraryMediaCheck{Online: false}
	}
	res, err := cli.CheckSeriesSeason(ctx, tmdbID, title, year, season)
	if err != nil {
		return LibraryMediaCheck{Online: false}
	}
	return res
}

func generateWebhookKey() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "wh_" + hex.EncodeToString(buf), nil
}

// GetOrCreateWebhookKey returns the dedicated media webhook key, generating one on first access.
func (s *Service) GetOrCreateWebhookKey(ctx context.Context) (string, error) {
	var rec webhookKeyConfig
	if _, err := s.db.GetConfig(ctx, ConfigKeyMediaWebhookKey, &rec); err != nil {
		return "", err
	}
	if key := strings.TrimSpace(rec.Key); key != "" {
		return key, nil
	}
	return s.RegenerateWebhookKey(ctx)
}

// RegenerateWebhookKey creates and persists a fresh dedicated media webhook key.
func (s *Service) RegenerateWebhookKey(ctx context.Context) (string, error) {
	key, err := generateWebhookKey()
	if err != nil {
		return "", err
	}
	if err := s.db.SetConfig(ctx, ConfigKeyMediaWebhookKey, webhookKeyConfig{Key: key}); err != nil {
		return "", err
	}
	return key, nil
}

// VerifyWebhookKey performs a constant-time check against the dedicated media webhook key.
func (s *Service) VerifyWebhookKey(ctx context.Context, key string) bool {
	got := strings.TrimSpace(key)
	if got == "" {
		return false
	}
	var rec webhookKeyConfig
	if _, err := s.db.GetConfig(ctx, ConfigKeyMediaWebhookKey, &rec); err != nil {
		return false
	}
	stored := strings.TrimSpace(rec.Key)
	if stored == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(stored)) == 1
}
