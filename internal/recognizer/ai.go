package recognizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	configKeyAI             = "recognizer.ai"
	nativeSearchCooldown    = 10 * time.Minute
	maxTavilyCacheEntries   = 256
	defaultTavilySearchURL  = "https://api.tavily.com/search"
	secretUnchangedSentinel = "__UNCHANGED__"
	defaultAIRetryDelay     = 30 * time.Second
	defaultAIMaxRetries     = 3
)

type noAIRetryCtxKey struct{}

// WithNoAIRetry marks a context so AI HTTP 503/429/502/504 errors fail fast without waiting to retry.
func WithNoAIRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, noAIRetryCtxKey{}, true)
}

func isNoAIRetry(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(noAIRetryCtxKey{}).(bool)
	return v
}

type aiHTTPError struct {
	StatusCode int
	Body       string
}

func (e *aiHTTPError) Error() string {
	return fmt.Sprintf("AI HTTP %d: %s", e.StatusCode, e.Body)
}

func (e *aiHTTPError) isRetryable() bool {
	switch e.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

var defaultProviderURLs = map[string]string{
	"openai": "https://api.openai.com",
	"claude": "https://api.anthropic.com",
	"gemini": "https://generativelanguage.googleapis.com",
	"local":  "http://127.0.0.1:11434/v1",
}

var defaultProviderModels = map[string]string{
	"openai": "gpt-4o-mini",
	"claude": "claude-sonnet-4-5",
	"gemini": "gemini-2.5-flash",
	"local":  "qwen2.5:7b",
}

var (
	thinkTagRe         = regexp.MustCompile(`(?is)<think>.*?</think>`)
	fencedJSONRe       = regexp.MustCompile("(?is)```(?:json)?\\s*(\\{.*?\\})\\s*```")
	jsonNoNoiseRe      = regexp.MustCompile(`(?i)\.(mp4|mkv|ts|iso|rmvb|avi|mov|mpeg|mpg|wmv|m4v|flv|srt|ass|ssa)$`)
	crcOrBracketRe     = regexp.MustCompile(`(?i)[\[\(][0-9a-f]{8}[\]\)]|\[[^\]]*\]`)
	tavilySeasonEpRe   = regexp.MustCompile(`(?i)\bS\d{1,2}\s*E\d{1,4}(?:\s*[-~]\s*E?\d{1,4})?(?:v\d+)?\b`)
	tavilyDashEpRe     = regexp.MustCompile(`(?i)(?:\s+[-~]\s*|\s+EP?)\d{1,4}(?:v\d+)?(?:\s|$)`)
	tavilyCNEpRe       = regexp.MustCompile(`第\s*\d{1,4}\s*[集话話期]`)
	tavilyTechNoiseRe  = regexp.MustCompile(`(?i)\b(2160p|1080p|720p|480p|4k|uhd|webrip|web-dl|webdl|bdrip|bluray|blu-ray|remux|hdtv|hevc|avc|x265|x264|h265|h264|10bit|8bit|aac|flac|ac3|dts|ddp[\d.]*|atmos|hdr10\+?|hdr|dv|dolby|srtx?\d*|assx?\d*|chs|cht|jpn|eng|multi)\b`)
	winDriveSegmentRe  = regexp.MustCompile(`^[A-Za-z]:$`)
	genericStorageDirs = map[string]bool{
		"downloads": true, "download": true, "complete": true, "completed": true,
		"incomplete": true, "downloading": true, "media": true, "data": true,
		"mnt": true, "share": true, "volume1": true, "volume2": true, "volume3": true,
		"vol1": true, "vol2": true, "video": true, "videos": true,
		"tv": true, "tvs": true, "movie": true, "movies": true, "anime": true, "animes": true,
		"qbittorrent": true, "qbt": true, "transmission": true, "bt": true, "pt": true,
		"tmp": true, "temp": true, "config": true, "nas": true, "nastool": true,
		"jellyfin": true, "emby": true, "plex": true, "sync": true, "link": true, "links": true,
	}
)

// SanitizeAIInput strips leading storage/download root path prefixes (such as "/downloads/downloads/")
// while preserving meaningful torrent folder names and filenames, and avoiding damage to titles
// containing " / " (like bilingual fansub titles).
func SanitizeAIInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	isAbsPath := strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") ||
		(len(s) >= 3 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' && (s[2] == '/' || s[2] == '\\'))
	// If it is not a filesystem path and contains spaced slashes ("Title A / Title B"), leave intact.
	if !isAbsPath && strings.Contains(s, " / ") {
		return s
	}
	if !isAbsPath && !strings.ContainsAny(s, `/\`) {
		return s
	}
	norm := strings.ReplaceAll(s, "\\", "/")
	parts := strings.Split(norm, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || winDriveSegmentRe.MatchString(p) {
			continue
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return s
	}
	// Trim only leading generic mount/download root directories, keeping at least the filename.
	for len(clean) > 1 && genericStorageDirs[strings.ToLower(clean[0])] {
		clean = clean[1:]
	}
	return strings.Join(clean, "/")
}

// AIExtractResult holds structured fields extracted by AI from a filename/torrent title.
type AIExtractResult struct {
	Title          string   `json:"title"`
	OriginalTitle  string   `json:"original_title"`
	EnTitle        string   `json:"en_title"`
	SearchKeywords []string `json:"search_keywords"`
	Type           string   `json:"type"`
	Version        string   `json:"version"`
	Part           string   `json:"part"`
	Year           string   `json:"year"`
	Resolution     string   `json:"resolution"`
	Season         *int     `json:"season"`
	Episode        *int     `json:"episode"`
}

// AITMDBSelectResult holds the selected TMDB ID and media type from AI candidate matching.
type AITMDBSelectResult struct {
	TMDBID *int   `json:"tmdb_id"`
	Type   string `json:"type"`
}

type tavilyCacheEntry struct {
	text string
	at   time.Time
}

// AIClient handles multi-provider AI recognition, optional web search/Tavily, and collection summaries.
type AIClient struct {
	mu              sync.Mutex
	searchCooldowns map[string]time.Time
	tavilyCache     map[string]tavilyCacheEntry
	tavilyOrder     []string
	tavilyEndpoint  string
	requestTimeout  time.Duration
	retryDelay      time.Duration
	maxRetries      int
	logFn           func(level, msg string)
}

// NewAIClient constructs a reusable AI client.
func NewAIClient() *AIClient {
	return &AIClient{
		searchCooldowns: make(map[string]time.Time),
		tavilyCache:     make(map[string]tavilyCacheEntry),
		tavilyEndpoint:  defaultTavilySearchURL,
		requestTimeout:  45 * time.Second,
		retryDelay:      defaultAIRetryDelay,
		maxRetries:      defaultAIMaxRetries,
	}
}

// SetLogger installs an optional logger callback receiving AI & Tavily trace entries.
func (a *AIClient) SetLogger(fn func(level, msg string)) {
	a.mu.Lock()
	a.logFn = fn
	a.mu.Unlock()
}

// ClearTavilyCache wipes the 2-hour in-memory Tavily result cache.
func (a *AIClient) ClearTavilyCache() {
	a.mu.Lock()
	a.tavilyCache = make(map[string]tavilyCacheEntry)
	a.tavilyOrder = nil
	a.mu.Unlock()
}

func (a *AIClient) emitLog(level, format string, args ...any) {
	a.mu.Lock()
	fn := a.logFn
	a.mu.Unlock()
	if fn == nil {
		return
	}
	fn(level, fmt.Sprintf(format, args...))
}

// NormalizeAIConfig applies provider defaults and sanitizes fields.
func NormalizeAIConfig(cfg AIConfig) AIConfig {
	p := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if _, ok := defaultProviderURLs[p]; !ok {
		p = "openai"
	}
	cfg.Provider = p
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultProviderURLs[p]
	}
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.Model == "" {
		cfg.Model = defaultProviderModels[p]
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.TavilyAPIKey = strings.TrimSpace(cfg.TavilyAPIKey)
	return cfg
}

// ToView redacts sensitive API keys.
func (c AIConfig) ToView() AIConfigView {
	norm := NormalizeAIConfig(c)
	return AIConfigView{
		Enabled:            norm.Enabled,
		Priority:           norm.Priority,
		Provider:           norm.Provider,
		BaseURL:            norm.BaseURL,
		HasAPIKey:          norm.APIKey != "",
		Model:              norm.Model,
		WebSearch:          norm.WebSearch,
		TavilyEnabled:      norm.TavilyEnabled,
		HasTavilyKey:       norm.TavilyAPIKey != "",
		SmartEpisodeOffset:  norm.SmartEpisodeOffset,
		SmartCollectionPlan: norm.SmartCollectionPlan,
		CompactLog:          norm.CompactLog,
	}
}

func (c AIConfig) isReady() bool {
	norm := NormalizeAIConfig(c)
	if !norm.Enabled {
		return false
	}
	if norm.Provider == "local" {
		return norm.BaseURL != "" && norm.Model != ""
	}
	return norm.APIKey != "" && norm.Model != ""
}

// TestConnection verifies provider connectivity with a minimal prompt.
func (a *AIClient) TestConnection(ctx context.Context, cfg AIConfig, proxyURL string) (string, error) {
	norm := NormalizeAIConfig(cfg)
	if norm.Provider != "local" && norm.APIKey == "" {
		return "", errors.New("请填写 API Key")
	}
	norm.Enabled = true
	reply, err := a.complete(WithNoAIRetry(ctx), norm, proxyURL,
		"Reply with a single word OK.",
		"healthcheck",
		false,
		false,
		0,
	)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return "", errors.New("AI 返回空响应")
	}
	return fmt.Sprintf("连接成功 (%s / %s)：%s", norm.Provider, norm.Model, truncateRunes(trimmed, 48)), nil
}

// ListModels fetches available chat-capable model IDs from the configured AI provider.
func (a *AIClient) ListModels(ctx context.Context, cfg AIConfig, proxyURL string) ([]string, error) {
	norm := NormalizeAIConfig(cfg)
	if norm.Provider != "local" && norm.APIKey == "" {
		return nil, errors.New("请先填写 API Key")
	}

	client := buildHTTPClient(norm.BaseURL, proxyURL, 20*time.Second)

	switch norm.Provider {
	case "claude":
		endpoint := buildClaudeBase(norm.BaseURL) + "/models?limit=1000"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", norm.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		raw, err := doAIRequest(client, req)
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, err
		}
		seen := make(map[string]struct{}, len(parsed.Data))
		out := make([]string, 0, len(parsed.Data))
		for _, item := range parsed.Data {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out, nil

	case "gemini":
		base := buildGeminiBase(norm.BaseURL)
		seen := make(map[string]struct{})
		out := make([]string, 0, 32)
		pageToken := ""
		for i := 0; i < 5; i++ {
			q := url.Values{}
			q.Set("pageSize", "1000")
			if pageToken != "" {
				q.Set("pageToken", pageToken)
			}
			endpoint := base + "/models?" + q.Encode()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("x-goog-api-key", norm.APIKey)
			raw, err := doAIRequest(client, req)
			if err != nil {
				return nil, err
			}
			var parsed struct {
				Models []struct {
					Name                       string   `json:"name"`
					SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
				} `json:"models"`
				NextPageToken string `json:"nextPageToken"`
			}
			if err := json.Unmarshal(raw, &parsed); err != nil {
				return nil, err
			}
			for _, item := range parsed.Models {
				hasGen := false
				for _, m := range item.SupportedGenerationMethods {
					if m == "generateContent" {
						hasGen = true
						break
					}
				}
				if !hasGen {
					continue
				}
				id := strings.TrimPrefix(strings.TrimSpace(item.Name), "models/")
				if id == "" || isNonChatGeminiModel(id) {
					continue
				}
				if _, ok := seen[id]; !ok {
					seen[id] = struct{}{}
					out = append(out, id)
				}
			}
			if strings.TrimSpace(parsed.NextPageToken) == "" {
				break
			}
			pageToken = parsed.NextPageToken
		}
		sort.Strings(out)
		return out, nil

	default: // openai & local
		endpoint := buildOpenAIModelsEndpoint(norm.BaseURL)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if norm.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+norm.APIKey)
		}
		raw, err := doAIRequest(client, req)
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, err
		}
		isOfficialOpenAI := norm.Provider == "openai" && strings.Contains(strings.ToLower(norm.BaseURL), "api.openai.com")
		seen := make(map[string]struct{}, len(parsed.Data))
		out := make([]string, 0, len(parsed.Data))
		for _, item := range parsed.Data {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			if isOfficialOpenAI && !isChatOpenAIModel(id) {
				continue
			}
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
		sort.Strings(out)
		return out, nil
	}
}

// ExtractMediaName performs stage-1 AI filename/torrent title parsing.
func (a *AIClient) ExtractMediaName(ctx context.Context, cfg AIConfig, proxyURL, filename string) (*AIExtractResult, error) {
	if !cfg.isReady() || strings.TrimSpace(filename) == "" {
		return nil, nil
	}
	norm := NormalizeAIConfig(cfg)
	anySearch := (norm.WebSearch && norm.Provider != "local") || (norm.TavilyEnabled && norm.TavilyAPIKey != "")
	searchHint := ""
	if anySearch {
		searchHint = "If the release is a recent/unfamiliar movie, anime theatrical film (e.g. 'Movie 29'), or non-Chinese title, use web search or any provided web search reference results to find its official Chinese title, original-language title (e.g. Japanese), and release year on TMDB/Wikipedia.\n"
	}

	prompt := "You are an expert media filename & torrent parser for TMDB metadata matching.\n" +
		searchHint +
		"Rules:\n" +
		"1. Strip release/fansub groups ([DBD-Raws], [VCB-Studio], etc.), resolutions, codecs, audio tags, and non-official sequel numbering like 'Movie 29', 'M29', 'The Movie 29', '剧场版29' that TMDB does NOT include in official titles.\n" +
		"2. Prefer the official Chinese title found in web search results for 'title'; ONLY put a Chinese title in 'title' if confirmed in web search results or known with high confidence, otherwise put the clean original/English title from the filename.\n" +
		"3. Put official original-language title in 'original_title' if known, else ''.\n" +
		"4. Put clean English title in 'en_title' if present/known, else ''.\n" +
		"5. Put 2 to 4 TMDB search queries in 'search_keywords' ordered from specific to broad.\n" +
		"6. Set 'type' to 'movie' for films & theatrical anime movies, or 'tv' for episodic TV/anime series.\n" +
		"7. For multi-season anime with arc subtitles or season markers ('第二季', 'Season 2', 'Part 2'), put the parent TV series title in 'title' (without the season suffix) and set 'season' to its TMDB season number. For TV/anime series, set 'year' ONLY to the Season 1 premiere year of the parent series on TMDB; if unsure or if the input is Season 2+, set 'year' to '' (do NOT put the sequel season's broadcast year).\n" +
		"8. For series specials ('OVA', 'OAD', 'SP', 'Special', '特典'), set 'type' to 'tv' and 'season' to 0.\n" +
		"9. Return ONLY a valid JSON object without explanation:\n" +
		`{"title":string,"original_title":string,"en_title":string,"search_keywords":[string],"type":"movie"|"tv"|null,"version":string,"part":string,"year":string,"resolution":string,"season":number|null,"episode":number|null}`

	userMsg := filename
	useNativeSearch := norm.WebSearch && norm.Provider != "local"
	var raw string
	var err error

	if useNativeSearch {
		if a.isSearchCooledDown(norm) {
			if !norm.CompactLog {
				a.emitLog("INFO", "[AI Stage1] 模型原生联网搜索处于 600s 冷却期内，将回退至 Tavily/离线模式")
			}
		} else {
			if !norm.CompactLog {
				a.emitLog("INFO", "[AI Stage1 发送提示词 (原生联网)] provider=%s model=%s\n--- System Prompt ---\n%s\n--- User Prompt ---\n%s",
					norm.Provider, norm.Model, prompt, userMsg)
			}
			start := time.Now()
			raw, err = a.complete(ctx, norm, proxyURL, prompt, userMsg, true, true, 0)
			elapsed := time.Since(start).Round(time.Millisecond)
			if err != nil {
				a.emitLog("WARN", "[AI Stage1 原生联网调用失败] 耗时 %s | 错误: %v（已触发 600s 冷却并尝试降级）", elapsed, err)
				a.markSearchCooldown(norm)
				raw = ""
			} else if norm.CompactLog {
				a.emitLog("INFO", "[AI 调用成功] Stage1 (%s/%s · 原生联网) 耗时 %s | 输入: %q", norm.Provider, norm.Model, elapsed, filename)
			} else {
				a.emitLog("INFO", "[AI Stage1 返回结果 (原生联网)] 耗时 %s\n%s", elapsed, raw)
			}
		}
	}

	if raw == "" {
		usedTavily := false
		if norm.TavilyEnabled && norm.TavilyAPIKey != "" {
			if ctxText := a.searchTavilyContext(ctx, norm.TavilyAPIKey, proxyURL, filename, norm.CompactLog); ctxText != "" {
				usedTavily = true
				userMsg += "\n\nWeb search reference results (for verifying official Chinese/original title & release year):\n" + ctxText
			}
		} else if !norm.CompactLog {
			a.emitLog("INFO", "[Tavily] 未启用或未配置 Tavily API Key，跳过 Tavily 联网搜索")
		}
		if !norm.CompactLog {
			a.emitLog("INFO", "[AI Stage1 发送提示词] provider=%s model=%s webSearch=false\n--- System Prompt ---\n%s\n--- User Prompt ---\n%s",
				norm.Provider, norm.Model, prompt, userMsg)
		}
		start := time.Now()
		raw, err = a.complete(ctx, norm, proxyURL, prompt, userMsg, true, false, 0)
		elapsed := time.Since(start).Round(time.Millisecond)
		if err != nil {
			a.emitLog("ERROR", "[AI Stage1 调用失败] 耗时 %s | 错误: %v", elapsed, err)
			return nil, err
		}
		if norm.CompactLog {
			searchTag := ""
			if usedTavily {
				searchTag = " · 含Tavily"
			}
			a.emitLog("INFO", "[AI 调用成功] Stage1 (%s/%s%s) 耗时 %s | 输入: %q", norm.Provider, norm.Model, searchTag, elapsed, filename)
		} else {
			a.emitLog("INFO", "[AI Stage1 返回结果] 耗时 %s\n%s", elapsed, raw)
		}
	}

	jsonStr, ok := extractJSON(raw)
	if !ok {
		a.emitLog("WARN", "[AI Stage1 解析异常] 未从回复中提取到有效 JSON")
		return nil, fmt.Errorf("AI 未返回有效 JSON")
	}
	var out AIExtractResult
	if err := json.Unmarshal([]byte(jsonStr), &out); err != nil {
		a.emitLog("WARN", "[AI Stage1 JSON 反序列化失败] %v", err)
		return nil, err
	}
	return &out, nil
}

// SelectTMDBCandidate runs stage-2 AI candidate selection against real TMDB results.
func (a *AIClient) SelectTMDBCandidate(ctx context.Context, cfg AIConfig, proxyURL, filename string, parsed any, candidates []TMDBCandidate) (*AITMDBSelectResult, error) {
	if !cfg.isReady() || len(candidates) == 0 {
		return nil, nil
	}
	norm := NormalizeAIConfig(cfg)
	prompt := "You match a media filename/torrent against real TMDB search results.\n" +
		"Compare the filename and parsed hints against each candidate's title, original_title, year, type, and overview.\n" +
		"Rules:\n" +
		"1. Recognize cross-language equivalents across Chinese/English/Japanese/Korean.\n" +
		"2. Distinguish movies and distinct TV franchises carefully: do NOT pick a different movie number or unrelated series. NOTE: For multi-season TV/anime series, TMDB always stores the Season 1 premiere year as the series 'year' — if the input is Season 2+ or Part 2+ (e.g. '第二季', 'Season 2', 'Part 2'), a newer broadcast year in the input or hints is EXPECTED and MUST still match the parent TV series.\n" +
		"3. If NONE of the candidates matches this media file, return {\"tmdb_id\": null, \"type\": null}.\n" +
		"4. Return ONLY a valid JSON object:\n" +
		`{"tmdb_id":number|null,"type":"movie"|"tv"|null}`

	payload := map[string]any{
		"filename":        filename,
		"parsed_hints":    parsed,
		"tmdb_candidates": candidates,
	}
	encoded, _ := json.Marshal(payload)
	if !norm.CompactLog {
		a.emitLog("INFO", "[AI Stage2 候选匹配发送提示词] provider=%s model=%s | 候选数=%d\n--- System Prompt ---\n%s\n--- User Payload ---\n%s",
			norm.Provider, norm.Model, len(candidates), prompt, string(encoded))
	}
	start := time.Now()
	raw, err := a.complete(ctx, norm, proxyURL, prompt, string(encoded), true, false, 0)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		a.emitLog("ERROR", "[AI Stage2 候选匹配调用失败] 耗时 %s | 错误: %v", elapsed, err)
		return nil, err
	}
	if norm.CompactLog {
		a.emitLog("INFO", "[AI 调用成功] Stage2 候选匹配 (%s/%s · %d条候选) 耗时 %s", norm.Provider, norm.Model, len(candidates), elapsed)
	} else {
		a.emitLog("INFO", "[AI Stage2 候选匹配返回结果] 耗时 %s\n%s", elapsed, raw)
	}
	jsonStr, ok := extractJSON(raw)
	if !ok {
		a.emitLog("WARN", "[AI Stage2 解析异常] 未返回有效 JSON")
		return nil, fmt.Errorf("AI 候选匹配未返回有效 JSON")
	}
	var out AITMDBSelectResult
	if err := json.Unmarshal([]byte(jsonStr), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

var seasonZeroPadRe = regexp.MustCompile(`\bSeason\s+0+([1-9]\d*)\b`)

// GenerateFolderSummary generates the Chinese 文件夹内容说明.txt body for transferred collection folders.
func (a *AIClient) GenerateFolderSummary(ctx context.Context, cfg AIConfig, proxyURL, showTitle, srcRootName string, allRelFiles, transferredItems, skippedPeripherals []string) (string, error) {
	if !cfg.isReady() {
		return "", nil
	}
	norm := NormalizeAIConfig(cfg)
	prompt := "你是家庭媒体库整理助手。请根据提供的「原下载文件夹完整文件列表（含体积）」、「已自动转入媒体库的文件（箭头右侧为真实目标子文件夹与文件名）」和「已跳过的周边视频」，" +
		"用清晰易读的中文纯文本（不要用 Markdown 代码块包裹）生成一份《文件夹内容说明》。\n" +
		"要求包含以下三部分：\n" +
		"一、【合集内容概览】：一眼看懂这个下载包里都有什么板块（例如正片共几集、是否有 OVA/OAD/SP/评论音轨特典、是否附带 OST 原声音乐、Radio/Drama CD 广播剧、Booklet/Scans 扫图画册、NCOP/NCED/PV/CM 花絮等）。\n" +
		"二、【已转入媒体库】：按「transferred_to_library」中箭头右侧真实的媒体库子目录分组概括已放入的内容（严格使用实际子文件夹名，例如 Season 1、Season 2、Specials；季号绝不补前导零，禁止写成 Season 01）。\n" +
		"三、【未转移（保留在原下载目录）】：分类列出未转入媒体库的附属资源（如音乐 CD、广播剧、扫图画册、打包画廊、宣传花絮等）及其在原文件夹中的子目录位置，方便按需前往原目录取用。\n" +
		"保持条理清晰、简洁实用。"

	limit := func(s []string, n int) []string {
		if len(s) <= n {
			return s
		}
		return s[:n]
	}
	bodyObj := map[string]any{
		"media_title":               showTitle,
		"source_folder":             srcRootName,
		"total_source_files_count":  len(allRelFiles),
		"source_files_sample":       limit(allRelFiles, 180),
		"transferred_to_library":    limit(transferredItems, 120),
		"skipped_peripheral_videos": limit(skippedPeripherals, 60),
	}
	encoded, _ := json.Marshal(bodyObj)
	res, err := a.complete(ctx, norm, proxyURL, prompt, string(encoded), false, false, 0.2)
	if err != nil {
		return "", err
	}
	cleaned := strings.TrimSpace(thinkTagRe.ReplaceAllString(res, ""))
	cleaned = seasonZeroPadRe.ReplaceAllString(cleaned, "Season $1")
	return cleaned, nil
}

// ResolveCourEpisodeOffset uses AI (and optional web search/Tavily) to locate the starting TMDB S01 episode
// for a fansub-split multi-cour release (subSeason >= 2), returning the positive offset (startEpisode - 1).
func (a *AIClient) ResolveCourEpisodeOffset(
	ctx context.Context,
	cfg AIConfig,
	proxyURL, showTitle, originalTitle string,
	subSeason int,
	sampleFilename string,
	s1Episodes []SeasonEpisodeInfo,
) int {
	if !cfg.isReady() || subSeason < 2 || len(s1Episodes) == 0 {
		return 0
	}
	norm := NormalizeAIConfig(cfg)

	type compactEp struct {
		Ep      int    `json:"ep"`
		AirDate string `json:"air_date,omitempty"`
		Name    string `json:"name,omitempty"`
	}
	limit := len(s1Episodes)
	if limit > 120 {
		limit = 120
	}
	epList := make([]compactEp, 0, limit)
	for i := 0; i < limit; i++ {
		ep := s1Episodes[i]
		if ep.EpisodeNumber <= 0 {
			continue
		}
		epList = append(epList, compactEp{
			Ep:      ep.EpisodeNumber,
			AirDate: ep.AirDate,
			Name:    truncateRunes(ep.Name, 36),
		})
	}
	if len(epList) == 0 {
		return 0
	}

	epJSON, _ := json.Marshal(epList)
	systemPrompt := "You are an anime & TV episode-mapping assistant. " +
		"TMDB merged multiple cours/parts into Season 1, whereas fansubs or users labeled this release as Season " + fmt.Sprintf("%d", subSeason) + ". " +
		"Using the TMDB Season 1 episode air dates (look for multi-month cour breaks) and optional web search results, find which TMDB Season 1 episode number corresponds to Season " + fmt.Sprintf("%d", subSeason) + " Episode 1.\n" +
		"Return ONLY JSON: {\"start_episode\": int_or_null}"

	userMsg := fmt.Sprintf("Show: %s (%s)\nFansub Season: %d\nSample: %s\nTMDB S01 Episodes:\n%s",
		showTitle, originalTitle, subSeason, sampleFilename, string(epJSON))

	useNative := norm.WebSearch && norm.Provider != "local"
	var raw string
	var err error
	if useNative && !a.isSearchCooledDown(norm) {
		if !norm.CompactLog {
			a.emitLog("INFO", "[AI 季集偏移推算 (原生联网)] 剧名=%s S%02d | model=%s\n--- User Prompt ---\n%s",
				showTitle, subSeason, norm.Model, userMsg)
		}
		start := time.Now()
		raw, err = a.complete(ctx, norm, proxyURL, systemPrompt, userMsg, true, true, 0)
		elapsed := time.Since(start).Round(time.Millisecond)
		if err != nil {
			a.emitLog("WARN", "[AI 季集偏移原生联网失败] 耗时 %s | %v", elapsed, err)
			a.markSearchCooldown(norm)
			raw = ""
		} else if norm.CompactLog {
			a.emitLog("INFO", "[AI 调用成功] 季集偏移推算 (%s/%s · 原生联网) 剧名=%s S%02d | 耗时 %s", norm.Provider, norm.Model, showTitle, subSeason, elapsed)
		} else {
			a.emitLog("INFO", "[AI 季集偏移返回] 耗时 %s\n%s", elapsed, raw)
		}
	}
	if raw == "" {
		if norm.TavilyEnabled && norm.TavilyAPIKey != "" {
			q := strings.TrimSpace(showTitle + " season " + fmt.Sprintf("%d", subSeason) + " episodes")
			if ctxText := a.searchTavilyContext(ctx, norm.TavilyAPIKey, proxyURL, q, norm.CompactLog); ctxText != "" {
				userMsg += "\n\nWeb search context:\n" + ctxText
			}
		}
		if !norm.CompactLog {
			a.emitLog("INFO", "[AI 季集偏移推算发送提示词] 剧名=%s S%02d | model=%s\n--- System Prompt ---\n%s\n--- User Prompt ---\n%s",
				showTitle, subSeason, norm.Model, systemPrompt, userMsg)
		}
		start := time.Now()
		raw, err = a.complete(ctx, norm, proxyURL, systemPrompt, userMsg, true, false, 0)
		elapsed := time.Since(start).Round(time.Millisecond)
		if err != nil {
			a.emitLog("ERROR", "[AI 季集偏移调用失败] 耗时 %s | %v", elapsed, err)
			return 0
		}
		if norm.CompactLog {
			a.emitLog("INFO", "[AI 调用成功] 季集偏移推算 (%s/%s) 剧名=%s S%02d | 耗时 %s", norm.Provider, norm.Model, showTitle, subSeason, elapsed)
		} else {
			a.emitLog("INFO", "[AI 季集偏移返回] 耗时 %s\n%s", elapsed, raw)
		}
	}

	jsonStr, ok := extractJSON(raw)
	if !ok {
		return 0
	}
	var parsed struct {
		StartEpisode *int `json:"start_episode"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &parsed); err != nil || parsed.StartEpisode == nil || *parsed.StartEpisode <= 1 {
		return 0
	}
	return *parsed.StartEpisode - 1
}

func (a *AIClient) complete(ctx context.Context, cfg AIConfig, proxyURL, systemPrompt, userMessage string, jsonMode, webSearch bool, temperature float64) (string, error) {
	client := buildHTTPClient(cfg.BaseURL, proxyURL, a.requestTimeout)
	maxRetries := a.maxRetries
	if isNoAIRetry(ctx) || maxRetries < 0 {
		maxRetries = 0
	}
	delay := a.retryDelay
	if delay <= 0 {
		delay = defaultAIRetryDelay
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		var out string
		switch cfg.Provider {
		case "claude":
			out, lastErr = a.callClaude(ctx, client, cfg, systemPrompt, userMessage, webSearch, temperature)
		case "gemini":
			out, lastErr = a.callGemini(ctx, client, cfg, systemPrompt, userMessage, jsonMode, webSearch, temperature)
		default: // openai & local
			out, lastErr = a.callOpenAICompat(ctx, client, cfg, systemPrompt, userMessage, jsonMode, webSearch, temperature)
		}
		if lastErr == nil {
			return out, nil
		}
		var httpErr *aiHTTPError
		if !errors.As(lastErr, &httpErr) || !httpErr.isRetryable() || attempt >= maxRetries {
			return "", lastErr
		}
		a.emitLog("WARN", "[AI 临时异常 HTTP %d] %s/%s 服务繁忙，将在 %s 后进行第 %d/%d 次重试",
			httpErr.StatusCode, cfg.Provider, cfg.Model, delay.Round(time.Second), attempt+1, maxRetries)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
	return "", lastErr
}

func (a *AIClient) callOpenAICompat(ctx context.Context, client *http.Client, cfg AIConfig, systemPrompt, userMessage string, jsonMode, webSearch bool, temperature float64) (string, error) {
	endpoint := buildOpenAIEndpoint(cfg.BaseURL)
	payload := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userMessage},
		},
		"temperature": temperature,
	}
	if jsonMode && cfg.Provider == "openai" {
		payload["response_format"] = map[string]string{"type": "json_object"}
	}
	if webSearch && cfg.Provider == "openai" && strings.Contains(strings.ToLower(cfg.BaseURL), "api.openai.com") {
		payload["web_search_options"] = map[string]string{"search_context_size": "low"}
	}

	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}

	respBody, err := doAIRequest(client, req)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("OpenAI 兼容接口未返回 choices")
	}
	return parsed.Choices[0].Message.Content, nil
}

