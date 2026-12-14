package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite database connection configured in WAL mode.
type DB struct {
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
}

// Open initializes SQLite in WAL mode at <dataDir>/nastool.db and runs pending migrations.
func Open(dataDir string) (*DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "nastool.db")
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

	d := &DB{sql: sqlDB, path: dbPath}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// SQL exposes the underlying *sql.DB handle for package queries.
func (d *DB) SQL() *sql.DB {
	return d.sql
}

// Path returns the filesystem path to the main SQLite database file.
func (d *DB) Path() string {
	return d.path
}

// Close closes the database connection.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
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
