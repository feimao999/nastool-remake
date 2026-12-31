package mikan

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/rss"
)

const (
	configKeyDefaults   = "mikan.defaults"
	defaultIntervalMins = 120
	maxDownloadRetries  = 3
	maxTMDBEpChecks     = 3
	tmdbEpCheckInterval = 6 * 24 * time.Hour
)

// Service manages Mikan subscriptions, RSS polling, TMDB matching, and missing-episode reports.
type Service struct {
	db              *db.DB
	recognizer      *recognizer.Service
	downloader      *downloader.Service
	media           *media.Service
	mu              sync.Mutex
	schedMu         sync.Mutex
	notifyFn        func(ctx context.Context, msg notify.Message)
	lastRunAt       time.Time
	nextRunAt       time.Time
	mikanAPIBaseURL string // optional test override for Mikan Public API base URL
}

// SetNotifier registers an optional callback for download & completion notifications.
func (s *Service) SetNotifier(fn func(ctx context.Context, msg notify.Message)) {
	s.schedMu.Lock()
	s.notifyFn = fn
	s.schedMu.Unlock()
}

// SchedulerStats returns timestamps for the last and next Mikan scheduler tick.
func (s *Service) SchedulerStats() (lastRun, nextRun time.Time) {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	return s.lastRunAt, s.nextRunAt
}

// NewService constructs a Mikan chasing service.
func NewService(database *db.DB, rec *recognizer.Service, dl *downloader.Service, med *media.Service) *Service {
	return &Service{
		db:         database,
		recognizer: rec,
		downloader: dl,
		media:      med,
	}
}

// GetDefaultSettings loads persisted Mikan defaults, initializing APIKey if empty.
func (s *Service) GetDefaultSettings(ctx context.Context) (DefaultSettings, error) {
	defaultSkipNoEp := true
	cfg := DefaultSettings{
		MikanDomain:           "",
		DefaultEnableDownload: false,
		GlobalIntervalEnable:  true,
		IntervalMinutes:       defaultIntervalMins,
		AutoComplete:          true,
		SkipNoEpisode:         &defaultSkipNoEp,
		DefaultQuickIncludes:  []string{},
	}
	found, err := s.db.GetConfig(ctx, configKeyDefaults, &cfg)
	if err != nil {
		return cfg, err
	}
	if cfg.IntervalMinutes <= 0 {
		cfg.IntervalMinutes = defaultIntervalMins
	}
	if cfg.SkipNoEpisode == nil {
		v := true
		cfg.SkipNoEpisode = &v
	}
	cfg.MikanDomain = strings.TrimSpace(cfg.MikanDomain)
	if cfg.DefaultQuickIncludes == nil {
		cfg.DefaultQuickIncludes = []string{}
	}
	if !found || strings.TrimSpace(cfg.APIKey) == "" {
		cfg.APIKey = randomHex(12)
		_ = s.db.SetConfig(ctx, configKeyDefaults, cfg)
	}
	return cfg, nil
}

// SaveDefaultSettings persists global Mikan settings while preserving existing APIKey if blank.
func (s *Service) SaveDefaultSettings(ctx context.Context, input DefaultSettings) (DefaultSettings, error) {
	cur, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return DefaultSettings{}, err
	}
	next := input
	next.MikanDomain = strings.TrimSpace(next.MikanDomain)
	next.DefaultDownloaderID = strings.TrimSpace(next.DefaultDownloaderID)
	next.DefaultSavePath = strings.TrimSpace(next.DefaultSavePath)
	if next.IntervalMinutes <= 0 {
		next.IntervalMinutes = defaultIntervalMins
	}
	if strings.TrimSpace(next.APIKey) == "" {
		next.APIKey = cur.APIKey
	}
	if next.DefaultQuickIncludes == nil {
		next.DefaultQuickIncludes = []string{}
	}
	if next.SkipNoEpisode == nil {
		v := EffectiveSkipNoEpisode(cur)
		next.SkipNoEpisode = &v
	}
	if err := s.db.SetConfig(ctx, configKeyDefaults, next); err != nil {
		return DefaultSettings{}, err
	}
	return next, nil
}

// RegenerateAPIKey replaces the Mikan push API key and persists it.
func (s *Service) RegenerateAPIKey(ctx context.Context) (DefaultSettings, error) {
	cur, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return DefaultSettings{}, err
	}
	cur.APIKey = randomHex(12)
	if err := s.db.SetConfig(ctx, configKeyDefaults, cur); err != nil {
		return DefaultSettings{}, err
	}
	return cur, nil
}

// VerifyAPIKey validates an incoming Tampermonkey API key in constant time.
func (s *Service) VerifyAPIKey(ctx context.Context, provided string) bool {
	provided = strings.TrimSpace(provided)
	if provided == "" {
		return false
	}
	cfg, err := s.GetDefaultSettings(ctx)
	if err != nil || cfg.APIKey == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.APIKey)) == 1
}

