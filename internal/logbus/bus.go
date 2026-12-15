package logbus

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const defaultCapacity = 2000

// Entry represents a single structured log line exposed to /api/logs & /api/logs/stream.
type Entry struct {
	ID      int64  `json:"id"`
	Time    string `json:"time"`
	Level   string `json:"level"`  // "INFO" | "WARN" | "ERROR"
	Source  string `json:"source"` // "system" | "ai" | "mikan" | "subscribe" | "transfer" | "downloader" | "notify" | "backup"
	Message string `json:"message"`
}

// Bus keeps an in-memory ring buffer of recent logs and broadcasts new entries to SSE subscribers.
type Bus struct {
	mu      sync.RWMutex
	cap     int
	nextID  int64
	entries []Entry
	subs    map[uint64]chan Entry
	subSeq  uint64
}

// New creates a log ring buffer with the given entry capacity (defaults to 500).
func New(capacity int) *Bus {
	if capacity <= 0 {
		capacity = defaultCapacity
	}
	return &Bus{
		cap:     capacity,
		entries: make([]Entry, 0, capacity),
		subs:    make(map[uint64]chan Entry),
	}
}

// Log appends an entry and notifies all active SSE listeners without blocking.
func (b *Bus) Log(level, source, message string) {
	if b == nil {
		return
	}
	lvl := normalizeLevel(level)
	src := strings.TrimSpace(source)
	if src == "" {
		src = "system"
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return
	}

	b.mu.Lock()
	b.nextID++
	entry := Entry{
		ID:      b.nextID,
		Time:    time.Now().Format("15:04:05"),
		Level:   lvl,
		Source:  src,
		Message: msg,
	}
	if len(b.entries) >= b.cap {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
	} else {
		b.entries = append(b.entries, entry)
	}
	for _, ch := range b.subs {
		select {
		case ch <- entry:
		default:
		}
	}
	b.mu.Unlock()
}

// Info logs an INFO entry.
func (b *Bus) Info(source, message string) { b.Log("INFO", source, message) }

// Warn logs a WARN entry.
func (b *Bus) Warn(source, message string) { b.Log("WARN", source, message) }

// Error logs an ERROR entry.
func (b *Bus) Error(source, message string) { b.Log("ERROR", source, message) }

// Recent returns up to limit recent entries filtered by optional level/source.
func (b *Bus) Recent(level, source string, limit int) []Entry {
	if b == nil {
		return []Entry{}
	}
	lvl := strings.ToUpper(strings.TrimSpace(level))
	src := strings.ToLower(strings.TrimSpace(source))
	if limit <= 0 || limit > b.cap {
		limit = b.cap
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	filtered := make([]Entry, 0, len(b.entries))
	for _, e := range b.entries {
		if lvl != "" && lvl != "ALL" && e.Level != lvl {
			continue
		}
		if src != "" && src != "all" && strings.ToLower(e.Source) != src {
			continue
		}
		filtered = append(filtered, e)
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return filtered
}

// Clear empties the buffered entries.
func (b *Bus) Clear() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.entries = b.entries[:0]
	b.mu.Unlock()
}

// Subscribe returns a live channel of new log entries and an unsubscribe function.
func (b *Bus) Subscribe() (<-chan Entry, func()) {
	ch := make(chan Entry, 64)
	if b == nil {
		close(ch)
		return ch, func() {}
	}
	b.mu.Lock()
	b.subSeq++
	id := b.subSeq
	b.subs[id] = ch
	b.mu.Unlock()

	return ch, func() {
		b.mu.Lock()
		if existing, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(existing)
		}
		b.mu.Unlock()
	}
}

// StdLogWriter returns an io.Writer suitable for log.SetOutput(io.MultiWriter(os.Stderr, bus.StdLogWriter("system"))).
func (b *Bus) StdLogWriter(source string) io.Writer {
	return &stdWriter{bus: b, source: source}
}

type stdWriter struct {
	bus    *Bus
	source string
}

