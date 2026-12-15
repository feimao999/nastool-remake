package recognizer

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	configKeyTransferSettings  = "transfer.settings"
	defaultTMDBCacheExpireDays = 10
)

// TMDBCacheEntry represents one persisted title -> TMDB mapping row in tmdb_cache.
type TMDBCacheEntry struct {
	CacheKey      string    `json:"cacheKey"`
	DisplayName   string    `json:"displayName"`
	MediaType     MediaType `json:"mediaType"`
	TMDBID        int       `json:"tmdbId"`
	Title         string    `json:"title"`
	OriginalTitle string    `json:"originalTitle"`
	Year          string    `json:"year"`
	PosterPath    string    `json:"posterPath"`
	BackdropPath  string    `json:"backdropPath"`
	Source        string    `json:"source"`
	ExpiresAt     string    `json:"expiresAt"`
	CreatedAt     string    `json:"createdAt"`
	UpdatedAt     string    `json:"updatedAt"`
}

// TMDBCachePolicy controls persistent TMDB cache expiration (rolling TTL).
type TMDBCachePolicy struct {
	ExpireEnabled bool
	ExpireDays    int
}

type transferSettingsSlice struct {
	TMDBKey                string `json:"tmdbKey"`
	TMDBCacheExpireEnabled *bool  `json:"tmdbCacheExpireEnabled"`
	TMDBCacheExpireDays    int    `json:"tmdbCacheExpireDays"`
}

// LoadTMDBCachePolicy loads expiration policy from transfer.settings (default enabled, 10 days).
func (s *Service) LoadTMDBCachePolicy(ctx context.Context) TMDBCachePolicy {
	policy := TMDBCachePolicy{
		ExpireEnabled: true,
		ExpireDays:    defaultTMDBCacheExpireDays,
	}
	if s.db == nil {
		return policy
	}
	var slice transferSettingsSlice
	if ok, _ := s.db.GetConfig(ctx, configKeyTransferSettings, &slice); ok {
		if slice.TMDBCacheExpireEnabled != nil {
			policy.ExpireEnabled = *slice.TMDBCacheExpireEnabled
		}
		if slice.TMDBCacheExpireDays > 0 {
			policy.ExpireDays = slice.TMDBCacheExpireDays
		}
	}
	if policy.ExpireDays < 1 {
		policy.ExpireDays = 1
	}
	if policy.ExpireDays > 365 {
		policy.ExpireDays = 365
	}
	return policy
}

// BuildTMDBCacheKey constructs a stable lookup key and readable display name from ParsedMeta.
func BuildTMDBCacheKey(parsed ParsedMeta) (cacheKey, displayName string) {
	base := ""
	if len(parsed.SearchQueries) > 0 {
		base = strings.TrimSpace(parsed.SearchQueries[0])
	}
	if base == "" {
		base = strings.TrimSpace(parsed.Title)
	}
	if base == "" {
		return "", ""
	}
	typeTag := "电视剧"
	if parsed.Type == MediaTypeMovie {
		typeTag = "电影"
	}
	year := strings.TrimSpace(parsed.Year)
	norm := strings.ToLower(strings.Join(strings.Fields(base), " "))
	cacheKey = fmt.Sprintf("[%s]%s-%s", typeTag, norm, year)
	displayName = base
	if year != "" {
		displayName = fmt.Sprintf("%s (%s)", base, year)
	}
	return cacheKey, displayName
}