func (a *AIClient) callClaude(ctx context.Context, client *http.Client, cfg AIConfig, systemPrompt, userMessage string, webSearch bool, temperature float64) (string, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	endpoint := base + "/messages"

	payload := map[string]any{
		"model":       cfg.Model,
		"max_tokens":  1536,
		"temperature": temperature,
		"system":      systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userMessage},
		},
	}
	if webSearch {
		payload["tools"] = []map[string]any{
			{"type": "web_search_20250305", "name": "web_search", "max_uses": 2},
		}
	}

	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", cfg.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	respBody, err := doAIRequest(client, req)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}
	if sb.Len() == 0 {
		return "", errors.New("Claude 未返回文本内容")
	}
	return sb.String(), nil
}

func (a *AIClient) callGemini(ctx context.Context, client *http.Client, cfg AIConfig, systemPrompt, userMessage string, jsonMode, webSearch bool, temperature float64) (string, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if !strings.HasSuffix(base, "/v1beta") && !strings.HasSuffix(base, "/v1") {
		base += "/v1beta"
	}
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", base, url.PathEscape(cfg.Model))

	genCfg := map[string]any{
		"temperature": temperature,
	}
	if jsonMode && !webSearch {
		genCfg["responseMimeType"] = "application/json"
	}

	payload := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]string{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]string{{"text": userMessage}}},
		},
		"generationConfig": genCfg,
		"safetySettings": []map[string]string{
			{"category": "HARM_CATEGORY_HARASSMENT", "threshold": "BLOCK_NONE"},
			{"category": "HARM_CATEGORY_HATE_SPEECH", "threshold": "BLOCK_NONE"},
			{"category": "HARM_CATEGORY_SEXUALLY_EXPLICIT", "threshold": "BLOCK_NONE"},
			{"category": "HARM_CATEGORY_DANGEROUS_CONTENT", "threshold": "BLOCK_NONE"},
		},
	}
	if webSearch {
		payload["tools"] = []map[string]any{{"google_search": map[string]any{}}}
	}

	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", cfg.APIKey)

	respBody, err := doAIRequest(client, req)
	if err != nil {
		return "", err
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Candidates) == 0 {
		return "", errors.New("Gemini 未返回候选响应")
	}
	var sb strings.Builder
	for _, p := range parsed.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return sb.String(), nil
}

