package subscribe

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/indexer"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/rss"
)

const (
	defaultIntervalMins  = 120
	maxTMDBEpChecks      = 3
	tmdbEpCheckInterval  = 6 * 24 * time.Hour
	maxRSSHistoryRecords = 2000
)

// Service manages movie/TV subscriptions, TMDB matching for manual subscribe, and custom RSS polling.
type Service struct {
	db         *db.DB
	recognizer *recognizer.Service
	downloader *downloader.Service
	media      *media.Service
	indexer    *indexer.Service
	mu           sync.Mutex
	schedMu      sync.Mutex
	previewMu    sync.Mutex
	previewCache map[int64]cachedIndexerPreview
	notifyFn     func(ctx context.Context, msg notify.Message)
	lastRunAt    time.Time
	nextRunAt    time.Time
}

// SetIndexer attaches the builtin public indexer service for automatic movie/TV search fallback.
func (s *Service) SetIndexer(idx *indexer.Service) {
	s.indexer = idx
}

// SetNotifier registers an optional callback for RSS download push notifications.
func (s *Service) SetNotifier(fn func(ctx context.Context, msg notify.Message)) {
	s.schedMu.Lock()
	s.notifyFn = fn
	s.schedMu.Unlock()
}

// SchedulerStats returns timestamps for the last and next subscribe/RSS scheduler tick.
func (s *Service) SchedulerStats() (lastRun, nextRun time.Time) {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	return s.lastRunAt, s.nextRunAt
}

// NewService creates a subscribe Service.
func NewService(database *db.DB, rec *recognizer.Service, dl *downloader.Service, med *media.Service) *Service {
	return &Service{
		db:         database,
		recognizer: rec,
		downloader: dl,
		media:      med,
	}
}

// SearchToSubscribe queries TMDB candidates and annotates whether each item already exists in Emby/Jellyfin or subscriptions.
func (s *Service) SearchToSubscribe(ctx context.Context, query, mediaType string) ([]SearchCandidate, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []SearchCandidate{}, nil
	}
	if s.recognizer == nil {
		return nil, errors.New("识别服务未初始化")
	}
	tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
	if strings.TrimSpace(tmdbKey) == "" {
		return nil, errors.New("请先在系统设置中配置 TMDB API Key")
	}

	var cands []recognizer.TMDBCandidate
	var err error
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "movie":
		cands, err = s.recognizer.TMDB().SearchMovies(ctx, tmdbKey, proxyURL, query, "")
	case "tv":
		cands, err = s.recognizer.TMDB().SearchTV(ctx, tmdbKey, proxyURL, query, "")
	default:
		cands, err = s.recognizer.TMDB().SearchMulti(ctx, tmdbKey, proxyURL, query)
	}
	if err != nil {
		return nil, err
	}

	subs, _ := s.ListSubscriptions(ctx, "")
	subByTMDB := make(map[string]bool)
	for _, sub := range subs {
		if sub.TMDBID > 0 && sub.State != "completed" {
			subByTMDB[fmt.Sprintf("%s:%d", sub.MediaType, sub.TMDBID)] = true
		}
	}

	limit := len(cands)
	if limit > 12 {
		limit = 12
	}
	out := make([]SearchCandidate, limit)
	var wg sync.WaitGroup
	for i := 0; i < limit; i++ {
		c := cands[i]
		mt := "tv"
		if c.Type == recognizer.MediaTypeMovie {
			mt = "movie"
		}
		sc := SearchCandidate{
			ID:            c.ID,
			MediaType:     mt,
			Title:         c.Title,
			OriginalTitle: c.OriginalTitle,
			Year:          c.Year,
			Overview:      c.Overview,
			Subscribed:    subByTMDB[fmt.Sprintf("%s:%d", mt, c.ID)],
		}
		out[i] = sc
		wg.Add(1)
		go func(idx int, cand recognizer.TMDBCandidate, mType string) {
			defer wg.Done()
			if detail, derr := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, cand.Type, cand.ID); derr == nil && detail != nil {
				if detail.PosterPath != "" {
					out[idx].PosterURL = "/api/media/tmdb-image?path=" + url.QueryEscape(detail.PosterPath)
				}
				if out[idx].Overview == "" {
					out[idx].Overview = detail.Overview
				}
			}
			if s.media != nil {
				if mType == "movie" {
					chk := s.media.CheckMovie(ctx, cand.ID, cand.Title, cand.Year)
					out[idx].InLibrary = chk.Found
					out[idx].LibraryPlayURL = chk.PlayURL
				} else {
					chk := s.media.CheckSeriesSeason(ctx, cand.ID, cand.Title, cand.Year, 1)
					out[idx].InLibrary = chk.Found
					out[idx].LibraryPlayURL = chk.PlayURL
				}
			}
		}(i, c, mt)
	}
	wg.Wait()
	return out, nil
}

