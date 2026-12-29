package subscribe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/indexer"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/rss"
)

const (
	configKeyDefaults = "subscribe.defaults"
	previewCacheTTL   = 10 * time.Minute
)

type cachedIndexerPreview struct {
	hits      []indexer.TorrentResult
	fetchedAt time.Time
}

// GetDefaultSettings loads global Movie/TV subscription defaults.
func (s *Service) GetDefaultSettings(ctx context.Context) (DefaultSettings, error) {
	cfg := DefaultSettings{
		DefaultEnableDownload: true,
		GlobalIntervalEnable:  false,
		IntervalMinutes:       defaultIntervalMins,
		AutoComplete:          true,
		DefaultQuickIncludes:  []string{},
		RecentSubgroups:       []string{},
	}
	if s.db == nil {
		return cfg, nil
	}
	ok, err := s.db.GetConfig(ctx, configKeyDefaults, &cfg)
	if err != nil {
		return cfg, err
	}
	if !ok {
		return cfg, nil
	}
	if cfg.IntervalMinutes < 10 {
		cfg.IntervalMinutes = defaultIntervalMins
	}
	if cfg.DefaultQuickIncludes == nil {
		cfg.DefaultQuickIncludes = []string{}
	}
	if cfg.RecentSubgroups == nil {
		cfg.RecentSubgroups = []string{}
	}
	return cfg, nil
}

// SaveDefaultSettings persists global Movie/TV subscription defaults.
func (s *Service) SaveDefaultSettings(ctx context.Context, next DefaultSettings) (DefaultSettings, error) {
	if next.IntervalMinutes < 10 {
		next.IntervalMinutes = defaultIntervalMins
	}
	if next.IntervalMinutes > 1440 {
		next.IntervalMinutes = 1440
	}
	next.DefaultDownloaderID = strings.TrimSpace(next.DefaultDownloaderID)
	next.DefaultSavePath = strings.TrimSpace(next.DefaultSavePath)
	next.DefaultSubgroup = strings.TrimSpace(next.DefaultSubgroup)
	next.DefaultIncludeRule = strings.TrimSpace(next.DefaultIncludeRule)
	next.DefaultExcludeRule = strings.TrimSpace(next.DefaultExcludeRule)
	if next.DefaultQuickIncludes == nil {
		next.DefaultQuickIncludes = []string{}
	}
	if next.RecentSubgroups == nil {
		// Preserve existing history when caller didn't pass recentSubgroups explicitly.
		if cur, err := s.GetDefaultSettings(ctx); err == nil {
			next.RecentSubgroups = cur.RecentSubgroups
		} else {
			next.RecentSubgroups = []string{}
		}
	}
	next.RecentSubgroups = normalizeRecentSubgroups(next.RecentSubgroups)
	if next.DefaultSubgroup != "" {
		next.RecentSubgroups = mergeRecentSubgroups(next.RecentSubgroups, next.DefaultSubgroup)
	}
	if err := s.db.SetConfig(ctx, configKeyDefaults, next); err != nil {
		return DefaultSettings{}, err
	}
	return next, nil
}

const maxRecentSubgroups = 10

func splitSubgroupTokens(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '|' || r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func normalizeRecentSubgroups(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		t := strings.TrimSpace(it)
		if t == "" {
			continue
		}
		lk := strings.ToLower(t)
		if seen[lk] {
			continue
		}
		seen[lk] = true
		out = append(out, t)
		if len(out) >= maxRecentSubgroups {
			break
		}
	}
	return out
}

func mergeRecentSubgroups(existing []string, raw string) []string {
	tokens := splitSubgroupTokens(raw)
	if len(tokens) == 0 {
		return normalizeRecentSubgroups(existing)
	}
	combined := make([]string, 0, len(tokens)+len(existing))
	combined = append(combined, tokens...)
	combined = append(combined, existing...)
	return normalizeRecentSubgroups(combined)
}

func (s *Service) rememberSubgroupHistory(ctx context.Context, raw string) {
	if s.db == nil || strings.TrimSpace(raw) == "" {
		return
	}
	cfg, err := s.GetDefaultSettings(ctx)
	if err != nil {
		return
	}
	next := mergeRecentSubgroups(cfg.RecentSubgroups, raw)
	if len(next) == len(cfg.RecentSubgroups) {
		same := true
		for i := range next {
			if next[i] != cfg.RecentSubgroups[i] {
				same = false
				break
			}
		}
		if same {
			return
		}
	}
	cfg.RecentSubgroups = next
	_ = s.db.SetConfig(ctx, configKeyDefaults, cfg)
}

