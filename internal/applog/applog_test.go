package applog

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func newLogger(buf *Buffer, level slog.Level) (*slog.Logger, *bytes.Buffer) {
	var out bytes.Buffer
	next := slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: level})
	return slog.New(buf.Handler(next)), &out
}

func TestBuffer_KeepsNewestAndWrapsAround(t *testing.T) {
	b := NewBuffer(3)
	l, _ := newLogger(b, slog.LevelInfo)
	for _, m := range []string{"one", "two", "three", "four", "five"} {
		l.Info(m)
	}
	got := b.Select(Query{Limit: 10})
	if len(got) != 3 || got[0].Msg != "five" || got[2].Msg != "three" {
		t.Fatalf("expected five,four,three (newest first), got %+v", got)
	}
	if b.Len() != 3 || b.Capacity() != 3 {
		t.Fatalf("len/cap = %d/%d", b.Len(), b.Capacity())
	}
}

func TestSelect_LevelAndTextFilter(t *testing.T) {
	b := NewBuffer(50)
	l, _ := newLogger(b, slog.LevelDebug)
	l.Debug("noise")
	l.Info("rule loaded", "rule", "r-1")
	l.Warn("channel slow", "channel", "sms")
	l.Error("dispatch failed", "channel", "voice", "err", "timeout")

	if got := b.Select(Query{MinLevel: slog.LevelWarn}); len(got) != 2 {
		t.Fatalf("warn+ = %d entries, want 2", len(got))
	}
	if got := b.Select(Query{MinLevel: slog.LevelDebug, Text: "VOICE"}); len(got) != 1 || got[0].Level != "error" {
		t.Fatalf("text filter (case-insensitive, attrs) = %+v", got)
	}
	if got := b.Select(Query{Text: "dispatch"}); len(got) != 1 {
		t.Fatalf("message filter = %+v", got)
	}
}

func TestSelect_SinceStopsAtOlderEntries(t *testing.T) {
	b := NewBuffer(10)
	b.add(Entry{Time: time.Now().Add(-2 * time.Hour), Level: "info", Msg: "old"})
	b.add(Entry{Time: time.Now().Add(-1 * time.Minute), Level: "info", Msg: "recent"})
	got := b.Select(Query{Since: time.Now().Add(-10 * time.Minute)})
	if len(got) != 1 || got[0].Msg != "recent" {
		t.Fatalf("since filter = %+v", got)
	}
}

func TestHandler_RedactsSecretsAndKeepsGroupsAndWithAttrs(t *testing.T) {
	b := NewBuffer(10)
	l, out := newLogger(b, slog.LevelInfo)
	l.With("component", "auth").WithGroup("req").Info("login", "password", "geheim", "user", "alice")
	e := b.Select(Query{})[0]
	if e.Attrs["req.password"] != "***" {
		t.Fatalf("password must be redacted in the buffer: %v", e.Attrs)
	}
	if e.Attrs["component"] != "auth" || e.Attrs["req.user"] != "alice" {
		t.Fatalf("attrs = %v", e.Attrs)
	}
	// The real handler (journal) still receives the record unchanged.
	if !strings.Contains(out.String(), `"msg":"login"`) {
		t.Fatalf("next handler not called: %s", out.String())
	}
}

func TestHandler_RespectsNextLevel(t *testing.T) {
	b := NewBuffer(10)
	l, _ := newLogger(b, slog.LevelWarn)
	l.Info("dropped")
	l.Warn("kept")
	if got := b.Select(Query{MinLevel: slog.LevelDebug}); len(got) != 1 || got[0].Msg != "kept" {
		t.Fatalf("entries = %+v", got)
	}
}

func TestParseLevelAndFormat(t *testing.T) {
	if ParseLevel("ERROR") != slog.LevelError || ParseLevel("warning") != slog.LevelWarn || ParseLevel("???") != slog.LevelInfo {
		t.Fatal("ParseLevel")
	}
	line := Format(Entry{Time: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), Level: "warn", Msg: "x", Attrs: map[string]string{"b": "2", "a": "1"}})
	if line != "2026-11-30 12:00:00.000 WARN x a=1 b=2" {
		t.Fatalf("format = %q", line)
	}
}
