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
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

const configKeyTransferSettings = "transfer.settings"

// Service coordinates media recognition, file transfer, NFO scraping, history/unmatched queues, and sync dirs.
type Service struct {
	db      *db.DB
	rec     *recognizer.Service
	media   *media.Service
	scraper *Scraper

	mu       sync.Mutex
	watcher  *Watcher
	notifyFn func(ctx context.Context, event, title, text string)
}

// SetNotifier registers an optional notification callback for transfer completions.
func (s *Service) SetNotifier(fn func(ctx context.Context, event, title, text string)) {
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
	_, err := s.db.GetConfig(ctx, configKeyTransferSettings, &cfg)
	if cfg.DefaultMode == "" {
		cfg.DefaultMode = ModeLink
	} else {
		cfg.DefaultMode = NormalizeMode(cfg.DefaultMode)
	}
	if cfg.OverwriteMode == "" {
		cfg.OverwriteMode = OverwriteSize
	}
	if strings.TrimSpace(cfg.MovieFormat) == "" {
		cfg.MovieFormat = DefaultMovieFormat
	}
	if strings.TrimSpace(cfg.TVFormat) == "" {
		cfg.TVFormat = DefaultTVFormat
	}
	return cfg, err
}

// SaveSettings validates and stores transfer settings.
func (s *Service) SaveSettings(ctx context.Context, next Settings) (Settings, error) {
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
	if err := s.db.SetConfig(ctx, configKeyTransferSettings, next); err != nil {
		return next, err
	}
	return next, nil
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
		if report.Succeeded > 0 && settings.RefreshMediaServer && s.media != nil {
			_ = s.media.RefreshLibrary(ctx)
		}
		return report, nil
	}

	// Directory collection walk
	var allRelFiles []string
	var videoFiles []string
	var skippedPeripherals []string
	err = filepath.WalkDir(srcPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(srcPath, p)
		allRelFiles = append(allRelFiles, filepath.ToSlash(rel))
		if !IsMediaFile(p) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if minBytes > 0 && fi.Size() < minBytes && renameEnabled {
			skippedPeripherals = append(skippedPeripherals, filepath.ToSlash(rel))
			return nil
		}
		if renameEnabled && IsPeripheralExtra(p) {
			skippedPeripherals = append(skippedPeripherals, filepath.ToSlash(rel))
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
				parsedItems = append(parsedItems, recognizer.ParseFilename(vf, words))
			}
			req.BatchStats = recognizer.BuildBatchSeasonStats(parsedItems)
		}
	}
	var transferredSummaryLines []string
	var primaryRoot string
	var showTitle string

	for _, vf := range videoFiles {
		fi, _ := os.Stat(vf)
		var sz int64
		if fi != nil {
			sz = fi.Size()
		}
		item := s.transferSingleFile(ctx, settings, vf, srcPath, sz, req, mode, renameEnabled, true)
		report.Items = append(report.Items, item)
		accumulateReport(&report, item.Status)
		if item.Status == "success" {
			relSrc, _ := filepath.Rel(srcPath, vf)
			transferredSummaryLines = append(transferredSummaryLines, fmt.Sprintf("%s -> %s", filepath.ToSlash(relSrc), filepath.Base(item.DestPath)))
			if primaryRoot == "" && item.DestPath != "" {
				// Show root is two levels up for `{show}/Season {n}/{file}` or one up for `{movie}/{file}`.
				parent := filepath.Dir(item.DestPath)
				if strings.HasPrefix(strings.ToLower(filepath.Base(parent)), "season") || strings.EqualFold(filepath.Base(parent), "specials") {
					primaryRoot = filepath.Dir(parent)
				} else {
					primaryRoot = parent
				}
				showTitle = item.Title
			}
		}
	}

	if settings.CollectionGuideTxt && renameEnabled && len(transferredSummaryLines) >= 2 && primaryRoot != "" {
		aiCfg, _ := s.rec.GetAIConfig(ctx)
		_, proxy := s.rec.LoadTMDBAndProxy(ctx)
		if guidePath := MaybeWriteCollectionGuide(ctx, s.rec.AI(), aiCfg, proxy, srcPath, primaryRoot, showTitle, allRelFiles, transferredSummaryLines, skippedPeripherals); guidePath != "" {
			report.GuideWritten = guidePath
		}
	}

	if report.Succeeded > 0 && settings.RefreshMediaServer && s.media != nil {
		_ = s.media.RefreshLibrary(ctx)
	}
	s.emitTransferNotice(ctx, report)
	return report, nil
}

