package transfer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

const (
	configKeyTransferSettings     = "transfer.settings"
	configKeyPendingMediaRefresh  = "transfer.pending_media_refresh"
	secretUnchangedSentinel       = "__UNCHANGED__"
)

// Service coordinates media recognition, file transfer, NFO scraping, history/unmatched queues, and sync dirs.
type Service struct {
	db      *db.DB
	rec     *recognizer.Service
	media   *media.Service
	scraper *Scraper

	mu                 sync.Mutex
	watcher            *Watcher
	notifyFn           func(ctx context.Context, msg notify.Message)
	lastRefreshFailAt  time.Time
}

// SetNotifier registers an optional notification callback for transfer completions.
func (s *Service) SetNotifier(fn func(ctx context.Context, msg notify.Message)) {
	s.mu.Lock()
	s.notifyFn = fn
	s.mu.Unlock()
}

// NewService constructs a transfer service.
func NewService(database *db.DB, rec *recognizer.Service, mediaSvc *media.Service) *Service {
	if rec == nil {
		rec = recognizer.NewService(database)
	}
	if mediaSvc == nil && database != nil {
		mediaSvc = media.NewService(database)
	}
	return &Service{
		db:      database,
		rec:     rec,
		media:   mediaSvc,
		scraper: NewScraper(),
	}
}

// SetScraperImageBaseURL overrides the TMDB image CDN base URL (for tests).
func (s *Service) SetScraperImageBaseURL(baseURL string) {
	if s.scraper != nil && strings.TrimSpace(baseURL) != "" {
		s.scraper.imageBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// GetSettings loads transfer settings with defaults applied.
func (s *Service) GetSettings(ctx context.Context) (Settings, error) {
	cfg := DefaultSettings()
	if s.db == nil {
		return cfg, nil
	}
	var raw Settings
	ok, err := s.db.GetConfig(ctx, configKeyTransferSettings, &raw)
	if ok {
		cfg = raw
	}
	if cfg.TMDBCacheExpireEnabled == nil {
		cfg.TMDBCacheExpireEnabled = boolPtr(true)
	}
	if cfg.TMDBCacheExpireDays <= 0 {
		cfg.TMDBCacheExpireDays = 10
	}
	if cfg.TMDBCacheExpireDays > 365 {
		cfg.TMDBCacheExpireDays = 365
	}
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = ModeLink
	} else {
		cfg.DefaultMode = NormalizeMode(cfg.DefaultMode)
	}
	if cfg.OverwriteMode == "" {
		cfg.OverwriteMode = OverwriteSize
	}
	if strings.TrimSpace(cfg.MovieFormat) == "" || strings.TrimSpace(cfg.MovieFormat) == legacyDefaultMovieFmt {
		cfg.MovieFormat = DefaultMovieFormat
	}
	if strings.TrimSpace(cfg.TVFormat) == "" || strings.TrimSpace(cfg.TVFormat) == legacyDefaultTVFmt {
		cfg.TVFormat = DefaultTVFormat
	}
	cfg.MediaRefreshMode = normalizeRefreshMode(cfg.MediaRefreshMode, cfg.RefreshMediaServer)
	cfg.MediaRefreshTime = normalizeRefreshTime(cfg.MediaRefreshTime)
	cfg.RefreshMediaServer = cfg.MediaRefreshMode == MediaRefreshImmediate
	if cfg.HistoryMaxRecords == nil {
		cfg.HistoryMaxRecords = intPtr(DefaultHistoryMaxRecords)
	} else if *cfg.HistoryMaxRecords < 0 {
		cfg.HistoryMaxRecords = intPtr(0)
	} else if *cfg.HistoryMaxRecords > 100000 {
		cfg.HistoryMaxRecords = intPtr(100000)
	}
	return cfg, err
}

// GetSettingsView returns the redacted settings view together with scheduled refresh pending status.
func (s *Service) GetSettingsView(ctx context.Context) (SettingsView, error) {
	cfg, err := s.GetSettings(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	hasKey := strings.TrimSpace(cfg.TMDBKey) != ""
	if !hasKey && s.rec != nil {
		k, _ := s.rec.LoadTMDBAndProxy(ctx)
		hasKey = strings.TrimSpace(k) != ""
	}
	expireOn := true
	if cfg.TMDBCacheExpireEnabled != nil {
		expireOn = *cfg.TMDBCacheExpireEnabled
	}
	maxHist := DefaultHistoryMaxRecords
	if cfg.HistoryMaxRecords != nil {
		maxHist = *cfg.HistoryMaxRecords
	}
	return SettingsView{
		HasTMDBKey:             hasKey,
		TMDBCacheExpireEnabled: expireOn,
		TMDBCacheExpireDays:    cfg.TMDBCacheExpireDays,
		DefaultMode:            cfg.DefaultMode,
		OverwriteMode:          cfg.OverwriteMode,
		MinFileSizeMB:          cfg.MinFileSizeMB,
		MovieTargetDir:         cfg.MovieTargetDir,
		TVTargetDir:            cfg.TVTargetDir,
		AnimeTargetDir:         cfg.AnimeTargetDir,
		UnknownDir:             cfg.UnknownDir,
		MovieFormat:            cfg.MovieFormat,
		TVFormat:               cfg.TVFormat,
		SecondaryCategory:      cfg.SecondaryCategory,
		ScrapeNFO:              cfg.ScrapeNFO,
		ScrapeImages:           cfg.ScrapeImages,
		CollectionGuideTxt:     cfg.CollectionGuideTxt,
		RefreshMediaServer:     cfg.RefreshMediaServer,
		MediaRefreshMode:       cfg.MediaRefreshMode,
		MediaRefreshTime:       cfg.MediaRefreshTime,
		HistoryMaxRecords:      maxHist,
		PendingRefresh:         s.GetPendingMediaRefresh(ctx),
	}, nil
}

// SaveSettings validates and stores transfer settings (preserving TMDBKey on sentinel).
func (s *Service) SaveSettings(ctx context.Context, next Settings) (Settings, error) {
	existing, _ := s.GetSettings(ctx)
	trimmedKey := strings.TrimSpace(next.TMDBKey)
	if trimmedKey == secretUnchangedSentinel {
		next.TMDBKey = existing.TMDBKey
		if next.TMDBKey == "" && s.rec != nil {
			next.TMDBKey, _ = s.rec.LoadTMDBAndProxy(ctx)
		}
	} else {
		next.TMDBKey = trimmedKey
	}
	if next.TMDBCacheExpireEnabled == nil {
		next.TMDBCacheExpireEnabled = boolPtr(true)
	}
	if next.TMDBCacheExpireDays < 1 {
		next.TMDBCacheExpireDays = 10
	}
	if next.TMDBCacheExpireDays > 365 {
		next.TMDBCacheExpireDays = 365
	}
	next.DefaultMode = NormalizeMode(next.DefaultMode)
	switch next.OverwriteMode {
	case OverwriteNever, OverwriteAlways, OverwriteSize:
	default:
		next.OverwriteMode = OverwriteSize
	}
	if next.MinFileSizeMB < 0 {
		next.MinFileSizeMB = 0
	}
	next.MovieTargetDir = strings.TrimSpace(next.MovieTargetDir)
	next.TVTargetDir = strings.TrimSpace(next.TVTargetDir)
	next.AnimeTargetDir = strings.TrimSpace(next.AnimeTargetDir)
	next.UnknownDir = strings.TrimSpace(next.UnknownDir)
	if strings.TrimSpace(next.MovieFormat) == "" {
		next.MovieFormat = DefaultMovieFormat
	}
	if strings.TrimSpace(next.TVFormat) == "" {
		next.TVFormat = DefaultTVFormat
	}
	next.MediaRefreshMode = normalizeRefreshMode(next.MediaRefreshMode, next.RefreshMediaServer)
	next.MediaRefreshTime = normalizeRefreshTime(next.MediaRefreshTime)
	next.RefreshMediaServer = next.MediaRefreshMode == MediaRefreshImmediate
	if next.HistoryMaxRecords == nil {
		next.HistoryMaxRecords = existing.HistoryMaxRecords
		if next.HistoryMaxRecords == nil {
			next.HistoryMaxRecords = intPtr(DefaultHistoryMaxRecords)
		}
	} else if *next.HistoryMaxRecords < 0 {
		next.HistoryMaxRecords = intPtr(0)
	} else if *next.HistoryMaxRecords > 100000 {
		next.HistoryMaxRecords = intPtr(100000)
	}
	if err := s.db.SetConfig(ctx, configKeyTransferSettings, next); err != nil {
		return next, err
	}
	if next.HistoryMaxRecords != nil && *next.HistoryMaxRecords > 0 {
		s.pruneHistory(ctx, *next.HistoryMaxRecords)
	}
	return next, nil
}

func normalizeRefreshMode(mode string, legacyBool bool) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case MediaRefreshOff:
		return MediaRefreshOff
	case MediaRefreshImmediate:
		return MediaRefreshImmediate
	case MediaRefreshScheduled:
		return MediaRefreshScheduled
	default:
		if legacyBool {
			return MediaRefreshImmediate
		}
		return MediaRefreshOff
	}
}

