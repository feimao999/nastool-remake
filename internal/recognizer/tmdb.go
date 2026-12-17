package recognizer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultTMDBBaseURL   = "https://api.themoviedb.org/3"
	tmdbDetailCacheTTL   = 6 * time.Hour
	maxTMDBCachedDetails = 512
)

type cachedTMDBDetail struct {
	info TMDBInfo
	at   time.Time
}

type cachedSeasonDetail struct {
	detail SeasonDetail
	at     time.Time
}

// TMDBClient queries TMDB v3 endpoints with a 6-hour in-memory detail cache and proxy support.
type TMDBClient struct {
	baseURL     string
	mu          sync.RWMutex
	cache       map[string]cachedTMDBDetail
	seasonCache map[string]cachedSeasonDetail
}

// NewTMDBClient creates a TMDB REST client.
func NewTMDBClient() *TMDBClient {
	return &TMDBClient{
		baseURL:     defaultTMDBBaseURL,
		cache:       make(map[string]cachedTMDBDetail),
		seasonCache: make(map[string]cachedSeasonDetail),
	}
}

// ClearCache flushes all in-memory TMDB detail and season caches.
func (c *TMDBClient) ClearCache() {
	c.mu.Lock()
	c.cache = make(map[string]cachedTMDBDetail)
	c.seasonCache = make(map[string]cachedSeasonDetail)
	c.mu.Unlock()
}

// ClearSeasonCache evicts cached season details for a specific TMDB TV show.
func (c *TMDBClient) ClearSeasonCache(tvID int) {
	prefixPlain := fmt.Sprintf("%d:", tvID)
	prefixTV := fmt.Sprintf("tv:%d:", tvID)
	c.mu.Lock()
	for k := range c.seasonCache {
		if strings.HasPrefix(k, prefixPlain) || strings.HasPrefix(k, prefixTV) {
			delete(c.seasonCache, k)
		}
	}
	delete(c.cache, fmt.Sprintf("tv:%d", tvID))
	c.mu.Unlock()
}

