// Package ldap implements AD/LDAP authentication for the UI login — same
// procedure as in the other projects.
//
// Two modes:
//   - Service account (bind_dn): look the user up, then bind as the found DN with the password.
//   - UPN bind (only domain): bind directly as user@domain, then read the own attributes.
//
// Empty passwords are never passed on (an LDAP bind without password is an
// anonymous bind and "succeeds"). Several servers (space/comma separated) give
// fail-over — but only for connection problems; rejected credentials are never
// retried on another server. Settings live in app_settings (key "ldap") and are
// maintained in the UI; LDAP is off by default.
package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	neturl "net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	goldap "github.com/go-ldap/ldap/v3"

	"github.com/bh2005/alarm-core/internal/auth"
)

const (
	// SettingKey is the app_settings key holding the JSON settings.
	SettingKey = "ldap"
	// nestedRule is AD's LDAP_MATCHING_RULE_IN_CHAIN (recursive group membership).
	nestedRule = "1.2.840.113556.1.4.1941"
)

var userRE = regexp.MustCompile(`^[A-Za-z0-9._\-@ ]{1,64}$`)

// Settings are the stored LDAP settings.
type Settings struct {
	Enabled       bool              `json:"enabled"`
	URL           string            `json:"url"` // ldaps://dc1:636 ldaps://dc2:636 (several = fail-over)
	BaseDN        string            `json:"base_dn"`
	Domain        string            `json:"domain"` // UPN suffix for the UPN bind (user@domain)
	BindDN        string            `json:"bind_dn"`
	BindPassword  string            `json:"bind_password"`
	UserFilter    string            `json:"user_filter"`
	CAPEM         string            `json:"ca_pem"`
	RequiredGroup string            `json:"required_group"`
	GroupRoles    map[string]string `json:"group_roles"`   // role -> AD group DN
	DefaultRoles  []string          `json:"default_roles"` // for users without matching group; empty = account without rights
	AutoCreate    bool              `json:"auto_create"`
	NestedGroups  bool              `json:"nested_groups"`
}

// Defaults returns the settings used before anything is stored.
func Defaults() Settings {
	return Settings{
		UserFilter:   "(&(objectClass=user)(sAMAccountName={username}))",
		GroupRoles:   map[string]string{},
		DefaultRoles: []string{},
		AutoCreate:   true,
		NestedGroups: true,
	}
}

