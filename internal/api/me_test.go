package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// memSelf is an in-memory MeSelfServiceStore.
type memSelf struct {
	groups map[int]*db.SelfServiceGroup
}

func (m *memSelf) GroupsForRecipient(context.Context, int) ([]db.SelfServiceGroup, error) {
	out := []db.SelfServiceGroup{}
	for _, g := range m.groups {
		out = append(out, *g)
	}
	return out, nil
}
func (m *memSelf) SetActive(_ context.Context, gid, _ int, active bool) error {
	g := m.groups[gid]
	if g == nil || !g.SelfService {
		return context.Canceled
	}
	g.Active = active
	return nil
}
func (m *memSelf) SetAllActive(_ context.Context, _ int, active bool) (int, error) {
	n := 0
	for _, g := range m.groups {
		if g.SelfService {
			g.Active = active
			n++
		}
	}
	return n, nil
}

func meEnv(t *testing.T) (*env, *MeServer, *memSelf, *memRecipients) {
	e := newEnv()
	ms := &memSelf{groups: map[int]*db.SelfServiceGroup{
		1: {ID: 1, Name: "Bereitschaft", Active: true, SelfService: true, Role: "user"},
		2: {ID: 2, Name: "Leitung", Active: true, SelfService: false, Role: "admin"},
		3: {ID: 3, Name: "Schicht", Active: true, SelfService: true, Role: "user"},
	}}
	mr := &memRecipients{list: []db.RecipientRecord{{ID: 5, FirstName: "Alt", LastName: "Name", Active: true}}}
	srv := NewMeServer(e.store, ms)
	srv.Recipients, srv.Audit = mr, e.audit
	return e, srv, ms, mr
}

func TestAbsence_SwitchesAllSelfServiceGroupsOnly(t *testing.T) {
	e, srv, ms, _ := meEnv(t)
	u := e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	linkRecipient(u, 5)
	h := e.sess.RequireAnyRole(srv.HandleAbsence)
	tk := e.token(t, "vie", "long-enough-pw")

	rec := do(h, "POST", "/api/me/absence", tk, map[string]any{"absent": true})
	var out map[string]int
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out["groups_changed"] != 2 {
		t.Fatalf("absence on: %d %s", rec.Code, rec.Body.String())
	}
	if ms.groups[1].Active || ms.groups[3].Active {
		t.Fatal("self-service groups must be inactive while absent")
	}
	if !ms.groups[2].Active {
		t.Fatal("a group without self-service must not be touched")
	}
	do(h, "POST", "/api/me/absence", tk, map[string]any{"absent": false})
	if !ms.groups[1].Active || !ms.groups[3].Active {
		t.Fatal("absence off must reactivate the self-service groups")
	}
	if !e.audit.has("absence:vie") {
		t.Fatalf("audit: %v", e.audit.entries)
	}
}

func TestAbsence_NeedsLinkedRecipient(t *testing.T) {
	e, srv, _, _ := meEnv(t)
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer) // nicht verknüpft
	h := e.sess.RequireAnyRole(srv.HandleAbsence)
	if got := do(h, "POST", "/api/me/absence", e.token(t, "vie", "long-enough-pw"), map[string]any{"absent": true}).Code; got != 403 {
		t.Fatalf("unlinked account: %d, want 403", got)
	}
}

func TestProfile_LocalAccountEditsOwnDataAndRecipientFollows(t *testing.T) {
	e, srv, _, mr := meEnv(t)
	u := e.store.add(t, "anna", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	linkRecipient(u, 5)
	h := e.sess.RequireSession(srv.HandleProfile)
	tk := e.token(t, "anna", "long-enough-pw")

	rec := do(h, "POST", "/auth/profile", tk, map[string]any{"given_name": " Anna ", "surname": "Beispiel", "email": "anna@example.com", "telephone": "+49 561 1", "mobile": "+49 151 2"})
	if rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	// Konto: Profil gespeichert (memUsers.SetProfile ist ein Stub → hier nur Antwort/Empfänger/Audit prüfen)
	got := mr.list[0]
	if got.FirstName != "Anna" || got.LastName != "Beispiel" || got.Voice != "+49 561 1" || got.Mobile != "+49 151 2" || got.Email != "anna@example.com" {
		t.Fatalf("linked recipient must follow: %+v", got)
	}
	if !got.Active {
		t.Fatal("the recipient's active flag must stay as it was")
	}
	if !e.audit.has("profile_change:anna") {
		t.Fatalf("audit: %v", e.audit.entries)
	}
}

func TestProfile_ValidationAndADRefused(t *testing.T) {
	e, srv, _, _ := meEnv(t)
	e.store.add(t, "anna", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	ad := e.store.add(t, "ad", "", auth.SourceLDAP, auth.RoleViewer)
	h := e.sess.RequireSession(srv.HandleProfile)
	tk := e.token(t, "anna", "long-enough-pw")

	for name, body := range map[string]map[string]any{
		"no names":  {"given_name": "", "surname": ""},
		"no surnam": {"given_name": "Anna", "surname": ""},
		"bad mail":  {"given_name": "Anna", "surname": "B", "email": "kein-mail"},
		"mail+name": {"given_name": "Anna", "surname": "B", "email": "Anna B <a@b.de>"},
		"too long":  {"given_name": string(make([]rune, 101)), "surname": "B"},
	} {
		if got := do(h, "POST", "/auth/profile", tk, body).Code; got != 422 {
			t.Errorf("%s: %d, want 422", name, got)
		}
	}
	adTok, _ := e.svc.IssueToken(ad)
	if got := do(h, "POST", "/auth/profile", adTok, map[string]any{"given_name": "A", "surname": "B"}).Code; got != 409 {
		t.Errorf("AD account: %d, want 409", got)
	}
}
