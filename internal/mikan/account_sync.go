package mikan

import (
	"context"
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
	"time"
)

const (
	configKeyAccountSync    = "mikan.account_sync"
	defaultAccountSyncHours = 24
	maxAccountSyncPages     = 50
)

var reCoverYear = regexp.MustCompile(`/(\d{4})\d{2}/`)

// AccountSyncConfig persists user configuration and ignored baseline keys for Mikan account subscription sync.
type AccountSyncConfig struct {
	Enabled       bool     `json:"enabled"`
	Token         string   `json:"token"`
	AutoSync      bool     `json:"autoSync"`
	IntervalHours int      `json:"intervalHours"`
	Initialized   bool     `json:"initialized"`
	IgnoredKeys   []string `json:"ignoredKeys,omitempty"`
	LastSyncAt    string   `json:"lastSyncAt,omitempty"`
	LastSyncNote  string   `json:"lastSyncNote,omitempty"`
}

// AccountSyncItem represents one subscription entry returned by Mikan's /api/v1/subscriptions enriched with local status.
type AccountSyncItem struct {
	Key               string `json:"key"` // bangumiId:subgroupId
	BangumiID         string `json:"bangumiId"`
	SubgroupID        string `json:"subgroupId"`
	Title             string `json:"title"`
	SubgroupName      string `json:"subgroupName"`
	CoverURL          string `json:"coverUrl"`
	RSSURL            string `json:"rssUrl"`
	BangumiURL        string `json:"bangumiUrl"`
	Language          string `json:"language"`
	Year              string `json:"year"`
	InCurrentSeason   bool   `json:"inCurrentSeason"`
	Status            string `json:"status"` // pending | subscribed | completed | ignored
	LocalSubID        string `json:"localSubId,omitempty"`
}

// AccountSyncPreview returns remote subscriptions grouped/classified against local subscriptions, history, and ignored keys.
type AccountSyncPreview struct {
	Config             AccountSyncConfig `json:"config"`
	CurrentSeasonLabel string            `json:"currentSeasonLabel"`
	Total              int               `json:"total"`
	PendingCount       int               `json:"pendingCount"`
	CurrentSeasonCount int               `json:"currentSeasonCount"`
	SubscribedCount    int               `json:"subscribedCount"`
	CompletedCount     int               `json:"completedCount"`
	IgnoredCount       int               `json:"ignoredCount"`
	Items              []AccountSyncItem `json:"items"`
}

// AccountSyncRequest describes a sync execution mode triggered from the UI or scheduler.
type AccountSyncRequest struct {
	Mode string   `json:"mode"` // incremental | skip_all | import_current_season | import_selected
	Keys []string `json:"keys,omitempty"`
}

// AccountSyncResult summarizes a completed sync operation.
type AccountSyncResult struct {
	OK          bool              `json:"ok"`
	NeedsInit   bool              `json:"needsInit,omitempty"`
	Added       int               `json:"added"`
	Skipped     int               `json:"skipped"`
	Ignored     int               `json:"ignored"`
	Failed      int               `json:"failed"`
	AddedTitles []string          `json:"addedTitles,omitempty"`
	Message     string            `json:"message"`
	Config      AccountSyncConfig `json:"config"`
}

type remoteSubPage struct {
	Items   []remoteSubItem `json:"items"`
	Page    int             `json:"page"`
	Total   int             `json:"total"`
	HasMore bool            `json:"hasMore"`
}

type remoteSubItem struct {
	BangumiID         int    `json:"bangumiId"`
	BangumiTitle      string `json:"bangumiTitle"`
	BangumiCoverURL   string `json:"bangumiCoverUrl"`
	SubtitleGroupID   int    `json:"subtitleGroupId"`
	SubtitleGroupName string `json:"subtitleGroupName"`
	Language          string `json:"language"`
}

type remoteBangumiPage struct {
	Items []remoteBangumiItem `json:"items"`
}

