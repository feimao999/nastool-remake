package recognizer

import (
	"context"
	"fmt"
	"sort"
	"time"
)

const (
	configKeyCourOffsets = "recognizer.cour_offsets"
	courOffsetTTL        = 90 * 24 * time.Hour
	maxCourOffsetEntries = 256
	courAirGapDays       = 75
)

type cachedCourOffset struct {
	TMDBID    int   `json:"tmdbId"`
	Season    int   `json:"season"`
	Offset    int   `json:"offset"`
	UpdatedAt int64 `json:"updatedAt"`
}

// BatchSeasonStats describes episode ranges discovered in the same multi-file batch per season.
type BatchSeasonStats struct {
	Counts map[int]int // season -> unique episode count
	MinEp  map[int]int // season -> minimum episode number
	MaxEp  map[int]int // season -> maximum episode number
}

// BuildBatchSeasonStats computes per-season episode counts and bounds from pre-parsed items.
func BuildBatchSeasonStats(items []ParsedMeta) *BatchSeasonStats {
	sets := make(map[int]map[int]struct{})
	for _, p := range items {
		if p.Type == MediaTypeMovie || p.IsSpecial || len(p.Episodes) == 0 {
			continue
		}
		sea := p.SeasonNumber()
		if sea <= 0 {
			continue
		}
		if sets[sea] == nil {
			sets[sea] = make(map[int]struct{})
		}
		for _, ep := range p.Episodes {
			if ep > 0 {
				sets[sea][ep] = struct{}{}
			}
		}
	}
	if len(sets) == 0 {
		return nil
	}
	stats := &BatchSeasonStats{
		Counts: make(map[int]int, len(sets)),
		MinEp:  make(map[int]int, len(sets)),
		MaxEp:  make(map[int]int, len(sets)),
	}
	for s, epSet := range sets {
		stats.Counts[s] = len(epSet)
		minE, maxE := 0, 0
		for ep := range epSet {
			if minE == 0 || ep < minE {
				minE = ep
			}
			if ep > maxE {
				maxE = ep
			}
		}
		stats.MinEp[s] = minE
		stats.MaxEp[s] = maxE
	}
	return stats
}

// InferOffsetFromAirDateGaps locates the starting offset of split cours inside TMDB Season 1
// by detecting air-date gaps >= 75 days between consecutive episodes.
func InferOffsetFromAirDateGaps(s1Episodes []SeasonEpisodeInfo, subSeason int) int {
	if len(s1Episodes) == 0 || subSeason < 2 {
		return 0
	}
	sorted := append([]SeasonEpisodeInfo(nil), s1Episodes...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].EpisodeNumber < sorted[j].EpisodeNumber
	})

	courStarts := []int{1}
	var prevDate time.Time
	prevEpNum := 0
	hasPrev := false
	for _, ep := range sorted {
		if ep.EpisodeNumber <= 0 || len(ep.AirDate) < 10 {
			continue
		}
		curDate, err := time.Parse("2006-01-02", ep.AirDate[:10])
		if err != nil {
			continue
		}
		epDelta := ep.EpisodeNumber - prevEpNum
		if epDelta < 1 {
			epDelta = 1
		}
		gapDays := curDate.Sub(prevDate).Hours() / 24
		// Treat as a cour break only when consecutive (or average spacing far exceeds weekly) >= 75 days.
		if hasPrev && gapDays >= courAirGapDays && (epDelta == 1 || gapDays/float64(epDelta) >= 35) && ep.EpisodeNumber > courStarts[len(courStarts)-1] {
			courStarts = append(courStarts, ep.EpisodeNumber)
		}
		prevDate = curDate
		prevEpNum = ep.EpisodeNumber
		hasPrev = true
	}
	targetIdx := subSeason - 1
	if targetIdx < len(courStarts) {
		startEp := courStarts[targetIdx]
		if startEp > 1 {
			return startEp - 1
		}
	}
	return 0
}

