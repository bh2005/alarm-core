package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// ── Fakes ───────────────────────────────────────────────────────────────────

type memGroups struct {
	groups  []db.Group
	members map[int]map[int]string // group -> recipient -> role
}

func newMemGroups() *memGroups {
	return &memGroups{
		groups:  []db.Group{{ID: 1, Name: "G1"}, {ID: 2, Name: "G2"}},
		members: map[int]map[int]string{1: {}, 2: {}},
	}
}
func (g *memGroups) List(context.Context) ([]db.Group, error) {
	return append([]db.Group{}, g.groups...), nil
}
func (g *memGroups) Create(_ context.Context, name, d string) (db.Group, error) {
	x := db.Group{ID: len(g.groups) + 1, Name: name, Description: d}
	g.groups = append(g.groups, x)
	return x, nil
}
func (g *memGroups) Update(context.Context, int, string, string, bool) error { return nil }
func (g *memGroups) Delete(_ context.Context, id int) error {
	for i := range g.groups {
		if g.groups[i].ID == id {
			g.groups = append(g.groups[:i], g.groups[i+1:]...)
			break
		}
	}
	return nil
}
func (g *memGroups) ListMembers(_ context.Context, id int) ([]db.Member, error) {
	out := []db.Member{}
	for rid, role := range g.members[id] {
		out = append(out, db.Member{RecipientID: rid, Role: role, Active: true})
	}
	return out, nil
}
func (g *memGroups) AddMember(_ context.Context, gid, rid int, role string) error {
	g.members[gid][rid] = role
	return nil
}
func (g *memGroups) RemoveMember(_ context.Context, gid, rid int) error {
	delete(g.members[gid], rid)
	return nil
}
func (g *memGroups) MemberRoles(_ context.Context, rid int) (map[int]string, error) {
	out := map[int]string{}
	for gid, m := range g.members {
		if r, ok := m[rid]; ok {
			out[gid] = r
		}
	}
	return out, nil
}

type memRecipients struct {
	list []db.RecipientRecord
	next int
}

func (m *memRecipients) List(context.Context) ([]db.RecipientRecord, error) { return m.list, nil }
func (m *memRecipients) Create(_ context.Context, r db.RecipientRecord) (db.RecipientRecord, error) {
	m.next++
	r.ID = 100 + m.next
	m.list = append(m.list, r)
	return r, nil
}
func (m *memRecipients) Update(_ context.Context, r db.RecipientRecord) error {
	for i := range m.list {
		if m.list[i].ID == r.ID {
			m.list[i] = r
		}
	}
	return nil
}
func (m *memRecipients) Delete(context.Context, int) error { return nil }
func (m *memRecipients) FindByEmail(_ context.Context, e string) (*db.RecipientRecord, error) {
	for i := range m.list {
		if e != "" && strings.EqualFold(m.list[i].Email, e) {
			return &m.list[i], nil
		}
	}
	return nil, nil
}
func (m *memRecipients) FindByMobile(_ context.Context, mob string) (*db.RecipientRecord, error) {
	for i := range m.list {
		if mob != "" && m.list[i].Mobile == mob {
			return &m.list[i], nil
		}
	}
	return nil, nil
}

func linkRecipient(u *auth.UserRecord, id int) { u.RecipientID = &id }

// ── Namen ───────────────────────────────────────────────────────────────────

func TestDeriveName(t *testing.T) {
	cases := []struct {
		u           auth.User
		first, last string
	}{
		{auth.User{GivenName: "Anna", Surname: "Beispiel", FullName: "ignored"}, "Anna", "Beispiel"},
		{auth.User{FullName: "Beispiel, Anna Maria"}, "Anna Maria", "Beispiel"},
		{auth.User{FullName: "Anna Maria Beispiel"}, "Anna Maria", "Beispiel"},
		{auth.User{GivenName: "Anna", FullName: "Anna Beispiel"}, "Anna", "Beispiel"}, // nur eines der Felder → Anzeigename
		{auth.User{FullName: "Einwort"}, "", ""},
		{auth.User{}, "", ""},
	}
	for _, c := range cases {
		f, l := DeriveName(c.u)
		if f != c.first || l != c.last {
			t.Errorf("%+v → %q %q, want %q %q", c.u, f, l, c.first, c.last)
		}
	}
}

// ── Gruppenrechte ───────────────────────────────────────────────────────────

func groupEnv(t *testing.T) (*env, *GroupsServer, *memGroups) {
	e := newEnv()
	mg := newMemGroups()
	gs := NewGroupsServer(mg)
	gs.Audit = e.audit
	return e, gs, mg
}

