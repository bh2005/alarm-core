// Package applog keeps the most recent application log records in memory so
// administrators can read and filter them in the UI. It wraps the normal slog
// handler (stdout → journald → rsyslog forwarding); nothing is written
// elsewhere. The buffer is empty after a restart — the journal is the durable copy.
package applog

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is one buffered log record.
type Entry struct {
	ID    int64             `json:"id"`
	Time  time.Time         `json:"time"`
	Level string            `json:"level"`
	Msg   string            `json:"msg"`
	Attrs map[string]string `json:"attrs,omitempty"`
}

// Buffer is a fixed-size ring of the newest entries.
type Buffer struct {
	mu      sync.RWMutex
	cap     int
	entries []Entry
	start   int
	nextID  int64
}

func NewBuffer(capacity int) *Buffer {
	if capacity <= 0 {
		capacity = 5000
	}
	return &Buffer{cap: capacity}
}

// Capacity is the maximum number of buffered entries.
func (b *Buffer) Capacity() int { return b.cap }

// Len is the current number of buffered entries.
func (b *Buffer) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.entries)
}

func (b *Buffer) add(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	e.ID = b.nextID
	if len(b.entries) < b.cap {
		b.entries = append(b.entries, e)
		return
	}
	b.entries[b.start] = e
	b.start = (b.start + 1) % b.cap
}

// Query selects entries; Limit caps the result (newest entries kept).
type Query struct {
	MinLevel slog.Level
	Text     string    // case-insensitive, matches message and attribute keys/values
	Since    time.Time // zero = all
	Limit    int
}

// Select returns the matching entries, newest first.
func (b *Buffer) Select(q Query) []Entry {
	if q.Limit <= 0 || q.Limit > b.cap {
		q.Limit = 500
	}
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := []Entry{}
	n := len(b.entries)
	for i := n - 1; i >= 0 && len(out) < q.Limit; i-- { // newest → oldest
		e := b.entries[(b.start+i)%n]
		if ParseLevel(e.Level) < q.MinLevel {
			continue
		}
		if !q.Since.IsZero() && e.Time.Before(q.Since) {
			break // entries are chronological: everything further back is older
		}
		if needle != "" && !matches(e, needle) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func matches(e Entry, needle string) bool {
	if strings.Contains(strings.ToLower(e.Msg), needle) {
		return true
	}
	for k, v := range e.Attrs {
		if strings.Contains(strings.ToLower(k), needle) || strings.Contains(strings.ToLower(v), needle) {
			return true
		}
	}
	return false
}

// ParseLevel maps the UI's level names to slog levels (unknown = info).
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// LevelName is the lower-case level name stored in entries.
func LevelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}

// Format renders an entry as one plain-text line (download).
func Format(e Entry) string {
	var sb strings.Builder
	sb.WriteString(e.Time.Format("2006-01-02 15:04:05.000"))
	sb.WriteString(" ")
	sb.WriteString(strings.ToUpper(e.Level))
	sb.WriteString(" ")
	sb.WriteString(e.Msg)
	keys := make([]string, 0, len(e.Attrs))
	for k := range e.Attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sb.WriteString(fmt.Sprintf(" %s=%s", k, e.Attrs[k]))
	}
	return sb.String()
}

// sensitive attribute names are never kept in the buffer.
var sensitive = []string{"password", "passwd", "secret", "token", "authorization", "api_key", "apikey", "bind_password"}

func isSensitive(key string) bool {
	k := strings.ToLower(key)
	for _, s := range sensitive {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// Handler wraps next so every record is also kept in the buffer.
func (b *Buffer) Handler(next slog.Handler) slog.Handler {
	return &handler{buf: b, next: next}
}

type handler struct {
	buf    *Buffer
	next   slog.Handler
	attrs  map[string]string // already resolved and prefixed with the groups open when they were added
	groups []string
}

func (h *handler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

// keyed resolves one attribute into its group-prefixed key and display value;
// secrets are replaced so they never reach the buffer.
func keyed(groups []string, a slog.Attr) (string, string) {
	key := strings.Join(append(append([]string{}, groups...), a.Key), ".")
	if isSensitive(a.Key) {
		return key, "***"
	}
	return key, a.Value.Resolve().String()
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	attrs := make(map[string]string, len(h.attrs)+r.NumAttrs())
	for k, v := range h.attrs {
		attrs[k] = v
	}
	r.Attrs(func(a slog.Attr) bool {
		k, v := keyed(h.groups, a)
		attrs[k] = v
		return true
	})
	t := r.Time
	if t.IsZero() {
		t = time.Now()
	}
	h.buf.add(Entry{Time: t, Level: LevelName(r.Level), Msg: r.Message, Attrs: attrs})
	return h.next.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	merged := make(map[string]string, len(h.attrs)+len(attrs))
	for k, v := range h.attrs {
		merged[k] = v
	}
	for _, a := range attrs {
		k, v := keyed(h.groups, a)
		merged[k] = v
	}
	return &handler{buf: h.buf, next: h.next.WithAttrs(attrs), attrs: merged, groups: h.groups}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{buf: h.buf, next: h.next.WithGroup(name), attrs: h.attrs, groups: append(append([]string{}, h.groups...), name)}
}
