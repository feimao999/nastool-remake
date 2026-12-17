package recognizer

import (
	"fmt"
	"strings"
)

// MediaType categorizes recognized media.
type MediaType string

const (
	MediaTypeMovie MediaType = "movie"
	MediaTypeTV    MediaType = "tv"
	MediaTypeAnime MediaType = "anime"
)

// WordType matches legacy WordsHelper types.
type WordType int

const (
	WordIgnore        WordType = 1
	WordReplace       WordType = 2
	WordReplaceOffset WordType = 3
	WordOffsetOnly    WordType = 4
)

// CustomWord defines a user-configured filename pre-processing rule.
type CustomWord struct {
	ID          int64    `json:"id"`
	WordType    WordType `json:"wordType"`
	Pattern     string   `json:"pattern"`
	Replacement string   `json:"replacement"`
	FrontRe     string   `json:"frontRe"`
	BackRe      string   `json:"backRe"`
	OffsetExpr  string   `json:"offsetExpr"`
	IsRegex     bool     `json:"isRegex"`
	Enabled     bool     `json:"enabled"`
	Note        string   `json:"note"`
	CreatedAt   string   `json:"createdAt"`
}

// AppliedWords records which custom rules matched during filename normalization.
type AppliedWords struct {
	Ignored  []string `json:"ignored,omitempty"`
	Replaced []string `json:"replaced,omitempty"`
	Offset   []string `json:"offset,omitempty"`
}

// ParsedMeta contains tokens extracted locally from a file path or release title.
type ParsedMeta struct {
	RawName       string       `json:"rawName"`
	RevName       string       `json:"revName"`
	Title         string       `json:"title"`
	EnTitle       string       `json:"enTitle,omitempty"`
	OriginalTitle string       `json:"originalTitle,omitempty"`
	Year          string       `json:"year,omitempty"`
	Type          MediaType    `json:"type"`
	IsAnime       bool         `json:"isAnime"`
	IsSpecial     bool         `json:"isSpecial"`
	Season        *int         `json:"season"`
	Episodes      []int        `json:"episodes,omitempty"`
	Part          string       `json:"part,omitempty"`
	Revision      string       `json:"revision,omitempty"`
	Resolution    string       `json:"resolution,omitempty"`
	Source        string       `json:"source,omitempty"`
	VideoCodec    string       `json:"videoCodec,omitempty"`
	AudioCodec    string       `json:"audioCodec,omitempty"`
	Effect        string       `json:"effect,omitempty"`
	ReleaseGroup  string       `json:"releaseGroup,omitempty"`
	SearchQueries []string     `json:"searchQueries,omitempty"`
	AppliedWords  AppliedWords `json:"appliedWords"`
}

// HasSeason reports whether an explicit season number was identified (including 0 for Specials).
func (p ParsedMeta) HasSeason() bool {
	return p.Season != nil
}

// SeasonNumber returns the parsed season number or 1 when episodic TV has no explicit season.
func (p ParsedMeta) SeasonNumber() int {
	if p.Season != nil {
		return *p.Season
	}
	return 1
}

// EpisodeRangeString formats extracted episode numbers (e.g. "1", "01-03").
func (p ParsedMeta) EpisodeRangeString() string {
	if len(p.Episodes) == 0 {
		return ""
	}
	if len(p.Episodes) == 1 {
		return fmt.Sprintf("%d", p.Episodes[0])
	}
	return fmt.Sprintf("%d-%d", p.Episodes[0], p.Episodes[len(p.Episodes)-1])
}

// TMDBCandidate is a compact search result passed to candidate matching and AI selection.
type TMDBCandidate struct {
	ID               int       `json:"id"`
	Type             MediaType `json:"type"`
	Title            string    `json:"title"`
	OriginalTitle    string    `json:"originalTitle"`
	Year             string    `json:"year"`
	Overview         string    `json:"overview,omitempty"`
	Popularity       float64   `json:"popularity,omitempty"`
	GenreIDs         []int     `json:"genreIds,omitempty"`
	OriginalLanguage string    `json:"originalLanguage,omitempty"`
	OriginCountry    []string  `json:"originCountry,omitempty"`
}

// TMDBInfo holds enriched metadata fetched from TMDB.
type TMDBInfo struct {
	ID                  int       `json:"id"`
	Type                MediaType `json:"type"`
	Title               string    `json:"title"`
	OriginalTitle       string    `json:"originalTitle"`
	EnTitle             string    `json:"enTitle"`
	Year                string    `json:"year"`
	ReleaseDate         string    `json:"releaseDate"`
	Overview            string    `json:"overview"`
	PosterPath          string    `json:"posterPath"`
	BackdropPath        string    `json:"backdropPath"`
	VoteAverage         float64   `json:"voteAverage"`
	GenreIDs            []int     `json:"genreIds"`
	Genres              []string  `json:"genres"`
	OriginalLanguage    string    `json:"originalLanguage"`
	OriginCountry       []string  `json:"originCountry"`
	ProductionCountries []string  `json:"productionCountries"`
	Status              string    `json:"status"`
	IMDBID              string          `json:"imdbId,omitempty"`
	TVDBID              int             `json:"tvdbId,omitempty"`
	Seasons             []SeasonSummary `json:"seasons,omitempty"`
	SeasonNumber        int             `json:"seasonNumber"`
	SeasonName          string    `json:"seasonName,omitempty"`
	SeasonOverview      string    `json:"seasonOverview,omitempty"`
	SeasonAirDate       string    `json:"seasonAirDate,omitempty"`
	SeasonPosterPath    string    `json:"seasonPosterPath,omitempty"`
	EpisodeTitle        string    `json:"episodeTitle,omitempty"`
	EpisodeOverview     string    `json:"episodeOverview,omitempty"`
	EpisodeAirDate      string    `json:"episodeAirDate,omitempty"`
	EpisodeRating       float64   `json:"episodeRating,omitempty"`
	EpisodeStillPath    string    `json:"episodeStillPath,omitempty"`
}

