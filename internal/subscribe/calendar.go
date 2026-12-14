package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/feimao999/nastool-remake/internal/recognizer"
)

type calendarSeasonGroup struct {
	tmdbID             int
	season             int
	subName            string
	posterURL          string
	source             string // "tv" | "mikan" | "both"
	subID              int64
	mikanSubID         string
	downloadedEpisodes map[int]bool
	libraryEpisodes    map[int]bool
}

// GetCalendar builds the unified 订阅日历 combining active Movie, TV, and Mikan subscriptions,
// deduplicating TV/Mikan series by tmdbId_season just like legacy get_movie_rss_items + get_tv_rss_items.
func (s *Service) GetCalendar(ctx context.Context) (*CalendarResponse, error) {
	out := &CalendarResponse{
		Events:      []CalendarEvent{},
		MikanWeekly: []CalendarMikanItem{},
	}

	tmdbKey, proxyURL := "", ""
	if s.recognizer != nil {
		tmdbKey, proxyURL = s.recognizer.LoadTMDBAndProxy(ctx)
	}

	subs, err := s.ListSubscriptions(ctx, "")
	if err != nil {
		return nil, err
	}

	var movieSubs []MediaSubscription
	seasonGroups := make(map[string]*calendarSeasonGroup)

	for _, sub := range subs {
		if sub.State == "paused" || sub.State == "completed" || sub.TMDBID <= 0 {
			continue
		}
		if sub.MediaType == "movie" {
			movieSubs = append(movieSubs, sub)
			continue
		}
		if sub.MediaType == "tv" {
			season := sub.Season
			if season <= 0 {
				season = 1
			}
			key := fmt.Sprintf("%d:%d", sub.TMDBID, season)
			dlSet := make(map[int]bool, len(sub.DownloadedEpisodes))
			for _, ep := range sub.DownloadedEpisodes {
				dlSet[ep] = true
			}
			libSet := make(map[int]bool, len(sub.LibraryEpisodes))
			for _, ep := range sub.LibraryEpisodes {
				libSet[ep] = true
			}
			seasonGroups[key] = &calendarSeasonGroup{
				tmdbID:             sub.TMDBID,
				season:             season,
				subName:            sub.Name,
				posterURL:          sub.PosterURL,
				source:             "tv",
				subID:              sub.ID,
				downloadedEpisodes: dlSet,
				libraryEpisodes:    libSet,
			}
		}
	}

	// Merge Mikan subscriptions (enabled) matching legacy MikanManager().get_calendar_mediainfos()
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, name, tmdb_id, season, poster_url, air_weekday, total_episodes, downloaded_episodes_json
		FROM mikan_subscriptions
		WHERE enabled = 1
		ORDER BY updated_at DESC`)
	if err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id, name, posterURL, dlJSON string
			var tmdbID, season, airWeekday, totalEp int
			if scanErr := rows.Scan(&id, &name, &tmdbID, &season, &posterURL, &airWeekday, &totalEp, &dlJSON); scanErr != nil {
				continue
			}
			if season <= 0 {
				season = 1
			}
			var dlSlice []int
			_ = json.Unmarshal([]byte(dlJSON), &dlSlice)
			out.MikanWeekly = append(out.MikanWeekly, CalendarMikanItem{
				ID:         id,
				Name:       name,
				PosterURL:  posterURL,
				Season:     season,
				TMDBID:     tmdbID,
				AirWeekday: airWeekday,
				Downloaded: len(dlSlice),
				Total:      totalEp,
			})
			if tmdbID <= 0 {
				continue
			}
			key := fmt.Sprintf("%d:%d", tmdbID, season)
			if existing, ok := seasonGroups[key]; ok {
				existing.source = "both"
				existing.mikanSubID = id
				if existing.posterURL == "" {
					existing.posterURL = posterURL
				}
				for _, ep := range dlSlice {
					existing.downloadedEpisodes[ep] = true
				}
			} else {
				dlSet := make(map[int]bool, len(dlSlice))
				for _, ep := range dlSlice {
					dlSet[ep] = true
				}
				seasonGroups[key] = &calendarSeasonGroup{
					tmdbID:             tmdbID,
					season:             season,
					subName:            name,
					posterURL:          posterURL,
					source:             "mikan",
					mikanSubID:         id,
					downloadedEpisodes: dlSet,
					libraryEpisodes:    make(map[int]bool),
				}
			}
		}
	}

	if strings.TrimSpace(tmdbKey) == "" || s.recognizer == nil {
		if len(movieSubs) > 0 || len(seasonGroups) > 0 {
			out.Warning = "未配置 TMDB API Key，无法自动拉取电影上映日与剧集首播日期"
		}
		return out, nil
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	// Fetch TMDB release dates for movies.
	for _, mv := range movieSubs {
		mv := mv
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			info, detailErr := s.recognizer.TMDB().GetDetail(ctx, tmdbKey, proxyURL, recognizer.MediaTypeMovie, mv.TMDBID)
			if detailErr != nil || info == nil || strings.TrimSpace(info.ReleaseDate) == "" {
				return
			}
			poster := mv.PosterURL
			if poster == "" && info.PosterPath != "" {
				poster = "/api/media/tmdb-image?path=" + url.QueryEscape(info.PosterPath)
			}
			year := mv.Year
			if year == "" && len(info.ReleaseDate) >= 4 {
				year = info.ReleaseDate[:4]
			}
			ev := CalendarEvent{
				ID:        fmt.Sprintf("movie:%d", mv.ID),
				Source:    "movie",
				MediaType: "movie",
				Title:     mv.Name,
				SubName:   mv.Name,
				Date:      info.ReleaseDate,
				Year:      year,
				PosterURL: poster,
				Rating:    info.VoteAverage,
				TMDBID:    mv.TMDBID,
				SubID:     mv.ID,
				InLibrary: mv.InLibrary,
			}
			mu.Lock()
			out.Events = append(out.Events, ev)
			mu.Unlock()
		}()
	}

	// Fetch TMDB season episode air dates for TV & Mikan series.
	for _, grp := range seasonGroups {
		grp := grp
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			detail, detailErr := s.recognizer.TMDB().GetSeasonDetail(ctx, tmdbKey, proxyURL, grp.tmdbID, grp.season)
			if detailErr != nil || detail == nil {
				return
			}
			poster := grp.posterURL
			if poster == "" && detail.PosterPath != "" {
				poster = "/api/media/tmdb-image?path=" + url.QueryEscape(detail.PosterPath)
			}
			// Enrich library episodes for Mikan-only entries when media server is configured.
			if len(grp.libraryEpisodes) == 0 && s.media != nil {
				check := s.media.CheckSeriesSeason(ctx, grp.tmdbID, grp.subName, "", grp.season)
				if check.Online {
					for _, ep := range check.Episodes {
						grp.libraryEpisodes[ep] = true
					}
				}
			}

			localEvents := make([]CalendarEvent, 0, len(detail.Episodes))
			for _, ep := range detail.Episodes {
				airDate := strings.TrimSpace(ep.AirDate)
				if airDate == "" {
					continue
				}
				title := fmt.Sprintf("%s 第%d季第%d集", grp.subName, grp.season, ep.EpisodeNumber)
				if grp.season == 1 {
					title = fmt.Sprintf("%s 第%d集", grp.subName, ep.EpisodeNumber)
				}
				year := ""
				if len(airDate) >= 4 {
					year = airDate[:4]
				}
				localEvents = append(localEvents, CalendarEvent{
					ID:            fmt.Sprintf("tv:%d:s%d:e%d", grp.tmdbID, grp.season, ep.EpisodeNumber),
					Source:        grp.source,
					MediaType:     "tv",
					Title:         title,
					SubName:       grp.subName,
					EpisodeTitle:  ep.Name,
					Date:          airDate,
					Year:          year,
					Season:        grp.season,
					EpisodeNumber: ep.EpisodeNumber,
					PosterURL:     poster,
					TMDBID:        grp.tmdbID,
					SubID:         grp.subID,
					MikanSubID:    grp.mikanSubID,
					Downloaded:    grp.downloadedEpisodes[ep.EpisodeNumber],
					InLibrary:     grp.libraryEpisodes[ep.EpisodeNumber],
				})
			}
			if len(localEvents) > 0 {
				mu.Lock()
				out.Events = append(out.Events, localEvents...)
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	sort.Slice(out.Events, func(i, j int) bool {
		if out.Events[i].Date != out.Events[j].Date {
			return out.Events[i].Date < out.Events[j].Date
		}
		if out.Events[i].SubName != out.Events[j].SubName {
			return out.Events[i].SubName < out.Events[j].SubName
		}
		return out.Events[i].EpisodeNumber < out.Events[j].EpisodeNumber
	})
	return out, nil
}
