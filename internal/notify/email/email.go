// Package email implements core.Notifier for the "email" channel via SMTP.
package email

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"github.com/bh2005/alarm-core/internal/core"
)

type Config struct {
	Host     string
	Port     int
	Username string // empty = no SMTP auth (e.g. local relay)
	Password string
	From     string
	Subject  string // default "Alert notification" if empty
	TLSMode  string // "verify" (default) | "insecure" | "none" — see smtp.go (env SMTP_TLS)
}

// ErrNotConfigured is returned while no SMTP host is set (the channel is registered anyway so a
// configuration saved in the UI takes effect without a restart).
var ErrNotConfigured = errors.New("SMTP ist nicht eingerichtet (Kanäle → E-Mail)")

// sendMailFunc matches smtp.SendMail's signature so tests can inject a fake.
type sendMailFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

// Client is safe for concurrent use; Reconfigure swaps the settings at runtime.
type Client struct {
	mu       sync.RWMutex
	cfg      Config
	sendMail sendMailFunc // nil = real SMTP delivery with the current settings
}

func New(cfg Config) *Client {
	return &Client{cfg: normalize(cfg)}
}

func normalize(cfg Config) Config {
	if cfg.Subject == "" {
		cfg.Subject = "Alert notification"
	}
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	return cfg
}

// Reconfigure replaces the SMTP settings; takes effect for the next message.
func (c *Client) Reconfigure(cfg Config) {
	c.mu.Lock()
	c.cfg = normalize(cfg)
	c.mu.Unlock()
}

// Configured reports whether an SMTP host is set.
func (c *Client) Configured() bool { return c.snapshot().Host != "" }

func (c *Client) snapshot() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func (c *Client) Channel() string { return "email" }

// deliver sends one message with the given settings.
func (c *Client) deliver(cfg Config, to []string, body []byte) error {
	if cfg.Host == "" {
		return ErrNotConfigured
	}
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	var auth smtp.Auth
	if cfg.Username != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
	}
	if c.sendMail != nil {
		return c.sendMail(addr, auth, cfg.From, to, body)
	}
	return smtpSend(cfg, addr, auth, cfg.From, to, body)
}

// Notify sends the message to every recipient with an Email address. SMTP delivery happens in a
// goroutine so ctx cancellation can be honored even though net/smtp has no native context support.
func (c *Client) Notify(ctx context.Context, recipients []core.Recipient, message string) error {
	to := recipientAddresses(recipients)
	if len(to) == 0 {
		return nil
	}
	cfg := c.snapshot()
	body := buildMessage(cfg.From, to, cfg.Subject, message)

	done := make(chan error, 1)
	go func() { done <- c.deliver(cfg, to, body) }()

	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("email: send: %w", err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SendTest sends a test message with the given settings (not necessarily the active ones), so the
// settings can be tried before saving. It returns the real SMTP error.
func SendTest(ctx context.Context, cfg Config, to string) error {
	cfg = normalize(cfg)
	if cfg.Host == "" {
		return ErrNotConfigured
	}
	if cfg.From == "" {
		return errors.New("kein Absender (From) angegeben")
	}
	c := &Client{}
	body := buildMessage(cfg.From, []string{to}, "Alarmserver: Testmail",
		"Dies ist eine Testmail des Alarmservers.\n\nSMTP-Server: "+cfg.Host+fmt.Sprintf(":%d", cfg.Port)+
			"\nVerschlüsselung: "+normalizeTLSMode(cfg.TLSMode)+"\nUmlaute: ä ö ü Ä Ö Ü ß €\n\nWenn Sie diese Nachricht lesen können, funktioniert der E-Mail-Versand.")
	done := make(chan error, 1)
	go func() { done <- c.deliver(cfg, []string{to}, body) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func recipientAddresses(recipients []core.Recipient) []string {
	var to []string
	for _, r := range recipients {
		if r.Email != "" {
			to = append(to, r.Email)
		}
	}
	return to
}

// buildMessage builds an RFC 5322 message. Subject is RFC 2047-encoded and the body is
// UTF-8 in base64 so umlauts/euro survive any relay and are shown correctly by every client.
func buildMessage(from string, to []string, subject, body string) []byte {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&sb, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	fmt.Fprintf(&sb, "From: %s\r\n", from)
	fmt.Fprintf(&sb, "To: %s\r\n", strings.Join(to, ", "))
	sb.WriteString("MIME-Version: 1.0\r\n")
	sb.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	sb.WriteString("Content-Transfer-Encoding: base64\r\n")
	sb.WriteString("\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	for len(enc) > 76 {
		sb.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	sb.WriteString(enc + "\r\n")
	return []byte(sb.String())
}