func (a *AIClient) searchTavilyContext(ctx context.Context, apiKey, proxyURL, source string, compactLog bool) string {
	query := buildTavilyQuery(source)
	if query == "" {
		if !compactLog {
			a.emitLog("INFO", "[Tavily] 清洗后的搜索词为空，跳过搜索")
		}
		return ""
	}

	a.mu.Lock()
	if entry, ok := a.tavilyCache[query]; ok && time.Since(entry.at) < 2*time.Hour {
		a.mu.Unlock()
		if !compactLog {
			a.emitLog("INFO", "[Tavily 命中 2 小时内存缓存] 搜索词: %q\n--- 缓存摘要 ---\n%s", query, entry.text)
		}
		return entry.text
	}
	a.mu.Unlock()

	if !compactLog {
		a.emitLog("INFO", "[Tavily 发起实时联网搜索] 搜索词: %q", query)
	}
	start := time.Now()
	client := buildHTTPClient(a.tavilyEndpoint, proxyURL, 15*time.Second)
	payload := map[string]any{
		"query":          query,
		"search_depth":   "basic",
		"max_results":    5,
		"include_answer": true,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.tavilyEndpoint, bytes.NewReader(raw))
	if err != nil {
		if !compactLog {
			a.emitLog("WARN", "[Tavily 请求构造失败] %v", err)
		}
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	respBody, err := doAIRequest(client, req)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		if !compactLog {
			a.emitLog("WARN", "[Tavily 搜索失败] 搜索词: %q | 耗时 %s | 错误: %v", query, elapsed, err)
		}
		return ""
	}
	var res struct {
		Answer  string `json:"answer"`
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBody, &res); err != nil {
		if !compactLog {
			a.emitLog("WARN", "[Tavily 响应 JSON 解析失败] 耗时 %s | %v", elapsed, err)
		}
		return ""
	}

	var lines []string
	if strings.TrimSpace(res.Answer) != "" {
		lines = append(lines, "Summary: "+strings.TrimSpace(res.Answer))
	}
	for _, r := range res.Results {
		lines = append(lines, fmt.Sprintf("- %s (%s): %s", r.Title, r.URL, truncateRunes(r.Content, 240)))
	}
	joined := strings.Join(lines, "\n")
	if joined == "" {
		if !compactLog {
			a.emitLog("INFO", "[Tavily 搜索返回空结果] 搜索词: %q | 耗时 %s", query, elapsed)
		}
		return ""
	}
	if !compactLog {
		a.emitLog("INFO", "[Tavily 搜索返回] 搜索词: %q | 耗时 %s | 返回 %d 条结果\n%s", query, elapsed, len(res.Results), joined)
	}

	a.mu.Lock()
	if len(a.tavilyOrder) >= maxTavilyCacheEntries {
		evict := a.tavilyOrder[0]
		a.tavilyOrder = a.tavilyOrder[1:]
		delete(a.tavilyCache, evict)
	}
	if _, exists := a.tavilyCache[query]; !exists {
		a.tavilyOrder = append(a.tavilyOrder, query)
	}
	a.tavilyCache[query] = tavilyCacheEntry{text: joined, at: time.Now()}
	a.mu.Unlock()
	return joined
}

