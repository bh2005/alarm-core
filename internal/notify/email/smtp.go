package email

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// TLS modes for the SMTP connection (SMTP_TLS):
//
//	verify   – use STARTTLS if the server offers it and verify the certificate (default, as smtp.SendMail)
//	insecure – use STARTTLS if offered, but do NOT verify the certificate. For relays whose certificate
//	           does not match the name used (e.g. a round-robin gateway with one certificate per backend):
//	           still encrypted against passive listeners, but no protection against an active attacker.
//	none     – never use STARTTLS (plain text), as many internal relays are used.
const (
	TLSVerify   = "verify"
	TLSInsecure = "insecure"
	TLSNone     = "none"
)

func normalizeTLSMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "insecure", "skip-verify":
		return TLSInsecure
	case "none", "off", "plain":
		return TLSNone
	default:
		return TLSVerify
	}
}

// smtpSend delivers one message. It replaces smtp.SendMail so the TLS behaviour is configurable.
func smtpSend(cfg Config, addr string, a smtp.Auth, from string, to []string, msg []byte) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("address %q: %w", addr, err)
	}
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()

	mode := normalizeTLSMode(cfg.TLSMode)
	if mode != TLSNone {
		if ok, _ := c.Extension("STARTTLS"); ok {
			tc := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
			if mode == TLSInsecure {
				tc.InsecureSkipVerify = true //nolint:gosec // explicitly configured (SMTP_TLS=insecure)
			}
			if err := c.StartTLS(tc); err != nil {
				return err
			}
		}
	}
	if a != nil {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("server does not support AUTH")
		}
		if err := c.Auth(a); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