// ListSubscriptions lists all Mikan subscriptions ordered newest first.
func (s *Service) ListSubscriptions(ctx context.Context) ([]Subscription, error) {
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, bangumi_id, subgroup_id, name, raw_name, subgroup_name, rss_url, bangumi_url,
		       tmdb_id, year, season, poster_url, backdrop_url, overview, air_weekday,
		       start_episode, total_episodes, manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
		       auto_complete, disable_offset, skip_no_episode, offset_value, hidden, cached_ep_offset_json, enabled, interval_minutes,
		       quick_includes_json, custom_include, custom_exclude, save_path, category, tags, downloader_id,
		       downloaded_enclosures_json, downloaded_episodes_json, episode_versions_json, failed_enclosures_json,
		       download_count, last_check_at, last_error, created_at, updated_at
		FROM mikan_subscriptions
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Subscription{}
	for rows.Next() {
		sub, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetSubscription loads a single Mikan subscription by ID.
func (s *Service) GetSubscription(ctx context.Context, id string) (Subscription, error) {
	row := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, bangumi_id, subgroup_id, name, raw_name, subgroup_name, rss_url, bangumi_url,
		       tmdb_id, year, season, poster_url, backdrop_url, overview, air_weekday,
		       start_episode, total_episodes, manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
		       auto_complete, disable_offset, skip_no_episode, offset_value, hidden, cached_ep_offset_json, enabled, interval_minutes,
		       quick_includes_json, custom_include, custom_exclude, save_path, category, tags, downloader_id,
		       downloaded_enclosures_json, downloaded_episodes_json, episode_versions_json, failed_enclosures_json,
		       download_count, last_check_at, last_error, created_at, updated_at
		FROM mikan_subscriptions
		WHERE id = ?`, strings.TrimSpace(id))
	return scanSubscription(row)
}

// CreateOrPush creates a new Mikan subscription (or detects duplicates from RSS/bangumi+subgroup).
func (s *Service) CreateOrPush(ctx context.Context, input Subscription) (sub Subscription, duplicate bool, err error) {
	defaults, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return Subscription{}, false, err
	}

	rssURL := strings.TrimSpace(input.RSSURL)
	if rssURL == "" {
		return Subscription{}, false, errors.New("请提供有效的 Mikan RSS 地址")
	}

	bID, gID := ParseMikanIDs(rssURL)
	if strings.TrimSpace(input.BangumiID) == "" {
		input.BangumiID = bID
	}
	if strings.TrimSpace(input.SubgroupID) == "" {
		input.SubgroupID = gID
	}

	existingList, err := s.ListSubscriptions(ctx)
	if err == nil {
		for _, ex := range existingList {
			if strings.EqualFold(ex.RSSURL, rssURL) ||
				(input.BangumiID != "" && ex.BangumiID == input.BangumiID && ex.SubgroupID == input.SubgroupID) {
				return ex, true, nil
			}
		}
	}

	now := time.Now().Format(time.RFC3339)
	sub = input
	sub.SubgroupName = SanitizeSubgroupName(sub.SubgroupName)
	if strings.TrimSpace(sub.ID) == "" {
		sub.ID = "mk_" + randomHex(6)
	}
	if strings.TrimSpace(sub.RawName) == "" {
		sub.RawName = strings.TrimSpace(sub.Name)
	}
	if strings.TrimSpace(sub.Name) == "" {
		sub.Name = "未命名番剧"
	}
	if sub.Season <= 0 {
		sub.Season = 1
	}
	if sub.StartEpisode < 1 {
		sub.StartEpisode = 1
	}
	if sub.IntervalMinutes <= 0 {
		sub.IntervalMinutes = defaults.IntervalMinutes
	}
	if !input.AutoComplete && input.ID == "" {
		sub.AutoComplete = defaults.AutoComplete
	}
	if len(sub.QuickIncludes) == 0 && len(defaults.DefaultQuickIncludes) > 0 {
		sub.QuickIncludes = append([]string(nil), defaults.DefaultQuickIncludes...)
	}
	if sub.CustomInclude == "" {
		sub.CustomInclude = defaults.DefaultCustomInclude
	}
	if sub.CustomExclude == "" {
		sub.CustomExclude = defaults.DefaultCustomExclude
	}
	if strings.TrimSpace(sub.BangumiURL) == "" && sub.BangumiID != "" {
		base := "https://mikanani.me"
		if defaults.MikanDomain != "" {
			d := strings.TrimRight(defaults.MikanDomain, "/")
			if !strings.Contains(d, "://") {
				d = "https://" + d
			}
			base = d
		}
		sub.BangumiURL = base + "/Home/Bangumi/" + sub.BangumiID
	}
	if sub.AirWeekday < 0 || sub.AirWeekday > 6 {
		sub.AirWeekday = -1
	}
	normalizeCollections(&sub)
	if input.EnabledOverride != nil {
		sub.Enabled = *input.EnabledOverride
	} else {
		sub.Enabled = defaults.DefaultEnableDownload
	}
	if input.SkipNoEpisodeOverride != nil {
		sub.SkipNoEpisode = *input.SkipNoEpisodeOverride
	} else if !input.SkipNoEpisode && input.ID == "" {
		sub.SkipNoEpisode = EffectiveSkipNoEpisode(defaults)
	}
	sub.OffsetValue = 0
	sub.CreatedAt = now
	sub.UpdatedAt = now

	// Best-effort sample RSS hint + TMDB enrichment without failing creation if remote is unreachable.
	s.enrichInitialMetadata(ctx, &sub, defaults)

	if err := s.insertSubscription(ctx, sub); err != nil {
		return Subscription{}, false, err
	}
	return sub, false, nil
}

// PushFromUserscript converts a Tampermonkey payload into CreateOrPush (follows global defaultEnableDownload, default subscribe-only).
func (s *Service) PushFromUserscript(ctx context.Context, payload UserscriptPayload) (Subscription, bool, error) {
	return s.CreateOrPush(ctx, Subscription{
		RSSURL:       payload.RSSURL,
		BangumiID:    payload.BangumiID,
		SubgroupID:   payload.SubgroupID,
		Name:         payload.Name,
		SubgroupName: payload.SubgroupName,
		PosterURL:    payload.PosterURL,
		BangumiURL:   payload.BangumiURL,
		AutoComplete: true,
	})
}

// UpdateSubscription persists editable settings on a Mikan subscription.
func (s *Service) UpdateSubscription(ctx context.Context, id string, patch Subscription) (Subscription, error) {
	cur, err := s.GetSubscription(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if strings.TrimSpace(patch.Name) != "" {
		cur.Name = strings.TrimSpace(patch.Name)
	}
	if strings.TrimSpace(patch.RSSURL) != "" {
		cur.RSSURL = strings.TrimSpace(patch.RSSURL)
		bID, gID := ParseMikanIDs(cur.RSSURL)
		if bID != "" {
			cur.BangumiID = bID
		}
		if gID != "" {
			cur.SubgroupID = gID
		}
	}
	offsetInvalidated := false
	if patch.Season > 0 && patch.Season != cur.Season {
		cur.Season = patch.Season
		offsetInvalidated = true
	}
	if patch.TMDBID > 0 && patch.TMDBID != cur.TMDBID {
		cur.TMDBID = patch.TMDBID
		offsetInvalidated = true
	}
	if patch.StartEpisode > 0 {
		cur.StartEpisode = patch.StartEpisode
	}
	restoredAutoTotal := false
	if patch.ManualTotalOverride != nil && !*patch.ManualTotalOverride {
		// User explicitly unlocked manual total episodes -> reset & immediately refetch from TMDB.
		cur.ManualTotalEpisodes = false
		cur.TMDBEpCheckCount = 0
		cur.NextTMDBEpCheckTS = 0
		cur.TotalEpisodes = 0
		restoredAutoTotal = true
	} else if patch.ManualTotalOverride != nil && *patch.ManualTotalOverride {
		// Explicit manual lock (including 0 = infinite episodes that never auto-complete or get overwritten).
		if patch.TotalEpisodes >= 0 {
			cur.TotalEpisodes = patch.TotalEpisodes
		}
		cur.ManualTotalEpisodes = true
		cur.NextTMDBEpCheckTS = 0
	} else if patch.TotalEpisodes >= 0 && patch.TotalEpisodes != cur.TotalEpisodes {
		cur.TotalEpisodes = patch.TotalEpisodes
		cur.ManualTotalEpisodes = true
		cur.NextTMDBEpCheckTS = 0
	}
	if restoredAutoTotal && cur.TMDBID > 0 && s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			s.recognizer.TMDB().ClearSeasonCache(cur.TMDBID)
			if detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, cur.TMDBID, maxInt(cur.Season, 1)); derr == nil && detail != nil && detail.TotalEpisodes > 0 {
				cur.TotalEpisodes = detail.TotalEpisodes
				cur.TMDBEpCheckCount = 1
				cur.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
			}
		}
	}
	if patch.AirWeekday >= -1 && patch.AirWeekday <= 6 {
		cur.AirWeekday = patch.AirWeekday
	}
	cur.Enabled = patch.Enabled
	cur.Hidden = patch.Hidden
	cur.AutoComplete = patch.AutoComplete
	cur.SkipNoEpisode = patch.SkipNoEpisode
	if patch.DisableOffset != cur.DisableOffset {
		cur.DisableOffset = patch.DisableOffset
		offsetInvalidated = true
	}
	if offsetInvalidated || cur.DisableOffset {
		cur.CachedEpOffset = nil
	}
	cur.OffsetValue = 0
	if patch.IntervalMinutes > 0 {
		cur.IntervalMinutes = patch.IntervalMinutes
	}
	if patch.QuickIncludes != nil {
		cur.QuickIncludes = patch.QuickIncludes
	}
	cur.CustomInclude = strings.TrimSpace(patch.CustomInclude)
	cur.CustomExclude = strings.TrimSpace(patch.CustomExclude)
	cur.SavePath = strings.TrimSpace(patch.SavePath)
	cur.Category = strings.TrimSpace(patch.Category)
	cur.Tags = strings.TrimSpace(patch.Tags)
	cur.DownloaderID = strings.TrimSpace(patch.DownloaderID)
	if patch.SubgroupName != "" {
		cur.SubgroupName = SanitizeSubgroupName(patch.SubgroupName)
	}
	cur.UpdatedAt = time.Now().Format(time.RFC3339)

	if err := s.saveSubscription(ctx, cur); err != nil {
		return Subscription{}, err
	}
	return cur, nil
}

// DeleteSubscription removes a Mikan subscription by ID.
func (s *Service) DeleteSubscription(ctx context.Context, id string) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM mikan_subscriptions WHERE id = ?`, strings.TrimSpace(id))
	return err
}

// BatchAction runs enable/disable/hide/unhide/disable_offset/enable_offset/delete/check on a batch of subscription IDs.
func (s *Service) BatchAction(ctx context.Context, ids []string, action string) (int, error) {
	affected := 0
	now := time.Now().Format(time.RFC3339)
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		switch action {
		case "enable":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET enabled = 1, updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "disable":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET enabled = 0, updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "hide":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET hidden = 1, updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "unhide":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET hidden = 0, updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "disable_offset":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET disable_offset = 1, cached_ep_offset_json = '', updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "enable_offset":
			if _, err := s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET disable_offset = 0, cached_ep_offset_json = '', updated_at = ? WHERE id = ?`, now, id); err == nil {
				affected++
			}
		case "delete":
			if err := s.DeleteSubscription(ctx, id); err == nil {
				affected++
			}
		case "check":
			if _, err := s.CheckOne(ctx, id); err == nil {
				affected++
			}
		default:
			return affected, fmt.Errorf("不支持的批量操作：%s", action)
		}
	}
	return affected, nil
}

// RescrapeTMDB refreshes a subscription's TMDB metadata, episode count, poster, and air weekday.
// When switching seasons (e.g. clicking "设为订阅季"), it also updates totalEpisodes to the target
// season and computes the appropriate startEpisode and episode offset cache across split-cour /
// merged-season / continuous-numbering scenarios.
func (s *Service) RescrapeTMDB(ctx context.Context, id string, tmdbID, season int) (Subscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if s.recognizer == nil {
		return Subscription{}, errors.New("识别服务未初始化")
	}
	tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
	if strings.TrimSpace(tmdbKey) == "" {
		return Subscription{}, errors.New("请先在系统设置中配置 TMDB API Key")
	}

	oldSeason := maxInt(sub.Season, 1)
	oldTMDBID := sub.TMDBID
	oldCachedOffset := sub.CachedEpOffset

	if season <= 0 {
		season = oldSeason
	}

	var info *recognizer.TMDBInfo
	var detectedSeason int
	if tmdbID > 0 {
		info, err = s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeTV, tmdbID)
		if err != nil {
			return Subscription{}, err
		}
	} else {
		query := firstNonEmpty(sub.Name, sub.RawName)
		res, fallbackSeason := s.recognizeMikanQueries(ctx, query, sub.RawName, "")
		if res.TMDB == nil {
			return Subscription{}, fmt.Errorf("未在 TMDB 找到匹配番剧：%s", query)
		}
		info = res.TMDB
		detectedSeason = fallbackSeason
		if res.Parsed.HasSeason() && res.Parsed.SeasonNumber() > 0 {
			detectedSeason = res.Parsed.SeasonNumber()
		}
		if detectedSeason > 1 && (sub.TMDBID == 0 && season <= 1) {
			season = detectedSeason
		}
	}

	seasonChanged := (season != oldSeason) || (oldTMDBID > 0 && info.ID != oldTMDBID)

	sub.TMDBID = info.ID
	if info.Title != "" {
		sub.Name = info.Title
	}
	if info.Year != "" {
		sub.Year = info.Year
	}
	sub.Season = season
	if info.Overview != "" {
		sub.Overview = info.Overview
	}
	if info.PosterPath != "" {
		sub.PosterURL = tmdbPosterProxyURL(info.PosterPath)
	}
	if info.BackdropPath != "" {
		sub.BackdropURL = tmdbPosterProxyURL(info.BackdropPath)
	}

	if seasonChanged {
		// Switching seasons or TMDB ID invalidates the previous season's manual episode lock.
		sub.ManualTotalEpisodes = false
	}

	var detail *recognizer.SeasonDetail
	if d, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, info.ID, season); derr == nil && d != nil {
		detail = d
		if detail.PosterPath != "" {
			sub.PosterURL = tmdbPosterProxyURL(detail.PosterPath)
		}
		if (!sub.ManualTotalEpisodes || seasonChanged) && detail.TotalEpisodes > 0 {
			sub.TotalEpisodes = detail.TotalEpisodes
		}
		if wd := parseWeekday(detail.AirDate); wd >= 0 {
			sub.AirWeekday = wd
		} else if wd := parseWeekday(info.ReleaseDate); wd >= 0 {
			sub.AirWeekday = wd
		}
	} else {
		if seasonChanged {
			sub.TotalEpisodes = 0
		}
		if wd := parseWeekday(info.ReleaseDate); wd >= 0 {
			sub.AirWeekday = wd
		}
	}

	sub.CachedEpOffset = nil
	s.recomputeSeasonStartAndOffset(ctx, &sub, info, detail, oldSeason, oldTMDBID, oldCachedOffset, seasonChanged)

	if !sub.ManualTotalEpisodes {
		sub.TMDBEpCheckCount = 1
		sub.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
	} else {
		sub.NextTMDBEpCheckTS = 0
	}
	sub.UpdatedAt = time.Now().Format(time.RFC3339)

	if err := s.saveSubscription(ctx, sub); err != nil {
		return Subscription{}, err
	}
	return sub, nil
}

// inspectFeedRawEpisodeBounds fetches the subscription's RSS feed (best-effort) and extracts
// the min/max raw episode numbers and up to 3 sample titles, ignoring recaps and batch packs.
func (s *Service) inspectFeedRawEpisodeBounds(ctx context.Context, rssURL string, targetSeason int) (minEp, maxEp int, samples []string) {
	if strings.TrimSpace(rssURL) == "" {
		return 0, 0, nil
	}
	defaults, _ := s.GetDefaultSettings(ctx)
	proxyURL := s.effectiveProxy(ctx, defaults)
	targetURL := ResolveRSSURL(rssURL, defaults.MikanDomain)
	fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	feed, err := rss.FetchXML(fetchCtx, targetURL, proxyURL)
	if err != nil || len(feed.Items) == 0 {
		return 0, 0, nil
	}
	for _, it := range feed.Items {
		if IsRecapEpisode(it.Title) || IsBatchOrCollection(it.Title) {
			continue
		}
		_, ep := ExtractEpisode(it.Title, targetSeason)
		if ep <= 0 {
			continue
		}
		if minEp == 0 || ep < minEp {
			minEp = ep
		}
		if ep > maxEp {
			maxEp = ep
		}
		if len(samples) < 3 {
			samples = append(samples, it.Title)
		}
	}
	return minEp, maxEp, samples
}

func tmdbHasSeason(info *recognizer.TMDBInfo, seasonNum int) bool {
	if info == nil || seasonNum <= 0 {
		return false
	}
	for _, ss := range info.Seasons {
		if ss.SeasonNumber == seasonNum && ss.EpisodeCount > 0 {
			return true
		}
	}
	return false
}

// recomputeSeasonStartAndOffset aligns StartEpisode and CachedEpOffset after rescraping or
// switching the subscribed season, handling merged-season Part 2/3 (both renumbered 01..12 and
// continuous 13..24), multi-season absolute numbering, and normal independent season switches.
func (s *Service) recomputeSeasonStartAndOffset(
	ctx context.Context,
	sub *Subscription,
	info *recognizer.TMDBInfo,
	detail *recognizer.SeasonDetail,
	oldSeason, oldTMDBID int,
	oldCachedOffset *CachedEpOffset,
	seasonChanged bool,
) {
	if sub == nil {
		return
	}
	if sub.DisableOffset {
		if seasonChanged {
			sub.StartEpisode = 1
		}
		return
	}

	season := maxInt(sub.Season, 1)
	sameShow := oldTMDBID == 0 || oldTMDBID == sub.TMDBID
	minRawEp, _, sampleTitles := s.inspectFeedRawEpisodeBounds(ctx, sub.RSSURL, season)

	// Determine whether this switch/rescrape represents a split-cour / merged-season part (partIdx >= 2).
	partIdx := detectSplitCourPart(append([]string{sub.RawName, sub.Name}, sampleTitles...)...)
	mergedFallback := false
	if sameShow && oldSeason > season {
		// Switching from a higher season number down to a lower TMDB season (e.g. S02 -> S01 when
		// TMDB merged Part 2 into S01, or S03 -> S02 when TMDB merged S02 Part 2 into S02).
		if !tmdbHasSeason(info, oldSeason) {
			mergedFallback = true
			if cand := oldSeason - season + 1; cand > partIdx {
				partIdx = cand
			}
		} else if partIdx < 2 && detail != nil && minRawEp > 1 && recognizer.HasAirDateGapAtEpisode(detail.Episodes, minRawEp) {
			mergedFallback = true
			if cand := oldSeason - season + 1; cand > partIdx {
				partIdx = cand
			}
		}
	}

	if partIdx >= 2 {
		sample := firstNonEmpty(sub.RawName, sub.Name)
		if len(sampleTitles) > 0 && strings.TrimSpace(sample) == "" {
			sample = sampleTitles[0]
		}
		offset := 0
		if s.recognizer != nil && info != nil {
			offset = s.recognizer.ResolveSeasonPartOffset(ctx, info, season, partIdx, sample)
		}
		if offset <= 0 && detail != nil {
			offset = recognizer.InferOffsetFromAirDateGaps(detail.Episodes, partIdx)
		}
		if offset <= 0 && sameShow && oldCachedOffset != nil && oldCachedOffset.TMDBID == sub.TMDBID && oldCachedOffset.Offset > 0 {
			offset = oldCachedOffset.Offset
		}

		if offset > 0 {
			candStart := offset + 1
			if sub.TotalEpisodes <= 0 || candStart <= sub.TotalEpisodes {
				if seasonChanged || sub.StartEpisode <= 1 {
					sub.StartEpisode = candStart
				}
			} else if seasonChanged {
				sub.StartEpisode = 1
			}
			// Preserve positive offset cache ONLY when the RSS feed itself uses restarted numbering (e.g. 01..12);
			// when the feed already uses continuous numbering (e.g. 13..24), keep cache nil to prevent double-offset.
			if minRawEp > 0 && minRawEp <= offset {
				sub.CachedEpOffset = &CachedEpOffset{
					TMDBID: sub.TMDBID,
					Season: season,
					Offset: offset,
				}
			}
			return
		}

		// No TMDB air-date gap / AI offset found (e.g. consecutive broadcast with <75d hiatus),
		// but feed already uses continuous numbering inside the target season's range (e.g. 13..17 of 24).
		if mergedFallback && minRawEp > 1 && (sub.TotalEpisodes <= 0 || minRawEp <= sub.TotalEpisodes) {
			sub.StartEpisode = minRawEp
			return
		}
		if seasonChanged {
			sub.StartEpisode = 1
		}
		return
	}

	// Non-split-cour cases:
	// 1. Direction A: TMDB splits seasons (e.g. S01=12, S02=12) while feed uses continuous absolute numbers (13..24).
	if season >= 2 && info != nil {
		prevTotal := recognizer.PrevRegularSeasonEpisodes(info.Seasons, season)
		if prevTotal > 0 && minRawEp > prevTotal && (sub.TotalEpisodes <= 0 || minRawEp-prevTotal <= sub.TotalEpisodes) {
			if seasonChanged {
				sub.StartEpisode = 1
			}
			// Leave CachedEpOffset nil so MapEpisodeWithTMDBSeasons Direction A subtracts prevTotal cleanly.
			return
		}
	}

	// 2. Feed starts cleanly at an air-date hiatus boundary within the target season.
	if minRawEp > 1 && detail != nil && (sub.TotalEpisodes <= 0 || minRawEp <= sub.TotalEpisodes) && recognizer.HasAirDateGapAtEpisode(detail.Episodes, minRawEp) {
		if seasonChanged || sub.StartEpisode <= 1 {
			sub.StartEpisode = minRawEp
		}
		return
	}

	// 3. Normal independent season switch: reset StartEpisode back to 1 so an older season's start doesn't leak.
	if seasonChanged {
		sub.StartEpisode = 1
	}
}

func buildFeedBatchStats(items []rss.Item, subSeason int) *recognizer.BatchSeasonStats {
	sets := make(map[int]map[int]struct{})
	for _, it := range items {
		if IsRecapEpisode(it.Title) || IsBatchOrCollection(it.Title) {
			continue
		}
		sea, ep := ExtractEpisode(it.Title, subSeason)
		if sea <= 0 || ep <= 0 {
			continue
		}
		if sets[sea] == nil {
			sets[sea] = make(map[int]struct{})
		}
		sets[sea][ep] = struct{}{}
	}
	if len(sets) == 0 {
		return nil
	}
	stats := &recognizer.BatchSeasonStats{
		Counts: make(map[int]int, len(sets)),
		MinEp:  make(map[int]int, len(sets)),
		MaxEp:  make(map[int]int, len(sets)),
	}
	for sea, epSet := range sets {
		stats.Counts[sea] = len(epSet)
		minE, maxE := 0, 0
		for ep := range epSet {
			if minE == 0 || ep < minE {
				minE = ep
			}
			if ep > maxE {
				maxE = ep
			}
		}
		stats.MinEp[sea] = minE
		stats.MaxEp[sea] = maxE
	}
	return stats
}

func (s *Service) applyEpisodeOffset(ctx context.Context, sub *Subscription, sea, ep int, batch ...*recognizer.BatchSeasonStats) (int, int) {
	if sub == nil || ep <= 0 || sub.DisableOffset {
		return sea, ep
	}
	if sub.CachedEpOffset != nil && sub.CachedEpOffset.TMDBID == sub.TMDBID && sub.CachedEpOffset.Season == sub.Season {
		off := sub.CachedEpOffset.Offset
		// Guard against double-offset if feed mixes continuous numbering (> off) with a positive offset cache.
		if off > 0 && ep > off && (sub.TotalEpisodes <= 0 || ep+off > sub.TotalEpisodes) {
			return sea, ep
		}
		// Guard against underflow if feed already uses season-relative numbering with a negative offset cache.
		if off < 0 && ep+off <= 0 {
			return sea, ep
		}
		return ApplyOffset(sea, ep, off, false)
	}
	if s.recognizer != nil && sub.TMDBID > 0 {
		var batchStats *recognizer.BatchSeasonStats
		if len(batch) > 0 {
			batchStats = batch[0]
		}
		adjSea, adjEp := s.recognizer.MapMikanEpisodeWithBatch(ctx, sub.TMDBID, sub.Name, sea, ep, batchStats)
		delta := adjEp - ep
		if adjSea == sea && delta != 0 && sub.ID != "" {
			sub.CachedEpOffset = &CachedEpOffset{
				TMDBID: sub.TMDBID,
				Season: sub.Season,
				Offset: delta,
			}
			if raw, err := json.Marshal(sub.CachedEpOffset); err == nil {
				_, _ = s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET cached_ep_offset_json = ? WHERE id = ?`, string(raw), sub.ID)
			}
		}
		return adjSea, adjEp
	}
	return sea, ep
}