// TestAPIKey verifies TMDB v3 API key validity via /configuration.
func (c *TMDBClient) TestAPIKey(ctx context.Context, apiKey, proxyURL string) (string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return "", fmt.Errorf("请先填写 TMDB API Key")
	}
	params := url.Values{}
	params.Set("api_key", apiKey)
	var resp struct {
		Images struct {
			SecureBaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	if err := c.getJSON(ctx, proxyURL, "/configuration", params, &resp); err != nil {
		return "", err
	}
	if resp.Images.SecureBaseURL == "" {
		return "TMDB API Key 验证通过", nil
	}
	return fmt.Sprintf("TMDB API Key 有效，接口连通正常（图片源：%s）", resp.Images.SecureBaseURL), nil
}

// SearchMovies searches TMDB movies in zh-CN.
func (c *TMDBClient) SearchMovies(ctx context.Context, apiKey, proxyURL, query, year string) ([]TMDBCandidate, error) {
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	params.Set("query", query)
	if year != "" {
		params.Set("year", year)
	}
	var resp struct {
		Results []struct {
			ID               int     `json:"id"`
			Title            string  `json:"title"`
			OriginalTitle    string  `json:"original_title"`
			ReleaseDate      string  `json:"release_date"`
			Overview         string  `json:"overview"`
			Popularity       float64 `json:"popularity"`
			GenreIDs         []int   `json:"genre_ids"`
			OriginalLanguage string  `json:"original_language"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, proxyURL, "/search/movie", params, &resp); err != nil {
		return nil, err
	}
	out := make([]TMDBCandidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		out = append(out, TMDBCandidate{
			ID:               r.ID,
			Type:             MediaTypeMovie,
			Title:            r.Title,
			OriginalTitle:    r.OriginalTitle,
			Year:             yearPrefix(r.ReleaseDate),
			Overview:         truncateRunes(r.Overview, 160),
			Popularity:       r.Popularity,
			GenreIDs:         r.GenreIDs,
			OriginalLanguage: r.OriginalLanguage,
		})
	}
	return out, nil
}

// SearchTV searches TMDB TV shows in zh-CN.
func (c *TMDBClient) SearchTV(ctx context.Context, apiKey, proxyURL, query, year string) ([]TMDBCandidate, error) {
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	params.Set("query", query)
	if year != "" {
		params.Set("first_air_date_year", year)
	}
	var resp struct {
		Results []struct {
			ID               int      `json:"id"`
			Name             string   `json:"name"`
			OriginalName     string   `json:"original_name"`
			FirstAirDate     string   `json:"first_air_date"`
			Overview         string   `json:"overview"`
			Popularity       float64  `json:"popularity"`
			GenreIDs         []int    `json:"genre_ids"`
			OriginalLanguage string   `json:"original_language"`
			OriginCountry    []string `json:"origin_country"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, proxyURL, "/search/tv", params, &resp); err != nil {
		return nil, err
	}
	out := make([]TMDBCandidate, 0, len(resp.Results))
	for _, r := range resp.Results {
		out = append(out, TMDBCandidate{
			ID:               r.ID,
			Type:             MediaTypeTV,
			Title:            r.Name,
			OriginalTitle:    r.OriginalName,
			Year:             yearPrefix(r.FirstAirDate),
			Overview:         truncateRunes(r.Overview, 160),
			Popularity:       r.Popularity,
			GenreIDs:         r.GenreIDs,
			OriginalLanguage: r.OriginalLanguage,
			OriginCountry:    r.OriginCountry,
		})
	}
	return out, nil
}

// SearchMulti performs a combined movie+TV search on TMDB.
func (c *TMDBClient) SearchMulti(ctx context.Context, apiKey, proxyURL, query string) ([]TMDBCandidate, error) {
	if strings.TrimSpace(apiKey) == "" || strings.TrimSpace(query) == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	params.Set("query", query)
	var resp struct {
		Results []struct {
			ID               int      `json:"id"`
			MediaType        string   `json:"media_type"`
			Title            string   `json:"title"`
			Name             string   `json:"name"`
			OriginalTitle    string   `json:"original_title"`
			OriginalName     string   `json:"original_name"`
			ReleaseDate      string   `json:"release_date"`
			FirstAirDate     string   `json:"first_air_date"`
			Overview         string   `json:"overview"`
			Popularity       float64  `json:"popularity"`
			GenreIDs         []int    `json:"genre_ids"`
			OriginalLanguage string   `json:"original_language"`
			OriginCountry    []string `json:"origin_country"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, proxyURL, "/search/multi", params, &resp); err != nil {
		return nil, err
	}
	var out []TMDBCandidate
	for _, r := range resp.Results {
		if r.MediaType != "movie" && r.MediaType != "tv" {
			continue
		}
		title := r.Title
		orig := r.OriginalTitle
		date := r.ReleaseDate
		mtype := MediaTypeMovie
		if r.MediaType == "tv" {
			mtype = MediaTypeTV
			title = r.Name
			orig = r.OriginalName
			date = r.FirstAirDate
		}
		out = append(out, TMDBCandidate{
			ID:               r.ID,
			Type:             mtype,
			Title:            title,
			OriginalTitle:    orig,
			Year:             yearPrefix(date),
			Overview:         truncateRunes(r.Overview, 160),
			Popularity:       r.Popularity,
			GenreIDs:         r.GenreIDs,
			OriginalLanguage: r.OriginalLanguage,
			OriginCountry:    r.OriginCountry,
		})
	}
	return out, nil
}

// GetDetail fetches full TMDB movie or TV details with a 6-hour cache.
func (c *TMDBClient) GetDetail(ctx context.Context, apiKey, proxyURL string, mtype MediaType, id int) (*TMDBInfo, error) {
	if strings.TrimSpace(apiKey) == "" || id <= 0 {
		return nil, fmt.Errorf("missing TMDB apiKey or id")
	}
	if mtype == MediaTypeAnime {
		mtype = MediaTypeTV
	}
	key := fmt.Sprintf("%s:%d", mtype, id)
	c.mu.RLock()
	if cached, ok := c.cache[key]; ok && time.Since(cached.at) < tmdbDetailCacheTTL {
		copyInfo := cached.info
		c.mu.RUnlock()
		return &copyInfo, nil
	}
	c.mu.RUnlock()

	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	params.Set("append_to_response", "external_ids")

	var info TMDBInfo
	if mtype == MediaTypeMovie {
		var r struct {
			ID                  int     `json:"id"`
			Title               string  `json:"title"`
			OriginalTitle       string  `json:"original_title"`
			ReleaseDate         string  `json:"release_date"`
			Overview            string  `json:"overview"`
			PosterPath          string  `json:"poster_path"`
			BackdropPath        string  `json:"backdrop_path"`
			VoteAverage         float64 `json:"vote_average"`
			OriginalLanguage    string  `json:"original_language"`
			Status              string  `json:"status"`
			IMDBID              string  `json:"imdb_id"`
			Genres              []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"genres"`
			ProductionCountries []struct {
				ISO string `json:"iso_3166_1"`
			} `json:"production_countries"`
			ExternalIDs struct {
				IMDBID string `json:"imdb_id"`
			} `json:"external_ids"`
		}
		if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/movie/%d", id), params, &r); err != nil {
			return nil, err
		}
		info = TMDBInfo{
			ID:               r.ID,
			Type:             MediaTypeMovie,
			Title:            r.Title,
			OriginalTitle:    r.OriginalTitle,
			Year:             yearPrefix(r.ReleaseDate),
			ReleaseDate:      r.ReleaseDate,
			Overview:         r.Overview,
			PosterPath:       r.PosterPath,
			BackdropPath:     r.BackdropPath,
			VoteAverage:      r.VoteAverage,
			OriginalLanguage: r.OriginalLanguage,
			Status:           r.Status,
			IMDBID:           firstNonEmpty(r.IMDBID, r.ExternalIDs.IMDBID),
		}
		for _, g := range r.Genres {
			info.GenreIDs = append(info.GenreIDs, g.ID)
			info.Genres = append(info.Genres, g.Name)
		}
		for _, pc := range r.ProductionCountries {
			info.ProductionCountries = append(info.ProductionCountries, pc.ISO)
			info.OriginCountry = append(info.OriginCountry, pc.ISO)
		}
	} else {
		var r struct {
			ID               int      `json:"id"`
			Name             string   `json:"name"`
			OriginalName     string   `json:"original_name"`
			FirstAirDate     string   `json:"first_air_date"`
			Overview         string   `json:"overview"`
			PosterPath       string   `json:"poster_path"`
			BackdropPath     string   `json:"backdrop_path"`
			VoteAverage      float64  `json:"vote_average"`
			OriginalLanguage string   `json:"original_language"`
			OriginCountry    []string `json:"origin_country"`
			Status           string   `json:"status"`
			Genres           []struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			} `json:"genres"`
			ExternalIDs struct {
				IMDBID string `json:"imdb_id"`
				TVDBID int    `json:"tvdb_id"`
			} `json:"external_ids"`
			Seasons []struct {
				SeasonNumber int    `json:"season_number"`
				EpisodeCount int    `json:"episode_count"`
				AirDate      string `json:"air_date"`
				Name         string `json:"name"`
			} `json:"seasons"`
		}
		if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/tv/%d", id), params, &r); err != nil {
			return nil, err
		}
		info = TMDBInfo{
			ID:               r.ID,
			Type:             MediaTypeTV,
			Title:            r.Name,
			OriginalTitle:    r.OriginalName,
			Year:             yearPrefix(r.FirstAirDate),
			ReleaseDate:      r.FirstAirDate,
			Overview:         r.Overview,
			PosterPath:       r.PosterPath,
			BackdropPath:     r.BackdropPath,
			VoteAverage:      r.VoteAverage,
			OriginalLanguage: r.OriginalLanguage,
			OriginCountry:    r.OriginCountry,
			Status:           r.Status,
			IMDBID:           r.ExternalIDs.IMDBID,
			TVDBID:           r.ExternalIDs.TVDBID,
		}
		for _, g := range r.Genres {
			info.GenreIDs = append(info.GenreIDs, g.ID)
			info.Genres = append(info.Genres, g.Name)
		}
		for _, ss := range r.Seasons {
			info.Seasons = append(info.Seasons, SeasonSummary{
				SeasonNumber: ss.SeasonNumber,
				EpisodeCount: ss.EpisodeCount,
				AirDate:      ss.AirDate,
				Name:         ss.Name,
			})
		}
	}

	// Best-effort English title fetch if original wasn't English.
	if info.EnTitle == "" {
		if info.OriginalLanguage == "en" && info.OriginalTitle != "" {
			info.EnTitle = info.OriginalTitle
		} else if en, err := c.fetchEnTitle(ctx, apiKey, proxyURL, info.Type, info.ID); err == nil && en != "" {
			info.EnTitle = en
		} else {
			info.EnTitle = info.Title
		}
	}

	c.mu.Lock()
	if len(c.cache) >= maxTMDBCachedDetails {
		c.cache = make(map[string]cachedTMDBDetail)
	}
	c.cache[key] = cachedTMDBDetail{info: info, at: time.Now()}
	c.mu.Unlock()

	return &info, nil
}