func normalizeRefreshTime(raw string) string {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return "20:00"
	}
	var hh, mm int
	if _, err := fmt.Sscanf(parts[0], "%d", &hh); err != nil || hh < 0 || hh > 23 {
		return "20:00"
	}
	if _, err := fmt.Sscanf(parts[1], "%d", &mm); err != nil || mm < 0 || mm > 59 {
		return "20:00"
	}
	return fmt.Sprintf("%02d:%02d", hh, mm)
}

// GetPendingMediaRefresh reads the persisted scheduled-refresh pending flag.
func (s *Service) GetPendingMediaRefresh(ctx context.Context) PendingMediaRefresh {
	var state PendingMediaRefresh
	if s.db == nil {
		return state
	}
	_, _ = s.db.GetConfig(ctx, configKeyPendingMediaRefresh, &state)
	return state
}

func (s *Service) savePendingMediaRefresh(ctx context.Context, state PendingMediaRefresh) {
	if s.db == nil {
		return
	}
	_ = s.db.SetConfig(ctx, configKeyPendingMediaRefresh, state)
}

func (s *Service) handlePostTransferMediaRefresh(ctx context.Context, settings Settings, succeeded int) {
	if succeeded <= 0 || s.media == nil {
		return
	}
	switch normalizeRefreshMode(settings.MediaRefreshMode, settings.RefreshMediaServer) {
	case MediaRefreshImmediate:
		_ = s.media.RefreshLibrary(ctx)
	case MediaRefreshScheduled:
		state := s.GetPendingMediaRefresh(ctx)
		state.Dirty = true
		state.PendingCount += succeeded
		state.LastTransferAt = time.Now().Format(time.RFC3339)
		s.savePendingMediaRefresh(ctx, state)
	}
}

// StartMediaRefreshScheduler runs a lightweight minute-level loop triggering daily scheduled refresh when transfers occurred.
func (s *Service) StartMediaRefreshScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				_, _ = s.CheckScheduledMediaRefresh(ctx, now)
			}
		}
	}()
}

// CheckScheduledMediaRefresh triggers a media server refresh if scheduled mode is active, transfers occurred, and today's target time is reached.
func (s *Service) CheckScheduledMediaRefresh(ctx context.Context, now time.Time) (bool, error) {
	if s.media == nil {
		return false, nil
	}
	settings, err := s.GetSettings(ctx)
	if err != nil || settings.MediaRefreshMode != MediaRefreshScheduled {
		return false, nil
	}
	state := s.GetPendingMediaRefresh(ctx)
	if !state.Dirty {
		return false, nil
	}

	todayStr := now.Format("2006-01-02")
	if state.LastRefreshDate == todayStr {
		return false, nil
	}
	var hh, mm int
	_, _ = fmt.Sscanf(normalizeRefreshTime(settings.MediaRefreshTime), "%d:%d", &hh, &mm)
	target := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location())
	if now.Before(target) {
		return false, nil
	}

	s.mu.Lock()
	if !s.lastRefreshFailAt.IsZero() && time.Since(s.lastRefreshFailAt) < 5*time.Minute {
		s.mu.Unlock()
		return false, nil
	}
	s.mu.Unlock()

	if err := s.media.RefreshLibrary(ctx); err != nil {
		s.mu.Lock()
		s.lastRefreshFailAt = time.Now()
		s.mu.Unlock()
		slog.Warn("scheduled media server refresh failed", "time", settings.MediaRefreshTime, "err", err)
		return false, err
	}

	count := state.PendingCount
	state.Dirty = false
	state.PendingCount = 0
	state.LastRefreshDate = todayStr
	state.LastRefreshAt = now.Format(time.RFC3339)
	s.savePendingMediaRefresh(ctx, state)
	slog.Info("scheduled media server refresh triggered", "time", settings.MediaRefreshTime, "transferredFiles", count)
	return true, nil
}

// TriggerScheduledMediaRefreshNow immediately flushes a pending (or forced) media server refresh and clears the pending marker.
func (s *Service) TriggerScheduledMediaRefreshNow(ctx context.Context) error {
	if s.media == nil {
		return errors.New("未配置媒体服务器")
	}
	if err := s.media.RefreshLibrary(ctx); err != nil {
		return err
	}
	state := s.GetPendingMediaRefresh(ctx)
	now := time.Now()
	state.Dirty = false
	state.PendingCount = 0
	state.LastRefreshDate = now.Format("2006-01-02")
	state.LastRefreshAt = now.Format(time.RFC3339)
	s.savePendingMediaRefresh(ctx, state)
	return nil
}