type remoteBangumiItem struct {
	ID      int `json:"id"`
	Seasons []struct {
		Year   int    `json:"year"`
		Season string `json:"season"`
	} `json:"seasons"`
}

// ExtractMikanToken extracts a clean Mikan RSS token from either a full /RSS/MyBangumi?token=... URL or a raw token string.
func ExtractMikanToken(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.Contains(s, "?") || strings.HasPrefix(lower, "token=") || strings.Contains(lower, "&token=") {
		if u, err := url.Parse(s); err == nil && u.RawQuery != "" {
			for _, part := range strings.Split(u.RawQuery, "&") {
				kv := strings.SplitN(part, "=", 2)
				if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "token") {
					val := strings.TrimSpace(kv[1])
					if unesc, uerr := url.PathUnescape(val); uerr == nil {
						return strings.TrimSpace(unesc)
					}
					return val
				}
			}
		}
		for _, prefix := range []string{"?token=", "&token=", "token="} {
			if idx := strings.Index(lower, prefix); idx >= 0 {
				rest := s[idx+len(prefix):]
				if amp := strings.Index(rest, "&"); amp >= 0 {
					rest = rest[:amp]
				}
				if unesc, uerr := url.PathUnescape(strings.TrimSpace(rest)); uerr == nil {
					return strings.TrimSpace(unesc)
				}
				return strings.TrimSpace(rest)
			}
		}
	}
	if strings.Contains(s, "%") {
		if unesc, err := url.PathUnescape(s); err == nil {
			return strings.TrimSpace(unesc)
		}
	}
	return s
}

func makeRemoteSubKey(bangumiID, subgroupID string) string {
	return strings.TrimSpace(bangumiID) + ":" + strings.TrimSpace(subgroupID)
}

func parseCoverYear(coverURL string) string {
	if m := reCoverYear.FindStringSubmatch(coverURL); len(m) == 2 {
		return m[1]
	}
	return "其他"
}

func (s *Service) resolveMikanBaseURL(defaults DefaultSettings) string {
	if strings.TrimSpace(s.mikanAPIBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(s.mikanAPIBaseURL), "/")
	}
	if d := strings.TrimSpace(defaults.MikanDomain); d != "" {
		if !strings.Contains(d, "://") {
			d = "https://" + d
		}
		return strings.TrimRight(d, "/")
	}
	return "https://mikanani.me"
}

func (s *Service) mikanHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

