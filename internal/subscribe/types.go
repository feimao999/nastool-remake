package subscribe

import "github.com/feimao999/nastool-remake/internal/recognizer"

// QuickPreset defines a built-in movie/TV quality/subtitle quick filter preset.
type QuickPreset struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Pattern string `json:"pattern"`
}

// DefaultMediaQuickPresets aligns with Mikan subtitle/resolution presets plus common movie/TV release tags.
var DefaultMediaQuickPresets = []QuickPreset{
	{Key: "chs_jpn", Label: "简日双语", Pattern: `简日|简中双语|JPSC|CHS[&_+\-\s]?JPN|JPN[&_+\-\s]?CHS`},
	{Key: "chs", Label: "简体/简中", Pattern: `简体|简中|简日|\bCHS\b|\bGB\b|\bJPSC\b|中字|中文字幕|中英`},
	{Key: "chs_cht", Label: "简繁双语", Pattern: `简繁|双语字幕|CHS[&_+\-\s]?CHT|CHT[&_+\-\s]?CHS`},
	{Key: "chs_cht_jpn", Label: "简日繁/三语", Pattern: `简日繁|简繁日|繁简日|繁日简|三语|CHS[&_+\-\s]*CHT[&_+\-\s]*JPN|JPSC[&_+\-\s]*JPTC`},
	{Key: "cht", Label: "繁体/繁日", Pattern: `繁体|繁中|繁日|\bCHT\b|\bBIG5\b|\bJPTC\b`},
	{Key: "soft_sub", Label: "内封", Pattern: `内封|软字幕`},
	{Key: "hard_sub", Label: "内嵌", Pattern: `内嵌|硬字幕`},
	{Key: "1080p", Label: "1080P", Pattern: `1080[pi]|1920[x×]1080|\bFHD\b`},
	{Key: "2160p", Label: "4K/2160P", Pattern: `2160p|\b4K\b|3840[x×]2160|\bUHD\b`},
	{Key: "webdl", Label: "WEB-DL", Pattern: `WEB[\s._\-]?DL|WEBRip`},
	{Key: "bluray", Label: "BluRay / 原盘", Pattern: `Blu[\s._\-]?Ray|BDRip|BDMV|REMUX`},
}

// DefaultSettings configures global defaults for Movie/TV subscriptions.
type DefaultSettings struct {
	DefaultEnableDownload bool     `json:"defaultEnableDownload"`
	GlobalIntervalEnable  bool     `json:"globalIntervalEnable"`
	IntervalMinutes       int      `json:"intervalMinutes"`
	AutoComplete          bool     `json:"autoComplete"`
	DefaultDownloaderID   string   `json:"defaultDownloaderId"`
	DefaultSavePath       string   `json:"defaultSavePath"`
	DefaultQuickIncludes  []string `json:"defaultQuickIncludes"`
	DefaultSubgroup       string   `json:"defaultSubgroup"`
	RecentSubgroups       []string `json:"recentSubgroups"`
	DefaultIncludeRule    string   `json:"defaultIncludeRule"`
	DefaultExcludeRule    string   `json:"defaultExcludeRule"`
}

// MediaSubscription represents a Movie or TV series subscription.
type MediaSubscription struct {
	ID                   int64    `json:"id"`
	MediaType            string   `json:"mediaType"` // "movie" | "tv"
	Name                 string   `json:"name"`
	Year                 string   `json:"year"`
	TMDBID               int      `json:"tmdbId"`
	Season               int      `json:"season"`
	PosterURL            string   `json:"posterUrl"`
	Overview             string   `json:"overview"`
	Keyword              string   `json:"keyword"`
	Subgroup             string   `json:"subgroup"`
	QuickIncludes        []string `json:"quickIncludes"`
	IncludeRule          string   `json:"includeRule"`
	ExcludeRule          string   `json:"excludeRule"`
	MinSizeMB            int64    `json:"minSizeMb"`
	MaxSizeMB            int64    `json:"maxSizeMb"`
	StartEpisode         int      `json:"startEpisode"`
	TotalEpisodes        int      `json:"totalEpisodes"`
	ManualTotalEpisodes  bool     `json:"manualTotalEpisodes"`
	ManualTotalOverride  *bool    `json:"manualTotalOverride,omitempty"`
	TMDBEpCheckCount     int      `json:"tmdbEpCheckCount"`
	NextTMDBEpCheckTS    int64    `json:"nextTmdbEpCheckTs"`
	LackEpisodes         []int    `json:"lackEpisodes"`
	DownloadedEpisodes   []int    `json:"downloadedEpisodes"`
	DownloadedEnclosures []string `json:"downloadedEnclosures"`
	SavePath             string   `json:"savePath"`
	Category             string   `json:"category"`
	Tags                 string   `json:"tags"`
	DownloaderID         string   `json:"downloaderId"`
	OverEdition          bool     `json:"overEdition"`
	IntervalMinutes      int      `json:"intervalMinutes"`
	Enabled              bool     `json:"enabled"`
	EnabledOverride      *bool    `json:"enabledOverride,omitempty"`
	Hidden               bool     `json:"hidden"`
	AutoComplete         bool     `json:"autoComplete"`
	AutoCompleteOverride *bool    `json:"autoCompleteOverride,omitempty"`
	State                string   `json:"state"` // "active" | "paused" | "completed"
	Note                 string   `json:"note"`
	LastCheckAt          string   `json:"lastCheckAt"`
	CreatedAt            string   `json:"createdAt"`
	UpdatedAt            string   `json:"updatedAt"`
	// Runtime library enrichment (not persisted)
	MediaOnline     bool   `json:"mediaOnline"`
	InLibrary       bool   `json:"inLibrary"`
	LibraryPlayURL  string `json:"libraryPlayUrl,omitempty"`
	LibraryEpisodes []int  `json:"libraryEpisodes,omitempty"`
	Archived        bool   `json:"archived,omitempty"`
}