// ListSubscriptions returns movie and/or TV subscriptions ordered newest first.
func (s *Service) ListSubscriptions(ctx context.Context, mediaType string) ([]MediaSubscription, error) {
	query := `
		SELECT id, media_type, name, year, tmdb_id, season, poster_url, overview, keyword, subgroup,
		       include_rule, exclude_rule, min_size_mb, max_size_mb, start_episode, total_episodes,
		       manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
		       lack_episodes_json, downloaded_episodes_json, save_path, category, tags, downloader_id,
		       over_edition, interval_minutes, state, note, last_check_at, created_at, updated_at,
		       enabled, hidden, auto_complete, quick_includes_json, downloaded_enclosures_json
		FROM media_subscriptions`
	var args []any
	if mt := strings.TrimSpace(mediaType); mt == "movie" || mt == "tv" {
		query += ` WHERE media_type = ?`
		args = append(args, mt)
	}
	query += ` ORDER BY id DESC`

	rows, err := s.db.SQL().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []MediaSubscription{}
	for rows.Next() {
		sub, err := scanMediaSub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetSubscription loads one subscription by ID.
func (s *Service) GetSubscription(ctx context.Context, id int64) (MediaSubscription, error) {
	row := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, media_type, name, year, tmdb_id, season, poster_url, overview, keyword, subgroup,
		       include_rule, exclude_rule, min_size_mb, max_size_mb, start_episode, total_episodes,
		       manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
		       lack_episodes_json, downloaded_episodes_json, save_path, category, tags, downloader_id,
		       over_edition, interval_minutes, state, note, last_check_at, created_at, updated_at,
		       enabled, hidden, auto_complete, quick_includes_json, downloaded_enclosures_json
		FROM media_subscriptions WHERE id = ?`, id)
	return scanMediaSub(row)
}

// CreateSubscription creates a Movie or TV subscription with optional TMDB metadata resolution and duplicate guard.
func (s *Service) CreateSubscription(ctx context.Context, input MediaSubscription) (MediaSubscription, error) {
	mt := strings.ToLower(strings.TrimSpace(input.MediaType))
	if mt != "movie" {
		mt = "tv"
	}
	input.MediaType = mt
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" && input.TMDBID <= 0 {
		return MediaSubscription{}, errors.New("请填写影视名称或选择 TMDB 条目")
	}
	if mt == "tv" && input.Season <= 0 {
		input.Season = 1
	}
	if mt == "movie" {
		input.Season = 0
		input.StartEpisode = 1
	} else if input.StartEpisode < 1 {
		input.StartEpisode = 1
	}

	if mt == "tv" {
		if input.ManualTotalOverride != nil {
			input.ManualTotalEpisodes = *input.ManualTotalOverride
		} else if input.TotalEpisodes > 0 {
			input.ManualTotalEpisodes = true
		}
	}

	// Enrich from TMDB if recognizer is configured.
	if s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			rmt := recognizer.MediaTypeTV
			if mt == "movie" {
				rmt = recognizer.MediaTypeMovie
			}
			var info *recognizer.TMDBInfo
			if input.TMDBID > 0 {
				info, _ = s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, rmt, input.TMDBID)
			} else if input.Name != "" {
				q := strings.TrimSpace(input.Name + " " + input.Year)
				res := s.recognizer.Recognize(ctx, q, 0, rmt)
				info = res.TMDB
			}
			if info != nil {
				input.TMDBID = info.ID
				if info.Title != "" {
					input.Name = info.Title
				}
				if info.Year != "" {
					input.Year = info.Year
				}
				if info.Overview != "" && input.Overview == "" {
					input.Overview = info.Overview
				}
				if info.PosterPath != "" && input.PosterURL == "" {
					input.PosterURL = "/api/media/tmdb-image?path=" + url.QueryEscape(info.PosterPath)
				}
				if mt == "tv" && !input.ManualTotalEpisodes && input.TotalEpisodes <= 0 {
					if detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, info.ID, input.Season); derr == nil && detail != nil {
						input.TotalEpisodes = detail.TotalEpisodes
						if detail.TotalEpisodes > 0 && !input.ManualTotalEpisodes {
							input.TMDBEpCheckCount = 1
							input.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
						}
						if detail.PosterPath != "" {
							input.PosterURL = "/api/media/tmdb-image?path=" + url.QueryEscape(detail.PosterPath)
						}
					}
				}
			}
		}
	}

	// Duplicate check against active/paused subscriptions.
	existing, _ := s.ListSubscriptions(ctx, mt)
	for _, ex := range existing {
		if ex.State == "completed" {
			continue
		}
		if input.TMDBID > 0 && ex.TMDBID == input.TMDBID && ex.Season == input.Season {
			return MediaSubscription{}, fmt.Errorf("《%s》已在订阅列表中", ex.Name)
		}
		if input.TMDBID == 0 && strings.EqualFold(ex.Name, input.Name) && ex.Season == input.Season && ex.Year == input.Year {
			return MediaSubscription{}, fmt.Errorf("《%s》已在订阅列表中", ex.Name)
		}
	}

	defaults, _ := s.GetDefaultSettings(ctx)
	enabled := defaults.DefaultEnableDownload
	if input.EnabledOverride != nil {
		enabled = *input.EnabledOverride
	} else if input.State == "paused" {
		enabled = false
	} else if input.State == "active" {
		enabled = true
	}
	input.Enabled = enabled
	if input.State == "" || input.State == "active" || input.State == "paused" {
		if enabled {
			input.State = "active"
		} else {
			input.State = "paused"
		}
	}
	autoComplete := defaults.AutoComplete
	if input.AutoCompleteOverride != nil {
		autoComplete = *input.AutoCompleteOverride
	}
	input.AutoComplete = autoComplete

	if input.QuickIncludes == nil {
		if len(defaults.DefaultQuickIncludes) > 0 {
			input.QuickIncludes = append([]string(nil), defaults.DefaultQuickIncludes...)
		} else {
			input.QuickIncludes = []string{}
		}
	}
	if strings.TrimSpace(input.IncludeRule) == "" {
		input.IncludeRule = defaults.DefaultIncludeRule
	}
	if strings.TrimSpace(input.ExcludeRule) == "" {
		input.ExcludeRule = defaults.DefaultExcludeRule
	}
	if strings.TrimSpace(input.Subgroup) != "" {
		s.rememberSubgroupHistory(ctx, input.Subgroup)
	}
	if strings.TrimSpace(input.DownloaderID) == "" {
		input.DownloaderID = defaults.DefaultDownloaderID
	}
	if strings.TrimSpace(input.SavePath) == "" {
		input.SavePath = defaults.DefaultSavePath
	}

	if input.LackEpisodes == nil {
		input.LackEpisodes = []int{}
	}
	if input.DownloadedEpisodes == nil {
		input.DownloadedEpisodes = []int{}
	}
	if input.DownloadedEnclosures == nil {
		input.DownloadedEnclosures = []string{}
	}
	if mt == "tv" && input.TotalEpisodes > 0 && len(input.LackEpisodes) == 0 {
		for ep := maxInt(input.StartEpisode, 1); ep <= input.TotalEpisodes; ep++ {
			input.LackEpisodes = append(input.LackEpisodes, ep)
		}
	}

	if input.IntervalMinutes <= 0 {
		input.IntervalMinutes = defaults.IntervalMinutes
		if input.IntervalMinutes <= 0 {
			input.IntervalMinutes = defaultIntervalMins
		}
	}
	now := time.Now().Format(time.RFC3339)
	input.CreatedAt = now
	input.UpdatedAt = now

	lackJSON, _ := json.Marshal(input.LackEpisodes)
	dlJSON, _ := json.Marshal(input.DownloadedEpisodes)
	quickJSON, _ := json.Marshal(input.QuickIncludes)
	encJSON, _ := json.Marshal(input.DownloadedEnclosures)
	res, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO media_subscriptions (
			media_type, name, year, tmdb_id, season, poster_url, overview, keyword, subgroup,
			include_rule, exclude_rule, min_size_mb, max_size_mb, start_episode, total_episodes,
			manual_total_episodes, tmdb_ep_check_count, next_tmdb_ep_check_ts,
			lack_episodes_json, downloaded_episodes_json, save_path, category, tags, downloader_id,
			over_edition, interval_minutes, state, note, last_check_at, created_at, updated_at,
			enabled, hidden, auto_complete, quick_includes_json, downloaded_enclosures_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?)`,
		input.MediaType, input.Name, input.Year, input.TMDBID, input.Season, input.PosterURL, input.Overview,
		strings.TrimSpace(input.Keyword), strings.TrimSpace(input.Subgroup),
		strings.TrimSpace(input.IncludeRule), strings.TrimSpace(input.ExcludeRule),
		input.MinSizeMB, input.MaxSizeMB, maxInt(input.StartEpisode, 1), input.TotalEpisodes,
		boolToInt(input.ManualTotalEpisodes), input.TMDBEpCheckCount, input.NextTMDBEpCheckTS,
		string(lackJSON), string(dlJSON),
		strings.TrimSpace(input.SavePath), strings.TrimSpace(input.Category), strings.TrimSpace(input.Tags), strings.TrimSpace(input.DownloaderID),
		boolToInt(input.OverEdition), input.IntervalMinutes, input.State, strings.TrimSpace(input.Note), input.CreatedAt, input.UpdatedAt,
		boolToInt(input.Enabled), boolToInt(input.Hidden), boolToInt(input.AutoComplete), string(quickJSON), string(encJSON),
	)
	if err != nil {
		return MediaSubscription{}, err
	}
	id, _ := res.LastInsertId()
	input.ID = id
	// Immediately compute library existence & lack episodes once.
	if checked, cerr := s.CheckOneSubscription(ctx, id); cerr == nil {
		return checked, nil
	}
	if saved, gerr := s.GetSubscription(ctx, id); gerr == nil {
		return saved, nil
	}
	return input, nil
}

// UpdateSubscription modifies subscription rules, state, season, or total episodes.
func (s *Service) UpdateSubscription(ctx context.Context, id int64, patch MediaSubscription) (MediaSubscription, error) {
	cur, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MediaSubscription{}, err
	}
	oldSeason := maxInt(cur.Season, 1)
	oldStartEp := maxInt(cur.StartEpisode, 1)
	if strings.TrimSpace(patch.Name) != "" {
		cur.Name = strings.TrimSpace(patch.Name)
	}
	if strings.TrimSpace(patch.Year) != "" {
		cur.Year = strings.TrimSpace(patch.Year)
	}
	if patch.TMDBID > 0 {
		cur.TMDBID = patch.TMDBID
	}
	seasonChanged := false
	if patch.Season > 0 && cur.MediaType == "tv" {
		if patch.Season != cur.Season {
			seasonChanged = true
		}
		cur.Season = patch.Season
	}
	explicitStartChange := cur.MediaType == "tv" && patch.StartEpisode > 0 && patch.StartEpisode != oldStartEp
	if cur.MediaType == "tv" && patch.StartEpisode > 0 {
		cur.StartEpisode = patch.StartEpisode
	}
	restoredAutoTotal := false
	if patch.ManualTotalOverride != nil && !*patch.ManualTotalOverride {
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
	} else if seasonChanged {
		// Switching seasons invalidates the previous season's total episodes lock.
		cur.ManualTotalEpisodes = false
		cur.TMDBEpCheckCount = 0
		cur.NextTMDBEpCheckTS = 0
		cur.TotalEpisodes = 0
		restoredAutoTotal = true
	} else if patch.TotalEpisodes >= 0 && patch.TotalEpisodes != cur.TotalEpisodes {
		cur.TotalEpisodes = patch.TotalEpisodes
		cur.ManualTotalEpisodes = true
		cur.NextTMDBEpCheckTS = 0
	}
	if (restoredAutoTotal || seasonChanged) && cur.MediaType == "tv" && cur.TMDBID > 0 && s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			s.recognizer.TMDB().ClearSeasonCache(cur.TMDBID)
			showInfo, _ := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeTV, cur.TMDBID)
			detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, cur.TMDBID, maxInt(cur.Season, 1))
			if derr == nil && detail != nil {
				if detail.TotalEpisodes > 0 && (!cur.ManualTotalEpisodes || seasonChanged) {
					cur.TotalEpisodes = detail.TotalEpisodes
					cur.TMDBEpCheckCount = 1
					cur.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
				}
				if seasonChanged && detail.PosterPath != "" {
					cur.PosterURL = "/api/media/tmdb-image?path=" + url.QueryEscape(detail.PosterPath)
				}
			}
			if seasonChanged && !explicitStartChange {
				cur.StartEpisode = s.computeStartEpisodeForSeasonSwitch(ctx, cur, showInfo, detail, oldSeason)
			}
		} else if seasonChanged && !explicitStartChange {
			cur.StartEpisode = 1
		}
	} else if seasonChanged && !explicitStartChange {
		cur.StartEpisode = 1
	}
	if seasonChanged && cur.MediaType == "tv" {
		// Rebuild lack episodes cleanly for the newly selected season.
		dlSet := make(map[int]bool, len(cur.DownloadedEpisodes))
		for _, ep := range cur.DownloadedEpisodes {
			dlSet[ep] = true
		}
		cur.LackEpisodes = []int{}
		if cur.TotalEpisodes > 0 {
			for ep := maxInt(cur.StartEpisode, 1); ep <= cur.TotalEpisodes; ep++ {
				if !dlSet[ep] {
					cur.LackEpisodes = append(cur.LackEpisodes, ep)
				}
			}
		}
		if cur.State == "completed" {
			if cur.Enabled {
				cur.State = "active"
			} else {
				cur.State = "paused"
			}
		}
	}
	cur.Keyword = strings.TrimSpace(patch.Keyword)
	cur.Subgroup = strings.TrimSpace(patch.Subgroup)
	if patch.QuickIncludes != nil {
		cur.QuickIncludes = patch.QuickIncludes
	}
	cur.IncludeRule = strings.TrimSpace(patch.IncludeRule)
	cur.ExcludeRule = strings.TrimSpace(patch.ExcludeRule)
	cur.MinSizeMB = patch.MinSizeMB
	cur.MaxSizeMB = patch.MaxSizeMB
	cur.SavePath = strings.TrimSpace(patch.SavePath)
	cur.Category = strings.TrimSpace(patch.Category)
	cur.Tags = strings.TrimSpace(patch.Tags)
	cur.DownloaderID = strings.TrimSpace(patch.DownloaderID)
	cur.OverEdition = patch.OverEdition
	cur.Hidden = patch.Hidden
	if patch.AutoCompleteOverride != nil {
		cur.AutoComplete = *patch.AutoCompleteOverride
	} else {
		cur.AutoComplete = patch.AutoComplete
	}
	if patch.IntervalMinutes > 0 {
		cur.IntervalMinutes = patch.IntervalMinutes
	}
	cur.Note = strings.TrimSpace(patch.Note)
	if patch.EnabledOverride != nil {
		cur.Enabled = *patch.EnabledOverride
		if cur.State != "completed" {
			if cur.Enabled {
				cur.State = "active"
			} else {
				cur.State = "paused"
			}
		}
	} else if patch.State == "paused" {
		cur.State = "paused"
		cur.Enabled = false
	} else if patch.State == "active" {
		cur.State = "active"
		cur.Enabled = true
	} else if patch.State == "completed" {
		cur.State = "completed"
	} else {
		cur.Enabled = patch.Enabled
		if cur.State != "completed" {
			if cur.Enabled {
				cur.State = "active"
			} else {
				cur.State = "paused"
			}
		}
	}
	cur.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := s.saveMediaSub(ctx, cur); err != nil {
		return MediaSubscription{}, err
	}
	if cur.Subgroup != "" {
		s.rememberSubgroupHistory(ctx, cur.Subgroup)
	}
	if !seasonChanged {
		s.tryAutoArchiveIfCompleted(ctx, &cur)
	}
	return cur, nil
}