func (s *Service) fetchMikanJSON(ctx context.Context, rawURL, proxyURL string, out any) error {
	client := s.mikanHTTPClient(proxyURL, 20*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Nastool-Remake/1.1")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest {
		return fmt.Errorf("蜜柑接口返回 HTTP %d，请检查个人订阅 Token 是否有效", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("请求蜜柑接口失败：HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("解析蜜柑接口响应失败：%w", err)
	}
	return nil
}

// GetAccountSyncConfig returns the persisted Mikan account sync configuration.
func (s *Service) GetAccountSyncConfig(ctx context.Context) (AccountSyncConfig, error) {
	cfg := AccountSyncConfig{
		Enabled:       false,
		Token:         "",
		AutoSync:      false,
		IntervalHours: defaultAccountSyncHours,
		Initialized:   false,
		IgnoredKeys:   []string{},
	}
	if s.db == nil {
		return cfg, nil
	}
	_, err := s.db.GetConfig(ctx, configKeyAccountSync, &cfg)
	if err != nil {
		return cfg, err
	}
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = defaultAccountSyncHours
	}
	if cfg.IgnoredKeys == nil {
		cfg.IgnoredKeys = []string{}
	}
	cfg.Token = ExtractMikanToken(cfg.Token)
	return cfg, nil
}

// SaveAccountSyncConfig updates user-editable account sync configuration while preserving baseline state unless the token changed.
func (s *Service) SaveAccountSyncConfig(ctx context.Context, input AccountSyncConfig) (AccountSyncConfig, error) {
	cur, err := s.GetAccountSyncConfig(ctx)
	if err != nil {
		return AccountSyncConfig{}, err
	}
	cleanToken := ExtractMikanToken(input.Token)
	next := cur
	next.Enabled = input.Enabled
	next.Token = cleanToken
	next.AutoSync = input.AutoSync
	if input.IntervalHours > 0 {
		next.IntervalHours = input.IntervalHours
	} else if next.IntervalHours <= 0 {
		next.IntervalHours = defaultAccountSyncHours
	}
	if next.IntervalHours > 168 {
		next.IntervalHours = 168
	}

	// Changing to a different non-empty account token starts a fresh initialization flow.
	if cleanToken != cur.Token {
		next.Initialized = false
		next.IgnoredKeys = []string{}
		next.LastSyncAt = ""
		next.LastSyncNote = ""
	}
	if cleanToken == "" {
		next.Enabled = false
	}
	if next.IgnoredKeys == nil {
		next.IgnoredKeys = []string{}
	}
	if err := s.db.SetConfig(ctx, configKeyAccountSync, next); err != nil {
		return AccountSyncConfig{}, err
	}
	return next, nil
}

func (s *Service) saveAccountSyncConfigDirect(ctx context.Context, cfg AccountSyncConfig) error {
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = defaultAccountSyncHours
	}
	if cfg.IgnoredKeys == nil {
		cfg.IgnoredKeys = []string{}
	}
	return s.db.SetConfig(ctx, configKeyAccountSync, cfg)
}

func (s *Service) fetchRemoteSubscriptions(ctx context.Context, baseURL, token, proxyURL string) ([]remoteSubItem, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("请先填写 Mikan 个人订阅链接或 Token")
	}
	var all []remoteSubItem
	for page := 1; page <= maxAccountSyncPages; page++ {
		reqURL := fmt.Sprintf("%s/api/v1/subscriptions?token=%s&page=%d&pageSize=100", baseURL, url.QueryEscape(token), page)
		var resp remoteSubPage
		if err := s.fetchMikanJSON(ctx, reqURL, proxyURL, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Items...)
		if !resp.HasMore || len(resp.Items) == 0 {
			break
		}
	}
	return all, nil
}

func (s *Service) fetchCurrentSeasonBangumiIDs(ctx context.Context, baseURL, proxyURL string) (map[string]bool, string) {
	reqURL := baseURL + "/api/v1/bangumi"
	var resp remoteBangumiPage
	if err := s.fetchMikanJSON(ctx, reqURL, proxyURL, &resp); err != nil {
		slog.Warn("mikan fetch current season bangumi failed", "err", err)
		return map[string]bool{}, ""
	}
	ids := make(map[string]bool, len(resp.Items))
	seasonLabel := ""
	for _, it := range resp.Items {
		if it.ID > 0 {
			ids[strconv.Itoa(it.ID)] = true
		}
		if seasonLabel == "" && len(it.Seasons) > 0 && it.Seasons[0].Year > 0 && it.Seasons[0].Season != "" {
			seasonLabel = fmt.Sprintf("%d %s", it.Seasons[0].Year, it.Seasons[0].Season)
		}
	}
	return ids, seasonLabel
}

