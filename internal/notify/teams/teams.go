// Package teams implements core.Notifier for the "teams" channel via a
// Microsoft Teams webhook: a Workflows webhook ("Webhook-Anfrage empfangen", expects an
// Adaptive Card) or the legacy Office 365 Connector (simple {"text": ...}).
package teams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bh2005/alarm-core/internal/core"
)

// Payload formats.
const (
	FormatAdaptive = "adaptive" // Adaptive Card in a message envelope — Teams Workflows (default)
	FormatText     = "text"     // {"text": "..."} — legacy Office 365 connectors
)

// ErrNotConfigured is returned while no webhook URL is set.
var ErrNotConfigured = errors.New("Teams ist nicht eingerichtet (Kanäle → Microsoft Teams)")

type Config struct {
	WebhookURL string
	Format     string // FormatAdaptive (default) | FormatText
	Timeout    time.Duration
}

func normalize(cfg Config) Config {
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	if strings.EqualFold(strings.TrimSpace(cfg.Format), FormatText) {
		cfg.Format = FormatText
	} else {
		cfg.Format = FormatAdaptive
	}
	cfg.WebhookURL = strings.TrimSpace(cfg.WebhookURL)
	return cfg
}

// Client is safe for concurrent use; Reconfigure swaps the settings at runtime.
type Client struct {
	mu  sync.RWMutex
	cfg Config
}

func New(cfg Config) *Client { return &Client{cfg: normalize(cfg)} }

func (c *Client) Reconfigure(cfg Config) {
	c.mu.Lock()
	c.cfg = normalize(cfg)
	c.mu.Unlock()
}

func (c *Client) Configured() bool { return c.snapshot().WebhookURL != "" }

func (c *Client) snapshot() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func (c *Client) Channel() string { return "teams" }

// payload builds the JSON body for the configured format.
func payload(format, message string) ([]byte, error) {
	if format == FormatText {
		return json.Marshal(map[string]string{"text": message})
	}
	card := map[string]any{
		"type": "message",
		"attachments": []any{map[string]any{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"contentUrl":  nil,
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
				"type":    "AdaptiveCard",
				"version": "1.4",
				"body": []any{map[string]any{
					"type": "TextBlock", "text": message, "wrap": true,
				}},
			},
		}},
	}
	return json.Marshal(card)
}

func post(ctx context.Context, cfg Config, message string) error {
	if cfg.WebhookURL == "" {
		return ErrNotConfigured
	}
	if u, err := url.Parse(cfg.WebhookURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("teams: ungültige Webhook-URL")
	}
	body, err := payload(cfg.Format, message)
	if err != nil {
		return fmt.Errorf("teams: marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("teams: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{Timeout: cfg.Timeout}).Do(req)
	if err != nil {
		// The URL carries the secret — never include it in the error text.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("teams: request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("teams: http %d %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

// Notify posts message to the configured Teams webhook. Teams webhooks target a channel rather
// than individual people, so the recipients argument is intentionally unused — every call posts
// exactly one message regardless of how many recipients are passed.
func (c *Client) Notify(ctx context.Context, _ []core.Recipient, message string) error {
	return post(ctx, c.snapshot(), message)
}

// SendTest posts a test message with the given (not necessarily saved) settings and returns the
// real error.
func SendTest(ctx context.Context, cfg Config) error {
	return post(ctx, normalize(cfg), "TESTNACHRICHT vom Alarmserver — bitte ignorieren, es ist nur ein Test. Umlaute: ä ö ü ß €")
}
