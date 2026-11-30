package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bh2005/alarm-core/internal/auth"
)

type contextKey string

const sessionUserKey contextKey = "session_user"

// AuditWriter records user/login events (implemented by db.UserAuditStore).
type AuditWriter interface {
	Write(ctx context.Context, actor, action, target, detail, ip string) error
}

// SessionServer exposes login/me and the session middleware used to protect
// the UI-facing endpoints. Every request re-reads the account from the
// database, so role changes, deactivation and password changes apply at once.
// This is independent of the machine API key in auth.go.
type SessionServer struct {
	Auth  *auth.Service
	Audit AuditWriter // optional
	Users SessionUsers
	// GroupAdmin reports whether the recipient administers at least one group (optional).
	GroupAdmin func(ctx context.Context, recipientID int) (bool, error)

	limiter *loginLimiter
}

// SessionUsers is what the session endpoints need beyond auth.Service.
type SessionUsers interface {
	SetPassword(ctx context.Context, id int, hash string) error
	FindByID(ctx context.Context, id int) (*auth.UserRecord, error)
}

func NewSessionServer(svc *auth.Service) *SessionServer {
	return &SessionServer{Auth: svc, limiter: newLoginLimiter(8, 5*time.Minute)}
}

// audit writes best-effort; a failing audit table must never block a login.
func (s *SessionServer) audit(r *http.Request, actor, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	_ = s.Audit.Write(r.Context(), actor, action, target, detail, clientIP(r))
}