// URLs splits the configured servers (space, comma or semicolon separated).
func (s Settings) URLs() []string {
	out := []string{}
	for _, u := range regexp.MustCompile(`[\s,;]+`).Split(strings.TrimSpace(s.URL), -1) {
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

// Active reports whether LDAP login is switched on and sufficiently configured.
func (s Settings) Active() bool {
	return s.Enabled && len(s.URLs()) > 0 && (s.Domain != "" || s.BindDN != "")
}

// MappingActive is true if AD groups are assigned to roles; only then the
// directory decides the roles on every login (manual roles are otherwise kept).
func (s Settings) MappingActive() bool {
	for _, g := range s.GroupRoles {
		if strings.TrimSpace(g) != "" {
			return true
		}
	}
	return false
}

// Public is the browser view: no bind password, only a flag.
type Public struct {
	Settings
	BindPassword    string `json:"-"`
	BindPasswordSet bool   `json:"bind_password_set"`
}

// Validate checks the settings before they are saved.
func (s Settings) Validate() error {
	for _, u := range s.URLs() {
		l := strings.ToLower(u)
		if !strings.HasPrefix(l, "ldap://") && !strings.HasPrefix(l, "ldaps://") {
			return errors.New("die LDAP-URL muss mit ldap:// oder ldaps:// beginnen (mehrere Server mit Leerzeichen oder Komma trennen)")
		}
	}
	if s.Enabled {
		if len(s.URLs()) == 0 {
			return errors.New("LDAP-URL fehlt")
		}
		if s.Domain == "" && s.BindDN == "" {
			return errors.New("Domain (UPN-Bind) oder Bind-DN (Service-Konto) angeben")
		}
		if s.BaseDN == "" {
			return errors.New("Base-DN fehlt")
		}
	}
	if !strings.Contains(s.UserFilter, "{username}") {
		return errors.New("der Benutzerfilter muss {username} enthalten")
	}
	for _, r := range s.DefaultRoles {
		if r == auth.RoleAdmin {
			return errors.New("die Standardrolle darf nicht „admin“ sein – Administratoren per Gruppenzuordnung festlegen")
		}
		if !auth.HasRole(auth.AllRoles, r) {
			return fmt.Errorf("Standardrolle „%s“ ungültig", r)
		}
	}
	for r := range s.GroupRoles {
		if !auth.HasRole(auth.AllRoles, r) {
			return fmt.Errorf("Rolle „%s“ ungültig", r)
		}
	}
	pem := strings.TrimSpace(s.CAPEM)
	if pem != "" && !(strings.HasPrefix(pem, "-----BEGIN CERTIFICATE-----") && strings.HasSuffix(pem, "-----END CERTIFICATE-----")) {
		return errors.New("das CA-Zertifikat muss im PEM-Format vorliegen (-----BEGIN CERTIFICATE----- …)")
	}
	return nil
}

// ── Store + Manager ─────────────────────────────────────────────────────────

// SettingsStore persists the JSON blob (implemented by db.SettingsStore).
type SettingsStore interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
}

// Manager keeps the current settings and hands out the Directory used by login.
// Changes made in the UI apply immediately — no restart needed.
type Manager struct {
	store  SettingsStore
	logger *slog.Logger
	mu     sync.RWMutex
	cur    Settings
	stored bool
}

func NewManager(store SettingsStore, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{store: store, logger: logger, cur: Defaults()}
}

// Load reads the stored settings (called at start-up).
func (m *Manager) Load(ctx context.Context) error {
	raw, ok, err := m.store.Get(ctx, SettingKey)
	if err != nil {
		return err
	}
	cur := Defaults()
	if ok {
		if err := unmarshal(raw, &cur); err != nil {
			return fmt.Errorf("ldap settings: %w", err)
		}
	}
	m.mu.Lock()
	m.cur, m.stored = cur, ok
	m.mu.Unlock()
	return nil
}

// Get returns a copy of the current settings (including the bind password).
func (m *Manager) Get() Settings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cur
}

// Public returns the settings for the browser.
func (m *Manager) Public() Public {
	s := m.Get()
	p := Public{Settings: s, BindPasswordSet: s.BindPassword != ""}
	p.Settings.BindPassword = ""
	return p
}

// Patch is a partial update; nil pointers keep the stored value. The bind
// password is only replaced when a non-empty value is sent (or cleared explicitly).
type Patch struct {
	Enabled           *bool              `json:"enabled"`
	URL               *string            `json:"url"`
	BaseDN            *string            `json:"base_dn"`
	Domain            *string            `json:"domain"`
	BindDN            *string            `json:"bind_dn"`
	BindPassword      *string            `json:"bind_password"`
	ClearBindPassword bool               `json:"clear_bind_password"`
	UserFilter        *string            `json:"user_filter"`
	CAPEM             *string            `json:"ca_pem"`
	RequiredGroup     *string            `json:"required_group"`
	GroupRoles        *map[string]string `json:"group_roles"`
	DefaultRoles      *[]string          `json:"default_roles"`
	AutoCreate        *bool              `json:"auto_create"`
	NestedGroups      *bool              `json:"nested_groups"`
}