func (s *Service) buildAccountSyncSnapshot(ctx context.Context, cfg AccountSyncConfig, defaults DefaultSettings) (*AccountSyncPreview, map[string]bool, error) {
	baseURL := s.resolveMikanBaseURL(defaults)
	proxyURL := s.effectiveProxy(ctx, defaults)

	remoteSubs, err := s.fetchRemoteSubscriptions(ctx, baseURL, cfg.Token, proxyURL)
	if err != nil {
		return nil, nil, err
	}
	seasonIDs, seasonLabel := s.fetchCurrentSeasonBangumiIDs(ctx, baseURL, proxyURL)

	activeSubs, _ := s.ListSubscriptions(ctx)
	activeMap := make(map[string]string, len(activeSubs))
	for _, sub := range activeSubs {
		if sub.BangumiID != "" {
			activeMap[makeRemoteSubKey(sub.BangumiID, sub.SubgroupID)] = sub.ID
		}
	}

	histItems, _ := s.ListHistory(ctx, 1000)
	histSet := make(map[string]bool, len(histItems))
	for _, h := range histItems {
		if h.BangumiID != "" {
			histSet[makeRemoteSubKey(h.BangumiID, h.SubgroupID)] = true
		}
	}

	remoteKeySet := make(map[string]bool, len(remoteSubs))
	for _, r := range remoteSubs {
		bgID := strconv.Itoa(r.BangumiID)
		sgID := ""
		if r.SubtitleGroupID > 0 {
			sgID = strconv.Itoa(r.SubtitleGroupID)
		}
		remoteKeySet[makeRemoteSubKey(bgID, sgID)] = true
	}

	// Auto-prune ignored keys that are no longer subscribed on Mikan web so re-subscribing them later is detected as new.
	prunedIgnored := make([]string, 0, len(cfg.IgnoredKeys))
	ignoredSet := make(map[string]bool, len(cfg.IgnoredKeys))
	for _, k := range cfg.IgnoredKeys {
		if remoteKeySet[k] && !ignoredSet[k] {
			ignoredSet[k] = true
			prunedIgnored = append(prunedIgnored, k)
		}
	}
	if len(prunedIgnored) != len(cfg.IgnoredKeys) {
		cfg.IgnoredKeys = prunedIgnored
		_ = s.saveAccountSyncConfigDirect(ctx, cfg)
	}

	items := make([]AccountSyncItem, 0, len(remoteSubs))
	seen := make(map[string]bool, len(remoteSubs))
	preview := &AccountSyncPreview{
		Config:             cfg,
		CurrentSeasonLabel: seasonLabel,
	}

	for _, r := range remoteSubs {
		bgID := strconv.Itoa(r.BangumiID)
		sgID := ""
		if r.SubtitleGroupID > 0 {
			sgID = strconv.Itoa(r.SubtitleGroupID)
		}
		key := makeRemoteSubKey(bgID, sgID)
		if seen[key] {
			continue
		}
		seen[key] = true

		rssURL := fmt.Sprintf("%s/RSS/Bangumi?bangumiId=%s", baseURL, bgID)
		if sgID != "" {
			rssURL += "&subgroupid=" + sgID
		}
		coverURL := strings.TrimSpace(r.BangumiCoverURL)
		if coverURL != "" && strings.HasPrefix(coverURL, "/") {
			coverURL = baseURL + coverURL
		}

		status := "pending"
		localID := ""
		if id, ok := activeMap[key]; ok {
			status = "subscribed"
			localID = id
			preview.SubscribedCount++
		} else if histSet[key] {
			status = "completed"
			preview.CompletedCount++
		} else if ignoredSet[key] {
			status = "ignored"
			preview.IgnoredCount++
		} else {
			preview.PendingCount++
		}

		inSeason := seasonIDs[bgID]
		if inSeason {
			preview.CurrentSeasonCount++
		}

		items = append(items, AccountSyncItem{
			Key:             key,
			BangumiID:       bgID,
			SubgroupID:      sgID,
			Title:           strings.TrimSpace(r.BangumiTitle),
			SubgroupName:    strings.TrimSpace(r.SubtitleGroupName),
			CoverURL:        coverURL,
			RSSURL:          rssURL,
			BangumiURL:      fmt.Sprintf("%s/Home/Bangumi/%s", baseURL, bgID),
			Language:        strings.TrimSpace(r.Language),
			Year:            parseCoverYear(r.BangumiCoverURL),
			InCurrentSeason: inSeason,
			Status:          status,
			LocalSubID:      localID,
		})
	}

	// Sort: current season first, then newer year desc, then title asc.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].InCurrentSeason != items[j].InCurrentSeason {
			return items[i].InCurrentSeason
		}
		if items[i].Year != items[j].Year {
			if items[i].Year == "其他" {
				return false
			}
			if items[j].Year == "其他" {
				return true
			}
			return items[i].Year > items[j].Year
		}
		if items[i].Title != items[j].Title {
			return items[i].Title < items[j].Title
		}
		return items[i].SubgroupName < items[j].SubgroupName
	})

	preview.Total = len(items)
	preview.Items = items
	return preview, remoteKeySet, nil
}