// EnrichSeasonEpisode adds season & episode metadata for TV/anime shows when available.
func (c *TMDBClient) EnrichSeasonEpisode(ctx context.Context, apiKey, proxyURL string, info *TMDBInfo, season, episode int) {
	if info == nil || info.Type != MediaTypeTV || strings.TrimSpace(apiKey) == "" || season < 0 {
		return
	}
	info.SeasonNumber = season

	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	var seasonResp struct {
		Name       string `json:"name"`
		Overview   string `json:"overview"`
		AirDate    string `json:"air_date"`
		PosterPath string `json:"poster_path"`
		Episodes   []struct {
			EpisodeNumber int     `json:"episode_number"`
			Name          string  `json:"name"`
			Overview      string  `json:"overview"`
			AirDate       string  `json:"air_date"`
			VoteAverage   float64 `json:"vote_average"`
			StillPath     string  `json:"still_path"`
		} `json:"episodes"`
	}
	if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/tv/%d/season/%d", info.ID, season), params, &seasonResp); err != nil {
		return
	}
	info.SeasonName = seasonResp.Name
	info.SeasonOverview = seasonResp.Overview
	info.SeasonAirDate = seasonResp.AirDate
	info.SeasonPosterPath = seasonResp.PosterPath
	for _, ep := range seasonResp.Episodes {
		if ep.EpisodeNumber == episode {
			info.EpisodeTitle = ep.Name
			info.EpisodeOverview = ep.Overview
			info.EpisodeAirDate = ep.AirDate
			info.EpisodeRating = ep.VoteAverage
			info.EpisodeStillPath = ep.StillPath
			break
		}
	}
}