func (w *stdWriter) Write(p []byte) (int, error) {
	lines := bytes.Split(p, []byte("\n"))
	for _, raw := range lines {
		text := strings.TrimSpace(string(raw))
		if text == "" {
			continue
		}
		level := "INFO"
		upper := strings.ToUpper(text)
		if strings.Contains(upper, "ERROR") || strings.Contains(upper, "FAILED") || strings.Contains(upper, "FATAL") {
			level = "ERROR"
		} else if strings.Contains(upper, "WARN") || strings.Contains(upper, "COOLDOWN") {
			level = "WARN"
		}
		src := w.source
		lower := strings.ToLower(text)
		switch {
		case strings.Contains(lower, "mikan"):
			src = "mikan"
		case strings.Contains(lower, "subscribe") || strings.Contains(lower, "rss"):
			src = "subscribe"
		case strings.Contains(lower, "transfer") || strings.Contains(lower, "sync"):
			src = "transfer"
		case strings.Contains(lower, "qbittorrent") || strings.Contains(lower, "downloader"):
			src = "downloader"
		case strings.Contains(lower, "notify"):
			src = "notify"
		case strings.Contains(lower, "backup") || strings.Contains(lower, "restore"):
			src = "backup"
		}
		w.bus.Log(level, src, text)
	}
	return len(p), nil
}

// SlogHandler mirrors slog records into the Bus while forwarding to an inner handler.
type SlogHandler struct {
	bus   *Bus
	inner slog.Handler
	attrs []slog.Attr
	group string
}

// NewSlogHandler wraps an inner slog.Handler (e.g. stderr text handler) and mirrors records to Bus.
func NewSlogHandler(bus *Bus, inner slog.Handler) *SlogHandler {
	return &SlogHandler{bus: bus, inner: inner}
}

func (h *SlogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.inner != nil {
		return h.inner.Enabled(ctx, level)
	}
	return true
}

func (h *SlogHandler) Handle(ctx context.Context, r slog.Record) error {
	if h.bus != nil {
		lvl := "INFO"
		switch {
		case r.Level >= slog.LevelError:
			lvl = "ERROR"
		case r.Level >= slog.LevelWarn:
			lvl = "WARN"
		}
		var parts []string
		parts = append(parts, r.Message)
		appendAttr := func(a slog.Attr) {
			if a.Key == "" {
				return
			}
			parts = append(parts, fmt.Sprintf("%s=%v", a.Key, a.Value.Any()))
		}
		for _, a := range h.attrs {
			appendAttr(a)
		}
		r.Attrs(func(a slog.Attr) bool {
			appendAttr(a)
			return true
		})
		msg := strings.Join(parts, " ")
		src := classifySource(msg)
		h.bus.Log(lvl, src, msg)
	}
	if h.inner != nil {
		return h.inner.Handle(ctx, r)
	}
	return nil
}

func (h *SlogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var inner slog.Handler
	if h.inner != nil {
		inner = h.inner.WithAttrs(attrs)
	}
	merged := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	merged = append(merged, h.attrs...)
	merged = append(merged, attrs...)
	return &SlogHandler{bus: h.bus, inner: inner, attrs: merged, group: h.group}
}

func (h *SlogHandler) WithGroup(name string) slog.Handler {
	var inner slog.Handler
	if h.inner != nil {
		inner = h.inner.WithGroup(name)
	}
	return &SlogHandler{bus: h.bus, inner: inner, attrs: h.attrs, group: name}
}

func normalizeLevel(level string) string {
	switch strings.ToUpper(strings.TrimSpace(level)) {
	case "WARN", "WARNING":
		return "WARN"
	case "ERROR", "ERR", "FATAL":
		return "ERROR"
	default:
		return "INFO"
	}
}

func classifySource(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "[ai") || strings.Contains(lower, "【ai】") || strings.Contains(lower, "tavily"):
		return "ai"
	case strings.Contains(lower, "mikan"):
		return "mikan"
	case strings.Contains(lower, "subscribe") || strings.Contains(lower, "rss"):
		return "subscribe"
	case strings.Contains(lower, "transfer") || strings.Contains(lower, "sync"):
		return "transfer"
	case strings.Contains(lower, "qbittorrent") || strings.Contains(lower, "downloader") || strings.Contains(lower, "下载器"):
		return "downloader"
	case strings.Contains(lower, "notify") || strings.Contains(lower, "通知"):
		return "notify"
	case strings.Contains(lower, "backup") || strings.Contains(lower, "restore") || strings.Contains(lower, "备份"):
		return "backup"
	default:
		return "system"
	}
}
