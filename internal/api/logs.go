package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bh2005/alarm-core/internal/applog"
)

// LogServer serves the admin-only application log (in-memory ring buffer).
type LogServer struct {
	Buf *applog.Buffer
}

func NewLogServer(buf *applog.Buffer) *LogServer { return &LogServer{Buf: buf} }

// query reads ?level=&q=&minutes=&limit=.
func (s *LogServer) query(r *http.Request) applog.Query {
	v := r.URL.Query()
	q := applog.Query{MinLevel: applog.ParseLevel(v.Get("level")), Text: v.Get("q")}
	if v.Get("level") == "" {
		q.MinLevel = slog.LevelInfo
	}
	if m, err := strconv.Atoi(v.Get("minutes")); err == nil && m > 0 {
		q.Since = time.Now().Add(-time.Duration(m) * time.Minute)
	}
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	return q
}

// HandleList serves GET /api/logs — JSON, or plain text with ?format=text (download).
func (s *LogServer) HandleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entries := s.Buf.Select(s.query(r))
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="alarm-core-`+time.Now().Format("20060102-150405")+`.log"`)
		var sb strings.Builder
		for i := len(entries) - 1; i >= 0; i-- { // oldest first in the file
			sb.WriteString(applog.Format(entries[i]))
			sb.WriteString("\n")
		}
		_, _ = w.Write([]byte(sb.String()))
		return
	}
	writeJSON(w, map[string]any{"entries": entries, "buffered": s.Buf.Len(), "capacity": s.Buf.Capacity()})
}

// ── Access log ──────────────────────────────────────────────────────────────

type accessKeyType struct{}

var accessKey accessKeyType

// accessInfo is filled by the session middleware so the access log can name the user.
type accessInfo struct{ User string }

func setAccessUser(ctx context.Context, name string) {
	if ai, ok := ctx.Value(accessKey).(*accessInfo); ok {
		ai.User = name
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// AccessLog logs API calls: server errors as error, client errors (401/403/404/…)
// as warn, successful changes (POST/PUT/PATCH/DELETE) as info and successful reads
// as debug. /health and static UI files are skipped.
func AccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/health" || !(strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/auth/")) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		ai := &accessInfo{}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), accessKey, ai)))
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		level := slog.LevelDebug
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		case r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions:
			level = slog.LevelInfo
		}
		attrs := []any{"method", r.Method, "path", p, "status", status,
			"ms", time.Since(start).Milliseconds(), "ip", clientIP(r)}
		if ai.User != "" {
			attrs = append(attrs, "user", ai.User)
		}
		logger.Log(r.Context(), level, fmt.Sprintf("http %s %s → %d", r.Method, p, status), attrs...)
	})
}