// MatchSubgroup checks whether title matches an optional subgroup/fansub filter.
// Supports multiple group names separated by `|`, `,`, `、`, or `;` (case-insensitive).
func MatchSubgroup(title, subgroup string) bool {
	sg := strings.TrimSpace(subgroup)
	if sg == "" {
		return true
	}
	lowerTitle := strings.ToLower(title)
	parts := strings.FieldsFunc(sg, func(r rune) bool {
		return r == '|' || r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	matchedAny := false
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		matchedAny = true
		if strings.Contains(lowerTitle, strings.ToLower(p)) {
			return true
		}
	}
	if !matchedAny {
		return true
	}
	if re, err := regexp.Compile("(?i)" + sg); err == nil && re.MatchString(title) {
		return true
	}
	return false
}

// MatchQuickAndRules evaluates subgroup filter + quick filter presets + custom include/exclude regex + size bounds.
func MatchQuickAndRules(title string, sizeBytes int64, subgroup string, quickIncludes []string, includeRule, excludeRule string, minMB, maxMB int64) (bool, string) {
	if !MatchSubgroup(title, subgroup) {
		return false, "未命中字幕组：" + strings.TrimSpace(subgroup)
	}
	if len(quickIncludes) > 0 {
		presetMap := make(map[string]QuickPreset, len(DefaultMediaQuickPresets))
		for _, p := range DefaultMediaQuickPresets {
			presetMap[p.Key] = p
		}
		for _, key := range quickIncludes {
			p, ok := presetMap[key]
			if !ok {
				continue
			}
			re, err := regexp.Compile("(?i)" + p.Pattern)
			if err != nil {
				continue
			}
			if !re.MatchString(title) {
				return false, "未命中快捷过滤：" + p.Label
			}
		}
	}
	return rss.MatchRule(title, sizeBytes, includeRule, excludeRule, minMB, maxMB)
}

func (s *Service) fetchIndexerHitsForSub(ctx context.Context, sub MediaSubscription) ([]indexer.TorrentResult, error) {
	if s.indexer == nil {
		return nil, errors.New("内建索引器未初始化")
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
		return []indexer.TorrentResult{}, nil
	}

	var hits []indexer.TorrentResult
	seenEnc := make(map[string]struct{})
	var lastErr error
	for _, q := range queries {
		res, err := s.indexer.SearchEnabled(ctx, q)
		if err != nil {
			lastErr = err
			continue
		}
		for _, h := range res {
			if _, ok := seenEnc[h.Enclosure]; ok {
				continue
			}
			seenEnc[h.Enclosure] = struct{}{}
			hits = append(hits, h)
		}
		if len(hits) >= 40 {
			break
		}
	}
	if len(hits) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return hits, nil
}

// PreviewIndexerResources searches enabled builtin indexers on demand (with 10-minute cooldown cache)
// and evaluates live filter rules against each item.
func (s *Service) PreviewIndexerResources(
	ctx context.Context,
	id int64,
	force bool,
	overrideSubgroup *string,
	overrideQuick []string,
	overrideInclude, overrideExclude *string,
	overrideMinMB, overrideMaxMB *int64,
) (IndexerPreviewResponse, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return IndexerPreviewResponse{}, err
	}
	if s.indexer == nil {
		return IndexerPreviewResponse{Items: []IndexerPreviewItem{}, Warning: "内建索引器服务未启用"}, nil
	}

	sg := sub.Subgroup
	if overrideSubgroup != nil {
		sg = strings.TrimSpace(*overrideSubgroup)
	}
	quick := sub.QuickIncludes
	if overrideQuick != nil {
		quick = overrideQuick
	}
	inc := sub.IncludeRule
	if overrideInclude != nil {
		inc = strings.TrimSpace(*overrideInclude)
	}
	exc := sub.ExcludeRule
	if overrideExclude != nil {
		exc = strings.TrimSpace(*overrideExclude)
	}
	minMB := sub.MinSizeMB
	if overrideMinMB != nil {
		minMB = *overrideMinMB
	}
	maxMB := sub.MaxSizeMB
	if overrideMaxMB != nil {
		maxMB = *overrideMaxMB
	}

	var rawHits []indexer.TorrentResult
	fromCache := false
	var cachedAt time.Time

	if !force {
		s.previewMu.Lock()
		if c, ok := s.previewCache[sub.ID]; ok && time.Since(c.fetchedAt) < previewCacheTTL {
			rawHits = append([]indexer.TorrentResult(nil), c.hits...)
			fromCache = true
			cachedAt = c.fetchedAt
		}
		s.previewMu.Unlock()
	}

	warning := ""
	if !fromCache {
		fetched, ferr := s.fetchIndexerHitsForSub(ctx, sub)
		if ferr != nil {
			warning = fmt.Sprintf("索引器查询提示：%v", ferr)
		}
		rawHits = fetched
		cachedAt = time.Now()
		s.previewMu.Lock()
		if s.previewCache == nil {
			s.previewCache = make(map[int64]cachedIndexerPreview)
		}
		s.previewCache[sub.ID] = cachedIndexerPreview{
			hits:      append([]indexer.TorrentResult(nil), rawHits...),
			fetchedAt: cachedAt,
		}
		s.previewMu.Unlock()
	}

	dlEncSet := make(map[string]bool, len(sub.DownloadedEnclosures))
	for _, e := range sub.DownloadedEnclosures {
		dlEncSet[e] = true
	}
	dlEpSet := make(map[int]bool, len(sub.DownloadedEpisodes))
	for _, ep := range sub.DownloadedEpisodes {
		dlEpSet[ep] = true
	}
	lackSet := make(map[int]bool, len(sub.LackEpisodes))
	for _, ep := range sub.LackEpisodes {
		lackSet[ep] = true
	}
	targetSeason := maxInt(sub.Season, 1)

	out := make([]IndexerPreviewItem, 0, len(rawHits))
	for _, hit := range rawHits {
		item := IndexerPreviewItem{
			Title:     hit.Title,
			Enclosure: hit.Enclosure,
			Link:      hit.PageURL,
			SiteName:  hit.SiteName,
			SizeBytes: hit.SizeBytes,
			PubDate:   hit.PubDate,
		}

		parsedTitle := hit.Title
		if s.recognizer != nil {
			parsed := recognizer.ParseFilename(hit.Title, nil)
			parsedTitle = parsed.Title
			item.Season = parsed.SeasonNumber()
			item.Episodes = append([]int(nil), parsed.Episodes...)
			if len(parsed.Episodes) == 1 {
				item.EpisodeLabel = fmt.Sprintf("S%02dE%02d", maxInt(item.Season, targetSeason), parsed.Episodes[0])
			} else if len(parsed.Episodes) > 1 {
				item.EpisodeLabel = fmt.Sprintf("S%02dE%02d-E%02d", maxInt(item.Season, targetSeason), parsed.Episodes[0], parsed.Episodes[len(parsed.Episodes)-1])
			} else if sub.MediaType == "tv" && item.Season > 0 {
				item.EpisodeLabel = fmt.Sprintf("S%02d", item.Season)
			}
		}

		if sub.MediaType == "movie" {
			item.MatchedShow = matchesSubName(hit.Title, parsedTitle, &sub)
		} else {
			pSeason := item.Season
			if pSeason == 0 {
				pSeason = targetSeason
			}
			item.MatchedShow = pSeason == targetSeason && matchesSubName(hit.Title, parsedTitle, &sub)
		}

		ruleOK, ruleReason := MatchQuickAndRules(hit.Title, hit.SizeBytes, sg, quick, inc, exc, minMB, maxMB)
		item.FilterMatch = ruleOK
		item.FilterReason = ruleReason

		isDownloaded := dlEncSet[hit.Enclosure] || s.isEnclosureProcessed(ctx, hit.Enclosure)
		if !isDownloaded && sub.MediaType == "tv" && len(item.Episodes) == 1 && dlEpSet[item.Episodes[0]] {
			isDownloaded = true
		}
		item.Downloaded = isDownloaded

		startEp := maxInt(sub.StartEpisode, 1)
		allBelowStart := false
		if sub.MediaType == "tv" && startEp > 1 && len(item.Episodes) > 0 {
			allBelowStart = true
			for _, ep := range item.Episodes {
				if ep >= startEp {
					allBelowStart = false
					break
				}
			}
		}

		switch {
		case isDownloaded:
			item.Status = "downloaded"
		case !ruleOK:
			item.Status = "filtered"
		case !item.MatchedShow:
			item.Status = "skipped"
			if item.FilterReason == "" {
				item.FilterReason = "片名或季号不匹配当前订阅"
			}
		case allBelowStart:
			item.Status = "skipped"
			item.FilterReason = fmt.Sprintf("低于起始集数（从第 %d 集起）", startEp)
		case sub.MediaType == "tv" && len(item.Episodes) > 0 && !sub.OverEdition:
			needsAny := false
			for _, ep := range item.Episodes {
				if ep >= startEp && (lackSet[ep] || len(sub.LackEpisodes) == 0 || sub.TotalEpisodes == 0) {
					needsAny = true
					break
				}
			}
			if needsAny {
				item.Status = "will_download"
			} else {
				item.Status = "skipped"
				item.FilterReason = "该集已在库或已推送"
			}
		default:
			item.Status = "will_download"
		}

		out = append(out, item)
	}

	if len(out) == 0 && warning == "" {
		warning = "当前启用的内建索引器暂未搜到相关种子（可在「系统设置 -> 内建索引器」检查启用的站点）"
	}

	return IndexerPreviewResponse{
		Items:     out,
		Warning:   warning,
		FromCache: fromCache,
		CachedAt:  cachedAt.Format(time.RFC3339),
	}, nil
}