func (s *Service) computeStartEpisodeForSeasonSwitch(
	ctx context.Context,
	sub MediaSubscription,
	showInfo *recognizer.TMDBInfo,
	detail *recognizer.SeasonDetail,
	oldSeason int,
) int {
	newSeason := maxInt(sub.Season, 1)
	partIdx := recognizer.ExtractCourPartNumber(sub.Name)
	if oldSeason > newSeason {
		oldExists := false
		if showInfo != nil {
			for _, ss := range showInfo.Seasons {
				if ss.SeasonNumber == oldSeason && ss.EpisodeCount > 0 {
					oldExists = true
					break
				}
			}
		}
		if !oldExists {
			if cand := oldSeason - newSeason + 1; cand > partIdx {
				partIdx = cand
			}
		}
	}
	if partIdx >= 2 {
		offset := 0
		if s.recognizer != nil && showInfo != nil {
			offset = s.recognizer.ResolveSeasonPartOffset(ctx, showInfo, newSeason, partIdx, sub.Name)
		}
		if offset <= 0 && detail != nil {
			offset = recognizer.InferOffsetFromAirDateGaps(detail.Episodes, partIdx)
		}
		if offset > 0 {
			candStart := offset + 1
			if sub.TotalEpisodes <= 0 || candStart <= sub.TotalEpisodes {
				return candStart
			}
		}
	}
	return 1
}

// isMovieCompleted reports whether a movie subscription has satisfied completion criteria.
func (s *Service) isMovieCompleted(sub MediaSubscription) bool {
	if sub.OverEdition {
		return false
	}
	if sub.MediaOnline && sub.InLibrary {
		return true
	}
	return sub.Enabled && len(sub.DownloadedEnclosures) > 0
}

// isTVCompleted reports whether a TV subscription has covered every required episode in [StartEpisode..TotalEpisodes]
// via the union of Emby/Jellyfin library episodes and downloaded/marked episodes (matching Mikan parity).
func (s *Service) isTVCompleted(sub MediaSubscription) bool {
	if sub.OverEdition || sub.TotalEpisodes <= 0 {
		return false
	}
	startEp := maxInt(sub.StartEpisode, 1)
	neededCount := sub.TotalEpisodes - startEp + 1
	if neededCount <= 0 {
		return false
	}
	// Guard against week-1 TMDB placeholders with only 1-2 episodes until checked 3 times.
	if !sub.ManualTotalEpisodes && sub.TotalEpisodes < 3 && sub.TMDBEpCheckCount < maxTMDBEpChecks {
		return false
	}
	covered := make(map[int]bool, neededCount)
	for _, ep := range sub.LibraryEpisodes {
		if ep >= startEp && ep <= sub.TotalEpisodes {
			covered[ep] = true
		}
	}
	for _, ep := range sub.DownloadedEpisodes {
		if ep >= startEp && ep <= sub.TotalEpisodes {
			covered[ep] = true
		}
	}
	return len(covered) >= neededCount
}

// tryAutoArchiveIfCompleted marks an enabled subscription as completed when all required items/episodes
// are downloaded or in library, and archives it to completed history if both global and per-sub
// auto-complete settings are enabled.
func (s *Service) tryAutoArchiveIfCompleted(ctx context.Context, sub *MediaSubscription) bool {
	if sub == nil {
		return false
	}
	defaults, _ := s.GetDefaultSettings(ctx)
	wasCompleted := sub.State == "completed"
	if sub.Enabled && !wasCompleted {
		if sub.MediaType == "movie" {
			if s.isMovieCompleted(*sub) {
				sub.State = "completed"
			}
		} else if s.isTVCompleted(*sub) {
			sub.State = "completed"
			sub.LackEpisodes = []int{}
		}
	}
	if sub.State == "completed" && (sub.Enabled || wasCompleted) && sub.AutoComplete && defaults.AutoComplete {
		if err := s.archiveCompleted(ctx, *sub); err != nil {
			slog.Error("archive completed media subscription failed", "id", sub.ID, "name", sub.Name, "err", err)
			return false
		}
		sub.Archived = true
		return true
	}
	return false
}