// FetchRSSPreview fetches Mikan RSS items and evaluates matching/downloaded/offset status without pushing downloads.
func (s *Service) FetchRSSPreview(ctx context.Context, subID string, override *Subscription) ([]RSSPreviewItem, error) {
	var sub Subscription
	var err error
	if strings.TrimSpace(subID) != "" {
		sub, err = s.GetSubscription(ctx, subID)
		if err != nil {
			return nil, err
		}
	}
	if override != nil {
		if override.RSSURL != "" {
			sub.RSSURL = override.RSSURL
		}
		if override.QuickIncludes != nil {
			sub.QuickIncludes = override.QuickIncludes
		}
		if override.CustomInclude != "" || sub.ID == "" {
			sub.CustomInclude = override.CustomInclude
		}
		if override.CustomExclude != "" || sub.ID == "" {
			sub.CustomExclude = override.CustomExclude
		}
		if override.Season > 0 {
			sub.Season = override.Season
		}
		sub.OffsetValue = override.OffsetValue
		sub.DisableOffset = override.DisableOffset
	}
	if sub.Season <= 0 {
		sub.Season = 1
	}
	if sub.StartEpisode < 1 {
		sub.StartEpisode = 1
	}

	defaults, _ := s.GetDefaultSettings(ctx)
	proxyURL := s.effectiveProxy(ctx, defaults)
	targetURL := ResolveRSSURL(sub.RSSURL, defaults.MikanDomain)
	feed, err := rss.FetchXML(ctx, targetURL, proxyURL)
	if err != nil {
		return nil, err
	}

	dlEnc := toSet(sub.DownloadedEnclosures)
	dlEps := toSet(sub.DownloadedEpisodes)

	out := make([]RSSPreviewItem, 0, len(feed.Items))
	var mappedSameSeasonEps []int
	var sampleFeedTitles []string
	targetSeason := maxInt(sub.Season, 1)
	feedBatch := buildFeedBatchStats(feed.Items, sub.Season)
	for _, it := range feed.Items {
		recap := IsRecapEpisode(it.Title)
		batch := IsBatchOrCollection(it.Title)
		sea, ep := ExtractEpisode(it.Title, sub.Season)
		rawKey := FormatEpisodeKey(sea, ep)
		adjSea, adjEp := s.applyEpisodeOffset(ctx, &sub, sea, ep, feedBatch)
		epKey := FormatEpisodeKey(adjSea, adjEp)
		if !recap && !batch && adjSea == targetSeason && adjEp > 0 {
			mappedSameSeasonEps = append(mappedSameSeasonEps, adjEp)
			if len(sampleFeedTitles) < 3 {
				sampleFeedTitles = append(sampleFeedTitles, it.Title)
			}
		}

		matchOK, reason := MatchFilter(it.Title, sub.QuickIncludes, sub.CustomInclude, sub.CustomExclude)
		if recap && matchOK {
			matchOK = false
			reason = "总集篇 / 半集自动跳过"
		}
		rev := ExtractRevisionVersion(it.Title)
		_, exactDl := dlEnc[it.Enclosure]
		epSkipped := false
		if !exactDl && epKey != "" {
			if _, ok := dlEps[epKey]; ok {
				prevVer := sub.EpisodeVersions[epKey]
				if prevVer == 0 || prevVer >= rev {
					epSkipped = true
				}
			}
		}
		downloaded := exactDl || epSkipped
		out = append(out, RSSPreviewItem{
			Title:           it.Title,
			Enclosure:       it.Enclosure,
			Link:            it.Link,
			PubDate:         it.PubDate,
			SizeBytes:       it.SizeBytes,
			RawEpisodeKey:   rawKey,
			EpisodeKey:      epKey,
			Season:          adjSea,
			Episode:         adjEp,
			Revision:        rev,
			IsRecap:         recap,
			IsBatch:         batch,
			FilterMatch:     matchOK,
			FilterReason:    reason,
			Downloaded:      downloaded,
			ExactDownloaded: exactDl,
			EpisodeSkipped:  epSkipped,
			FailedCount:     sub.FailedEnclosures[it.Enclosure],
		})
	}
	if override == nil && sub.ID != "" {
		s.maybeInferSplitCourStartEpisode(ctx, &sub, mappedSameSeasonEps, sampleFeedTitles, true)
	}
	return out, nil
}