// SeasonSummary describes top-level TMDB season metadata returned on TV detail calls.
type SeasonSummary struct {
	SeasonNumber int    `json:"seasonNumber"`
	EpisodeCount int    `json:"episodeCount"`
	AirDate      string `json:"airDate,omitempty"`
	Name         string `json:"name,omitempty"`
}

// SeasonEpisodeInfo describes a single TMDB episode inside a season.
type SeasonEpisodeInfo struct {
	EpisodeNumber int     `json:"episodeNumber"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview,omitempty"`
	AirDate       string  `json:"airDate,omitempty"`
	StillPath     string  `json:"stillPath,omitempty"`
	VoteAverage   float64 `json:"voteAverage,omitempty"`
}

// SeasonDetail summarizes a TMDB TV season and its episodes.
type SeasonDetail struct {
	TMDBID        int                 `json:"tmdbId"`
	SeasonNumber  int                 `json:"seasonNumber"`
	Name          string              `json:"name"`
	Overview      string              `json:"overview,omitempty"`
	AirDate       string              `json:"airDate,omitempty"`
	PosterPath    string              `json:"posterPath,omitempty"`
	TotalEpisodes int                 `json:"totalEpisodes"`
	Episodes      []SeasonEpisodeInfo `json:"episodes"`
}

// IsAnimation returns true if TMDB genre 16 (Animation) is present.
func (t TMDBInfo) IsAnimation() bool {
	for _, g := range t.GenreIDs {
		if g == 16 {
			return true
		}
	}
	return false
}

// EffectiveMediaType maps TMDB metadata + parsed hints into movie / tv / anime.
func (t TMDBInfo) EffectiveMediaType(parsed ParsedMeta) MediaType {
	if t.Type == MediaTypeMovie {
		return MediaTypeMovie
	}
	if t.IsAnimation() || parsed.IsAnime || parsed.Type == MediaTypeAnime {
		return MediaTypeAnime
	}
	return MediaTypeTV
}

// AIConfig configures AI-assisted recognition, smart season/episode offset, and folder summary generation.
type AIConfig struct {
	Enabled            bool   `json:"enabled"`
	Priority           bool   `json:"priority"`
	Provider           string `json:"provider"` // openai | claude | gemini | local
	BaseURL            string `json:"baseUrl"`
	APIKey             string `json:"apiKey,omitempty"`
	Model              string `json:"model"`
	WebSearch          bool   `json:"webSearch"`
	TavilyEnabled      bool   `json:"tavilyEnabled"`
	TavilyAPIKey       string `json:"tavilyApiKey,omitempty"`
	SmartEpisodeOffset  bool   `json:"smartEpisodeOffset"`
	SmartCollectionPlan bool   `json:"smartCollectionPlan"`
	CompactLog          bool   `json:"compactLog"`
}

// AIConfigView is safe for returning to the UI without exposing secrets.
type AIConfigView struct {
	Enabled             bool   `json:"enabled"`
	Priority            bool   `json:"priority"`
	Provider            string `json:"provider"`
	BaseURL             string `json:"baseUrl"`
	HasAPIKey           bool   `json:"hasApiKey"`
	Model               string `json:"model"`
	WebSearch           bool   `json:"webSearch"`
	TavilyEnabled       bool   `json:"tavilyEnabled"`
	HasTavilyKey        bool   `json:"hasTavilyKey"`
	SmartEpisodeOffset  bool   `json:"smartEpisodeOffset"`
	SmartCollectionPlan bool   `json:"smartCollectionPlan"`
	CompactLog          bool   `json:"compactLog"`
}

// CategoryRule defines ordered secondary directory classification rules.
// Supported attributes: genre_ids, original_language, origin_country, status, release_year.
type CategoryRule struct {
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// CategoryConfig holds secondary category rules for movies, TV shows, and anime.
type CategoryConfig struct {
	Enabled bool           `json:"enabled"`
	Movie   []CategoryRule `json:"movie"`
	TV      []CategoryRule `json:"tv"`
	Anime   []CategoryRule `json:"anime"`
}

// RecognizeResult combines local parsed tokens, TMDB match, and secondary category.
type RecognizeResult struct {
	Matched    bool       `json:"matched"`
	Method     string     `json:"method"` // tmdb | ai+tmdb | rule-only | unmatched
	MediaType  MediaType  `json:"mediaType"`
	Category   string     `json:"category"`
	Parsed     ParsedMeta `json:"parsed"`
	TMDB       *TMDBInfo  `json:"tmdb,omitempty"`
	Warnings   []string   `json:"warnings,omitempty"`
	Confidence float64    `json:"confidence"`
}

func cleanFileStem(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"<", " ",
		">", " ",
		":", " ",
		"\"", " ",
		"/", " ",
		"\\", " ",
		"|", " ",
		"?", " ",
		"*", " ",
	)
	s = replacer.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