// DownloadIndexerItem manually pushes one previewed torrent item to qBittorrent and updates subscription state.
func (s *Service) DownloadIndexerItem(ctx context.Context, id int64, enclosure, title, siteName string, sizeBytes int64) (MediaSubscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MediaSubscription{}, err
	}
	enclosure = strings.TrimSpace(enclosure)
	if enclosure == "" {
		return MediaSubscription{}, errors.New("缺少种子下载链接")
	}
	if s.downloader == nil {
		return MediaSubscription{}, errors.New("下载服务未初始化")
	}

	defaults, _ := s.GetDefaultSettings(ctx)
	dlID := firstNonEmpty(sub.DownloaderID, defaults.DefaultDownloaderID)
	savePath := firstNonEmpty(sub.SavePath, defaults.DefaultSavePath)
	proxyURL := ""
	if s.recognizer != nil {
		_, proxyURL = s.recognizer.LoadTMDBAndProxy(ctx)
	}
	var hint *downloader.DownloadHintInput
	if sub.TMDBID > 0 {
		hint = &downloader.DownloadHintInput{
			Title:      title,
			Enclosure:  enclosure,
			SourceType: "subscribe",
			SourceID:   strconv.FormatInt(sub.ID, 10),
			MediaType:  sub.MediaType,
			TMDBID:     sub.TMDBID,
			Season:     sub.Season,
			ProxyURL:   proxyURL,
		}
	}

	if err := s.downloader.AddWithDefaults(ctx, downloader.AddTorrentRequest{
		DownloaderID: dlID,
		URLs:         enclosure,
		SavePath:     savePath,
		Category:     sub.Category,
		Tags:         sub.Tags,
		Hint:         hint,
	}); err != nil {
		return MediaSubscription{}, err
	}

	epNum := 0
	if sub.MediaType == "tv" && s.recognizer != nil {
		parsed := recognizer.ParseFilename(title, nil)
		for _, ep := range parsed.Episodes {
			if ep > 0 {
				if epNum == 0 {
					epNum = ep
				}
				if !containsInt(sub.DownloadedEpisodes, ep) {
					sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, ep)
				}
				sub.LackEpisodes = removeInt(sub.LackEpisodes, ep)
			}
		}
		sort.Ints(sub.DownloadedEpisodes)
	}

	if !containsString(sub.DownloadedEnclosures, enclosure) {
		sub.DownloadedEnclosures = append(sub.DownloadedEnclosures, enclosure)
		if len(sub.DownloadedEnclosures) > 500 {
			sub.DownloadedEnclosures = sub.DownloadedEnclosures[len(sub.DownloadedEnclosures)-500:]
		}
	}
	sub.UpdatedAt = time.Now().Format(time.RFC3339)
	taskLabel := "手动搜索下载"
	if strings.TrimSpace(siteName) != "" {
		taskLabel = "手动下载:" + strings.TrimSpace(siteName)
	}
	s.recordRSSHistory(ctx, RSSTask{ID: 0, Name: taskLabel}, title, enclosure, sub.MediaType, sub.TMDBID, sub.Season, epNum, sizeBytes)
	if !s.tryAutoArchiveIfCompleted(ctx, &sub) {
		if err := s.saveMediaSub(ctx, sub); err != nil {
			return MediaSubscription{}, err
		}
	}
	return sub, nil
}