// MapEpisodeWithTMDBSeasons performs bidirectional smart season/episode alignment against TMDB seasons:
// Direction A: TMDB splits seasons, fansub uses continuous absolute episode numbers (e.g. S02E13 -> S02E01).
// Direction B: TMDB merges multi-cour shows into S01, fansub labels S02E01 (mapped via batch/90d-cache/AI/air-date gap -> S01E13).
func (s *Service) MapEpisodeWithTMDBSeasons(
	ctx context.Context,
	info *TMDBInfo,
	curSeason, beginEp, endEp int,
	batch *BatchSeasonStats,
	sampleName string,
) (newSeason, newBeginEp, newEndEp int) {
	if info == nil || info.Type == MediaTypeMovie || curSeason <= 0 || beginEp <= 0 {
		return curSeason, beginEp, endEp
	}

	var regSeasons []SeasonSummary
	for _, ss := range info.Seasons {
		if ss.SeasonNumber > 0 {
			regSeasons = append(regSeasons, ss)
		}
	}
	if len(regSeasons) == 0 {
		return curSeason, beginEp, endEp
	}
	sort.Slice(regSeasons, func(i, j int) bool {
		return regSeasons[i].SeasonNumber < regSeasons[j].SeasonNumber
	})

	seasonEpMap := make(map[int]int, len(regSeasons))
	for _, ss := range regSeasons {
		seasonEpMap[ss.SeasonNumber] = ss.EpisodeCount
	}
	maxTMDBSeason := regSeasons[len(regSeasons)-1].SeasonNumber

	curMin := beginEp
	curMax := beginEp
	if endEp > beginEp {
		curMax = endEp
	}
	if batch != nil {
		if m := batch.MinEp[curSeason]; m > 0 {
			curMin = m
		}
		if m := batch.MaxEp[curSeason]; m > 0 {
			curMax = m
		}
	}

	// Direction B: TMDB has only Season 1, fansub labeled Season 2+
	if len(regSeasons) == 1 && maxTMDBSeason == 1 && curSeason >= 2 {
		s1Total := seasonEpMap[1]

		// B1: Same batch contains S01..S(curSeason-1)
		if batch != nil && len(batch.Counts) > 0 {
			hasAllPrev := true
			localOff := 0
			prevMax := 0
			for ps := 1; ps < curSeason; ps++ {
				cnt := batch.Counts[ps]
				if cnt <= 0 {
					hasAllPrev = false
					break
				}
				localOff += cnt
				if batch.MaxEp[ps] > prevMax {
					prevMax = batch.MaxEp[ps]
				}
			}
			if hasAllPrev && localOff > 0 {
				if prevMax > 0 && curMin > prevMax {
					return 1, beginEp, endEp
				}
				ne := endEp
				if ne > 0 {
					ne += localOff
				}
				return 1, beginEp + localOff, ne
			}
		}

		// B2: 90-day cache + TMDB S01 episode list -> AI / 75-day air-date gap fallback
		if resolved := s.resolveMergedS1Offset(ctx, info, curSeason, sampleName); resolved > 0 {
			if curMin > resolved && (curMax > curMin || (s1Total > 0 && beginEp <= s1Total && beginEp+resolved > s1Total)) {
				return 1, beginEp, endEp
			}
			ne := endEp
			if ne > 0 {
				ne += resolved
			}
			return 1, beginEp + resolved, ne
		}

		// B3: Offline continuous cour fallback inside S01 bounds
		if curMin >= 10 && (s1Total <= 0 || curMax <= s1Total) {
			return 1, beginEp, endEp
		}
		return curSeason, beginEp, endEp
	}

	// Direction A: TMDB has >= 2 seasons, fansub used continuous episode numbering
	if len(regSeasons) >= 2 {
		if curSeason >= 2 {
			if curEpCnt, ok := seasonEpMap[curSeason]; ok {
				prevTotal := 0
				for _, ss := range regSeasons {
					if ss.SeasonNumber < curSeason {
						prevTotal += ss.EpisodeCount
					}
				}
				if batch != nil && batch.MinEp[curSeason] > 0 && batch.MinEp[curSeason] <= prevTotal {
					return curSeason, beginEp, endEp
				}
				if prevTotal > 0 && beginEp > prevTotal && (curEpCnt <= 0 || beginEp > curEpCnt) {
					ne := endEp
					if ne > prevTotal {
						ne -= prevTotal
					} else {
						ne = 0
					}
					return curSeason, beginEp - prevTotal, ne
				}
			}
		} else if curSeason == 1 {
			s1Cnt := seasonEpMap[1]
			if s1Cnt > 0 && beginEp > s1Cnt {
				running := 0
				for idx, ss := range regSeasons {
					isLast := idx == len(regSeasons)-1
					if ss.EpisodeCount > 0 && beginEp <= running+ss.EpisodeCount {
						ne := 0
						if endEp > running && endEp <= running+ss.EpisodeCount {
							ne = endEp - running
						}
						return ss.SeasonNumber, beginEp - running, ne
					}
					if isLast && beginEp > running {
						ne := 0
						if endEp > running {
							ne = endEp - running
						}
						return ss.SeasonNumber, beginEp - running, ne
					}
					if ss.EpisodeCount > 0 {
						running += ss.EpisodeCount
					}
				}
			}
		}
	}

	return curSeason, beginEp, endEp
}