// Merge applies the patch to a copy of s.
func (p Patch) Merge(s Settings) Settings {
	trim := func(v *string, dst *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	if p.Enabled != nil {
		s.Enabled = *p.Enabled
	}
	trim(p.URL, &s.URL)
	trim(p.BaseDN, &s.BaseDN)
	trim(p.Domain, &s.Domain)
	trim(p.BindDN, &s.BindDN)
	trim(p.UserFilter, &s.UserFilter)
	trim(p.RequiredGroup, &s.RequiredGroup)
	if p.CAPEM != nil {
		s.CAPEM = strings.TrimSpace(*p.CAPEM)
	}
	if p.BindPassword != nil && *p.BindPassword != "" {
		s.BindPassword = *p.BindPassword
	}
	if p.ClearBindPassword {
		s.BindPassword = ""
	}
	if p.GroupRoles != nil {
		m := map[string]string{}
		for r, g := range *p.GroupRoles {
			if g = strings.TrimSpace(g); g != "" {
				m[r] = g
			}
		}
		s.GroupRoles = m
	}
	if p.DefaultRoles != nil {
		s.DefaultRoles = auth.NormalizeRoles(*p.DefaultRoles)
	}
	if p.AutoCreate != nil {
		s.AutoCreate = *p.AutoCreate
	}
	if p.NestedGroups != nil {
		s.NestedGroups = *p.NestedGroups
	}
	return s
}

// Save validates, stores and activates a patch.
func (m *Manager) Save(ctx context.Context, p Patch) (Public, error) {
	next := p.Merge(m.Get())
	if err := next.Validate(); err != nil {
		return Public{}, err
	}
	raw, err := marshal(next)
	if err != nil {
		return Public{}, err
	}
	if err := m.store.Set(ctx, SettingKey, raw); err != nil {
		return Public{}, err
	}
	m.mu.Lock()
	m.cur, m.stored = next, true
	m.mu.Unlock()
	return m.Public(), nil
}

// Directory returns the authenticator for the login flow, or nil when LDAP is off.
func (m *Manager) Directory() auth.Directory {
	s := m.Get()
	if !s.Active() {
		return nil
	}
	return &Authenticator{cfg: s, logger: m.logger}
}

// ── Authentication ──────────────────────────────────────────────────────────

// Step is one line of the diagnosis log.
type Step struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Authenticator authenticates against the configured directory.
type Authenticator struct {
	cfg    Settings
	logger *slog.Logger
}

// New builds an Authenticator for fixed settings (tests, diagnosis).
func New(cfg Settings, logger *slog.Logger) *Authenticator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Authenticator{cfg: cfg, logger: logger}
}

// Authenticate implements auth.Directory.
func (a *Authenticator) Authenticate(_ context.Context, username, password string) (*auth.DirectoryUser, error) {
	return a.auth(username, password, nil)
}

type connResult struct {
	conn   *goldap.Conn
	url    string
	kind   string // "" bound | "invalid" | "unavailable"
	detail string
}

// dial opens and binds one server.
func (a *Authenticator) dial(url, user, password string) connResult {
	u, err := neturl.Parse(url)
	if err != nil {
		return connResult{kind: "unavailable", detail: err.Error()}
	}
	opts := []goldap.DialOpt{goldap.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second})}
	if strings.EqualFold(u.Scheme, "ldaps") {
		tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()}
		if pem := strings.TrimSpace(a.cfg.CAPEM); pem != "" {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(pem)) {
				return connResult{kind: "unavailable", detail: "CA-Zertifikat konnte nicht gelesen werden"}
			}
			tc.RootCAs = pool
		}
		opts = append(opts, goldap.DialWithTLSConfig(tc))
	}
	conn, err := goldap.DialURL(url, opts...)
	if err != nil {
		return connResult{kind: "unavailable", detail: err.Error()}
	}
	conn.SetTimeout(10 * time.Second)
	if err := conn.Bind(user, password); err != nil {
		conn.Close()
		if goldap.IsErrorWithCode(err, goldap.LDAPResultInvalidCredentials) {
			return connResult{kind: "invalid", detail: "Bind abgelehnt"}
		}
		return connResult{kind: "unavailable", detail: err.Error()}
	}
	return connResult{conn: conn, url: url}
}

// open tries the servers in order, but only on connection problems.
func (a *Authenticator) open(user, password string) (*goldap.Conn, string, string) {
	urls := a.cfg.URLs()
	var errs []string
	for _, u := range urls {
		r := a.dial(u, user, password)
		if r.conn != nil {
			return r.conn, r.url, ""
		}
		if r.kind == "invalid" {
			if len(urls) > 1 {
				return nil, "", fmt.Sprintf("%s (%s)", r.detail, u)
			}
			return nil, "", r.detail
		}
		if len(urls) > 1 {
			errs = append(errs, fmt.Sprintf("%s: %s", u, r.detail))
		} else {
			errs = append(errs, r.detail)
		}
		a.logger.Error("ldap_connect_error", "url", u, "error", r.detail)
	}
	if len(errs) == 0 {
		return nil, "", "keine LDAP-URL konfiguriert"
	}
	return nil, "", strings.Join(errs, " | ")
}