// PreviewAccountSubscriptions fetches Mikan account subscriptions and annotates local status, season, and year.
func (s *Service) PreviewAccountSubscriptions(ctx context.Context) (*AccountSyncPreview, error) {
	cfg, err := s.GetAccountSyncConfig(ctx)
	if err != nil {
		return nil, err
	}
	defaults, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return nil, err
	}
	preview, _, err := s.buildAccountSyncSnapshot(ctx, cfg, defaults)
	return preview, err
}

// SetAccountSyncIgnored toggles manual ignore status for one or more remote subscription keys.
func (s *Service) SetAccountSyncIgnored(ctx context.Context, keys []string, ignored bool) (AccountSyncConfig, error) {
	cfg, err := s.GetAccountSyncConfig(ctx)
	if err != nil {
		return AccountSyncConfig{}, err
	}
	set := make(map[string]bool, len(cfg.IgnoredKeys)+len(keys))
	for _, k := range cfg.IgnoredKeys {
		set[k] = true
	}
	for _, raw := range keys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if ignored {
			set[k] = true
		} else {
			delete(set, k)
		}
	}
	nextList := make([]string, 0, len(set))
	for k := range set {
		nextList = append(nextList, k)
	}
	sort.Strings(nextList)
	cfg.IgnoredKeys = nextList
	if err := s.saveAccountSyncConfigDirect(ctx, cfg); err != nil {
		return AccountSyncConfig{}, err
	}
	return cfg, nil
}