// MeResponse is what the UI learns about the logged-in account.
type MeResponse struct {
	ID          int      `json:"id"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	Email       string   `json:"email"`
	GivenName   string   `json:"given_name"`
	Surname     string   `json:"surname"`
	Telephone   string   `json:"telephone"`
	Mobile      string   `json:"mobile"`
	Roles       []string `json:"roles"`
	Source      string   `json:"source"`
	NoRights    bool     `json:"no_rights"` // account exists but holds no role yet
	RecipientID *int     `json:"recipient_id"`
	GroupAdmin  bool     `json:"group_admin"` // administers at least one group (may manage its alarms and members)
}

func meOf(u *auth.UserRecord) MeResponse {
	roles := u.Roles
	if roles == nil {
		roles = []string{}
	}
	return MeResponse{ID: u.ID, Username: u.Username, FullName: u.FullName, Email: u.Email,
		GivenName: u.GivenName, Surname: u.Surname, Telephone: u.Telephone, Mobile: u.Mobile, Roles: roles,
		Source: u.Source, NoRights: len(roles) == 0, RecipientID: u.RecipientID}
}

// me builds the account view including the group-admin flag.
func (s *SessionServer) me(ctx context.Context, u *auth.UserRecord) MeResponse {
	m := meOf(u)
	if s.GroupAdmin != nil && u.RecipientID != nil {
		if ok, err := s.GroupAdmin(ctx, *u.RecipientID); err == nil {
			m.GroupAdmin = ok
		}
	}
	return m
}

func (s *SessionServer) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		s.audit(r, payload.Username, "login_blocked", payload.Username, "zu viele Fehlversuche")
		http.Error(w, "too many failed attempts — try again later", http.StatusTooManyRequests)
		return
	}
	token, rec, err := s.Auth.Login(r.Context(), strings.TrimSpace(payload.Username), payload.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.limiter.fail(ip)
			s.audit(r, payload.Username, "login_failed", payload.Username, "")
			http.Error(w, "invalid username or password", http.StatusUnauthorized)
			return
		}
		http.Error(w, "login failed", http.StatusInternalServerError)
		return
	}
	s.limiter.reset(ip)
	detail := rec.Source
	if len(rec.Roles) == 0 {
		detail += ", ohne Rechte"
	}
	s.audit(r, rec.Username, "login", rec.Username, detail)
	writeJSON(w, map[string]any{"token": token, "user": s.me(r.Context(), rec)})
}

func (s *SessionServer) HandleMe(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, s.me(r.Context(), u))
}

// HandlePassword lets a local user change their own password. All sessions
// (including this one) end; the response carries a fresh token.
func (s *SessionServer) HandlePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, ok := userFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if u.Source != auth.SourceLocal {
		http.Error(w, "das Passwort dieses Kontos wird im Active Directory geändert", http.StatusConflict)
		return
	}
	var payload struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if !auth.CheckPassword(u.PasswordHash, payload.Current) {
		s.audit(r, u.Username, "password_change_failed", u.Username, "aktuelles Passwort falsch")
		http.Error(w, "das aktuelle Passwort ist falsch", http.StatusForbidden)
		return
	}
	if err := auth.ValidatePassword(u.Username, payload.New); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	hash, err := auth.HashPassword(payload.New)
	if err != nil {
		http.Error(w, "could not hash password", http.StatusInternalServerError)
		return
	}
	if err := s.Users.SetPassword(r.Context(), u.ID, hash); err != nil {
		http.Error(w, "could not change password", http.StatusInternalServerError)
		return
	}
	fresh, err := s.Users.FindByID(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "could not reload account", http.StatusInternalServerError)
		return
	}
	token, err := s.Auth.IssueToken(fresh)
	if err != nil {
		http.Error(w, "could not issue token", http.StatusInternalServerError)
		return
	}
	s.audit(r, u.Username, "password_change", u.Username, "eigenes Passwort geändert")
	writeJSON(w, map[string]string{"token": token})
}

// RequireSession accepts any valid session of an active account — also an
// account without roles (it must be able to read /auth/me and change its
// password; every other endpoint needs a role).
func (s *SessionServer) RequireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := s.resolve(r)
		if u == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		setAccessUser(r.Context(), u.Username)
		next(w, r.WithContext(context.WithValue(r.Context(), sessionUserKey, u)))
	}
}

func (s *SessionServer) resolve(r *http.Request) *auth.UserRecord {
	token := bearerToken(r)
	if token == "" {
		return nil
	}
	u, err := s.Auth.Resolve(r.Context(), token)
	if err != nil {
		return nil
	}
	return u
}

// HasValidSession reports whether the request carries a valid session of an
// account that holds at least one role, without writing any response. Used to
// build endpoints reachable by both the UI (session token) and machine clients
// (API key) — e.g. announcements and acknowledgements.
func (s *SessionServer) HasValidSession(r *http.Request) bool {
	u := s.resolve(r)
	return u != nil && len(u.Roles) > 0
}

// SessionUser returns the account behind a valid session token, or nil when
// the request carries none (e.g. a machine client with an API key).
func (s *SessionServer) SessionUser(r *http.Request) *auth.UserRecord {
	return s.resolve(r)
}

// RequireAnyRole needs a valid session and at least one role.
func (s *SessionServer) RequireAnyRole(next http.HandlerFunc) http.HandlerFunc {
	return s.RequireSession(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFromContext(r.Context())
		if len(u.Roles) == 0 {
			http.Error(w, "forbidden: no rights yet", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// RequireRole needs one of the given roles (admin always passes).
func (s *SessionServer) RequireRole(next http.HandlerFunc, roles ...string) http.HandlerFunc {
	return s.RequireSession(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFromContext(r.Context())
		if !auth.HasAnyRole(u.Roles, roles...) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// RequireRoleRW applies different roles to reading (GET/HEAD/OPTIONS) and
// changing requests (admin always passes).
func (s *SessionServer) RequireRoleRW(next http.HandlerFunc, read, write []string) http.HandlerFunc {
	return s.RequireSession(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFromContext(r.Context())
		need := write
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			need = read
		}
		if !auth.HasAnyRole(u.Roles, need...) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// RequireRoleRWOrGroupAdmin is like RequireRoleRW, but reading is also allowed for group
// administrators (they need the recipient list to manage their group's members).
func (s *SessionServer) RequireRoleRWOrGroupAdmin(next http.HandlerFunc, read, write []string) http.HandlerFunc {
	return s.RequireSession(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFromContext(r.Context())
		need := write
		isRead := false
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			need, isRead = read, true
		}
		allowed := auth.HasAnyRole(u.Roles, need...)
		if !allowed && isRead && s.GroupAdmin != nil && u.RecipientID != nil {
			if ok, err := s.GroupAdmin(r.Context(), *u.RecipientID); err == nil && ok {
				allowed = true
			}
		}
		if !allowed {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// RequireAdmin needs the admin role.
func (s *SessionServer) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.RequireRole(next)
}

func userFromContext(ctx context.Context) (*auth.UserRecord, bool) {
	u, ok := ctx.Value(sessionUserKey).(*auth.UserRecord)
	return u, ok && u != nil
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if strings.HasPrefix(header, "Bearer ") {
		return strings.TrimPrefix(header, "Bearer ")
	}
	return ""
}

// clientIP prefers the address set by the reverse proxy (nginx).
func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Real-IP"); v != "" {
		return v
	}
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// loginLimiter blocks an address after too many failed logins in a window
// (protects local passwords and the AD accounts from lock-out by guessing).
type loginLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

func newLoginLimiter(max int, window time.Duration) *loginLimiter {
	return &loginLimiter{max: max, window: window, fails: map[string][]time.Time{}}
}

func (l *loginLimiter) prune(key string, now time.Time) {
	kept := l.fails[key][:0]
	for _, t := range l.fails[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, key)
		return
	}
	l.fails[key] = kept
}

func (l *loginLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(key, time.Now())
	return len(l.fails[key]) < l.max
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.fails[key], time.Now())
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