// MarkEpisodeState manually marks or unmarks episode download status for a TV subscription.
func (s *Service) MarkEpisodeState(ctx context.Context, id int64, action string, episode int) (MediaSubscription, error) {
	sub, err := s.GetSubscription(ctx, id)
	if err != nil {
		return MediaSubscription{}, err
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "mark_downloaded":
		if episode > 0 {
			if !containsInt(sub.DownloadedEpisodes, episode) {
				sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, episode)
				sort.Ints(sub.DownloadedEpisodes)
			}
			sub.LackEpisodes = removeInt(sub.LackEpisodes, episode)
		}
	case "unmark_downloaded":
		if episode > 0 {
			sub.DownloadedEpisodes = removeInt(sub.DownloadedEpisodes, episode)
			if !containsInt(sub.LackEpisodes, episode) {
				sub.LackEpisodes = append(sub.LackEpisodes, episode)
				sort.Ints(sub.LackEpisodes)
			}
		}
	case "mark_all_downloaded":
		total := sub.TotalEpisodes
		if total <= 0 {
			for _, ep := range sub.LackEpisodes {
				if ep > total {
					total = ep
				}
			}
		}
		for ep := 1; ep <= total; ep++ {
			if !containsInt(sub.DownloadedEpisodes, ep) {
				sub.DownloadedEpisodes = append(sub.DownloadedEpisodes, ep)
			}
		}
		sort.Ints(sub.DownloadedEpisodes)
		sub.LackEpisodes = []int{}
	case "clear_downloaded":
		sub.DownloadedEpisodes = []int{}
		sub.DownloadedEnclosures = []string{}
		sub.LackEpisodes = []int{}
		for ep := 1; ep <= sub.TotalEpisodes; ep++ {
			sub.LackEpisodes = append(sub.LackEpisodes, ep)
		}
	default:
		return MediaSubscription{}, fmt.Errorf("不支持的标记动作：%s", action)
	}
	sub.UpdatedAt = time.Now().Format(time.RFC3339)
	if !s.tryAutoArchiveIfCompleted(ctx, &sub) {
		if err := s.saveMediaSub(ctx, sub); err != nil {
			return MediaSubscription{}, err
		}
	}
	return sub, nil
}

