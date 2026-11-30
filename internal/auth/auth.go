// Package auth implements the UI's user login (username/password or AD/LDAP,
// JWT session token bound to a per-user token version). This is separate from
// the machine-to-machine API key in internal/api/auth.go — different audience,
// different threat model.
//
// Rollen (kombinierbar, Standard wie in den übrigen Projekten):
//
//	admin   – alles (Benutzer, LDAP, Zertifikat, Kanäle, API-Schlüssel)
//	konfig  – Regeln, Gruppen, Empfänger, Vorlagen, Eskalation, Webhook-Ziele
//	betrieb – Wartungsfenster und Heartbeats pflegen
//	viewer  – Dashboard, Ereignisprotokoll und Statistik lesen
//
// Ein Konto ohne Rolle darf sich anmelden, sieht aber nur einen Hinweis zur
// Freischaltung. Sitzungen sind an users.token_version gebunden: Passwortwechsel,
// Rollenänderung, Sperren und „Sitzungen beenden“ machen sie sofort ungültig.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	RoleAdmin   = "admin"
	RoleKonfig  = "konfig"
	RoleBetrieb = "betrieb"
	RoleViewer  = "viewer"

	SourceLocal = "local"
	SourceLDAP  = "ldap"

	// MinPasswordLength gilt für lokale Passwörter (Neuanlage, Zurücksetzen, Ändern).
	MinPasswordLength = 10
)

// AllRoles in der Reihenfolge, in der sie angezeigt und gespeichert werden.
var AllRoles = []string{RoleAdmin, RoleKonfig, RoleBetrieb, RoleViewer}

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrSessionInvalid     = errors.New("session invalid")
	ErrNotFound           = errors.New("not found")
	ErrWeakPassword       = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
)

// NormalizeRoles keeps only known roles, removes duplicates and sorts them in
// AllRoles order.
func NormalizeRoles(in []string) []string {
	have := map[string]bool{}
	for _, r := range in {
		have[strings.ToLower(strings.TrimSpace(r))] = true
	}
	out := []string{}
	for _, r := range AllRoles {
		if have[r] {
			out = append(out, r)
		}
	}
	return out
}

// ParseRoles reads the comma separated users.roles column.
func ParseRoles(s string) []string { return NormalizeRoles(strings.Split(s, ",")) }

// JoinRoles is the inverse of ParseRoles.
func JoinRoles(roles []string) string { return strings.Join(NormalizeRoles(roles), ",") }

// LegacyRole maps a role set to the old single users.role column (admin or viewer).
func LegacyRole(roles []string) string {
	if HasRole(roles, RoleAdmin) {
		return RoleAdmin
	}
	return RoleViewer
}

