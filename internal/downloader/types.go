package downloader

import "context"

// ClientType identifies supported torrent downloaders.
type ClientType string

const (
	ClientTypeQBittorrent ClientType = "qbittorrent"
)

// Config holds downloader connection and default task template settings.
type Config struct {
	Type               ClientType `json:"type"`
	Enable             bool       `json:"enable"`
	Host               string     `json:"host"`
	Username           string     `json:"username"`
	Password           string     `json:"password,omitempty"`
	InsecureSkipVerify bool       `json:"insecureSkipVerify"`
	DefaultSavePath    string     `json:"defaultSavePath"`
	DefaultCategory    string     `json:"defaultCategory"`
	DefaultTags        string     `json:"defaultTags"`
	Paused             bool       `json:"paused"`
}

// ConfigView omits Password in GET API responses.
type ConfigView struct {
	Type               ClientType `json:"type"`
	Enable             bool       `json:"enable"`
	Host               string     `json:"host"`
	Username           string     `json:"username"`
	HasPassword        bool       `json:"hasPassword"`
	InsecureSkipVerify bool       `json:"insecureSkipVerify"`
	DefaultSavePath    string     `json:"defaultSavePath"`
	DefaultCategory    string     `json:"defaultCategory"`
	DefaultTags        string     `json:"defaultTags"`
	Paused             bool       `json:"paused"`
}

// Status describes downloader availability, cooldown state, and aggregate speeds.
type Status struct {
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

// TransferStats holds aggregate speeds and optional downloader free disk space.
type TransferStats struct {
	DownloadSpeed int64
	UploadSpeed   int64
	FreeDiskBytes int64
}

// TorrentItem represents a normalized torrent task shown in the UI.
type TorrentItem struct {
	Hash     string  `json:"hash"`
	Name     string  `json:"name"`
	Size     int64   `json:"size"`
	Progress float64 `json:"progress"` // 0..100
	DlSpeed  int64   `json:"dlSpeed"`
	UpSpeed  int64   `json:"upSpeed"`
	ETA      int64   `json:"eta"`
	State    string  `json:"state"`
	Category string  `json:"category"`
	Tags     string  `json:"tags"`
	SavePath string  `json:"savePath"`
	AddedOn  int64   `json:"addedOn"`
}

// AddTorrentRequest defines parameters for pushing a torrent/magnet link.
type AddTorrentRequest struct {
	URLs     string `json:"urls"`
	SavePath string `json:"savePath"`
	Category string `json:"category"`
	Tags     string `json:"tags"`
	Paused   bool   `json:"paused"`
}

// DashboardData bundles downloader status and active torrent list.
type DashboardData struct {
	Status     Status        `json:"status"`
	Torrents   []TorrentItem `json:"torrents"`
	Categories []string      `json:"categories"`
}

// Client abstracts downloader APIs (currently qBittorrent, extensible later).
type Client interface {
	Login(ctx context.Context) error
	Version(ctx context.Context) (string, error)
	TransferStats(ctx context.Context) (TransferStats, error)
	ListTorrents(ctx context.Context, filter string) ([]TorrentItem, error)
	PauseTorrents(ctx context.Context, hashes []string) error
	ResumeTorrents(ctx context.Context, hashes []string) error
	DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error
	AddTorrent(ctx context.Context, req AddTorrentRequest) error
	Categories(ctx context.Context) ([]string, error)
}