// CheckOne polls one subscription RSS feed, pushes qualifying episodes/revisions, and checks completion archival.
func (s *Service) CheckOne(ctx context.Context, id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return 0, err
	}
	defaults, _ := s.GetDefaultSettings(ctx)
	proxyURL := s.effectiveProxy(ctx, defaults)
	targetURL := ResolveRSSURL(sub.RSSURL, defaults.MikanDomain)

	feed, err := rss.FetchXML(ctx, targetURL, proxyURL)
	if err != nil {
		sub.LastCheckAt = time.Now().Format(time.RFC3339)
		sub.LastError = err.Error()
		_ = s.saveSubscription(ctx, sub)
		return 0, err
	}

	// First pass: map all non-recap episodes so split-cour Part 2 subscriptions can auto-infer start_episode
	// before episode filtering and completion checks run.
	type parsedFeedItem struct {
		item   rss.Item
		adjSea int
		adjEp  int
	}
	var matchedFeed []parsedFeedItem
	var mappedSameSeasonEps []int
	var sampleFeedTitles []string
	targetSeason := maxInt(sub.Season, 1)
	feedBatch := buildFeedBatchStats(feed.Items, sub.Season)
	for _, it := range feed.Items {
		if IsRecapEpisode(it.Title) || strings.TrimSpace(it.Enclosure) == "" {
			continue
		}
		sea, ep := ExtractEpisode(it.Title, sub.Season)
		adjSea, adjEp := s.applyEpisodeOffset(ctx, &sub, sea, ep, feedBatch)
		if adjSea == targetSeason && adjEp > 0 {
			mappedSameSeasonEps = append(mappedSameSeasonEps, adjEp)
			if len(sampleFeedTitles) < 3 {
				sampleFeedTitles = append(sampleFeedTitles, it.Title)
			}
		}
		ok, _ := MatchFilter(it.Title, sub.QuickIncludes, sub.CustomInclude, sub.CustomExclude)
		if !ok {
			continue
		}
		matchedFeed = append(matchedFeed, parsedFeedItem{item: it, adjSea: adjSea, adjEp: adjEp})
	}
	s.maybeInferSplitCourStartEpisode(ctx, &sub, mappedSameSeasonEps, sampleFeedTitles, false)

	// Best revision pass per episode key so an older v1 isn't picked when v2 is already present.
	bestRevByEp := make(map[string]int)
	type candidate struct {
		item  rss.Item
		epKey string
		rev   int
	}
	var candidates []candidate
	startEp := maxInt(sub.StartEpisode, 1)
	for _, pf := range matchedFeed {
		if sub.SkipNoEpisode && (pf.adjEp <= 0 || IsBatchOrCollection(pf.item.Title)) {
			continue
		}
		if pf.adjEp > 0 && pf.adjEp < startEp {
			continue
		}
		epKey := FormatEpisodeKey(pf.adjSea, pf.adjEp)
		rev := ExtractRevisionVersion(pf.item.Title)
		if epKey != "" && rev > bestRevByEp[epKey] {
			bestRevByEp[epKey] = rev
		}
		candidates = append(candidates, candidate{item: pf.item, epKey: epKey, rev: rev})
	}

	dlEnc := toSet(sub.DownloadedEnclosures)
	dlEps := toSet(sub.DownloadedEpisodes)
	batchEps := make(map[string]struct{})
	downloadedNow := 0

	for _, c := range candidates {
		if _, ok := dlEnc[c.item.Enclosure]; ok {
			continue
		}
		if sub.FailedEnclosures[c.item.Enclosure] >= maxDownloadRetries {
			continue
		}
		if c.epKey != "" {
			if _, ok := batchEps[c.epKey]; ok {
				continue
			}
			if prev := sub.EpisodeVersions[c.epKey]; prev >= c.rev && prev > 0 {
				continue
			}
			if _, already := dlEps[c.epKey]; already && sub.EpisodeVersions[c.epKey] == 0 && c.rev <= 1 {
				continue
			}
			if c.rev < bestRevByEp[c.epKey] {
				continue
			}
		}

		if s.downloader == nil {
			continue
		}
		dlID := firstNonEmpty(sub.DownloaderID, defaults.DefaultDownloaderID)
		savePath := firstNonEmpty(sub.SavePath, defaults.DefaultSavePath)
		var hint *downloader.DownloadHintInput
		if sub.TMDBID > 0 {
			hint = &downloader.DownloadHintInput{
				Title:      c.item.Title,
				Enclosure:  c.item.Enclosure,
				SourceType: "mikan",
				SourceID:   sub.ID,
				MediaType:  "anime",
				TMDBID:     sub.TMDBID,
				Season:     maxInt(sub.Season, 1),
				ProxyURL:   proxyURL,
			}
		}
		pushErr := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
			DownloaderID: dlID,
			URLs:         c.item.Enclosure,
			SavePath:     savePath,
			Category:     sub.Category,
			Tags:         sub.Tags,
			Hint:         hint,
		})
		if pushErr != nil {
			var cdErr *downloader.CooldownError
			if errors.As(pushErr, &cdErr) {
				// Downloader is offline/cooling down: do NOT consume retry budget; retry next cycle.
				sub.LastCheckAt = time.Now().Format(time.RFC3339)
				sub.LastError = pushErr.Error()
				_ = s.saveSubscription(ctx, sub)
				return downloadedNow, pushErr
			}
			sub.FailedEnclosures[c.item.Enclosure]++
			sub.LastError = pushErr.Error()
			continue
		}

		sub.DownloadedEnclosures = appendUniqueCap(sub.DownloadedEnclosures, c.item.Enclosure, 500)
		dlEnc[c.item.Enclosure] = struct{}{}
		delete(sub.FailedEnclosures, c.item.Enclosure)
		if c.epKey != "" {
			if _, exists := dlEps[c.epKey]; !exists {
				sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, c.epKey)
				dlEps[c.epKey] = struct{}{}
			}
			if c.rev > sub.EpisodeVersions[c.epKey] {
				sub.EpisodeVersions[c.epKey] = c.rev
			}
			batchEps[c.epKey] = struct{}{}
		}
		downloadedNow++
		sub.DownloadCount++
		slog.Info("mikan torrent pushed", "sub", sub.Name, "title", c.item.Title, "ep", c.epKey, "rev", c.rev)
	}

	sort.Strings(sub.DownloadedEpisodes)
	sub.LastCheckAt = time.Now().Format(time.RFC3339)
	sub.LastError = ""
	sub.UpdatedAt = sub.LastCheckAt

	if err := s.saveSubscription(ctx, sub); err != nil {
		return downloadedNow, err
	}

	// Refresh TMDB total episodes periodically if not manual, then archive if finished.
	s.maybeRefreshTotalEpisodes(ctx, &sub)
	if downloadedNow > 0 {
		s.notifyMikanDownload(ctx, sub, batchEps, downloadedNow)
	}
	if s.shouldAutoComplete(sub, defaults) {
		if err := s.archiveCompleted(ctx, sub); err == nil {
			disp := mikanDisplayTitle(sub)
			s.notify(ctx, notify.Message{
				Event:          notify.EventSubscribe,
				Title:          fmt.Sprintf("%s 已完结归档", disp),
				Text:           fmt.Sprintf("✨ 已集齐全部 %d 集，自动归档至完结历史", sub.TotalEpisodes),
				SimplifiedText: fmt.Sprintf("已集齐 %d 集并自动归档", sub.TotalEpisodes),
				Image:          firstNonEmpty(sub.BackdropURL, sub.PosterURL),
				PosterImage:    sub.PosterURL,
			})
		}
	}
	return downloadedNow, nil
}

func mikanDisplayTitle(sub Subscription) string {
	t := strings.TrimSpace(sub.Name)
	y := strings.TrimSpace(sub.Year)
	if y != "" && !strings.Contains(t, "("+y+")") {
		return fmt.Sprintf("%s (%s)", t, y)
	}
	return t
}

