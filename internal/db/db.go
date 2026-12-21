package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite database connection configured in WAL mode.
type DB struct {
	mu   sync.Mutex
	sql  *sql.DB
	path string
}

type migration struct {
	version int
	name    string
	upSQL   string
}

var migrations = []migration{
	{
		version: 1,
		name:    "init_core_tables",
		upSQL: `
CREATE TABLE IF NOT EXISTS admin_account (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	username TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	api_key TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS system_config (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL UNIQUE,
	auth_method TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	ip_address TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS oidc_states (
	state TEXT PRIMARY KEY,
	flow_hash TEXT NOT NULL,
	nonce TEXT NOT NULL,
	code_verifier TEXT NOT NULL,
	mode TEXT NOT NULL,
	next_path TEXT NOT NULL DEFAULT '',
	redirect_uri TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oidc_states_expires ON oidc_states(expires_at);
`,
	},
	{
		version: 2,
		name:    "transfer_recognition_and_sync_tables",
		upSQL: `
CREATE TABLE IF NOT EXISTS transfer_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_path TEXT NOT NULL,
	dest_path TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL,
	media_type TEXT NOT NULL DEFAULT 'unknown',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	year TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	season INTEGER,
	episode TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_transfer_history_created ON transfer_history(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_transfer_history_source ON transfer_history(source_path);

CREATE TABLE IF NOT EXISTS unmatched_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_path TEXT NOT NULL UNIQUE,
	target_dir TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'link',
	reason TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'pending',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_unmatched_status ON unmatched_items(status);

CREATE TABLE IF NOT EXISTS sync_dirs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_dir TEXT NOT NULL,
	target_dir TEXT NOT NULL,
	unknown_dir TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'link',
	rename_enabled INTEGER NOT NULL DEFAULT 1,
	compatibility INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS custom_words (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	word_type INTEGER NOT NULL,
	pattern TEXT NOT NULL DEFAULT '',
	replacement TEXT NOT NULL DEFAULT '',
	front_re TEXT NOT NULL DEFAULT '',
	back_re TEXT NOT NULL DEFAULT '',
	offset_expr TEXT NOT NULL DEFAULT '',
	is_regex INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
`,
	},
	{
		version: 3,
		name:    "mikan_and_subscriptions",
		upSQL: `
CREATE TABLE IF NOT EXISTS mikan_subscriptions (
	id TEXT PRIMARY KEY,
	bangumi_id TEXT NOT NULL DEFAULT '',
	subgroup_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	raw_name TEXT NOT NULL DEFAULT '',
	subgroup_name TEXT NOT NULL DEFAULT '',
	rss_url TEXT NOT NULL,
	bangumi_url TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	year TEXT NOT NULL DEFAULT '',
	season INTEGER NOT NULL DEFAULT 1,
	poster_url TEXT NOT NULL DEFAULT '',
	backdrop_url TEXT NOT NULL DEFAULT '',
	overview TEXT NOT NULL DEFAULT '',
	air_weekday INTEGER NOT NULL DEFAULT -1,
	total_episodes INTEGER NOT NULL DEFAULT 0,
	manual_total_episodes INTEGER NOT NULL DEFAULT 0,
	tmdb_ep_check_count INTEGER NOT NULL DEFAULT 0,
	next_tmdb_ep_check_ts INTEGER NOT NULL DEFAULT 0,
	auto_complete INTEGER NOT NULL DEFAULT 1,
	disable_offset INTEGER NOT NULL DEFAULT 0,
	offset_value INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	interval_minutes INTEGER NOT NULL DEFAULT 120,
	quick_includes_json TEXT NOT NULL DEFAULT '[]',
	custom_include TEXT NOT NULL DEFAULT '',
	custom_exclude TEXT NOT NULL DEFAULT '',
	save_path TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	downloaded_enclosures_json TEXT NOT NULL DEFAULT '[]',
	downloaded_episodes_json TEXT NOT NULL DEFAULT '[]',
	episode_versions_json TEXT NOT NULL DEFAULT '{}',
	failed_enclosures_json TEXT NOT NULL DEFAULT '{}',
	download_count INTEGER NOT NULL DEFAULT 0,
	last_check_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mikan_sub_enabled ON mikan_subscriptions(enabled);
CREATE INDEX IF NOT EXISTS idx_mikan_sub_bangumi ON mikan_subscriptions(bangumi_id, subgroup_id);

CREATE TABLE IF NOT EXISTS mikan_history (
	id TEXT PRIMARY KEY,
	sub_id TEXT NOT NULL,
	bangumi_id TEXT NOT NULL DEFAULT '',
	subgroup_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	year TEXT NOT NULL DEFAULT '',
	season INTEGER NOT NULL DEFAULT 1,
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	subgroup_name TEXT NOT NULL DEFAULT '',
	rss_url TEXT NOT NULL DEFAULT '',
	bangumi_url TEXT NOT NULL DEFAULT '',
	poster_url TEXT NOT NULL DEFAULT '',
	overview TEXT NOT NULL DEFAULT '',
	total_episodes INTEGER NOT NULL DEFAULT 0,
	downloaded_count INTEGER NOT NULL DEFAULT 0,
	quick_includes_json TEXT NOT NULL DEFAULT '[]',
	custom_include TEXT NOT NULL DEFAULT '',
	custom_exclude TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_mikan_history_finished ON mikan_history(finished_at DESC);

CREATE TABLE IF NOT EXISTS media_subscriptions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	media_type TEXT NOT NULL,
	name TEXT NOT NULL,
	year TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 1,
	poster_url TEXT NOT NULL DEFAULT '',
	overview TEXT NOT NULL DEFAULT '',
	keyword TEXT NOT NULL DEFAULT '',
	include_rule TEXT NOT NULL DEFAULT '',
	exclude_rule TEXT NOT NULL DEFAULT '',
	min_size_mb INTEGER NOT NULL DEFAULT 0,
	max_size_mb INTEGER NOT NULL DEFAULT 0,
	total_episodes INTEGER NOT NULL DEFAULT 0,
	lack_episodes_json TEXT NOT NULL DEFAULT '[]',
	downloaded_episodes_json TEXT NOT NULL DEFAULT '[]',
	save_path TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	over_edition INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL DEFAULT 'R',
	note TEXT NOT NULL DEFAULT '',
	last_check_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_media_sub_type ON media_subscriptions(media_type, state);
CREATE INDEX IF NOT EXISTS idx_media_sub_tmdb ON media_subscriptions(tmdb_id, season);

CREATE TABLE IF NOT EXISTS rss_tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	rss_url TEXT NOT NULL,
	format TEXT NOT NULL DEFAULT 'xml',
	mode TEXT NOT NULL DEFAULT 'D',
	recognize_enabled INTEGER NOT NULL DEFAULT 1,
	include_rule TEXT NOT NULL DEFAULT '',
	exclude_rule TEXT NOT NULL DEFAULT '',
	min_size_mb INTEGER NOT NULL DEFAULT 0,
	max_size_mb INTEGER NOT NULL DEFAULT 0,
	interval_minutes INTEGER NOT NULL DEFAULT 120,
	save_path TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	use_proxy INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	last_run_at TEXT NOT NULL DEFAULT '',
	last_status TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS rss_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id INTEGER NOT NULL DEFAULT 0,
	task_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	enclosure TEXT NOT NULL,
	media_type TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 0,
	episode INTEGER NOT NULL DEFAULT 0,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'downloaded',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rss_history_enc ON rss_history(enclosure);
CREATE INDEX IF NOT EXISTS idx_rss_history_created ON rss_history(created_at DESC);
`,
	},
	{
		version: 4,
		name:    "notifications",
		upSQL: `
CREATE TABLE IF NOT EXISTS notification_channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	events_json TEXT NOT NULL DEFAULT '["download","transfer","subscribe","offline"]',
	config_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	channel_id TEXT NOT NULL DEFAULT '',
	channel_name TEXT NOT NULL DEFAULT '',
	channel_type TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'sent',
	error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_notification_logs_created ON notification_logs(created_at DESC);
`,
	},
	{
		version: 5,
		name:    "media_subscription_interval",
		upSQL: `
ALTER TABLE media_subscriptions ADD COLUMN interval_minutes INTEGER NOT NULL DEFAULT 120;
`,
	},
	{
		version: 6,
		name:    "subscription_downloader_id",
		upSQL: `
ALTER TABLE mikan_subscriptions ADD COLUMN downloader_id TEXT NOT NULL DEFAULT '';
ALTER TABLE media_subscriptions ADD COLUMN downloader_id TEXT NOT NULL DEFAULT '';
ALTER TABLE rss_tasks ADD COLUMN downloader_id TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 7,
		name:    "tmdb_persistent_cache",
		upSQL: `
CREATE TABLE IF NOT EXISTS tmdb_cache (
	cache_key TEXT PRIMARY KEY,
	display_name TEXT NOT NULL DEFAULT '',
	media_type TEXT NOT NULL DEFAULT 'tv',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL DEFAULT '',
	original_title TEXT NOT NULL DEFAULT '',
	year TEXT NOT NULL DEFAULT '',
	poster_path TEXT NOT NULL DEFAULT '',
	backdrop_path TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT 'tmdb',
	expires_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tmdb_cache_tmdb_id ON tmdb_cache(tmdb_id);
CREATE INDEX IF NOT EXISTS idx_tmdb_cache_updated ON tmdb_cache(updated_at DESC);
`,
	},
	{
		version: 8,
		name:    "mikan_hidden_and_offset_cache",
		upSQL: `
ALTER TABLE mikan_subscriptions ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mikan_subscriptions ADD COLUMN cached_ep_offset_json TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 9,
		name:    "media_subscriptions_mikan_parity",
		upSQL: `
ALTER TABLE media_subscriptions ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1;
ALTER TABLE media_subscriptions ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_subscriptions ADD COLUMN auto_complete INTEGER NOT NULL DEFAULT 1;
ALTER TABLE media_subscriptions ADD COLUMN quick_includes_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE media_subscriptions ADD COLUMN downloaded_enclosures_json TEXT NOT NULL DEFAULT '[]';
UPDATE media_subscriptions SET enabled = 0 WHERE state = 'paused';

CREATE TABLE IF NOT EXISTS media_subscribe_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sub_id INTEGER NOT NULL DEFAULT 0,
	media_type TEXT NOT NULL DEFAULT 'tv',
	name TEXT NOT NULL,
	year TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 1,
	poster_url TEXT NOT NULL DEFAULT '',
	overview TEXT NOT NULL DEFAULT '',
	total_episodes INTEGER NOT NULL DEFAULT 0,
	downloaded_count INTEGER NOT NULL DEFAULT 0,
	quick_includes_json TEXT NOT NULL DEFAULT '[]',
	include_rule TEXT NOT NULL DEFAULT '',
	exclude_rule TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_media_sub_history_finished ON media_subscribe_history(finished_at DESC);
`,
	},
	{
		version: 10,
		name:    "media_sub_subgroup_and_ep_checks",
		upSQL: `
ALTER TABLE media_subscriptions ADD COLUMN subgroup TEXT NOT NULL DEFAULT '';
ALTER TABLE media_subscriptions ADD COLUMN manual_total_episodes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_subscriptions ADD COLUMN tmdb_ep_check_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_subscriptions ADD COLUMN next_tmdb_ep_check_ts INTEGER NOT NULL DEFAULT 0;
`,
	},
	{
		version: 11,
		name:    "start_episode_and_download_hints",
		upSQL: `
ALTER TABLE mikan_subscriptions ADD COLUMN start_episode INTEGER NOT NULL DEFAULT 1;
ALTER TABLE media_subscriptions ADD COLUMN start_episode INTEGER NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS download_hints (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	info_hash TEXT NOT NULL DEFAULT '',
	title_norm TEXT NOT NULL DEFAULT '',
	title_raw TEXT NOT NULL DEFAULT '',
	enclosure TEXT NOT NULL DEFAULT '',
	source_type TEXT NOT NULL DEFAULT '',
	source_id TEXT NOT NULL DEFAULT '',
	media_type TEXT NOT NULL DEFAULT '',
	tmdb_id INTEGER NOT NULL DEFAULT 0,
	season INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_download_hints_hash ON download_hints(info_hash);
CREATE INDEX IF NOT EXISTS idx_download_hints_title ON download_hints(title_norm);
CREATE INDEX IF NOT EXISTS idx_download_hints_created ON download_hints(created_at DESC);
`,
	},
	{
		version: 12,
		name:    "rss_task_update_notifications",
		upSQL: `
ALTER TABLE rss_tasks ADD COLUMN notify_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rss_tasks ADD COLUMN notify_interval_days INTEGER NOT NULL DEFAULT 1;
ALTER TABLE rss_tasks ADD COLUMN seen_keys_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE rss_tasks ADD COLUMN pending_notify_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE rss_tasks ADD COLUMN last_notify_at TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 13,
		name:    "mikan_skip_no_episode",
		upSQL: `
ALTER TABLE mikan_subscriptions ADD COLUMN skip_no_episode INTEGER NOT NULL DEFAULT 1;
`,
	},
}

func openSQLite(dbPath string) (*sql.DB, error) {
	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single open connection avoids SQLITE_BUSY write contention in embedded SQLite.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := sqlDB.Exec(p); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}
	return sqlDB, nil
}

// Open initializes SQLite in WAL mode at <dataDir>/nastool.db and runs pending migrations.
func Open(dataDir string) (*DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "nastool.db")
	sqlDB, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}

	d := &DB{sql: sqlDB, path: dbPath}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	tightenDBPermissions(dbPath)
	return d, nil
}

func tightenDBPermissions(dbPath string) {
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			_ = os.Chmod(p, 0o600)
		}
	}
}

// SQL exposes the underlying *sql.DB handle for package queries.
func (d *DB) SQL() *sql.DB {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sql
}

// Path returns the filesystem path to the main SQLite database file.
func (d *DB) Path() string {
	return d.path
}

// DataDir returns the directory containing the SQLite database file.
func (d *DB) DataDir() string {
	return filepath.Dir(d.path)
}

// Close closes the database connection.
func (d *DB) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// BackupTo writes a transactionally consistent online snapshot to dstPath via VACUUM INTO.
func (d *DB) BackupTo(ctx context.Context, dstPath string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sql == nil {
		return errors.New("database is closed")
	}
	_ = os.Remove(dstPath)
	_, err := d.sql.ExecContext(ctx, `VACUUM INTO ?`, dstPath)
	return err
}

// RestoreFromSQLite replaces the live database file atomically with a validated SQLite backup file.
func (d *DB) RestoreFromSQLite(ctx context.Context, srcPath string) error {
	_ = ctx
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sql == nil {
		return errors.New("database is closed")
	}

	// Checkpoint and close active handle so Windows & POSIX file swaps never collide.
	_, _ = d.sql.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	if err := d.sql.Close(); err != nil {
		return fmt.Errorf("close db before restore: %w", err)
	}
	d.sql = nil

	_ = os.Remove(d.path + "-wal")
	_ = os.Remove(d.path + "-shm")

	stagePath := d.path + ".restoring"
	_ = os.Remove(stagePath)
	if err := copyDBFile(srcPath, stagePath); err != nil {
		// Attempt recovery reopen of existing DB before returning error.
		if reopened, rerr := openSQLite(d.path); rerr == nil {
			d.sql = reopened
		}
		return fmt.Errorf("stage backup db: %w", err)
	}
	if err := os.Rename(stagePath, d.path); err != nil {
		_ = os.Remove(stagePath)
		if reopened, rerr := openSQLite(d.path); rerr == nil {
			d.sql = reopened
		}
		return fmt.Errorf("replace db file: %w", err)
	}

	newSQL, err := openSQLite(d.path)
	if err != nil {
		return fmt.Errorf("reopen restored db: %w", err)
	}
	d.sql = newSQL
	if err := d.migrate(); err != nil {
		return fmt.Errorf("migrate restored db: %w", err)
	}
	return nil
}

func copyDBFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func (d *DB) migrate() error {
	_, err := d.sql.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	applied_at TEXT NOT NULL
);`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for _, m := range migrations {
		var count int
		if err := d.sql.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&count); err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if count > 0 {
			continue
		}

		tx, err := d.sql.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.upSQL); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("run migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}

// GetConfig reads a JSON-encoded setting from system_config into dst.
func (d *DB) GetConfig(ctx context.Context, key string, dst any) (bool, error) {
	var raw string
	err := d.sql.QueryRowContext(ctx, `SELECT value FROM system_config WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, err
	}
	return true, nil
}

// SetConfig writes a value as JSON into system_config.
func (d *DB) SetConfig(ctx context.Context, key string, val any) error {
	encoded, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = d.sql.ExecContext(
		ctx,
		`INSERT INTO system_config (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(encoded), time.Now().UTC().Format(time.RFC3339),
	)
	return err
}
