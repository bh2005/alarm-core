package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/bh2005/alarm-core/internal/auth/ldap"
	"github.com/bh2005/alarm-core/internal/db"
)

// LDAPManager is implemented by *ldap.Manager.
type LDAPManager interface {
	Get() ldap.Settings
	Public() ldap.Public
	Save(ctx context.Context, p ldap.Patch) (ldap.Public, error)
}

// AuditReader lists the user audit log (implemented by db.UserAuditStore).
type AuditReader interface {
	List(ctx context.Context, q, action string, limit int) ([]db.UserAuditEntry, error)
}

// DirectoryAdminServer serves the admin-only AD/LDAP settings, the connection
// test and the user audit log.
type DirectoryAdminServer struct {
	LDAP   LDAPManager
	Audit  AuditWriter
	Reader AuditReader
	Logger *slog.Logger
}

func (s *DirectoryAdminServer) audit(r *http.Request, action, detail string) {
	if s.Audit == nil {
		return
	}
	actor := ""
	if u, ok := userFromContext(r.Context()); ok {
		actor = u.Username
	}
	_ = s.Audit.Write(r.Context(), actor, action, "ldap", detail, clientIP(r))
}

// HandleLDAP: GET returns the settings (without bind password), PUT saves a patch.
func (s *DirectoryAdminServer) HandleLDAP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, s.LDAP.Public())
	case http.MethodPut:
		var p ldap.Patch
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		pub, err := s.LDAP.Save(r.Context(), p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		state := "aus"
		if pub.Enabled {
			state = "an"
		}
		s.audit(r, "ldap_config", "AD/LDAP-Einstellungen gespeichert (Anmeldung "+state+")")
		writeJSON(w, pub)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// HandleLDAPTest runs the diagnosis with the (possibly unsaved) settings from the
// form merged over the stored ones. Without user/password only the service bind
// is tested.
func (s *DirectoryAdminServer) HandleLDAPTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		ldap.Patch
		Username string `json:"test_username"`
		Password string `json:"test_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	cfg := payload.Patch.Merge(s.LDAP.Get())
	d := ldap.Diagnose(cfg, payload.Username, payload.Password, s.Logger)
	detail := "Verbindungstest"
	if payload.Username != "" {
		detail += " mit Benutzer " + payload.Username
	}
	if d.OK {
		detail += ": ok"
	} else {
		detail += ": fehlgeschlagen"
	}
	s.audit(r, "ldap_test", detail)
	writeJSON(w, d)
}

// HandleAudit lists the user audit log: ?q=…&action=…&limit=…
func (s *DirectoryAdminServer) HandleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := s.Reader.List(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("action"), limit)
	if err != nil {
		http.Error(w, "could not read audit log", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"entries": entries})
}
