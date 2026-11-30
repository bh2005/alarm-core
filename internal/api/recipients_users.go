package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// RecipientUsers is the part of the user store the "take over users" feature needs
// (implemented by db.UserStore).
type RecipientUsers interface {
	List(ctx context.Context) ([]auth.User, error)
	FindByID(ctx context.Context, id int) (*auth.UserRecord, error)
	SetRecipientID(ctx context.Context, id int, recipientID *int) error
}

// RecipientGroups adds a new recipient to groups (implemented by db.GroupStore).
type RecipientGroups interface {
	List(ctx context.Context) ([]db.Group, error)
	AddMember(ctx context.Context, groupID, recipientID int, role string) error
}

// DeriveName returns first and last name of an account: the profile fields
// (AD givenName/sn) if both are set, otherwise parsed from the display name
// ("Nachname, Vorname" or "Vorname Nachname"). Empty strings if not derivable.
func DeriveName(u auth.User) (first, last string) {
	g, s := strings.TrimSpace(u.GivenName), strings.TrimSpace(u.Surname)
	if g != "" && s != "" {
		return g, s
	}
	n := strings.TrimSpace(u.FullName)
	if n == "" {
		return "", ""
	}
	if i := strings.Index(n, ","); i > 0 {
		return strings.TrimSpace(n[i+1:]), strings.TrimSpace(n[:i])
	}
	parts := strings.Fields(n)
	if len(parts) < 2 {
		return "", ""
	}
	return strings.Join(parts[:len(parts)-1], " "), parts[len(parts)-1]
}

// candidate is one account in the "take over users" list.
type candidate struct {
	ID            int    `json:"id"`
	Username      string `json:"username"`
	FullName      string `json:"full_name"`
	Source        string `json:"source"`
	Active        bool   `json:"active"`
	FirstName     string `json:"first_name"`
	LastName      string `json:"last_name"`
	Voice         string `json:"voice"`
	Mobile        string `json:"mobile"`
	Email         string `json:"email"`
	RecipientID   *int   `json:"recipient_id"`
	RecipientName string `json:"recipient_name,omitempty"`
}

// HandleCandidates serves GET /api/recipients/candidates: all login accounts with the
// recipient fields derived from their profile, and whether they are already linked.
func (s *RecipientsServer) HandleCandidates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Users == nil {
		http.Error(w, "not available", http.StatusNotImplemented)
		return
	}
	users, err := s.Users.List(r.Context())
	if err != nil {
		http.Error(w, "could not list users", http.StatusInternalServerError)
		return
	}
	names := map[int]string{}
	if recs, err := s.Store.List(r.Context()); err == nil {
		for _, rec := range recs {
			names[rec.ID] = rec.FirstName + " " + rec.LastName
		}
	}
	out := make([]candidate, 0, len(users))
	for _, u := range users {
		first, last := DeriveName(u)
		c := candidate{ID: u.ID, Username: u.Username, FullName: u.FullName, Source: u.Source, Active: u.Active,
			FirstName: first, LastName: last, Voice: u.Telephone, Mobile: u.Mobile, Email: u.Email, RecipientID: u.RecipientID}
		if u.RecipientID != nil {
			c.RecipientName = names[*u.RecipientID]
		}
		out = append(out, c)
	}
	writeJSON(w, map[string]any{"users": out})
}

type fromUserItem struct {
	UserID    int    `json:"user_id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Voice     string `json:"voice"`
	Mobile    string `json:"mobile"`
	Email     string `json:"email"`
}

type membership struct {
	GroupID int    `json:"group_id"`
	Role    string `json:"role"`
}

type fromUserResult struct {
	UserID      int    `json:"user_id"`
	Username    string `json:"username"`
	Status      string `json:"status"` // created | linked | skipped
	RecipientID int    `json:"recipient_id,omitempty"`
	Message     string `json:"message"`
}

// HandleFromUsers serves POST /api/recipients/from-users: creates a recipient for each
// selected account (or links it to an existing recipient with the same e-mail/mobile),
// links the account to it (needed for "Mein Einsatz") and adds it to the chosen groups
// with the chosen role per group.
func (s *RecipientsServer) HandleFromUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Users == nil {
		http.Error(w, "not available", http.StatusNotImplemented)
		return
	}
	var payload struct {
		Items       []fromUserItem `json:"items"`
		Memberships []membership   `json:"memberships"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Items) == 0 {
		http.Error(w, "items are required", http.StatusBadRequest)
		return
	}
	for _, m := range payload.Memberships {
		if m.GroupID <= 0 {
			http.Error(w, "invalid group", http.StatusBadRequest)
			return
		}
	}

	names := map[int]string{}
	if s.Groups != nil {
		if gs, err := s.Groups.List(r.Context()); err == nil {
			for _, g := range gs {
				names[g.ID] = g.Name
			}
		}
	}
	results := make([]fromUserResult, 0, len(payload.Items))
	for _, it := range payload.Items {
		results = append(results, s.takeOver(r, it, payload.Memberships, names))
	}
	writeJSON(w, map[string]any{"results": results})
}

