package recognizer

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	courPartNumRe = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(【（/\\])(?:part|cour)[\s._\-]*([2-4])(?:$|[\s._\-\]\)】）/\\])`)
	courOrdinalRe = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(【（/\\])(2nd|3rd|4th)[\s._\-]*(?:cour|part)(?:$|[\s._\-\]\)】）/\\])`)
	courRomanRe   = regexp.MustCompile(`(?:^|[\s._\-\[\(【（/\\])(?:Part|Cour)[\s._\-]*(II|III|IV)(?:$|[\s._\-\]\)】）/\\])`)
	courCNRe      = regexp.MustCompile(`(?:下半季?|下篇|后篇|後半|後篇|第[2二]部分|第[2二]クール)`)
)

// ExtractCourPartNumber detects split-cour / second-half markers (e.g. "Part 2", "2nd Cour", "下半") in a path or filename.
// Returns 2, 3, or 4 when found, or 0 otherwise.
func ExtractCourPartNumber(sample string) int {
	s := strings.TrimSpace(sample)
	if s == "" {
		return 0
	}
	if m := courPartNumRe.FindStringSubmatch(s); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 2 {
			return n
		}
	}
	if m := courOrdinalRe.FindStringSubmatch(s); len(m) > 1 {
		switch strings.ToLower(m[1]) {
		case "2nd":
			return 2
		case "3rd":
			return 3
		case "4th":
			return 4
		}
	}
	if m := courRomanRe.FindStringSubmatch(s); len(m) > 1 {
		switch m[1] {
		case "II":
			return 2
		case "III":
			return 3
		case "IV":
			return 4
		}
	}
	if courCNRe.MatchString(s) {
		return 2
	}
	return 0
}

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

// FindAirDateGapStarts returns episode numbers (>1) where a >=75-day split-cour broadcast gap begins.
func FindAirDateGapStarts(episodes []SeasonEpisodeInfo) []int {
	if len(episodes) == 0 {
		return nil
	}
	sorted := append([]SeasonEpisodeInfo(nil), episodes...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].EpisodeNumber < sorted[j].EpisodeNumber
	})

	var gapStarts []int
	lastStart := 1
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
		if hasPrev && gapDays >= courAirGapDays && (epDelta == 1 || gapDays/float64(epDelta) >= 35) && ep.EpisodeNumber > lastStart {
			gapStarts = append(gapStarts, ep.EpisodeNumber)
			lastStart = ep.EpisodeNumber
		}
		prevDate = curDate
		prevEpNum = ep.EpisodeNumber
		hasPrev = true
	}
	return gapStarts
}

// HasAirDateGapAtEpisode reports whether targetEp marks the beginning of a split-cour after a >=75-day hiatus.
func HasAirDateGapAtEpisode(episodes []SeasonEpisodeInfo, targetEp int) bool {
	if targetEp <= 1 {
		return false
	}
	for _, ep := range FindAirDateGapStarts(episodes) {
		if ep == targetEp {
			return true
		}
	}
	return false
}

// InferOffsetFromAirDateGaps locates the starting offset of split cours inside a TMDB season
// by detecting air-date gaps >= 75 days between consecutive episodes.
func InferOffsetFromAirDateGaps(s1Episodes []SeasonEpisodeInfo, subSeason int) int {
	if len(s1Episodes) == 0 || subSeason < 2 {
		return 0
	}
	gapStarts := FindAirDateGapStarts(s1Episodes)
	targetIdx := subSeason - 2
	if targetIdx >= 0 && targetIdx < len(gapStarts) {
		startEp := gapStarts[targetIdx]
		if startEp > 1 {
			return startEp - 1
		}
	}
	return 0
}