// GetSeasonDetail fetches full season episode list and total episode count from TMDB (1h cache).
func (c *TMDBClient) GetSeasonDetail(ctx context.Context, apiKey, proxyURL string, tmdbID, season int) (*SeasonDetail, error) {
	if tmdbID <= 0 || season < 0 || strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("无效的 TMDB ID 或季号")
	}
	cacheKey := fmt.Sprintf("%d:%d", tmdbID, season)
	c.mu.RLock()
	if item, ok := c.seasonCache[cacheKey]; ok && time.Since(item.at) < time.Hour {
		copied := item.detail
		copied.Episodes = append([]SeasonEpisodeInfo(nil), item.detail.Episodes...)
		c.mu.RUnlock()
		return &copied, nil
	}
	c.mu.RUnlock()

	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "zh-CN")
	var seasonResp struct {
		Name       string `json:"name"`
		Overview   string `json:"overview"`
		AirDate    string `json:"air_date"`
		PosterPath string `json:"poster_path"`
		Episodes   []struct {
			EpisodeNumber int     `json:"episode_number"`
			Name          string  `json:"name"`
			Overview      string  `json:"overview"`
			AirDate       string  `json:"air_date"`
			VoteAverage   float64 `json:"vote_average"`
			StillPath     string  `json:"still_path"`
		} `json:"episodes"`
	}
	if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/tv/%d/season/%d", tmdbID, season), params, &seasonResp); err != nil {
		return nil, err
	}

	eps := make([]SeasonEpisodeInfo, 0, len(seasonResp.Episodes))
	for _, ep := range seasonResp.Episodes {
		if ep.EpisodeNumber <= 0 {
			continue
		}
		eps = append(eps, SeasonEpisodeInfo{
			EpisodeNumber: ep.EpisodeNumber,
			Name:          ep.Name,
			Overview:      ep.Overview,
			AirDate:       ep.AirDate,
			StillPath:     ep.StillPath,
			VoteAverage:   ep.VoteAverage,
		})
	}
	detail := SeasonDetail{
		TMDBID:        tmdbID,
		SeasonNumber:  season,
		Name:          seasonResp.Name,
		Overview:      seasonResp.Overview,
		AirDate:       seasonResp.AirDate,
		PosterPath:    seasonResp.PosterPath,
		TotalEpisodes: len(eps),
		Episodes:      eps,
	}

	c.mu.Lock()
	if len(c.seasonCache) >= maxTMDBCachedDetails {
		c.seasonCache = make(map[string]cachedSeasonDetail)
	}
	c.seasonCache[cacheKey] = cachedSeasonDetail{detail: detail, at: time.Now()}
	c.mu.Unlock()

	return &detail, nil
}