func step(trace *[]Step, name string, ok bool, detail string) {
	if trace != nil {
		*trace = append(*trace, Step{Step: name, OK: ok, Detail: detail})
	}
}

var errAuth = errors.New("ldap authentication failed")

func (a *Authenticator) isMember(conn *goldap.Conn, userDN string, memberOf []string, groupDN string) bool {
	if groupDN == "" {
		return false
	}
	for _, m := range memberOf {
		if strings.EqualFold(m, groupDN) {
			return true
		}
	}
	if !a.cfg.NestedGroups {
		return false
	}
	flt := fmt.Sprintf("(&(distinguishedName=%s)(memberOf:%s:=%s))", goldap.EscapeFilter(userDN), nestedRule, goldap.EscapeFilter(groupDN))
	res, err := conn.Search(goldap.NewSearchRequest(a.cfg.BaseDN, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases,
		1, 0, false, flt, []string{"distinguishedName"}, nil))
	return err == nil && len(res.Entries) > 0
}

// RolesFromGroups returns the roles whose group the user belongs to, in
// auth.AllRoles order. (Pure function, unit tested.)
func RolesFromGroups(groupRoles map[string]string, member func(groupDN string) bool) []string {
	roles := []string{}
	for _, r := range auth.AllRoles {
		if g := strings.TrimSpace(groupRoles[r]); g != "" && member(g) {
			roles = append(roles, r)
		}
	}
	return roles
}

func (a *Authenticator) auth(username, password string, trace *[]Step) (*auth.DirectoryUser, error) {
	cfg := a.cfg
	username = strings.TrimSpace(username)
	if len(cfg.URLs()) == 0 || (cfg.Domain == "" && cfg.BindDN == "") {
		step(trace, "Konfiguration", false, "LDAP-URL und (Domain oder Bind-DN) müssen gesetzt sein")
		return nil, errAuth
	}
	if password == "" || !userRE.MatchString(username) {
		step(trace, "Eingabe", false, "Benutzername/Passwort fehlen oder enthalten unzulässige Zeichen")
		return nil, errAuth
	}
	sam := strings.SplitN(username, "@", 2)[0]
	flt := strings.ReplaceAll(cfg.UserFilter, "{username}", goldap.EscapeFilter(sam))
	attrs := []string{"sAMAccountName", "displayName", "memberOf", "distinguishedName", "userPrincipalName", "mail",
		"givenName", "sn", "telephoneNumber", "mobile"}
	multi := len(cfg.URLs()) > 1

	search := func(conn *goldap.Conn) (*goldap.Entry, string) {
		res, err := conn.Search(goldap.NewSearchRequest(cfg.BaseDN, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 2, 0, false, flt, attrs, nil))
		if err != nil {
			return nil, err.Error()
		}
		if len(res.Entries) != 1 {
			return nil, fmt.Sprintf("%d Treffer für %s (erwartet: 1)", len(res.Entries), flt)
		}
		return res.Entries[0], ""
	}

	var conn *goldap.Conn
	var entry *goldap.Entry
	if cfg.BindDN != "" { // mode A: service account, search, then bind as the found DN
		c, url, e := a.open(cfg.BindDN, cfg.BindPassword)
		if c == nil {
			a.logger.Error("ldap_service_bind_failed", "error", e)
			step(trace, "Service-Konto-Bind", false, e)
			return nil, errAuth
		}
		d := cfg.BindDN
		if multi {
			d += " @ " + url
		}
		step(trace, "Service-Konto-Bind", true, d)
		en, msg := search(c)
		if en == nil {
			c.Close()
			step(trace, "Benutzer suchen", false, msg)
			return nil, errAuth
		}
		step(trace, "Benutzer suchen", true, en.DN)
		uc, _, e := a.open(en.DN, password)
		if uc == nil {
			c.Close()
			step(trace, "Passwort prüfen", false, e)
			return nil, errAuth
		}
		uc.Close()
		step(trace, "Passwort prüfen", true, "")
		conn, entry = c, en
	} else { // mode B: UPN bind
		upn := username
		if !strings.Contains(username, "@") {
			upn = username + "@" + cfg.Domain
		}
		c, url, e := a.open(upn, password)
		if c == nil {
			step(trace, "Bind als "+upn, false, e)
			return nil, errAuth
		}
		d := ""
		if multi {
			d = "Server: " + url
		}
		step(trace, "Bind als "+upn, true, d)
		en, msg := search(c)
		if en == nil {
			c.Close()
			step(trace, "Benutzer suchen", false, msg)
			return nil, errAuth
		}
		step(trace, "Benutzer suchen", true, en.DN)
		conn, entry = c, en
	}
	defer conn.Close()

	memberOf := entry.GetAttributeValues("memberOf")
	if trace != nil { // helps entering the group DNs (diagnosis only)
		sorted := append([]string(nil), memberOf...)
		sort.Strings(sorted)
		if len(sorted) > 25 {
			sorted = sorted[:25]
		}
		d := fmt.Sprintf("%d direkte Gruppen", len(memberOf))
		if len(sorted) > 0 {
			d += ": " + strings.Join(sorted, " | ")
		}
		step(trace, "Gruppen des Benutzers", true, d)
	}
	member := func(g string) bool { return a.isMember(conn, entry.DN, memberOf, g) }
	if g := strings.TrimSpace(cfg.RequiredGroup); g != "" {
		ok := member(g)
		step(trace, "Pflichtgruppe", ok, g)
		if !ok {
			a.logger.Warn("ldap_required_group_missing", "user", username)
			return nil, errAuth
		}
	}
	roles := RolesFromGroups(cfg.GroupRoles, member)
	if cfg.MappingActive() {
		d := strings.Join(roles, ", ")
		if d == "" {
			d = "keine passende Gruppe"
		}
		step(trace, "Rollen aus Gruppen", true, d)
	}
	account := entry.GetAttributeValue("sAMAccountName")
	if account == "" {
		account = sam
	}
	du := &auth.DirectoryUser{
		Username:      account,
		FullName:      entry.GetAttributeValue("displayName"),
		Email:         entry.GetAttributeValue("mail"),
		GivenName:     entry.GetAttributeValue("givenName"),
		Surname:       entry.GetAttributeValue("sn"),
		Telephone:     entry.GetAttributeValue("telephoneNumber"),
		Mobile:        entry.GetAttributeValue("mobile"),
		Roles:         roles,
		MappingActive: cfg.MappingActive(),
		DefaultRoles:  cfg.DefaultRoles,
		AutoCreate:    cfg.AutoCreate,
	}
	if len(roles) == 0 {
		if len(cfg.DefaultRoles) > 0 {
			step(trace, "Standardrolle", true, strings.Join(cfg.DefaultRoles, ", "))
		} else {
			step(trace, "Rolle", true, "keine passende Gruppe und keine Standardrolle – das Konto hat zunächst keine Rechte (ein Administrator muss es freischalten)")
		}
	}
	return du, nil
}

