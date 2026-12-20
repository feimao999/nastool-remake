package recognizer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	configKeySystemBasic = "system.basic"
	configKeyCategories  = "transfer.categories"
)

type systemBasicSlice struct {
	TMDBKey   string `json:"tmdbKey"`
	HTTPProxy string `json:"httpProxy"`
}

// Service coordinates custom words, local parsing, TMDB lookup, AI fallback, and secondary categories.
type Service struct {
	db            *db.DB
	tmdb          *TMDBClient
	ai            *AIClient
	aiLogFn       func(level, msg string)
	transferLogFn func(level, msg string)
}

// NewService constructs a recognition service backed by SQLite config.
func NewService(database *db.DB) *Service {
	return &Service{
		db:   database,
		tmdb: NewTMDBClient(),
		ai:   NewAIClient(),
	}
}

// SetAILogger wires a trace logger for AI & Tavily recognition steps.
func (s *Service) SetAILogger(fn func(level, msg string)) {
	s.aiLogFn = fn
	if s.ai != nil {
		s.ai.SetLogger(fn)
	}
}

// SetTransferLogger wires a trace logger for non-AI recognition steps (TMDB cache hits / direct TMDB rule matches).
func (s *Service) SetTransferLogger(fn func(level, msg string)) {
	s.transferLogFn = fn
}

func (s *Service) logAI(level, format string, args ...any) {
	if s.aiLogFn != nil {
		s.aiLogFn(level, fmt.Sprintf(format, args...))
	}
}

func (s *Service) logTransfer(level, format string, args ...any) {
	if s.transferLogFn != nil {
		s.transferLogFn(level, fmt.Sprintf(format, args...))
	}
}

// TMDB returns the underlying TMDB client (also used by scraper/NFO generation).
func (s *Service) TMDB() *TMDBClient {
	return s.tmdb
}

