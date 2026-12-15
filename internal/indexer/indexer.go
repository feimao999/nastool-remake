package indexer

import (
	"context"
	"errors"
	"fmt"
	"html"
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
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/rss"
)

const configKeyIndexerSettings = "indexer.settings"

// SiteConfig stores user-configurable toggle and optional mirror domain for a public indexer.
type SiteConfig struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Category      string `json:"category"` // anime | tv | general
	Description   string `json:"description"`
	DefaultDomain string `json:"defaultDomain"`
	CustomDomain  string `json:"customDomain"`
	Enabled       bool   `json:"enabled"`
}

// Settings holds persisted builtin public indexer configuration.
type Settings struct {
	UseProxy bool         `json:"useProxy"`
	Sites    []SiteConfig `json:"sites"`
}

// TorrentResult represents one search hit returned by a builtin public indexer.
type TorrentResult struct {
	SiteID    string `json:"siteId"`
	SiteName  string `json:"siteName"`
	Title     string `json:"title"`
	Enclosure string `json:"enclosure"`
	PageURL   string `json:"pageUrl"`
	SizeBytes int64  `json:"sizeBytes"`
	PubDate   string `json:"pubDate"`
}

type siteSpec struct {
	ID            string
	Name          string
	Category      string
	Description   string
	DefaultDomain string
	DefaultOn     bool
	Mode          string // rss | html_eztv | html_u9a9
	SearchPath    string // contains %s for escaped query
}

var builtinSpecs = []siteSpec{
	{
		ID:            "dmhy",
		Name:          "动漫花园",
		Category:      "anime",
		Description:   "中文动漫 BT/磁力资源站（RSS 搜索）",
		DefaultDomain: "https://dmhy.org",
		DefaultOn:     true,
		Mode:          "rss",
		SearchPath:    "/topics/rss/rss.xml?keyword=%s",
	},
	{
		ID:            "mikanani",
		Name:          "蜜柑",
		Category:      "anime",
		Description:   "Mikan Project 蜜柑计划公开搜索（RSS）",
		DefaultDomain: "https://mikanime.tv",
		DefaultOn:     true,
		Mode:          "rss",
		SearchPath:    "/RSS/Search?searchstr=%s",
	},
	{
		ID:            "nyaa",
		Name:          "NYAA",
		Category:      "anime",
		Description:   "国际综合动漫与东亚影视公开站（RSS）",
		DefaultDomain: "https://nyaa.si",
		DefaultOn:     true,
		Mode:          "rss",
		SearchPath:    "/?page=rss&q=%s",
	},
	{
		ID:            "acgrip",
		Name:          "ACG.RIP",
		Category:      "anime",
		Description:   "中文动漫新番发布站（RSS 搜索）",
		DefaultDomain: "https://acg.rip",
		DefaultOn:     true,
		Mode:          "rss",
		SearchPath:    "/.xml?term=%s",
	},
	{
		ID:            "eztv",
		Name:          "EZTV",
		Category:      "tv",
		Description:   "欧美剧集公开磁力站",
		DefaultDomain: "https://eztv.re",
		DefaultOn:     true,
		Mode:          "html_eztv",
		SearchPath:    "/search/%s",
	},
	{
		ID:            "comicat",
		Name:          "漫喵",
		Category:      "anime",
		Description:   "漫喵动漫 BT 站（RSS 搜索）",
		DefaultDomain: "https://www.comicat.org",
		DefaultOn:     false,
		Mode:          "rss",
		SearchPath:    "/rss-%s.xml",
	},
	{
		ID:            "u9a9",
		Name:          "u9a9",
		Category:      "general",
		Description:   "综合影视与动漫磁力索引站",
		DefaultDomain: "https://u9a9.de",
		DefaultOn:     false,
		Mode:          "html_u9a9",
		SearchPath:    "/?type=all&search=%s",
	},
	{
		ID:            "nyaaink",
		Name:          "NYAA(INK)",
		Category:      "anime",
		Description:   "NYAA 镜像站点（RSS 搜索）",
		DefaultDomain: "https://nyaa.ink",
		DefaultOn:     false,
		Mode:          "rss",
		SearchPath:    "/?page=rss&q=%s",
	},
	{
		ID:            "nyaasukebei",
		Name:          "NYAA(SUKEBEI)",
		Category:      "general",
		Description:   "NYAA Sukebei 公开索引站（RSS 搜索）",
		DefaultDomain: "https://sukebei.nyaa.si",
		DefaultOn:     false,
		Mode:          "rss",
		SearchPath:    "/?page=rss&q=%s",
	},
}