func (s *Service) notifyMikanDownload(ctx context.Context, sub Subscription, batchEps map[string]struct{}, count int) {
	disp := mikanDisplayTitle(sub)
	sea := sub.Season
	if sea <= 0 {
		sea = 1
	}
	epKeys := make([]string, 0, len(batchEps))
	for k := range batchEps {
		epKeys = append(epKeys, k)
	}
	sort.Strings(epKeys)

	var epLabel string
	switch {
	case count == 1 && len(epKeys) == 1:
		epLabel = epKeys[0]
	case count > 1:
		epLabel = fmt.Sprintf("S%02d 共%d集", sea, count)
	default:
		epLabel = fmt.Sprintf("S%02d", sea)
	}

	sourceLine := "📺 来源：Mikan 订阅"
	simpleSource := "Mikan 订阅"
	if sg := strings.TrimSpace(sub.SubgroupName); sg != "" {
		sourceLine += " · " + sg
		simpleSource += " · " + sg
	}
	richText := fmt.Sprintf("%s\n⬇️ 推送：已推送 %d 个种子到 qBittorrent", sourceLine, count)
	simpleText := fmt.Sprintf("%s，新推送 %d 集到 qBittorrent", simpleSource, count)

	s.notify(ctx, notify.Message{
		Event:          notify.EventDownload,
		Title:          fmt.Sprintf("%s %s 开始下载", disp, epLabel),
		Text:           richText,
		SimplifiedText: simpleText,
		Image:          firstNonEmpty(sub.BackdropURL, sub.PosterURL),
		PosterImage:    sub.PosterURL,
	})
}

func (s *Service) notify(_ context.Context, msg notify.Message) {
	s.schedMu.Lock()
	fn := s.notifyFn
	s.schedMu.Unlock()
	if fn != nil {
		go fn(context.Background(), msg)
	}
}

// DownloadSingleItem pushes a specific RSS item enclosure immediately and marks it downloaded.
func (s *Service) DownloadSingleItem(ctx context.Context, id, enclosure, title string) (Subscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if strings.TrimSpace(enclosure) == "" {
		return Subscription{}, errors.New("缺少种子链接")
	}
	if s.downloader == nil {
		return Subscription{}, errors.New("下载服务未初始化")
	}
	defaults, _ := s.GetDefaultSettings(ctx)
	dlID := firstNonEmpty(sub.DownloaderID, defaults.DefaultDownloaderID)
	savePath := firstNonEmpty(sub.SavePath, defaults.DefaultSavePath)
	proxyURL := s.effectiveProxy(ctx, defaults)
	var hint *downloader.DownloadHintInput
	if sub.TMDBID > 0 {
		hint = &downloader.DownloadHintInput{
			Title:      title,
			Enclosure:  enclosure,
			SourceType: "mikan",
			SourceID:   sub.ID,
			MediaType:  "anime",
			TMDBID:     sub.TMDBID,
			Season:     maxInt(sub.Season, 1),
			ProxyURL:   proxyURL,
		}
	}
	if err := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
		DownloaderID: dlID,
		URLs:         enclosure,
		SavePath:     savePath,
		Category:     sub.Category,
		Tags:         sub.Tags,
		Hint:         hint,
	}); err != nil {
		return Subscription{}, err
	}

	sea, ep := ExtractEpisode(title, sub.Season)
	adjSea, adjEp := s.applyEpisodeOffset(ctx, &sub, sea, ep)
	epKey := FormatEpisodeKey(adjSea, adjEp)
	rev := ExtractRevisionVersion(title)

	sub.DownloadedEnclosures = appendUniqueCap(sub.DownloadedEnclosures, enclosure, 500)
	delete(sub.FailedEnclosures, enclosure)
	if epKey != "" {
		if !containsStr(sub.DownloadedEpisodes, epKey) {
			sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, epKey)
			sort.Strings(sub.DownloadedEpisodes)
		}
		if rev > sub.EpisodeVersions[epKey] {
			sub.EpisodeVersions[epKey] = rev
		}
	}
	sub.DownloadCount++
	sub.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.saveSubscription(ctx, sub); err != nil {
		return Subscription{}, err
	}
	return sub, nil
}

// MarkEpisodeState manually updates episode downloaded state or resets failed retries / history.
func (s *Service) MarkEpisodeState(ctx context.Context, id, action, episodeKey, enclosure string) (Subscription, error) {
	return s.MarkEpisodeStateBulk(ctx, id, action, episodeKey, enclosure, nil, nil)
}

// MarkEpisodeStateBulk supports single or bulk marking/unmarking and clearing download history.
func (s *Service) MarkEpisodeStateBulk(ctx context.Context, id, action, episodeKey, enclosure string, episodeKeys, enclosures []string) (Subscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if episodeKey != "" {
		episodeKeys = append(episodeKeys, episodeKey)
	}
	if enclosure != "" {
		enclosures = append(enclosures, enclosure)
	}
	switch action {
	case "mark_downloaded":
		for _, ek := range episodeKeys {
			ek = strings.TrimSpace(ek)
			if ek == "" {
				continue
			}
			if !containsStr(sub.DownloadedEpisodes, ek) {
				sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, ek)
			}
			// Lock manually marked episodes to version 99 so later v2/v3 revisions won't auto-download.
			sub.EpisodeVersions[ek] = 99
		}
		sort.Strings(sub.DownloadedEpisodes)
		for _, enc := range enclosures {
			enc = strings.TrimSpace(enc)
			if enc == "" {
				continue
			}
			sub.DownloadedEnclosures = appendUniqueCap(sub.DownloadedEnclosures, enc, 500)
			delete(sub.FailedEnclosures, enc)
		}
	case "unmark_downloaded":
		for _, ek := range episodeKeys {
			ek = strings.TrimSpace(ek)
			if ek == "" {
				continue
			}
			sub.DownloadedEpisodes = removeStr(sub.DownloadedEpisodes, ek)
			delete(sub.EpisodeVersions, ek)
		}
		for _, enc := range enclosures {
			enc = strings.TrimSpace(enc)
			if enc == "" {
				continue
			}
			sub.DownloadedEnclosures = removeStr(sub.DownloadedEnclosures, enc)
		}
	case "reset_failed":
		if len(enclosures) > 0 {
			for _, enc := range enclosures {
				delete(sub.FailedEnclosures, strings.TrimSpace(enc))
			}
		} else {
			sub.FailedEnclosures = make(map[string]int)
		}
	case "clear_history":
		sub.DownloadedEnclosures = []string{}
		sub.DownloadedEpisodes = []string{}
		sub.EpisodeVersions = make(map[string]int)
		sub.FailedEnclosures = make(map[string]int)
		sub.DownloadCount = 0
	default:
		return Subscription{}, fmt.Errorf("不支持的操作：%s", action)
	}
	sub.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.saveSubscription(ctx, sub); err != nil {
		return Subscription{}, err
	}
	return sub, nil
}

// normalizeTMDBSeasonsAndResolve sorts TMDB regular seasons ascending, appends Specials S00
// only when episodeCount > 0, and resolves the effective season to inspect (falling back from
// a non-existent subscribed season such as S02 to the first regular TMDB season S01).
func normalizeTMDBSeasonsAndResolve(rawSeasons []recognizer.SeasonSummary, requestedSeason, subSeason int) ([]TMDBSeasonSummary, int, int) {
	regular := make([]TMDBSeasonSummary, 0, len(rawSeasons))
	var special *TMDBSeasonSummary
	for _, sItem := range rawSeasons {
		if sItem.SeasonNumber < 0 {
			continue
		}
		summary := TMDBSeasonSummary{
			SeasonNumber: sItem.SeasonNumber,
			Name:         sItem.Name,
			EpisodeCount: sItem.EpisodeCount,
			AirDate:      sItem.AirDate,
		}
		if sItem.SeasonNumber == 0 {
			if sItem.EpisodeCount > 0 {
				cp := summary
				special = &cp
			}
			continue
		}
		regular = append(regular, summary)
	}
	sort.Slice(regular, func(i, j int) bool {
		return regular[i].SeasonNumber < regular[j].SeasonNumber
	})
	seasons := make([]TMDBSeasonSummary, 0, len(regular)+1)
	seasons = append(seasons, regular...)
	if special != nil {
		seasons = append(seasons, *special)
	}

	target := requestedSeason
	if target < 0 {
		target = maxInt(subSeason, 1)
	}
	valid := make(map[int]bool, len(seasons))
	for _, sItem := range seasons {
		valid[sItem.SeasonNumber] = true
	}
	if len(valid) > 0 {
		if valid[target] {
			return seasons, target, 0
		}
		if len(regular) > 0 {
			if target > 0 {
				return seasons, regular[0].SeasonNumber, target
			}
			return seasons, regular[0].SeasonNumber, 0
		}
		return seasons, seasons[0].SeasonNumber, 0
	}
	return seasons, target, 0
}

// GetTMDBEpisodes loads all TMDB seasons summary and episodes for a chosen season.
// requestedSeason < 0 defaults to sub.Season; requestedSeason == 0 explicitly inspects Specials (S00).
func (s *Service) GetTMDBEpisodes(ctx context.Context, subID string, requestedSeason int, forceRefresh bool) (TMDBEpisodesResponse, error) {
	sub, err := s.GetSubscription(ctx, subID)
	if err != nil {
		return TMDBEpisodesResponse{}, err
	}
	if sub.TMDBID <= 0 {
		return TMDBEpisodesResponse{}, errors.New("该订阅尚未关联 TMDB ID，请先重新刮削 TMDB")
	}
	if s.recognizer == nil {
		return TMDBEpisodesResponse{}, errors.New("识别服务未初始化")
	}
	tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return TMDBEpisodesResponse{}, errors.New("尚未配置 TMDB API Key")
	}
	if forceRefresh {
		s.recognizer.TMDB().ClearSeasonCache(sub.TMDBID)
	}
	info, err := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeTV, sub.TMDBID)
	if err != nil {
		return TMDBEpisodesResponse{}, err
	}
	seasons, viewSeason, fallbackFrom := normalizeTMDBSeasonsAndResolve(info.Seasons, requestedSeason, sub.Season)
	detail, err := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, sub.TMDBID, viewSeason)
	if err != nil {
		return TMDBEpisodesResponse{}, err
	}
	rows := make([]TMDBEpisodeTableRow, 0, len(detail.Episodes))
	for _, ep := range detail.Episodes {
		rows = append(rows, TMDBEpisodeTableRow{
			EpisodeNumber: ep.EpisodeNumber,
			Name:          ep.Name,
			AirDate:       ep.AirDate,
		})
	}
	return TMDBEpisodesResponse{
		TMDBID:             sub.TMDBID,
		ShowName:           firstNonEmpty(info.Title, sub.Name),
		ViewedSeason:       viewSeason,
		CurrentSeason:      maxInt(sub.Season, 1),
		FallbackFromSeason: fallbackFrom,
		Seasons:            seasons,
		Episodes:           rows,
	}, nil
}