// SyncAccountSubscriptions runs incremental sync, first-time initialization, or manual selected import.
func (s *Service) SyncAccountSubscriptions(ctx context.Context, req AccountSyncRequest) (*AccountSyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg, err := s.GetAccountSyncConfig(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("请先在「Mikan 添加 → 蜜柑账号同步」中填写个人订阅链接或 Token")
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "incremental"
	}

	if mode == "incremental" && !cfg.Enabled {
		return nil, errors.New("尚未开启蜜柑账号同步，请先在「Mikan 添加」中启用")
	}
	if mode == "incremental" && !cfg.Initialized {
		return &AccountSyncResult{
			OK:        false,
			NeedsInit: true,
			Message:   "首次同步请先在「Mikan 添加 → 蜜柑账号同步」中选择导入方式",
			Config:    cfg,
		}, nil
	}

	defaults, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return nil, err
	}
	preview, _, err := s.buildAccountSyncSnapshot(ctx, cfg, defaults)
	if err != nil {
		return nil, err
	}
	cfg = preview.Config

	ignoredSet := make(map[string]bool, len(cfg.IgnoredKeys))
	for _, k := range cfg.IgnoredKeys {
		ignoredSet[k] = true
	}

	selectedSet := make(map[string]bool, len(req.Keys))
	for _, k := range req.Keys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			selectedSet[trimmed] = true
		}
	}

	var toImport []AccountSyncItem
	res := &AccountSyncResult{OK: true}

	switch mode {
	case "skip_all":
		for _, it := range preview.Items {
			if it.Status == "pending" {
				ignoredSet[it.Key] = true
				res.Ignored++
			}
		}
		cfg.Initialized = true
	case "import_current_season":
		for _, it := range preview.Items {
			if it.Status != "pending" {
				continue
			}
			if it.InCurrentSeason {
				toImport = append(toImport, it)
			} else {
				ignoredSet[it.Key] = true
				res.Ignored++
			}
		}
		cfg.Initialized = true
	case "import_selected":
		for _, it := range preview.Items {
			if !selectedSet[it.Key] {
				continue
			}
			if it.Status == "subscribed" {
				res.Skipped++
				continue
			}
			toImport = append(toImport, it)
		}
	case "incremental":
		for _, it := range preview.Items {
			if it.Status == "pending" {
				toImport = append(toImport, it)
			}
		}
	default:
		return nil, fmt.Errorf("不支持的同步模式：%s", req.Mode)
	}

	for _, it := range toImport {
		if ctx.Err() != nil {
			break
		}
		sub, dup, cerr := s.CreateOrPush(ctx, Subscription{
			RSSURL:       it.RSSURL,
			BangumiID:    it.BangumiID,
			SubgroupID:   it.SubgroupID,
			Name:         it.Title,
			SubgroupName: it.SubgroupName,
			PosterURL:    it.CoverURL,
			BangumiURL:   it.BangumiURL,
		})
		if cerr != nil {
			res.Failed++
			slog.Warn("mikan account sync create subscription failed", "title", it.Title, "err", cerr)
			continue
		}
		// Record into ignored baseline so deleting/archiving in NASTool won't re-add it unless re-subscribed on Mikan.
		ignoredSet[it.Key] = true
		if dup {
			res.Skipped++
		} else {
			res.Added++
			res.AddedTitles = append(res.AddedTitles, sub.Name)
		}
	}

	nextIgnored := make([]string, 0, len(ignoredSet))
	for k := range ignoredSet {
		nextIgnored = append(nextIgnored, k)
	}
	sort.Strings(nextIgnored)
	cfg.IgnoredKeys = nextIgnored
	cfg.LastSyncAt = time.Now().Format(time.RFC3339)

	switch mode {
	case "skip_all":
		res.Message = fmt.Sprintf("已忽略当前 %d 条历史订阅，今后在蜜柑新订阅的番剧将自动同步", res.Ignored)
	case "import_current_season":
		res.Message = fmt.Sprintf("已导入 %d 部本季新番，忽略 %d 条历史旧番", res.Added, res.Ignored)
	case "import_selected":
		if res.Added > 0 {
			res.Message = fmt.Sprintf("已手动添加 %d 部订阅", res.Added)
		} else {
			res.Message = "所选番剧已在订阅中"
		}
	default:
		if res.Added > 0 {
			res.Message = fmt.Sprintf("已同步新增 %d 部蜜柑订阅", res.Added)
		} else {
			res.Message = "检查完成，暂无新增蜜柑订阅"
		}
	}
	cfg.LastSyncNote = res.Message
	if err := s.saveAccountSyncConfigDirect(ctx, cfg); err != nil {
		return nil, err
	}
	res.Config = cfg
	return res, nil
}

// RunDueAccountSync runs scheduled incremental Mikan account sync when enabled and due.
func (s *Service) RunDueAccountSync(ctx context.Context) {
	cfg, err := s.GetAccountSyncConfig(ctx)
	if err != nil || !cfg.Enabled || !cfg.AutoSync || !cfg.Initialized || cfg.Token == "" {
		return
	}
	interval := time.Duration(maxInt(cfg.IntervalHours, 1)) * time.Hour
	if cfg.LastSyncAt != "" {
		if t, perr := time.Parse(time.RFC3339, cfg.LastSyncAt); perr == nil {
			if time.Since(t) < interval {
				return
			}
		}
	}
	res, serr := s.SyncAccountSubscriptions(ctx, AccountSyncRequest{Mode: "incremental"})
	if serr != nil {
		slog.Warn("mikan scheduled account sync failed", "err", serr)
		return
	}
	slog.Info("mikan scheduled account sync completed", "added", res.Added, "message", res.Message)
}
