// Package api: TLS-Zertifikat per ACME gegen eine (interne) ACME-CA, z. B. step-ca,
// für den nativ (systemd, kein Docker) laufenden alarmserver.
//
// Voraussetzung: eine eigene, für den alarmserver-User installierte acme.sh-
// Instanz unter /opt/alarmserver/acme (NICHT das systemweite /etc/acme, 0700
// root-only — der alarmserver-Dienst läuft als eigener, unprivilegierter User
// laut alarmserver.service und hätte darauf keinen Zugriff). Installation des
// acme.sh-Clients mit --home/--cert-home erfolgt direkt auf dem Host — nicht
// Aufgabe dieses Servers. Ausstellung läuft per ACME HTTP-01
// über einen dedizierten Webroot (/var/www/acme-challenge, per Nginx-Location
// separat vom eigentlichen SPA-Root /var/www/alarmserver, da letzterer
// www-data gehört). Kein --reloadcmd: der alarmserver-User darf `systemctl
// reload nginx` nicht aufrufen ("Access denied") — ein systemd-Path-Unit auf
// dem Host beobachtet stattdessen die fullchain.pem und lädt Nginx als root
// selbst neu.
package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	// Eigene acme.sh-Instanz statt des systemweiten /etc/acme (0700, root-only) —
	// der alarmserver-Dienst läuft als eigener, unprivilegierter User (siehe
	// alarmserver.service: User=alarmserver) und hätte darauf keinen Zugriff.
	// /opt/alarmserver gehört bereits diesem User, daher hier installiert
	// (siehe deploy/setup.sh — dort muss die Installation ergänzt werden).
	acmeShPath        = "/opt/alarmserver/acme/acme.sh"
	acmeCertHome      = "/opt/alarmserver/acme/certs"
	acmeWebroot       = "/var/www/acme-challenge"
	certInstallDir    = "/etc/ssl/alarmserver"
	acmeConfigChannel = "acme" // interner Store-Key, absichtlich NICHT in knownChannels (config.go) gelistet
)

// CertificateServer serves the certificate/ACME UI's status+action endpoints.
// Settings (domain/email/ca_url) are persisted via the same ChannelConfigStore
// used for notification channels, just under a channel key that config.go's
// knownChannels never lists — so it never shows up on the generic Kanäle-Seite.
type CertificateServer struct {
	Store ChannelConfigStore
}

func NewCertificateServer(store ChannelConfigStore) *CertificateServer {
	return &CertificateServer{Store: store}
}

func (s *CertificateServer) settings(ctx context.Context) (domain, email, caURL string) {
	// No built-in defaults: ACME_EMAIL / ACME_CA_URL (config.env) are only fallbacks; values entered
	// in the UI are saved after a successful issue and win.
	email, caURL = os.Getenv("ACME_EMAIL"), os.Getenv("ACME_CA_URL")
	cc, _ := s.Store.Load(ctx, acmeConfigChannel)
	if cc == nil {
		return "", email, caURL
	}
	if v := cc.Config["domain"]; v != "" {
		domain = v
	}
	if v := cc.Config["email"]; v != "" {
		email = v
	}
	if v := cc.Config["ca_url"]; v != "" {
		caURL = v
	}
	return domain, email, caURL
}

func runAcme(args ...string) (int, string) {
	cmd := exec.Command(acmeShPath, args...)
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		code = -1
	}
	return code, string(out)
}

type certStatus struct {
	AcmeShAvailable bool   `json:"acme_sh_available"`
	CAURL           string `json:"ca_url"`
	CertExists      bool   `json:"cert_exists"`
	Domain          string `json:"domain,omitempty"`
	Issuer          string `json:"issuer,omitempty"`
	NotAfter        string `json:"not_after,omitempty"`
	DaysRemaining   *int   `json:"days_remaining,omitempty"`
	Serial          string `json:"serial,omitempty"`
}