// BatchAction runs bulk operations across selected media subscription IDs.
func (s *Service) BatchAction(ctx context.Context, ids []int64, action string) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("请先选择至少一个订阅")
	}
	affected := 0
	for _, id := range ids {
		sub, err := s.GetSubscription(ctx, id)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(action)) {
		case "enable":
			sub.Enabled = true
			if sub.State != "completed" {
				sub.State = "active"
			}
			sub.UpdatedAt = time.Now().Format(time.RFC3339)
			if s.saveMediaSub(ctx, sub) == nil {
				affected++
			}
		case "disable":
			sub.Enabled = false
			if sub.State != "completed" {
				sub.State = "paused"
			}
			sub.UpdatedAt = time.Now().Format(time.RFC3339)
			if s.saveMediaSub(ctx, sub) == nil {
				affected++
			}
		case "hide":
			sub.Hidden = true
			sub.UpdatedAt = time.Now().Format(time.RFC3339)
			if s.saveMediaSub(ctx, sub) == nil {
				affected++
			}
		case "unhide":
			sub.Hidden = false
			sub.UpdatedAt = time.Now().Format(time.RFC3339)
			if s.saveMediaSub(ctx, sub) == nil {
				affected++
			}
		case "check":
			if _, cerr := s.CheckOneSubscription(ctx, id); cerr == nil {
				affected++
			}
		case "delete":
			if s.DeleteSubscription(ctx, id) == nil {
				affected++
			}
		default:
			return affected, fmt.Errorf("不支持的批量操作：%s", action)
		}
	}
	return affected, nil
}

