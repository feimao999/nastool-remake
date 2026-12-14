package media

import "context"

// ServerType identifies supported media server backends.
type ServerType string

const (
	ServerTypeEmby     ServerType = "emby"
	ServerTypeJellyfin ServerType = "jellyfin"
)

// Config stores connection settings for the active media server.
type Config struct {
	Type               ServerType `json:"type"`
	Enable             bool       `json:"enable"`
	Host               string     `json:"host"`
	PlayHost           string     `json:"playHost"`
	APIKey             string     `json:"apiKey,omitempty"`
	Username           string     `json:"username"`
	InsecureSkipVerify bool       `json:"insecureSkipVerify"`
}

// ConfigView omits sensitive APIKey in GET responses.
type ConfigView struct {
	Type               ServerType `json:"type"`
	Enable             bool       `json:"enable"`
	Host               string     `json:"host"`
	PlayHost           string     `json:"playHost"`
	HasAPIKey          bool       `json:"hasApiKey"`
	Username           string     `json:"username"`
	InsecureSkipVerify bool       `json:"insecureSkipVerify"`
}

// ServerStatus reports online/offline reachability and server identity.
type ServerStatus struct {
	Configured bool       `json:"configured"`
	Enabled    bool       `json:"enabled"`
	Online     bool       `json:"online"`
	Type       ServerType `json:"type"`
	ServerName string     `json:"serverName,omitempty"`
	Version    string     `json:"version,omitempty"`
	ServerID   string     `json:"serverId,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// MediaCounts summarizes total counts across libraries.
type MediaCounts struct {
	MovieCount   int `json:"movieCount"`
	SeriesCount  int `json:"seriesCount"`
	EpisodeCount int `json:"episodeCount"`
}

// LibraryItem represents a top-level Emby/Jellyfin media library view.
type LibraryItem struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	CollectionType string `json:"collectionType"`
	ImageURL       string `json:"imageUrl"`
}

// MediaCard represents a resume or latest media entry displayed on the dashboard.
type MediaCard struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"` // "movie" | "tv"
	ImageURL string  `json:"imageUrl"`
	PlayURL  string  `json:"playUrl"`
	Percent  float64 `json:"percent,omitempty"`
}

// DashboardData bundles all media server data for the home dashboard.
type DashboardData struct {
	Status    ServerStatus  `json:"status"`
	Counts    MediaCounts   `json:"counts"`
	Libraries []LibraryItem `json:"libraries"`
	Resume    []MediaCard   `json:"resume"`
	Latest    []MediaCard   `json:"latest"`
}

// LibraryMediaCheck reports whether a movie or TV season exists in the active media server.
type LibraryMediaCheck struct {
	Online   bool   `json:"online"`
	Found    bool   `json:"found"`
	ItemID   string `json:"itemId,omitempty"`
	PlayURL  string `json:"playUrl,omitempty"`
	Episodes []int  `json:"episodes,omitempty"`
}

// Client abstracts Emby, Jellyfin, and future media server providers.
type Client interface {
	Type() ServerType
	Status(ctx context.Context) (ServerStatus, error)
	GetCounts(ctx context.Context) (MediaCounts, error)
	GetLibraries(ctx context.Context) ([]LibraryItem, error)
	GetResume(ctx context.Context, limit int) ([]MediaCard, error)
	GetLatest(ctx context.Context, limit int) ([]MediaCard, error)
	FetchImage(ctx context.Context, itemID, kind, tag string) ([]byte, string, error)
	RefreshLibrary(ctx context.Context) error
	CheckMovie(ctx context.Context, tmdbID int, title, year string) (LibraryMediaCheck, error)
	CheckSeriesSeason(ctx context.Context, tmdbID int, title, year string, season int) (LibraryMediaCheck, error)
}
