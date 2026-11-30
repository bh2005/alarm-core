package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// usernameRE: local account names are lower case; sign-in ignores case, @domain and DOMAIN\.
var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,63}$`)

// UsersStore is implemented by db.UserStore.
type UsersStore interface {
	List(ctx context.Context) ([]auth.User, error)
	FindByID(ctx context.Context, id int) (*auth.UserRecord, error)
	Create(ctx context.Context, p db.CreateParams) (*auth.UserRecord, error)
	SetRoles(ctx context.Context, id int, roles []string) error
	SetActive(ctx context.Context, id int, active bool) error
	SetPassword(ctx context.Context, id int, hash string) error
	RevokeSessions(ctx context.Context, id int) error
	SetProfile(ctx context.Context, id int, p auth.Profile) error
	SetRecipientID(ctx context.Context, id int, recipientID *int) error
	Delete(ctx context.Context, id int) error
	CountActiveAdminsExcept(ctx context.Context, id int) (int, error)
}

// UsersServer exposes admin-only user management. Kept separate from
// SessionServer so login/me (used by every authenticated request) and
// administration (admin-only) have distinct, easily auditable handlers.
// Every change is written to the user audit log.
type UsersServer struct {
	Store UsersStore
	Audit AuditWriter // optional
}

func NewUsersServer(store UsersStore, audit AuditWriter) *UsersServer {
	return &UsersServer{Store: store, Audit: audit}
}

func (s *UsersServer) audit(r *http.Request, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	actor := ""
	if u, ok := userFromContext(r.Context()); ok {
		actor = u.Username
	}
	_ = s.Audit.Write(r.Context(), actor, action, target, detail, clientIP(r))
}

func (s *UsersServer) HandleList(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.List(r.Context())
	if err != nil {
		http.Error(w, "could not list users", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"users": users, "roles": auth.RoleCatalog, "min_password_length": auth.MinPasswordLength})
}

func (s *UsersServer) HandleCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		Username string   `json:"username"`
		Password string   `json:"password"`
		FullName string   `json:"full_name"`
		Email    string   `json:"email"`
		Roles    []string `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	payload.Username = strings.ToLower(strings.TrimSpace(payload.Username))
	if payload.Username == "" || payload.Password == "" {
		http.Error(w, "username and password are required", http.StatusBadRequest)
		return
	}
	if !usernameRE.MatchString(payload.Username) {
		http.Error(w, "Benutzername: nur Buchstaben, Ziffern und . _ - @ (ohne Leerzeichen und ohne Domäne)", http.StatusUnprocessableEntity)
		return
	}
	if err := auth.ValidatePassword(payload.Username, payload.Password); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	hash, err := auth.HashPassword(payload.Password)
	if err != nil {
		http.Error(w, "could not hash password", http.StatusInternalServerError)
		return
	}
	rec, err := s.Store.Create(r.Context(), db.CreateParams{
		Username: payload.Username, PasswordHash: hash, FullName: strings.TrimSpace(payload.FullName),
		Email: strings.TrimSpace(payload.Email), Roles: payload.Roles,
	})
	if err != nil {
		http.Error(w, "could not create user (username may already exist)", http.StatusConflict)
		return
	}
	s.audit(r, "user_create", rec.Username, "Rollen: "+rolesText(rec.Roles))
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, rec.User)
}

// target loads the account addressed by /api/users/{id}/....
func (s *UsersServer) target(w http.ResponseWriter, r *http.Request, suffix string) (*auth.UserRecord, bool) {
	id, ok := parseIDFromPath(r.URL.Path, "/api/users/", suffix)
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return nil, false
	}
	rec, err := s.Store.FindByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			http.Error(w, "user not found", http.StatusNotFound)
		} else {
			http.Error(w, "could not load user", http.StatusInternalServerError)
		}
		return nil, false
	}
	return rec, true
}

// lastAdminGuard refuses a change that would leave no active administrator.
func (s *UsersServer) lastAdminGuard(w http.ResponseWriter, r *http.Request, rec *auth.UserRecord) bool {
	if !rec.Active || !auth.HasRole(rec.Roles, auth.RoleAdmin) {
		return true
	}
	n, err := s.Store.CountActiveAdminsExcept(r.Context(), rec.ID)
	if err != nil {
		http.Error(w, "could not check administrators", http.StatusInternalServerError)
		return false
	}
	if n == 0 {
		http.Error(w, "der letzte aktive Administrator kann nicht entfernt, gesperrt oder herabgestuft werden", http.StatusConflict)
		return false
	}
	return true
}

func isSelf(r *http.Request, rec *auth.UserRecord) bool {
	u, ok := userFromContext(r.Context())
	return ok && u.ID == rec.ID
}