func TestGroups_PermissionMatrix(t *testing.T) {
	e, gs, mg := groupEnv(t)
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	vie := e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	gad := e.store.add(t, "gad", "long-enough-pw", auth.SourceLocal, auth.RoleViewer) // Gruppen-Admin von G1
	linkRecipient(vie, 11)
	linkRecipient(gad, 12)
	mg.members[1][11] = db.GroupRoleUser // vie ist nur "user" in G1
	mg.members[1][12] = db.GroupRoleAdmin
	mg.members[2][12] = db.GroupRoleUser // in G2 nur user
	h := e.sess.RequireAnyRole(gs.HandleItem)
	hm := e.sess.RequireAnyRole(gs.HandleMembers)
	hmi := e.sess.RequireAnyRole(gs.HandleMemberItem)
	hc := e.sess.RequireAnyRole(gs.HandleCollection)
	body := map[string]any{"name": "neu", "description": "x"}

	type c struct {
		user, what string
		want       int
	}
	tok := map[string]string{}
	for _, u := range []string{"adm", "kon", "vie", "gad"} {
		tok[u] = e.token(t, u, "long-enough-pw")
	}
	for _, x := range []c{
		{"adm", "put1", 204}, {"kon", "put2", 204}, {"gad", "put1", 204}, {"gad", "put2", 403}, {"vie", "put1", 403},
		{"gad", "post-group", 403}, {"kon", "post-group", 201}, {"vie", "post-group", 403},
		{"gad", "del1", 403}, {"kon", "del1", 204},
		{"gad", "addmember1", 201}, {"gad", "addmember2", 403}, {"vie", "addmember1", 403}, {"kon", "addmember2", 201},
		{"gad", "rmmember1", 204}, {"gad", "rmmember2", 403}, {"vie", "rmmember1", 403},
	} {
		var code int
		switch x.what {
		case "put1":
			code = do(h, "PUT", "/api/groups/1", tok[x.user], body).Code
		case "put2":
			code = do(h, "PUT", "/api/groups/2", tok[x.user], body).Code
		case "post-group":
			code = do(hc, "POST", "/api/groups", tok[x.user], body).Code
		case "del1":
			code = do(h, "DELETE", "/api/groups/1", tok[x.user], nil).Code
		case "addmember1":
			code = do(hm, "POST", "/api/groups/1/members", tok[x.user], map[string]any{"recipient_id": 20, "role": "user"}).Code
		case "addmember2":
			code = do(hm, "POST", "/api/groups/2/members", tok[x.user], map[string]any{"recipient_id": 20, "role": "user"}).Code
		case "rmmember1":
			code = do(hmi, "DELETE", "/api/groups/1/members/20", tok[x.user], nil).Code
		case "rmmember2":
			code = do(hmi, "DELETE", "/api/groups/2/members/20", tok[x.user], nil).Code
		}
		if code != x.want {
			t.Errorf("%s %s: %d, want %d", x.user, x.what, code, x.want)
		}
	}
}

func TestGroups_ListShowsMyRolePerGroup(t *testing.T) {
	e, gs, mg := groupEnv(t)
	u := e.store.add(t, "gad", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	linkRecipient(u, 12)
	mg.members[1][12] = db.GroupRoleAdmin
	mg.members[2][12] = db.GroupRoleUser
	rec := do(e.sess.RequireAnyRole(gs.HandleCollection), "GET", "/api/groups", e.token(t, "gad", "long-enough-pw"), nil)
	var out struct{ Groups []db.Group }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Groups) != 2 || out.Groups[0].MyRole != "admin" || out.Groups[1].MyRole != "user" {
		t.Fatalf("my_role per group wrong: %s", rec.Body.String())
	}
}

func TestGroups_MemberRoleCanBeChangedByUpsert(t *testing.T) {
	e, gs, mg := groupEnv(t)
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	hm := e.sess.RequireAnyRole(gs.HandleMembers)
	tk := e.token(t, "kon", "long-enough-pw")
	do(hm, "POST", "/api/groups/1/members", tk, map[string]any{"recipient_id": 5, "role": "user"})
	do(hm, "POST", "/api/groups/1/members", tk, map[string]any{"recipient_id": 5, "role": "admin"})
	if mg.members[1][5] != "admin" {
		t.Fatalf("role = %q, want admin", mg.members[1][5])
	}
	do(hm, "POST", "/api/groups/1/members", tk, map[string]any{"recipient_id": 6, "role": "boss"}) // ungültig → user
	if mg.members[1][6] != "user" {
		t.Fatalf("unknown role must fall back to user, got %q", mg.members[1][6])
	}
	if !e.audit.has("group_member_set:group 1") {
		t.Fatalf("audit: %v", e.audit.entries)
	}
}

