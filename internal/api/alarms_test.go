package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/core"
	"github.com/bh2005/alarm-core/internal/db"
)

type memAlarms struct {
	list []db.AlarmRecord
	next int
}

func (m *memAlarms) List(context.Context) ([]db.AlarmRecord, error) {
	return append([]db.AlarmRecord{}, m.list...), nil
}
func (m *memAlarms) ListActive(context.Context) ([]db.AlarmRecord, error) {
	out := []db.AlarmRecord{}
	for _, a := range m.list {
		if a.Active {
			out = append(out, a)
		}
	}
	return out, nil
}
func (m *memAlarms) ListForGroups(_ context.Context, ids []int) ([]db.AlarmRecord, error) {
	out := []db.AlarmRecord{}
	for _, a := range m.list {
		for _, id := range ids {
			if a.Active && a.GroupID == id {
				out = append(out, a)
			}
		}
	}
	return out, nil
}
func (m *memAlarms) Get(_ context.Context, id int) (*db.AlarmRecord, error) {
	for i := range m.list {
		if m.list[i].ID == id {
			return &m.list[i], nil
		}
	}
	return nil, nil
}
func (m *memAlarms) KeywordExists(_ context.Context, k string) (bool, error) {
	for _, a := range m.list {
		if strings.EqualFold(a.Keyword, k) {
			return true, nil
		}
	}
	return false, nil
}
func (m *memAlarms) Create(_ context.Context, a db.AlarmRecord) (db.AlarmRecord, error) {
	m.next++
	a.ID = 50 + m.next
	m.list = append(m.list, a)
	return a, nil
}
func (m *memAlarms) Update(_ context.Context, a db.AlarmRecord) error {
	for i := range m.list {
		if m.list[i].ID == a.ID {
			m.list[i] = a
		}
	}
	return nil
}
func (m *memAlarms) Delete(_ context.Context, id int) error {
	for i := range m.list {
		if m.list[i].ID == id {
			m.list = append(m.list[:i], m.list[i+1:]...)
			return nil
		}
	}
	return nil
}

type memRules struct {
	list   []db.RuleRecord
	next   int
	failOn string // Quelle, bei der Create fehlschlägt
}

func (m *memRules) List(context.Context) ([]db.RuleRecord, error) { return m.list, nil }
func (m *memRules) Create(_ context.Context, r db.RuleRecord) (db.RuleRecord, error) {
	if m.failOn != "" && r.Source == m.failOn {
		return db.RuleRecord{}, errors.New("boom")
	}
	m.next++
	r.ID = 200 + m.next
	m.list = append(m.list, r)
	return r, nil
}
func (m *memRules) Update(context.Context, db.RuleRecord) error { return nil }
func (m *memRules) Delete(_ context.Context, id int) error {
	for i := range m.list {
		if m.list[i].ID == id {
			m.list = append(m.list[:i], m.list[i+1:]...)
			return nil
		}
	}
	return nil
}

type alarmEnv struct {
	*env
	srv    *AlarmsServer
	alarms *memAlarms
	rules  *memRules
	groups *memGroups
	events chan core.Event
	reload int
}

func newAlarmEnv(t *testing.T) *alarmEnv {
	e := newEnv()
	ae := &alarmEnv{env: e, alarms: &memAlarms{}, rules: &memRules{}, groups: newMemGroups(), events: make(chan core.Event, 8)}
	ae.srv = NewAlarmsServer(ae.alarms, ae.rules, ae.groups, ae.events)
	ae.srv.Audit = e.audit
	ae.srv.OnRulesChanged = func() { ae.reload++ }
	// zwei Alarme: Brand (Gruppe 1, aktive Regel), Gas (Gruppe 2, aktive Regel), Test (Gruppe 1, ohne Regel)
	ae.alarms.list = []db.AlarmRecord{
		{ID: 1, Name: "Brand", Keyword: "BRAND", GroupID: 1, GroupName: "G1", Message: "Feuer im Werk", Color: "red", Active: true, RuleActive: true},
		{ID: 2, Name: "Gas", Keyword: "GAS", GroupID: 2, GroupName: "G2", Message: "Gasalarm", Color: "orange", Active: true, RuleActive: true},
		{ID: 3, Name: "Test", Keyword: "TEST", GroupID: 1, GroupName: "G1", Color: "gray", Active: true, RuleActive: false},
		{ID: 4, Name: "Alt", Keyword: "ALT", GroupID: 1, GroupName: "G1", Color: "gray", Active: false, RuleActive: true},
	}
	return ae
}