// TransferPath recognizes and transfers either a single video file or a directory of files.
func (s *Service) TransferPath(ctx context.Context, req TransferRequest) (BatchTransferReport, error) {
	var report BatchTransferReport
	srcPath := strings.TrimSpace(req.SourcePath)
	if srcPath == "" {
		return report, errors.New("请提供源文件路径")
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return report, fmt.Errorf("访问源路径失败: %w", err)
	}

	settings, _ := s.GetSettings(ctx)
	mode := settings.DefaultMode
	if req.Mode != "" {
		mode = NormalizeMode(req.Mode)
	}
	minBytes := int64(settings.MinFileSizeMB) * 1024 * 1024
	if req.MinSizeMB != nil && *req.MinSizeMB >= 0 {
		minBytes = int64(*req.MinSizeMB) * 1024 * 1024
	}
	renameEnabled := true
	if req.RenameEnabled != nil {
		renameEnabled = *req.RenameEnabled
	}

	if !info.IsDir() {
		item := s.transferSingleFile(ctx, settings, srcPath, "", info.Size(), req, mode, renameEnabled, false)
		report.TotalFiles = 1
		report.Items = append(report.Items, item)
		accumulateReport(&report, item.Status)
		if report.Succeeded > 0 {
			s.handlePostTransferMediaRefresh(ctx, settings, report.Succeeded)
		}
		s.emitTransferNotice(ctx, srcPath, mode, report)
		return report, nil
	}

	// Directory collection walk (0-byte metadata scan matching legacy collect_collection_folder_manifest)
	const maxManifestScanFiles = 1000
	seenRel := make(map[string]string)
	var videoFiles []string
	var skippedPeripherals []string
	hasBonusHint := false
	err = filepath.WalkDir(srcPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		lowerName := strings.ToLower(name)
		if d.IsDir() {
			if p != srcPath && (strings.HasPrefix(name, ".") || lowerName == "@eadir" || lowerName == "thumbs" || lowerName == "$recycle.bin") {
				return filepath.SkipDir
			}
			if p != srcPath && bonusHintRe.MatchString(name) {
				hasBonusHint = true
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || lowerName == "thumbs.db" || lowerName == "desktop.ini" || lowerName == ".ds_store" {
			return nil
		}
		rel, _ := filepath.Rel(srcPath, p)
		slashRel := filepath.ToSlash(rel)
		if bonusHintRe.MatchString(slashRel) {
			hasBonusHint = true
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if len(seenRel) < maxManifestScanFiles {
			seenRel[slashRel] = fmt.Sprintf("%s (%s)", slashRel, formatByteSize(fi.Size()))
		}
		if !IsMediaFile(p) {
			return nil
		}
		if minBytes > 0 && fi.Size() < minBytes && renameEnabled {
			skippedPeripherals = append(skippedPeripherals, slashRel)
			return nil
		}
		if renameEnabled && IsPeripheralExtra(p) {
			skippedPeripherals = append(skippedPeripherals, slashRel)
			return nil
		}
		videoFiles = append(videoFiles, p)
		return nil
	})
	if err != nil {
		return report, err
	}

	if len(videoFiles) == 0 {
		return report, errors.New("目录中未找到符合条件的媒体文件")
	}

	report.TotalFiles = len(videoFiles)
	if renameEnabled && len(videoFiles) > 1 && req.BatchStats == nil {
		if aiCfg, err := s.rec.GetAIConfig(ctx); err == nil && aiCfg.SmartEpisodeOffset {
			words, _ := s.rec.ListCustomWords(ctx)
			parsedItems := make([]recognizer.ParsedMeta, 0, len(videoFiles))
			for _, vf := range videoFiles {
				if !IsOVAOrSpecialVideo(vf, recognizer.ParsedMeta{}) {
					parsedItems = append(parsedItems, recognizer.ParseFilename(vf, words))
				}
			}
			req.BatchStats = recognizer.BuildBatchSeasonStats(parsedItems)
		}
	}
	sort.SliceStable(videoFiles, func(i, j int) bool {
		si := IsOVAOrSpecialVideo(videoFiles[i], recognizer.ParsedMeta{})
		sj := IsOVAOrSpecialVideo(videoFiles[j], recognizer.ParsedMeta{})
		if si != sj {
			return !si
		}
		return false
	})

	var colPlan *recognizer.CollectionPlan
	if renameEnabled && len(videoFiles) > 0 && req.MediaType != recognizer.MediaTypeMovie {
		colPlan = s.rec.PlanComplexCollectionWithHint(ctx, srcPath, videoFiles, req.TMDBID, req.MediaType, func(p string) bool {
			return IsOVAOrSpecialVideo(p, recognizer.ParsedMeta{})
		})
	}

	var transferredSummaryLines []string
	var primaryRoot string
	var showTitle string
	var primaryTMDBID int
	var primaryMediaType recognizer.MediaType
	if colPlan != nil && colPlan.PrimaryTMDBID > 0 {
		primaryTMDBID = colPlan.PrimaryTMDBID
		primaryMediaType = colPlan.PrimaryMediaType
	}

	for _, vf := range videoFiles {
		fi, _ := os.Stat(vf)
		var sz int64
		if fi != nil {
			sz = fi.Size()
		}
		itemReq := req
		relVF, relErr := filepath.Rel(srcPath, vf)
		slashRelVF := filepath.ToSlash(relVF)
		if relErr != nil {
			slashRelVF = filepath.Base(vf)
		}
		dirKeyVF := filepath.ToSlash(filepath.Dir(relVF))
		if dirKeyVF == "" || relErr != nil {
			dirKeyVF = "."
		}

		appliedSpecialPlan := false
		if colPlan != nil {
			if sp, ok := colPlan.SpecialPlans[slashRelVF]; ok {
				appliedSpecialPlan = true
				switch sp.Action {
				case "season0":
					itemReq.TMDBID = firstNonZeroInt(sp.TMDBID, colPlan.PrimaryTMDBID)
					itemReq.MediaType = colPlan.PrimaryMediaType
					zero := 0
					itemReq.SeasonOverride = &zero
					itemReq.Season0EpisodeOverride = sp.Season0Episode
					itemReq.Season0TitleOverride = sp.Season0Title
					itemReq.SkipAutoOffset = true
				case "movie":
					itemReq.MediaType = recognizer.MediaTypeMovie
					if sp.TMDBID > 0 {
						itemReq.TMDBID = sp.TMDBID
					}
					itemReq.MovieTitleHint = strings.TrimSpace(sp.MovieTitle + " " + sp.MovieYear)
					itemReq.SkipAutoOffset = true
				default: // special_raw
					itemReq.TMDBID = firstNonZeroInt(sp.TMDBID, colPlan.PrimaryTMDBID)
					itemReq.MediaType = colPlan.PrimaryMediaType
					itemReq.ForceSpecialRaw = true
					itemReq.SkipAutoOffset = true
				}
			} else if dp, ok := colPlan.DirPlans[dirKeyVF]; ok {
				if dp.TMDBID > 0 {
					itemReq.TMDBID = dp.TMDBID
				} else if colPlan.PrimaryTMDBID > 0 {
					itemReq.TMDBID = colPlan.PrimaryTMDBID
				}
				if dp.MediaType != "" {
					itemReq.MediaType = dp.MediaType
				} else if colPlan.PrimaryMediaType != "" {
					itemReq.MediaType = colPlan.PrimaryMediaType
				}
				if dp.Season > 0 {
					sea := dp.Season
					itemReq.SeasonOverride = &sea
					itemReq.EpisodeOffsetOverride = dp.EpisodeOffset
					itemReq.SkipAutoOffset = true
				}
			}
		}

		if !appliedSpecialPlan && itemReq.TMDBID == 0 && primaryTMDBID > 0 && IsOVAOrSpecialVideo(vf, recognizer.ParsedMeta{}) {
			itemReq.TMDBID = primaryTMDBID
			itemReq.MediaType = primaryMediaType
		}
		item := s.transferSingleFile(ctx, settings, vf, srcPath, sz, itemReq, mode, renameEnabled, true)
		report.Items = append(report.Items, item)
		accumulateReport(&report, item.Status)
		if item.Status == "success" || (item.Status == "skipped" && item.DestPath != "") {
			if primaryTMDBID == 0 && item.TMDBID > 0 && item.MediaType != recognizer.MediaTypeMovie {
				primaryTMDBID = item.TMDBID
				primaryMediaType = item.MediaType
			}
			itemRoot := item.ShowRoot
			if itemRoot == "" && item.DestPath != "" {
				parent := filepath.Dir(item.DestPath)
				if strings.HasPrefix(strings.ToLower(filepath.Base(parent)), "season") || strings.EqualFold(filepath.Base(parent), "specials") {
					itemRoot = filepath.Dir(parent)
				} else {
					itemRoot = parent
				}
			}
			if primaryRoot == "" && itemRoot != "" {
				primaryRoot = itemRoot
				showTitle = filepath.Base(itemRoot)
				if showTitle == "" {
					showTitle = item.Title
				}
			}
			relSrc, _ := filepath.Rel(srcPath, vf)
			slashSrc := filepath.ToSlash(relSrc)
			if _, ok := seenRel[slashSrc]; !ok && len(seenRel) < maxManifestScanFiles {
				seenRel[slashSrc] = fmt.Sprintf("%s (%s)", slashSrc, formatByteSize(sz))
			}
			relDest := filepath.Base(item.DestPath)
			baseRoot := firstNonEmpty(primaryRoot, itemRoot)
			if baseRoot != "" && item.DestPath != "" {
				if r, rErr := filepath.Rel(baseRoot, item.DestPath); rErr == nil && !strings.HasPrefix(r, "..") {
					relDest = filepath.ToSlash(r)
				}
			}
			line := fmt.Sprintf("%s -> %s", slashSrc, relDest)
			if item.Status == "skipped" {
				line += "（媒体库已存在）"
			}
			transferredSummaryLines = append(transferredSummaryLines, line)
		}
	}

	allRelKeys := make([]string, 0, len(seenRel))
	for k := range seenRel {
		allRelKeys = append(allRelKeys, k)
	}
	sort.Strings(allRelKeys)
	allRelFiles := make([]string, 0, len(allRelKeys))
	for _, k := range allRelKeys {
		allRelFiles = append(allRelFiles, seenRel[k])
	}

	isCollection := len(transferredSummaryLines) >= 2 || (len(transferredSummaryLines) >= 1 && (len(skippedPeripherals) > 0 || (len(allRelFiles) >= 4 && hasBonusHint)))
	if settings.CollectionGuideTxt && renameEnabled && report.Succeeded > 0 && isCollection && primaryRoot != "" {
		aiCfg, _ := s.rec.GetAIConfig(ctx)
		_, proxy := s.rec.LoadTMDBAndProxy(ctx)
		if guidePath := MaybeWriteCollectionGuide(ctx, s.rec.AI(), aiCfg, proxy, srcPath, primaryRoot, showTitle, allRelFiles, transferredSummaryLines, skippedPeripherals); guidePath != "" {
			report.GuideWritten = guidePath
		}
	}

	if report.Succeeded > 0 {
		s.handlePostTransferMediaRefresh(ctx, settings, report.Succeeded)
	}
	s.emitTransferNotice(ctx, srcPath, mode, report)
	return report, nil
}

type transferNoticeGroup struct {
	key          string
	isRaw        bool
	isMovie      bool
	tmdbID       int
	mediaType    recognizer.MediaType
	title        string
	year         string
	category     string
	season       int
	vote         float64
	posterPath   string
	backdropPath string
	resolution   string
	source       string
	releaseGroup string
	effect       string
	mode         Mode
	totalBytes   int64
	fileCount    int
	specialCount int
	skippedCount int
	episodeSet   map[int]struct{}
}

func (s *Service) emitTransferNotice(ctx context.Context, srcPath string, defaultMode Mode, report BatchTransferReport) {
	s.mu.Lock()
	fn := s.notifyFn
	s.mu.Unlock()
	if fn == nil {
		return
	}

	if report.Succeeded == 0 {
		failTotal := report.Failed + report.Unmatched
		if failTotal == 0 {
			return
		}
		reason := "未匹配到媒体信息或转移失败"
		for _, it := range report.Items {
			if (it.Status == "failed" || it.Status == "unmatched") && strings.TrimSpace(it.Message) != "" {
				reason = strings.TrimSpace(it.Message)
				break
			}
		}
		srcBase := filepath.Base(strings.TrimRight(srcPath, `/\`))
		msg := notify.Message{
			Event:          notify.EventTransfer,
			Title:          fmt.Sprintf("媒体入库失败（%d 个文件）", failTotal),
			Text:           fmt.Sprintf("📂 源路径：%s\n⚠️ 原因：%s", srcBase, reason),
			SimplifiedText: fmt.Sprintf("%s，原因：%s", srcBase, reason),
			IsAlert:        true,
		}
		go fn(context.Background(), msg)
		return
	}

	var order []string
	groups := make(map[string]*transferNoticeGroup)

	groupKeyFor := func(it TransferItemResult) string {
		if it.TMDBID == 0 && it.Title == "" {
			return "raw"
		}
		if it.MediaType == recognizer.MediaTypeMovie {
			return fmt.Sprintf("movie:%d:%s", it.TMDBID, it.Title)
		}
		sea := it.Season
		if it.IsSpecial && sea == 0 {
			sea = 1
		}
		if sea <= 0 {
			sea = 1
		}
		return fmt.Sprintf("tv:%d:%s:%d", it.TMDBID, it.Title, sea)
	}

	for _, it := range report.Items {
		if it.Status != "success" && it.Status != "skipped" {
			continue
		}
		if it.Status == "skipped" && it.DestPath == "" {
			continue
		}
		k := groupKeyFor(it)
		grp, exists := groups[k]
		if !exists {
			if it.Status == "skipped" {
				continue
			}
			sea := it.Season
			if sea <= 0 {
				sea = 1
			}
			m := it.Mode
			if m == "" {
				m = defaultMode
			}
			grp = &transferNoticeGroup{
				key:          k,
				isRaw:        k == "raw",
				isMovie:      it.MediaType == recognizer.MediaTypeMovie,
				tmdbID:       it.TMDBID,
				mediaType:    it.MediaType,
				title:        it.Title,
				year:         it.Year,
				category:     it.Category,
				season:       sea,
				vote:         it.VoteAverage,
				posterPath:   it.PosterPath,
				backdropPath: it.BackdropPath,
				resolution:   it.Resolution,
				source:       it.Source,
				releaseGroup: it.ReleaseGroup,
				effect:       it.Effect,
				mode:         m,
				episodeSet:   make(map[int]struct{}),
			}
			groups[k] = grp
			order = append(order, k)
		}
		if it.Status == "skipped" {
			grp.skippedCount++
			continue
		}
		grp.fileCount++
		grp.totalBytes += it.SizeBytes
		if grp.backdropPath == "" && it.BackdropPath != "" {
			grp.backdropPath = it.BackdropPath
		}
		if grp.posterPath == "" && it.PosterPath != "" {
			grp.posterPath = it.PosterPath
		}
		if grp.resolution == "" && it.Resolution != "" {
			grp.resolution = it.Resolution
		}
		if grp.source == "" && it.Source != "" {
			grp.source = it.Source
		}
		if grp.releaseGroup == "" && it.ReleaseGroup != "" {
			grp.releaseGroup = it.ReleaseGroup
		}
		if grp.effect == "" && it.Effect != "" {
			grp.effect = it.Effect
		}
		if grp.vote == 0 && it.VoteAverage > 0 {
			grp.vote = it.VoteAverage
		}
		if it.IsSpecial {
			grp.specialCount++
		} else {
			for _, ep := range it.Episodes {
				if ep > 0 {
					grp.episodeSet[ep] = struct{}{}
				}
			}
		}
	}

	issueCount := report.Failed + report.Unmatched
	var messages []notify.Message
	for idx, k := range order {
		grp := groups[k]
		if grp.fileCount == 0 {
			continue
		}
		attachIssue := idx == len(order)-1 && issueCount > 0
		messages = append(messages, buildGroupTransferMessage(grp, srcPath, attachIssue, issueCount))
	}

	if len(messages) == 0 {
		return
	}
	go func() {
		for _, m := range messages {
			fn(context.Background(), m)
		}
	}()
}

func buildGroupTransferMessage(grp *transferNoticeGroup, srcPath string, attachIssue bool, issueCount int) notify.Message {
	modeStr := transferModeLabel(grp.mode)
	sizeStr := formatByteSize(grp.totalBytes)

	if grp.isRaw {
		base := filepath.Base(strings.TrimRight(srcPath, `/\`))
		title := fmt.Sprintf("%s 已同步入库", base)
		if grp.fileCount > 1 {
			title = fmt.Sprintf("%s 共%d个文件 已同步入库", base, grp.fileCount)
		}
		text := fmt.Sprintf("📦 大小：%s（%s）", sizeStr, modeStr)
		return notify.Message{
			Event:          notify.EventTransfer,
			Title:          title,
			Text:           text,
			SimplifiedText: fmt.Sprintf("%s（%s）", sizeStr, modeStr),
		}
	}

	displayTitle := strings.TrimSpace(grp.title)
	if strings.TrimSpace(grp.year) != "" && !strings.Contains(displayTitle, "("+strings.TrimSpace(grp.year)+")") {
		displayTitle = fmt.Sprintf("%s (%s)", displayTitle, strings.TrimSpace(grp.year))
	}

	quality := joinNonEmptyParts(" ", grp.source, grp.resolution)
	spec := joinNonEmptyParts(" · ", quality, grp.releaseGroup)
	teamCompact := joinNonEmptyParts(".", grp.effect, grp.releaseGroup)

	var msgTitle string
	var typeCat string
	var sizePrefix string

	if grp.isMovie {
		msgTitle = fmt.Sprintf("%s 已入库", displayTitle)
		typeCat = "电影"
		if grp.category != "" && grp.category != "电影" {
			typeCat = "电影 · " + grp.category
		}
		sizePrefix = "大小"
	} else {
		baseType := "电视剧"
		if grp.mediaType == recognizer.MediaTypeAnime {
			baseType = "动漫"
		}
		typeCat = baseType
		if grp.category != "" && grp.category != baseType {
			typeCat = baseType + " · " + grp.category
		}

		eps := make([]int, 0, len(grp.episodeSet))
		for ep := range grp.episodeSet {
			eps = append(eps, ep)
		}
		sort.Ints(eps)

		var epTag string
		switch {
		case len(eps) == 1 && grp.specialCount == 0:
			epTag = fmt.Sprintf("S%02dE%02d", grp.season, eps[0])
		case len(eps) > 1:
			if eps[len(eps)-1]-eps[0]+1 == len(eps) {
				epTag = fmt.Sprintf("S%02dE%02d-E%02d 共%d集", grp.season, eps[0], eps[len(eps)-1], len(eps))
			} else {
				epTag = fmt.Sprintf("S%02d 共%d集", grp.season, len(eps))
			}
			if grp.specialCount > 0 {
				epTag += fmt.Sprintf("（含%d个特典）", grp.specialCount)
			}
		case len(eps) == 0 && grp.specialCount > 0:
			epTag = fmt.Sprintf("Specials 共%d个特典", grp.specialCount)
		default:
			if grp.fileCount > 1 {
				epTag = fmt.Sprintf("S%02d 共%d集", grp.season, grp.fileCount)
			} else {
				epTag = fmt.Sprintf("S%02d", grp.season)
			}
		}
		msgTitle = fmt.Sprintf("%s %s 已入库", displayTitle, epTag)
		if grp.fileCount > 1 {
			sizePrefix = "总大小"
		} else {
			sizePrefix = "大小"
		}
	}

	var lines []string
	if grp.vote > 0 {
		lines = append(lines, fmt.Sprintf("⭐ 评分：%.1f · %s", grp.vote, typeCat))
	} else {
		icon := "📺"
		if grp.isMovie {
			icon = "🎬"
		}
		lines = append(lines, fmt.Sprintf("%s 类型：%s", icon, typeCat))
	}
	if spec != "" {
		lines = append(lines, fmt.Sprintf("🎞️ 规格：%s", spec))
	}
	lines = append(lines, fmt.Sprintf("📦 %s：%s（%s）", sizePrefix, sizeStr, modeStr))
	if grp.skippedCount > 0 {
		lines = append(lines, fmt.Sprintf("⏭️ 已存在跳过：%d 个文件", grp.skippedCount))
	}
	if attachIssue && issueCount > 0 {
		lines = append(lines, fmt.Sprintf("⚠️ 另有 %d 个文件未成功入库", issueCount))
	}

	var simpleParts []string
	if teamCompact != "" {
		simpleParts = append(simpleParts, teamCompact)
	}
	simpleParts = append(simpleParts, sizeStr)
	if quality != "" {
		simpleParts = append(simpleParts, quality)
	}
	simpleParts = append(simpleParts, "类型："+typeCat)
	if grp.skippedCount > 0 {
		simpleParts = append(simpleParts, fmt.Sprintf("%d个文件已存在", grp.skippedCount))
	}
	if attachIssue && issueCount > 0 {
		simpleParts = append(simpleParts, fmt.Sprintf("%d个未成功", issueCount))
	}

	banner := grp.backdropPath
	if banner == "" {
		banner = grp.posterPath
	}
	poster := grp.posterPath
	if poster == "" {
		poster = grp.backdropPath
	}

	return notify.Message{
		Event:          notify.EventTransfer,
		Title:          msgTitle,
		Text:           strings.Join(lines, "\n"),
		SimplifiedText: strings.Join(simpleParts, "，"),
		Image:          banner,
		PosterImage:    poster,
	}
}

func formatByteSize(n int64) string {
	const (
		kb = 1024.0
		mb = kb * 1024
		gb = mb * 1024
		tb = gb * 1024
	)
	f := float64(n)
	switch {
	case f >= tb:
		return fmt.Sprintf("%.2f TB", f/tb)
	case f >= gb:
		return fmt.Sprintf("%.2f GB", f/gb)
	case f >= mb:
		return fmt.Sprintf("%.1f MB", f/mb)
	case f >= kb:
		return fmt.Sprintf("%.0f KB", f/kb)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func transferModeLabel(m Mode) string {
	switch NormalizeMode(m) {
	case ModeCopy:
		return "复制"
	case ModeMove:
		return "移动"
	case ModeSoftlink:
		return "软链接"
	default:
		return "硬链接"
	}
}

func joinNonEmptyParts(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, sep)
}

func (s *Service) transferSingleFile(ctx context.Context, settings Settings, filePath, rootDir string, sizeBytes int64, req TransferRequest, mode Mode, renameEnabled, fromDir bool) TransferItemResult {
	if !IsMediaFile(filePath) {
		return TransferItemResult{SourcePath: filePath, Status: "skipped", Message: "非支持的媒体文件扩展名"}
	}

	if !fromDir {
		minBytes := int64(settings.MinFileSizeMB) * 1024 * 1024
		if req.MinSizeMB != nil && *req.MinSizeMB >= 0 {
			minBytes = int64(*req.MinSizeMB) * 1024 * 1024
		}
		if minBytes > 0 && sizeBytes < minBytes && req.TMDBID == 0 {
			return TransferItemResult{SourcePath: filePath, Status: "skipped", Message: "文件体积小于最小阈值，已跳过"}
		}
	}

	// Non-renamed direct directory mirror mode
	if !renameEnabled {
		targetBase := strings.TrimSpace(req.TargetDir)
		if targetBase == "" {
			targetBase = settings.MovieTargetDir
		}
		if targetBase == "" {
			msg := "未配置目的目录"
			s.insertHistory(ctx, HistoryRecord{SourcePath: filePath, Mode: mode, SizeBytes: sizeBytes, Status: "failed", Message: msg})
			return TransferItemResult{SourcePath: filePath, Status: "failed", Message: msg}
		}
		rel := filepath.Base(filePath)
		if rootDir != "" {
			if r, err := filepath.Rel(rootDir, filePath); err == nil {
				rel = r
			}
		}
		dst := filepath.Join(targetBase, rel)
		transferred, skipped, err := TransferFile(filePath, dst, mode, settings.OverwriteMode)
		if err != nil {
			s.insertHistory(ctx, HistoryRecord{SourcePath: filePath, DestPath: dst, Mode: mode, SizeBytes: sizeBytes, Status: "failed", Message: err.Error()})
			return TransferItemResult{SourcePath: filePath, DestPath: dst, Status: "failed", Message: err.Error()}
		}
		if skipped {
			return TransferItemResult{SourcePath: filePath, DestPath: dst, Status: "skipped", Message: "目标文件已存在，已跳过"}
		}
		if transferred {
			TransferMatchingSubtitles(filePath, dst, mode, settings.OverwriteMode)
			s.insertHistory(ctx, HistoryRecord{SourcePath: filePath, DestPath: dst, Mode: mode, MediaType: "unknown", Title: filepath.Base(filePath), SizeBytes: sizeBytes, Status: "success", Message: "同步完成（未重命名）"})
		}
		return TransferItemResult{SourcePath: filePath, DestPath: dst, Status: "success", Message: "同步完成", SizeBytes: sizeBytes, Mode: mode}
	}

	// Recognize file using path relative to download/sync root (never leaking "/downloads/downloads/" to AI/Tavily).
	recInput := buildRecognitionInput(filePath, req.RecognitionRoot)
	if req.TMDBID == 0 && strings.TrimSpace(req.MovieTitleHint) != "" {
		recInput = strings.TrimSpace(req.MovieTitleHint)
	}
	recOpts := recognizer.RecognizeOptions{SkipAutoOffset: req.SkipAutoOffset}
	rec := s.rec.RecognizeWithOptions(ctx, recInput, req.TMDBID, req.MediaType, req.BatchStats, recOpts)
	if req.SeasonOverride != nil {
		sea := *req.SeasonOverride
		rec.Parsed.Season = &sea
		if rec.TMDB != nil {
			rec.TMDB.SeasonNumber = sea
		}
	} else if req.HintSeason > 0 && rec.Parsed.Season == nil && !rec.Parsed.IsSpecial {
		sea := req.HintSeason
		rec.Parsed.Season = &sea
		if rec.TMDB != nil {
			rec.TMDB.SeasonNumber = sea
		}
	}
	if req.EpisodeOffsetOverride != 0 && len(rec.Parsed.Episodes) > 0 {
		shifted := make([]int, len(rec.Parsed.Episodes))
		for i, ep := range rec.Parsed.Episodes {
			if ep+req.EpisodeOffsetOverride > 0 {
				shifted[i] = ep + req.EpisodeOffsetOverride
			} else {
				shifted[i] = ep
			}
		}
		rec.Parsed.Episodes = shifted
		if recognizer.ExtractCourPartNumber(rec.Parsed.Part) >= 2 {
			rec.Parsed.Part = ""
		}
	}
	if req.Season0EpisodeOverride > 0 {
		zero := 0
		rec.Parsed.Season = &zero
		rec.Parsed.Episodes = []int{req.Season0EpisodeOverride}
		rec.Parsed.IsSpecial = true
		if rec.TMDB != nil {
			rec.TMDB.SeasonNumber = 0
			if req.Season0TitleOverride != "" {
				rec.TMDB.EpisodeTitle = req.Season0TitleOverride
			}
		}
	}

	if !rec.Matched || rec.TMDB == nil {
		reason := "TMDB 未匹配到媒体信息"
		if len(rec.Warnings) > 0 {
			reason = strings.Join(rec.Warnings, "; ")
		}
		targetBase := strings.TrimSpace(req.TargetDir)
		unknownDir := firstNonEmpty(req.UnknownDir, settings.UnknownDir)
		if unknownDir != "" {
			unknownDst := filepath.Join(unknownDir, filepath.Base(filePath))
			_, _, _ = TransferFile(filePath, unknownDst, mode, settings.OverwriteMode)
		}
		s.upsertUnmatched(ctx, filePath, targetBase, mode, reason, sizeBytes)
		s.insertHistory(ctx, HistoryRecord{
			SourcePath: filePath,
			Mode:       mode,
			MediaType:  string(rec.MediaType),
			Title:      rec.Parsed.Title,
			Year:       rec.Parsed.Year,
			Season:     rec.Parsed.Season,
			Episode:    rec.Parsed.EpisodeRangeString(),
			SizeBytes:  sizeBytes,
			Status:     "failed",
			Message:    reason,
		})
		return TransferItemResult{
			SourcePath: filePath,
			Status:     "unmatched",
			Message:    reason,
			Title:      rec.Parsed.Title,
		}
	}

	targetBase := resolveTargetDir(req.TargetDir, settings, rec.MediaType)
	if targetBase == "" {
		msg := fmt.Sprintf("未配置 %s 类型的目的媒体库目录", rec.MediaType)
		s.insertHistory(ctx, HistoryRecord{
			SourcePath: filePath,
			Mode:       mode,
			MediaType:  string(rec.MediaType),
			TMDBID:     rec.TMDB.ID,
			Title:      rec.TMDB.Title,
			Year:       rec.TMDB.Year,
			Category:   rec.Category,
			Season:     rec.Parsed.Season,
			Episode:    rec.Parsed.EpisodeRangeString(),
			SizeBytes:  sizeBytes,
			Status:     "failed",
			Message:    msg,
		})
		return TransferItemResult{SourcePath: filePath, Status: "failed", Message: msg, Title: rec.TMDB.Title, TMDBID: rec.TMDB.ID}
	}

	isTV := rec.MediaType != recognizer.MediaTypeMovie
	isSpecialHint := isTV && (req.ForceSpecialRaw || req.Season0EpisodeOverride > 0 || IsOVAOrSpecialHint(filePath, req.SourceTitleHint, rec.Parsed))
	isUnnumberedTV := isTV && len(rec.Parsed.Episodes) == 0

	// Single-file special or unnumbered TV episode (e.g. Mikan special without episode number):
	// Try matching TMDB Season 0 first (local rules + optional AI/Tavily when enabled),
	// otherwise fall back to Option A: preserve original filename inside Specials/.
	if (isSpecialHint || isUnnumberedTV) && req.Season0EpisodeOverride == 0 && !req.ForceSpecialRaw {
		if epNum, epTitle, ok := s.rec.MatchSingleSpecialOrUnnumbered(ctx, rec.TMDB, filePath, req.SourceTitleHint); ok && epNum > 0 {
			zero := 0
			req.Season0EpisodeOverride = epNum
			req.Season0TitleOverride = epTitle
			rec.Parsed.Season = &zero
			rec.Parsed.Episodes = []int{epNum}
			rec.Parsed.IsSpecial = true
			rec.TMDB.SeasonNumber = 0
			if epTitle != "" {
				rec.TMDB.EpisodeTitle = epTitle
			}
		} else {
			req.ForceSpecialRaw = true
		}
	}

	formatTpl := settings.MovieFormat
	if isTV {
		formatTpl = settings.TVFormat
	}
	relDestNoExt := AppendRevisionTag(FormatRelativeDest(formatTpl, rec.Parsed, rec.TMDB, isTV), filePath)
	ext := filepath.Ext(filePath)

	category := ""
	if settings.SecondaryCategory && rec.Category != "" {
		category = rec.Category
	}
	destFull := filepath.Join(targetBase, relDestNoExt+ext)
	showRoot := filepath.Dir(destFull)
	if category != "" {
		destFull = filepath.Join(targetBase, category, relDestNoExt+ext)
		if isTV {
			showRoot = filepath.Join(targetBase, category, strings.Split(relDestNoExt, string(filepath.Separator))[0])
		} else {
			showRoot = filepath.Dir(destFull)
		}
	} else if isTV {
		showRoot = filepath.Join(targetBase, strings.Split(relDestNoExt, string(filepath.Separator))[0])
	}

	isSpecial := isTV && (req.ForceSpecialRaw || req.Season0EpisodeOverride > 0 || isSpecialHint || isUnnumberedTV)
	if isSpecial {
		if req.Season0EpisodeOverride > 0 && !req.ForceSpecialRaw {
			baseTitle := sanitizeSegment(firstNonEmpty(rec.TMDB.Title, rec.Parsed.Title))
			epLabel := fmt.Sprintf("S00E%02d", req.Season0EpisodeOverride)
			epTitle := sanitizeSegment(firstNonEmpty(req.Season0TitleOverride, rec.TMDB.EpisodeTitle))
			specName := fmt.Sprintf("%s - %s", baseTitle, epLabel)
			if epTitle != "" {
				specName = fmt.Sprintf("%s - %s - %s", baseTitle, epLabel, epTitle)
			}
			specName = AppendRevisionTag(specName, filePath)
			destFull = filepath.Join(showRoot, "Specials", specName+ext)
		} else {
			destFull = filepath.Join(showRoot, "Specials", filepath.Base(filePath))
		}
	}

	seasonNum := rec.Parsed.SeasonNumber()
	if rec.Parsed.Season == nil && rec.TMDB.SeasonNumber > 0 {
		seasonNum = rec.TMDB.SeasonNumber
	}
	if isSpecial {
		seasonNum = 0
	}

	transferred, skipped, err := TransferFile(filePath, destFull, mode, settings.OverwriteMode)
	if err != nil {
		s.insertHistory(ctx, HistoryRecord{
			SourcePath: filePath,
			DestPath:   destFull,
			Mode:       mode,
			MediaType:  string(rec.MediaType),
			TMDBID:     rec.TMDB.ID,
			Title:      rec.TMDB.Title,
			Year:       rec.TMDB.Year,
			Category:   category,
			Season:     rec.Parsed.Season,
			Episode:    rec.Parsed.EpisodeRangeString(),
			SizeBytes:  sizeBytes,
			Status:     "failed",
			Message:    err.Error(),
		})
		return TransferItemResult{SourcePath: filePath, DestPath: destFull, Status: "failed", Message: err.Error(), Title: rec.TMDB.Title, TMDBID: rec.TMDB.ID}
	}

	buildResult := func(status, message string) TransferItemResult {
		return TransferItemResult{
			SourcePath:   filePath,
			DestPath:     destFull,
			Status:       status,
			Message:      message,
			Title:        rec.TMDB.Title,
			TMDBID:       rec.TMDB.ID,
			Category:     category,
			Year:         rec.TMDB.Year,
			MediaType:    rec.MediaType,
			Season:       seasonNum,
			Episodes:     append([]int(nil), rec.Parsed.Episodes...),
			IsSpecial:    isSpecial,
			VoteAverage:  rec.TMDB.VoteAverage,
			PosterPath:   firstNonEmpty(rec.TMDB.SeasonPosterPath, rec.TMDB.PosterPath),
			BackdropPath: rec.TMDB.BackdropPath,
			Resolution:   rec.Parsed.Resolution,
			Source:       rec.Parsed.Source,
			ReleaseGroup: rec.Parsed.ReleaseGroup,
			Effect:       rec.Parsed.Effect,
			SizeBytes:    sizeBytes,
			Mode:         mode,
			ShowRoot:     showRoot,
		}
	}

	if skipped {
		return buildResult("skipped", "目标文件已存在且符合跳过规则")
	}

	if transferred {
		TransferMatchingSubtitles(filePath, destFull, mode, settings.OverwriteMode)
		_, proxy := s.rec.LoadTMDBAndProxy(ctx)
		if settings.ScrapeNFO || settings.ScrapeImages {
			scrapeParsed := rec.Parsed
			if isSpecial {
				zero := 0
				scrapeParsed.Season = &zero
				if req.Season0EpisodeOverride > 0 {
					scrapeParsed.Episodes = []int{req.Season0EpisodeOverride}
				} else {
					scrapeParsed.Episodes = nil
				}
			}
			s.scraper.Scrape(ctx, settings, proxy, destFull, showRoot, rec.TMDB, scrapeParsed)
		}
		histSeason := rec.Parsed.Season
		histEpisode := rec.Parsed.EpisodeRangeString()
		if isSpecial {
			zero := 0
			histSeason = &zero
			if req.Season0EpisodeOverride > 0 {
				histEpisode = fmt.Sprintf("S00E%02d", req.Season0EpisodeOverride)
			} else {
				histEpisode = "Specials"
			}
		}
		s.markUnmatchedResolved(ctx, filePath)
		s.insertHistory(ctx, HistoryRecord{
			SourcePath: filePath,
			DestPath:   destFull,
			Mode:       mode,
			MediaType:  string(rec.MediaType),
			TMDBID:     rec.TMDB.ID,
			Title:      rec.TMDB.Title,
			Year:       rec.TMDB.Year,
			Category:   category,
			Season:     histSeason,
			Episode:    histEpisode,
			SizeBytes:  sizeBytes,
			Status:     "success",
			Message:    "整理完成 (" + rec.Method + ")",
		})
	}

	return buildResult("success", "整理完成")
}

func resolveTargetDir(explicit string, settings Settings, mtype recognizer.MediaType) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	switch mtype {
	case recognizer.MediaTypeMovie:
		return strings.TrimSpace(settings.MovieTargetDir)
	case recognizer.MediaTypeAnime:
		return firstNonEmpty(settings.AnimeTargetDir, settings.TVTargetDir)
	default:
		return strings.TrimSpace(settings.TVTargetDir)
	}
}

func accumulateReport(r *BatchTransferReport, status string) {
	switch status {
	case "success":
		r.Succeeded++
	case "skipped":
		r.Skipped++
	case "unmatched":
		r.Unmatched++
	case "failed":
		r.Failed++
	}
}

// IsSourceSucceeded reports whether sourcePath already has a successful transfer record.
func (s *Service) IsSourceSucceeded(ctx context.Context, sourcePath string) bool {
	if s.db == nil {
		return false
	}
	var c int
	_ = s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(1) FROM transfer_history WHERE source_path = ? AND status = 'success'`, sourcePath).Scan(&c)
	return c > 0
}

func (s *Service) insertHistory(ctx context.Context, rec HistoryRecord) {
	if s.db == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var seasonVal any
	if rec.Season != nil {
		seasonVal = *rec.Season
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := s.db.SQL().ExecContext(dbCtx, `
		INSERT INTO transfer_history
		(source_path, dest_path, mode, media_type, tmdb_id, title, year, category, season, episode, size_bytes, status, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.SourcePath, rec.DestPath, string(rec.Mode), rec.MediaType, rec.TMDBID, rec.Title, rec.Year, rec.Category, seasonVal, rec.Episode, rec.SizeBytes, rec.Status, rec.Message, now)
	if err != nil {
		slog.Warn("insert transfer_history failed", "err", err)
		return
	}
	if settings, sErr := s.GetSettings(dbCtx); sErr == nil && settings.HistoryMaxRecords != nil && *settings.HistoryMaxRecords > 0 {
		s.pruneHistory(dbCtx, *settings.HistoryMaxRecords)
	}
}

func (s *Service) pruneHistory(ctx context.Context, maxRecords int) {
	if s.db == nil || maxRecords <= 0 {
		return
	}
	_, _ = s.db.SQL().ExecContext(ctx, `
		DELETE FROM transfer_history
		WHERE id NOT IN (SELECT id FROM transfer_history ORDER BY id DESC LIMIT ?)`, maxRecords)
}

// ListHistory queries transfer_history with optional search keyword and limit.
func (s *Service) ListHistory(ctx context.Context, query string, limit int) ([]HistoryRecord, int, error) {
	return s.ListHistoryPage(ctx, query, limit, 0)
}

// ListHistoryPage queries transfer_history with optional search keyword, page limit, and offset.
func (s *Service) ListHistoryPage(ctx context.Context, query string, limit, offset int) ([]HistoryRecord, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	where := ""
	var args []any
	q := strings.TrimSpace(query)
	if q != "" {
		where = ` WHERE source_path LIKE ? OR dest_path LIKE ? OR title LIKE ?`
		pat := "%" + q + "%"
		args = append(args, pat, pat, pat)
	}
	if err := s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(1) FROM transfer_history`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	argsWithPage := append(args, limit, offset)
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, source_path, dest_path, mode, media_type, tmdb_id, title, year, category, season, episode, size_bytes, status, message, created_at
		FROM transfer_history`+where+` ORDER BY id DESC LIMIT ? OFFSET ?
	`, argsWithPage...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	var out []HistoryRecord
	for rows.Next() {
		var r HistoryRecord
		var modeStr string
		var season sql.NullInt64
		if err := rows.Scan(&r.ID, &r.SourcePath, &r.DestPath, &modeStr, &r.MediaType, &r.TMDBID, &r.Title, &r.Year, &r.Category, &season, &r.Episode, &r.SizeBytes, &r.Status, &r.Message, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		r.Mode = Mode(modeStr)
		if season.Valid {
			sv := int(season.Int64)
			r.Season = &sv
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// DeleteHistory deletes one transfer history record by ID.
func (s *Service) DeleteHistory(ctx context.Context, id int64) error {
	res, err := s.db.SQL().ExecContext(ctx, `DELETE FROM transfer_history WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ClearHistory empties transfer_history.
func (s *Service) ClearHistory(ctx context.Context) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM transfer_history`)
	return err
}

func (s *Service) upsertUnmatched(ctx context.Context, sourcePath, targetDir string, mode Mode, reason string, sizeBytes int64) {
	if s.db == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.db.SQL().ExecContext(ctx, `
		INSERT INTO unmatched_items (source_path, target_dir, mode, reason, size_bytes, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'pending', ?, ?)
		ON CONFLICT(source_path) DO UPDATE SET
			target_dir = excluded.target_dir,
			mode = excluded.mode,
			reason = excluded.reason,
			size_bytes = excluded.size_bytes,
			status = 'pending',
			updated_at = excluded.updated_at
	`, sourcePath, targetDir, string(mode), reason, sizeBytes, now, now)
}

func (s *Service) markUnmatchedResolved(ctx context.Context, sourcePath string) {
	if s.db == nil {
		return
	}
	_, _ = s.db.SQL().ExecContext(ctx, `UPDATE unmatched_items SET status = 'resolved', updated_at = ? WHERE source_path = ?`, time.Now().UTC().Format(time.RFC3339), sourcePath)
}

// ListUnmatched returns pending (or all) unmatched media items.
func (s *Service) ListUnmatched(ctx context.Context, includeResolved bool) ([]UnmatchedRecord, error) {
	q := `SELECT id, source_path, target_dir, mode, reason, size_bytes, status, created_at, updated_at FROM unmatched_items`
	if !includeResolved {
		q += ` WHERE status = 'pending'`
	}
	q += ` ORDER BY updated_at DESC`
	rows, err := s.db.SQL().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []UnmatchedRecord
	for rows.Next() {
		var r UnmatchedRecord
		var modeStr string
		if err := rows.Scan(&r.ID, &r.SourcePath, &r.TargetDir, &modeStr, &r.Reason, &r.SizeBytes, &r.Status, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Mode = Mode(modeStr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ResolveUnmatched manually runs transfer for an unmatched record with an explicit TMDB ID.
func (s *Service) ResolveUnmatched(ctx context.Context, id int64, tmdbID int, mtype recognizer.MediaType, seasonOverride *int, targetDir string, mode Mode) (BatchTransferReport, error) {
	var rec UnmatchedRecord
	var modeStr string
	err := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, source_path, target_dir, mode, reason, size_bytes, status, created_at, updated_at
		FROM unmatched_items WHERE id = ?
	`, id).Scan(&rec.ID, &rec.SourcePath, &rec.TargetDir, &modeStr, &rec.Reason, &rec.SizeBytes, &rec.Status, &rec.CreatedAt, &rec.UpdatedAt)
	if err != nil {
		return BatchTransferReport{}, err
	}
	rec.Mode = Mode(modeStr)
	useMode := mode
	if useMode == "" {
		useMode = rec.Mode
	}
	useTarget := strings.TrimSpace(targetDir)
	if useTarget == "" {
		useTarget = rec.TargetDir
	}
	zero := 0
	return s.TransferPath(ctx, TransferRequest{
		SourcePath:     rec.SourcePath,
		TargetDir:      useTarget,
		Mode:           useMode,
		TMDBID:         tmdbID,
		MediaType:      mtype,
		SeasonOverride: seasonOverride,
		MinSizeMB:      &zero,
	})
}

// UpdateUnmatchedStatus marks an unmatched item ignored or deletes it.
func (s *Service) UpdateUnmatchedStatus(ctx context.Context, id int64, status string) error {
	if status == "delete" {
		_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM unmatched_items WHERE id = ?`, id)
		return err
	}
	res, err := s.db.SQL().ExecContext(ctx, `UPDATE unmatched_items SET status = ?, updated_at = ? WHERE id = ?`, status, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// ListSyncDirs returns configured monitored directories.
func (s *Service) ListSyncDirs(ctx context.Context) ([]SyncDir, error) {
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, source_dir, target_dir, unknown_dir, mode, rename_enabled, compatibility, enabled, note, created_at, updated_at
		FROM sync_dirs ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []SyncDir
	for rows.Next() {
		var d SyncDir
		var modeStr string
		var renameInt, compatInt, enabledInt int
		if err := rows.Scan(&d.ID, &d.SourceDir, &d.TargetDir, &d.UnknownDir, &modeStr, &renameInt, &compatInt, &enabledInt, &d.Note, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.Mode = NormalizeMode(Mode(modeStr))
		d.RenameEnabled = renameInt != 0
		d.Compatibility = compatInt != 0
		d.Enabled = enabledInt != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// CreateSyncDir inserts a new directory sync rule and reloads the watcher if running.
func (s *Service) CreateSyncDir(ctx context.Context, d SyncDir) (SyncDir, error) {
	d.SourceDir = strings.TrimSpace(d.SourceDir)
	d.TargetDir = strings.TrimSpace(d.TargetDir)
	d.UnknownDir = strings.TrimSpace(d.UnknownDir)
	d.Mode = NormalizeMode(d.Mode)
	if d.SourceDir == "" {
		return d, errors.New("源目录不能为空")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO sync_dirs (source_dir, target_dir, unknown_dir, mode, rename_enabled, compatibility, enabled, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, d.SourceDir, d.TargetDir, d.UnknownDir, string(d.Mode), boolToInt(d.RenameEnabled), boolToInt(d.Compatibility), boolToInt(d.Enabled), d.Note, now, now)
	if err != nil {
		return d, err
	}
	d.ID, _ = res.LastInsertId()
	d.CreatedAt = now
	d.UpdatedAt = now
	s.reloadWatcher()
	return d, nil
}

// UpdateSyncDir updates an existing sync rule and reloads the watcher.
func (s *Service) UpdateSyncDir(ctx context.Context, d SyncDir) (SyncDir, error) {
	d.SourceDir = strings.TrimSpace(d.SourceDir)
	d.TargetDir = strings.TrimSpace(d.TargetDir)
	d.UnknownDir = strings.TrimSpace(d.UnknownDir)
	d.Mode = NormalizeMode(d.Mode)
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.SQL().ExecContext(ctx, `
		UPDATE sync_dirs
		SET source_dir = ?, target_dir = ?, unknown_dir = ?, mode = ?, rename_enabled = ?, compatibility = ?, enabled = ?, note = ?, updated_at = ?
		WHERE id = ?
	`, d.SourceDir, d.TargetDir, d.UnknownDir, string(d.Mode), boolToInt(d.RenameEnabled), boolToInt(d.Compatibility), boolToInt(d.Enabled), d.Note, now, d.ID)
	if err != nil {
		return d, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return d, sql.ErrNoRows
	}
	d.UpdatedAt = now
	s.reloadWatcher()
	return d, nil
}

// DeleteSyncDir removes a sync rule and reloads the watcher.
func (s *Service) DeleteSyncDir(ctx context.Context, id int64) error {
	res, err := s.db.SQL().ExecContext(ctx, `DELETE FROM sync_dirs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	s.reloadWatcher()
	return nil
}

// RunSyncDir scans one sync rule (or all enabled rules when id == 0) immediately.
func (s *Service) RunSyncDir(ctx context.Context, id int64) (BatchTransferReport, error) {
	dirs, err := s.ListSyncDirs(ctx)
	if err != nil {
		return BatchTransferReport{}, err
	}
	var merged BatchTransferReport
	ranAny := false
	for _, d := range dirs {
		if id > 0 && d.ID != id {
			continue
		}
		if id == 0 && !d.Enabled {
			continue
		}
		ranAny = true
		renameFlag := d.RenameEnabled
		rep, err := s.TransferPath(ctx, TransferRequest{
			SourcePath:    d.SourceDir,
			TargetDir:     d.TargetDir,
			UnknownDir:    d.UnknownDir,
			Mode:          d.Mode,
			RenameEnabled: &renameFlag,
		})
		if err != nil {
			merged.Failed++
			merged.Items = append(merged.Items, TransferItemResult{
				SourcePath: d.SourceDir,
				Status:     "failed",
				Message:    err.Error(),
			})
			continue
		}
		merged.TotalFiles += rep.TotalFiles
		merged.Succeeded += rep.Succeeded
		merged.Skipped += rep.Skipped
		merged.Unmatched += rep.Unmatched
		merged.Failed += rep.Failed
		merged.Items = append(merged.Items, rep.Items...)
	}
	if id > 0 && !ranAny {
		return merged, sql.ErrNoRows
	}
	return merged, nil
}

func buildRecognitionInput(filePath, rootDir string) string {
	fp := strings.TrimSpace(filePath)
	root := strings.TrimSpace(rootDir)
	if fp == "" {
		return ""
	}
	if root != "" {
		if rel, err := filepath.Rel(root, fp); err == nil {
			slash := filepath.ToSlash(rel)
			if slash != "" && slash != "." && !strings.HasPrefix(slash, "../") && slash != ".." {
				return recognizer.SanitizeAIInput(slash)
			}
		}
	}
	return recognizer.SanitizeAIInput(fp)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstNonZeroInt(vals ...int) int {
	for _, v := range vals {
		if v != 0 {
			return v
		}
	}
	return 0
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