// DeleteSubscription removes a media subscription by ID.
func (s *Service) DeleteSubscription(ctx context.Context, id int64) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM media_subscriptions WHERE id = ?`, id)
	return err
}

// CheckOneSubscription refreshes TMDB total episodes & Emby/Jellyfin library state for a subscription.
func (s *Service) CheckOneSubscription(ctx context.Context, id int64) (MediaSubscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MediaSubscription{}, err
	}

	if sub.MediaType == "movie" {
		if s.media != nil {
			chk := s.media.CheckMovie(ctx, sub.TMDBID, sub.Name, sub.Year)
			sub.MediaOnline = chk.Online
			sub.InLibrary = chk.Found
			sub.LibraryPlayURL = chk.PlayURL
			if chk.Online && chk.Found && !sub.OverEdition && sub.State != "completed" {
				sub.State = "completed"
			}
		}
		if sub.Enabled && sub.State == "active" && (!sub.InLibrary || sub.OverEdition) {
			s.searchBuiltinIndexersForSub(ctx, &sub)
		}
		sub.LastCheckAt = time.Now().Format(time.RFC3339)
		sub.UpdatedAt = sub.LastCheckAt
		if s.tryAutoArchiveIfCompleted(ctx, &sub) {
			return sub, nil
		}
		if err := s.saveMediaSub(ctx, sub); err != nil {
			return MediaSubscription{}, err
		}
		return sub, nil
	}

	// TV subscription: refresh TMDB season detail + Emby episodes.
	// TotalEpisodes follows the 3-check / 6-day cadence unless manually locked.
	var airedEps []int
	today := time.Now().Format("2006-01-02")
	nowTS := time.Now().Unix()
	if sub.TMDBID > 0 && s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			shouldRefreshTotal := !sub.ManualTotalEpisodes &&
				sub.TMDBEpCheckCount < maxTMDBEpChecks &&
				(sub.TotalEpisodes <= 0 || sub.NextTMDBEpCheckTS <= nowTS)
			if shouldRefreshTotal {
				s.recognizer.TMDB().ClearSeasonCache(sub.TMDBID)
			}
			if detail, derr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, sub.TMDBID, maxInt(sub.Season, 1)); derr == nil && detail != nil {
				if shouldRefreshTotal {
					if detail.TotalEpisodes > 0 {
						sub.TotalEpisodes = detail.TotalEpisodes
					}
					sub.TMDBEpCheckCount++
					if sub.TMDBEpCheckCount < maxTMDBEpChecks {
						sub.NextTMDBEpCheckTS = time.Now().Add(tmdbEpCheckInterval).Unix()
					} else {
						sub.NextTMDBEpCheckTS = 0
					}
				}
				for _, ep := range detail.Episodes {
					if ep.AirDate == "" || ep.AirDate <= today {
						airedEps = append(airedEps, ep.EpisodeNumber)
					}
				}
			}
		}
	}

	libSet := make(map[int]bool)
	if s.media != nil {
		chk := s.media.CheckSeriesSeason(ctx, sub.TMDBID, sub.Name, sub.Year, maxInt(sub.Season, 1))
		sub.MediaOnline = chk.Online
		sub.InLibrary = chk.Found
		sub.LibraryPlayURL = chk.PlayURL
		sub.LibraryEpisodes = chk.Episodes
		for _, ep := range chk.Episodes {
			libSet[ep] = true
		}
	}

	dlSet := make(map[int]bool)
	for _, ep := range sub.DownloadedEpisodes {
		dlSet[ep] = true
	}

	startEp := maxInt(sub.StartEpisode, 1)
	var candidates []int
	if len(airedEps) > 0 {
		for _, ep := range airedEps {
			if ep >= startEp {
				candidates = append(candidates, ep)
			}
		}
	} else if sub.TotalEpisodes > 0 {
		for ep := startEp; ep <= sub.TotalEpisodes; ep++ {
			candidates = append(candidates, ep)
		}
	}

	lack := []int{}
	for _, ep := range candidates {
		if !libSet[ep] && !dlSet[ep] {
			lack = append(lack, ep)
		}
	}
	sub.LackEpisodes = lack
	if sub.Enabled && sub.State == "active" && (len(sub.LackEpisodes) > 0 || sub.OverEdition || sub.TotalEpisodes == 0) {
		s.searchBuiltinIndexersForSub(ctx, &sub)
	}
	sub.LastCheckAt = time.Now().Format(time.RFC3339)
	sub.UpdatedAt = sub.LastCheckAt
	if s.tryAutoArchiveIfCompleted(ctx, &sub) {
		return sub, nil
	}
	if err := s.saveMediaSub(ctx, sub); err != nil {
		return MediaSubscription{}, err
	}
	return sub, nil
}

// searchBuiltinIndexersForSub queries enabled public builtin indexers for a movie or missing TV episodes.
func (s *Service) searchBuiltinIndexersForSub(ctx context.Context, sub *MediaSubscription) {
	if s.indexer == nil || s.downloader == nil || sub == nil {
		return
	}
	queries := []string{}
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
	addQuery(sub.Keyword)
	addQuery(sub.Name)
	if len(queries) == 0 {
		return
	}

	var hits []indexer.TorrentResult
	seenEnc := make(map[string]struct{})
	for _, q := range queries {
		res, err := s.indexer.SearchEnabled(ctx, q)
		if err != nil {
			continue
		}
		for _, h := range res {
			if _, ok := seenEnc[h.Enclosure]; ok {
				continue
			}
			seenEnc[h.Enclosure] = struct{}{}
			hits = append(hits, h)
		}
		if len(hits) >= 20 {
			break
		}
	}
	if len(hits) == 0 {
		return
	}

	lackSet := make(map[int]bool, len(sub.LackEpisodes))
	for _, ep := range sub.LackEpisodes {
		lackSet[ep] = true
	}

	pushed := 0
	for _, hit := range hits {
		if ctx.Err() != nil {
			break
		}
		if s.isEnclosureProcessed(ctx, hit.Enclosure) || containsString(sub.DownloadedEnclosures, hit.Enclosure) {
			continue
		}
		if ok, _ := MatchQuickAndRules(hit.Title, hit.SizeBytes, sub.Subgroup, sub.QuickIncludes, sub.IncludeRule, sub.ExcludeRule, sub.MinSizeMB, sub.MaxSizeMB); !ok {
			continue
		}

		var epNum int
		matched := false
		if s.recognizer != nil {
			parsed := recognizer.ParseFilename(hit.Title, nil)
			if sub.MediaType == "movie" {
				if matchesSubName(hit.Title, parsed.Title, sub) {
					matched = true
				}
			} else {
				targetSeason := maxInt(sub.Season, 1)
				startEp := maxInt(sub.StartEpisode, 1)
				parsedSeason := parsed.SeasonNumber()
				if parsedSeason == 0 {
					parsedSeason = targetSeason
				}
				if parsedSeason == targetSeason && matchesSubName(hit.Title, parsed.Title, sub) {
					if len(parsed.Episodes) == 1 {
						ep := parsed.Episodes[0]
						if ep >= startEp && (lackSet[ep] || sub.OverEdition || (sub.TotalEpisodes == 0 && !containsInt(sub.DownloadedEpisodes, ep))) {
							epNum = ep
							matched = true
						}
					} else if len(parsed.Episodes) > 1 {
						for _, ep := range parsed.Episodes {
							if ep >= startEp && (lackSet[ep] || (sub.TotalEpisodes == 0 && !containsInt(sub.DownloadedEpisodes, ep))) {
								epNum = ep
								matched = true
								break
							}
						}
					}
				}
			}
		} else if matchesSubName(hit.Title, hit.Title, sub) {
			matched = true
		}

		if !matched {
			continue
		}

		defaults, _ := s.GetDefaultSettings(ctx)
		proxyURL := ""
		if s.recognizer != nil {
			_, proxyURL = s.recognizer.LoadTMDBAndProxy(ctx)
		}
		var hint *downloader.DownloadHintInput
		if sub.TMDBID > 0 {
			hint = &downloader.DownloadHintInput{
				Title:      hit.Title,
				Enclosure:  hit.Enclosure,
				SourceType: "subscribe",
				SourceID:   strconv.FormatInt(sub.ID, 10),
				MediaType:  sub.MediaType,
				TMDBID:     sub.TMDBID,
				Season:     sub.Season,
				ProxyURL:   proxyURL,
			}
		}
		dlErr := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
			DownloaderID: firstNonEmpty(sub.DownloaderID, defaults.DefaultDownloaderID),
			URLs:         hit.Enclosure,
			SavePath:     firstNonEmpty(sub.SavePath, defaults.DefaultSavePath),
			Category:     sub.Category,
			Tags:         sub.Tags,
			Hint:         hint,
		})
		if dlErr != nil {
			var cdErr *downloader.CooldownError
			if errors.As(dlErr, &cdErr) {
				break
			}
			continue
		}

		pushed++
		if !containsString(sub.DownloadedEnclosures, hit.Enclosure) {
			sub.DownloadedEnclosures = append(sub.DownloadedEnclosures, hit.Enclosure)
		}
		s.recordRSSHistory(ctx, RSSTask{ID: 0, Name: "内建索引器:" + hit.SiteName}, hit.Title, hit.Enclosure, sub.MediaType, sub.TMDBID, sub.Season, epNum, hit.SizeBytes)
		if sub.MediaType == "movie" {
			// Push at most one best matching release per check for a movie.
			break
		}
		if epNum > 0 {
			if !containsInt(sub.DownloadedEpisodes, epNum) {
				sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, epNum)
				sort.Ints(sub.DownloadedEpisodes)
			}
			sub.LackEpisodes = removeInt(sub.LackEpisodes, epNum)
			delete(lackSet, epNum)
			if len(lackSet) == 0 && !sub.OverEdition {
				break
			}
		}
	}
	if pushed > 0 {
		slog.Info("builtin indexer pushed torrents for subscription", "sub", sub.Name, "pushed", pushed)
		disp := strings.TrimSpace(sub.Name)
		if strings.TrimSpace(sub.Year) != "" && !strings.Contains(disp, "("+strings.TrimSpace(sub.Year)+")") {
			disp = fmt.Sprintf("%s (%s)", disp, strings.TrimSpace(sub.Year))
		}
		msgTitle := fmt.Sprintf("%s 开始下载", disp)
		if sub.MediaType == "tv" && sub.Season > 0 {
			msgTitle = fmt.Sprintf("%s S%02d 开始下载", disp, sub.Season)
		}
		s.notify(ctx, notify.Message{
			Event:          notify.EventDownload,
			Title:          msgTitle,
			Text:           fmt.Sprintf("🔎 来源：内建索引器订阅搜索\n⬇️ 推送：命中并推送 %d 个资源到 qBittorrent", pushed),
			SimplifiedText: fmt.Sprintf("内建索引器搜索，推送 %d 个资源到 qBittorrent", pushed),
			Image:          sub.PosterURL,
			PosterImage:    sub.PosterURL,
		})
	}
}

func matchesSubName(rawTitle, parsedTitle string, sub *MediaSubscription) bool {
	haystack := strings.ToLower(rawTitle + " " + parsedTitle)
	candidates := []string{sub.Name, sub.Keyword}
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if strings.Contains(haystack, strings.ToLower(c)) {
			return true
		}
	}
	return false
}

func normalizeSubscribeTMDBSeasons(rawSeasons []recognizer.SeasonSummary, reqSeason, subSeason int) ([]recognizer.SeasonSummary, int, int) {
	regular := make([]recognizer.SeasonSummary, 0, len(rawSeasons))
	var special *recognizer.SeasonSummary
	for _, ss := range rawSeasons {
		if ss.SeasonNumber < 0 {
			continue
		}
		if ss.SeasonNumber == 0 {
			if ss.EpisodeCount > 0 {
				cp := ss
				special = &cp
			}
			continue
		}
		regular = append(regular, ss)
	}
	sort.Slice(regular, func(i, j int) bool {
		return regular[i].SeasonNumber < regular[j].SeasonNumber
	})
	seasons := make([]recognizer.SeasonSummary, 0, len(regular)+1)
	seasons = append(seasons, regular...)
	if special != nil {
		seasons = append(seasons, *special)
	}

	target := reqSeason
	if target < 0 {
		target = maxInt(subSeason, 1)
	}
	valid := make(map[int]bool, len(seasons))
	for _, ss := range seasons {
		valid[ss.SeasonNumber] = true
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

// GetMissingReport returns detailed episode-by-episode comparison for a TV subscription (optionally inspecting another season).
// seasonOverride < 0 or omitted defaults to sub.Season; seasonOverride == 0 explicitly inspects Specials (S00).
func (s *Service) GetMissingReport(ctx context.Context, id int64, seasonOverride ...int) (MissingReport, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MissingReport{}, err
	}
	subSeason := maxInt(sub.Season, 1)
	reqSeason := -1
	if len(seasonOverride) > 0 && seasonOverride[0] >= 0 {
		reqSeason = seasonOverride[0]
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
		Episodes:               []MissingEpisodeItem{},
	}

	var tmdbEps []recognizer.SeasonEpisodeInfo
	fallbackFrom := 0
	if sub.TMDBID > 0 && s.recognizer != nil {
		tmdbKey, proxyURL := s.recognizer.LoadTMDBAndProxy(ctx)
		if tmdbKey != "" {
			if showInfo, ierr := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeTV, sub.TMDBID); ierr == nil && showInfo != nil {
				seasons, resolvedSeason, fb := normalizeSubscribeTMDBSeasons(showInfo.Seasons, reqSeason, subSeason)
				report.Seasons = seasons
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
				report.Warning = fmt.Sprintf("TMDB 剧集信息获取失败：%v", derr)
			}
		} else {
			report.Warning = "尚未配置 TMDB API Key"
		}
	}

	libSet := make(map[int]bool)
	if s.media != nil {
		chk := s.media.CheckSeriesSeason(ctx, sub.TMDBID, sub.Name, sub.Year, season)
		report.MediaOnline = chk.Online
		for _, ep := range chk.Episodes {
			libSet[ep] = true
		}
	}
	dlSet := make(map[int]bool)
	if season == subSeason || fallbackFrom > 0 {
		for _, ep := range sub.DownloadedEpisodes {
			dlSet[ep] = true
		}
	}
	if sub.TMDBID > 0 {
		if allSubs, lerr := s.ListSubscriptions(ctx, "tv"); lerr == nil {
			for _, other := range allSubs {
				if other.ID == sub.ID || other.TMDBID != sub.TMDBID || other.Season != season {
					continue
				}
				for _, ep := range other.DownloadedEpisodes {
					dlSet[ep] = true
				}
			}
		}
	}

	today := time.Now().Format("2006-01-02")
	startEp := maxInt(sub.StartEpisode, 1)
	if len(tmdbEps) > 0 {
		for _, tep := range tmdbEps {
			aired := tep.AirDate == "" || tep.AirDate <= today
			inLib := libSet[tep.EpisodeNumber]
			dl := dlSet[tep.EpisodeNumber]
			belowStart := (season == subSeason || fallbackFrom > 0) && tep.EpisodeNumber < startEp
			missing := aired && !inLib && !dl && !belowStart
			if aired {
				report.AiredEpisodes++
				if !inLib && !belowStart {
					report.LibraryMissingEpisodes = append(report.LibraryMissingEpisodes, tep.EpisodeNumber)
				}
			}
			if dl {
				report.DownloadedCount++
			}
			if inLib {
				report.LibraryCount++
			}
			if missing {
				report.MissingEpisodes = append(report.MissingEpisodes, tep.EpisodeNumber)
			}
			report.Episodes = append(report.Episodes, MissingEpisodeItem{
				EpisodeNumber: tep.EpisodeNumber,
				Name:          tep.Name,
				AirDate:       tep.AirDate,
				Aired:         aired,
				Downloaded:    dl,
				InLibrary:     inLib,
				Missing:       missing,
			})
		}
		return report, nil
	}

	maxSlot := report.TotalEpisodes
	for ep := range libSet {
		if ep > maxSlot {
			maxSlot = ep
		}
	}
	for ep := range dlSet {
		if ep > maxSlot {
			maxSlot = ep
		}
	}
	if maxSlot > 200 {
		maxSlot = 200
	}
	report.TotalEpisodes = maxSlot
	report.AiredEpisodes = maxSlot
	for ep := 1; ep <= maxSlot; ep++ {
		inLib := libSet[ep]
		dl := dlSet[ep]
		belowStart := (season == subSeason || fallbackFrom > 0) && ep < startEp
		missing := !inLib && !dl && !belowStart
		if dl {
			report.DownloadedCount++
		}
		if inLib {
			report.LibraryCount++
		}
		if !inLib && !belowStart {
			report.LibraryMissingEpisodes = append(report.LibraryMissingEpisodes, ep)
		}
		if missing {
			report.MissingEpisodes = append(report.MissingEpisodes, ep)
		}
		report.Episodes = append(report.Episodes, MissingEpisodeItem{
			EpisodeNumber: ep,
			Name:          fmt.Sprintf("第 %d 集", ep),
			Aired:         true,
			Downloaded:    dl,
			InLibrary:     inLib,
			Missing:       missing,
		})
	}
	return report, nil
}

// --- Custom RSS Tasks ---

// ListRSSTasks lists all custom RSS tasks.
func (s *Service) ListRSSTasks(ctx context.Context) ([]RSSTask, error) {
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, name, rss_url, format, mode, recognize_enabled, include_rule, exclude_rule,
		       min_size_mb, max_size_mb, interval_minutes, save_path, category, tags, downloader_id,
		       use_proxy, enabled, notify_enabled, notify_interval_days, seen_keys_json, pending_notify_json,
		       last_notify_at, last_run_at, last_status, created_at, updated_at
		FROM rss_tasks ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []RSSTask{}
	for rows.Next() {
		t, err := scanRSSTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetRSSTask loads a single custom RSS task by ID.
func (s *Service) GetRSSTask(ctx context.Context, id int64) (RSSTask, error) {
	row := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, name, rss_url, format, mode, recognize_enabled, include_rule, exclude_rule,
		       min_size_mb, max_size_mb, interval_minutes, save_path, category, tags, downloader_id,
		       use_proxy, enabled, notify_enabled, notify_interval_days, seen_keys_json, pending_notify_json,
		       last_notify_at, last_run_at, last_status, created_at, updated_at
		FROM rss_tasks WHERE id = ?`, id)
	return scanRSSTask(row)
}