// LookupTMDBCache fetches a persisted TMDB cache entry, enforcing rolling expiration if enabled.
func (s *Service) LookupTMDBCache(ctx context.Context, cacheKey string) (*TMDBCacheEntry, bool) {
	if s.db == nil || strings.TrimSpace(cacheKey) == "" {
		return nil, false
	}
	row := s.db.SQL().QueryRowContext(ctx, `
SELECT cache_key, display_name, media_type, tmdb_id, title, original_title, year,
       poster_path, backdrop_path, source, expires_at, created_at, updated_at
FROM tmdb_cache WHERE cache_key = ?`, cacheKey)

	var entry TMDBCacheEntry
	var mtype string
	err := row.Scan(
		&entry.CacheKey, &entry.DisplayName, &mtype, &entry.TMDBID,
		&entry.Title, &entry.OriginalTitle, &entry.Year,
		&entry.PosterPath, &entry.BackdropPath, &entry.Source,
		&entry.ExpiresAt, &entry.CreatedAt, &entry.UpdatedAt,
	)
	if err != nil {
		if err != sql.ErrNoRows {
			return nil, false
		}
		return nil, false
	}
	entry.MediaType = MediaType(mtype)
	if entry.TMDBID <= 0 {
		return nil, false
	}

	policy := s.LoadTMDBCachePolicy(ctx)
	now := time.Now().UTC()
	if policy.ExpireEnabled && strings.TrimSpace(entry.ExpiresAt) != "" {
		if exp, perr := time.Parse(time.RFC3339, entry.ExpiresAt); perr == nil && now.After(exp) {
			_ = s.DeleteTMDBCache(ctx, cacheKey)
			return nil, false
		}
	}

	// Rolling TTL refresh on hit (like legacy MetaHelper).
	nextExp := ""
	if policy.ExpireEnabled {
		nextExp = now.Add(time.Duration(policy.ExpireDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	nowStr := now.Format(time.RFC3339)
	_, _ = s.db.SQL().ExecContext(ctx,
		`UPDATE tmdb_cache SET expires_at = ?, updated_at = ? WHERE cache_key = ?`,
		nextExp, nowStr, cacheKey,
	)
	entry.ExpiresAt = nextExp
	entry.UpdatedAt = nowStr
	return &entry, true
}

// SaveTMDBCache upserts a recognized media entry into tmdb_cache.
func (s *Service) SaveTMDBCache(ctx context.Context, parsed ParsedMeta, info *TMDBInfo, source string) {
	if s.db == nil || info == nil || info.ID <= 0 {
		return
	}
	cacheKey, displayName := BuildTMDBCacheKey(parsed)
	if cacheKey == "" {
		return
	}
	policy := s.LoadTMDBCachePolicy(ctx)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	expStr := ""
	if policy.ExpireEnabled {
		expStr = now.Add(time.Duration(policy.ExpireDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	mtype := info.Type
	if mtype == "" {
		mtype = MediaTypeTV
	}
	if source == "" {
		source = "tmdb"
	}

	_, _ = s.db.SQL().ExecContext(ctx, `
INSERT INTO tmdb_cache (
	cache_key, display_name, media_type, tmdb_id, title, original_title, year,
	poster_path, backdrop_path, source, expires_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(cache_key) DO UPDATE SET
	display_name = excluded.display_name,
	media_type = excluded.media_type,
	tmdb_id = excluded.tmdb_id,
	title = excluded.title,
	original_title = excluded.original_title,
	year = excluded.year,
	poster_path = excluded.poster_path,
	backdrop_path = excluded.backdrop_path,
	source = excluded.source,
	expires_at = excluded.expires_at,
	updated_at = excluded.updated_at
`,
		cacheKey, displayName, string(mtype), info.ID, info.Title, info.OriginalTitle, info.Year,
		info.PosterPath, info.BackdropPath, source, expStr, nowStr, nowStr,
	)
}

// ListTMDBCache lists persisted TMDB cache entries with search and pagination.
func (s *Service) ListTMDBCache(ctx context.Context, search string, page, pageSize int) ([]TMDBCacheEntry, int, error) {
	if s.db == nil {
		return nil, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 30
	}

	// Clean expired rows proactively when expiration is enabled.
	policy := s.LoadTMDBCachePolicy(ctx)
	if policy.ExpireEnabled {
		nowStr := time.Now().UTC().Format(time.RFC3339)
		_, _ = s.db.SQL().ExecContext(ctx, `DELETE FROM tmdb_cache WHERE expires_at != '' AND expires_at < ?`, nowStr)
	}

	where := "WHERE tmdb_id > 0"
	var args []any
	q := strings.TrimSpace(search)
	if q != "" {
		like := "%" + q + "%"
		where += " AND (cache_key LIKE ? OR display_name LIKE ? OR title LIKE ? OR original_title LIKE ? OR CAST(tmdb_id AS TEXT) LIKE ?)"
		args = append(args, like, like, like, like, like)
	}

	var total int
	countSQL := "SELECT COUNT(1) FROM tmdb_cache " + where
	if err := s.db.SQL().QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	listSQL := `
SELECT cache_key, display_name, media_type, tmdb_id, title, original_title, year,
       poster_path, backdrop_path, source, expires_at, created_at, updated_at
FROM tmdb_cache ` + where + ` ORDER BY updated_at DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), pageSize, offset)

	rows, err := s.db.SQL().QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]TMDBCacheEntry, 0, pageSize)
	for rows.Next() {
		var e TMDBCacheEntry
		var mtype string
		if err := rows.Scan(
			&e.CacheKey, &e.DisplayName, &mtype, &e.TMDBID,
			&e.Title, &e.OriginalTitle, &e.Year,
			&e.PosterPath, &e.BackdropPath, &e.Source,
			&e.ExpiresAt, &e.CreatedAt, &e.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		e.MediaType = MediaType(mtype)
		items = append(items, e)
	}
	return items, total, rows.Err()
}

// UpdateTMDBCacheTitle updates the display title stored for a cache entry and refreshes its TTL.
func (s *Service) UpdateTMDBCacheTitle(ctx context.Context, cacheKey, title string) error {
	if s.db == nil {
		return nil
	}
	cacheKey = strings.TrimSpace(cacheKey)
	title = strings.TrimSpace(title)
	if cacheKey == "" || title == "" {
		return fmt.Errorf("缓存键和标题不能为空")
	}
	policy := s.LoadTMDBCachePolicy(ctx)
	now := time.Now().UTC()
	expStr := ""
	if policy.ExpireEnabled {
		expStr = now.Add(time.Duration(policy.ExpireDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	res, err := s.db.SQL().ExecContext(ctx,
		`UPDATE tmdb_cache SET title = ?, expires_at = ?, updated_at = ? WHERE cache_key = ?`,
		title, expStr, now.Format(time.RFC3339), cacheKey,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("未找到对应的 TMDB 缓存记录")
	}
	return nil
}

// DeleteTMDBCache removes a single persistent TMDB cache entry.
func (s *Service) DeleteTMDBCache(ctx context.Context, cacheKey string) error {
	if s.db == nil || strings.TrimSpace(cacheKey) == "" {
		return nil
	}
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM tmdb_cache WHERE cache_key = ?`, strings.TrimSpace(cacheKey))
	return err
}

// ClearTMDBCache wipes all persistent TMDB cache rows plus in-memory TMDB & Tavily caches.
func (s *Service) ClearTMDBCache(ctx context.Context) error {
	if s.tmdb != nil {
		s.tmdb.ClearCache()
	}
	if s.ai != nil {
		s.ai.ClearTavilyCache()
	}
	if s.db == nil {
		return nil
	}
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM tmdb_cache`)
	return err
}