// CheckMissing compares TMDB season episodes vs Mikan downloaded episodes vs Emby/Jellyfin library episodes.
// Optional requestedSeason (< 0 or omitted = sub.Season; == 0 = Specials S00) allows inspecting any season.
func (s *Service) CheckMissing(ctx context.Context, id string, requestedSeason ...int) (MissingReport, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MissingReport{}, err
	}
	subSeason := maxInt(sub.Season, 1)
	reqSeason := -1
	if len(requestedSeason) > 0 && requestedSeason[0] >= 0 {
		reqSeason = requestedSeason[0]
	}
	season := subSeason
	if reqSeason >= 0 {
		season = reqSeason
	}

	report := MissingReport{
		SubID:                  sub.ID,
		TMDBID:                 sub.TMDBID,
		Season:                 season,
		SubscribedSeason:       subSeason,
		TotalEpisodes:          sub.TotalEpisodes,
		MissingEpisodes:        []int{},
		LibraryMissingEpisodes: []int{},
		Episodes:               []EpisodeStatus{},
	}

	var tmdbEps []recognizer.SeasonEpisodeInfo
	fallbackFrom := 0
	if sub.TMDBID > 0 && s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			if info, ierr := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeTV, sub.TMDBID); ierr == nil && info != nil {
				_, resolvedSeason, fb := normalizeTMDBSeasonsAndResolve(info.Seasons, reqSeason, subSeason)
				season = resolvedSeason
				fallbackFrom = fb
				report.Season = season
				report.FallbackFromSeason = fallbackFrom
				if fallbackFrom > 0 {
					report.Warning = fmt.Sprintf("TMDB 暂无第 %d 季，已自动切换显示第 %d 季分集", fallbackFrom, season)
				}
			}
			if detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, sub.TMDBID, season); derr == nil && detail != nil {
				tmdbEps = detail.Episodes
				if detail.TotalEpisodes > 0 {
					report.TotalEpisodes = detail.TotalEpisodes
				}
			} else if derr != nil {
				report.Warning = fmt.Sprintf("拉取 TMDB 剧集列表失败：%v", derr)
			}
		} else {
			report.Warning = "尚未配置 TMDB API Key，无法自动拉取分集日历"
		}
	} else if sub.TMDBID <= 0 {
		report.Warning = "该番剧尚未绑定 TMDB ID，请点击「重新识别 TMDB」以启用逐集缺失检测"
	}

	libSet := make(map[int]bool)
	if s.media != nil {
		libCheck := s.media.CheckSeriesSeason(ctx, sub.TMDBID, sub.Name, sub.Year, season)
		report.MediaOnline = libCheck.Online
		report.LibraryPlayURL = libCheck.PlayURL
		for _, ep := range libCheck.Episodes {
			libSet[ep] = true
		}
	}

	dlSet := make(map[int]bool)
	addDownloadedKeys := func(keys []string) {
		for _, key := range keys {
			if sea, ep := parseCanonicalEpKey(key); ep > 0 && sea == season {
				dlSet[ep] = true
			}
		}
	}
	addDownloadedKeys(sub.DownloadedEpisodes)
	if sub.TMDBID > 0 {
		if allSubs, lerr := s.ListSubscriptions(ctx); lerr == nil {
			for _, other := range allSubs {
				if other.ID == sub.ID || other.TMDBID != sub.TMDBID {
					continue
				}
				addDownloadedKeys(other.DownloadedEpisodes)
			}
		}
	}

	today := time.Now().Format("2006-01-02")
	startEp := maxInt(sub.StartEpisode, 1)
	if len(tmdbEps) > 0 {
		for _, tep := range tmdbEps {
			epNum := tep.EpisodeNumber
			aired := tep.AirDate == "" || tep.AirDate <= today
			inLib := libSet[epNum]
			downloaded := dlSet[epNum]
			belowStart := (season == subSeason || fallbackFrom > 0) && epNum < startEp
			missing := aired && !inLib && !downloaded && !belowStart
			if aired {
				report.AiredEpisodes++
				if !inLib && !belowStart {
					report.LibraryMissingEpisodes = append(report.LibraryMissingEpisodes, epNum)
				}
			}
			if downloaded {
				report.DownloadedCount++
			}
			if inLib {
				report.LibraryCount++
			}
			if missing {
				report.MissingEpisodes = append(report.MissingEpisodes, epNum)
			}
			report.Episodes = append(report.Episodes, EpisodeStatus{
				EpisodeNumber: epNum,
				Key:           FormatEpisodeKey(season, epNum),
				Name:          tep.Name,
				AirDate:       tep.AirDate,
				Aired:         aired,
				Downloaded:    downloaded,
				InLibrary:     inLib,
				Missing:       missing,
			})
		}
		return report, nil
	}

	// Fallback when TMDB episodes aren't available: build synthetic slots up to max(TotalEpisodes, maxEpSeen).
	maxSlot := report.TotalEpisodes
	for ep := range dlSet {
		if ep > maxSlot {
			maxSlot = ep
		}
	}
	for ep := range libSet {
		if ep > maxSlot {
			maxSlot = ep
		}
	}
	if maxSlot > 200 {
		maxSlot = 200
	}
	report.TotalEpisodes = maxSlot
	report.AiredEpisodes = maxSlot
	for epNum := 1; epNum <= maxSlot; epNum++ {
		inLib := libSet[epNum]
		downloaded := dlSet[epNum]
		belowStart := (season == subSeason || fallbackFrom > 0) && epNum < startEp
		missing := !inLib && !downloaded && !belowStart
		if downloaded {
			report.DownloadedCount++
		}
		if inLib {
			report.LibraryCount++
		}
		if !inLib && !belowStart {
			report.LibraryMissingEpisodes = append(report.LibraryMissingEpisodes, epNum)
		}
		if missing {
			report.MissingEpisodes = append(report.MissingEpisodes, epNum)
		}
		report.Episodes = append(report.Episodes, EpisodeStatus{
			EpisodeNumber: epNum,
			Key:           FormatEpisodeKey(season, epNum),
			Name:          fmt.Sprintf("第 %d 集", epNum),
			Aired:         true,
			Downloaded:    downloaded,
			InLibrary:     inLib,
			Missing:       missing,
		})
	}
	return report, nil
}

// ListHistory returns archived completed Mikan subscriptions.
func (s *Service) ListHistory(ctx context.Context, limit int) ([]HistoryItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, sub_id, bangumi_id, subgroup_id, name, year, season, tmdb_id,
		       subgroup_name, rss_url, bangumi_url, poster_url, overview,
		       total_episodes, downloaded_count, quick_includes_json, custom_include, custom_exclude, finished_at
		FROM mikan_history
		ORDER BY finished_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []HistoryItem{}
	for rows.Next() {
		var it HistoryItem
		var qiJSON string
		if err := rows.Scan(
			&it.ID, &it.SubID, &it.BangumiID, &it.SubgroupID, &it.Name, &it.Year, &it.Season, &it.TMDBID,
			&it.SubgroupName, &it.RSSURL, &it.BangumiURL, &it.PosterURL, &it.Overview,
			&it.TotalEpisodes, &it.DownloadedCount, &qiJSON, &it.CustomInclude, &it.CustomExclude, &it.FinishedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(qiJSON), &it.QuickIncludes)
		if it.QuickIncludes == nil {
			it.QuickIncludes = []string{}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// DeleteHistory removes one Mikan history item by ID.
func (s *Service) DeleteHistory(ctx context.Context, id string) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM mikan_history WHERE id = ?`, strings.TrimSpace(id))
	return err
}

// ResubscribeHistory restores an archived Mikan history entry back to active subscriptions.
func (s *Service) ResubscribeHistory(ctx context.Context, histID string) (Subscription, error) {
	var it HistoryItem
	var qiJSON string
	err := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, sub_id, bangumi_id, subgroup_id, name, year, season, tmdb_id,
		       subgroup_name, rss_url, bangumi_url, poster_url, overview,
		       total_episodes, downloaded_count, quick_includes_json, custom_include, custom_exclude, finished_at
		FROM mikan_history WHERE id = ?`, strings.TrimSpace(histID)).Scan(
		&it.ID, &it.SubID, &it.BangumiID, &it.SubgroupID, &it.Name, &it.Year, &it.Season, &it.TMDBID,
		&it.SubgroupName, &it.RSSURL, &it.BangumiURL, &it.PosterURL, &it.Overview,
		&it.TotalEpisodes, &it.DownloadedCount, &qiJSON, &it.CustomInclude, &it.CustomExclude, &it.FinishedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Subscription{}, errors.New("未找到该历史记录")
		}
		return Subscription{}, err
	}
	_ = json.Unmarshal([]byte(qiJSON), &it.QuickIncludes)
	sub, _, err := s.CreateOrPush(ctx, Subscription{
		BangumiID:     it.BangumiID,
		SubgroupID:    it.SubgroupID,
		Name:          it.Name,
		RawName:       it.Name,
		SubgroupName:  it.SubgroupName,
		RSSURL:        it.RSSURL,
		BangumiURL:    it.BangumiURL,
		TMDBID:        it.TMDBID,
		Year:          it.Year,
		Season:        maxInt(it.Season, 1),
		PosterURL:     it.PosterURL,
		Overview:      it.Overview,
		TotalEpisodes: it.TotalEpisodes,
		QuickIncludes: it.QuickIncludes,
		CustomInclude: it.CustomInclude,
		CustomExclude: it.CustomExclude,
		AutoComplete:  true,
	})
	if err != nil {
		return Subscription{}, err
	}
	_ = s.DeleteHistory(ctx, it.ID)
	return sub, nil
}

// RunDueChecks inspects all enabled Mikan subscriptions whose interval has elapsed.
func (s *Service) RunDueChecks(ctx context.Context) int {
	s.schedMu.Lock()
	s.lastRunAt = time.Now()
	s.schedMu.Unlock()
	defaults, _ := s.GetDefaultSettings(ctx)
	subs, err := s.ListSubscriptions(ctx)
	if err != nil {
		return 0
	}
	now := time.Now()
	checked := 0
	for _, sub := range subs {
		if ctx.Err() != nil {
			break
		}
		if !sub.Enabled {
			continue
		}
		interval := sub.IntervalMinutes
		if defaults.GlobalIntervalEnable && defaults.IntervalMinutes > 0 {
			interval = defaults.IntervalMinutes
		}
		if interval <= 0 {
			interval = defaultIntervalMins
		}
		if sub.LastCheckAt != "" {
			if t, perr := time.Parse(time.RFC3339, sub.LastCheckAt); perr == nil {
				if now.Sub(t) < time.Duration(interval)*time.Minute {
					continue
				}
			}
		}
		checked++
		if _, err := s.CheckOne(ctx, sub.ID); err != nil {
			slog.Warn("mikan scheduled check error", "sub", sub.Name, "err", err)
		}
	}
	s.RunDueAccountSync(ctx)
	return checked
}

// StartScheduler periodically runs due Mikan subscription checks until ctx is cancelled.
func (s *Service) StartScheduler(ctx context.Context) {
	s.schedMu.Lock()
	s.nextRunAt = time.Now().Add(5 * time.Minute)
	s.schedMu.Unlock()
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.schedMu.Lock()
				s.nextRunAt = time.Now().Add(5 * time.Minute)
				s.schedMu.Unlock()
				s.RunDueChecks(ctx)
			}
		}
	}()
}