// HandleSetRoles replaces the roles; the user's sessions end.
func (s *UsersServer) HandleSetRoles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/roles")
	if !ok {
		return
	}
	var payload struct {
		Roles []string `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	roles := auth.NormalizeRoles(payload.Roles)
	if auth.HasRole(rec.Roles, auth.RoleAdmin) && !auth.HasRole(roles, auth.RoleAdmin) && !s.lastAdminGuard(w, r, rec) {
		return
	}
	if err := s.Store.SetRoles(r.Context(), rec.ID, roles); err != nil {
		http.Error(w, "could not update user", http.StatusInternalServerError)
		return
	}
	s.audit(r, "roles_change", rec.Username, rolesText(rec.Roles)+" → "+rolesText(roles))
	w.WriteHeader(http.StatusNoContent)
}

// HandleSetActive (de)activates an account; its sessions end.
func (s *UsersServer) HandleSetActive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/active")
	if !ok {
		return
	}
	var payload struct {
		Active bool `json:"active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if !payload.Active {
		if isSelf(r, rec) {
			http.Error(w, "das eigene Konto kann nicht gesperrt werden", http.StatusConflict)
			return
		}
		if !s.lastAdminGuard(w, r, rec) {
			return
		}
	}
	if err := s.Store.SetActive(r.Context(), rec.ID, payload.Active); err != nil {
		http.Error(w, "could not update user", http.StatusInternalServerError)
		return
	}
	action := "user_activate"
	if !payload.Active {
		action = "user_deactivate"
	}
	s.audit(r, action, rec.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

// HandleResetPassword sets a new password for a LOCAL account; sessions end.
func (s *UsersServer) HandleResetPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/password")
	if !ok {
		return
	}
	if rec.Source != auth.SourceLocal {
		http.Error(w, "das Passwort von AD-Konten wird im Active Directory geändert", http.StatusConflict)
		return
	}
	var payload struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if err := auth.ValidatePassword(rec.Username, payload.Password); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	hash, err := auth.HashPassword(payload.Password)
	if err != nil {
		http.Error(w, "could not hash password", http.StatusInternalServerError)
		return
	}
	if err := s.Store.SetPassword(r.Context(), rec.ID, hash); err != nil {
		http.Error(w, "could not set password", http.StatusInternalServerError)
		return
	}
	s.audit(r, "password_reset", rec.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

// HandleRevokeSessions ends all sessions of a user.
func (s *UsersServer) HandleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/revoke-sessions")
	if !ok {
		return
	}
	if err := s.Store.RevokeSessions(r.Context(), rec.ID); err != nil {
		http.Error(w, "could not end sessions", http.StatusInternalServerError)
		return
	}
	s.audit(r, "sessions_revoke", rec.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

// HandleSetProfile changes name and e-mail (for AD accounts they are refreshed at the next login).
func (s *UsersServer) HandleSetProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/profile")
	if !ok {
		return
	}
	var payload struct {
		FullName  string `json:"full_name"`
		Email     string `json:"email"`
		GivenName string `json:"given_name"`
		Surname   string `json:"surname"`
		Telephone string `json:"telephone"`
		Mobile    string `json:"mobile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	t := strings.TrimSpace
	if err := s.Store.SetProfile(r.Context(), rec.ID, auth.Profile{FullName: t(payload.FullName), Email: t(payload.Email),
		GivenName: t(payload.GivenName), Surname: t(payload.Surname), Telephone: t(payload.Telephone), Mobile: t(payload.Mobile)}); err != nil {
		http.Error(w, "could not update user", http.StatusInternalServerError)
		return
	}
	s.audit(r, "profile_change", rec.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *UsersServer) HandleSetRecipient(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "/recipient")
	if !ok {
		return
	}
	var payload struct {
		RecipientID *int `json:"recipient_id"` // null to unlink
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if err := s.Store.SetRecipientID(r.Context(), rec.ID, payload.RecipientID); err != nil {
		http.Error(w, "could not update user", http.StatusInternalServerError)
		return
	}
	s.audit(r, "recipient_link", rec.Username, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *UsersServer) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.target(w, r, "")
	if !ok {
		return
	}
	if isSelf(r, rec) {
		http.Error(w, "das eigene Konto kann nicht gelöscht werden", http.StatusConflict)
		return
	}
	if !s.lastAdminGuard(w, r, rec) {
		return
	}
	if err := s.Store.Delete(r.Context(), rec.ID); err != nil {
		http.Error(w, "could not delete user", http.StatusInternalServerError)
		return
	}
	s.audit(r, "user_delete", rec.Username, rec.Source+", "+rolesText(rec.Roles))
	w.WriteHeader(http.StatusNoContent)
}

func rolesText(roles []string) string {
	if len(roles) == 0 {
		return "keine"
	}
	return strings.Join(roles, ", ")
}

// parseIDFromPath extracts the numeric ID from a path like
// "/api/users/{id}" or "/api/users/{id}/active" (suffix stripped first).
func parseIDFromPath(path, prefix, suffix string) (int, bool) {
	if !strings.HasPrefix(path, prefix) {
		return 0, false
	}
	rest := strings.TrimPrefix(path, prefix)
	if suffix != "" {
		if !strings.HasSuffix(rest, suffix) {
			return 0, false
		}
		rest = strings.TrimSuffix(rest, suffix)
	}
	rest = strings.Trim(rest, "/")
	id, err := strconv.Atoi(rest)
	if err != nil {
		return 0, false
	}
	return id, true
}
