package teams

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNotify_PostsMessageAsJSON(t *testing.T) {
	var gotBody, gotContentType, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, r.ContentLength)
		r.Body.Read(buf)
		gotBody = string(buf)
		gotContentType = r.Header.Get("Content-Type")
		gotMethod = r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(Config{WebhookURL: srv.URL})
	if err := c.Notify(context.Background(), nil, "deployment failed"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %s", gotMethod)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json, got %s", gotContentType)
	}
	if !strings.Contains(gotBody, "deployment failed") {
		t.Fatalf("body missing message: %q", gotBody)
	}
}

func TestNotify_ReportsNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	c := New(Config{WebhookURL: srv.URL})
	err := c.Notify(context.Background(), nil, "msg")
	if err == nil {
		t.Fatal("expected error for non-2xx status")
	}
}

func capture(t *testing.T, status int, reply string) (*httptest.Server, *string) {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestPayload_DefaultIsAdaptiveCardEnvelopeForWorkflows(t *testing.T) {
	srv, got := capture(t, http.StatusAccepted, "")
	if err := New(Config{WebhookURL: srv.URL}).Notify(context.Background(), nil, "Störung Größe €"); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Type        string `json:"type"`
		Attachments []struct {
			ContentType string `json:"contentType"`
			Content     struct {
				Type string `json:"type"`
				Body []struct {
					Text string `json:"text"`
				} `json:"body"`
			} `json:"content"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(*got), &v); err != nil {
		t.Fatal(err)
	}
	if v.Type != "message" || len(v.Attachments) != 1 || v.Attachments[0].ContentType != "application/vnd.microsoft.card.adaptive" ||
		v.Attachments[0].Content.Type != "AdaptiveCard" || v.Attachments[0].Content.Body[0].Text != "Störung Größe €" {
		t.Fatalf("payload: %s", *got)
	}
}

func TestPayload_TextFormatForLegacyConnectors(t *testing.T) {
	srv, got := capture(t, http.StatusOK, "")
	if err := New(Config{WebhookURL: srv.URL, Format: "text"}).Notify(context.Background(), nil, "hallo"); err != nil {
		t.Fatal(err)
	}
	if *got != `{"text":"hallo"}` {
		t.Fatalf("payload: %s", *got)
	}
}

func TestNotify_NotConfiguredAndErrorsDoNotLeakTheWebhookSecret(t *testing.T) {
	if err := New(Config{}).Notify(context.Background(), nil, "x"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
	srv, _ := capture(t, http.StatusBadRequest, "InvalidPayload: Flow wurde deaktiviert")
	err := New(Config{WebhookURL: srv.URL + "/geheimer-token"}).Notify(context.Background(), nil, "x")
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "Flow wurde deaktiviert") {
		t.Fatalf("HTTP status and reply must be shown: %v", err)
	}
	// A transport error must not contain the URL (it carries the secret).
	err = New(Config{WebhookURL: "http://127.0.0.1:1/geheimer-token", Timeout: 2 * time.Second}).Notify(context.Background(), nil, "x")
	if err == nil || strings.Contains(err.Error(), "geheimer-token") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
}

func TestReconfigureAndSendTest(t *testing.T) {
	srv, got := capture(t, http.StatusOK, "")
	c := New(Config{})
	if c.Configured() {
		t.Fatal("empty URL is not configured")
	}
	c.Reconfigure(Config{WebhookURL: srv.URL, Format: "text"})
	if !c.Configured() {
		t.Fatal("configured after Reconfigure")
	}
	if err := SendTest(context.Background(), Config{WebhookURL: srv.URL}); err != nil || !strings.Contains(*got, "TESTNACHRICHT") {
		t.Fatalf("err=%v got=%s", err, *got)
	}
}