// SaveRSSTask creates or updates a custom RSS task (default interval = 120 min).
func (s *Service) SaveRSSTask(ctx context.Context, input RSSTask) (RSSTask, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.RSSURL = strings.TrimSpace(input.RSSURL)
	if input.Name == "" || input.RSSURL == "" {
		return RSSTask{}, errors.New("请填写任务名称与 RSS 地址")
	}
	if input.Format != "json" {
		input.Format = "xml"
	}
	if input.Mode != "R" && input.Mode != "D" && input.Mode != "N" {
		input.Mode = "N"
	}
	if input.IntervalMinutes <= 0 {
		input.IntervalMinutes = defaultIntervalMins
	}
	if input.NotifyIntervalDays < 0 {
		input.NotifyIntervalDays = 0
	}
	now := time.Now().Format(time.RFC3339)

	if input.ID > 0 {
		_, err := s.db.SQL().ExecContext(ctx, `
			UPDATE rss_tasks SET
				name=?, rss_url=?, format=?, mode=?, recognize_enabled=?, include_rule=?, exclude_rule=?,
				min_size_mb=?, max_size_mb=?, interval_minutes=?, save_path=?, category=?, tags=?, downloader_id=?,
				use_proxy=?, enabled=?, notify_enabled=?, notify_interval_days=?, updated_at=?
			WHERE id = ?`,
			input.Name, input.RSSURL, input.Format, input.Mode, boolToInt(input.RecognizeEnabled),
			strings.TrimSpace(input.IncludeRule), strings.TrimSpace(input.ExcludeRule),
			input.MinSizeMB, input.MaxSizeMB, input.IntervalMinutes,
			strings.TrimSpace(input.SavePath), strings.TrimSpace(input.Category), strings.TrimSpace(input.Tags), strings.TrimSpace(input.DownloaderID),
			boolToInt(input.UseProxy), boolToInt(input.Enabled), boolToInt(input.NotifyEnabled), input.NotifyIntervalDays, now, input.ID,
		)
		if err != nil {
			return RSSTask{}, err
		}
		return s.GetRSSTask(ctx, input.ID)
	}

	res, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO rss_tasks (
			name, rss_url, format, mode, recognize_enabled, include_rule, exclude_rule,
			min_size_mb, max_size_mb, interval_minutes, save_path, category, tags, downloader_id,
			use_proxy, enabled, notify_enabled, notify_interval_days, seen_keys_json, pending_notify_json,
			last_notify_at, last_run_at, last_status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', '[]', '', '', '', ?, ?)`,
		input.Name, input.RSSURL, input.Format, input.Mode, boolToInt(input.RecognizeEnabled),
		strings.TrimSpace(input.IncludeRule), strings.TrimSpace(input.ExcludeRule),
		input.MinSizeMB, input.MaxSizeMB, input.IntervalMinutes,
		strings.TrimSpace(input.SavePath), strings.TrimSpace(input.Category), strings.TrimSpace(input.Tags), strings.TrimSpace(input.DownloaderID),
		boolToInt(input.UseProxy), boolToInt(input.Enabled), boolToInt(input.NotifyEnabled), input.NotifyIntervalDays, now, now,
	)
	if err != nil {
		return RSSTask{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetRSSTask(ctx, id)
}

// DeleteRSSTask deletes a custom RSS task by ID.
func (s *Service) DeleteRSSTask(ctx context.Context, id int64) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM rss_tasks WHERE id = ?`, id)
	return err
}

// PreviewRSSTask fetches a custom RSS task feed and previews rule/library matching without downloading.
func (s *Service) PreviewRSSTask(ctx context.Context, task RSSTask) ([]RSSPreviewItem, error) {
	return s.PreviewRSSTaskWithOptions(ctx, task, task.RecognizeEnabled)
}

// PreviewRSSTaskWithOptions fetches all items from a custom RSS task feed with optional TMDB recognition.
func (s *Service) PreviewRSSTaskWithOptions(ctx context.Context, task RSSTask, runRecognize bool) ([]RSSPreviewItem, error) {
	items, err := s.fetchTaskItems(ctx, task)
	if err != nil {
		return nil, err
	}
	out := make([]RSSPreviewItem, 0, len(items))
	for _, it := range items {
		prev := RSSPreviewItem{
			Title:     it.Title,
			Enclosure: it.Enclosure,
			Link:      it.Link,
			PubDate:   it.PubDate,
			SizeBytes: it.SizeBytes,
			Processed: s.isEnclosureProcessed(ctx, it.Enclosure),
		}
		ok, reason := rss.MatchRule(it.Title, it.SizeBytes, task.IncludeRule, task.ExcludeRule, task.MinSizeMB, task.MaxSizeMB)
		prev.FilterMatch = ok
		prev.FilterReason = reason

		if runRecognize && s.recognizer != nil {
			res := s.recognizer.Recognize(ctx, it.Title, 0, "")
			if res.TMDB != nil {
				prev.TMDBID = res.TMDB.ID
				prev.MatchedTitle = res.TMDB.Title
				if res.TMDB.Type == recognizer.MediaTypeMovie {
					prev.MediaType = "movie"
				} else {
					prev.MediaType = "tv"
				}
			} else if res.Parsed.Title != "" {
				prev.MatchedTitle = res.Parsed.Title
				prev.MediaType = string(res.Parsed.Type)
			}
			prev.Season = res.Parsed.SeasonNumber()
			if len(res.Parsed.Episodes) > 0 {
				prev.Episode = res.Parsed.Episodes[0]
			}
		}
		out = append(out, prev)
	}
	return out, nil
}

// DownloadRSSTaskItem manually pushes a single item from a custom RSS task feed to the downloader
// and records it in rss_history so it is marked as processed/downloaded.
func (s *Service) DownloadRSSTaskItem(ctx context.Context, taskID int64, title, enclosure, link string, sizeBytes int64) error {
	task, err := s.GetRSSTask(ctx, taskID)
	if err != nil {
		return err
	}
	enclosure = strings.TrimSpace(enclosure)
	if enclosure == "" {
		enclosure = strings.TrimSpace(link)
	}
	if enclosure == "" {
		return errors.New("该条目缺少可用的种子或磁力链接")
	}
	if s.downloader == nil {
		return errors.New("下载服务未初始化")
	}
	defaults, _ := s.GetDefaultSettings(ctx)
	dlID := firstNonEmpty(task.DownloaderID, defaults.DefaultDownloaderID)
	savePath := firstNonEmpty(task.SavePath, defaults.DefaultSavePath)
	if err := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
		DownloaderID: dlID,
		URLs:         enclosure,
		SavePath:     savePath,
		Category:     task.Category,
		Tags:         task.Tags,
	}); err != nil {
		return err
	}
	s.recordRSSHistory(ctx, task, strings.TrimSpace(title), enclosure, "", 0, 0, 0, sizeBytes)
	return nil
}

// RunRSSTask executes one custom RSS task: recognizes items, avoids already-in-library media, and pushes to downloader.
func (s *Service) RunRSSTask(ctx context.Context, id int64) (pushed int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, err := s.GetRSSTask(ctx, id)
	if err != nil {
		return 0, err
	}
	items, err := s.fetchTaskItems(ctx, task)
	if err != nil {
		s.updateTaskStatus(ctx, task.ID, "抓取失败："+err.Error())
		return 0, err
	}

	// Process RSS update notification tracking (baseline on first run, incremental digest afterwards).
	notifySummary := ""
	if task.NotifyEnabled {
		notifySummary = s.processRSSUpdateNotification(ctx, &task, items)
	}

	// Mode "N" (notify-only): never auto-download anything; user browses & downloads manually.
	if task.Mode == "N" {
		status := fmt.Sprintf("检查完成（共 %d 条，仅监控通知）", len(items))
		if notifySummary != "" {
			status = fmt.Sprintf("检查完成（共 %d 条 · %s）", len(items), notifySummary)
		}
		s.updateTaskStatus(ctx, task.ID, status)
		return 0, nil
	}

	activeSubs, _ := s.ListSubscriptions(ctx, "")
	for _, it := range items {
		if strings.TrimSpace(it.Enclosure) == "" || s.isEnclosureProcessed(ctx, it.Enclosure) {
			continue
		}
		ok, _ := rss.MatchRule(it.Title, it.SizeBytes, task.IncludeRule, task.ExcludeRule, task.MinSizeMB, task.MaxSizeMB)
		if !ok {
			continue
		}

		var mtype string
		var tmdbID, season, episode int
		var matchedSub *MediaSubscription

		if task.RecognizeEnabled && s.recognizer != nil {
			res := s.recognizer.Recognize(ctx, it.Title, 0, "")
			if res.TMDB != nil {
				tmdbID = res.TMDB.ID
				if res.TMDB.Type == recognizer.MediaTypeMovie {
					mtype = "movie"
				} else {
					mtype = "tv"
				}
			} else {
				mtype = string(res.Parsed.Type)
			}
			season = res.Parsed.SeasonNumber()
			if len(res.Parsed.Episodes) > 0 {
				episode = res.Parsed.Episodes[0]
			}
			matchedSub = matchActiveSubscription(activeSubs, tmdbID, res.Parsed.Title, mtype, season)

			// If Mode=="R" (subscribe-match), skip items not matching any active subscription.
			if task.Mode == "R" && matchedSub == nil {
				continue
			}

			dispTitle := res.Parsed.Title
			dispYear := res.Parsed.Year
			if res.TMDB != nil {
				dispTitle = firstNonEmpty(res.TMDB.Title, dispTitle)
				dispYear = firstNonEmpty(res.TMDB.Year, dispYear)
			}
			// Skip items already in Emby/Jellyfin unless subscription enables OverEdition.
			allowOver := matchedSub != nil && matchedSub.OverEdition
			if s.media != nil && !allowOver {
				if mtype == "movie" && s.media.CheckMovie(ctx, tmdbID, dispTitle, dispYear).Found {
					continue
				}
				if mtype != "movie" && episode > 0 {
					chk := s.media.CheckSeriesSeason(ctx, tmdbID, dispTitle, dispYear, season)
					if chk.Found && containsInt(chk.Episodes, episode) {
						continue
					}
				}
			}
		} else if task.Mode == "R" {
			continue
		}

		if s.downloader == nil {
			continue
		}
		savePath, category, tags := task.SavePath, task.Category, task.Tags
		if matchedSub != nil {
			if matchedSub.SavePath != "" {
				savePath = matchedSub.SavePath
			}
			if matchedSub.Category != "" {
				category = matchedSub.Category
			}
			if matchedSub.Tags != "" {
				tags = matchedSub.Tags
			}
		}

		dlID := task.DownloaderID
		if matchedSub != nil && strings.TrimSpace(matchedSub.DownloaderID) != "" {
			dlID = matchedSub.DownloaderID
		}
		if dlErr := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
			DownloaderID: dlID,
			URLs:         it.Enclosure,
			SavePath:     savePath,
			Category:     category,
			Tags:         tags,
		}); dlErr != nil {
			s.updateTaskStatus(ctx, task.ID, fmt.Sprintf("推送部分失败：%v", dlErr))
			var cdErr *downloader.CooldownError
			if errors.As(dlErr, &cdErr) {
				return pushed, dlErr
			}
			continue
		}

		pushed++
		s.recordRSSHistory(ctx, task, it.Title, it.Enclosure, mtype, tmdbID, season, episode, it.SizeBytes)
		if matchedSub != nil {
			changed := false
			if !containsString(matchedSub.DownloadedEnclosures, it.Enclosure) {
				matchedSub.DownloadedEnclosures = append(matchedSub.DownloadedEnclosures, it.Enclosure)
				if len(matchedSub.DownloadedEnclosures) > 500 {
					matchedSub.DownloadedEnclosures = matchedSub.DownloadedEnclosures[len(matchedSub.DownloadedEnclosures)-500:]
				}
				changed = true
			}
			if matchedSub.MediaType == "tv" && episode > 0 && !containsInt(matchedSub.DownloadedEpisodes, episode) {
				matchedSub.DownloadedEpisodes = append(matchedSub.DownloadedEpisodes, episode)
				sort.Ints(matchedSub.DownloadedEpisodes)
				matchedSub.LackEpisodes = removeInt(matchedSub.LackEpisodes, episode)
				changed = true
			}
			if changed {
				matchedSub.UpdatedAt = time.Now().Format(time.RFC3339)
				if !s.tryAutoArchiveIfCompleted(ctx, matchedSub) {
					_ = s.saveMediaSub(ctx, *matchedSub)
				}
			}
		}
		slog.Info("custom rss pushed torrent", "task", task.Name, "title", it.Title)
	}

	statusMsg := fmt.Sprintf("检查完成（共 %d 条，新推送 %d 条）", len(items), pushed)
	if notifySummary != "" {
		statusMsg = fmt.Sprintf("检查完成（共 %d 条，新推送 %d 条 · %s）", len(items), pushed, notifySummary)
	}
	s.updateTaskStatus(ctx, task.ID, statusMsg)
	if pushed > 0 {
		s.notify(ctx, notify.Message{
			Event:          notify.EventDownload,
			Title:          fmt.Sprintf("RSS 任务「%s」开始下载", task.Name),
			Text:           fmt.Sprintf("📡 来源：自定义 RSS 订阅\n⬇️ 推送：命中并推送 %d 个种子到 qBittorrent", pushed),
			SimplifiedText: fmt.Sprintf("自定义 RSS，新推送 %d 个种子到 qBittorrent", pushed),
		})
	}
	return pushed, nil
}

func (s *Service) notify(_ context.Context, msg notify.Message) {
	s.schedMu.Lock()
	fn := s.notifyFn
	s.schedMu.Unlock()
	if fn != nil {
		go fn(context.Background(), msg)
	}
}

// ListRSSHistory returns recent custom RSS push history records.
func (s *Service) ListRSSHistory(ctx context.Context, limit int) ([]RSSHistoryItem, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, task_id, task_name, title, enclosure, media_type, tmdb_id, season, episode, size_bytes, status, created_at
		FROM rss_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []RSSHistoryItem{}
	for rows.Next() {
		var h RSSHistoryItem
		if err := rows.Scan(&h.ID, &h.TaskID, &h.TaskName, &h.Title, &h.Enclosure, &h.MediaType, &h.TMDBID, &h.Season, &h.Episode, &h.SizeBytes, &h.Status, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// DeleteRSSHistory deletes one RSS history entry by ID.
func (s *Service) DeleteRSSHistory(ctx context.Context, id int64) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM rss_history WHERE id = ?`, id)
	return err
}

