package recognizer

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// CollectionDirPlan holds a planned TMDB/season/offset mapping for one subdirectory in a complex collection.
type CollectionDirPlan struct {
	DirKey        string    `json:"dir"`
	TMDBID        int       `json:"tmdbId,omitempty"`
	MediaType     MediaType `json:"mediaType,omitempty"`
	Season        int       `json:"season,omitempty"`
	EpisodeOffset int       `json:"episodeOffset,omitempty"`
	Reason        string    `json:"reason,omitempty"`
}

// CollectionSpecialPlan holds the planned disposition for an OVA/OAD/SP/Movie file inside a collection.
type CollectionSpecialPlan struct {
	RelPath        string `json:"relPath"`
	Action         string `json:"action"` // "season0" | "movie" | "special_raw"
	Season0Episode int    `json:"season0Episode,omitempty"`
	Season0Title   string `json:"season0Title,omitempty"`
	MovieTitle     string `json:"movieTitle,omitempty"`
	MovieYear      string `json:"movieYear,omitempty"`
	TMDBID         int    `json:"tmdbId,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// CollectionPlan aggregates directory-level and special-file-level mappings for a complex multi-file transfer.
type CollectionPlan struct {
	PrimaryTMDBID    int                              `json:"primaryTmdbId"`
	PrimaryTitle     string                           `json:"primaryTitle"`
	PrimaryMediaType MediaType                        `json:"primaryMediaType"`
	DirPlans         map[string]CollectionDirPlan     `json:"dirPlans"`
	SpecialPlans     map[string]CollectionSpecialPlan `json:"specialPlans"`
	UsedAI           bool                             `json:"usedAi"`
	UsedTavily       bool                             `json:"usedTavily"`
}

var (
	s00EpRe         = regexp.MustCompile(`(?i)\bS0+E(\d{1,3})\b`)
	ovaNumExtractRe = regexp.MustCompile(`(?i)\b(OVA|OAD|OAV|SP)\s*0*(\d{1,2})\b`)
	plainSeasonDir  = regexp.MustCompile(`(?i)^(?:\.|season[\s._\-]*\d+|s0*\d+|sps?|specials?|ovas?|oads?|extras?|cd\d*|disc\d*|bdmv)$`)
	specialHintRe   = regexp.MustCompile(`(?i)(?:(?:^|[\s._\-\[\(【（/\\])(?:OVA|OAD|OAV|Specials?|SPs?|Season[\s._\-]*0+|S0+E\d{1,3}|特典|映像特典|番外|剧场版|劇場版|The[\s._\-]+Movie|Movie[\s._\-]*\d*|Gekijouban)(?:$|[\s._\-\]\)】）/\\\d]))`)
)

// MatchSeasonZeroEpisodeLocal attempts zero-cost deterministic matching of a special/OVA/movie filename
// against TMDB Season 0 (Specials) episodes.
func MatchSeasonZeroEpisodeLocal(filePath string, s0Episodes []SeasonEpisodeInfo) (epNum int, epTitle string, ok bool) {
	if len(s0Episodes) == 0 {
		return 0, "", false
	}
	base := filepath.Base(filePath)
	stem := videoExtStripRe.ReplaceAllString(base, "")

	// 1. Explicit S00Exx tag in filename.
	if m := s00EpRe.FindStringSubmatch(stem); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			for _, ep := range s0Episodes {
				if ep.EpisodeNumber == n {
					return ep.EpisodeNumber, ep.Name, true
				}
			}
		}
	}

	// 2. Explicit OVA/OAD/SP number matching unique episode title in Season 0.
	if m := ovaNumExtractRe.FindStringSubmatch(stem); len(m) > 2 {
		kind := strings.ToUpper(m[1])
		num, _ := strconv.Atoi(m[2])
		if num > 0 {
			var hits []SeasonEpisodeInfo
			for _, ep := range s0Episodes {
				upperName := strings.ToUpper(ep.Name)
				if !strings.Contains(upperName, kind) {
					continue
				}
				if nm := ovaNumExtractRe.FindStringSubmatch(ep.Name); len(nm) > 2 {
					if en, _ := strconv.Atoi(nm[2]); en == num {
						hits = append(hits, ep)
					}
				}
			}
			if len(hits) == 1 {
				return hits[0].EpisodeNumber, hits[0].Name, true
			}
		}
	}

	// 3. Unique normalized title substring match against Season 0 episode names.
	normStem := normalizeCompareName(stem)
	if len([]rune(normStem)) < 3 {
		return 0, "", false
	}
	var titleHits []SeasonEpisodeInfo
	for _, ep := range s0Episodes {
		normEp := normalizeCompareName(ep.Name)
		epRunes := len([]rune(normEp))
		if epRunes < 3 {
			continue
		}
		// Require >= 4 runes for pure ASCII names to prevent false matches like "ova".
		isASCII := true
		for _, r := range normEp {
			if r > 127 {
				isASCII = false
				break
			}
		}
		if isASCII && epRunes < 5 {
			continue
		}
		if strings.Contains(normStem, normEp) {
			titleHits = append(titleHits, ep)
		}
	}
	if len(titleHits) == 1 {
		return titleHits[0].EpisodeNumber, titleHits[0].Name, true
	}
	return 0, "", false
}

// PlanComplexCollection inspects a collection directory tree and builds a unified plan for:
// - multi-season / different-title subdirectories (season & episode offset),
// - OVA/OAD/SP/theatrical movie files (Option A: prefer TMDB Season 0 S00Exx, fallback movie or special_raw).
// Returns nil quickly for simple single-season folders so normal transfers incur zero overhead.
func (s *Service) PlanComplexCollection(
	ctx context.Context,
	rootDir string,
	videoFiles []string,
	isSpecialFn func(path string) bool,
) *CollectionPlan {
	return s.PlanComplexCollectionWithHint(ctx, rootDir, videoFiles, 0, "", isSpecialFn)
}

// PlanComplexCollectionWithHint is identical to PlanComplexCollection except that when hintTMDBID > 0,
// it directly uses the known TMDB show instead of re-guessing from filenames.
func (s *Service) PlanComplexCollectionWithHint(
	ctx context.Context,
	rootDir string,
	videoFiles []string,
	hintTMDBID int,
	hintMediaType MediaType,
	isSpecialFn func(path string) bool,
) *CollectionPlan {
	if len(videoFiles) == 0 {
		return nil
	}
	aiCfg, _ := s.GetAIConfig(ctx)
	if !aiCfg.SmartCollectionPlan {
		return nil
	}
	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return nil
	}

	words, _ := s.ListCustomWords(ctx)

	type dirBucket struct {
		dirKey     string
		files      []string
		samples    []string
		hasSpecial bool
		hasPart2   bool
	}
	dirOrder := []string{}
	dirMap := make(map[string]*dirBucket)
	var specialRelPaths []string
	var mainCandidates []string
	hasAnyPart2 := false
	hasAliasSubdir := false

	for _, vf := range videoFiles {
		rel, err := filepath.Rel(rootDir, vf)
		if err != nil {
			rel = filepath.Base(vf)
		}
		slashRel := filepath.ToSlash(rel)
		dirKey := filepath.ToSlash(filepath.Dir(rel))
		if dirKey == "" {
			dirKey = "."
		}
		b, ok := dirMap[dirKey]
		if !ok {
			b = &dirBucket{dirKey: dirKey}
			dirMap[dirKey] = b
			dirOrder = append(dirOrder, dirKey)
		}
		b.files = append(b.files, vf)
		if len(b.samples) < 3 {
			b.samples = append(b.samples, filepath.Base(vf))
		}
		isSpec := (isSpecialFn != nil && isSpecialFn(vf)) || specialHintRe.MatchString(slashRel)
		if isSpec {
			b.hasSpecial = true
			specialRelPaths = append(specialRelPaths, slashRel)
		} else {
			mainCandidates = append(mainCandidates, vf)
		}
		if ExtractCourPartNumber(slashRel) >= 2 {
			b.hasPart2 = true
			hasAnyPart2 = true
		}
	}

	// Count distinct non-special subdirectories and check for alias/named subdirectories.
	nonSpecialDirs := 0
	for _, dk := range dirOrder {
		b := dirMap[dk]
		if !b.hasSpecial || len(b.files) > 2 {
			nonSpecialDirs++
		}
		if dk != "." {
			leaf := filepath.Base(dk)
			if !plainSeasonDir.MatchString(leaf) {
				hasAliasSubdir = true
			}
		}
	}

	// Fast exit: simple single-directory collection without specials, alias subdirs, or Part 2 markers.
	isComplex := nonSpecialDirs >= 2 || len(specialRelPaths) > 0 || hasAliasSubdir || hasAnyPart2
	if !isComplex {
		return nil
	}

	// Step 1: Identify primary TV/Anime show (prefer direct subscription TMDB hint when provided).
	var primaryInfo *TMDBInfo
	var primaryType MediaType
	if hintTMDBID > 0 && hintMediaType != MediaTypeMovie {
		if detail, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, MediaTypeTV, hintTMDBID); err == nil && detail != nil {
			primaryInfo = detail
			if hintMediaType == MediaTypeAnime {
				primaryType = MediaTypeAnime
			} else {
				isAnim := false
				for _, g := range detail.GenreIDs {
					if g == 16 {
						isAnim = true
						break
					}
				}
				if isAnim {
					primaryType = MediaTypeAnime
				} else {
					primaryType = MediaTypeTV
				}
			}
		}
	}
	if primaryInfo == nil {
		probeInputs := make([]string, 0, 3)
		if len(mainCandidates) > 0 {
			probeInputs = append(probeInputs, SanitizeAIInput(mainCandidates[0]))
		}
		if rootBase := filepath.Base(strings.TrimRight(rootDir, `/\`)); rootBase != "" && rootBase != "." {
			probeInputs = append(probeInputs, rootBase)
		}
		for _, probe := range probeInputs {
			rec := s.RecognizeWithOptions(ctx, probe, 0, "", nil, RecognizeOptions{})
			if rec.Matched && rec.TMDB != nil && rec.TMDB.Type != MediaTypeMovie {
				primaryInfo = rec.TMDB
				primaryType = rec.MediaType
				break
			}
		}
	}
	if primaryInfo == nil {
		return nil
	}

	// Fetch TMDB Season 0 (Specials) episode list (1h cached).
	var s0Episodes []SeasonEpisodeInfo
	if s0Detail, err := s.tmdb.GetSeasonDetail(ctx, tmdbKey, proxy, primaryInfo.ID, 0); err == nil && s0Detail != nil {
		s0Episodes = s0Detail.Episodes
	}
	s0Map := make(map[int]SeasonEpisodeInfo, len(s0Episodes))
	for _, ep := range s0Episodes {
		s0Map[ep.EpisodeNumber] = ep
	}

	plan := &CollectionPlan{
		PrimaryTMDBID:    primaryInfo.ID,
		PrimaryTitle:     primaryInfo.Title,
		PrimaryMediaType: primaryType,
		DirPlans:         make(map[string]CollectionDirPlan),
		SpecialPlans:     make(map[string]CollectionSpecialPlan),
	}

	// Step 2: Zero-cost deterministic Season 0 matching first for all special files.
	unresolvedSpecials := make([]string, 0, len(specialRelPaths))
	for _, rel := range specialRelPaths {
		full := filepath.Join(rootDir, filepath.FromSlash(rel))
		if epNum, epTitle, ok := MatchSeasonZeroEpisodeLocal(full, s0Episodes); ok {
			plan.SpecialPlans[rel] = CollectionSpecialPlan{
				RelPath:        rel,
				Action:         "season0",
				Season0Episode: epNum,
				Season0Title:   epTitle,
				TMDBID:         primaryInfo.ID,
				Reason:         "本地规则精确命中 TMDB Season 0",
			}
		} else {
			unresolvedSpecials = append(unresolvedSpecials, rel)
		}
	}

	// Check whether AI global planning is actually needed (multi-subdir / alias / Part 2 / unresolved specials).
	needsAI := nonSpecialDirs >= 2 || hasAliasSubdir || hasAnyPart2 || len(unresolvedSpecials) > 0
	if !needsAI || !aiCfg.isReady() || s.ai == nil {
		if len(plan.SpecialPlans) > 0 {
			s.logTransfer("INFO", "[复杂合集规划] 《%s》(#%d) 本地规则命中 %d 个 Season 0 特典", primaryInfo.Title, primaryInfo.ID, len(plan.SpecialPlans))
		}
		return plan
	}

	// Step 3: Proactive deterministic Tavily lookup BEFORE asking AI (so AI cannot hallucinate unknown subtitles/new seasons).
	normAI := NormalizeAIConfig(aiCfg)
	useNative := normAI.WebSearch && normAI.Provider != "local" && !s.ai.isSearchCooledDown(normAI)
	useTavily := !useNative && normAI.TavilyEnabled && normAI.TavilyAPIKey != ""

	var tavilySnippets []string
	if useTavily {
		var queries []string
		normPrimary := normalizeCompareName(primaryInfo.Title)
		normOrig := normalizeCompareName(primaryInfo.OriginalTitle)
		addQuery := func(q string) {
			q = strings.TrimSpace(q)
			if q == "" || len(queries) >= 2 {
				return
			}
			for _, ex := range queries {
				if strings.EqualFold(ex, q) {
					return
				}
			}
			queries = append(queries, q)
		}
		// Collect ambiguous alias subdirectory names that do not literally match the primary title.
		var ambiguousTokens []string
		for _, dk := range dirOrder {
			if dk == "." {
				continue
			}
			leaf := filepath.Base(dk)
			if plainSeasonDir.MatchString(leaf) {
				continue
			}
			nl := normalizeCompareName(leaf)
			if nl != "" && nl != normPrimary && nl != normOrig {
				ambiguousTokens = append(ambiguousTokens, leaf)
			}
		}
		if len(ambiguousTokens) > 0 {
			limit := len(ambiguousTokens)
			if limit > 3 {
				limit = 3
			}
			addQuery(primaryInfo.Title + " " + strings.Join(ambiguousTokens[:limit], " ") + " 季数 集数")
		} else if hasAnyPart2 {
			addQuery(primaryInfo.Title + " Part 2 集数 分季")
		}
		// Also probe unresolved theatrical movie / OVA names via Tavily.
		if len(unresolvedSpecials) > 0 && len(queries) < 2 {
			var specNames []string
			for _, rel := range unresolvedSpecials {
				stem := videoExtStripRe.ReplaceAllString(filepath.Base(rel), "")
				parsed := ParseFilename(stem, words)
				cand := strings.TrimSpace(parsed.Title)
				if cand == "" {
					cand = stem
				}
				if normalizeCompareName(cand) != normPrimary && len(specNames) < 2 {
					specNames = append(specNames, cand)
				}
			}
			if len(specNames) > 0 {
				addQuery(primaryInfo.Title + " " + strings.Join(specNames, " ") + " OVA 剧场版")
			}
		}

		for _, q := range queries {
			if ctxText := s.ai.searchTavilyContext(ctx, normAI.TavilyAPIKey, proxy, q, normAI.CompactLog); ctxText != "" {
				tavilySnippets = append(tavilySnippets, fmt.Sprintf("查询「%s」:\n%s", q, ctxText))
				plan.UsedTavily = true
			}
		}
	}

	// Step 4: Single global AI call to map all subdirectories + unresolved specials.
	dirSummaries := make([]string, 0, len(dirOrder))
	sort.Strings(dirOrder)
	for _, dk := range dirOrder {
		b := dirMap[dk]
		dirSummaries = append(dirSummaries, fmt.Sprintf("- dir=%q (共 %d 个视频, 样本: %s)", dk, len(b.files), strings.Join(b.samples, " | ")))
	}

	aiResp, err := s.ai.PlanCollectionWithAI(
		ctx, aiCfg, proxy,
		filepath.Base(strings.TrimRight(rootDir, `/\`)),
		primaryInfo, s0Episodes,
		dirSummaries, unresolvedSpecials,
		strings.Join(tavilySnippets, "\n\n"),
	)
	if err != nil || aiResp == nil {
		if err != nil {
			s.logAI("WARN", "[复杂合集规划] AI 规划失败，降级为常规逐文件识别：%v", err)
		}
		return plan
	}
	plan.UsedAI = true

	// Validate & ingest directory plans.
	for _, dp := range aiResp.Dirs {
		dk := strings.TrimSpace(dp.Dir)
		if dk == "" {
			continue
		}
		if _, exists := dirMap[dk]; !exists {
			continue
		}
		if dp.Season <= 0 || dp.EpisodeOffset < 0 || dp.EpisodeOffset > 500 {
			continue
		}
		mt := primaryType
		if dp.MediaType == "movie" {
			mt = MediaTypeMovie
		} else if dp.MediaType == "tv" && primaryType != MediaTypeAnime {
			mt = MediaTypeTV
		}
		tid := dp.TMDBID
		if tid <= 0 {
			tid = primaryInfo.ID
		}
		plan.DirPlans[dk] = CollectionDirPlan{
			DirKey:        dk,
			TMDBID:        tid,
			MediaType:     mt,
			Season:        dp.Season,
			EpisodeOffset: dp.EpisodeOffset,
			Reason:        strings.TrimSpace(dp.Reason),
		}
	}

	// Validate & ingest special file plans (strict Season 0 existence check!).
	unresolvedSet := make(map[string]bool, len(unresolvedSpecials))
	for _, rel := range unresolvedSpecials {
		unresolvedSet[rel] = true
	}
	for _, sp := range aiResp.Specials {
		rel := strings.TrimSpace(sp.RelPath)
		if !unresolvedSet[rel] {
			continue
		}
		action := strings.ToLower(strings.TrimSpace(sp.Action))
		switch action {
		case "season0":
			if ep, ok := s0Map[sp.Season0Episode]; ok && sp.Season0Episode > 0 {
				plan.SpecialPlans[rel] = CollectionSpecialPlan{
					RelPath:        rel,
					Action:         "season0",
					Season0Episode: ep.EpisodeNumber,
					Season0Title:   ep.Name,
					TMDBID:         primaryInfo.ID,
					Reason:         strings.TrimSpace(sp.Reason),
				}
			} else {
				// Anti-hallucination guard: episode doesn't exist in TMDB Season 0 -> safely fall back to special_raw.
				plan.SpecialPlans[rel] = CollectionSpecialPlan{
					RelPath: rel,
					Action:  "special_raw",
					TMDBID:  primaryInfo.ID,
					Reason:  "AI 给出的 Season 0 集号不在 TMDB 清单内，安全回退原文件名入 Specials",
				}
			}
		case "movie":
			plan.SpecialPlans[rel] = CollectionSpecialPlan{
				RelPath:    rel,
				Action:     "movie",
				MovieTitle: strings.TrimSpace(sp.MovieTitle),
				MovieYear:  strings.TrimSpace(sp.MovieYear),
				TMDBID:     sp.TMDBID,
				Reason:     strings.TrimSpace(sp.Reason),
			}
		default:
			plan.SpecialPlans[rel] = CollectionSpecialPlan{
				RelPath: rel,
				Action:  "special_raw",
				TMDBID:  primaryInfo.ID,
				Reason:  strings.TrimSpace(sp.Reason),
			}
		}
	}

	s.logAI("INFO", "[复杂合集规划完成] 《%s》(#%d) | Tavily=%v | 规划子目录 %d 个，特殊/剧场版/OVA 文件 %d 个",
		primaryInfo.Title, primaryInfo.ID, plan.UsedTavily, len(plan.DirPlans), len(plan.SpecialPlans))
	return plan
}

// aiCollectionPlanJSON is the structured JSON contract returned by PlanCollectionWithAI.
type aiCollectionPlanJSON struct {
	Dirs []struct {
		Dir           string `json:"dir"`
		TMDBID        int    `json:"tmdb_id"`
		MediaType     string `json:"media_type"`
		Season        int    `json:"season"`
		EpisodeOffset int    `json:"episode_offset"`
		Reason        string `json:"reason"`
	} `json:"dirs"`
	Specials []struct {
		RelPath        string `json:"rel_path"`
		Action         string `json:"action"`
		Season0Episode int    `json:"season0_episode"`
		MovieTitle     string `json:"movie_title"`
		MovieYear      string `json:"movie_year"`
		TMDBID         int    `json:"tmdb_id"`
		Reason         string `json:"reason"`
	} `json:"specials"`
}

// PlanCollectionWithAI performs a single holistic AI call over a complex collection folder tree,
// TMDB season + Season 0 listings, and proactively fetched Tavily facts.
func (a *AIClient) PlanCollectionWithAI(
	ctx context.Context,
	cfg AIConfig,
	proxyURL string,
	rootName string,
	primary *TMDBInfo,
	s0Episodes []SeasonEpisodeInfo,
	dirSummaries []string,
	unresolvedSpecials []string,
	tavilyFacts string,
) (*aiCollectionPlanJSON, error) {
	norm := NormalizeAIConfig(cfg)
	if !norm.isReady() || primary == nil {
		return nil, nil
	}

	var seasonLines []string
	for _, ss := range primary.Seasons {
		if ss.SeasonNumber > 0 {
			seasonLines = append(seasonLines, fmt.Sprintf("- Season %d (%s): 共 %d 集，首播 %s", ss.SeasonNumber, ss.Name, ss.EpisodeCount, ss.AirDate))
		}
	}
	var s0Lines []string
	startS0 := 0
	if len(s0Episodes) > 60 {
		// Keep the latest 60 specials so newly aired specials in long-running series are never truncated.
		startS0 = len(s0Episodes) - 60
	}
	for i := startS0; i < len(s0Episodes); i++ {
		ep := s0Episodes[i]
		s0Lines = append(s0Lines, fmt.Sprintf("- S00E%02d: %s (首播 %s)", ep.EpisodeNumber, ep.Name, ep.AirDate))
	}
	if len(s0Lines) == 0 {
		s0Lines = append(s0Lines, "（TMDB 该剧无 Season 0 特别篇条目）")
	}

	var specLines []string
	limitSpec := len(unresolvedSpecials)
	if limitSpec > 40 {
		limitSpec = 40
	}
	for i := 0; i < limitSpec; i++ {
		specLines = append(specLines, "- "+unresolvedSpecials[i])
	}
	if len(specLines) == 0 {
		specLines = append(specLines, "（无待归类的特殊/OVA/剧场版文件）")
	}

	systemPrompt := `你是严谨的动漫与影视媒体库整理专家（Emby/Jellyfin/TMDB 标准）。
请根据提供的【TMDB 官方分季与 Season 0 清单】和【联网核查事实】，一次性为复杂合集的各个子目录与特殊文件（OVA/OAD/SP/剧场版）输出精确 JSON 映射，不要编造不存在的集号！

核心规则：
1. 子目录映射（dirs）：
   - 仅对包含正片剧集的子目录输出条目（dir 必须与输入完全一致）；
   - 如果不同子目录是同一系列的不同季（哪怕每季副标题/异名不同），映射到 TMDB 对应的 season 编号；
   - 如果 TMDB 把多期/Part 2 合并在同一季，给出正确的 season 与 episode_offset（例如 Part 2 从 01 重编但 TMDB 接在 12 集后，则 episode_offset=12；若本身已接续编号如 13~24 则 episode_offset=0）；
   - 纯特典目录（如 SPs/OVA）不要放进 dirs，交给 specials 处理。
2. 特殊文件映射（specials，选项 A 优先 Season 0）：
   - 如果某 OVA/OAD/SP/剧场版 在下方【TMDB Season 0 清单】里能明确找到对应条目，优先设 action="season0"，并填准确的 season0_episode（必须是清单里真实存在的数字！）；
   - 如果该文件是正片剧场版电影，且【TMDB Season 0 清单】里没有收录它，设 action="movie"，填写准确 movie_title 和 movie_year；
   - 如果是 BD 独享访谈/Visual Commentary/迷你短片/无法确认对应 Season 0 集号，务必设 action="special_raw"（宁可保留原文件名放进 Specials，也绝不瞎猜集号！）。
3. 只输出纯 JSON，不要任何 Markdown 代码块或多余解释：
{"dirs":[{"dir":"...","tmdb_id":0,"media_type":"tv","season":1,"episode_offset":0,"reason":"..."}],"specials":[{"rel_path":"...","action":"season0|movie|special_raw","season0_episode":0,"movie_title":"","movie_year":"","tmdb_id":0,"reason":"..."}]}`

	var ub strings.Builder
	fmt.Fprintf(&ub, "合集根目录名：%s\n", rootName)
	fmt.Fprintf(&ub, "主番剧 TMDB：《%s》 (原名: %s, 年份: %s, TMDB ID: %d)\n\n", primary.Title, primary.OriginalTitle, primary.Year, primary.ID)
	ub.WriteString("【TMDB 正片分季清单】\n" + strings.Join(seasonLines, "\n") + "\n\n")
	ub.WriteString("【TMDB Season 0 (Specials) 清单】\n" + strings.Join(s0Lines, "\n") + "\n\n")
	ub.WriteString("【合集目录分组】\n" + strings.Join(dirSummaries, "\n") + "\n\n")
	ub.WriteString("【待归类的 OVA / OAD / SP / 剧场版文件】\n" + strings.Join(specLines, "\n") + "\n")
	if strings.TrimSpace(tavilyFacts) != "" {
		ub.WriteString("\n【外部实时联网查证事实（请优先采信）】\n" + tavilyFacts + "\n")
	}

	useNative := norm.WebSearch && norm.Provider != "local" && !a.isSearchCooledDown(norm)
	rawReply, err := a.complete(ctx, norm, proxyURL, systemPrompt, ub.String(), true, useNative, 0.1)
	if err != nil {
		return nil, err
	}
	if !norm.CompactLog {
		a.emitLog("INFO", "[复杂合集 AI 规划返回] 《%s》(#%d)\n%s", primary.Title, primary.ID, truncateRunes(rawReply, 1500))
	}
	jsonStr, ok := extractJSON(rawReply)
	if !ok || jsonStr == "" {
		return nil, fmt.Errorf("AI 规划返回内容不含有效 JSON")
	}
	var parsed aiCollectionPlanJSON
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil {
		return nil, fmt.Errorf("解析 AI 规划 JSON 失败: %w", err)
	}
	return &parsed, nil
}

// MatchSingleSpecialOrUnnumbered attempts to match a single TV/anime special or unnumbered video file
// against TMDB Season 0 (Specials).
// Step 1 always tries zero-cost deterministic local matching against both the filename and optional
// Mikan/RSS title hint.
// Step 2 runs AI + Tavily fallback ONLY when SmartCollectionPlan is enabled and AI is configured,
// strictly validating that any returned season0_episode exists in TMDB Season 0.
func (s *Service) MatchSingleSpecialOrUnnumbered(
	ctx context.Context,
	primaryInfo *TMDBInfo,
	filePath string,
	sourceTitleHint string,
) (int, string, bool) {
	if s == nil || primaryInfo == nil || primaryInfo.ID <= 0 {
		return 0, "", false
	}
	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return 0, "", false
	}
	s0Detail, err := s.tmdb.GetSeasonDetail(ctx, tmdbKey, proxy, primaryInfo.ID, 0)
	if err != nil || s0Detail == nil || len(s0Detail.Episodes) == 0 {
		return 0, "", false
	}
	s0Episodes := s0Detail.Episodes

	// Step 1: Zero-cost deterministic local matching (filename first, then Mikan/RSS title hint).
	if epNum, epTitle, ok := MatchSeasonZeroEpisodeLocal(filePath, s0Episodes); ok {
		s.logTransfer("INFO", "[特别篇匹配] 《%s》(#%d) 本地规则命中 TMDB S00E%02d (%s)", primaryInfo.Title, primaryInfo.ID, epNum, epTitle)
		return epNum, epTitle, true
	}
	cleanHint := strings.TrimSpace(sourceTitleHint)
	if cleanHint != "" {
		if epNum, epTitle, ok := MatchSeasonZeroEpisodeLocal(cleanHint, s0Episodes); ok {
			s.logTransfer("INFO", "[特别篇匹配] 《%s》(#%d) 通过订阅原始标题本地命中 TMDB S00E%02d (%s)", primaryInfo.Title, primaryInfo.ID, epNum, epTitle)
			return epNum, epTitle, true
		}
	}

	// Step 2: Optional AI + Tavily Season 0 matching (gated by SmartCollectionPlan toggle).
	aiCfg, _ := s.GetAIConfig(ctx)
	if !aiCfg.SmartCollectionPlan || !aiCfg.isReady() || s.ai == nil {
		return 0, "", false
	}

	s0Map := make(map[int]SeasonEpisodeInfo, len(s0Episodes))
	for _, ep := range s0Episodes {
		s0Map[ep.EpisodeNumber] = ep
	}

	baseName := filepath.Base(filePath)
	relLabel := baseName
	if cleanHint != "" && !strings.EqualFold(cleanHint, baseName) {
		relLabel = fmt.Sprintf("%s（订阅原始标题: %s）", baseName, cleanHint)
	}

	normAI := NormalizeAIConfig(aiCfg)
	useNative := normAI.WebSearch && normAI.Provider != "local" && !s.ai.isSearchCooledDown(normAI)
	useTavily := !useNative && normAI.TavilyEnabled && normAI.TavilyAPIKey != ""

	tavilyFacts := ""
	if useTavily {
		queryHint := cleanHint
		if queryHint == "" {
			queryHint = videoExtStripRe.ReplaceAllString(baseName, "")
		}
		q := strings.TrimSpace(primaryInfo.Title + " " + queryHint + " 特别篇 OVA")
		if ctxText := s.ai.searchTavilyContext(ctx, normAI.TavilyAPIKey, proxy, q, normAI.CompactLog); ctxText != "" {
			tavilyFacts = fmt.Sprintf("查询「%s」:\n%s", q, ctxText)
		}
	}

	aiResp, err := s.ai.PlanCollectionWithAI(
		ctx, aiCfg, proxy,
		baseName,
		primaryInfo, s0Episodes,
		nil,
		[]string{relLabel},
		tavilyFacts,
	)
	if err != nil || aiResp == nil {
		if err != nil {
			s.logAI("WARN", "[特别篇 AI 匹配] 《%s》(#%d) 匹配失败，回退原文件名入 Specials：%v", primaryInfo.Title, primaryInfo.ID, err)
		}
		return 0, "", false
	}
	for _, sp := range aiResp.Specials {
		if !strings.EqualFold(strings.TrimSpace(sp.Action), "season0") {
			continue
		}
		if ep, ok := s0Map[sp.Season0Episode]; ok && sp.Season0Episode > 0 {
			s.logAI("INFO", "[特别篇 AI 匹配成功] 《%s》(#%d) %s -> TMDB S00E%02d (%s)", primaryInfo.Title, primaryInfo.ID, baseName, ep.EpisodeNumber, ep.Name)
			return ep.EpisodeNumber, ep.Name, true
		}
		s.logAI("WARN", "[特别篇 AI 匹配] 《%s》(#%d) AI 给出的 S00E%02d 不在 TMDB 清单内，安全回退原文件名入 Specials", primaryInfo.Title, primaryInfo.ID, sp.Season0Episode)
	}
	return 0, "", false
}