func (s *Service) resolveMergedS1Offset(ctx context.Context, info *TMDBInfo, subSeason int, sampleName string) int {
	if info == nil || info.ID <= 0 || subSeason < 2 {
		return 0
	}
	cacheKey := fmt.Sprintf("%d:%d", info.ID, subSeason)
	now := time.Now().Unix()

	if off := s.getCachedCourOffset(ctx, cacheKey, now); off > 0 {
		return off
	}

	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return 0
	}
	s1Detail, err := s.tmdb.GetSeasonDetail(ctx, tmdbKey, proxy, info.ID, 1)
	if err != nil || s1Detail == nil || len(s1Detail.Episodes) == 0 {
		return 0
	}

	offset := 0
	aiCfg, _ := s.GetAIConfig(ctx)
	if aiCfg.isReady() && s.ai != nil {
		offset = s.ai.ResolveCourEpisodeOffset(ctx, aiCfg, proxy, info.Title, info.OriginalTitle, subSeason, sampleName, s1Detail.Episodes)
	}
	if offset <= 0 {
		offset = InferOffsetFromAirDateGaps(s1Detail.Episodes, subSeason)
	}
	if offset > 0 {
		s.saveCachedCourOffset(ctx, cacheKey, cachedCourOffset{
			TMDBID:    info.ID,
			Season:    subSeason,
			Offset:    offset,
			UpdatedAt: now,
		})
	}
	return offset
}

func (s *Service) getCachedCourOffset(ctx context.Context, key string, nowUnix int64) int {
	if s.db == nil {
		return 0
	}
	var store map[string]cachedCourOffset
	ok, err := s.db.GetConfig(ctx, configKeyCourOffsets, &store)
	if err != nil || !ok || len(store) == 0 {
		return 0
	}
	entry, found := store[key]
	if !found || entry.Offset <= 0 {
		return 0
	}
	if entry.UpdatedAt > 0 && time.Unix(nowUnix, 0).Sub(time.Unix(entry.UpdatedAt, 0)) > courOffsetTTL {
		return 0
	}
	return entry.Offset
}

func (s *Service) saveCachedCourOffset(ctx context.Context, key string, entry cachedCourOffset) {
	if s.db == nil || entry.Offset <= 0 {
		return
	}
	store := make(map[string]cachedCourOffset)
	_, _ = s.db.GetConfig(ctx, configKeyCourOffsets, &store)
	if len(store) >= maxCourOffsetEntries {
		// Evict expired or oldest entry
		var oldestKey string
		var oldestTs int64 = 1<<62 - 1
		for k, v := range store {
			if v.UpdatedAt < oldestTs {
				oldestTs = v.UpdatedAt
				oldestKey = k
			}
		}
		if oldestKey != "" {
			delete(store, oldestKey)
		}
	}
	store[key] = entry
	_ = s.db.SetConfig(ctx, configKeyCourOffsets, store)
}

// MapMikanEpisode applies smart episode offset for a Mikan RSS item when global SmartEpisodeOffset is enabled.
func (s *Service) MapMikanEpisode(ctx context.Context, tmdbID int, showName string, season, episode int) (int, int) {
	if s == nil || tmdbID <= 0 || season <= 0 || episode <= 0 {
		return season, episode
	}
	aiCfg, _ := s.GetAIConfig(ctx)
	if !aiCfg.SmartEpisodeOffset {
		return season, episode
	}
	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return season, episode
	}
	info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, MediaTypeTV, tmdbID)
	if err != nil || info == nil {
		return season, episode
	}
	newS, newB, _ := s.MapEpisodeWithTMDBSeasons(ctx, info, season, episode, 0, nil, showName)
	return newS, newB
}
