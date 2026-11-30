package email

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bh2005/alarm-core/internal/core"
)

// fakeSMTP is a tiny SMTP server that offers STARTTLS with a certificate for another name
// (the situation of a relay whose certificate does not match the host name used).
type fakeSMTP struct {
	ln   net.Listener
	cert tls.Certificate
	mu   sync.Mutex
	from string
	to   []string
	data string
	tls  bool
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "other.example"},
		DNSNames: []string{"other.example"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln, cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *fakeSMTP) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	secure := false
	r := bufio.NewReader(c)
	write := func(l string) { _, _ = c.Write([]byte(l + "\r\n")) }
	write("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			if secure {
				write("250 fake")
			} else {
				write("250-fake")
				write("250 STARTTLS")
			}
		case cmd == "STARTTLS":
			write("220 go ahead")
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if err := tc.Handshake(); err != nil {
				return
			}
			c, secure = tc, true
			r = bufio.NewReader(tc)
			write = func(l string) { _, _ = tc.Write([]byte(l + "\r\n")) }
		case strings.HasPrefix(cmd, "MAIL FROM"):
			s.mu.Lock()
			s.from = strings.TrimSpace(line[strings.Index(line, ":")+1:])
			s.mu.Unlock()
			write("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO"):
			s.mu.Lock()
			s.to = append(s.to, strings.TrimSpace(line[strings.Index(line, ":")+1:]))
			s.mu.Unlock()
			write("250 ok")
		case cmd == "DATA":
			write("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data, s.tls = b.String(), secure
			s.mu.Unlock()
			write("250 queued")
		case cmd == "QUIT":
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

func (s *fakeSMTP) cfg(mode string) (Config, string) {
	return Config{Host: "127.0.0.1", TLSMode: mode}, s.ln.Addr().String()
}

func TestSMTP_VerifyIsTheDefaultAndRejectsAMismatchingCertificate(t *testing.T) {
	s := newFakeSMTP(t)
	for _, mode := range []string{"", "verify", "VERIFY", "unbekannt"} {
		cfg, addr := s.cfg(mode)
		err := smtpSend(cfg, addr, nil, "from@example.org", []string{"to@example.org"}, []byte("Subject: x\r\n\r\nhi\r\n"))
		if err == nil || !strings.Contains(err.Error(), "certificate") {
			t.Fatalf("mode %q: want a certificate error, got %v", mode, err)
		}
	}
	if s.data != "" {
		t.Fatal("nothing may be delivered when the certificate is rejected")
	}
}

func TestSMTP_InsecureEncryptsButSkipsVerification(t *testing.T) {
	s := newFakeSMTP(t)
	cfg, addr := s.cfg("insecure")
	if err := smtpSend(cfg, addr, nil, "from@example.org", []string{"a@example.org", "b@example.org"}, []byte("Subject: x\r\n\r\nhallo\r\n")); err != nil {
		t.Fatalf("insecure: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tls || !strings.Contains(s.data, "hallo") || len(s.to) != 2 {
		t.Fatalf("delivery over TLS expected: tls=%v to=%v data=%q", s.tls, s.to, s.data)
	}
}

func TestSMTP_NoneNeverUsesSTARTTLS(t *testing.T) {
	s := newFakeSMTP(t)
	cfg, addr := s.cfg("none")
	if err := smtpSend(cfg, addr, nil, "from@example.org", []string{"a@example.org"}, []byte("Subject: x\r\n\r\nklartext\r\n")); err != nil {
		t.Fatalf("none: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tls || !strings.Contains(s.data, "klartext") {
		t.Fatalf("plain delivery expected: tls=%v data=%q", s.tls, s.data)
	}
}

func TestSMTP_ModeNames(t *testing.T) {
	for in, want := range map[string]string{"": TLSVerify, "verify": TLSVerify, "Insecure": TLSInsecure, "skip-verify": TLSInsecure, "none": TLSNone, " plain ": TLSNone, "x": TLSVerify} {
		if got := normalizeTLSMode(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestClient_UsesTheConfiguredTLSModeForRealSending(t *testing.T) {
	s := newFakeSMTP(t)
	host, _, _ := net.SplitHostPort(s.ln.Addr().String())
	c := New(Config{Host: host, Port: mustPort(t, s.ln.Addr().String()), From: "alerts@example.org", TLSMode: "none"})
	if err := c.Notify(context.Background(), []core.Recipient{{Email: "to@example.org"}}, "via Notify"); err != nil {
		t.Fatalf("Notify must send through smtpSend with the configured mode: %v", err)
	}
	// Reconfigure takes effect immediately: with verification the mismatching certificate is rejected.
	c.Reconfigure(Config{Host: host, Port: mustPort(t, s.ln.Addr().String()), From: "alerts@example.org", TLSMode: "verify"})
	if err := c.Notify(context.Background(), []core.Recipient{{Email: "to@example.org"}}, "x"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("after Reconfigure(verify) a certificate error is expected, got %v", err)
	}
}

func TestClient_NotConfiguredReportsErrorInsteadOfSilentlyDropping(t *testing.T) {
	c := New(Config{})
	if c.Configured() {
		t.Fatal("empty host is not configured")
	}
	err := c.Notify(context.Background(), []core.Recipient{{Email: "to@example.org"}}, "x")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
}

func TestSendTest_DeliversWithGivenSettingsAndReportsRealErrors(t *testing.T) {
	s := newFakeSMTP(t)
	host, _, _ := net.SplitHostPort(s.ln.Addr().String())
	port := mustPort(t, s.ln.Addr().String())
	if err := SendTest(context.Background(), Config{Host: host, Port: port, From: "a@example.org", TLSMode: "none"}, "to@example.org"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	got := s.data
	s.mu.Unlock()
	if !strings.Contains(got, "Subject:") || !strings.Contains(got, "base64") {
		t.Fatalf("test mail not delivered as expected: %q", got)
	}
	if err := SendTest(context.Background(), Config{Host: host, Port: port, From: "a@example.org", TLSMode: "verify"}, "to@example.org"); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("want the certificate error, got %v", err)
	}
	if err := SendTest(context.Background(), Config{}, "to@example.org"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("want ErrNotConfigured, got %v", err)
	}
	if err := SendTest(context.Background(), Config{Host: host, Port: port}, "to@example.org"); err == nil {
		t.Fatal("a missing sender must be rejected")
	}
}

func mustPort(t *testing.T, addr string) int {
	t.Helper()
	_, p, _ := net.SplitHostPort(addr)
	n := 0
	for _, ch := range p {
		n = n*10 + int(ch-'0')
	}
	return n
}

func TestBuildMessage_UTF8SurvivesAsBase64AndEncodedSubject(t *testing.T) {
	msg := string(buildMessage("a@example.org", []string{"b@example.org"}, "Alarm: Störung", "Gruppe ausgelöst — Größe 5 €"))
	m, err := mail.ReadMessage(strings.NewReader(msg))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Content-Type") != "text/plain; charset=UTF-8" || m.Header.Get("MIME-Version") != "1.0" {
		t.Fatalf("headers: %v", m.Header)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subj != "Alarm: Störung" {
		t.Fatalf("subject %q err %v", m.Header.Get("Subject"), err)
	}
	raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, m.Body))
	if string(raw) != "Gruppe ausgelöst — Größe 5 €" {
		t.Fatalf("body %q", raw)
	}
	for _, l := range strings.Split(msg, "\r\n") {
		if len(l) > 78 {
			t.Fatalf("line too long (%d)", len(l))
		}
	}
}