// CompletedHistoryItem records an archived completed movie/TV subscription.
type CompletedHistoryItem struct {
	ID              int64    `json:"id"`
	SubID           int64    `json:"subId"`
	MediaType       string   `json:"mediaType"`
	Name            string   `json:"name"`
	Year            string   `json:"year"`
	TMDBID          int      `json:"tmdbId"`
	Season          int      `json:"season"`
	PosterURL       string   `json:"posterUrl"`
	Overview        string   `json:"overview"`
	TotalEpisodes   int      `json:"totalEpisodes"`
	DownloadedCount int      `json:"downloadedCount"`
	QuickIncludes   []string `json:"quickIncludes"`
	IncludeRule     string   `json:"includeRule"`
	ExcludeRule     string   `json:"excludeRule"`
	FinishedAt      string   `json:"finishedAt"`
}

// IndexerPreviewItem represents one builtin indexer search hit evaluated against subscription rules.
type IndexerPreviewItem struct {
	Title        string `json:"title"`
	Enclosure    string `json:"enclosure"`
	Link         string `json:"link,omitempty"`
	SiteName     string `json:"siteName,omitempty"`
	SizeBytes    int64  `json:"sizeBytes"`
	PubDate      string `json:"pubDate,omitempty"`
	Season       int    `json:"season,omitempty"`
	Episodes     []int  `json:"episodes,omitempty"`
	EpisodeLabel string `json:"episodeLabel,omitempty"`
	MatchedShow  bool   `json:"matchedShow"`
	FilterMatch  bool   `json:"filterMatch"`
	FilterReason string `json:"filterReason,omitempty"`
	Downloaded   bool   `json:"downloaded"`
	Status       string `json:"status"` // "will_download" | "downloaded" | "skipped" | "filtered"
}

// IndexerPreviewResponse returns live builtin indexer preview items for a media subscription.
type IndexerPreviewResponse struct {
	Items     []IndexerPreviewItem `json:"items"`
	Warning   string               `json:"warning,omitempty"`
	FromCache bool                 `json:"fromCache"`
	CachedAt  string               `json:"cachedAt,omitempty"`
}

// SearchCandidate is returned inside the "添加订阅" modal when matching TMDB entries.
type SearchCandidate struct {
	ID             int    `json:"id"`
	MediaType      string `json:"mediaType"` // "movie" | "tv"
	Title          string `json:"title"`
	OriginalTitle  string `json:"originalTitle"`
	Year           string `json:"year"`
	Overview       string `json:"overview"`
	PosterURL      string `json:"posterUrl,omitempty"`
	InLibrary      bool   `json:"inLibrary"`
	Subscribed     bool   `json:"subscribed"`
	LibraryPlayURL string `json:"libraryPlayUrl,omitempty"`
}

// MissingEpisodeItem describes per-episode TMDB/Downloaded/Emby status for a TV subscription.
type MissingEpisodeItem struct {
	EpisodeNumber int    `json:"episodeNumber"`
	Name          string `json:"name"`
	AirDate       string `json:"airDate,omitempty"`
	Aired         bool   `json:"aired"`
	Downloaded    bool   `json:"downloaded"`
	InLibrary     bool   `json:"inLibrary"`
	Missing       bool   `json:"missing"`
}

// MissingReport summarizes missing episodes for a TV subscription.
type MissingReport struct {
	SubID                  int64                      `json:"subId"`
	TMDBID                 int                        `json:"tmdbId"`
	Season                 int                        `json:"season"`
	SubscribedSeason       int                        `json:"subscribedSeason"`
	FallbackFromSeason     int                        `json:"fallbackFromSeason,omitempty"`
	TotalEpisodes          int                        `json:"totalEpisodes"`
	AiredEpisodes          int                        `json:"airedEpisodes"`
	DownloadedCount        int                        `json:"downloadedCount"`
	LibraryCount           int                        `json:"libraryCount"`
	MissingEpisodes        []int                      `json:"missingEpisodes"`
	LibraryMissingEpisodes []int                      `json:"libraryMissingEpisodes"`
	MediaOnline            bool                       `json:"mediaOnline"`
	Warning                string                     `json:"warning,omitempty"`
	Seasons                []recognizer.SeasonSummary `json:"seasons,omitempty"`
	Episodes               []MissingEpisodeItem       `json:"episodes"`
}

