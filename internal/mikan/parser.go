package mikan

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/feimao999/nastool-remake/internal/recognizer"
)

var (
	reRecapTitle = regexp.MustCompile(`(?i)(?:[\[【]\s*\d{1,3}\.5(?:\s*(?:v\d+|END|FIN))?\s*[\]】]|\s-\s*\d{1,3}\.5(?:\s|[\[【(._v]|$)|\b(?:S\d{1,2}E|EP)\d{1,3}\.5\b|第\s*\d{1,3}\.5\s*[话話集]|\b\d{1,3}\.5\b|总集篇|總集篇|総集編|回顾篇|回顧篇|\brecap\b)`)
	reBatchWord  = regexp.MustCompile(`(?i)(?:合集|全集|全\s*\d{1,4}\s*[话話集]|年度\s*TV\s*合集|季度合集|全季|\bbatch\b|\bcomplete\b)`)
	reBatchRange = regexp.MustCompile(`(?i)(?:[\[【(]\s*0*(\d{1,4})\s*[-~～]\s*0*(\d{1,4})(?:\s*(?:END|FIN|完|全))?\s*[\]】)]|第\s*0*(\d{1,4})\s*[-~～]\s*0*(\d{1,4})\s*[话話集]|\bE(?:P)?0*(\d{1,4})\s*[-~～]\s*E?(?:P)?0*(\d{1,4})\b)`)
	reRevision   = regexp.MustCompile(`(?i)(?:[\[【]\s*\d{1,4}\s*v([2-9])(?:\s*(?:END|FIN))?\s*[\]】]|\s-\s*\d{1,4}\s*v([2-9])(?:\s|[\[【(._]|$)|\bS\d{1,2}E\d{1,4}v([2-9])\b|\bEP?\d{1,4}v([2-9])\b|第\s*\d{1,4}\s*(?:v([2-9])\s*[话話集]|[话話集]\s*v([2-9]))|[\[【(]\s*v([2-9])\s*[\]】)])`)
	reSeasonEp   = regexp.MustCompile(`(?i)\bS(\d{1,2})E(\d{1,4})(?:v\d+)?\b`)
	reBracketEp  = regexp.MustCompile(`(?i)(?:[\[【]\s*(\d{1,3})(?:v\d+|[\s_]*(?:END|FIN))?\s*[\]】]|\s-\s*(\d{1,3})(?:v\d+|[\s_]*(?:END|FIN))?(?:\s|[\[【(.]|$)|第\s*(\d{1,4})(?:v\d+)?\s*[话話集]|\bEP?(\d{1,4})(?:v\d+)?\b)`)
	reLeadGroup  = regexp.MustCompile(`^[\[【]([^\]】]{1,35})[\]】]`)
)

// ParseMikanIDs extracts bangumiId and subgroupid query parameters from a Mikan RSS or Bangumi URL.
func ParseMikanIDs(rawURL string) (bangumiID, subgroupID string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", ""
	}
	q := u.Query()
	for k, vals := range q {
		if len(vals) == 0 {
			continue
		}
		lk := strings.ToLower(k)
		if lk == "bangumiid" {
			bangumiID = strings.TrimSpace(vals[0])
		} else if lk == "subgroupid" {
			subgroupID = strings.TrimSpace(vals[0])
		}
	}
	if bangumiID == "" {
		// Also support https://mikanani.me/Home/Bangumi/3456
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 3 && strings.EqualFold(parts[1], "Bangumi") {
			if _, err := strconv.Atoi(parts[2]); err == nil {
				bangumiID = parts[2]
			}
		}
	}
	return bangumiID, subgroupID
}

// ResolveRSSURL rewrites a Mikan URL host to customDomain when configured.
func ResolveRSSURL(rssURL, customDomain string) string {
	rssURL = strings.TrimSpace(rssURL)
	customDomain = strings.TrimSpace(customDomain)
	if rssURL == "" || customDomain == "" {
		return rssURL
	}
	if !strings.Contains(customDomain, "://") {
		customDomain = "https://" + customDomain
	}
	customParsed, err := url.Parse(customDomain)
	if err != nil || customParsed.Host == "" {
		return rssURL
	}
	origParsed, err := url.Parse(rssURL)
	if err != nil || origParsed.Host == "" {
		return rssURL
	}
	if strings.Contains(strings.ToLower(origParsed.Host), "mikan") {
		origParsed.Scheme = customParsed.Scheme
		origParsed.Host = customParsed.Host
		return origParsed.String()
	}
	return rssURL
}

// IsRecapEpisode detects recap / .5 episodes that should be skipped automatically (aligned with legacy NASTool).
func IsRecapEpisode(title string) bool {
	return reRecapTitle.MatchString(title)
}