func (ae *alarmEnv) member(t *testing.T, name string, recipient int, groups ...int) string {
	u := ae.store.add(t, name, "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	linkRecipient(u, recipient)
	for _, g := range groups {
		ae.groups.members[g][recipient] = db.GroupRoleUser
	}
	return ae.token(t, name, "long-enough-pw")
}

func alarmNames(body []byte) string {
	var out struct{ Alarms []db.AlarmRecord }
	_ = json.Unmarshal(body, &out)
	n := []string{}
	for _, a := range out.Alarms {
		n = append(n, a.Name)
	}
	return strings.Join(n, ",")
}

func TestPanel_AdminSeesAllActive_MemberOnlyOwnGroups_UnlinkedNone(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	h := ae.sess.RequireAnyRole(ae.srv.HandlePanel)

	if got := alarmNames(do(h, "GET", "/api/alarms/panel", ae.token(t, "adm", "long-enough-pw"), nil).Body.Bytes()); got != "Brand,Gas,Test" {
		t.Errorf("admin: %q (inaktive Alarme dürfen nicht erscheinen)", got)
	}
	tk := ae.member(t, "m1", 11, 1)
	if got := alarmNames(do(h, "GET", "/api/alarms/panel", tk, nil).Body.Bytes()); got != "Brand,Test" {
		t.Errorf("member of G1: %q, want Brand,Test", got)
	}
	tk2 := ae.member(t, "m2", 12, 1, 2)
	if got := alarmNames(do(h, "GET", "/api/alarms/panel", tk2, nil).Body.Bytes()); got != "Brand,Test,Gas" && got != "Brand,Gas,Test" && got != "Gas,Brand,Test" {
		// Reihenfolge der Gruppen ist in der Fake-Map zufällig; Inhalt zählt
		set := map[string]bool{}
		for _, n := range strings.Split(got, ",") {
			set[n] = true
		}
		if !(set["Brand"] && set["Gas"] && set["Test"] && len(set) == 3) {
			t.Errorf("member of G1+G2: %q", got)
		}
	}
	u := ae.store.add(t, "lone", "long-enough-pw", auth.SourceLocal, auth.RoleViewer) // kein Empfänger
	_ = u
	rec := do(h, "GET", "/api/alarms/panel", ae.token(t, "lone", "long-enough-pw"), nil)
	var out struct {
		Alarms []db.AlarmRecord
		Linked bool
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Alarms) != 0 || out.Linked {
		t.Errorf("unlinked account: %s", rec.Body.String())
	}
}

func TestTrigger_MemberAndAdminMayNonMemberMayNot(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	h := ae.sess.RequireAnyRole(ae.srv.HandleTrigger)
	member := ae.member(t, "m1", 11, 1)
	outsider := ae.member(t, "m2", 12, 2) // nur Gruppe 2

	if got := do(h, "POST", "/api/alarms/1/trigger", member, map[string]any{"text": "Halle 3"}).Code; got != 202 {
		t.Fatalf("member: %d, want 202", got)
	}
	ev := <-ae.events
	if ev.Source != "MANUAL" || ev.Keyword != "BRAND" {
		t.Fatalf("event source/keyword: %+v", ev)
	}
	for _, want := range []string{"Feuer im Werk", "Halle 3", "ausgelöst von m1"} {
		if !strings.Contains(ev.Text, want) {
			t.Errorf("event text %q must contain %q", ev.Text, want)
		}
	}
	var raw map[string]any
	_ = json.Unmarshal(ev.RawPayload, &raw)
	if raw["triggered_by"] != "m1" || raw["via"] != "alarmpanel" || raw["group"] != "G1" {
		t.Errorf("raw payload (Nachvollziehbarkeit im Event-Log): %v", raw)
	}

	if got := do(h, "POST", "/api/alarms/1/trigger", outsider, nil).Code; got != 403 {
		t.Errorf("not a member of the alarm group: %d, want 403", got)
	}
	if len(ae.events) != 0 {
		t.Fatal("a denied trigger must not queue an event")
	}
	if got := do(h, "POST", "/api/alarms/2/trigger", ae.token(t, "adm", "long-enough-pw"), nil).Code; got != 202 {
		t.Errorf("admin: %d, want 202", got)
	}
	if !ae.audit.has("alarm_trigger:Brand") || !ae.audit.has("alarm_trigger_denied:Brand") || !ae.audit.has("alarm_trigger:Gas") {
		t.Errorf("audit: %v", ae.audit.entries)
	}
}

func TestTrigger_KonfigIsNotEnoughWithoutMembership(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	h := ae.sess.RequireAnyRole(ae.srv.HandleTrigger)
	if got := do(h, "POST", "/api/alarms/1/trigger", ae.token(t, "kon", "long-enough-pw"), nil).Code; got != 403 {
		t.Fatalf("konfig without membership: %d, want 403 (nur Admin oder Gruppenmitglied)", got)
	}
}

func TestTrigger_RefusedWithoutRuleInactiveUnknownAndDoubleClick(t *testing.T) {
	ae := newAlarmEnv(t)
	tk := ae.member(t, "m1", 11, 1)
	h := ae.sess.RequireAnyRole(ae.srv.HandleTrigger)
	if got := do(h, "POST", "/api/alarms/3/trigger", tk, nil).Code; got != 409 {
		t.Errorf("no active rule: %d, want 409 (sonst erreicht der Alarm niemanden)", got)
	}
	if got := do(h, "POST", "/api/alarms/4/trigger", tk, nil).Code; got != 404 {
		t.Errorf("inactive alarm: %d, want 404", got)
	}
	if got := do(h, "POST", "/api/alarms/99/trigger", tk, nil).Code; got != 404 {
		t.Errorf("unknown alarm: %d, want 404", got)
	}
	if got := do(h, "POST", "/api/alarms/1/trigger", tk, nil).Code; got != 202 {
		t.Fatalf("first trigger: %d", got)
	}
	if got := do(h, "POST", "/api/alarms/1/trigger", tk, nil).Code; got != 429 {
		t.Errorf("immediate second trigger: %d, want 429 (Doppelklick)", got)
	}
	if len(ae.events) != 1 {
		t.Errorf("exactly one event expected, got %d", len(ae.events))
	}
	if got := do(h, "POST", "/api/alarms/1/trigger", ae.member(t, "m3", 13, 1), map[string]any{"text": strings.Repeat("x", 501)}).Code; got != 422 {
		t.Errorf("too long extra text: %d, want 422", got)
	}
}

func TestTrigger_QueueFullGives503(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.srv.Events = make(chan core.Event) // unbuffered, nobody reads → voll
	if got := do(ae.sess.RequireAnyRole(ae.srv.HandleTrigger), "POST", "/api/alarms/1/trigger", ae.member(t, "m1", 11, 1), nil).Code; got != 503 {
		t.Fatalf("queue full: %d, want 503", got)
	}
}