func (c *TMDBClient) fetchEnTitle(ctx context.Context, apiKey, proxyURL string, mtype MediaType, id int) (string, error) {
	params := url.Values{}
	params.Set("api_key", apiKey)
	params.Set("language", "en-US")
	if mtype == MediaTypeMovie {
		var r struct {
			Title string `json:"title"`
		}
		if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/movie/%d", id), params, &r); err != nil {
			return "", err
		}
		return r.Title, nil
	}
	var r struct {
		Name string `json:"name"`
	}
	if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/tv/%d", id), params, &r); err != nil {
		return "", err
	}
	return r.Name, nil
}

// GetAlternativeTitles returns lowercase normalized alternative titles for matching.
func (c *TMDBClient) GetAlternativeTitles(ctx context.Context, apiKey, proxyURL string, mtype MediaType, id int) []string {
	params := url.Values{}
	params.Set("api_key", apiKey)
	if mtype == MediaTypeMovie {
		var r struct {
			Titles []struct {
				Title string `json:"title"`
			} `json:"titles"`
		}
		if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/movie/%d/alternative_titles", id), params, &r); err != nil {
			return nil
		}
		out := make([]string, 0, len(r.Titles))
		for _, t := range r.Titles {
			out = append(out, t.Title)
		}
		return out
	}
	var r struct {
		Results []struct {
			Title string `json:"title"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, proxyURL, fmt.Sprintf("/tv/%d/alternative_titles", id), params, &r); err != nil {
		return nil
	}
	out := make([]string, 0, len(r.Results))
	for _, t := range r.Results {
		out = append(out, t.Title)
	}
	return out
}

func (c *TMDBClient) getJSON(ctx context.Context, proxyURL, path string, params url.Values, dst any) error {
	endpoint := strings.TrimRight(c.baseURL, "/") + path + "?" + params.Encode()
	client := buildHTTPClient(endpoint, proxyURL, 15*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("TMDB HTTP %d: %s", resp.StatusCode, truncateRunes(string(body), 160))
	}
	return json.Unmarshal(body, dst)
}

func yearPrefix(date string) string {
	date = strings.TrimSpace(date)
	if len(date) >= 4 {
		if _, err := strconv.Atoi(date[:4]); err == nil {
			return date[:4]
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