// RunDueTasks runs custom RSS tasks whose interval has elapsed and refreshes active subscriptions.
func (s *Service) RunDueTasks(ctx context.Context) int {
	s.schedMu.Lock()
	s.lastRunAt = time.Now()
	s.schedMu.Unlock()
	tasks, err := s.ListRSSTasks(ctx)
	if err != nil {
		return 0
	}
	now := time.Now()
	ran := 0
	for _, t := range tasks {
		if ctx.Err() != nil {
			break
		}
		if !t.Enabled {
			continue
		}
		interval := t.IntervalMinutes
		if interval <= 0 {
			interval = defaultIntervalMins
		}
		if t.LastRunAt != "" {
			if parsed, perr := time.Parse(time.RFC3339, t.LastRunAt); perr == nil {
				if now.Sub(parsed) < time.Duration(interval)*time.Minute {
					continue
				}
			}
		}
		ran++
		_, _ = s.RunRSSTask(ctx, t.ID)
	}
	subs, err := s.ListSubscriptions(ctx, "")
	if err == nil {
		defaults, _ := s.GetDefaultSettings(ctx)
		for _, sub := range subs {
			if ctx.Err() != nil {
				break
			}
			if sub.State == "completed" {
				if sub.AutoComplete && defaults.AutoComplete {
					if aErr := s.archiveCompleted(ctx, sub); aErr != nil {
						slog.Error("scheduled archive completed media subscription failed", "id", sub.ID, "name", sub.Name, "err", aErr)
					}
				}
				continue
			}
			interval := sub.IntervalMinutes
			if defaults.GlobalIntervalEnable {
				interval = defaults.IntervalMinutes
			}
			if interval <= 0 {
				interval = defaultIntervalMins
			}
			if sub.LastCheckAt != "" {
				if parsed, perr := time.Parse(time.RFC3339, sub.LastCheckAt); perr == nil {
					if now.Sub(parsed) < time.Duration(interval)*time.Minute {
						continue
					}
				}
			}
			_, _ = s.CheckOneSubscription(ctx, sub.ID)
		}
	}
	return ran
}

// StartScheduler runs periodic checks for custom RSS tasks and media subscriptions.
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
				s.RunDueTasks(ctx)
			}
		}
	}()
}