// SetTMDBBaseURL overrides the TMDB API base URL (primarily for tests/mirrors).
func (s *Service) SetTMDBBaseURL(baseURL string) {
	if s.tmdb != nil && strings.TrimSpace(baseURL) != "" {
		s.tmdb.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// AI returns the underlying AI client (also used by collection summary generator).
func (s *Service) AI() *AIClient {
	return s.ai
}

// LoadTMDBAndProxy reads TMDB API key from transfer.settings (fallback system.basic) & HTTP proxy from system.basic.
func (s *Service) LoadTMDBAndProxy(ctx context.Context) (tmdbKey, proxyURL string) {
	if s.db == nil {
		return "", ""
	}
	var basic systemBasicSlice
	_, _ = s.db.GetConfig(ctx, configKeySystemBasic, &basic)
	var xfer transferSettingsSlice
	_, _ = s.db.GetConfig(ctx, configKeyTransferSettings, &xfer)
	key := strings.TrimSpace(xfer.TMDBKey)
	if key == "" {
		key = strings.TrimSpace(basic.TMDBKey)
	}
	return key, strings.TrimSpace(basic.HTTPProxy)
}

// GetAIConfig reads the raw AI config (including keys) from SQLite.
func (s *Service) GetAIConfig(ctx context.Context) (AIConfig, error) {
	cfg := NormalizeAIConfig(AIConfig{Provider: "openai"})
	if s.db != nil {
		_, err := s.db.GetConfig(ctx, configKeyAI, &cfg)
		if err != nil {
			return cfg, err
		}
	}
	return NormalizeAIConfig(cfg), nil
}

// GetAIConfigView returns the redacted AI configuration.
func (s *Service) GetAIConfigView(ctx context.Context) (AIConfigView, error) {
	cfg, err := s.GetAIConfig(ctx)
	if err != nil {
		return AIConfigView{}, err
	}
	return cfg.ToView(), nil
}

// SaveAIConfig persists AI settings while preserving masked secrets on __UNCHANGED__.
func (s *Service) SaveAIConfig(ctx context.Context, input AIConfig) (AIConfigView, error) {
	existing, err := s.GetAIConfig(ctx)
	if err != nil {
		return AIConfigView{}, err
	}
	if strings.TrimSpace(input.APIKey) == secretUnchangedSentinel {
		input.APIKey = existing.APIKey
	}
	if strings.TrimSpace(input.TavilyAPIKey) == secretUnchangedSentinel {
		input.TavilyAPIKey = existing.TavilyAPIKey
	}
	norm := NormalizeAIConfig(input)
	if err := s.db.SetConfig(ctx, configKeyAI, norm); err != nil {
		return AIConfigView{}, err
	}
	return norm.ToView(), nil
}

// TestAIConnection tests an unsaved or stored AI config (preserving unchanged keys).
func (s *Service) TestAIConnection(ctx context.Context, input AIConfig) (string, error) {
	existing, _ := s.GetAIConfig(ctx)
	if strings.TrimSpace(input.APIKey) == secretUnchangedSentinel {
		input.APIKey = existing.APIKey
	}
	if strings.TrimSpace(input.TavilyAPIKey) == secretUnchangedSentinel {
		input.TavilyAPIKey = existing.TavilyAPIKey
	}
	_, proxy := s.LoadTMDBAndProxy(ctx)
	return s.ai.TestConnection(ctx, input, proxy)
}

// ListAIModels lists available models from an unsaved or saved AI provider configuration.
func (s *Service) ListAIModels(ctx context.Context, input AIConfig) ([]string, error) {
	existing, _ := s.GetAIConfig(ctx)
	if strings.TrimSpace(input.APIKey) == secretUnchangedSentinel {
		input.APIKey = existing.APIKey
	}
	_, proxy := s.LoadTMDBAndProxy(ctx)
	return s.ai.ListModels(ctx, input, proxy)
}

// GetCategoryConfig loads secondary classification rules, falling back to legacy defaults.
func (s *Service) GetCategoryConfig(ctx context.Context) (CategoryConfig, error) {
	cfg := DefaultCategoryConfig()
	if s.db == nil {
		return cfg, nil
	}
	ok, err := s.db.GetConfig(ctx, configKeyCategories, &cfg)
	if err != nil {
		return cfg, err
	}
	if !ok {
		return DefaultCategoryConfig(), nil
	}
	return cfg, nil
}

// SaveCategoryConfig persists secondary classification rules.
func (s *Service) SaveCategoryConfig(ctx context.Context, cfg CategoryConfig) (CategoryConfig, error) {
	if s.db == nil {
		return cfg, errors.New("database not configured")
	}
	if err := s.db.SetConfig(ctx, configKeyCategories, cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// ListCustomWords returns all custom recognition words ordered by id.
func (s *Service) ListCustomWords(ctx context.Context) ([]CustomWord, error) {
	if s.db == nil {
		return nil, nil
	}
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, word_type, pattern, replacement, front_re, back_re, offset_expr, is_regex, enabled, note, created_at
		FROM custom_words
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []CustomWord
	for rows.Next() {
		var w CustomWord
		var wtype, isRe, enabled int
		if err := rows.Scan(&w.ID, &wtype, &w.Pattern, &w.Replacement, &w.FrontRe, &w.BackRe, &w.OffsetExpr, &isRe, &enabled, &w.Note, &w.CreatedAt); err != nil {
			return nil, err
		}
		w.WordType = WordType(wtype)
		w.IsRegex = isRe != 0
		w.Enabled = enabled != 0
		out = append(out, w)
	}
	return out, rows.Err()
}

// CreateCustomWord inserts a new custom recognition word rule.
func (s *Service) CreateCustomWord(ctx context.Context, w CustomWord) (CustomWord, error) {
	if w.WordType < WordIgnore || w.WordType > WordOffsetOnly {
		return w, errors.New("无效的自定义词类型")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO custom_words (word_type, pattern, replacement, front_re, back_re, offset_expr, is_regex, enabled, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, int(w.WordType), w.Pattern, w.Replacement, w.FrontRe, w.BackRe, w.OffsetExpr, boolToInt(w.IsRegex), boolToInt(w.Enabled), w.Note, now)
	if err != nil {
		return w, err
	}
	w.ID, _ = res.LastInsertId()
	w.CreatedAt = now
	return w, nil
}

// ToggleCustomWord enables or disables a custom word rule.
func (s *Service) ToggleCustomWord(ctx context.Context, id int64, enabled bool) error {
	res, err := s.db.SQL().ExecContext(ctx, `UPDATE custom_words SET enabled = ? WHERE id = ?`, boolToInt(enabled), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteCustomWord removes a custom word rule.
func (s *Service) DeleteCustomWord(ctx context.Context, id int64) error {
	res, err := s.db.SQL().ExecContext(ctx, `DELETE FROM custom_words WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SearchTMDB exposes multi-type TMDB search for manual UI identification.
func (s *Service) SearchTMDB(ctx context.Context, query string, mtype MediaType, year string) ([]TMDBCandidate, error) {
	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	if tmdbKey == "" {
		return nil, errors.New("请先在「基础设置」中配置 TMDB API Key")
	}
	switch mtype {
	case MediaTypeMovie:
		return s.tmdb.SearchMovies(ctx, tmdbKey, proxy, query, year)
	case MediaTypeTV, MediaTypeAnime:
		return s.tmdb.SearchTV(ctx, tmdbKey, proxy, query, year)
	default:
		return s.tmdb.SearchMulti(ctx, tmdbKey, proxy, query)
	}
}

// TestTMDBKey verifies a provided or saved TMDB API key (respecting __UNCHANGED__ sentinel).
func (s *Service) TestTMDBKey(ctx context.Context, rawKey string) (string, error) {
	savedKey, proxy := s.LoadTMDBAndProxy(ctx)
	key := strings.TrimSpace(rawKey)
	if key == "" || key == secretUnchangedSentinel {
		key = savedKey
	}
	if key == "" {
		return "", errors.New("请先填写 TMDB API Key")
	}
	return s.tmdb.TestAPIKey(ctx, key, proxy)
}

// RecognizeOptions controls optional behaviors during recognition (e.g. cache bypass / no AI retry for interactive tests).
type RecognizeOptions struct {
	BypassCache    bool
	NoAIRetry      bool
	SkipAutoOffset bool
}

// Recognize identifies a filename/path using custom words, regex parser, TMDB API, and AI recognition.
// If hintTMDBID > 0, it loads that TMDB item directly (manual identification).
func (s *Service) Recognize(ctx context.Context, input string, hintTMDBID int, hintType MediaType) RecognizeResult {
	return s.RecognizeWithOptions(ctx, input, hintTMDBID, hintType, nil, RecognizeOptions{})
}

// RecognizeWithBatch performs filename recognition with optional multi-file batch season statistics for smart offset alignment.
func (s *Service) RecognizeWithBatch(ctx context.Context, input string, hintTMDBID int, hintType MediaType, batch *BatchSeasonStats) RecognizeResult {
	return s.RecognizeWithOptions(ctx, input, hintTMDBID, hintType, batch, RecognizeOptions{})
}

// RecognizeWithOptions performs filename recognition with explicit cache and batch options.
func (s *Service) RecognizeWithOptions(ctx context.Context, input string, hintTMDBID int, hintType MediaType, batch *BatchSeasonStats, opts RecognizeOptions) RecognizeResult {
	words, _ := s.ListCustomWords(ctx)
	parsed := ParseFilename(input, words)
	if hintType == MediaTypeMovie || hintType == MediaTypeTV || hintType == MediaTypeAnime {
		parsed.Type = hintType
		if hintType == MediaTypeAnime {
			parsed.IsAnime = true
		}
	}
	// Preserve the initial rule-parsed metadata for cache key consistency so AI-enriched year/type
	// does not split cache keys and cause subsequent episodes with the same naming pattern to miss cache.
	cacheParsed := parsed
	aiCtx := ctx
	if opts.NoAIRetry {
		aiCtx = WithNoAIRetry(ctx)
	}

	tmdbKey, proxy := s.LoadTMDBAndProxy(ctx)
	aiCfg, _ := s.GetAIConfig(ctx)
	cats, _ := s.GetCategoryConfig(ctx)

	if opts.SkipAutoOffset {
		aiCfg.SmartEpisodeOffset = false
	}
	res := RecognizeResult{
		Parsed:    parsed,
		MediaType: parsed.Type,
		Method:    "unmatched",
	}

	// Manual TMDB override path.
	if hintTMDBID > 0 {
		if tmdbKey == "" {
			res.Warnings = append(res.Warnings, "未配置 TMDB API Key，无法拉取指定 TMDB 详情")
			return res
		}
		targetType := hintType
		if targetType == "" {
			targetType = parsed.Type
		}
		info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, targetType, hintTMDBID)
		if err != nil {
			res.Warnings = append(res.Warnings, "TMDB 详情拉取失败: "+err.Error())
			return res
		}
		return s.buildMatchedResult(ctx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "manual", 1.0)
	}

	if tmdbKey == "" {
		res.Warnings = append(res.Warnings, "未配置 TMDB API Key，仅执行本地规则解析")
		res.Method = "rule-only"
		return res
	}

	// Stage 0: Check persistent TMDB recognition cache (unless bypassed by recognition test).
	if opts.BypassCache {
		s.logTransfer("INFO", "[名称识别测试] 输入: %q | 已强制跳过本地 TMDB 缓存，执行全新识别并刷新缓存", input)
	} else if cacheKey, _ := BuildTMDBCacheKey(parsed); cacheKey != "" {
		if entry, ok := s.LookupTMDBCache(ctx, cacheKey); ok {
			if info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, entry.MediaType, entry.TMDBID); err == nil {
				if strings.TrimSpace(entry.Title) != "" {
					info.Title = entry.Title
				}
				s.logTransfer("INFO", "[识别流程] 输入: %q | 命中 TMDB 持久缓存 《%s》(#%d)，跳过 TMDB/AI 重复查询", input, info.Title, info.ID)
				return s.buildMatchedResult(ctx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "cache", 0.98)
			}
		}
	}

	var collectedCandidates []TMDBCandidate
	seenCand := make(map[string]struct{})
	addCands := func(cands []TMDBCandidate) {
		for _, c := range cands {
			key := string(c.Type) + ":" + strconvItoa(c.ID)
			if _, ok := seenCand[key]; ok {
				continue
			}
			seenCand[key] = struct{}{}
			collectedCandidates = append(collectedCandidates, c)
		}
	}

	// Helper to run two-phase AI recognition (extract clean queries -> TMDB lookup -> AI select).
	runAIRecognition := func(modeLabel string) (*RecognizeResult, bool) {
		normAI := NormalizeAIConfig(aiCfg)
		aiInput := SanitizeAIInput(input)
		if !normAI.CompactLog {
			s.logAI("INFO", "[%s] 输入: %q | 规则预解析: title=%q year=%q type=%s queries=%v | 模型: %s/%s | 原生联网=%v Tavily=%v",
				modeLabel, aiInput, parsed.Title, parsed.Year, parsed.Type, parsed.SearchQueries,
				normAI.Provider, normAI.Model, normAI.WebSearch && normAI.Provider != "local", normAI.TavilyEnabled && normAI.TavilyAPIKey != "")
		}
		extracted, err := s.ai.ExtractMediaName(aiCtx, aiCfg, proxy, aiInput)
		if err != nil {
			res.Warnings = append(res.Warnings, "AI 第一阶段解析失败: "+err.Error())
			return nil, false
		}
		if extracted == nil {
			return nil, false
		}
		if extracted.Season != nil && parsed.Season == nil {
			parsed.Season = extracted.Season
		}
		if extracted.Episode != nil && len(parsed.Episodes) == 0 {
			parsed.Episodes = []int{*extracted.Episode}
		}
		// Never let AI's sequel/part-2 broadcast year (e.g. 2026 for Season 2 / Part 2) overwrite parsed.Year
		// when TMDB indexes TV series by their Season 1 premiere year (e.g. 2024).
		if extracted.Year != "" && parsed.Year == "" && !isSequelTV(parsed) && ExtractCourPartNumber(input) < 2 {
			parsed.Year = extracted.Year
		}
		if extracted.Type == "movie" {
			parsed.Type = MediaTypeMovie
		} else if extracted.Type == "tv" && parsed.Type == MediaTypeMovie {
			if parsed.IsAnime {
				parsed.Type = MediaTypeAnime
			} else {
				parsed.Type = MediaTypeTV
			}
		}
		res.Parsed = parsed

		aiQueries := collectAIQueries(extracted)
		searchYear := parsed.Year
		if isSequelTV(parsed) {
			searchYear = ""
		}
		for _, aq := range aiQueries {
			var cands []TMDBCandidate
			if parsed.Type == MediaTypeMovie {
				cands, _ = s.tmdb.SearchMovies(ctx, tmdbKey, proxy, aq, searchYear)
				if len(cands) == 0 && searchYear != "" {
					cands, _ = s.tmdb.SearchMovies(ctx, tmdbKey, proxy, aq, "")
				}
			} else {
				cands, _ = s.tmdb.SearchTV(ctx, tmdbKey, proxy, aq, searchYear)
				if len(cands) == 0 && searchYear != "" {
					cands, _ = s.tmdb.SearchTV(ctx, tmdbKey, proxy, aq, "")
				}
			}
			if len(cands) == 0 {
				cands, _ = s.tmdb.SearchMulti(ctx, tmdbKey, proxy, aq)
			}
			addCands(cands)
		}
		if !normAI.CompactLog {
			s.logAI("INFO", "[AI 关键词查 TMDB] 提取片名=%q 英文名=%q 关键词=%v | 汇总候选=%d 条",
				extracted.Title, extracted.EnTitle, aiQueries, len(collectedCandidates))
		}

		if len(collectedCandidates) == 0 {
			s.logAI("WARN", "[AI 识别未匹配] TMDB 未返回任何候选结果")
			return nil, false
		}

		for _, aq := range aiQueries {
			if best, conf := pickExactCandidate(ctx, s.tmdb, tmdbKey, proxy, parsed, aq, collectedCandidates); best != nil {
				if info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, best.Type, best.ID); err == nil {
					s.logAI("INFO", "[AI 最终匹配成功 (精确命中)] TMDB #%d 《%s》(%s) [%s]", info.ID, info.Title, info.Year, info.Type)
					s.SaveTMDBCache(ctx, cacheParsed, info, "ai+tmdb")
					matched := s.buildMatchedResult(aiCtx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "ai+tmdb", conf)
					return &matched, true
				}
			}
		}

		top := collectedCandidates
		if len(top) > 12 {
			top = top[:12]
		}
		sel, err := s.ai.SelectTMDBCandidate(aiCtx, aiCfg, proxy, aiInput, extracted, top)
		if err != nil {
			res.Warnings = append(res.Warnings, "AI 候选匹配失败: "+err.Error())
			return nil, false
		}
		if sel != nil && sel.TMDBID != nil && *sel.TMDBID > 0 {
			mtype := MediaTypeTV
			if sel.Type == "movie" {
				mtype = MediaTypeMovie
			}
			if info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, mtype, *sel.TMDBID); err == nil {
				s.logAI("INFO", "[AI 最终匹配成功 (AI 优选)] TMDB #%d 《%s》(%s) [%s]", info.ID, info.Title, info.Year, info.Type)
				s.SaveTMDBCache(ctx, cacheParsed, info, "ai+tmdb")
				matched := s.buildMatchedResult(aiCtx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "ai+tmdb", 0.85)
				return &matched, true
			}
		}
		s.logAI("WARN", "[AI 识别未匹配] AI 判断候选列表中无匹配项")
		return nil, false
	}

	// Stage 0.5: AI Priority mode (runs AI before rule-based TMDB when enabled + priority is ON).
	aiAttempted := false
	if aiCfg.isReady() && aiCfg.Priority {
		aiAttempted = true
		if matched, ok := runAIRecognition("AI 优先识别"); ok {
			return *matched
		}
		s.logAI("INFO", "[AI 优先识别回退] 未直接匹配，自动回退至常规规则 + TMDB 搜索")
	} else if opts.BypassCache && !aiCfg.isReady() {
		s.logTransfer("INFO", "[识别流程] AI 识别未启用或未配置完整（enabled=%v provider=%s model=%s），仅执行常规规则 + TMDB",
			aiCfg.Enabled, aiCfg.Provider, aiCfg.Model)
	}

	// Stage 1: Rule-based TMDB matching across parsed queries.
	ruleSearchYear := parsed.Year
	if isSequelTV(parsed) {
		ruleSearchYear = ""
	}
	for _, q := range parsed.SearchQueries {
		var cands []TMDBCandidate
		var err error
		if parsed.Type == MediaTypeMovie {
			cands, err = s.tmdb.SearchMovies(ctx, tmdbKey, proxy, q, ruleSearchYear)
			if err == nil && len(cands) == 0 && ruleSearchYear != "" {
				cands, err = s.tmdb.SearchMovies(ctx, tmdbKey, proxy, q, "")
			}
		} else {
			cands, err = s.tmdb.SearchTV(ctx, tmdbKey, proxy, q, ruleSearchYear)
			if err == nil && len(cands) == 0 && ruleSearchYear != "" {
				cands, err = s.tmdb.SearchTV(ctx, tmdbKey, proxy, q, "")
			}
		}
		if err != nil {
			res.Warnings = append(res.Warnings, "TMDB 查询异常: "+err.Error())
			continue
		}
		addCands(cands)

		if best, conf := pickExactCandidate(ctx, s.tmdb, tmdbKey, proxy, parsed, q, cands); best != nil {
			info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, best.Type, best.ID)
			if err == nil {
				if aiCfg.isReady() && !aiCfg.Priority {
					s.logTransfer("INFO", "[识别流程] 规则 + TMDB 直接精确命中 《%s》(#%d)，未开启「优先使用 AI 识别」故未调用 AI", info.Title, info.ID)
				}
				s.SaveTMDBCache(ctx, cacheParsed, info, "tmdb")
				return s.buildMatchedResult(aiCtx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "tmdb", conf)
			}
		}
	}

	// Also try TMDB multi-search if typed searches yielded nothing.
	if len(collectedCandidates) == 0 && len(parsed.SearchQueries) > 0 {
		if multi, err := s.tmdb.SearchMulti(ctx, tmdbKey, proxy, parsed.SearchQueries[0]); err == nil {
			addCands(multi)
			if best, conf := pickExactCandidate(ctx, s.tmdb, tmdbKey, proxy, parsed, parsed.SearchQueries[0], multi); best != nil {
				if info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, best.Type, best.ID); err == nil {
					if aiCfg.isReady() && !aiCfg.Priority {
						s.logTransfer("INFO", "[识别流程] 规则 + TMDB 综合搜索精确命中 《%s》(#%d)，未开启「优先使用 AI 识别」故未调用 AI", info.Title, info.ID)
					}
					s.SaveTMDBCache(ctx, cacheParsed, info, "tmdb")
					return s.buildMatchedResult(aiCtx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "tmdb", conf)
				}
			}
		}
	}

	// Stage 2: AI fallback when AI is enabled and was not already attempted in priority mode.
	if aiCfg.isReady() && !aiAttempted {
		if matched, ok := runAIRecognition("AI 兜底识别"); ok {
			return *matched
		}
	}

	// Stage 3: Top candidate fallback if query similarity & year are strong and only one unambiguous hit exists.
	if len(collectedCandidates) == 1 && len(parsed.SearchQueries) > 0 {
		c := collectedCandidates[0]
		if candidateYearCompatible(parsed, c.Year) {
			if info, err := s.tmdb.GetDetail(ctx, tmdbKey, proxy, c.Type, c.ID); err == nil {
				s.SaveTMDBCache(ctx, cacheParsed, info, "tmdb")
				return s.buildMatchedResult(aiCtx, tmdbKey, proxy, aiCfg, cats, info, parsed, batch, input, "tmdb", 0.72)
			}
		}
	}

	res.Warnings = append(res.Warnings, "未在 TMDB 中找到高置信度匹配，请手动指定 TMDB ID")
	return res
}

func (s *Service) buildMatchedResult(
	ctx context.Context,
	tmdbKey, proxy string,
	aiCfg AIConfig,
	cats CategoryConfig,
	info *TMDBInfo,
	parsed ParsedMeta,
	batch *BatchSeasonStats,
	sampleInput, method string,
	conf float64,
) RecognizeResult {
	if info != nil && info.Type != MediaTypeMovie && !parsed.IsSpecial && len(parsed.Episodes) > 0 && aiCfg.SmartEpisodeOffset {
		bEp := parsed.Episodes[0]
		eEp := 0
		if len(parsed.Episodes) > 1 {
			eEp = parsed.Episodes[len(parsed.Episodes)-1]
		}
		newS, newB, newE := s.MapEpisodeWithTMDBSeasons(ctx, info, parsed.SeasonNumber(), bEp, eEp, batch, sampleInput)
		if newS != parsed.SeasonNumber() || newB != bEp || newE != eEp {
			sVal := newS
			parsed.Season = &sVal
			if newE > newB {
				parsed.Episodes = []int{newB, newE}
			} else if newB > 0 {
				parsed.Episodes = []int{newB}
			}
			// Clear redundant "PART2" suffix once split-cour offset has been applied to episode numbering.
			if ExtractCourPartNumber(parsed.Part) >= 2 {
				parsed.Part = ""
			}
		}
	}
	s.enrichTVDetails(ctx, tmdbKey, proxy, info, parsed)
	effType := info.EffectiveMediaType(parsed)
	return RecognizeResult{
		Matched:    true,
		Method:     method,
		MediaType:  effType,
		Category:   cats.Classify(info, effType),
		Parsed:     parsed,
		TMDB:       info,
		Confidence: conf,
	}
}

func (s *Service) enrichTVDetails(ctx context.Context, tmdbKey, proxy string, info *TMDBInfo, parsed ParsedMeta) {
	if info == nil || info.Type != MediaTypeTV {
		return
	}
	ep := 0
	if len(parsed.Episodes) > 0 {
		ep = parsed.Episodes[0]
	}
	s.tmdb.EnrichSeasonEpisode(ctx, tmdbKey, proxy, info, parsed.SeasonNumber(), ep)
}

func isSequelTV(parsed ParsedMeta) bool {
	return parsed.Type != MediaTypeMovie && parsed.HasSeason() && parsed.SeasonNumber() >= 2
}

func candidateYearCompatible(parsed ParsedMeta, candYear string) bool {
	if parsed.Year == "" || candYear == "" || parsed.Year == candYear {
		return true
	}
	// For Season 2+ TV series, TMDB stores Season 1's premiere year, which is earlier than or equal to the sequel's year.
	if isSequelTV(parsed) && candYear <= parsed.Year {
		return true
	}
	return false
}

func pickExactCandidate(ctx context.Context, client *TMDBClient, tmdbKey, proxy string, parsed ParsedMeta, query string, cands []TMDBCandidate) (*TMDBCandidate, float64) {
	normQuery := normalizeCompareName(query)
	if normQuery == "" {
		return nil, 0
	}
	for i := range cands {
		c := &cands[i]
		if !candidateYearCompatible(parsed, c.Year) {
			continue
		}
		if normalizeCompareName(c.Title) == normQuery || normalizeCompareName(c.OriginalTitle) == normQuery {
			return c, 0.96
		}
	}
	// Check TMDB alternative titles for top 3 candidates.
	limit := len(cands)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		c := &cands[i]
		if !candidateYearCompatible(parsed, c.Year) {
			continue
		}
		for _, alt := range client.GetAlternativeTitles(ctx, tmdbKey, proxy, c.Type, c.ID) {
			if normalizeCompareName(alt) == normQuery {
				return c, 0.9
			}
		}
	}
	return nil, 0
}

func collectAIQueries(res *AIExtractResult) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	add(res.Title)
	if cleaned := strings.TrimSpace(ParseFilename(res.Title, nil).Title); cleaned != "" {
		add(cleaned)
	}
	add(res.OriginalTitle)
	add(res.EnTitle)
	for _, kw := range res.SearchKeywords {
		add(kw)
		if cleaned := strings.TrimSpace(ParseFilename(kw, nil).Title); cleaned != "" {
			add(cleaned)
		}
	}
	return out
}

func normalizeCompareName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
