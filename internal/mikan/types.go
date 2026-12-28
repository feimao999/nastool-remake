package mikan

// QuickPreset defines a built-in anime subtitle/resolution preset filter.
type QuickPreset struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Pattern string `json:"pattern"`
}

// DefaultQuickPresets mirrors proven Mikan release matching presets.
var DefaultQuickPresets = []QuickPreset{
	{Key: "chs_jpn", Label: "简日双语", Pattern: `简日|简中双语|JPSC|CHS[&_+\-\s]?JPN|JPN[&_+\-\s]?CHS`},
	{Key: "chs", Label: "简体/简中", Pattern: `简体|简中|简日|\bCHS\b|\bGB\b|\bJPSC\b`},
	{Key: "chs_cht", Label: "简繁双语", Pattern: `简繁|双语字幕|CHS[&_+\-\s]?CHT|CHT[&_+\-\s]?CHS`},
	{Key: "chs_cht_jpn", Label: "简日繁/三语", Pattern: `简日繁|简繁日|繁简日|繁日简|三语|CHS[&_+\-\s]*CHT[&_+\-\s]*JPN|JPSC[&_+\-\s]*JPTC`},
	{Key: "cht", Label: "繁体/繁日", Pattern: `繁体|繁中|繁日|\bCHT\b|\bBIG5\b|\bJPTC\b`},
	{Key: "soft_sub", Label: "内封", Pattern: `内封|软字幕`},
	{Key: "hard_sub", Label: "内嵌", Pattern: `内嵌|硬字幕`},
	{Key: "1080p", Label: "1080P", Pattern: `1080[pi]|1920[x×]1080|\bFHD\b`},
	{Key: "2160p", Label: "4K/2160P", Pattern: `2160p|\b4K\b|3840[x×]2160|\bUHD\b`},
}

// DefaultSettings configures global Mikan chasing defaults.
type DefaultSettings struct {
	MikanDomain           string   `json:"mikanDomain"`
	APIKey                string   `json:"apiKey"`
	DefaultEnableDownload bool     `json:"defaultEnableDownload"`
	GlobalIntervalEnable  bool     `json:"globalIntervalEnable"`
	IntervalMinutes       int      `json:"intervalMinutes"`
	AutoComplete          bool     `json:"autoComplete"`
	SkipNoEpisode         *bool    `json:"skipNoEpisode,omitempty"`
	DefaultDownloaderID   string   `json:"defaultDownloaderId"`
	DefaultSavePath       string   `json:"defaultSavePath"`
	UseProxy              bool     `json:"useProxy"`
	DefaultQuickIncludes  []string `json:"defaultQuickIncludes"`
	DefaultCustomInclude  string   `json:"defaultCustomInclude"`
	DefaultCustomExclude  string   `json:"defaultCustomExclude"`
}

// EffectiveSkipNoEpisode returns whether unnumbered/batch releases should be skipped by default (true when unset).
func EffectiveSkipNoEpisode(cfg DefaultSettings) bool {
	if cfg.SkipNoEpisode == nil {
		return true
	}
	return *cfg.SkipNoEpisode
}

// CachedEpOffset caches an auto-resolved season/episode offset on a subscription card.
type CachedEpOffset struct {
	TMDBID int `json:"tmdbId"`
	Season int `json:"season"`
	Offset int `json:"offset"`
}