func detectSplitCourPart(samples ...string) int {
	for _, s := range samples {
		if p := recognizer.ExtractCourPartNumber(s); p >= 2 {
			return p
		}
	}
	return 0
}

func (s *Service) recognizeMikanQueries(ctx context.Context, primaryName, rawName, sampleTitle string) (recognizer.RecognizeResult, int) {
	localParsed := recognizer.ParseFilename(firstNonEmpty(primaryName, rawName), nil)
	detectedSeason := 0
	if localParsed.HasSeason() && localParsed.SeasonNumber() > 0 {
		detectedSeason = localParsed.SeasonNumber()
	}

	var queries []string
	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		for _, ex := range queries {
			if strings.EqualFold(ex, q) {
				return
			}
		}
		queries = append(queries, q)
	}
	addQuery(primaryName)
	addQuery(rawName)
	if localParsed.Title != "" {
		addQuery(localParsed.Title)
	}
	addQuery(sampleTitle)

	var lastRes recognizer.RecognizeResult
	for _, q := range queries {
		res := s.recognizer.Recognize(ctx, q, 0, recognizer.MediaTypeTV)
		lastRes = res
		if res.TMDB != nil {
			return res, detectedSeason
		}
	}
	return lastRes, detectedSeason
}

func (s *Service) maybeInferSplitCourStartEpisode(ctx context.Context, sub *Subscription, mappedSameSeasonEps []int, sampleTitles []string, persist bool) {
	if sub == nil || sub.StartEpisode > 1 || sub.TMDBID <= 0 || sub.DisableOffset || len(mappedSameSeasonEps) == 0 {
		return
	}
	minEp := 0
	for _, ep := range mappedSameSeasonEps {
		if ep > 0 && (minEp == 0 || ep < minEp) {
			minEp = ep
		}
	}
	if minEp <= 1 {
		return
	}
	if sub.TotalEpisodes > 0 && minEp > sub.TotalEpisodes {
		return
	}
	// Never bump start_episode if user already has downloaded episodes below minEp.
	for _, key := range sub.DownloadedEpisodes {
		if _, ep := parseCanonicalEpKey(key); ep > 0 && ep < minEp {
			return
		}
	}

	confirmed := detectSplitCourPart(append([]string{sub.RawName, sub.Name}, sampleTitles...)...) >= 2
	if !confirmed && s.recognizer != nil {
		tmdbKey, tmdbProxy := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			if detail, err := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, tmdbProxy, sub.TMDBID, maxInt(sub.Season, 1)); err == nil && detail != nil {
				if recognizer.HasAirDateGapAtEpisode(detail.Episodes, minEp) {
					confirmed = true
				}
			}
		}
	}
	if !confirmed {
		return
	}
	sub.StartEpisode = minEp
	slog.Info("mikan split-cour start_episode auto-inferred", "sub", sub.Name, "season", sub.Season, "start_episode", minEp)
	if persist && sub.ID != "" && s.db != nil {
		now := time.Now().Format(time.RFC3339)
		_, _ = s.db.SQL().ExecContext(ctx, `UPDATE mikan_subscriptions SET start_episode = ?, updated_at = ? WHERE id = ?`, minEp, now, sub.ID)
	}
}

func (s *Service) enrichInitialMetadata(ctx context.Context, sub *Subscription, defaults DefaultSettings) {
	proxyURL := s.effectiveProxy(ctx, defaults)
	targetURL := ResolveRSSURL(sub.RSSURL, defaults.MikanDomain)
	var feed *rss.Feed
	sampleTitle := ""
	if fetched, err := rss.FetchXML(ctx, targetURL, proxyURL); err == nil {
		feed = &fetched
		if len(feed.Items) > 0 {
			sampleTitle = strings.TrimSpace(feed.Items[0].Title)
			if sub.SubgroupName == "" {
				sub.SubgroupName = ExtractSubgroupHint(sampleTitle)
			}
		}
		if (sub.Name == "" || sub.Name == "未命名番剧") && feed.Title != "" {
			cleaned := strings.TrimSpace(strings.TrimPrefix(feed.Title, "Mikan Project -"))
			if cleaned != "" {
				sub.Name = cleaned
				sub.RawName = cleaned
			}
		}
	}

	// Preserve locally detected season (e.g. "第二季" -> S02) even when TMDB lookup is unavailable or fails.
	localParsed := recognizer.ParseFilename(firstNonEmpty(sub.Name, sub.RawName), nil)
	if localParsed.HasSeason() && localParsed.SeasonNumber() > 0 {
		sub.Season = localParsed.SeasonNumber()
	}

	if s.recognizer == nil {
		return
	}
	tmdbKey, tmdbProxy := s.recognizer.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return
	}
	res, fallbackSeason := s.recognizeMikanQueries(ctx, sub.Name, sub.RawName, sampleTitle)
	if res.TMDB == nil {
		return
	}
	info := res.TMDB
	sub.TMDBID = info.ID
	if info.Title != "" {
		sub.Name = info.Title
	}
	if info.Year != "" {
		sub.Year = info.Year
	}
	if res.Parsed.HasSeason() && res.Parsed.SeasonNumber() > 0 {
		sub.Season = res.Parsed.SeasonNumber()
	} else if fallbackSeason > 0 {
		sub.Season = fallbackSeason
	}
	if info.Overview != "" {
		sub.Overview = info.Overview
	}
	if info.PosterPath != "" {
		sub.PosterURL = tmdbPosterProxyURL(info.PosterPath)
	}
	if info.BackdropPath != "" {
		sub.BackdropURL = tmdbPosterProxyURL(info.BackdropPath)
	}
	var seasonDetail *recognizer.SeasonDetail
	if detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, tmdbProxy, info.ID, sub.Season); derr == nil && detail != nil {
		seasonDetail = detail
		if detail.TotalEpisodes > 0 {
			sub.TotalEpisodes = detail.TotalEpisodes
		}
		if detail.PosterPath != "" {
			sub.PosterURL = tmdbPosterProxyURL(detail.PosterPath)
		}
		if wd := parseWeekday(detail.AirDate); wd >= 0 {
			sub.AirWeekday = wd
		}
	}
	if sub.AirWeekday < 0 {
		if wd := parseWeekday(info.ReleaseDate); wd >= 0 {
			sub.AirWeekday = wd
		}
	}
	if !sub.ManualTotalEpisodes {
		sub.TMDBEpCheckCount = 1
		sub.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
	}

	// Auto-infer StartEpisode for split-cour / Part 2 subscriptions (e.g. Season 2 Part 2 starting at E13 of 24).
	if sub.StartEpisode <= 1 && !sub.DisableOffset {
		courPart := detectSplitCourPart(sub.RawName, sub.Name, sampleTitle)
		if courPart >= 2 && seasonDetail != nil {
			if gapOffset := recognizer.InferOffsetFromAirDateGaps(seasonDetail.Episodes, courPart); gapOffset > 0 {
				sub.StartEpisode = gapOffset + 1
			}
		}
		if sub.StartEpisode <= 1 && feed != nil && len(feed.Items) > 0 {
			targetSeason := maxInt(sub.Season, 1)
			var mappedEps []int
			var titles []string
			feedBatch := buildFeedBatchStats(feed.Items, sub.Season)
			for _, it := range feed.Items {
				if IsRecapEpisode(it.Title) {
					continue
				}
				sea, ep := ExtractEpisode(it.Title, sub.Season)
				adjSea, adjEp := s.applyEpisodeOffset(ctx, sub, sea, ep, feedBatch)
				if adjSea == targetSeason && adjEp > 0 {
					mappedEps = append(mappedEps, adjEp)
					if len(titles) < 3 {
						titles = append(titles, it.Title)
					}
				}
			}
			s.maybeInferSplitCourStartEpisode(ctx, sub, mappedEps, titles, false)
		}
	}
}

func (s *Service) maybeRefreshTotalEpisodes(ctx context.Context, sub *Subscription) {
	if sub.ManualTotalEpisodes || sub.TMDBID <= 0 || s.recognizer == nil {
		return
	}
	if sub.TMDBEpCheckCount >= maxTMDBEpChecks && sub.TotalEpisodes > 0 {
		return
	}
	nowTS := time.Now().Unix()
	if sub.TotalEpisodes > 0 && sub.NextTMDBEpCheckTS > nowTS {
		return
	}
	tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return
	}
	s.recognizer.TMDB().ClearSeasonCache(sub.TMDBID)
	detail, err := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, sub.TMDBID, maxInt(sub.Season, 1))
	if err != nil || detail == nil {
		return
	}
	if detail.TotalEpisodes > 0 {
		sub.TotalEpisodes = detail.TotalEpisodes
	}
	sub.TMDBEpCheckCount++
	if sub.TMDBEpCheckCount < maxTMDBEpChecks {
		sub.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
	} else {
		sub.NextTMDBEpCheckTS = 0
	}
	_ = s.saveSubscription(ctx, *sub)
}

func (s *Service) shouldAutoComplete(sub Subscription, defaults DefaultSettings) bool {
	if !sub.Enabled || !sub.AutoComplete || !defaults.AutoComplete {
		return false
	}
	if sub.TotalEpisodes <= 0 {
		return false
	}
	startEp := maxInt(sub.StartEpisode, 1)
	needed := sub.TotalEpisodes - startEp + 1
	if needed <= 0 {
		return false
	}
	inRange := 0
	for _, key := range sub.DownloadedEpisodes {
		if _, ep := parseCanonicalEpKey(key); ep >= startEp && ep <= sub.TotalEpisodes {
			inRange++
		}
	}
	if inRange < needed {
		return false
	}
	// Guard against week-1 TMDB placeholders with only 1-2 episodes until checked 3 times.
	if !sub.ManualTotalEpisodes && sub.TotalEpisodes < 3 && sub.TMDBEpCheckCount < maxTMDBEpChecks {
		return false
	}
	return true
}