func (s *Service) fetchTaskItems(ctx context.Context, task RSSTask) ([]rss.Item, error) {
	var proxyURL string
	if task.UseProxy && s.recognizer != nil {
		_, proxyURL = s.recognizer.LoadTMDBAndProxy(ctx)
	}
	if task.Format != "json" {
		feed, err := rss.FetchXML(ctx, task.RSSURL, proxyURL)
		if err != nil {
			return nil, err
		}
		return feed.Items, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(task.RSSURL), nil)
	if err != nil {
		return nil, err
	}
	cli := rss.BuildHTTPClient(proxyURL, 20*time.Second, false)
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("JSON RSS 返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var rawList []struct {
		Title     string `json:"title"`
		Name      string `json:"name"`
		Enclosure string `json:"enclosure"`
		URL       string `json:"url"`
		Link      string `json:"link"`
		Size      int64  `json:"size"`
	}
	if err := json.Unmarshal(body, &rawList); err != nil {
		var wrapper struct {
			Items []struct {
				Title     string `json:"title"`
				Name      string `json:"name"`
				Enclosure string `json:"enclosure"`
				URL       string `json:"url"`
				Link      string `json:"link"`
				Size      int64  `json:"size"`
			} `json:"items"`
		}
		if err2 := json.Unmarshal(body, &wrapper); err2 != nil {
			return nil, fmt.Errorf("解析 JSON RSS 失败：%w", err)
		}
		rawList = wrapper.Items
	}
	out := make([]rss.Item, 0, len(rawList))
	for _, r := range rawList {
		title := firstNonEmpty(r.Title, r.Name)
		enc := firstNonEmpty(r.Enclosure, r.URL, r.Link)
		if title == "" || enc == "" {
			continue
		}
		out = append(out, rss.Item{
			Title:     title,
			Enclosure: enc,
			Link:      r.Link,
			SizeBytes: r.Size,
		})
	}
	return out, nil
}