// HasRole reports whether the exact role is present (no admin shortcut).
func HasRole(roles []string, role string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

// HasAnyRole is true if the user is admin or holds at least one of the wanted roles.
func HasAnyRole(roles []string, want ...string) bool {
	if HasRole(roles, RoleAdmin) {
		return true
	}
	for _, w := range want {
		if HasRole(roles, w) {
			return true
		}
	}
	return false
}

// SamName reduces what a person typed at the login to the bare account name:
// no "DOMAIN\" prefix, no "@domain" suffix, lower case. So USER01, user01,
// user01@example.org and EXAMPLE\USER01 are the same account.
func SamName(input string) string {
	s := strings.TrimSpace(input)
	if i := strings.LastIndex(s, `\`); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.Index(s, "@"); i > 0 {
		s = s[:i]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// ValidatePassword applies the local password policy.
func ValidatePassword(username, password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return ErrWeakPassword
	}
	if strings.EqualFold(password, username) {
		return errors.New("password must not equal the username")
	}
	return nil
}

// User is the public, password-free view of a login account.
type User struct {
	ID          int        `json:"id"`
	Username    string     `json:"username"`
	FullName    string     `json:"full_name"`
	Email       string     `json:"email"`
	GivenName   string     `json:"given_name"`
	Surname     string     `json:"surname"`
	Telephone   string     `json:"telephone"`
	Mobile      string     `json:"mobile"`
	Roles       []string   `json:"roles"`
	Source      string     `json:"source"`
	Active      bool       `json:"active"`
	RecipientID *int       `json:"recipient_id"` // optional link to a recipients row for self-service
	LastLogin   *time.Time `json:"last_login"`
}

// UserRecord additionally carries the password hash and token version; only the
// store layer and the Service should ever see it.
type UserRecord struct {
	User
	PasswordHash string
	TokenVersion int
}

// Profile are the personal details kept with an account (from AD/LDAP at every login,
// or maintained by hand). They feed "Gruppen & Empfaenger -> Aus Benutzern uebernehmen".
type Profile struct {
	FullName  string
	Email     string
	GivenName string
	Surname   string
	Telephone string
	Mobile    string
}

// DirectoryUser is the outcome of a successful AD/LDAP authentication.
type DirectoryUser struct {
	Username      string
	FullName      string
	Email         string
	GivenName     string
	Surname       string
	Telephone     string
	Mobile        string
	Roles         []string // roles derived from AD groups (may be empty)
	MappingActive bool     // AD groups are mapped to roles → directory decides roles on every login
	DefaultRoles  []string // roles for users without a matching group (may be empty = no rights)
	AutoCreate    bool
}

// Directory authenticates against AD/LDAP. A nil Directory (or a Service whose
// Directory func returns nil) means LDAP is off.
type Directory interface {
	Authenticate(ctx context.Context, username, password string) (*DirectoryUser, error)
}

// UserStore is the persistence the login flow needs.
type UserStore interface {
	FindByUsername(ctx context.Context, username string) (*UserRecord, error)
	FindByID(ctx context.Context, id int) (*UserRecord, error)
	CreateDirectoryUser(ctx context.Context, username string, p Profile, roles []string) (*UserRecord, error)
	// UpdateDirectoryUser refreshes the profile; roles are only written when setRoles is true
	// (and the token version is raised if they changed).
	UpdateDirectoryUser(ctx context.Context, id int, p Profile, roles []string, setRoles bool) (*UserRecord, error)
	TouchLogin(ctx context.Context, id int) error
}

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// Claims is the JWT payload issued on login. Roles are deliberately NOT part of
// the token: they are read from the database on every request.
type Claims struct {
	Username string `json:"username"`
	UID      int    `json:"uid"`
	TV       int    `json:"tv"`
	jwt.RegisteredClaims
}

// Service issues and verifies session tokens.
type Service struct {
	Users     UserStore
	Secret    []byte
	TTL       time.Duration
	Directory func() Directory // optional; nil or returning nil = no LDAP
}

func NewService(users UserStore, secret string, ttl time.Duration) *Service {
	if ttl == 0 {
		ttl = 12 * time.Hour
	}
	return &Service{Users: users, Secret: []byte(secret), TTL: ttl}
}

func (s *Service) directory() Directory {
	if s.Directory == nil {
		return nil
	}
	return s.Directory()
}

// Login verifies the credentials and returns a session token plus the account.
//
//   - Local accounts (source=local) only ever authenticate with their local
//     password — they are never handed over to LDAP, so an AD user with the same
//     name cannot take over a local account.
//   - Directory accounts (source=ldap) and unknown names go to AD/LDAP when it is
//     enabled; a deactivated directory account stays locked.
func (s *Service) Login(ctx context.Context, username, password string) (string, *UserRecord, error) {
	if username == "" || password == "" {
		return "", nil, ErrInvalidCredentials
	}
	raw := strings.TrimSpace(username)
	sam := SamName(raw)
	if sam == "" {
		return "", nil, ErrInvalidCredentials
	}
	// The store compares case-insensitively. First what was typed (a local account may be
	// named like an e-mail address), then the bare account name (user01@domain, DOMAIN\user01).
	rec, err := s.find(ctx, raw)
	if rec == nil && err == nil && sam != strings.ToLower(raw) {
		rec, err = s.find(ctx, sam)
	}
	if err != nil {
		return "", nil, fmt.Errorf("find user: %w", err)
	}
	if rec != nil && rec.Source == SourceLocal {
		if !rec.Active || !CheckPassword(rec.PasswordHash, password) {
			return "", nil, ErrInvalidCredentials
		}
		return s.finishLogin(ctx, rec)
	}
	if rec != nil && !rec.Active {
		return "", nil, ErrInvalidCredentials
	}

	dir := s.directory()
	if dir == nil {
		return "", nil, ErrInvalidCredentials
	}
	du, err := dir.Authenticate(ctx, sam, password)
	if err != nil || du == nil {
		return "", nil, ErrInvalidCredentials
	}
	account := strings.ToLower(strings.TrimSpace(du.Username))
	if account == "" {
		account = sam
	}
	// The sign-in name (UPN prefix) can differ from the account name (sAMAccountName): find the
	// existing account by the name the directory reports, so no second account appears.
	if rec == nil && account != sam {
		other, err := s.find(ctx, account)
		if err != nil {
			return "", nil, fmt.Errorf("find user: %w", err)
		}
		if other != nil {
			if other.Source == SourceLocal || !other.Active {
				return "", nil, ErrInvalidCredentials // a local account is never taken over by an AD login
			}
			rec = other
		}
	}
	roles := NormalizeRoles(du.Roles)
	if len(roles) == 0 && (du.MappingActive || rec == nil) {
		roles = NormalizeRoles(du.DefaultRoles)
	}
	profile := Profile{FullName: du.FullName, Email: du.Email, GivenName: du.GivenName, Surname: du.Surname,
		Telephone: du.Telephone, Mobile: du.Mobile}
	if rec == nil {
		if !du.AutoCreate {
			return "", nil, ErrInvalidCredentials
		}
		rec, err = s.Users.CreateDirectoryUser(ctx, account, profile, roles)
	} else {
		// Manual roles stay untouched unless AD groups are mapped to roles.
		rec, err = s.Users.UpdateDirectoryUser(ctx, rec.ID, profile, roles, du.MappingActive)
	}
	if err != nil {
		return "", nil, fmt.Errorf("provision directory user: %w", err)
	}
	if !rec.Active {
		return "", nil, ErrInvalidCredentials
	}
	return s.finishLogin(ctx, rec)
}

// find looks an account up by name; (nil, nil) when it does not exist.
func (s *Service) find(ctx context.Context, name string) (*UserRecord, error) {
	rec, err := s.Users.FindByUsername(ctx, name)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return rec, nil
}

func (s *Service) finishLogin(ctx context.Context, rec *UserRecord) (string, *UserRecord, error) {
	_ = s.Users.TouchLogin(ctx, rec.ID)
	tok, err := s.IssueToken(rec)
	if err != nil {
		return "", nil, err
	}
	return tok, rec, nil
}

// IssueToken signs a session token for the account's current token version.
func (s *Service) IssueToken(rec *UserRecord) (string, error) {
	claims := Claims{
		Username: rec.Username,
		UID:      rec.ID,
		TV:       rec.TokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.TTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.Secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// Verify parses and validates a JWT signature/expiry, returning its claims.
func (s *Service) Verify(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		return s.Secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Name}))
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	return claims, nil
}

// Resolve validates the token AND the account behind it: the user must exist,
// be active and the token version must match (so password changes, role changes
// and deactivation take effect immediately).
func (s *Service) Resolve(ctx context.Context, tokenString string) (*UserRecord, error) {
	claims, err := s.Verify(tokenString)
	if err != nil {
		return nil, ErrSessionInvalid
	}
	rec, err := s.Users.FindByID(ctx, claims.UID)
	if err != nil || rec == nil || !rec.Active || rec.TokenVersion != claims.TV {
		return nil, ErrSessionInvalid
	}
	return rec, nil
}