func (s *Service) archiveCompleted(ctx context.Context, sub MediaSubscription) error {
	now := time.Now().Format(time.RFC3339)
	quickJSON, _ := json.Marshal(sub.QuickIncludes)
	dlCount := len(sub.DownloadedEpisodes)
	if sub.MediaType == "movie" {
		dlCount = 1
	} else if sub.TotalEpisodes > dlCount {
		dlCount = sub.TotalEpisodes
	}
	_, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO media_subscribe_history (
			sub_id, media_type, name, year, tmdb_id, season, poster_url, overview,
			total_episodes, downloaded_count, quick_includes_json, include_rule, exclude_rule, finished_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sub.ID, sub.MediaType, sub.Name, sub.Year, sub.TMDBID, sub.Season, sub.PosterURL, sub.Overview,
		sub.TotalEpisodes, dlCount, string(quickJSON), sub.IncludeRule, sub.ExcludeRule, now,
	)
	if err != nil {
		return err
	}
	if err := s.DeleteSubscription(ctx, sub.ID); err != nil {
		return err
	}

	disp := strings.TrimSpace(sub.Name)
	if strings.TrimSpace(sub.Year) != "" && !strings.Contains(disp, "("+strings.TrimSpace(sub.Year)+")") {
		disp = fmt.Sprintf("%s (%s)", disp, strings.TrimSpace(sub.Year))
	}
	desc := "✨ 已入库并自动归档至完结历史"
	simple := "已入库并自动归档"
	if sub.MediaType == "tv" && sub.TotalEpisodes > 0 {
		desc = fmt.Sprintf("✨ 第 %d 季已集齐全部 %d 集，自动归档至完结历史", maxInt(sub.Season, 1), sub.TotalEpisodes)
		simple = fmt.Sprintf("S%02d 已集齐 %d 集并自动归档", maxInt(sub.Season, 1), sub.TotalEpisodes)
	}
	s.notify(ctx, notify.Message{
		Event:          notify.EventSubscribe,
		Title:          fmt.Sprintf("%s 已完结归档", disp),
		Text:           desc,
		SimplifiedText: simple,
		Image:          sub.PosterURL,
		PosterImage:    sub.PosterURL,
	})
	return nil
}

// ListCompletedHistory lists archived completed movie/TV subscriptions.
func (s *Service) ListCompletedHistory(ctx context.Context, limit int) ([]CompletedHistoryItem, error) {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, sub_id, media_type, name, year, tmdb_id, season, poster_url, overview,
		       total_episodes, downloaded_count, quick_includes_json, include_rule, exclude_rule, finished_at
		FROM media_subscribe_history
		ORDER BY finished_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []CompletedHistoryItem{}
	for rows.Next() {
		var h CompletedHistoryItem
		var quickJSON string
		if err := rows.Scan(
			&h.ID, &h.SubID, &h.MediaType, &h.Name, &h.Year, &h.TMDBID, &h.Season,
			&h.PosterURL, &h.Overview, &h.TotalEpisodes, &h.DownloadedCount,
			&quickJSON, &h.IncludeRule, &h.ExcludeRule, &h.FinishedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(quickJSON), &h.QuickIncludes)
		if h.QuickIncludes == nil {
			h.QuickIncludes = []string{}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// DeleteCompletedHistory deletes one archived history row.
func (s *Service) DeleteCompletedHistory(ctx context.Context, id int64) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM media_subscribe_history WHERE id = ?`, id)
	return err
}

// ResubscribeHistory recreates an active subscription from an archived history row.
func (s *Service) ResubscribeHistory(ctx context.Context, id int64) (MediaSubscription, error) {
	var h CompletedHistoryItem
	var quickJSON string
	err := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, sub_id, media_type, name, year, tmdb_id, season, poster_url, overview,
		       total_episodes, downloaded_count, quick_includes_json, include_rule, exclude_rule, finished_at
		FROM media_subscribe_history WHERE id = ?`, id).Scan(
		&h.ID, &h.SubID, &h.MediaType, &h.Name, &h.Year, &h.TMDBID, &h.Season,
		&h.PosterURL, &h.Overview, &h.TotalEpisodes, &h.DownloadedCount,
		&quickJSON, &h.IncludeRule, &h.ExcludeRule, &h.FinishedAt,
	)
	if err != nil {
		return MediaSubscription{}, errors.New("未找到该历史记录")
	}
	_ = json.Unmarshal([]byte(quickJSON), &h.QuickIncludes)

	autoOff := false
	created, err := s.CreateSubscription(ctx, MediaSubscription{
		MediaType:            h.MediaType,
		Name:                 h.Name,
		Year:                 h.Year,
		TMDBID:               h.TMDBID,
		Season:               h.Season,
		PosterURL:            h.PosterURL,
		Overview:             h.Overview,
		TotalEpisodes:        h.TotalEpisodes,
		QuickIncludes:        h.QuickIncludes,
		IncludeRule:          h.IncludeRule,
		ExcludeRule:          h.ExcludeRule,
		AutoCompleteOverride: &autoOff,
	})
	if err != nil {
		return MediaSubscription{}, err
	}
	_ = s.DeleteCompletedHistory(ctx, id)
	return created, nil
}

func containsString(list []string, target string) bool {
	for _, x := range list {
		if x == target {
			return true
		}
	}
	return false
}