var (
	reRow        = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr>`)
	reMagnet     = regexp.MustCompile(`(?i)href=["'](magnet:\?xt=urn:btih:[^"']+)["']`)
	reTorrent    = regexp.MustCompile(`(?i)href=["']([^"']+\.torrent(?:\?[^"']*)?)["']`)
	reAnchorText = regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']+)["'][^>]*>(.*?)</a>`)
	reHTMLTags   = regexp.MustCompile(`(?s)<[^>]+>`)
	reSize       = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(TB|GB|MB|KB|TiB|GiB|MiB|KiB)`)
)

// Service manages builtin public torrent indexers (no PT private sites).
type Service struct {
	db         *db.DB
	recognizer *recognizer.Service
}

// NewService constructs a builtin public indexer service.
func NewService(database *db.DB, rec *recognizer.Service) *Service {
	return &Service{
		db:         database,
		recognizer: rec,
	}
}

func defaultSettings() Settings {
	sites := make([]SiteConfig, 0, len(builtinSpecs))
	for _, sp := range builtinSpecs {
		sites = append(sites, SiteConfig{
			ID:            sp.ID,
			Name:          sp.Name,
			Category:      sp.Category,
			Description:   sp.Description,
			DefaultDomain: sp.DefaultDomain,
			Enabled:       sp.DefaultOn,
		})
	}
	return Settings{
		UseProxy: true,
		Sites:    sites,
	}
}

// GetSettings loads saved indexer choices merged with the full builtin public catalog.
func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	def := defaultSettings()
	if s.db == nil {
		return def, nil
	}
	var saved Settings
	found, err := s.db.GetConfig(ctx, configKeyIndexerSettings, &saved)
	if err != nil {
		return def, err
	}
	if !found {
		return def, nil
	}
	byID := make(map[string]SiteConfig, len(saved.Sites))
	for _, st := range saved.Sites {
		byID[strings.ToLower(strings.TrimSpace(st.ID))] = st
	}
	merged := Settings{
		UseProxy: saved.UseProxy,
		Sites:    make([]SiteConfig, 0, len(builtinSpecs)),
	}
	for _, sp := range builtinSpecs {
		sc := SiteConfig{
			ID:            sp.ID,
			Name:          sp.Name,
			Category:      sp.Category,
			Description:   sp.Description,
			DefaultDomain: sp.DefaultDomain,
			Enabled:       sp.DefaultOn,
		}
		if prev, ok := byID[sp.ID]; ok {
			sc.Enabled = prev.Enabled
			sc.CustomDomain = strings.TrimSpace(prev.CustomDomain)
		}
		merged.Sites = append(merged.Sites, sc)
	}
	return merged, nil
}

// SaveSettings validates and persists builtin public indexer choices.
func (s *Service) SaveSettings(ctx context.Context, input Settings) (Settings, error) {
	byID := make(map[string]SiteConfig, len(input.Sites))
	for _, st := range input.Sites {
		byID[strings.ToLower(strings.TrimSpace(st.ID))] = st
	}
	next := Settings{
		UseProxy: input.UseProxy,
		Sites:    make([]SiteConfig, 0, len(builtinSpecs)),
	}
	for _, sp := range builtinSpecs {
		sc := SiteConfig{
			ID:            sp.ID,
			Name:          sp.Name,
			Category:      sp.Category,
			Description:   sp.Description,
			DefaultDomain: sp.DefaultDomain,
			Enabled:       false,
		}
		if prev, ok := byID[sp.ID]; ok {
			sc.Enabled = prev.Enabled
			sc.CustomDomain = normalizeDomain(prev.CustomDomain)
		}
		next.Sites = append(next.Sites, sc)
	}
	if s.db != nil {
		if err := s.db.SetConfig(ctx, configKeyIndexerSettings, next); err != nil {
			return next, err
		}
	}
	return next, nil
}

