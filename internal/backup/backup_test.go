package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/feimao999/nastool-remake/internal/db"
)

func seedSampleDB(t *testing.T, database *db.DB) {
	t.Helper()
	ctx := context.Background()
	if err := database.SetConfig(ctx, "system.basic", map[string]string{"siteTitle": "MyNAS"}); err != nil {
		t.Fatalf("set config: %v", err)
	}
	_, err := database.SQL().ExecContext(ctx, `
		INSERT INTO admin_account (id, username, password_hash, api_key, created_at, updated_at)
		VALUES (1, 'admin', 'hash', 'key1', '2026-01-01', '2026-01-01')`)
	if err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	_, err = database.SQL().ExecContext(ctx, `
		INSERT INTO transfer_history (source_path, dest_path, mode, status, created_at)
		VALUES ('/dl/a.mkv', '/media/a.mkv', 'link', 'success', '2026-01-01')`)
	if err != nil {
		t.Fatalf("insert history: %v", err)
	}
}

func TestCreateBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(dir)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	seedSampleDB(t, database)

	ctx := context.Background()
	svc := NewService(database, "0.1.0-test", nil)

	// 1. Export without history -> backup DB has 0 transfer_history rows, live DB still has 1.
	cfgZip := filepath.Join(t.TempDir(), "config_only.zip")
	if err := svc.CreateBackupZip(ctx, false, cfgZip); err != nil {
		t.Fatalf("create config-only backup: %v", err)
	}
	var liveHist int
	_ = database.SQL().QueryRowContext(ctx, `SELECT COUNT(1) FROM transfer_history`).Scan(&liveHist)
	if liveHist != 1 {
		t.Fatalf("live db should preserve history, got %d", liveHist)
	}

	// Verify exported zip has 0 history rows & contains manifest + nastool.db
	zr, err := zip.OpenReader(cfgZip)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	var exportedDBBytes []byte
	for _, f := range zr.File {
		if f.Name == backupDBFilename {
			rc, _ := f.Open()
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			exportedDBBytes = buf.Bytes()
		}
	}
	_ = zr.Close()
	if len(exportedDBBytes) == 0 {
		t.Fatalf("expected nastool.db inside backup zip")
	}
	inspectDBPath := filepath.Join(t.TempDir(), "inspect.db")
	_ = os.WriteFile(inspectDBPath, exportedDBBytes, 0o600)
	conn, _ := sql.Open("sqlite", inspectDBPath)
	var prunedHist, keptSys int
	_ = conn.QueryRow(`SELECT COUNT(1) FROM transfer_history`).Scan(&prunedHist)
	_ = conn.QueryRow(`SELECT COUNT(1) FROM system_config WHERE key='system.basic'`).Scan(&keptSys)
	_ = conn.Close()
	if prunedHist != 0 || keptSys != 1 {
		t.Fatalf("expected prunedHist=0 keptSys=1, got hist=%d sys=%d", prunedHist, keptSys)
	}

	// 2. Full backup -> mutate DB -> Restore -> verify restored value + pre-restore snapshot created!
	fullZip := filepath.Join(t.TempDir(), "full.zip")
	if err := svc.CreateBackupZip(ctx, true, fullZip); err != nil {
		t.Fatalf("create full backup: %v", err)
	}
	_ = database.SetConfig(ctx, "system.basic", map[string]string{"siteTitle": "MutatedTitle"})

	f, err := os.Open(fullZip)
	if err != nil {
		t.Fatalf("open full zip: %v", err)
	}
	st, _ := f.Stat()
	res, err := svc.RestoreFromZip(ctx, f, st.Size())
	_ = f.Close()
	if err != nil {
		t.Fatalf("restore backup failed: %v", err)
	}
	if res.SnapshotFile == "" {
		t.Fatalf("expected pre-restore snapshot filename")
	}
	snaps, err := svc.ListSnapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatalf("expected 1 pre-restore snapshot on disk, got %v err=%v", snaps, err)
	}

	var restoredCfg map[string]string
	_, _ = database.GetConfig(ctx, "system.basic", &restoredCfg)
	if restoredCfg["siteTitle"] != "MyNAS" {
		t.Fatalf("expected restored siteTitle MyNAS, got %v", restoredCfg)
	}
}

func TestRestoreRejectsZipSlipAndInvalidZip(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	svc := NewService(database, "0.1.0", nil)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../../evil.txt")
	_, _ = w.Write([]byte("pwn"))
	_ = zw.Close()

	_, err = svc.RestoreFromZip(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err == nil || !strings.Contains(err.Error(), "越界") && !strings.Contains(err.Error(), "非法") {
		t.Fatalf("expected zip slip rejection, got %v", err)
	}
}