func getStatus(caURL string) certStatus {
	_, shErr := os.Stat(acmeShPath)
	st := certStatus{AcmeShAvailable: shErr == nil, CAURL: caURL}

	data, err := os.ReadFile(certInstallDir + "/fullchain.pem")
	if err != nil {
		return st
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return st
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return st
	}

	st.CertExists = true
	st.Domain = cert.Subject.CommonName
	st.Issuer = cert.Issuer.CommonName
	st.NotAfter = cert.NotAfter.Format("2006-01-02 15:04:05 MST")
	days := int(time.Until(cert.NotAfter).Hours() / 24)
	st.DaysRemaining = &days
	st.Serial = cert.SerialNumber.Text(16)
	return st
}

func (s *CertificateServer) HandleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	_, _, caURL := s.settings(r.Context())
	writeJSON(w, getStatus(caURL))
}

var domainRe = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

func (s *CertificateServer) HandleIssue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Domain string `json:"domain"`
		Email  string `json:"email"`
		CAURL  string `json:"ca_url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	savedDomain, savedEmail, savedCA := s.settings(r.Context())
	domain := firstNonEmpty(strings.TrimSpace(body.Domain), savedDomain)
	email := firstNonEmpty(strings.TrimSpace(body.Email), savedEmail)
	caURL := firstNonEmpty(strings.TrimSpace(body.CAURL), savedCA)
	if !strings.HasPrefix(caURL, "https://") {
		http.Error(w, "ACME-CA-URL erforderlich (https://…/acme/…/directory)", http.StatusBadRequest)
		return
	}
	if email == "" {
		http.Error(w, "Account-E-Mail erforderlich", http.StatusBadRequest)
		return
	}
	if domain == "" {
		http.Error(w, "Domain erforderlich", http.StatusBadRequest)
		return
	}
	if !domainRe.MatchString(domain) {
		http.Error(w, "Domain enthält ungültige Zeichen", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(acmeShPath); err != nil {
		http.Error(w, "acme.sh nicht gefunden — den acme.sh-Client unter "+acmeShPath+" auf dem Host installieren", http.StatusInternalServerError)
		return
	}
	if _, err := os.Stat(acmeWebroot); err != nil {
		http.Error(w, "Webroot-Verzeichnis nicht gefunden: "+acmeWebroot, http.StatusInternalServerError)
		return
	}

	var log string
	_, out := runAcme("--register-account", "--server", caURL, "--accountemail", email)
	log += out

	rc, out := runAcme("--issue", "-d", domain, "--webroot", acmeWebroot,
		"--server", caURL, "--cert-home", acmeCertHome, "--keylength", "ec-256")
	log += out
	if rc != 0 && rc != 2 { // 2 = bereits gültig, keine Neuausstellung nötig
		http.Error(w, log, http.StatusInternalServerError)
		return
	}

	_ = os.MkdirAll(certInstallDir, 0o755)
	// Kein --reloadcmd hier: der alarmserver-Dienst läuft als unprivilegierter
	// User (siehe alarmserver.service, User=alarmserver) ohne Rechte, `systemctl
	// reload nginx` aufzurufen ("Access denied"). Stattdessen beobachtet ein
	// systemd-Path-Unit auf dem Host (alarmserver-cert-reload.path) die
	// fullchain.pem und lädt Nginx als root selbst neu.
	rc, out = runAcme("--install-cert", "-d", domain, "--ecc",
		"--cert-file", certInstallDir+"/cert.pem",
		"--key-file", certInstallDir+"/privkey.pem",
		"--fullchain-file", certInstallDir+"/fullchain.pem",
		"--ca-file", certInstallDir+"/ca.pem",
		"--cert-home", acmeCertHome)
	log += out
	if rc != 0 {
		http.Error(w, log, http.StatusInternalServerError)
		return
	}

	_ = s.Store.Save(r.Context(), acmeConfigChannel, true, map[string]string{
		"domain": domain, "email": email, "ca_url": caURL,
	})
	writeJSON(w, map[string]any{"ok": true, "log": log})
}

func (s *CertificateServer) HandleRenew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	domain, _, _ := s.settings(r.Context())
	if domain == "" {
		http.Error(w, "Kein Zertifikat vorhanden — zuerst ausstellen", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(acmeShPath); err != nil {
		http.Error(w, "acme.sh nicht gefunden", http.StatusInternalServerError)
		return
	}
	rc, out := runAcme("--renew", "-d", domain, "--force", "--ecc", "--cert-home", acmeCertHome)
	if rc != 0 {
		http.Error(w, out, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "log": out})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