func (a *AIClient) cooldownKey(cfg AIConfig) string {
	prefix := cfg.APIKey
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return cfg.Provider + "|" + cfg.Model + "|" + prefix
}

func (a *AIClient) isSearchCooledDown(cfg AIConfig) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.searchCooldowns[a.cooldownKey(cfg)]
	return ok && time.Since(t) < nativeSearchCooldown
}

func (a *AIClient) markSearchCooldown(cfg AIConfig) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.searchCooldowns[a.cooldownKey(cfg)] = time.Now()
}

func buildOpenAIBase(baseURL string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	b = strings.TrimSuffix(b, "/chat/completions")
	b = strings.TrimSuffix(b, "/models")
	if !strings.HasSuffix(b, "/v1") && !strings.Contains(b, "/v1/") {
		b += "/v1"
	}
	return b
}

func buildOpenAIEndpoint(baseURL string) string {
	return buildOpenAIBase(baseURL) + "/chat/completions"
}

func buildOpenAIModelsEndpoint(baseURL string) string {
	return buildOpenAIBase(baseURL) + "/models"
}

func buildClaudeBase(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base
}

func buildGeminiBase(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(base, "/v1beta") && !strings.HasSuffix(base, "/v1") {
		base += "/v1beta"
	}
	return base
}