func (s *Service) emitTransferNotice(ctx context.Context, report BatchTransferReport) {
	if report.Succeeded == 0 {
		return
	}
	s.mu.Lock()
	fn := s.notifyFn
	s.mu.Unlock()
	if fn == nil {
		return
	}
	var names []string
	for _, it := range report.Items {
		if it.Status == "success" && it.Title != "" && len(names) < 3 {
			names = append(names, filepath.Base(it.DestPath))
		}
	}
	summary := fmt.Sprintf("共处理 %d 个文件：成功 %d，失败 %d，未匹配 %d",
		report.TotalFiles, report.Succeeded, report.Failed, report.Unmatched)
	if len(names) > 0 {
		summary += "\n内容：" + strings.Join(names, "、")
	}
	go fn(context.Background(), "transfer", "媒体整理入库完成", summary)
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
		return TransferItemResult{SourcePath: filePath, DestPath: dst, Status: "success", Message: "同步完成"}
	}

	// Recognize file
	rec := s.rec.RecognizeWithBatch(ctx, filePath, req.TMDBID, req.MediaType, req.BatchStats)
	if req.SeasonOverride != nil {
		rec.Parsed.Season = req.SeasonOverride
		if rec.TMDB != nil {
			rec.TMDB.SeasonNumber = *req.SeasonOverride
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
	formatTpl := settings.MovieFormat
	if isTV {
		formatTpl = settings.TVFormat
	}
	relDestNoExt := FormatRelativeDest(formatTpl, rec.Parsed, rec.TMDB, isTV)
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

	if skipped {
		return TransferItemResult{
			SourcePath: filePath,
			DestPath:   destFull,
			Status:     "skipped",
			Message:    "目标文件已存在且符合跳过规则",
			Title:      rec.TMDB.Title,
			TMDBID:     rec.TMDB.ID,
			Category:   category,
		}
	}

	if transferred {
		TransferMatchingSubtitles(filePath, destFull, mode, settings.OverwriteMode)
		_, proxy := s.rec.LoadTMDBAndProxy(ctx)
		if settings.ScrapeNFO || settings.ScrapeImages {
			s.scraper.Scrape(ctx, settings, proxy, destFull, showRoot, rec.TMDB, rec.Parsed)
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
			Season:     rec.Parsed.Season,
			Episode:    rec.Parsed.EpisodeRangeString(),
			SizeBytes:  sizeBytes,
			Status:     "success",
			Message:    "整理完成 (" + rec.Method + ")",
		})
	}

	return TransferItemResult{
		SourcePath: filePath,
		DestPath:   destFull,
		Status:     "success",
		Message:    "整理完成",
		Title:      rec.TMDB.Title,
		TMDBID:     rec.TMDB.ID,
		Category:   category,
	}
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
	_, err := s.db.SQL().ExecContext(ctx, `
		INSERT INTO transfer_history
		(source_path, dest_path, mode, media_type, tmdb_id, title, year, category, season, episode, size_bytes, status, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.SourcePath, rec.DestPath, string(rec.Mode), rec.MediaType, rec.TMDBID, rec.Title, rec.Year, rec.Category, seasonVal, rec.Episode, rec.SizeBytes, rec.Status, rec.Message, now)
	if err != nil {
		slog.Warn("insert transfer_history failed", "err", err)
	}
}

// ListHistory queries transfer_history with optional search keyword and limit.
func (s *Service) ListHistory(ctx context.Context, query string, limit int) ([]HistoryRecord, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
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

	argsWithLimit := append(args, limit)
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, source_path, dest_path, mode, media_type, tmdb_id, title, year, category, season, episode, size_bytes, status, message, created_at
		FROM transfer_history`+where+` ORDER BY id DESC LIMIT ?
	`, argsWithLimit...)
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

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
