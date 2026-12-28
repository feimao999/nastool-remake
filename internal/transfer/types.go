package transfer

import "github.com/feimao999/nastool-remake/internal/recognizer"

// Mode defines how files are placed into the destination media library.
type Mode string

const (
	ModeLink     Mode = "link"
	ModeSoftlink Mode = "softlink"
	ModeCopy     Mode = "copy"
	ModeMove     Mode = "move"
)

// OverwriteMode defines collision handling at the destination path.
type OverwriteMode string

const (
	OverwriteNever  OverwriteMode = "never"
	OverwriteSize   OverwriteMode = "size"
	OverwriteAlways OverwriteMode = "always"
)

const (
	DefaultMovieFormat     = "{title} ({year})/{title}-{part} ({year}) - {videoFormat}"
	DefaultTVFormat        = "{title} ({year})/Season {season}/{title}-{part} - {season_episode} - 第{episode}集"
	legacyDefaultMovieFmt  = "{title} ({year})/{title} ({year})-{part} - {videoFormat}"
	legacyDefaultTVFmt     = "{title} ({year})/Season {season}/{title} - {season_episode}-{part} - 第 {episode} 集"
)

const (
	MediaRefreshOff       = "off"
	MediaRefreshImmediate = "immediate"
	MediaRefreshScheduled = "scheduled"
)

// PendingMediaRefresh tracks whether any transfer succeeded and awaits the daily scheduled media refresh.
type PendingMediaRefresh struct {
	Dirty           bool   `json:"dirty"`
	PendingCount    int    `json:"pendingCount"`
	LastTransferAt  string `json:"lastTransferAt"`
	LastRefreshDate string `json:"lastRefreshDate"`
	LastRefreshAt   string `json:"lastRefreshAt"`
}

// Settings persists transfer, naming, scraping, TMDB key/cache, and media refresh rules in SQLite.
type Settings struct {
	TMDBKey                string        `json:"tmdbKey,omitempty"`
	TMDBCacheExpireEnabled *bool         `json:"tmdbCacheExpireEnabled,omitempty"`
	TMDBCacheExpireDays    int           `json:"tmdbCacheExpireDays"`
	DefaultMode            Mode          `json:"defaultMode"`
	OverwriteMode          OverwriteMode `json:"overwriteMode"`
	MinFileSizeMB          int           `json:"minFileSizeMb"`
	MovieTargetDir         string        `json:"movieTargetDir"`
	TVTargetDir            string        `json:"tvTargetDir"`
	AnimeTargetDir         string        `json:"animeTargetDir"`
	UnknownDir             string        `json:"unknownDir"`
	MovieFormat            string        `json:"movieFormat"`
	TVFormat               string        `json:"tvFormat"`
	SecondaryCategory      bool          `json:"secondaryCategory"`
	ScrapeNFO              bool          `json:"scrapeNfo"`
	ScrapeImages           bool          `json:"scrapeImages"`
	CollectionGuideTxt     bool          `json:"collectionGuideTxt"`
	RefreshMediaServer     bool          `json:"refreshMediaServer"`
	MediaRefreshMode       string        `json:"mediaRefreshMode"`
	MediaRefreshTime       string        `json:"mediaRefreshTime"`
	HistoryMaxRecords      *int          `json:"historyMaxRecords,omitempty"`
}

// SettingsView is the redacted API view returned by GET /api/settings/transfer (never exposes raw TMDBKey).
type SettingsView struct {
	HasTMDBKey             bool                `json:"hasTmdbKey"`
	TMDBCacheExpireEnabled bool                `json:"tmdbCacheExpireEnabled"`
	TMDBCacheExpireDays    int                 `json:"tmdbCacheExpireDays"`
	DefaultMode            Mode                `json:"defaultMode"`
	OverwriteMode          OverwriteMode       `json:"overwriteMode"`
	MinFileSizeMB          int                 `json:"minFileSizeMb"`
	MovieTargetDir         string              `json:"movieTargetDir"`
	TVTargetDir            string              `json:"tvTargetDir"`
	AnimeTargetDir         string              `json:"animeTargetDir"`
	UnknownDir             string              `json:"unknownDir"`
	MovieFormat            string              `json:"movieFormat"`
	TVFormat               string              `json:"tvFormat"`
	SecondaryCategory      bool                `json:"secondaryCategory"`
	ScrapeNFO              bool                `json:"scrapeNfo"`
	ScrapeImages           bool                `json:"scrapeImages"`
	CollectionGuideTxt     bool                `json:"collectionGuideTxt"`
	RefreshMediaServer     bool                `json:"refreshMediaServer"`
	MediaRefreshMode       string              `json:"mediaRefreshMode"`
	MediaRefreshTime       string              `json:"mediaRefreshTime"`
	HistoryMaxRecords      int                 `json:"historyMaxRecords"`
	PendingRefresh         PendingMediaRefresh `json:"pendingRefresh"`
}

func boolPtr(v bool) *bool { return &v }
func intPtr(v int) *int    { return &v }

const DefaultHistoryMaxRecords = 2000

