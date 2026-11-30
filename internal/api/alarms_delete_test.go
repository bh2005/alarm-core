package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// lockedRules refuses to delete rules in `locked` (wie der Fremdschlüssel vom Event-Log) und merkt sich Updates.
type lockedRules struct {
	*memRules
	locked  map[int]bool
	updated []db.RuleRecord
}

func (l *lockedRules) Delete(ctx_ context.Context, id int) error {
	if l.locked[id] {
		return errors.New("fk")
	}
	return l.memRules.Delete(ctx_, id)
}
func (l *lockedRules) Update(_ context.Context, r db.RuleRecord) error {
	l.updated = append(l.updated, r)
	return nil
}

func TestAlarmDelete_RuleUsedByEventLogIsDeactivatedNotSilentlyKept(t *testing.T) {
	ae := newAlarmEnv(t)
	ae.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	lr := &lockedRules{memRules: &memRules{list: []db.RuleRecord{
		{ID: 9, Source: "MANUAL", Keyword: "BRAND", Active: true},
		{ID: 10, Source: "MANUAL", Keyword: "GAS", Active: true},
	}}, locked: map[int]bool{9: true}}
	ae.srv.Rules = lr
	h := ae.sess.RequireRoleRW(ae.srv.HandleItem, []string{auth.RoleKonfig}, []string{auth.RoleKonfig})
	tk := ae.token(t, "kon", "long-enough-pw")

	rec := do(h, "DELETE", "/api/alarms/1?rules=1", tk, nil)
	var out map[string]int
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out["rules_deleted"] != 0 || out["rules_deactivated"] != 1 {
		t.Fatalf("locked rule must be deactivated and reported: %d %s", rec.Code, rec.Body.String())
	}
	if len(lr.updated) != 1 || lr.updated[0].ID != 9 || lr.updated[0].Active {
		t.Fatalf("rule 9 must be switched off: %+v", lr.updated)
	}
	if len(lr.list) != 2 {
		t.Fatalf("rule of another alarm (GAS) must stay untouched: %+v", lr.list)
	}
}