func isChatOpenAIModel(id string) bool {
	lower := strings.ToLower(id)
	prefixes := []string{"gpt-", "chatgpt-", "o1", "o3", "o4", "gpt"}
	matched := false
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	excluded := []string{"embedding", "whisper", "tts", "dall-e", "davinci", "babbage", "moderation", "realtime", "audio", "transcribe", "image"}
	for _, kw := range excluded {
		if strings.Contains(lower, kw) {
			return false
		}
	}
	return true
}

func isNonChatGeminiModel(id string) bool {
	lower := strings.ToLower(id)
	for _, kw := range []string{"embedding", "aqa", "imagen", "tts", "image-generation", "veo"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func doAIRequest(client *http.Client, req *http.Request) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &aiHTTPError{
			StatusCode: resp.StatusCode,
			Body:       truncateRunes(string(body), 200),
		}
	}
	return body, nil
}

func extractJSON(raw string) (string, bool) {
	clean := thinkTagRe.ReplaceAllString(raw, "")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "", false
	}

	if matches := fencedJSONRe.FindAllStringSubmatch(clean, -1); len(matches) > 0 {
		last := strings.TrimSpace(matches[len(matches)-1][1])
		if json.Valid([]byte(last)) {
			return last, true
		}
	}

	if json.Valid([]byte(clean)) && strings.HasPrefix(clean, "{") {
		return clean, true
	}

	// Scan for outermost balanced `{...}` object.
	for i := 0; i < len(clean); i++ {
		if clean[i] != '{' {
			continue
		}
		depth := 0
		inStr := false
		escaped := false
		for j := i; j < len(clean); j++ {
			ch := clean[j]
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' && inStr {
				escaped = true
				continue
			}
			if ch == '"' {
				inStr = !inStr
				continue
			}
			if inStr {
				continue
			}
			if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
				if depth == 0 {
					cand := clean[i : j+1]
					if json.Valid([]byte(cand)) {
						return cand, true
					}
					break
				}
			}
		}
	}
	return "", false
}