func (s *Service) archiveCompleted(ctx context.Context, sub Subscription) error {
	histID := "mh_" + randomHex(6)
	qiJSON, _ := json.Marshal(sub.QuickIncludes)
	now := time.Now().Format(time.RFC3339)

	tx, err := s.db.SQL().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO mikan_history (
			id, sub_id, bangumi_id, subgroup_id, name, year, season, tmdb_id,
			subgroup_name, rss_url, bangumi_url, poster_url, overview,
			total_episodes, downloaded_count, quick_includes_json, custom_include, custom_exclude, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		histID, sub.ID, sub.BangumiID, sub.SubgroupID, sub.Name, sub.Year, sub.Season, sub.TMDBID,
		sub.SubgroupName, sub.RSSURL, sub.BangumiURL, sub.PosterURL, sub.Overview,
		sub.TotalEpisodes, len(sub.DownloadedEpisodes), string(qiJSON), sub.CustomInclude, sub.CustomExclude, now,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mikan_subscriptions WHERE id = ?`, sub.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) effectiveProxy(ctx context.Context, defaults DefaultSettings) string {
	if !defaults.UseProxy || s.recognizer == nil {
		return ""
	}
	_, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
	return proxyURL
}

func (s *Service) insertSubscription(ctx context.Context, sub Subscription) error {
	normalizeCollections(&sub)
	qiJSON, _ := json.Marshal(sub.QuickIncludes)
	dlEncJSON, _ := json.Marshal(sub.DownloadedEnclosures)
	dlEpJSON, _ := json.Marshal(sub.DownloadedEpisodes)
	epVerJSON, _ := json.Marshal(sub.EpisodeVersions)
	failJSON, _ := json.Marshal(sub.FailedEnclosures)
	cachedOffJSON := ""
	if sub.CachedEpOffset != nil {
		if raw, err := json.Marshal(sub.CachedEpOffset); err == nil {
			cachedOffJSON = string(raw)
		}
	}

	_, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO mikan_subscriptions (
			id, bangumi_id, subgroup_id, name, raw_name, subgroup_name, rss_url, bangumi_url,
			tmdb_id, year, season, poster_url, backdrop_url, overview, air_weekday,
			start_episode, total_episodes, manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
			auto_complete, disable_offset, skip_no_episode, offset_value, hidden, cached_ep_offset_json, enabled, interval_minutes,
			quick_includes_json, custom_include, custom_exclude, save_path, category, tags, downloader_id,
			downloaded_enclosures_json, downloaded_episodes_json, episode_versions_json, failed_enclosures_json,
			download_count, last_check_at, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.ID, sub.BangumiID, sub.SubgroupID, sub.Name, sub.RawName, sub.SubgroupName, sub.RSSURL, sub.BangumiURL,
		sub.TMDBID, sub.Year, sub.Season, sub.PosterURL, sub.BackdropURL, sub.Overview, sub.AirWeekday,
		maxInt(sub.StartEpisode, 1), sub.TotalEpisodes, boolToInt(sub.ManualTotalEpisodes), sub.TMDBEpCheckCount, sub.NextTMDBEpCheckTS,
		boolToInt(sub.AutoComplete), boolToInt(sub.DisableOffset), boolToInt(sub.SkipNoEpisode), sub.OffsetValue, boolToInt(sub.Hidden), cachedOffJSON, boolToInt(sub.Enabled), sub.IntervalMinutes,
		string(qiJSON), sub.CustomInclude, sub.CustomExclude, sub.SavePath, sub.Category, sub.Tags, strings.TrimSpace(sub.DownloaderID),
		string(dlEncJSON), string(dlEpJSON), string(epVerJSON), string(failJSON),
		sub.DownloadCount, sub.LastCheckAt, sub.LastError, sub.CreatedAt, sub.UpdatedAt,
	)
	return err
}

func (s *Service) saveSubscription(ctx context.Context, sub Subscription) error {
	normalizeCollections(&sub)
	qiJSON, _ := json.Marshal(sub.QuickIncludes)
	dlEncJSON, _ := json.Marshal(sub.DownloadedEnclosures)
	dlEpJSON, _ := json.Marshal(sub.DownloadedEpisodes)
	epVerJSON, _ := json.Marshal(sub.EpisodeVersions)
	failJSON, _ := json.Marshal(sub.FailedEnclosures)
	cachedOffJSON := ""
	if sub.CachedEpOffset != nil {
		if raw, err := json.Marshal(sub.CachedEpOffset); err == nil {
			cachedOffJSON = string(raw)
		}
	}

	_, err := s.db.SQL().ExecContext(ctx, `
		UPDATE mikan_subscriptions SET
			bangumi_id=?, subgroup_id=?, name=?, raw_name=?, subgroup_name=?, rss_url=?, bangumi_url=?,
			tmdb_id=?, year=?, season=?, poster_url=?, backdrop_url=?, overview=?, air_weekday=?,
			start_episode=?, total_episodes=?, manual_total_episodes=?, tmdb_ep_check_count=?, next_tmdb_ep_check_ts=?,
			auto_complete=?, disable_offset=?, skip_no_episode=?, offset_value=?, hidden=?, cached_ep_offset_json=?, enabled=?, interval_minutes=?,
			quick_includes_json=?, custom_include=?, custom_exclude=?, save_path=?, category=?, tags=?, downloader_id=?,
			downloaded_enclosures_json=?, downloaded_episodes_json=?, episode_versions_json=?, failed_enclosures_json=?,
			download_count=?, last_check_at=?, last_error=?, updated_at=?
		WHERE id = ?`,
		sub.BangumiID, sub.SubgroupID, sub.Name, sub.RawName, sub.SubgroupName, sub.RSSURL, sub.BangumiURL,
		sub.TMDBID, sub.Year, sub.Season, sub.PosterURL, sub.BackdropURL, sub.Overview, sub.AirWeekday,
		maxInt(sub.StartEpisode, 1), sub.TotalEpisodes, boolToInt(sub.ManualTotalEpisodes), sub.TMDBEpCheckCount, sub.NextTMDBEpCheckTS,
		boolToInt(sub.AutoComplete), boolToInt(sub.DisableOffset), boolToInt(sub.SkipNoEpisode), sub.OffsetValue, boolToInt(sub.Hidden), cachedOffJSON, boolToInt(sub.Enabled), sub.IntervalMinutes,
		string(qiJSON), sub.CustomInclude, sub.CustomExclude, sub.SavePath, sub.Category, sub.Tags, strings.TrimSpace(sub.DownloaderID),
		string(dlEncJSON), string(dlEpJSON), string(epVerJSON), string(failJSON),
		sub.DownloadCount, sub.LastCheckAt, sub.LastError, sub.UpdatedAt, sub.ID,
	)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSubscription(r rowScanner) (Subscription, error) {
	var sub Subscription
	var manualTotal, autoComplete, disableOffset, skipNoEpisode, hidden, enabled int
	var cachedOffJSON, qiJSON, dlEncJSON, dlEpJSON, epVerJSON, failJSON string
	err := r.Scan(
		&sub.ID, &sub.BangumiID, &sub.SubgroupID, &sub.Name, &sub.RawName, &sub.SubgroupName, &sub.RSSURL, &sub.BangumiURL,
		&sub.TMDBID, &sub.Year, &sub.Season, &sub.PosterURL, &sub.BackdropURL, &sub.Overview, &sub.AirWeekday,
		&sub.StartEpisode, &sub.TotalEpisodes, &manualTotal, &sub.TMDBEpCheckCount, &sub.NextTMDBEpCheckTS,
		&autoComplete, &disableOffset, &skipNoEpisode, &sub.OffsetValue, &hidden, &cachedOffJSON, &enabled, &sub.IntervalMinutes,
		&qiJSON, &sub.CustomInclude, &sub.CustomExclude, &sub.SavePath, &sub.Category, &sub.Tags, &sub.DownloaderID,
		&dlEncJSON, &dlEpJSON, &epVerJSON, &failJSON,
		&sub.DownloadCount, &sub.LastCheckAt, &sub.LastError, &sub.CreatedAt, &sub.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Subscription{}, errors.New("未找到该 Mikan 订阅")
		}
		return Subscription{}, err
	}
	if sub.StartEpisode < 1 {
		sub.StartEpisode = 1
	}
	sub.ManualTotalEpisodes = manualTotal == 1
	sub.AutoComplete = autoComplete == 1
	sub.DisableOffset = disableOffset == 1
	sub.SkipNoEpisode = skipNoEpisode == 1
	sub.Hidden = hidden == 1
	sub.Enabled = enabled == 1
	sub.SubgroupName = SanitizeSubgroupName(sub.SubgroupName)
	if strings.TrimSpace(cachedOffJSON) != "" {
		var co CachedEpOffset
		if json.Unmarshal([]byte(cachedOffJSON), &co) == nil {
			sub.CachedEpOffset = &co
		}
	}
	_ = json.Unmarshal([]byte(qiJSON), &sub.QuickIncludes)
	_ = json.Unmarshal([]byte(dlEncJSON), &sub.DownloadedEnclosures)
	_ = json.Unmarshal([]byte(dlEpJSON), &sub.DownloadedEpisodes)
	_ = json.Unmarshal([]byte(epVerJSON), &sub.EpisodeVersions)
	_ = json.Unmarshal([]byte(failJSON), &sub.FailedEnclosures)
	normalizeCollections(&sub)
	return sub, nil
}

func normalizeCollections(sub *Subscription) {
	if sub.QuickIncludes == nil {
		sub.QuickIncludes = []string{}
	}
	if sub.DownloadedEnclosures == nil {
		sub.DownloadedEnclosures = []string{}
	}
	if sub.DownloadedEpisodes == nil {
		sub.DownloadedEpisodes = []string{}
	}
	if sub.EpisodeVersions == nil {
		sub.EpisodeVersions = make(map[string]int)
	}
	if sub.FailedEnclosures == nil {
		sub.FailedEnclosures = make(map[string]int)
	}
}

func tmdbPosterProxyURL(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "/api/") {
		return path
	}
	return "/api/media/tmdb-image?path=" + url.QueryEscape(path)
}

func parseWeekday(dateStr string) int {
	dateStr = strings.TrimSpace(dateStr)
	if len(dateStr) < 10 {
		return -1
	}
	t, err := time.Parse("2006-01-02", dateStr[:10])
	if err != nil {
		return -1
	}
	return int(t.Weekday())
}

func parseCanonicalEpKey(key string) (int, int) {
	key = strings.ToUpper(strings.TrimSpace(key))
	if !strings.HasPrefix(key, "S") {
		return 0, 0
	}
	idx := strings.Index(key, "E")
	if idx <= 1 {
		return 0, 0
	}
	sea, _ := strconv.Atoi(key[1:idx])
	epStr := key[idx+1:]
	if dash := strings.Index(epStr, "-"); dash > 0 {
		epStr = epStr[:dash]
	}
	ep, _ := strconv.Atoi(epStr)
	return sea, ep
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func toSet(items []string) map[string]struct{} {
	m := make(map[string]struct{}, len(items))
	for _, s := range items {
		m[s] = struct{}{}
	}
	return m
}

func appendUniqueCap(slice []string, val string, capLen int) []string {
	if !containsStr(slice, val) {
		slice = append(slice, val)
	}
	if len(slice) > capLen {
		slice = slice[len(slice)-capLen:]
	}
	return slice
}

func containsStr(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}

func removeStr(slice []string, target string) []string {
	out := make([]string, 0, len(slice))
	for _, s := range slice {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