func TestRecipientsRead_GroupAdminMayReadButNotWrite(t *testing.T) {
	e, _, mg := groupEnv(t)
	gad := e.store.add(t, "gad", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	vie := e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	linkRecipient(gad, 12)
	linkRecipient(vie, 11)
	mg.members[1][12] = db.GroupRoleAdmin
	mg.members[1][11] = db.GroupRoleUser
	e.sess.GroupAdmin = func(_ context.Context, rid int) (bool, error) {
		for _, m := range mg.members {
			if m[rid] == db.GroupRoleAdmin {
				return true, nil
			}
		}
		return false, nil
	}
	rs := NewRecipientsServer(&memRecipients{})
	h := e.sess.RequireRoleRWOrGroupAdmin(rs.HandleCollection, []string{auth.RoleKonfig, auth.RoleBetrieb}, []string{auth.RoleKonfig})
	if got := do(h, "GET", "/api/recipients", e.token(t, "gad", "long-enough-pw"), nil).Code; got != 200 {
		t.Errorf("group admin read: %d, want 200", got)
	}
	if got := do(h, "POST", "/api/recipients", e.token(t, "gad", "long-enough-pw"), map[string]any{"first_name": "a", "last_name": "b"}).Code; got != 403 {
		t.Errorf("group admin write: %d, want 403", got)
	}
	if got := do(h, "GET", "/api/recipients", e.token(t, "vie", "long-enough-pw"), nil).Code; got != 403 {
		t.Errorf("plain member read: %d, want 403", got)
	}
}

// ── Aus Benutzern übernehmen ────────────────────────────────────────────────

func fromUsersEnv(t *testing.T) (*env, *RecipientsServer, *memRecipients, *memGroups) {
	e := newEnv()
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	mr, mg := &memRecipients{}, newMemGroups()
	rs := NewRecipientsServer(mr)
	rs.Users, rs.Groups, rs.Audit = e.store, mg, e.audit
	return e, rs, mr, mg
}

type results struct {
	Results []fromUserResult `json:"results"`
}

func TestFromUsers_CreatesLinksAndAddsToGroupsWithRole(t *testing.T) {
	e, rs, mr, mg := fromUsersEnv(t)
	u := e.store.add(t, "user02", "", auth.SourceLDAP, auth.RoleViewer)
	u.GivenName, u.Surname, u.Email, u.Mobile, u.Telephone = "Anna", "Beispiel", "anna@example.com", "+49 151 1", "+49 561 2"
	h := e.sess.RequireRole(rs.HandleFromUsers, auth.RoleKonfig)

	rec := do(h, "POST", "/api/recipients/from-users", e.token(t, "kon", "long-enough-pw"), map[string]any{
		"items":       []map[string]any{{"user_id": u.ID}},
		"memberships": []map[string]any{{"group_id": 1, "role": "admin"}, {"group_id": 2, "role": "user"}},
	})
	var out results
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || len(out.Results) != 1 || out.Results[0].Status != "created" {
		t.Fatalf("response: %d %s", rec.Code, rec.Body.String())
	}
	got := mr.list[0]
	if got.FirstName != "Anna" || got.LastName != "Beispiel" || got.Email != "anna@example.com" || got.Mobile != "+49 151 1" || got.Voice != "+49 561 2" || !got.Active {
		t.Fatalf("recipient fields not taken from the profile: %+v", got)
	}
	if u.RecipientID == nil || *u.RecipientID != got.ID {
		t.Fatal("account must be linked to the new recipient (needed for Mein Einsatz)")
	}
	if mg.members[1][got.ID] != "admin" || mg.members[2][got.ID] != "user" {
		t.Fatalf("different role per group expected, got %v / %v", mg.members[1], mg.members[2])
	}
	if !e.audit.has("recipient_from_user:user02") {
		t.Fatalf("audit: %v", e.audit.entries)
	}
}

func TestFromUsers_OverridesAndNameFallbackAndSkips(t *testing.T) {
	e, rs, mr, _ := fromUsersEnv(t)
	named := e.store.add(t, "n1", "", auth.SourceLDAP, auth.RoleViewer)
	named.FullName = "Beispiel, Anna"
	noName := e.store.add(t, "n2", "", auth.SourceLDAP, auth.RoleViewer)
	locked := e.store.add(t, "n3", "", auth.SourceLDAP, auth.RoleViewer)
	locked.Active = false
	already := e.store.add(t, "n4", "", auth.SourceLDAP, auth.RoleViewer)
	linkRecipient(already, 5)
	h := e.sess.RequireRole(rs.HandleFromUsers, auth.RoleKonfig)

	rec := do(h, "POST", "/api/recipients/from-users", e.token(t, "kon", "long-enough-pw"), map[string]any{"items": []map[string]any{
		{"user_id": named.ID, "mobile": "0170 1"}, // Name aus "Nachname, Vorname", Mobil überschrieben
		{"user_id": noName.ID},                    // kein Name → übersprungen
		{"user_id": noName.ID, "first_name": "Eva", "last_name": "Neu"},
		{"user_id": locked.ID}, {"user_id": already.ID}, {"user_id": 999},
	}})
	var out results
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	st := []string{}
	for _, r := range out.Results {
		st = append(st, r.Status)
	}
	if strings.Join(st, ",") != "created,skipped,created,skipped,skipped,skipped" {
		t.Fatalf("status per item = %v\n%s", st, rec.Body.String())
	}
	if mr.list[0].FirstName != "Anna" || mr.list[0].LastName != "Beispiel" || mr.list[0].Mobile != "0170 1" {
		t.Fatalf("derived/overridden fields wrong: %+v", mr.list[0])
	}
	if mr.list[1].FirstName != "Eva" {
		t.Fatalf("manual names must be used: %+v", mr.list[1])
	}
}

func TestFromUsers_LinksExistingRecipientInsteadOfDuplicate(t *testing.T) {
	e, rs, mr, _ := fromUsersEnv(t)
	mr.list = []db.RecipientRecord{{ID: 7, FirstName: "Anna", LastName: "Beispiel", Email: "ANNA@example.com", Active: true}}
	u := e.store.add(t, "anna", "", auth.SourceLDAP, auth.RoleViewer)
	u.GivenName, u.Surname, u.Email = "Anna", "Beispiel", "anna@example.com"
	h := e.sess.RequireRole(rs.HandleFromUsers, auth.RoleKonfig)
	rec := do(h, "POST", "/api/recipients/from-users", e.token(t, "kon", "long-enough-pw"), map[string]any{"items": []map[string]any{{"user_id": u.ID}}})
	var out results
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(mr.list) != 1 || out.Results[0].Status != "linked" || u.RecipientID == nil || *u.RecipientID != 7 {
		t.Fatalf("must link to the existing recipient, not create a duplicate: %s (recipients=%d)", rec.Body.String(), len(mr.list))
	}
}

func TestFromUsers_OnlyKonfigAndValidation(t *testing.T) {
	e, rs, _, _ := fromUsersEnv(t)
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	hw := e.sess.RequireRoleRW(rs.HandleFromUsers, []string{auth.RoleKonfig}, []string{auth.RoleKonfig})
	if got := do(hw, "POST", "/api/recipients/from-users", e.token(t, "vie", "long-enough-pw"), map[string]any{"items": []map[string]any{{"user_id": 1}}}).Code; got != 403 {
		t.Errorf("viewer: %d, want 403", got)
	}
	tk := e.token(t, "kon", "long-enough-pw")
	if got := do(hw, "POST", "/api/recipients/from-users", tk, map[string]any{"items": []map[string]any{}}).Code; got != http.StatusBadRequest {
		t.Errorf("no items: %d, want 400", got)
	}
	if got := do(hw, "POST", "/api/recipients/from-users", tk, map[string]any{"items": []map[string]any{{"user_id": 1}}, "memberships": []map[string]any{{"group_id": 0}}}).Code; got != http.StatusBadRequest {
		t.Errorf("bad group: %d, want 400", got)
	}
}

func TestCandidates_FlagLinkedAndDeriveFields(t *testing.T) {
	e, rs, mr, _ := fromUsersEnv(t)
	mr.list = []db.RecipientRecord{{ID: 5, FirstName: "Karl", LastName: "Kopf"}}
	a := e.store.add(t, "a", "", auth.SourceLDAP, auth.RoleViewer)
	a.FullName, a.Mobile = "Muster, Max", "0151"
	b := e.store.add(t, "b", "", auth.SourceLDAP, auth.RoleViewer)
	linkRecipient(b, 5)
	rec := do(e.sess.RequireRole(rs.HandleCandidates, auth.RoleKonfig), "GET", "/api/recipients/candidates", e.token(t, "kon", "long-enough-pw"), nil)
	var out struct{ Users []candidate }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	by := map[string]candidate{}
	for _, c := range out.Users {
		by[c.Username] = c
	}
	if by["a"].FirstName != "Max" || by["a"].LastName != "Muster" || by["a"].Mobile != "0151" || by["a"].RecipientID != nil {
		t.Errorf("candidate a: %+v", by["a"])
	}
	if by["b"].RecipientID == nil || by["b"].RecipientName != "Karl Kopf" {
		t.Errorf("candidate b must show its recipient: %+v", by["b"])
	}
}