// TestSite tests connectivity and parsing for a single builtin public indexer.
func (s *Service) TestSite(ctx context.Context, siteID, customDomain string, useProxy bool) (string, error) {
	sp, ok := findSpec(siteID)
	if !ok {
		return "", fmt.Errorf("未找到内建索引站点：%s", siteID)
	}
	cfg := SiteConfig{
		ID:            sp.ID,
		Name:          sp.Name,
		DefaultDomain: sp.DefaultDomain,
		CustomDomain:  normalizeDomain(customDomain),
		Enabled:       true,
	}
	proxyURL := ""
	if useProxy {
		proxyURL = s.proxyURL(ctx)
	}
	testCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	items, err := s.searchOneSite(testCtx, sp, cfg, "1080p", proxyURL)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("「%s」连通正常，本次测试返回 %d 条公开种子", sp.Name, len(items)), nil
}

// SearchEnabled fans out a keyword query concurrently across all enabled public indexers.
func (s *Service) SearchEnabled(ctx context.Context, keyword string) ([]TorrentResult, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, errors.New("搜索关键词不能为空")
	}
	cfg, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	proxyURL := ""
	if cfg.UseProxy {
		proxyURL = s.proxyURL(ctx)
	}

	var active []struct {
		spec siteSpec
		cfg  SiteConfig
	}
	for _, st := range cfg.Sites {
		if !st.Enabled {
			continue
		}
		if sp, ok := findSpec(st.ID); ok {
			active = append(active, struct {
				spec siteSpec
				cfg  SiteConfig
			}{spec: sp, cfg: st})
		}
	}
	if len(active) == 0 {
		return []TorrentResult{}, nil
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		all     []TorrentResult
		seenEnc = make(map[string]struct{})
	)
	for _, target := range active {
		wg.Add(1)
		go func(sp siteSpec, sc SiteConfig) {
			defer wg.Done()
			siteCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			hits, serr := s.searchOneSite(siteCtx, sp, sc, keyword, proxyURL)
			if serr != nil {
				slog.Warn("builtin indexer search failed", "site", sp.ID, "keyword", keyword, "err", serr)
				return
			}
			mu.Lock()
			for _, h := range hits {
				enc := strings.TrimSpace(h.Enclosure)
				if enc == "" {
					continue
				}
				if _, dup := seenEnc[enc]; dup {
					continue
				}
				seenEnc[enc] = struct{}{}
				all = append(all, h)
			}
			mu.Unlock()
		}(target.spec, target.cfg)
	}
	wg.Wait()

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].SizeBytes > all[j].SizeBytes
	})
	return all, nil
}

func (s *Service) searchOneSite(ctx context.Context, sp siteSpec, sc SiteConfig, keyword, proxyURL string) ([]TorrentResult, error) {
	base := sp.DefaultDomain
	if sc.CustomDomain != "" {
		base = sc.CustomDomain
	}
	base = strings.TrimRight(base, "/")

	escaped := url.QueryEscape(keyword)
	if sp.Mode == "html_eztv" {
		escaped = url.PathEscape(strings.ReplaceAll(keyword, " ", "-"))
	} else if sp.ID == "comicat" {
		escaped = url.PathEscape(keyword)
	}
	targetURL := base + fmt.Sprintf(sp.SearchPath, escaped)

	if sp.Mode == "rss" {
		feed, err := rss.FetchXML(ctx, targetURL, proxyURL)
		if err != nil {
			return nil, err
		}
		out := make([]TorrentResult, 0, len(feed.Items))
		for _, it := range feed.Items {
			enc := strings.TrimSpace(it.Enclosure)
			if enc == "" {
				enc = strings.TrimSpace(it.Link)
			}
			if enc == "" || strings.TrimSpace(it.Title) == "" {
				continue
			}
			out = append(out, TorrentResult{
				SiteID:    sp.ID,
				SiteName:  sp.Name,
				Title:     strings.TrimSpace(it.Title),
				Enclosure: resolveRelativeURL(base, enc),
				PageURL:   resolveRelativeURL(base, it.Link),
				SizeBytes: it.SizeBytes,
				PubDate:   it.PubDate,
			})
		}
		return out, nil
	}

	body, err := fetchHTML(ctx, targetURL, proxyURL)
	if err != nil {
		return nil, err
	}
	return parseHTMLTableTorrents(sp, base, body), nil
}

