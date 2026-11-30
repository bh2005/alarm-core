package api

import (
	"context"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

func wizardBody(over map[string]any) map[string]any {
	b := map[string]any{"name": "Evakuierung", "keyword": "EVAK", "message": "Bitte evakuieren", "color": "red", "group_id": 1,
		"channels": []string{"sms", "voice"}, "manual": true, "webhook": false, "require_ack": true}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func wizardHandler(ae *alarmEnv) func(token string, body map[string]any) (int, string) {
	h := ae.sess.RequireRoleRW(ae.srv.HandleWizard, []string{auth.RoleKonfig}, []string{auth.RoleKonfig})
	return func(token string, body map[string]any) (int, string) {
		rec := do(h, "POST", "/api/alarms/wizard", token, body)
		return rec.Code, rec.Body.String()
	}
}

func TestWizard_OnlyKonfigAndAdmin(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	w := wizardHandler(ae)
	if code, _ := w(ae.token(t, "vie", "long-enough-pw"), wizardBody(nil)); code != 403 {
		t.Errorf("viewer: %d, want 403", code)
	}
	if code, body := w(ae.token(t, "kon", "long-enough-pw"), wizardBody(nil)); code != 201 {
		t.Errorf("konfig: %d %s", code, body)
	}
}

func TestWizard_ValidationMessages(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	w := wizardHandler(ae)
	tk := ae.token(t, "kon", "long-enough-pw")
	for name, over := range map[string]map[string]any{
		"no name":          {"name": ""},
		"bad keyword":      {"keyword": "mit leerzeichen"},
		"empty keyword":    {"keyword": ""},
		"bad color":        {"color": "pink"},
		"no trigger":       {"manual": false, "webhook": false},
		"no group":         {"group_id": 0},
		"no channel":       {"channels": []string{}},
		"repeat too fast":  {"repeat_interval_sec": 10},
		"repeat needs ack": {"require_ack": false, "repeat_interval_sec": 60},
		"escalation+ack":   {"require_ack": false, "escalation_channels": []string{"sms"}},
		"policy and chans": {"escalation_policy_id": 1, "escalation_channels": []string{"sms"}},
		"unknown group":    {"group_id": 999},
	} {
		if code, body := w(tk, wizardBody(over)); code != 422 {
			t.Errorf("%s: %d %s, want 422", name, code, body)
		}
	}
	if len(ae.alarms.list) != 4 || len(ae.rules.list) != 0 {
		t.Fatal("rejected requests must not create anything")
	}
}

func TestWizard_CreatesAlarmAndManualRuleAndReloadsRules(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	code, body := wizardHandler(ae)(ae.token(t, "kon", "long-enough-pw"), wizardBody(map[string]any{"confirm": false}))
	if code != 201 {
		t.Fatalf("%d %s", code, body)
	}
	if len(ae.rules.list) != 1 || ae.rules.list[0].Source != "MANUAL" || ae.rules.list[0].Keyword != "EVAK" ||
		ae.rules.list[0].TargetGroupID != 1 || !ae.rules.list[0].RequireAck || !ae.rules.list[0].Active || ae.rules.list[0].Priority != 10 {
		t.Fatalf("rule: %+v", ae.rules.list)
	}
	last := ae.alarms.list[len(ae.alarms.list)-1]
	if last.Name != "Evakuierung" || last.Keyword != "EVAK" || last.GroupID != 1 || last.Confirm || !last.Active {
		t.Fatalf("alarm: %+v", last)
	}
	if ae.reload != 1 {
		t.Errorf("rules must reload at once, reload calls = %d", ae.reload)
	}
	if !ae.audit.has("alarm_create:Evakuierung") {
		t.Errorf("audit: %v", ae.audit.entries)
	}
	if strings.Contains(body, "webhook_example") {
		t.Error("no webhook example without webhook trigger")
	}
}

func TestWizard_ManualAndWebhookTwoRulesAndExample(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	code, body := wizardHandler(ae)(ae.token(t, "kon", "long-enough-pw"), wizardBody(map[string]any{"webhook": true}))
	if code != 201 {
		t.Fatalf("%d %s", code, body)
	}
	src := []string{}
	for _, r := range ae.rules.list {
		src = append(src, r.Source)
	}
	if strings.Join(src, ",") != "MANUAL,WEBHOOK" {
		t.Fatalf("rules: %v", src)
	}
	if !strings.Contains(body, `"keyword":"EVAK"`) || !strings.Contains(body, "/api/events") {
		t.Errorf("webhook example missing: %s", body)
	}
}

func TestWizard_WebhookOnlyCreatesNoButton(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	code, _ := wizardHandler(ae)(ae.token(t, "kon", "long-enough-pw"), wizardBody(map[string]any{"manual": false, "webhook": true}))
	if code != 201 || len(ae.alarms.list) != 4 || len(ae.rules.list) != 1 || ae.rules.list[0].Source != "WEBHOOK" {
		t.Fatalf("webhook only: %d alarms=%d rules=%+v", code, len(ae.alarms.list), ae.rules.list)
	}
}

func TestWizard_NewGroup(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	code, body := wizardHandler(ae)(ae.token(t, "kon", "long-enough-pw"),
		wizardBody(map[string]any{"group_id": 0, "new_group": map[string]any{"name": "Evakuierungsteam", "description": "neu"}}))
	if code != 201 {
		t.Fatalf("%d %s", code, body)
	}
	if len(ae.groups.groups) != 3 || ae.groups.groups[2].Name != "Evakuierungsteam" {
		t.Fatalf("groups: %+v", ae.groups.groups)
	}
	if ae.rules.list[0].TargetGroupID != ae.groups.groups[2].ID || ae.alarms.list[len(ae.alarms.list)-1].GroupID != ae.groups.groups[2].ID {
		t.Fatal("alarm and rule must point to the new group")
	}
}

func TestWizard_RollsBackEverythingWhenARuleFails(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	ae.rules.failOn = "WEBHOOK"
	code, _ := wizardHandler(ae)(ae.token(t, "kon", "long-enough-pw"),
		wizardBody(map[string]any{"webhook": true, "group_id": 0, "new_group": map[string]any{"name": "Neu"}}))
	if code != 500 {
		t.Fatalf("code %d, want 500", code)
	}
	if len(ae.alarms.list) != 4 || len(ae.rules.list) != 0 || len(ae.groups.groups) != 2 {
		t.Fatalf("partial results must be removed: alarms=%d rules=%d groups=%d", len(ae.alarms.list), len(ae.rules.list), len(ae.groups.groups))
	}
}

func TestWizard_ConflictsWithExistingKeywordOrRule(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	w := wizardHandler(ae)
	tk := ae.token(t, "kon", "long-enough-pw")
	if code, _ := w(tk, wizardBody(map[string]any{"keyword": "brand"})); code != 409 {
		t.Errorf("keyword of an existing alarm (case-insensitive): %d, want 409", code)
	}
	ae.rules.list = []db.RuleRecord{{ID: 1, Source: "WEBHOOK", Keyword: "SIRENE", Active: true}}
	if code, _ := w(tk, wizardBody(map[string]any{"keyword": "SIRENE", "manual": false, "webhook": true})); code != 409 {
		t.Errorf("existing WEBHOOK rule with the same keyword: %d, want 409", code)
	}
	if code, _ := w(tk, wizardBody(map[string]any{"keyword": "SIRENE"})); code != 201 {
		t.Errorf("a WEBHOOK rule must not block a MANUAL alarm with the same keyword: %d", code)
	}
}

func TestAlarmItem_UpdateKeepsKeywordAndDeleteCanRemoveRules(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	ae.rules.list = []db.RuleRecord{{ID: 9, Source: "MANUAL", Keyword: "BRAND"}, {ID: 10, Source: "WEBHOOK", Keyword: "BRAND"}}
	h := ae.sess.RequireRoleRW(ae.srv.HandleItem, []string{auth.RoleKonfig}, []string{auth.RoleKonfig})
	tk := ae.token(t, "kon", "long-enough-pw")

	if got := do(h, "PUT", "/api/alarms/1", tk, map[string]any{"name": "Brand neu", "keyword": "HACK", "group_id": 2, "message": "neu", "color": "blue", "confirm": true, "active": true}).Code; got != 204 {
		t.Fatalf("update: %d", got)
	}
	a, _ := ae.alarms.Get(context.Background(), 1)
	if a.Name != "Brand neu" || a.Keyword != "BRAND" || a.GroupID != 2 || a.Color != "blue" {
		t.Fatalf("alarm after update (keyword must stay): %+v", a)
	}
	if got := do(h, "PUT", "/api/alarms/1", tk, map[string]any{"name": "x", "color": "pink"}).Code; got != 422 {
		t.Errorf("bad color: %d, want 422", got)
	}
	if got := do(h, "DELETE", "/api/alarms/1?rules=1", tk, nil).Code; got != 200 {
		t.Fatalf("delete: %d", got)
	}
	if len(ae.rules.list) != 1 || ae.rules.list[0].Source != "WEBHOOK" {
		t.Fatalf("only the MANUAL rule of this alarm may be removed: %+v", ae.rules.list)
	}
	if got := do(h, "DELETE", "/api/alarms/1", tk, nil).Code; got != 404 {
		t.Errorf("deleted alarm: %d, want 404", got)
	}
}
