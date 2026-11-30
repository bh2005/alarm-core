package api

import (
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// HandleAbsence serves POST /api/me/absence {"absent": true|false}: switches the caller
// inactive (absent) or active in ALL self-service groups at once.
func (s *MeServer) HandleAbsence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	recipientID, ok := s.recipientID(w, r)
	if !ok {
		return
	}
	var payload struct {
		Absent bool `json:"absent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	n, err := s.Groups.SetAllActive(r.Context(), recipientID, !payload.Absent)
	if err != nil {
		http.Error(w, "could not change status", http.StatusInternalServerError)
		return
	}
	if s.Audit != nil {
		u, _ := userFromContext(r.Context())
		state := "aktiv"
		if payload.Absent {
			state = "abwesend"
		}
		_ = s.Audit.Write(r.Context(), u.Username, "absence", u.Username, state+" in "+itoaInt(n)+" Self-Service-Gruppen", clientIP(r))
	}
	writeJSON(w, map[string]int{"groups_changed": n})
}

func itoaInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// validProfile checks the own master data; names are required (they become the recipient's name).
func validProfile(p auth.Profile) string {
	for _, v := range []string{p.GivenName, p.Surname, p.Email, p.Telephone, p.Mobile} {
		if utf8.RuneCountInString(v) > 100 {
			return "ein Feld ist zu lang (höchstens 100 Zeichen)"
		}
	}
	if p.GivenName == "" || p.Surname == "" {
		return "Vorname und Nachname sind erforderlich"
	}
	if p.Email != "" {
		if a, err := mail.ParseAddress(p.Email); err != nil || a.Address != p.Email {
			return "die E-Mail-Adresse ist ungültig"
		}
	}
	return ""
}

// HandleProfile serves POST /auth/profile: a LOCAL account changes its own master data
// (given name, surname, e-mail, phone numbers). AD accounts get their data from the
// directory at every login and cannot edit it here. If a recipient is linked, its name and
// contact data are updated too (those are the alarm contacts).
func (s *MeServer) HandleProfile(w http.ResponseWriter, r *http.Request) {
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
		http.Error(w, "die Stammdaten dieses Kontos kommen aus dem Active Directory und werden dort geändert", http.StatusConflict)
		return
	}
	var payload struct {
		GivenName string `json:"given_name"`
		Surname   string `json:"surname"`
		Email     string `json:"email"`
		Telephone string `json:"telephone"`
		Mobile    string `json:"mobile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	t := strings.TrimSpace
	p := auth.Profile{GivenName: t(payload.GivenName), Surname: t(payload.Surname), Email: t(payload.Email),
		Telephone: t(payload.Telephone), Mobile: t(payload.Mobile)}
	if msg := validProfile(p); msg != "" {
		http.Error(w, msg, http.StatusUnprocessableEntity)
		return
	}
	p.FullName = p.GivenName + " " + p.Surname
	if err := s.Users.SetProfile(r.Context(), u.ID, p); err != nil {
		http.Error(w, "could not save profile", http.StatusInternalServerError)
		return
	}
	if u.RecipientID != nil && s.Recipients != nil {
		if recs, err := s.Recipients.List(r.Context()); err == nil {
			for _, rec := range recs {
				if rec.ID == *u.RecipientID {
					_ = s.Recipients.Update(r.Context(), db.RecipientRecord{ID: rec.ID, FirstName: p.GivenName, LastName: p.Surname,
						Voice: p.Telephone, Mobile: p.Mobile, Email: p.Email, Active: rec.Active})
					break
				}
			}
		}
	}
	if s.Audit != nil {
		_ = s.Audit.Write(r.Context(), u.Username, "profile_change", u.Username, "eigene Stammdaten geändert", clientIP(r))
	}
	fresh, err := s.Users.FindByID(r.Context(), u.ID)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	m := meOf(fresh)
	if s.GroupAdmin != nil && fresh.RecipientID != nil {
		if ok, err := s.GroupAdmin(r.Context(), *fresh.RecipientID); err == nil {
			m.GroupAdmin = ok
		}
	}
	writeJSON(w, m)
}
