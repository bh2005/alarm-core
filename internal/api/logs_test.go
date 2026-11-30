package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/applog"
	"github.com/bh2005/alarm-core/internal/auth"
)

func logEnv(level slog.Level) (*applog.Buffer, *slog.Logger) {
	buf := applog.NewBuffer(100)
	var sink bytes.Buffer
	return buf, slog.New(buf.Handler(slog.NewJSONHandler(&sink, &slog.HandlerOptions{Level: level})))
}

func TestLogs_OnlyAdminsAndFilters(t *testing.T) {
	e := newEnv()
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	buf, logger := logEnv(slog.LevelInfo)
	logger.Info("rule loaded", "rule", "r-1")
	logger.Error("dispatch failed", "channel", "voice")
	h := e.sess.RequireAdmin(NewLogServer(buf).HandleList)

	if got := do(h, "GET", "/api/logs", e.token(t, "kon", "long-enough-pw"), nil).Code; got != 403 {
		t.Fatalf("konfig must not read logs: %d", got)
	}
	adm := e.token(t, "adm", "long-enough-pw")
	rec := do(h, "GET", "/api/logs?level=error", adm, nil)
	var out struct {
		Entries  []applog.Entry `json:"entries"`
		Buffered int            `json:"buffered"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || len(out.Entries) != 1 || out.Entries[0].Msg != "dispatch failed" || out.Buffered != 2 {
		t.Fatalf("level filter: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(h, "GET", "/api/logs?q=r-1", adm, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Entries) != 1 || out.Entries[0].Msg != "rule loaded" {
		t.Fatalf("text filter: %s", rec.Body.String())
	}
	rec = do(h, "GET", "/api/logs?format=text", adm, nil)
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") || !strings.Contains(rec.Body.String(), "ERROR dispatch failed channel=voice") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("text download: %v %q", rec.Header(), rec.Body.String())
	}
	// text file is oldest first
	if strings.Index(rec.Body.String(), "rule loaded") > strings.Index(rec.Body.String(), "dispatch failed") {
		t.Fatal("download must be chronological (oldest first)")
	}
}

func TestAccessLog_LevelsUserAndSkips(t *testing.T) {
	buf, logger := logEnv(slog.LevelDebug)
	e := newEnv()
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	tok := e.token(t, "kon", "long-enough-pw")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/ok", e.sess.RequireAnyRole(ok200))
	mux.HandleFunc("/api/forbidden", e.sess.RequireRole(ok200, auth.RoleBetrieb))
	mux.HandleFunc("/api/boom", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 500) })
	mux.HandleFunc("/health", ok200)
	mux.HandleFunc("/index.html", ok200)
	h := AccessLog(logger, mux)

	call := func(method, path string) {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Real-IP", "10.1.2.3")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	call("GET", "/api/ok")        // debug
	call("POST", "/api/ok")       // info
	call("GET", "/api/forbidden") // warn 403
	call("GET", "/api/boom")      // error 500
	call("GET", "/health")        // skipped
	call("GET", "/index.html")    // skipped

	all := buf.Select(applog.Query{MinLevel: slog.LevelDebug, Limit: 50})
	if len(all) != 4 {
		t.Fatalf("expected 4 access entries (health/static skipped), got %d: %+v", len(all), all)
	}
	byMsg := map[string]applog.Entry{}
	for _, en := range all {
		byMsg[en.Msg] = en
	}
	if byMsg["http GET /api/ok → 200"].Level != "debug" || byMsg["http POST /api/ok → 200"].Level != "info" ||
		byMsg["http GET /api/forbidden → 403"].Level != "warn" || byMsg["http GET /api/boom → 500"].Level != "error" {
		t.Fatalf("levels wrong: %+v", byMsg)
	}
	post := byMsg["http POST /api/ok → 200"]
	if post.Attrs["user"] != "kon" || post.Attrs["ip"] != "10.1.2.3" {
		t.Fatalf("user/ip missing: %v", post.Attrs)
	}
	if _, has := byMsg["http GET /api/boom → 500"].Attrs["user"]; has {
		t.Fatal("no user for requests without session")
	}
}