func (s *RecipientsServer) takeOver(r *http.Request, it fromUserItem, mems []membership, names map[int]string) fromUserResult {
	ctx := r.Context()
	res := fromUserResult{UserID: it.UserID, Status: "skipped"}
	rec, err := s.Users.FindByID(ctx, it.UserID)
	if err != nil {
		res.Message = "Benutzer nicht gefunden"
		return res
	}
	res.Username = rec.Username
	if !rec.Active {
		res.Message = "Benutzer ist gesperrt"
		return res
	}
	if rec.RecipientID != nil {
		res.Message = "bereits mit einem Empfänger verknüpft"
		return res
	}
	t := strings.TrimSpace
	first, last := t(it.FirstName), t(it.LastName)
	if first == "" || last == "" {
		f, l := DeriveName(rec.User)
		if first == "" {
			first = f
		}
		if last == "" {
			last = l
		}
	}
	voice, mobile, email := t(it.Voice), t(it.Mobile), t(it.Email)
	if voice == "" {
		voice = rec.Telephone
	}
	if mobile == "" {
		mobile = rec.Mobile
	}
	if email == "" {
		email = rec.Email
	}

	// Same person already entered by hand? Link instead of creating a duplicate.
	var existing *db.RecipientRecord
	if email != "" {
		existing, _ = s.Store.FindByEmail(ctx, email)
	}
	if existing == nil && mobile != "" {
		existing, _ = s.Store.FindByMobile(ctx, mobile)
	}

	var recipientID int
	if existing != nil {
		recipientID = existing.ID
		res.Status = "linked"
		res.Message = fmt.Sprintf("mit vorhandenem Empfänger %s %s verknüpft", existing.FirstName, existing.LastName)
	} else {
		if first == "" || last == "" {
			res.Message = "Vor- und Nachname fehlen — bitte eintragen"
			return res
		}
		created, err := s.Store.Create(ctx, db.RecipientRecord{FirstName: first, LastName: last, Voice: voice, Mobile: mobile, Email: email, Active: true})
		if err != nil {
			res.Message = "Empfänger konnte nicht angelegt werden"
			return res
		}
		recipientID = created.ID
		res.Status = "created"
		res.Message = fmt.Sprintf("Empfänger %s %s angelegt", first, last)
	}
	res.RecipientID = recipientID

	if err := s.Users.SetRecipientID(ctx, rec.ID, &recipientID); err != nil {
		res.Status, res.Message = "skipped", "Verknüpfung mit dem Benutzer fehlgeschlagen"
		return res
	}
	var groupNotes []string
	for _, m := range mems {
		role := db.NormalizeGroupRole(m.Role)
		if s.Groups == nil {
			break
		}
		label := names[m.GroupID]
		if label == "" {
			label = fmt.Sprintf("Gruppe %d", m.GroupID)
		}
		if err := s.Groups.AddMember(ctx, m.GroupID, recipientID, role); err != nil {
			groupNotes = append(groupNotes, label+": Fehler")
			continue
		}
		groupNotes = append(groupNotes, fmt.Sprintf("%s (%s)", label, role))
	}
	if len(groupNotes) > 0 {
		res.Message += "; " + strings.Join(groupNotes, ", ")
	}
	if s.Audit != nil {
		actor := ""
		if u, ok := userFromContext(ctx); ok {
			actor = u.Username
		}
		_ = s.Audit.Write(ctx, actor, "recipient_from_user", rec.Username, res.Status+": "+res.Message, clientIP(r))
	}
	return res
}
