package api

import (
	"context"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// groupAdmin creates a viewer account that administers the given groups (role "admin" in the group).
func (ae *alarmEnv) groupAdmin(t *testing.T, name string, recipient int, groups ...int) string {
	t.Helper()
	tk := ae.member(t, name, recipient, groups...)
	for _, g := range groups {
		ae.groups.members[g][recipient] = db.GroupRoleAdmin
	}
	return tk
}

func TestGroupAdmin_WizardOnlyForOwnGroupAndOnlyManual(t *testing.T) {
	ae := newAlarmEnv(t)
	h := ae.sess.RequireAnyRole(ae.srv.HandleWizard)
	ga := ae.groupAdmin(t, "ga", 21, 1)
	member := ae.member(t, "mem", 22, 1) // normales Mitglied, kein Gruppenadmin
	post := func(tk string, body map[string]any) int { return do(h, "POST", "/api/alarms/wizard", tk, body).Code }

	if code := post(ga, wizardBody(map[string]any{"keyword": "GA1"})); code != 201 {
		t.Fatalf("group admin, own group: %d, want 201", code)
	}
	if code := post(ga, wizardBody(map[string]any{"keyword": "GA2", "group_id": 2})); code != 403 {
		t.Errorf("other group: %d, want 403", code)
	}
	if code := post(ga, wizardBody(map[string]any{"keyword": "GA3", "group_id": 0, "new_group": map[string]any{"name": "Neu"}})); code != 403 {
		t.Errorf("new group: %d, want 403", code)
	}
	if code := post(ga, wizardBody(map[string]any{"keyword": "GA4", "webhook": true})); code != 403 {
		t.Errorf("webhook rule: %d, want 403 (nur Manuell für Gruppenadmins)", code)
	}
	if code := post(member, wizardBody(map[string]any{"keyword": "GA5"})); code != 403 {
		t.Errorf("plain member: %d, want 403", code)
	}
	if n := len(ae.rules.list); n != 1 {
		t.Errorf("only the first request may create a rule, have %d", n)
	}
}

func TestGroupAdmin_ListShowsOnlyOwnGroupsAlarms(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	h := ae.sess.RequireAnyRole(ae.srv.HandleCollection)
	ga := ae.groupAdmin(t, "ga", 21, 1)
	member := ae.member(t, "mem", 22, 1)

	if got := alarmNames(do(h, "GET", "/api/alarms", ga, nil).Body.Bytes()); got != "Brand,Test,Alt" {
		t.Errorf("group admin of G1: %q, want Brand,Test,Alt (nicht Gas aus G2)", got)
	}
	if got := alarmNames(do(h, "GET", "/api/alarms", ae.token(t, "kon", "long-enough-pw"), nil).Body.Bytes()); got != "Brand,Gas,Test,Alt" {
		t.Errorf("konfig: %q, want all four", got)
	}
	if code := do(h, "GET", "/api/alarms", member, nil).Code; code != 403 {
		t.Errorf("plain member: %d, want 403", code)
	}
}

func TestGroupAdmin_ChangeAndDeleteOnlyInOwnGroups(t *testing.T) {
	ae := newAlarmEnv(t)
	h := ae.sess.RequireAnyRole(ae.srv.HandleItem)
	ga := ae.groupAdmin(t, "ga", 21, 1)
	put := func(tk, path string, over map[string]any) int {
		b := map[string]any{"name": "Geändert", "message": "neu", "color": "blue", "active": true, "group_id": 1}
		for k, v := range over {
			b[k] = v
		}
		return do(h, "PUT", path, tk, b).Code
	}

	if code := put(ga, "/api/alarms/1", nil); code != 204 {
		t.Fatalf("own alarm: %d, want 204", code)
	}
	if code := put(ga, "/api/alarms/2", map[string]any{"group_id": 2}); code != 404 {
		t.Errorf("alarm of another group: %d, want 404 (kein Hinweis auf fremde Alarme)", code)
	}
	if code := put(ga, "/api/alarms/1", map[string]any{"group_id": 2}); code != 403 {
		t.Errorf("moving to a foreign group: %d, want 403", code)
	}
	if a, _ := ae.alarms.Get(context.Background(), 1); a == nil || a.GroupID != 1 || a.Name != "Geändert" {
		t.Errorf("alarm 1 after the attempts: %+v", a)
	}
	if code := do(h, "DELETE", "/api/alarms/2", ga, nil).Code; code != 404 {
		t.Errorf("delete foreign alarm: %d, want 404", code)
	}
	if a, _ := ae.alarms.Get(context.Background(), 2); a == nil {
		t.Fatal("foreign alarm must survive")
	}
	if code := do(h, "DELETE", "/api/alarms/3", ga, nil).Code; code != 200 {
		t.Errorf("delete own alarm: %d, want 200", code)
	}
	if a, _ := ae.alarms.Get(context.Background(), 3); a != nil {
		t.Error("own alarm must be gone")
	}
	member := ae.member(t, "mem", 22, 1)
	if code := put(member, "/api/alarms/1", nil); code != 403 {
		t.Errorf("plain member: %d, want 403", code)
	}
	if !strings.Contains(do(h, "GET", "/api/alarms/1", ga, nil).Body.String(), "method not allowed") {
		t.Error("GET on an item stays unsupported")
	}
}

func TestMe_ReportsGroupAdminFlag(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.sess.GroupAdmin = func(_ context.Context, recipientID int) (bool, error) { return recipientID == 21, nil }
	h := ae.sess.RequireSession(ae.sess.HandleMe)
	ga := ae.member(t, "ga", 21, 1)
	other := ae.member(t, "other", 22, 1)
	if body := do(h, "GET", "/auth/me", ga, nil).Body.String(); !strings.Contains(body, `"group_admin":true`) {
		t.Errorf("group admin: %s", body)
	}
	if body := do(h, "GET", "/auth/me", other, nil).Body.String(); !strings.Contains(body, `"group_admin":false`) {
		t.Errorf("no group admin: %s", body)
	}
}