func buildTavilyQuery(source string) string {
	cleaned := SanitizeAIInput(source)
	// When cleaned still contains directory segments (e.g. "ShowFolder/Season 1/01.mkv"),
	// prefer the leaf filename if it carries real title text, otherwise fall back to the parent folder.
	candidate := cleaned
	if strings.Contains(cleaned, "/") && !strings.Contains(cleaned, " / ") {
		segs := strings.Split(cleaned, "/")
		leaf := cleanTavilyText(segs[len(segs)-1])
		if len([]rune(leaf)) >= 3 && !isPureDigitsOrEpisode(leaf) {
			candidate = segs[len(segs)-1]
		} else {
			for i := len(segs) - 2; i >= 0; i-- {
				p := cleanTavilyText(segs[i])
				if len([]rune(p)) >= 2 && !isPureDigitsOrEpisode(p) && !plainSeasonDir.MatchString(strings.TrimSpace(segs[i])) {
					candidate = segs[i]
					break
				}
			}
		}
	}
	q := cleanTavilyText(candidate)
	if q == "" {
		return ""
	}
	hasCN := false
	for _, r := range q {
		if unicode.Is(unicode.Han, r) {
			hasCN = true
			break
		}
	}
	if !hasCN {
		q += " 中文 译名 TMDB"
	}
	return q
}

func cleanTavilyText(s string) string {
	q := jsonNoNoiseRe.ReplaceAllString(strings.TrimSpace(s), "")
	q = crcOrBracketRe.ReplaceAllString(q, " ")
	q = tavilySeasonEpRe.ReplaceAllString(q, " ")
	q = tavilyDashEpRe.ReplaceAllString(q, " ")
	q = tavilyCNEpRe.ReplaceAllString(q, " ")
	q = tavilyTechNoiseRe.ReplaceAllString(q, " ")
	q = strings.ReplaceAll(q, "_", " ")
	q = strings.Trim(multiSpaceRe.ReplaceAllString(strings.TrimSpace(q), " "), "-–—·. ")
	return strings.TrimSpace(q)
}

func isPureDigitsOrEpisode(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return true
	}
	for _, r := range s {
		if !(unicode.IsDigit(r) || r == 'e' || r == 'p' || r == 's' || r == 'v' || r == '-' || r == ' ' || r == '.') {
			return false
		}
	}
	return true
}

func buildHTTPClient(targetURL, proxyURL string, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	}
	if strings.TrimSpace(proxyURL) != "" && !isLocalOrPrivateTarget(targetURL) {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func isLocalOrPrivateTarget(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "..."
}
