package backup

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/feimao999/nastool-remake/internal/db"
)

const (
	backupDBFilename      = "nastool.db"
	backupManifestFile    = "backup_manifest.json"
	maxBackupZipDBBytes   = 512 << 20 // 512 MiB
	maxKeptPreRestoreSnaps = 5
)

var historyTables = []string{
	"transfer_history",
	"unmatched_items",
	"mikan_history",
	"media_subscribe_history",
	"rss_history",
	"notification_logs",
	"sessions",
	"oidc_states",
}

var requiredCoreTables = []string{
	"admin_account",
	"system_config",
	"schema_migrations",
}

// Manifest records metadata embedded into each backup archive.
type Manifest struct {
	App            string `json:"app"`
	Version        string `json:"version"`
	IncludeHistory bool   `json:"includeHistory"`
	CreatedAt      string `json:"createdAt"`
}

// SnapshotInfo describes a saved backup snapshot file stored under <dataDir>/backups.
type SnapshotInfo struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	CreatedAt string `json:"createdAt"`
}

// Info summarizes database & server-side snapshot status for the Backup settings tab.
type Info struct {
	DBSizeBytes int64          `json:"dbSizeBytes"`
	BackupDir   string         `json:"backupDir"`
	Snapshots   []SnapshotInfo `json:"snapshots"`
}

// RestoreResult reports the outcome of a validated backup restoration.
type RestoreResult struct {
	SnapshotFile string `json:"snapshotFile,omitempty"`
	Message      string `json:"message"`
}

// Service provides online SQLite hot backups (optional history pruning) and verified ZIP restores.
type Service struct {
	db           *db.DB
	version      string
	afterRestore func()
}

// NewService creates a backup Service.
func NewService(database *db.DB, appVersion string, afterRestore func()) *Service {
	return &Service{
		db:           database,
		version:      appVersion,
		afterRestore: afterRestore,
	}
}

func (s *Service) backupDir() string {
	return filepath.Join(s.db.DataDir(), "backups")
}

// GetInfo reports current SQLite size and existing pre-restore snapshots.
func (s *Service) GetInfo(ctx context.Context) (Info, error) {
	_ = ctx
	var dbSize int64
	if st, err := os.Stat(s.db.Path()); err == nil {
		dbSize = st.Size()
	}
	snaps, err := s.ListSnapshots()
	if err != nil {
		return Info{}, err
	}
	return Info{
		DBSizeBytes: dbSize,
		BackupDir:   s.backupDir(),
		Snapshots:   snaps,
	}, nil
}

// ListSnapshots lists stored pre-restore snapshots sorted newest first.
func (s *Service) ListSnapshots() ([]SnapshotInfo, error) {
	dir := s.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SnapshotInfo{}, nil
		}
		return nil, err
	}
	var out []SnapshotInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, SnapshotInfo{
			Name:      e.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name > out[j].Name
	})
	return out, nil
}

// SnapshotPath resolves a safe file path inside <dataDir>/backups.
func (s *Service) SnapshotPath(name string) (string, error) {
	clean := filepath.Base(strings.TrimSpace(name))
	if clean == "" || clean == "." || clean == ".." || clean != name || !strings.HasSuffix(strings.ToLower(clean), ".zip") {
		return "", errors.New("无效的快照文件名")
	}
	p := filepath.Join(s.backupDir(), clean)
	if _, err := os.Stat(p); err != nil {
		return "", err
	}
	return p, nil
}