func (s *Service) isEnclosureProcessed(ctx context.Context, enc string) bool {
	var count int
	err := s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(1) FROM rss_history WHERE enclosure = ?`, enc).Scan(&count)
	return err == nil && count > 0
}

func (s *Service) recordRSSHistory(ctx context.Context, task RSSTask, title, enc, mtype string, tmdbID, season, episode int, sizeBytes int64) {
	_, _ = s.db.SQL().ExecContext(ctx, `
		INSERT INTO rss_history (task_id, task_name, title, enclosure, media_type, tmdb_id, season, episode, size_bytes, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'downloaded', ?)`,
		task.ID, task.Name, title, enc, mtype, tmdbID, season, episode, sizeBytes, time.Now().Format(time.RFC3339),
	)
	_, _ = s.db.SQL().ExecContext(ctx, `
		DELETE FROM rss_history
		WHERE id NOT IN (SELECT id FROM rss_history ORDER BY id DESC LIMIT ?)`, maxRSSHistoryRecords)
}

func (s *Service) updateTaskStatus(ctx context.Context, id int64, status string) {
	now := time.Now().Format(time.RFC3339)
	_, _ = s.db.SQL().ExecContext(ctx, `UPDATE rss_tasks SET last_run_at = ?, last_status = ?, updated_at = ? WHERE id = ?`, now, status, now, id)
}

func (s *Service) saveMediaSub(ctx context.Context, sub MediaSubscription) error {
	if sub.LackEpisodes == nil {
		sub.LackEpisodes = []int{}
	}
	if sub.DownloadedEpisodes == nil {
		sub.DownloadedEpisodes = []int{}
	}
	if sub.QuickIncludes == nil {
		sub.QuickIncludes = []string{}
	}
	if sub.DownloadedEnclosures == nil {
		sub.DownloadedEnclosures = []string{}
	}
	if sub.IntervalMinutes <= 0 {
		sub.IntervalMinutes = defaultIntervalMins
	}
	lackJSON, _ := json.Marshal(sub.LackEpisodes)
	dlJSON, _ := json.Marshal(sub.DownloadedEpisodes)
	quickJSON, _ := json.Marshal(sub.QuickIncludes)
	encJSON, _ := json.Marshal(sub.DownloadedEnclosures)
	_, err := s.db.SQL().ExecContext(ctx, `
		UPDATE media_subscriptions SET
			name=?, year=?, tmdb_id=?, season=?, poster_url=?, overview=?, keyword=?, subgroup=?,
			include_rule=?, exclude_rule=?, min_size_mb=?, max_size_mb=?, start_episode=?, total_episodes=?,
			manual_total_episodes=?, tmdb_ep_check_count=?, next_tmdb_ep_check_ts=?,
			lack_episodes_json=?, downloaded_episodes_json=?, save_path=?, category=?, tags=?, downloader_id=?,
			over_edition=?, interval_minutes=?, state=?, note=?, last_check_at=?, updated_at=?,
			enabled=?, hidden=?, auto_complete=?, quick_includes_json=?, downloaded_enclosures_json=?
		WHERE id = ?`,
		sub.Name, sub.Year, sub.TMDBID, sub.Season, sub.PosterURL, sub.Overview, sub.Keyword, sub.Subgroup,
		sub.IncludeRule, sub.ExcludeRule, sub.MinSizeMB, sub.MaxSizeMB, maxInt(sub.StartEpisode, 1), sub.TotalEpisodes,
		boolToInt(sub.ManualTotalEpisodes), sub.TMDBEpCheckCount, sub.NextTMDBEpCheckTS,
		string(lackJSON), string(dlJSON), sub.SavePath, sub.Category, sub.Tags, strings.TrimSpace(sub.DownloaderID),
		boolToInt(sub.OverEdition), sub.IntervalMinutes, sub.State, sub.Note, sub.LastCheckAt, sub.UpdatedAt,
		boolToInt(sub.Enabled), boolToInt(sub.Hidden), boolToInt(sub.AutoComplete), string(quickJSON), string(encJSON), sub.ID,
	)
	return err
}

func matchActiveSubscription(subs []MediaSubscription, tmdbID int, parsedTitle, mediaType string, season int) *MediaSubscription {
	for i := range subs {
		sub := &subs[i]
		if !sub.Enabled || sub.State != "active" {
			continue
		}
		if tmdbID > 0 && sub.TMDBID == tmdbID {
			if sub.MediaType == "movie" || sub.Season == season || season == 0 {
				return sub
			}
		}
		if parsedTitle != "" && strings.EqualFold(sub.Name, parsedTitle) {
			if sub.MediaType == mediaType && (sub.MediaType == "movie" || sub.Season == season || season == 0) {
				return sub
			}
		}
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMediaSub(r rowScanner) (MediaSubscription, error) {
	var sub MediaSubscription
	var lackJSON, dlJSON, quickJSON, encJSON string
	var over, enabled, hidden, autoComp, manualTotal int
	if err := r.Scan(
		&sub.ID, &sub.MediaType, &sub.Name, &sub.Year, &sub.TMDBID, &sub.Season,
		&sub.PosterURL, &sub.Overview, &sub.Keyword, &sub.Subgroup, &sub.IncludeRule, &sub.ExcludeRule,
		&sub.MinSizeMB, &sub.MaxSizeMB, &sub.StartEpisode, &sub.TotalEpisodes,
		&manualTotal, &sub.TMDBEpCheckCount, &sub.NextTMDBEpCheckTS,
		&lackJSON, &dlJSON,
		&sub.SavePath, &sub.Category, &sub.Tags, &sub.DownloaderID, &over, &sub.IntervalMinutes, &sub.State, &sub.Note,
		&sub.LastCheckAt, &sub.CreatedAt, &sub.UpdatedAt,
		&enabled, &hidden, &autoComp, &quickJSON, &encJSON,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MediaSubscription{}, errors.New("未找到该订阅条目")
		}
		return MediaSubscription{}, err
	}
	if sub.StartEpisode < 1 {
		sub.StartEpisode = 1
	}
	sub.ManualTotalEpisodes = manualTotal == 1
	sub.OverEdition = over == 1
	sub.Enabled = enabled == 1
	sub.Hidden = hidden == 1
	sub.AutoComplete = autoComp == 1
	_ = json.Unmarshal([]byte(lackJSON), &sub.LackEpisodes)
	_ = json.Unmarshal([]byte(dlJSON), &sub.DownloadedEpisodes)
	_ = json.Unmarshal([]byte(quickJSON), &sub.QuickIncludes)
	_ = json.Unmarshal([]byte(encJSON), &sub.DownloadedEnclosures)
	if sub.LackEpisodes == nil {
		sub.LackEpisodes = []int{}
	}
	if sub.DownloadedEpisodes == nil {
		sub.DownloadedEpisodes = []int{}
	}
	if sub.QuickIncludes == nil {
		sub.QuickIncludes = []string{}
	}
	if sub.DownloadedEnclosures == nil {
		sub.DownloadedEnclosures = []string{}
	}
	return sub, nil
}

func scanRSSTask(r rowScanner) (RSSTask, error) {
	var t RSSTask
	var rec, proxy, enabled, notifyEnabled int
	var seenJSON, pendingJSON string
	if err := r.Scan(
		&t.ID, &t.Name, &t.RSSURL, &t.Format, &t.Mode, &rec, &t.IncludeRule, &t.ExcludeRule,
		&t.MinSizeMB, &t.MaxSizeMB, &t.IntervalMinutes, &t.SavePath, &t.Category, &t.Tags, &t.DownloaderID,
		&proxy, &enabled, &notifyEnabled, &t.NotifyIntervalDays, &seenJSON, &pendingJSON,
		&t.LastNotifyAt, &t.LastRunAt, &t.LastStatus, &t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RSSTask{}, errors.New("未找到该 RSS 任务")
		}
		return RSSTask{}, err
	}
	t.RecognizeEnabled = rec == 1
	t.UseProxy = proxy == 1
	t.Enabled = enabled == 1
	t.NotifyEnabled = notifyEnabled == 1
	_ = json.Unmarshal([]byte(seenJSON), &t.seenKeys)
	_ = json.Unmarshal([]byte(pendingJSON), &t.pendingNotify)
	if t.seenKeys == nil {
		t.seenKeys = []string{}
	}
	if t.pendingNotify == nil {
		t.pendingNotify = []RSSPendingNotifyItem{}
	}
	t.PendingNotifyCount = len(t.pendingNotify)
	return t, nil
}

var reMagnetBTIH = regexp.MustCompile(`(?i)xt=urn:btih:([a-z0-9]{32,40})`)

func extractMagnetBTIH(raw string) string {
	m := reMagnetBTIH.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) == 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

func normalizeRSSTitleKey(title string) string {
	s := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(title)), " "))
	if s == "" {
		return ""
	}
	return "title:" + s
}

func rssItemIdentityKey(it rss.Item) string {
	if h := extractMagnetBTIH(it.Enclosure); h != "" {
		return "btih:" + h
	}
	if h := extractMagnetBTIH(it.Link); h != "" {
		return "btih:" + h
	}
	if g := strings.TrimSpace(it.GUID); g != "" {
		return "guid:" + g
	}
	if l := strings.TrimSpace(it.Link); l != "" {
		return "link:" + l
	}
	if e := strings.TrimSpace(it.Enclosure); e != "" {
		return "enc:" + e
	}
	return normalizeRSSTitleKey(it.Title)
}

func rssItemMatchSeen(it rss.Item, seenSet map[string]struct{}) bool {
	for _, candidate := range []string{
		rssItemIdentityKey(it),
		normalizeRSSTitleKey(it.Title),
		strings.TrimSpace(it.Enclosure),
		strings.TrimSpace(it.GUID),
		strings.TrimSpace(it.Link),
	} {
		if candidate != "" {
			if _, ok := seenSet[candidate]; ok {
				return true
			}
		}
	}
	return false
}

func parseRSSPubDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		time.RFC822Z,
		time.RFC822,
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05 -0700",
		"2006-01-02T15:04:05-07:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func formatRSSBytes(n int64) string {
	// Treat < 1 KB (e.g. DMHY dummy length="1" / "10") as unknown size instead of rendering "(0 KB)".
	if n < 1024 {
		return ""
	}
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	f := float64(n)
	switch {
	case f >= gb:
		return fmt.Sprintf("%.1f GB", f/gb)
	case f >= mb:
		return fmt.Sprintf("%.0f MB", f/mb)
	default:
		return fmt.Sprintf("%.0f KB", f/kb)
	}
}

func (s *Service) saveRSSTaskNotifyState(ctx context.Context, taskID int64, seen []string, pending []RSSPendingNotifyItem, lastNotifyAt string) {
	if len(seen) > 3000 {
		seen = seen[len(seen)-3000:]
	}
	if len(pending) > 100 {
		pending = pending[:100]
	}
	seenJSON, _ := json.Marshal(seen)
	pendingJSON, _ := json.Marshal(pending)
	_, _ = s.db.SQL().ExecContext(ctx,
		`UPDATE rss_tasks SET seen_keys_json = ?, pending_notify_json = ?, last_notify_at = ? WHERE id = ?`,
		string(seenJSON), string(pendingJSON), lastNotifyAt, taskID,
	)
}

func (s *Service) processRSSUpdateNotification(ctx context.Context, task *RSSTask, items []rss.Item) string {
	now := time.Now()
	nowStr := now.Format(time.RFC3339)

	// First run baseline: record existing feed items silently without flooding notifications.
	if len(task.seenKeys) == 0 && strings.TrimSpace(task.LastNotifyAt) == "" {
		baseline := make([]string, 0, len(items)*2)
		seen := make(map[string]struct{}, len(items)*2)
		addBaselineKey := func(k string) {
			if k == "" {
				return
			}
			if _, ok := seen[k]; ok {
				return
			}
			seen[k] = struct{}{}
			baseline = append(baseline, k)
		}
		for _, it := range items {
			addBaselineKey(rssItemIdentityKey(it))
			addBaselineKey(normalizeRSSTitleKey(it.Title))
		}
		if len(baseline) > 0 {
			task.seenKeys = baseline
			task.LastNotifyAt = nowStr
			s.saveRSSTaskNotifyState(ctx, task.ID, task.seenKeys, task.pendingNotify, task.LastNotifyAt)
			return "已建立更新基线，后续新发布将按频率通知"
		}
		return "暂无条目"
	}

	seenSet := make(map[string]struct{}, len(task.seenKeys))
	for _, k := range task.seenKeys {
		seenSet[k] = struct{}{}
	}
	pendingSet := make(map[string]struct{}, len(task.pendingNotify)*2)
	for _, p := range task.pendingNotify {
		if p.Key != "" {
			pendingSet[p.Key] = struct{}{}
		}
		if tk := normalizeRSSTitleKey(p.Title); tk != "" {
			pendingSet[tk] = struct{}{}
		}
	}

	// Publication time guard: ignore stale historical posts whose pubDate precedes the last notification/baseline
	// (with a 6-hour tolerance for RSS cache lag or minor timezone/clock differences).
	var pubCutoff time.Time
	if lastT, err := time.Parse(time.RFC3339, strings.TrimSpace(task.LastNotifyAt)); err == nil {
		pubCutoff = lastT.Add(-6 * time.Hour)
	}

	addSeen := func(k string) {
		if k == "" {
			return
		}
		if _, ok := seenSet[k]; ok {
			return
		}
		seenSet[k] = struct{}{}
		task.seenKeys = append(task.seenKeys, k)
	}

	newFound := make([]RSSPendingNotifyItem, 0)
	for _, it := range items {
		k := rssItemIdentityKey(it)
		tk := normalizeRSSTitleKey(it.Title)
		if k == "" && tk == "" {
			continue
		}
		if rssItemMatchSeen(it, seenSet) {
			// Ensure canonical keys (e.g. btih + title) are recorded for legacy entries too.
			addSeen(k)
			addSeen(tk)
			continue
		}
		addSeen(k)
		addSeen(tk)

		// Skip old posts that drifted back into the feed or changed tracker/link params.
		if !pubCutoff.IsZero() {
			if pubTime, ok := parseRSSPubDate(it.PubDate); ok && pubTime.Before(pubCutoff) {
				continue
			}
		}

		ok, _ := rss.MatchRule(it.Title, it.SizeBytes, task.IncludeRule, task.ExcludeRule, task.MinSizeMB, task.MaxSizeMB)
		if !ok {
			continue
		}
		if _, dup := pendingSet[k]; dup {
			continue
		}
		if tk != "" {
			if _, dup := pendingSet[tk]; dup {
				continue
			}
		}
		if k != "" {
			pendingSet[k] = struct{}{}
		}
		if tk != "" {
			pendingSet[tk] = struct{}{}
		}
		newFound = append(newFound, RSSPendingNotifyItem{
			Key:       k,
			Title:     strings.TrimSpace(it.Title),
			Link:      strings.TrimSpace(it.Link),
			SizeBytes: it.SizeBytes,
		})
	}
	if len(newFound) > 0 {
		// Prepend newest discoveries so digest lists freshest items first.
		task.pendingNotify = append(newFound, task.pendingNotify...)
	}

	due := false
	if len(task.pendingNotify) > 0 {
		if task.NotifyIntervalDays <= 0 || strings.TrimSpace(task.LastNotifyAt) == "" {
			due = true
		} else if lastT, err := time.Parse(time.RFC3339, task.LastNotifyAt); err != nil {
			due = true
		} else if now.Sub(lastT) >= time.Duration(task.NotifyIntervalDays)*24*time.Hour {
			due = true
		}
	}

	if due {
		count := len(task.pendingNotify)
		var periodLabel string
		if task.NotifyIntervalDays <= 0 {
			periodLabel = "本次巡检"
		} else if task.NotifyIntervalDays == 1 {
			periodLabel = "近 1 天"
		} else {
			periodLabel = fmt.Sprintf("近 %d 天", task.NotifyIntervalDays)
		}
		maxShow := 10
		if count < maxShow {
			maxShow = count
		}
		lines := make([]string, 0, maxShow+3)
		lines = append(lines, fmt.Sprintf("%s共发现 %d 条新发布：", periodLabel, count))
		for i := 0; i < maxShow; i++ {
			p := task.pendingNotify[i]
			sz := formatRSSBytes(p.SizeBytes)
			if sz != "" {
				lines = append(lines, fmt.Sprintf("%d. %s (%s)", i+1, p.Title, sz))
			} else {
				lines = append(lines, fmt.Sprintf("%d. %s", i+1, p.Title))
			}
		}
		if count > maxShow {
			lines = append(lines, fmt.Sprintf("……等共 %d 条更新", count))
		}
		lines = append(lines, "💡 可前往「影视订阅 → 通用 RSS → 浏览资源」查看或一键下载")

		firstTitle := task.pendingNotify[0].Title
		simpleText := fmt.Sprintf("%s 新增 %d 条更新：%s", task.Name, count, firstTitle)
		if count > 1 {
			simpleText += " 等"
		}

		s.notify(ctx, notify.Message{
			Event:          notify.EventSubscribe,
			Title:          fmt.Sprintf("📡 RSS 更新提醒 · %s（新增 %d 条）", task.Name, count),
			Text:           strings.Join(lines, "\n"),
			SimplifiedText: simpleText,
		})

		task.pendingNotify = []RSSPendingNotifyItem{}
		task.LastNotifyAt = nowStr
		s.saveRSSTaskNotifyState(ctx, task.ID, task.seenKeys, task.pendingNotify, task.LastNotifyAt)
		return fmt.Sprintf("已推送更新通知（%d 条）", count)
	}

	s.saveRSSTaskNotifyState(ctx, task.ID, task.seenKeys, task.pendingNotify, task.LastNotifyAt)
	if len(task.pendingNotify) > 0 {
		return fmt.Sprintf("新增 %d 条，已攒 %d 条待每 %d 天汇总通知", len(newFound), len(task.pendingNotify), task.NotifyIntervalDays)
	}
	return "暂无新发布"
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

func containsInt(items []int, target int) bool {
	for _, x := range items {
		if x == target {
			return true
		}
	}
	return false
}

func removeInt(items []int, target int) []int {
	out := make([]int, 0, len(items))
	for _, x := range items {
		if x != target {
			out = append(out, x)
		}
	}
	return out
}