// shouldKeepContinuousEpisode reports whether episodes labeled under a higher season
// (e.g. S02E13..S02E17 when TMDB merges Part 1+2 into S01 with offset=12) are already
// continuously numbered and must NOT have resolved added a second time.
func shouldKeepContinuousEpisode(curMin, curMax, beginEp, resolved, seasonTotal int) bool {
	if curMin <= resolved {
		return false
	}
	if curMax > curMin {
		return true
	}
	if beginEp == resolved+1 {
		return true
	}
	if seasonTotal > 0 && beginEp <= seasonTotal && beginEp+resolved >= seasonTotal {
		return true
	}
	return false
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

	// Direction B-Part: Explicit split-cour marker inside an existing TMDB season (e.g. "S02 Part 2 - 01" -> S02E13).
	if partNum := ExtractCourPartNumber(sampleName); partNum >= 2 && curSeason <= maxTMDBSeason {
		if _, exists := seasonEpMap[curSeason]; exists {
			if resolved := s.resolveSeasonPartOffset(ctx, info, curSeason, partNum, sampleName); resolved > 0 {
				if beginEp <= resolved {
					ne := endEp
					if ne > 0 {
						ne += resolved
					}
					return curSeason, beginEp + resolved, ne
				}
			}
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
			if shouldKeepContinuousEpisode(curMin, curMax, beginEp, resolved, s1Total) {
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

	// Direction B-Overflow: TMDB has >= 2 seasons, but fansub labeled a season beyond maxTMDBSeason
	// (e.g. TMDB has S1 & S2 merged cour, fansub calls S2 Part 2 "S03E01").
	if len(regSeasons) >= 2 && curSeason > maxTMDBSeason {
		partIdx := curSeason - maxTMDBSeason + 1
		lastTotal := seasonEpMap[maxTMDBSeason]
		if resolved := s.resolveSeasonPartOffset(ctx, info, maxTMDBSeason, partIdx, sampleName); resolved > 0 {
			if shouldKeepContinuousEpisode(curMin, curMax, beginEp, resolved, lastTotal) {
				return maxTMDBSeason, beginEp, endEp
			}
			ne := endEp
			if ne > 0 {
				ne += resolved
			}
			return maxTMDBSeason, beginEp + resolved, ne
		}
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

// PrevRegularSeasonEpisodes returns the sum of episode counts for all regular TMDB seasons
// strictly preceding targetSeason (1 <= SeasonNumber < targetSeason).
func PrevRegularSeasonEpisodes(seasons []SeasonSummary, targetSeason int) int {
	if targetSeason <= 1 || len(seasons) == 0 {
		return 0
	}
	total := 0
	for _, ss := range seasons {
		if ss.SeasonNumber > 0 && ss.SeasonNumber < targetSeason && ss.EpisodeCount > 0 {
			total += ss.EpisodeCount
		}
	}
	return total
}

// ResolveSeasonPartOffset resolves the episode offset for a split-cour part (partIdx >= 2)
// inside tmdbSeason using the 90-day cache, AI resolver, and 75-day air-date gap fallback.
func (s *Service) ResolveSeasonPartOffset(ctx context.Context, info *TMDBInfo, tmdbSeason, partIdx int, sampleName string) int {
	if s == nil {
		return 0
	}
	return s.resolveSeasonPartOffset(ctx, info, tmdbSeason, partIdx, sampleName)
}

func (s *Service) resolveMergedS1Offset(ctx context.Context, info *TMDBInfo, subSeason int, sampleName string) int {
	return s.resolveSeasonPartOffset(ctx, info, 1, subSeason, sampleName)
}

func (s *Service) resolveSeasonPartOffset(ctx context.Context, info *TMDBInfo, tmdbSeason, partIdx int, sampleName string) int {
	if info == nil || info.ID <= 0 || tmdbSeason <= 0 || partIdx < 2 {
		return 0
	}
	cacheKey := fmt.Sprintf("%d:%d", info.ID, partIdx)
	if tmdbSeason > 1 {
		cacheKey = fmt.Sprintf("%d:s%dp%d", info.ID, tmdbSeason, partIdx)
	}
	now := time.Now().Unix()

	if off := s.getCachedCourOffset(ctx, cacheKey, now); off > 0 {
		return off
	}

	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return 0
	}
	detail, err := s.tmdb.GetSeasonDetail(ctx, tmdbKey, proxy, info.ID, tmdbSeason)
	if err != nil || detail == nil || len(detail.Episodes) == 0 {
		return 0
	}

	offset := 0
	aiCfg, _ := s.GetAIConfig(ctx)
	if aiCfg.isReady() && s.ai != nil {
		offset = s.ai.ResolveCourEpisodeOffset(ctx, aiCfg, proxy, info.Title, info.OriginalTitle, partIdx, sampleName, detail.Episodes)
	}
	if offset <= 0 {
		offset = InferOffsetFromAirDateGaps(detail.Episodes, partIdx)
	}
	if offset > 0 {
		s.saveCachedCourOffset(ctx, cacheKey, cachedCourOffset{
			TMDBID:    info.ID,
			Season:    partIdx,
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
	return s.MapMikanEpisodeWithBatch(ctx, tmdbID, showName, season, episode, nil)
}

// MapMikanEpisodeWithBatch applies smart episode offset for a Mikan RSS item using feed-wide episode range stats
// so continuous numbering (e.g. 13..17) is accurately distinguished from restarted Part 2 numbering (01..13).
func (s *Service) MapMikanEpisodeWithBatch(ctx context.Context, tmdbID int, showName string, season, episode int, batch *BatchSeasonStats) (int, int) {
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
	newS, newB, _ := s.MapEpisodeWithTMDBSeasons(ctx, info, season, episode, 0, batch, showName)
	return newS, newB
}