// Subscription represents one Mikan anime chasing card.
type Subscription struct {
	ID                   string          `json:"id"`
	BangumiID            string          `json:"bangumiId"`
	SubgroupID           string          `json:"subgroupId"`
	Name                 string          `json:"name"`
	RawName              string          `json:"rawName"`
	SubgroupName         string          `json:"subgroupName"`
	RSSURL               string          `json:"rssUrl"`
	BangumiURL           string          `json:"bangumiUrl"`
	TMDBID               int             `json:"tmdbId"`
	Year                 string          `json:"year"`
	Season               int             `json:"season"`
	PosterURL            string          `json:"posterUrl"`
	BackdropURL          string          `json:"backdropUrl"`
	Overview             string          `json:"overview"`
	AirWeekday           int             `json:"airWeekday"` // 0=Sun..6=Sat, -1=unknown
	StartEpisode         int             `json:"startEpisode"`
	TotalEpisodes        int             `json:"totalEpisodes"`
	ManualTotalEpisodes  bool            `json:"manualTotalEpisodes"`
	ManualTotalOverride  *bool           `json:"manualTotalOverride,omitempty"`
	TMDBEpCheckCount     int             `json:"tmdbEpCheckCount"`
	NextTMDBEpCheckTS    int64           `json:"nextTmdbEpCheckTs"`
	AutoComplete          bool            `json:"autoComplete"`
	DisableOffset         bool            `json:"disableOffset"`
	SkipNoEpisode         bool            `json:"skipNoEpisode"`
	SkipNoEpisodeOverride *bool           `json:"skipNoEpisodeOverride,omitempty"`
	OffsetValue           int             `json:"offsetValue"`
	CachedEpOffset       *CachedEpOffset `json:"cachedEpOffset,omitempty"`
	Hidden               bool            `json:"hidden"`
	Enabled              bool            `json:"enabled"`
	EnabledOverride      *bool           `json:"enabledOverride,omitempty"`
	IntervalMinutes      int             `json:"intervalMinutes"`
	QuickIncludes        []string        `json:"quickIncludes"`
	CustomInclude        string          `json:"customInclude"`
	CustomExclude        string          `json:"customExclude"`
	SavePath             string          `json:"savePath"`
	Category             string          `json:"category"`
	Tags                 string          `json:"tags"`
	DownloaderID         string          `json:"downloaderId"`
	DownloadedEnclosures []string        `json:"downloadedEnclosures"`
	DownloadedEpisodes   []string        `json:"downloadedEpisodes"`
	EpisodeVersions      map[string]int  `json:"episodeVersions"`
	FailedEnclosures     map[string]int  `json:"failedEnclosures"`
	DownloadCount        int             `json:"downloadCount"`
	LastCheckAt          string          `json:"lastCheckAt"`
	LastError            string          `json:"lastError"`
	CreatedAt            string          `json:"createdAt"`
	UpdatedAt            string          `json:"updatedAt"`
}

// TMDBSeasonSummary describes one TMDB season for multi-season episode inspection.
type TMDBSeasonSummary struct {
	SeasonNumber int    `json:"seasonNumber"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episodeCount"`
	AirDate      string `json:"airDate,omitempty"`
}

// TMDBEpisodesResponse returns multi-season TMDB episodes for a Mikan subscription.
type TMDBEpisodesResponse struct {
	TMDBID             int                   `json:"tmdbId"`
	ShowName           string                `json:"showName"`
	ViewedSeason       int                   `json:"viewedSeason"`
	CurrentSeason      int                   `json:"currentSeason"`
	FallbackFromSeason int                   `json:"fallbackFromSeason,omitempty"`
	Seasons            []TMDBSeasonSummary   `json:"seasons"`
	Episodes           []TMDBEpisodeTableRow `json:"episodes"`
}

// TMDBEpisodeTableRow represents one episode row inside the TMDB episode table.
type TMDBEpisodeTableRow struct {
	EpisodeNumber int    `json:"episodeNumber"`
	Name          string `json:"name"`
	AirDate       string `json:"airDate,omitempty"`
}

// UserscriptPayload is posted by the Nastool Remake Tampermonkey script.
type UserscriptPayload struct {
	RSSURL       string `json:"rssUrl"`
	BangumiID    string `json:"bangumiId"`
	SubgroupID   string `json:"subgroupId"`
	Name         string `json:"name"`
	SubgroupName string `json:"subgroupName"`
	PosterURL    string `json:"posterUrl"`
	BangumiURL   string `json:"bangumiUrl"`
}