// IsBatchOrCollection detects multi-episode batch / season collection packs (e.g. "[1-42]", "合集", "全集", "Batch").
func IsBatchOrCollection(title string) bool {
	s := strings.TrimSpace(title)
	if s == "" || IsRecapEpisode(s) {
		return false
	}
	if reBatchWord.MatchString(s) {
		return true
	}
	for _, m := range reBatchRange.FindAllStringSubmatch(s, -1) {
		var aStr, bStr string
		for i := 1; i+1 < len(m); i += 2 {
			if m[i] != "" && m[i+1] != "" {
				aStr, bStr = m[i], m[i+1]
				break
			}
		}
		if aStr == "" || bStr == "" {
			continue
		}
		a, errA := strconv.Atoi(aStr)
		b, errB := strconv.Atoi(bStr)
		if errA != nil || errB != nil || b <= a {
			continue
		}
		// Ignore year ranges like 2024-2025 or video dimensions like 1920-1080.
		if a >= 1900 && b >= 1900 {
			continue
		}
		return true
	}
	parsed := recognizer.ParseFilename(s, nil)
	if len(parsed.Episodes) > 1 {
		return true
	}
	return false
}

// ExtractRevisionVersion extracts v2/v3/... revision numbers from release titles (default 1).
func ExtractRevisionVersion(title string) int {
	maxVer := 1
	for _, m := range reRevision.FindAllStringSubmatch(title, -1) {
		for _, g := range m[1:] {
			if n, err := strconv.Atoi(g); err == nil && n > maxVer {
				maxVer = n
			}
		}
	}
	return maxVer
}

// FormatEpisodeKey formats season and episode into canonical SxxExx form.
func FormatEpisodeKey(season, episode int) string {
	if season < 0 {
		season = 1
	}
	if episode <= 0 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", season, episode)
}

// ExtractEpisode extracts canonical season & episode numbers from an anime release title.
func ExtractEpisode(title string, defaultSeason int) (season int, episode int) {
	if defaultSeason <= 0 {
		defaultSeason = 1
	}
	if strings.TrimSpace(title) == "" || IsRecapEpisode(title) || IsBatchOrCollection(title) {
		return defaultSeason, 0
	}
	if m := reSeasonEp.FindStringSubmatch(title); len(m) == 3 {
		sea, _ := strconv.Atoi(m[1])
		ep, _ := strconv.Atoi(m[2])
		if ep > 0 {
			return sea, ep
		}
	}
	if m := reBracketEp.FindStringSubmatch(title); len(m) > 1 {
		for _, g := range m[1:] {
			if g != "" {
				if ep, err := strconv.Atoi(g); err == nil && ep > 0 {
					return defaultSeason, ep
				}
			}
		}
	}
	parsed := recognizer.ParseFilename(title, nil)
	if len(parsed.Episodes) > 0 && parsed.Episodes[0] > 0 {
		sea := defaultSeason
		if parsed.HasSeason() && parsed.SeasonNumber() > 0 {
			sea = parsed.SeasonNumber()
		}
		return sea, parsed.Episodes[0]
	}
	return defaultSeason, 0
}

// ApplyOffset adjusts a parsed episode number using sub offset when enabled.
func ApplyOffset(season, episode, offset int, disableOffset bool) (int, int) {
	if episode <= 0 || disableOffset || offset == 0 {
		return season, episode
	}
	adj := episode + offset
	if adj <= 0 {
		adj = 1
	}
	return season, adj
}

// ExtractSubgroupHint extracts leading `[Subgroup]` release group tag from a sample title.
func ExtractSubgroupHint(title string) string {
	if m := reLeadGroup.FindStringSubmatch(strings.TrimSpace(title)); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// SanitizeSubgroupName strips accidentally scraped Mikan dropdown UI text from subgroup names.
func SanitizeSubgroupName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	noiseMarkers := []string{"已订阅", "订阅设置", "订阅语言", "仅会显示", "下方一览", "不再提示"}
	for _, marker := range noiseMarkers {
		if idx := strings.Index(s, marker); idx >= 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "[]【】 ")
	if len([]rune(s)) > 40 {
		s = string([]rune(s)[:40])
	}
	return strings.TrimSpace(s)
}

// MatchFilter evaluates Mikan quick presets, custom include, and custom exclude rules against a release title.
func MatchFilter(title string, quickIncludes []string, customInclude, customExclude string) (bool, string) {
	presetMap := make(map[string]QuickPreset, len(DefaultQuickPresets))
	for _, p := range DefaultQuickPresets {
		presetMap[p.Key] = p
	}
	for _, key := range quickIncludes {
		preset, ok := presetMap[key]
		if !ok {
			continue
		}
		if re, err := regexp.Compile("(?i)" + preset.Pattern); err == nil {
			if !re.MatchString(title) {
				return false, fmt.Sprintf("不含「%s」", preset.Label)
			}
		}
	}
	if inc := strings.TrimSpace(customInclude); inc != "" {
		matched := false
		if re, err := regexp.Compile("(?i)" + inc); err == nil {
			matched = re.MatchString(title)
		} else {
			matched = strings.Contains(strings.ToLower(title), strings.ToLower(inc))
		}
		if !matched {
			return false, fmt.Sprintf("未命中包含词：%s", inc)
		}
	}
	if exc := strings.TrimSpace(customExclude); exc != "" {
		hit := false
		if re, err := regexp.Compile("(?i)" + exc); err == nil {
			hit = re.MatchString(title)
		} else {
			hit = strings.Contains(strings.ToLower(title), strings.ToLower(exc))
		}
		if hit {
			return false, fmt.Sprintf("命中排除词：%s", exc)
		}
	}
	return true, "匹配通过"
}
