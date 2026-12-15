package subscribe

// MediaSubscription represents a Movie or TV series subscription.
type MediaSubscription struct {
	ID                 int64  `json:"id"`
	MediaType          string `json:"mediaType"` // "movie" | "tv"
	Name               string `json:"name"`
	Year               string `json:"year"`
	TMDBID             int    `json:"tmdbId"`
	Season             int    `json:"season"`
	PosterURL          string `json:"posterUrl"`
	Overview           string `json:"overview"`
	Keyword            string `json:"keyword"`
	IncludeRule        string `json:"includeRule"`
	ExcludeRule        string `json:"excludeRule"`
	MinSizeMB          int64  `json:"minSizeMb"`
	MaxSizeMB          int64  `json:"maxSizeMb"`
	TotalEpisodes      int    `json:"totalEpisodes"`
	LackEpisodes       []int  `json:"lackEpisodes"`
	DownloadedEpisodes []int  `json:"downloadedEpisodes"`
	SavePath           string `json:"savePath"`
	Category           string `json:"category"`
	Tags               string `json:"tags"`
	DownloaderID       string `json:"downloaderId"`
	OverEdition        bool   `json:"overEdition"`
	IntervalMinutes    int    `json:"intervalMinutes"`
	State              string `json:"state"` // "active" | "paused" | "completed"
	Note               string `json:"note"`
	LastCheckAt        string `json:"lastCheckAt"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
	// Runtime library enrichment (not persisted)
	MediaOnline     bool   `json:"mediaOnline"`
	InLibrary       bool   `json:"inLibrary"`
	LibraryPlayURL  string `json:"libraryPlayUrl,omitempty"`
	LibraryEpisodes []int  `json:"libraryEpisodes,omitempty"`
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
	SubID                  int64                `json:"subId"`
	TMDBID                 int                  `json:"tmdbId"`
	Season                 int                  `json:"season"`
	TotalEpisodes          int                  `json:"totalEpisodes"`
	AiredEpisodes          int                  `json:"airedEpisodes"`
	DownloadedCount        int                  `json:"downloadedCount"`
	LibraryCount           int                  `json:"libraryCount"`
	MissingEpisodes        []int                `json:"missingEpisodes"`
	LibraryMissingEpisodes []int                `json:"libraryMissingEpisodes"`
	MediaOnline            bool                 `json:"mediaOnline"`
	Warning                string               `json:"warning,omitempty"`
	Episodes               []MissingEpisodeItem `json:"episodes"`
}

// RSSTask represents a generic/custom RSS subscription polling task.
type RSSTask struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	RSSURL           string `json:"rssUrl"`
	Format           string `json:"format"` // "xml" | "json"
	Mode             string `json:"mode"`   // "D" (direct download) | "R" (match active subscriptions only)
	RecognizeEnabled bool   `json:"recognizeEnabled"`
	IncludeRule      string `json:"includeRule"`
	ExcludeRule      string `json:"excludeRule"`
	MinSizeMB        int64  `json:"minSizeMb"`
	MaxSizeMB        int64  `json:"maxSizeMb"`
	IntervalMinutes  int    `json:"intervalMinutes"`
	SavePath         string `json:"savePath"`
	Category         string `json:"category"`
	Tags             string `json:"tags"`
	DownloaderID     string `json:"downloaderId"`
	UseProxy         bool   `json:"useProxy"`
	Enabled          bool   `json:"enabled"`
	LastRunAt        string `json:"lastRunAt"`
	LastStatus       string `json:"lastStatus"`
	CreatedAt        string `json:"createdAt"`
	UpdatedAt        string `json:"updatedAt"`
}

// RSSPreviewItem summarizes one RSS item checked against rules and library status.
type RSSPreviewItem struct {
	Title        string `json:"title"`
	Enclosure    string `json:"enclosure"`
	Link         string `json:"link"`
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