// RSSPreviewItem summarizes a parsed Mikan RSS torrent for live preview & single download.
type RSSPreviewItem struct {
	Title          string `json:"title"`
	Enclosure      string `json:"enclosure"`
	Link           string `json:"link"`
	PubDate        string `json:"pubDate"`
	SizeBytes      int64  `json:"sizeBytes"`
	RawEpisodeKey  string `json:"rawEpisodeKey"`
	EpisodeKey     string `json:"episodeKey"`
	Season         int    `json:"season"`
	Episode        int    `json:"episode"`
	Revision        int    `json:"revision"`
	IsRecap         bool   `json:"isRecap"`
	IsBatch         bool   `json:"isBatch"`
	FilterMatch     bool   `json:"filterMatch"`
	FilterReason    string `json:"filterReason"`
	Downloaded      bool   `json:"downloaded"`
	ExactDownloaded bool   `json:"exactDownloaded"`
	EpisodeSkipped  bool   `json:"episodeSkipped"`
	FailedCount     int    `json:"failedCount"`
}

// EpisodeStatus shows three-way completion for one episode (TMDB vs Downloaded vs Emby/Jellyfin).
type EpisodeStatus struct {
	EpisodeNumber int    `json:"episodeNumber"`
	Key           string `json:"key"`
	Name          string `json:"name"`
	AirDate       string `json:"airDate,omitempty"`
	Aired         bool   `json:"aired"`
	Downloaded    bool   `json:"downloaded"`
	InLibrary     bool   `json:"inLibrary"`
	Missing       bool   `json:"missing"` // aired & neither downloaded nor in library
}

// MissingReport aggregates three-way missing episode status for a subscription.
type MissingReport struct {
	SubID                  string          `json:"subId"`
	TMDBID                 int             `json:"tmdbId"`
	Season                 int             `json:"season"`
	SubscribedSeason       int             `json:"subscribedSeason,omitempty"`
	FallbackFromSeason     int             `json:"fallbackFromSeason,omitempty"`
	TotalEpisodes          int             `json:"totalEpisodes"`
	AiredEpisodes          int             `json:"airedEpisodes"`
	DownloadedCount        int             `json:"downloadedCount"`
	LibraryCount           int             `json:"libraryCount"`
	MissingEpisodes        []int           `json:"missingEpisodes"`        // aired & not downloaded & not in library
	LibraryMissingEpisodes []int           `json:"libraryMissingEpisodes"` // aired & not in library (even if downloaded)
	MediaOnline            bool            `json:"mediaOnline"`
	LibraryPlayURL         string          `json:"libraryPlayUrl,omitempty"`
	Warning                string          `json:"warning,omitempty"`
	Episodes               []EpisodeStatus `json:"episodes"`
}

// HistoryItem stores an archived completed Mikan subscription.
type HistoryItem struct {
	ID              string   `json:"id"`
	SubID           string   `json:"subId"`
	BangumiID       string   `json:"bangumiId"`
	SubgroupID      string   `json:"subgroupId"`
	Name            string   `json:"name"`
	Year            string   `json:"year"`
	Season          int      `json:"season"`
	TMDBID          int      `json:"tmdbId"`
	SubgroupName    string   `json:"subgroupName"`
	RSSURL          string   `json:"rssUrl"`
	BangumiURL      string   `json:"bangumiUrl"`
	PosterURL       string   `json:"posterUrl"`
	Overview        string   `json:"overview"`
	TotalEpisodes   int      `json:"totalEpisodes"`
	DownloadedCount int      `json:"downloadedCount"`
	QuickIncludes   []string `json:"quickIncludes"`
	CustomInclude   string   `json:"customInclude"`
	CustomExclude   string   `json:"customExclude"`
	FinishedAt      string   `json:"finishedAt"`
}