// RSSPendingNotifyItem represents one newly discovered RSS entry queued for update digest notification.
type RSSPendingNotifyItem struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Link      string `json:"link,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

// RSSTask represents a generic/custom RSS subscription polling task.
type RSSTask struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	RSSURL             string `json:"rssUrl"`
	Format             string `json:"format"` // "xml" | "json"
	Mode               string `json:"mode"`   // "N" (notify only) | "R" (match active subscriptions) | "D" (direct download)
	RecognizeEnabled   bool   `json:"recognizeEnabled"`
	IncludeRule        string `json:"includeRule"`
	ExcludeRule        string `json:"excludeRule"`
	MinSizeMB          int64  `json:"minSizeMb"`
	MaxSizeMB          int64  `json:"maxSizeMb"`
	IntervalMinutes    int    `json:"intervalMinutes"`
	SavePath           string `json:"savePath"`
	Category           string `json:"category"`
	Tags               string `json:"tags"`
	DownloaderID       string `json:"downloaderId"`
	UseProxy           bool   `json:"useProxy"`
	Enabled            bool   `json:"enabled"`
	NotifyEnabled      bool   `json:"notifyEnabled"`
	NotifyIntervalDays int    `json:"notifyIntervalDays"` // 0 = immediate on each poll, >=1 = digest every N days
	LastNotifyAt       string `json:"lastNotifyAt,omitempty"`
	PendingNotifyCount int    `json:"pendingNotifyCount,omitempty"`
	LastRunAt          string `json:"lastRunAt"`
	LastStatus         string `json:"lastStatus"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`

	// Internal persisted notification tracking state (not exposed in JSON)
	seenKeys      []string               `json:"-"`
	pendingNotify []RSSPendingNotifyItem `json:"-"`
}

// RSSPreviewItem summarizes one RSS item checked against rules and library status.
type RSSPreviewItem struct {
	Title        string `json:"title"`
	Enclosure    string `json:"enclosure"`
	Link         string `json:"link"`
	PubDate      string `json:"pubDate,omitempty"`
	SizeBytes    int64  `json:"sizeBytes"`
	MediaType    string `json:"mediaType,omitempty"`
	TMDBID       int    `json:"tmdbId,omitempty"`
	MatchedTitle string `json:"matchedTitle,omitempty"`
	Season       int    `json:"season,omitempty"`
	Episode      int    `json:"episode,omitempty"`
	FilterMatch  bool   `json:"filterMatch"`
	FilterReason string `json:"filterReason"`
	Processed    bool   `json:"processed"`
	InLibrary    bool   `json:"inLibrary"`
}

// RSSHistoryItem records a torrent pushed by a custom RSS task.
type RSSHistoryItem struct {
	ID        int64  `json:"id"`
	TaskID    int64  `json:"taskId"`
	TaskName  string `json:"taskName"`
	Title     string `json:"title"`
	Enclosure string `json:"enclosure"`
	MediaType string `json:"mediaType"`
	TMDBID    int    `json:"tmdbId"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	SizeBytes int64  `json:"sizeBytes"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

// CalendarEvent represents one movie release or TV/Mikan episode air-date entry on 订阅日历.
type CalendarEvent struct {
	ID            string  `json:"id"`
	Source        string  `json:"source"`    // "movie" | "tv" | "mikan" | "both"
	MediaType     string  `json:"mediaType"` // "movie" | "tv"
	Title         string  `json:"title"`
	SubName       string  `json:"subName"`
	EpisodeTitle  string  `json:"episodeTitle,omitempty"`
	Date          string  `json:"date"` // YYYY-MM-DD
	Year          string  `json:"year,omitempty"`
	Season        int     `json:"season,omitempty"`
	EpisodeNumber int     `json:"episodeNumber,omitempty"`
	PosterURL     string  `json:"posterUrl,omitempty"`
	Rating        float64 `json:"rating,omitempty"`
	TMDBID        int     `json:"tmdbId,omitempty"`
	SubID         int64   `json:"subId,omitempty"`
	MikanSubID    string  `json:"mikanSubId,omitempty"`
	Downloaded    bool    `json:"downloaded"`
	InLibrary     bool    `json:"inLibrary"`
}

// CalendarMikanItem represents a Mikan subscription entry (used for weekday view & fallback when TMDB is unbound).
type CalendarMikanItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PosterURL  string `json:"posterUrl,omitempty"`
	Season     int    `json:"season"`
	TMDBID     int    `json:"tmdbId"`
	AirWeekday int    `json:"airWeekday"`
	Downloaded int    `json:"downloaded"`
	Total      int    `json:"total"`
}

// CalendarResponse holds unified subscription calendar events across movies, TV series, and Mikan.
type CalendarResponse struct {
	Events      []CalendarEvent     `json:"events"`
	MikanWeekly []CalendarMikanItem `json:"mikanWeekly"`
	Warning     string              `json:"warning,omitempty"`
}