// DefaultSettings returns sensible defaults.
func DefaultSettings() Settings {
	return Settings{
		TMDBCacheExpireEnabled: boolPtr(true),
		TMDBCacheExpireDays:    10,
		DefaultMode:            ModeLink,
		OverwriteMode:          OverwriteSize,
		MinFileSizeMB:          150,
		MovieFormat:            DefaultMovieFormat,
		TVFormat:               DefaultTVFormat,
		SecondaryCategory:      true,
		ScrapeNFO:              true,
		ScrapeImages:           true,
		CollectionGuideTxt:     true,
		RefreshMediaServer:     true,
		MediaRefreshMode:       MediaRefreshImmediate,
		MediaRefreshTime:       "20:00",
		HistoryMaxRecords:      intPtr(DefaultHistoryMaxRecords),
	}
}

// HistoryRecord represents one row in transfer_history.
type HistoryRecord struct {
	ID         int64  `json:"id"`
	SourcePath string `json:"sourcePath"`
	DestPath   string `json:"destPath"`
	Mode       Mode   `json:"mode"`
	MediaType  string `json:"mediaType"`
	TMDBID     int    `json:"tmdbId"`
	Title      string `json:"title"`
	Year       string `json:"year"`
	Category   string `json:"category"`
	Season     *int   `json:"season"`
	Episode    string `json:"episode"`
	SizeBytes  int64  `json:"sizeBytes"`
	Status     string `json:"status"` // success | failed | skipped
	Message    string `json:"message"`
	CreatedAt  string `json:"createdAt"`
}

// UnmatchedRecord represents an unidentified or failed media item waiting for manual action.
type UnmatchedRecord struct {
	ID         int64  `json:"id"`
	SourcePath string `json:"sourcePath"`
	TargetDir  string `json:"targetDir"`
	Mode       Mode   `json:"mode"`
	Reason     string `json:"reason"`
	SizeBytes  int64  `json:"sizeBytes"`
	Status     string `json:"status"` // pending | resolved | ignored
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// SyncDir represents a monitored directory configuration in sync_dirs.
type SyncDir struct {
	ID            int64  `json:"id"`
	SourceDir     string `json:"sourceDir"`
	TargetDir     string `json:"targetDir"`
	UnknownDir    string `json:"unknownDir"`
	Mode          Mode   `json:"mode"`
	RenameEnabled bool   `json:"renameEnabled"`
	Compatibility bool   `json:"compatibility"` // use polling instead of OS fsnotify (for SMB/NFS)
	Enabled       bool   `json:"enabled"`
	Note          string `json:"note"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// TransferRequest triggers recognition and transfer for a file or directory.
type TransferRequest struct {
	SourcePath     string               `json:"sourcePath"`
	TargetDir      string               `json:"targetDir,omitempty"`
	UnknownDir     string               `json:"unknownDir,omitempty"`
	Mode           Mode                 `json:"mode,omitempty"`
	RenameEnabled  *bool                `json:"renameEnabled,omitempty"`
	TMDBID         int                  `json:"tmdbId,omitempty"`
	MediaType      recognizer.MediaType `json:"mediaType,omitempty"`
	SeasonOverride         *int                         `json:"seasonOverride,omitempty"`
	HintSeason             int                          `json:"-"` // Soft fallback season from subscription hint when filename omits explicit season
	SourceTitleHint        string                       `json:"-"` // Original Mikan/RSS title from download hint (e.g. contains 特别篇 title when MKV filename omits it)
	RecognitionRoot        string                       `json:"-"` // Download/sync root prefix stripped before AI/Tavily recognition
	MinSizeMB              *int                         `json:"minSizeMb,omitempty"`
	BatchStats             *recognizer.BatchSeasonStats `json:"-"`
	EpisodeOffsetOverride  int                          `json:"-"`
	Season0EpisodeOverride int                          `json:"-"`
	Season0TitleOverride   string                       `json:"-"`
	ForceSpecialRaw        bool                         `json:"-"`
	SkipAutoOffset         bool                         `json:"-"`
	MovieTitleHint         string                       `json:"-"`
}

// TransferItemResult summarizes one processed file.
type TransferItemResult struct {
	SourcePath string `json:"sourcePath"`
	DestPath   string `json:"destPath"`
	Status     string `json:"status"` // success | skipped | unmatched | failed
	Message    string `json:"message"`
	Title      string `json:"title,omitempty"`
	TMDBID     int    `json:"tmdbId,omitempty"`
	Category   string `json:"category,omitempty"`

	// Internal rich notification & collection manifest fields
	Year         string               `json:"-"`
	MediaType    recognizer.MediaType `json:"-"`
	Season       int                  `json:"-"`
	Episodes     []int                `json:"-"`
	IsSpecial    bool                 `json:"-"`
	VoteAverage  float64              `json:"-"`
	PosterPath   string               `json:"-"`
	BackdropPath string               `json:"-"`
	Resolution   string               `json:"-"`
	Source       string               `json:"-"`
	ReleaseGroup string               `json:"-"`
	Effect       string               `json:"-"`
	SizeBytes    int64                `json:"-"`
	Mode         Mode                 `json:"-"`
	ShowRoot     string               `json:"-"`
}

// BatchTransferReport summarizes a file or directory transfer run.
type BatchTransferReport struct {
	TotalFiles     int                  `json:"totalFiles"`
	Succeeded      int                  `json:"succeeded"`
	Skipped        int                  `json:"skipped"`
	Unmatched      int                  `json:"unmatched"`
	Failed         int                  `json:"failed"`
	GuideWritten   string               `json:"guideWritten,omitempty"`
	Items          []TransferItemResult `json:"items"`
}