// DeleteSnapshot removes a stored snapshot by filename.
func (s *Service) DeleteSnapshot(name string) error {
	p, err := s.SnapshotPath(name)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// CreateBackupZip writes a consistent SQLite snapshot (with optional history pruning) into dstZipPath.
func (s *Service) CreateBackupZip(ctx context.Context, includeHistory bool, dstZipPath string) error {
	tmpDir, err := os.MkdirTemp("", "nastool-bk-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpDB := filepath.Join(tmpDir, backupDBFilename)
	if err := s.db.BackupTo(ctx, tmpDB); err != nil {
		return fmt.Errorf("在线备份数据库失败: %w", err)
	}

	if !includeHistory {
		if err := pruneHistoryTables(ctx, tmpDB); err != nil {
			return fmt.Errorf("精简历史记录失败: %w", err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dstZipPath), 0o755); err != nil {
		return err
	}

	zf, err := os.OpenFile(dstZipPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(zf)

	manifestBytes, _ := json.MarshalIndent(Manifest{
		App:            "nastool-remake",
		Version:        s.version,
		IncludeHistory: includeHistory,
		CreatedAt:      time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err := writeZipBytes(zw, backupManifestFile, manifestBytes); err != nil {
		_ = zw.Close()
		_ = zf.Close()
		return err
	}
	if err := writeZipFile(zw, backupDBFilename, tmpDB); err != nil {
		_ = zw.Close()
		_ = zf.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		_ = zf.Close()
		return err
	}
	return zf.Close()
}

// RestoreFromZip validates an uploaded backup ZIP (Zip Slip + SQLite integrity + core tables),
// automatically takes a pre-restore snapshot, and atomically restores the live database.
func (s *Service) RestoreFromZip(ctx context.Context, r io.ReaderAt, size int64) (RestoreResult, error) {
	if size <= 0 {
		return RestoreResult{}, errors.New("上传的备份文件为空")
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return RestoreResult{}, errors.New("上传的文件不是有效的 ZIP 压缩包")
	}
	if len(zr.File) == 0 {
		return RestoreResult{}, errors.New("备份压缩包为空")
	}

	var dbEntry *zip.File
	for _, f := range zr.File {
		name := f.Name
		if err := validateZipMemberPath(name); err != nil {
			return RestoreResult{}, err
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return RestoreResult{}, errors.New("备份包包含不安全的符号链接，已拒绝恢复")
		}
		if !f.FileInfo().IsDir() && strings.EqualFold(name, backupDBFilename) {
			dbEntry = f
		}
	}
	if dbEntry == nil {
		return RestoreResult{}, errors.New("压缩包内未找到有效的数据库文件（缺少 nastool.db），请确认上传的是 Nastool Remake 备份文件")
	}

	tmpDir, err := os.MkdirTemp("", "nastool-restore-*")
	if err != nil {
		return RestoreResult{}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	stagedDB := filepath.Join(tmpDir, backupDBFilename)
	if err := extractLimited(dbEntry, stagedDB, maxBackupZipDBBytes); err != nil {
		return RestoreResult{}, fmt.Errorf("解压数据库失败: %w", err)
	}

	if err := validateSQLiteBackup(ctx, stagedDB); err != nil {
		return RestoreResult{}, err
	}

	// Automatic pre-restore snapshot (matches legacy __restory_backup full_backup=True).
	snapName := fmt.Sprintf("bk_pre_restore_%s.zip", time.Now().Format("20060102150405"))
	snapPath := filepath.Join(s.backupDir(), snapName)
	if err := s.CreateBackupZip(ctx, true, snapPath); err != nil {
		return RestoreResult{}, fmt.Errorf("创建恢复前安全快照失败: %w", err)
	}
	s.pruneOldSnapshots(maxKeptPreRestoreSnaps)

	if err := s.db.RestoreFromSQLite(ctx, stagedDB); err != nil {
		return RestoreResult{SnapshotFile: snapName}, fmt.Errorf("替换数据库失败: %w", err)
	}
	if s.afterRestore != nil {
		s.afterRestore()
	}

	return RestoreResult{
		SnapshotFile: snapName,
		Message:      fmt.Sprintf("备份恢复成功（已自动留存恢复前快照：%s），配置与订阅已立即生效！", snapName),
	}, nil
}

func (s *Service) pruneOldSnapshots(keep int) {
	snaps, err := s.ListSnapshots()
	if err != nil || len(snaps) <= keep {
		return
	}
	for _, old := range snaps[keep:] {
		_ = os.Remove(filepath.Join(s.backupDir(), old.Name))
	}
}

func validateZipMemberPath(name string) error {
	if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) || strings.Contains(name, `\`) {
		return errors.New("备份包包含非法路径，已拒绝恢复")
	}
	clean := filepath.ToSlash(filepath.Clean(name))
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(name, "..") {
		return errors.New("备份包包含越界路径，已拒绝恢复")
	}
	if len(name) >= 2 && name[1] == ':' {
		return errors.New("备份包包含盘符路径，已拒绝恢复")
	}
	return nil
}

func extractLimited(f *zip.File, dstPath string, limit int64) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	n, err := io.Copy(out, io.LimitReader(rc, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("备份数据库体积超出安全限制")
	}
	return out.Close()
}

func validateSQLiteBackup(ctx context.Context, dbPath string) error {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return errors.New("备份数据库无法打开，文件可能已损坏")
	}
	defer func() { _ = conn.Close() }()

	var checkRes string
	if err := conn.QueryRowContext(ctx, `PRAGMA quick_check;`).Scan(&checkRes); err != nil || !strings.EqualFold(checkRes, "ok") {
		return errors.New("备份数据库完整性校验失败，已拒绝恢复")
	}

	for _, tbl := range requiredCoreTables {
		var name string
		err := conn.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, tbl).Scan(&name)
		if err != nil || name != tbl {
			return fmt.Errorf("备份数据库缺少核心表 (%s)，请确认这是 Nastool Remake 的备份文件", tbl)
		}
	}
	return nil
}

func pruneHistoryTables(ctx context.Context, dbPath string) error {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	for _, tbl := range historyTables {
		var exists string
		if err := conn.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, tbl).Scan(&exists); err == nil && exists == tbl {
			if _, err := conn.ExecContext(ctx, `DELETE FROM "`+tbl+`"`); err != nil {
				return err
			}
		}
	}
	_, err = conn.ExecContext(ctx, `VACUUM;`)
	return err
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func writeZipFile(zw *zip.Writer, name, srcPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}