func parseHTMLTableTorrents(sp siteSpec, base, htmlBody string) []TorrentResult {
	rows := reRow.FindAllStringSubmatch(htmlBody, -1)
	out := make([]TorrentResult, 0, 32)
	seen := make(map[string]struct{})

	for _, rm := range rows {
		rowHTML := rm[1]
		var enc string
		if m := reMagnet.FindStringSubmatch(rowHTML); len(m) == 2 {
			enc = html.UnescapeString(strings.TrimSpace(m[1]))
		} else if m := reTorrent.FindStringSubmatch(rowHTML); len(m) == 2 {
			enc = resolveRelativeURL(base, html.UnescapeString(strings.TrimSpace(m[1])))
		}
		if enc == "" {
			continue
		}
		if _, ok := seen[enc]; ok {
			continue
		}

		// Pick longest descriptive anchor text inside this table row as torrent title.
		title := ""
		pageURL := ""
		for _, am := range reAnchorText.FindAllStringSubmatch(rowHTML, -1) {
			href := html.UnescapeString(strings.TrimSpace(am[1]))
			if strings.HasPrefix(strings.ToLower(href), "magnet:") || strings.HasSuffix(strings.ToLower(href), ".torrent") {
				continue
			}
			txt := strings.TrimSpace(html.UnescapeString(reHTMLTags.ReplaceAllString(am[2], " ")))
			txt = strings.Join(strings.Fields(txt), " ")
			if len([]rune(txt)) > len([]rune(title)) {
				title = txt
				pageURL = resolveRelativeURL(base, href)
			}
		}
		if title == "" {
			continue
		}
		seen[enc] = struct{}{}
		sizeBytes := parseSizeFromText(rowHTML)
		out = append(out, TorrentResult{
			SiteID:    sp.ID,
			SiteName:  sp.Name,
			Title:     title,
			Enclosure: enc,
			PageURL:   pageURL,
			SizeBytes: sizeBytes,
		})
	}
	return out
}

func fetchHTML(ctx context.Context, rawURL, proxyURL string) (string, error) {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *Service) proxyURL(ctx context.Context) string {
	if s.recognizer == nil {
		return ""
	}
	_, p := s.recognizer.LoadTMDBAndProxy(ctx)
	return strings.TrimSpace(p)
}

func findSpec(id string) (siteSpec, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, sp := range builtinSpecs {
		if sp.ID == id {
			return sp, true
		}
	}
	return siteSpec{}, false
}

func normalizeDomain(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return strings.TrimRight(raw, "/")
}

func resolveRelativeURL(base, link string) string {
	link = strings.TrimSpace(link)
	if link == "" || strings.HasPrefix(strings.ToLower(link), "magnet:") || strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return link
	}
	b, err := url.Parse(base)
	if err != nil {
		return link
	}
	rel, err := url.Parse(link)
	if err != nil {
		return link
	}
	return b.ResolveReference(rel).String()
}

func parseSizeFromText(s string) int64 {
	m := reSize.FindStringSubmatch(s)
	if len(m) != 3 {
		return 0
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || val <= 0 {
		return 0
	}
	switch strings.ToUpper(m[2]) {
	case "TB", "TIB":
		return int64(val * 1024 * 1024 * 1024 * 1024)
	case "GB", "GIB":
		return int64(val * 1024 * 1024 * 1024)
	case "MB", "MIB":
		return int64(val * 1024 * 1024)
	case "KB", "KIB":
		return int64(val * 1024)
	default:
		return 0
	}
}
