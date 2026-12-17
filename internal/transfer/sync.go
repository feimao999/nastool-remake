package transfer

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	defaultWatchDebounce = 3 * time.Second
	defaultCompatPoll    = 30 * time.Second
)

// Watcher runs fsnotify + compatibility polling against enabled sync_dirs.
type Watcher struct {
	svc            *Service
	debounceDelay  time.Duration
	compatInterval time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	reloadC chan struct{}
	pending map[string]pendingEvent
}

type pendingEvent struct {
	filePath string
	rule     SyncDir
	lastSeen time.Time
}

// StartWatcher launches background directory monitoring until ctx is cancelled.
func (s *Service) StartWatcher(ctx context.Context) {
	s.mu.Lock()
	if s.watcher != nil {
		s.mu.Unlock()
		return
	}
	wCtx, cancel := context.WithCancel(ctx)
	w := &Watcher{
		svc:            s,
		debounceDelay:  defaultWatchDebounce,
		compatInterval: defaultCompatPoll,
		cancel:         cancel,
		reloadC:        make(chan struct{}, 1),
		pending:        make(map[string]pendingEvent),
	}
	s.watcher = w
	s.mu.Unlock()

	go w.run(wCtx)
}

// StopWatcher stops background directory monitoring.
func (s *Service) StopWatcher() {
	s.mu.Lock()
	w := s.watcher
	s.watcher = nil
	s.mu.Unlock()
	if w != nil && w.cancel != nil {
		w.cancel()
	}
}

func (s *Service) reloadWatcher() {
	s.mu.Lock()
	w := s.watcher
	s.mu.Unlock()
	if w != nil {
		select {
		case w.reloadC <- struct{}{}:
		default:
		}
	}
}

func (w *Watcher) run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		w.runCycle(ctx)
	}
}

func (w *Watcher) runCycle(ctx context.Context) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		slog.Warn("fsnotify init failed", "err", err)
		time.Sleep(5 * time.Second)
		return
	}
	defer func() { _ = fsw.Close() }()

	rules, err := w.svc.ListSyncDirs(ctx)
	if err != nil {
		slog.Warn("load sync_dirs failed", "err", err)
	}

	var nativeRules []SyncDir
	var compatRules []SyncDir
	for _, r := range rules {
		if !r.Enabled || strings.TrimSpace(r.SourceDir) == "" {
			continue
		}
		if _, err := os.Stat(r.SourceDir); err != nil {
			slog.Warn("sync source dir unavailable", "dir", r.SourceDir, "err", err)
			continue
		}
		if r.Compatibility {
			compatRules = append(compatRules, r)
		} else {
			nativeRules = append(nativeRules, r)
			addRecursiveWatch(fsw, r.SourceDir)
		}
	}

	flushTicker := time.NewTicker(1 * time.Second)
	defer flushTicker.Stop()
	compatTicker := time.NewTicker(w.compatInterval)
	defer compatTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.reloadC:
			return
		case ev, ok := <-fsw.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename) == 0 {
				continue
			}
			if fi, statErr := os.Stat(ev.Name); statErr == nil && fi.IsDir() {
				if ev.Op&fsnotify.Create != 0 {
					addRecursiveWatch(fsw, ev.Name)
				}
				continue
			}
			if !IsMediaFile(ev.Name) {
				continue
			}
			if rule, matched := matchSyncRule(ev.Name, nativeRules); matched {
				w.enqueue(ev.Name, rule)
			}
		case watchErr, ok := <-fsw.Errors:
			if !ok {
				return
			}
			slog.Warn("fsnotify error", "err", watchErr)
		case <-flushTicker.C:
			w.flushDue(ctx)
		case <-compatTicker.C:
			if len(compatRules) > 0 {
				w.pollCompatDirs(ctx, compatRules)
			}
		}
	}
}

func (w *Watcher) enqueue(path string, rule SyncDir) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending[path] = pendingEvent{
		filePath: path,
		rule:     rule,
		lastSeen: time.Now(),
	}
}

func (w *Watcher) flushDue(ctx context.Context) {
	now := time.Now()
	var ready []pendingEvent

	w.mu.Lock()
	for k, ev := range w.pending {
		if now.Sub(ev.lastSeen) >= w.debounceDelay {
			ready = append(ready, ev)
			delete(w.pending, k)
		}
	}
	w.mu.Unlock()

	for _, ev := range ready {
		if w.svc.IsSourceSucceeded(ctx, ev.filePath) {
			continue
		}
		rename := ev.rule.RenameEnabled
		if _, err := w.svc.TransferPath(ctx, TransferRequest{
			SourcePath:      ev.filePath,
			RecognitionRoot: ev.rule.SourceDir,
			TargetDir:       ev.rule.TargetDir,
			UnknownDir:      ev.rule.UnknownDir,
			Mode:            ev.rule.Mode,
			RenameEnabled:   &rename,
		}); err != nil {
			slog.Warn("watcher transfer failed", "path", ev.filePath, "err", err)
		}
	}
}

func (w *Watcher) pollCompatDirs(ctx context.Context, rules []SyncDir) {
	for _, r := range rules {
		_ = filepath.WalkDir(r.SourceDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !IsMediaFile(p) || w.svc.IsSourceSucceeded(ctx, p) {
				return nil
			}
			rename := r.RenameEnabled
			_, _ = w.svc.TransferPath(ctx, TransferRequest{
				SourcePath:      p,
				RecognitionRoot: r.SourceDir,
				TargetDir:       r.TargetDir,
				UnknownDir:      r.UnknownDir,
				Mode:            r.Mode,
				RenameEnabled:   &rename,
			})
			return nil
		})
	}
}

func addRecursiveWatch(fsw *fsnotify.Watcher, root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if err := fsw.Add(p); err != nil {
			slog.Warn("fsnotify add dir failed", "dir", p, "err", err)
		}
		return nil
	})
}

func matchSyncRule(filePath string, rules []SyncDir) (SyncDir, bool) {
	cleanFile := filepath.Clean(filePath)
	var best SyncDir
	bestLen := -1
	for _, r := range rules {
		cleanRoot := filepath.Clean(r.SourceDir)
		rel, err := filepath.Rel(cleanRoot, cleanFile)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if len(cleanRoot) > bestLen {
				best = r
				bestLen = len(cleanRoot)
			}
		}
	}
	return best, bestLen >= 0
}