// Diagnosis is the result of the connection test in the UI.
type Diagnosis struct {
	OK    bool                `json:"ok"`
	Steps []Step              `json:"steps"`
	User  *auth.DirectoryUser `json:"user"`
}

// Diagnose runs a step-by-step test with the given (unsaved) settings. Without
// user it only tests the service-account bind.
func Diagnose(cfg Settings, username, password string, logger *slog.Logger) Diagnosis {
	a := New(cfg, logger)
	trace := []Step{}
	if username != "" && password != "" {
		du, _ := a.auth(username, password, &trace)
		return Diagnosis{OK: du != nil, Steps: trace, User: du}
	}
	switch {
	case len(cfg.URLs()) == 0 || (cfg.Domain == "" && cfg.BindDN == ""):
		step(&trace, "Konfiguration", false, "LDAP-URL und (Domain oder Bind-DN) müssen gesetzt sein")
	case cfg.BindDN != "":
		c, _, e := a.open(cfg.BindDN, cfg.BindPassword)
		if c != nil {
			c.Close()
			step(&trace, "Service-Konto-Bind", true, cfg.BindDN)
		} else {
			step(&trace, "Service-Konto-Bind", false, e)
		}
	default:
		step(&trace, "Konfiguration", true, "UPN-Bind: zum Testen Benutzername und Passwort eingeben")
	}
	ok := len(trace) > 0
	for _, s := range trace {
		ok = ok && s.OK
	}
	return Diagnosis{OK: ok, Steps: trace}
}
