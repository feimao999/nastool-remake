package downloader

import "context"

// ClientType identifies supported torrent downloaders.
type ClientType string

const (
	ClientTypeQBittorrent ClientType = "qbittorrent"
	DefaultTagValue                  = "nastool_R"
	OrganizedTagName                 = "已整理"
)

// DownloadDirRule maps downloader save directories to NASTool accessible paths and categories.
type DownloadDirRule struct {
	MediaType     string `json:"mediaType"`     // "" | "movie" | "tv" | "anime"
	Category      string `json:"category"`      // optional qBittorrent category
	SavePath      string `json:"savePath"`      // path seen by downloader
	ContainerPath string `json:"containerPath"` // path seen by NASTool (optional, defaults to SavePath)
}

// Config holds downloader connection, transfer monitoring, isolation, and default task settings.
type Config struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Type               ClientType        `json:"type"`
	Enable             bool              `json:"enable"`
	Host               string            `json:"host"`
	Username           string            `json:"username"`
	Password           string            `json:"password,omitempty"`
	InsecureSkipVerify bool              `json:"insecureSkipVerify"`
	DefaultSavePath    string            `json:"defaultSavePath"`
	DefaultCategory    string            `json:"defaultCategory"`
	DefaultTags        string            `json:"defaultTags"`
	Paused             bool              `json:"paused"`
	Monitor            bool              `json:"monitor"`
	TransferMode       string            `json:"transferMode"` // link | softlink | copy | move
	OnlyNastool        bool              `json:"onlyNastool"`  // tag isolation (only manage/transfer matching tag)
	IsolationTag       string            `json:"isolationTag"` // override tag; falls back to DefaultTags then "nastool_R"
	MatchPath          bool              `json:"matchPath"`    // directory isolation (only manage/transfer in DownloadDirs)
	DownloadDirs       []DownloadDirRule `json:"downloadDirs"`
}

// ConfigView omits Password in GET API responses.
type ConfigView struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Type               ClientType        `json:"type"`
	Enable             bool              `json:"enable"`
	Host               string            `json:"host"`
	Username           string            `json:"username"`
	HasPassword        bool              `json:"hasPassword"`
	InsecureSkipVerify bool              `json:"insecureSkipVerify"`
	DefaultSavePath    string            `json:"defaultSavePath"`
	DefaultCategory    string            `json:"defaultCategory"`
	DefaultTags        string            `json:"defaultTags"`
	Paused             bool              `json:"paused"`
	Monitor            bool              `json:"monitor"`
	TransferMode       string            `json:"transferMode"`
	OnlyNastool        bool              `json:"onlyNastool"`
	IsolationTag       string            `json:"isolationTag"`
	MatchPath          bool              `json:"matchPath"`
	DownloadDirs       []DownloadDirRule `json:"downloadDirs"`
}

// MultiConfig stores multiple downloader configurations plus polling & monitor intervals.
type MultiConfig struct {
	DefaultID              string   `json:"defaultId"`
	MonitorIntervalSeconds int      `json:"monitorIntervalSeconds"` // default 300 (5 min)
	SpeedPollSeconds       int      `json:"speedPollSeconds"`       // default 10 (0 = disabled)
	TorrentPollSeconds     int      `json:"torrentPollSeconds"`     // default 120 (0 = disabled)
	OfflineNotify          *bool    `json:"offlineNotify,omitempty"` // default true
	Clients                []Config `json:"clients"`
}

// EffectiveOfflineNotify returns whether downloader offline alert notifications are enabled (default true).
func EffectiveOfflineNotify(mc MultiConfig) bool {
	if mc.OfflineNotify == nil {
		return true
	}
	return *mc.OfflineNotify
}

// MultiConfigView redacts passwords for UI rendering.
type MultiConfigView struct {
	DefaultID              string       `json:"defaultId"`
	MonitorIntervalSeconds int          `json:"monitorIntervalSeconds"`
	SpeedPollSeconds       int          `json:"speedPollSeconds"`
	TorrentPollSeconds     int          `json:"torrentPollSeconds"`
	OfflineNotify          bool         `json:"offlineNotify"`
	Clients                []ConfigView `json:"clients"`
}

// Status describes downloader availability, cooldown state, and aggregate speeds.
type Status struct {
	ID                string     `json:"id,omitempty"`
	Name              string     `json:"name,omitempty"`
	Configured        bool       `json:"configured"`
	Enabled           bool       `json:"enabled"`
	Online            bool       `json:"online"`
	InCooldown        bool       `json:"inCooldown"`
	RetryAfterSeconds int64      `json:"retryAfterSeconds"`
	Type              ClientType `json:"type"`
	Version           string     `json:"version,omitempty"`
	DownloadSpeed     int64      `json:"downloadSpeed"`
	UploadSpeed       int64      `json:"uploadSpeed"`
	FreeDiskBytes     int64      `json:"freeDiskBytes"`
	ActiveCount       int        `json:"activeCount"`
	TotalCount        int        `json:"totalCount"`
	Error             string     `json:"error,omitempty"`
	Message           string     `json:"message,omitempty"`
}

// SpeedStatsResponse serves lightweight live speed polling without listing torrents.
type SpeedStatsResponse struct {
	ID                string `json:"id,omitempty"`
	Name              string `json:"name,omitempty"`
	Configured        bool   `json:"configured"`
	Enabled           bool   `json:"enabled"`
	Online            bool   `json:"online"`
	InCooldown        bool   `json:"inCooldown"`
	RetryAfterSeconds int64  `json:"retryAfterSeconds"`
	DownloadSpeed     int64  `json:"downloadSpeed"`
	UploadSpeed       int64  `json:"uploadSpeed"`
	Error             string `json:"error,omitempty"`
}

// TransferStats holds aggregate speeds and optional downloader free disk space.
type TransferStats struct {
	DownloadSpeed int64
	UploadSpeed   int64
	FreeDiskBytes int64
}

// TorrentItem represents a normalized torrent task shown in the UI.
type TorrentItem struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Size        int64   `json:"size"`
	Progress    float64 `json:"progress"` // 0..100
	DlSpeed     int64   `json:"dlSpeed"`
	UpSpeed     int64   `json:"upSpeed"`
	ETA         int64   `json:"eta"`
	State       string  `json:"state"`
	ForceStart  bool    `json:"forceStart"`
	Category    string  `json:"category"`
	Tags        string  `json:"tags"`
	SavePath    string  `json:"savePath"`
	ContentPath string  `json:"contentPath,omitempty"`
	AddedOn     int64   `json:"addedOn"`
}

// DownloadHintInput carries subscription identity when pushing a torrent so the transfer monitor
// can directly use the known TMDB ID without guessing from abbreviated release filenames.
type DownloadHintInput struct {
	Title      string // RSS/torrent title as seen when pushing
	Enclosure  string // magnet or .torrent URL
	SourceType string // "subscribe" | "mikan"
	SourceID   string // media_subscriptions.id or mikan_subscriptions.id
	MediaType  string // "movie" | "tv" | "anime"
	TMDBID     int
	Season     int
	ProxyURL   string // optional proxy for fetching .torrent bytes to compute InfoHash
}

// DownloadHint is a resolved hint linking a completed torrent back to its originating subscription/TMDB ID.
type DownloadHint struct {
	InfoHash   string
	TitleRaw   string
	SourceType string
	SourceID   string
	MediaType  string
	TMDBID     int
	Season     int
}

// AddTorrentRequest defines parameters for pushing a torrent/magnet link.
type AddTorrentRequest struct {
	DownloaderID string             `json:"downloaderId,omitempty"`
	URLs         string             `json:"urls"`
	SavePath     string             `json:"savePath"`
	Category     string             `json:"category"`
	Tags         string             `json:"tags"`
	Paused       bool               `json:"paused"`
	Hint         *DownloadHintInput `json:"-"`
}

// DashboardData bundles downloader status and active torrent list.
type DashboardData struct {
	Status     Status        `json:"status"`
	Torrents   []TorrentItem `json:"torrents"`
	Categories []string      `json:"categories"`
}

// MonitorTask represents a completed torrent queued for automatic file transfer.
type MonitorTask struct {
	ClientID     string
	ClientName   string
	TransferMode string
	Hash         string
	Name         string
	SourcePath   string
	SaveRoot     string
	Hint         *DownloadHint
}

// MonitorTransferOutcome reports the result of transferring a single torrent's files.
type MonitorTransferOutcome struct {
	Succeeded bool
	Permanent bool // true if unmatched/skipped so we shouldn't retry endlessly every cycle
	Message   string
}

// MonitorTransferFunc executes file transfer for one completed torrent task.
type MonitorTransferFunc func(ctx context.Context, task MonitorTask) MonitorTransferOutcome

// MonitorReport summarizes one monitor scan pass across monitored downloaders.
type MonitorReport struct {
	CheckedClients int `json:"checkedClients"`
	MatchedTasks   int `json:"matchedTasks"`
	Succeeded      int `json:"succeeded"`
	Failed         int `json:"failed"`
}

// Client abstracts downloader APIs (currently qBittorrent, extensible later).
type Client interface {
	Login(ctx context.Context) error
	Version(ctx context.Context) (string, error)
	TransferSpeedOnly(ctx context.Context) (TransferStats, error)
	TransferStats(ctx context.Context) (TransferStats, error)
	ListTorrents(ctx context.Context, filter, tag string) ([]TorrentItem, error)
	GetTorrentsByHashes(ctx context.Context, hashes []string) ([]TorrentItem, error)
	PauseTorrents(ctx context.Context, hashes []string) error
	ResumeTorrents(ctx context.Context, hashes []string) error
	SetForceStart(ctx context.Context, hashes []string, value bool) error
	DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error
	AddTags(ctx context.Context, hashes []string, tags string) error
	AddTorrent(ctx context.Context, req AddTorrentRequest) error
	Categories(ctx context.Context) ([]string, error)
}
