package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/core"
	"github.com/bh2005/alarm-core/internal/db"
)

// ManualSource is the event source of alarms triggered from the panel.
const ManualSource = "MANUAL"

// AlarmsStore is implemented by db.AlarmStore.
type AlarmsStore interface {
	List(ctx context.Context) ([]db.AlarmRecord, error)
	ListActive(ctx context.Context) ([]db.AlarmRecord, error)
	ListForGroups(ctx context.Context, groupIDs []int) ([]db.AlarmRecord, error)
	Get(ctx context.Context, id int) (*db.AlarmRecord, error)
	KeywordExists(ctx context.Context, keyword string) (bool, error)
	Create(ctx context.Context, a db.AlarmRecord) (db.AlarmRecord, error)
	Update(ctx context.Context, a db.AlarmRecord) error
	Delete(ctx context.Context, id int) error
}

var (
	keywordRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,49}$`)
	validColors = map[string]bool{"red": true, "orange": true, "yellow": true, "blue": true, "gray": true}
)

// AlarmsServer serves the alarm panel (trigger buttons), the alarm management and the wizard.
//
// Who may trigger an alarm: global administrators, and every member (any role in the group)
// of the alarm's group. Creating/changing/deleting alarms: admin and konfig for every group, group
// administrators (role "admin" in the group) for the alarms of their own groups only.
type AlarmsServer struct {
	Alarms AlarmsStore
	Rules  RulesStore
	Groups GroupsStore
	Events chan<- core.Event
	// OnRulesChanged makes new/changed rules effective at once (otherwise after the 60 s reload).
	OnRulesChanged func()
	Audit          AuditWriter
	Logger         *slog.Logger

	mu        sync.Mutex
	lastFired map[string]time.Time
}

func NewAlarmsServer(alarms AlarmsStore, rules RulesStore, groups GroupsStore, events chan<- core.Event) *AlarmsServer {
	return &AlarmsServer{Alarms: alarms, Rules: rules, Groups: groups, Events: events, lastFired: map[string]time.Time{}}
}

func (s *AlarmsServer) audit(r *http.Request, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	actor := ""
	if u, ok := userFromContext(r.Context()); ok {
		actor = u.Username
	}
	_ = s.Audit.Write(r.Context(), actor, action, target, detail, clientIP(r))
}

func (s *AlarmsServer) changed() {
	if s.OnRulesChanged != nil {
		s.OnRulesChanged()
	}
}

// manageScope says which groups' alarms the caller may create, change and delete.
type manageScope struct {
	all    bool         // admin / konfig: every group
	groups map[int]bool // group administrator: these groups only
}

func (m manageScope) allows(groupID int) bool { return m.all || m.groups[groupID] }
func (m manageScope) any() bool               { return m.all || len(m.groups) > 0 }

func (s *AlarmsServer) scopeOf(ctx context.Context, u *auth.UserRecord) manageScope {
	if auth.HasAnyRole(u.Roles, auth.RoleKonfig) {
		return manageScope{all: true}
	}
	sc := manageScope{groups: map[int]bool{}}
	if u.RecipientID == nil || s.Groups == nil {
		return sc
	}
	if roles, err := s.Groups.MemberRoles(ctx, *u.RecipientID); err == nil {
		for id, role := range roles {
			if role == db.GroupRoleAdmin {
				sc.groups[id] = true
			}
		}
	}
	return sc
}

// requireScope returns the caller's scope, or answers 403 if the caller manages no group at all.
func (s *AlarmsServer) requireScope(w http.ResponseWriter, r *http.Request) (manageScope, bool) {
	u, ok := userFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return manageScope{}, false
	}
	sc := s.scopeOf(r.Context(), u)
	if !sc.any() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return sc, false
	}
	return sc, true
}

// canTrigger: global admin, or member of the alarm's group.
func (s *AlarmsServer) canTrigger(ctx context.Context, u *auth.UserRecord, a *db.AlarmRecord) bool {
	if auth.HasRole(u.Roles, auth.RoleAdmin) {
		return true
	}
	if u.RecipientID == nil {
		return false
	}
	roles, err := s.Groups.MemberRoles(ctx, *u.RecipientID)
	if err != nil {
		return false
	}
	_, member := roles[a.GroupID]
	return member
}

// HandlePanel serves GET /api/alarms/panel: the alarms the caller may trigger.
func (s *AlarmsServer) HandlePanel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, ok := userFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var (
		list []db.AlarmRecord
		err  error
	)
	if auth.HasRole(u.Roles, auth.RoleAdmin) {
		list, err = s.Alarms.ListActive(r.Context())
	} else if u.RecipientID != nil {
		var roles map[int]string
		if roles, err = s.Groups.MemberRoles(r.Context(), *u.RecipientID); err == nil {
			ids := make([]int, 0, len(roles))
			for id := range roles {
				ids = append(ids, id)
			}
			list, err = s.Alarms.ListForGroups(r.Context(), ids)
		}
	} else {
		list = []db.AlarmRecord{}
	}
	if err != nil {
		http.Error(w, "could not load alarms", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"alarms": list, "linked": u.RecipientID != nil, "admin": auth.HasRole(u.Roles, auth.RoleAdmin)})
}

// HandleCollection serves GET /api/alarms: all alarms for the management view (admin/konfig).
func (s *AlarmsServer) HandleCollection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sc, ok := s.requireScope(w, r)
	if !ok {
		return
	}
	list, err := s.Alarms.List(r.Context())
	if err != nil {
		http.Error(w, "could not list alarms", http.StatusInternalServerError)
		return
	}
	if !sc.all {
		own := make([]db.AlarmRecord, 0, len(list))
		for _, a := range list {
			if sc.allows(a.GroupID) {
				own = append(own, a)
			}
		}
		list = own
	}
	writeJSON(w, map[string]any{"alarms": list})
}

// HandleItem serves PUT and DELETE on /api/alarms/{id} (admin/konfig, or the group administrator of the alarm's group).
func (s *AlarmsServer) HandleItem(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.requireScope(w, r)
	if !ok {
		return
	}
	id, ok := parseIDFromPath(r.URL.Path, "/api/alarms/", "")
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	cur, err := s.Alarms.Get(r.Context(), id)
	if err != nil {
		http.Error(w, "could not load alarm", http.StatusInternalServerError)
		return
	}
	if cur == nil || !sc.allows(cur.GroupID) {
		// A group administrator learns nothing about alarms of other groups.
		http.Error(w, "alarm not found", http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodPut:
		var p struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			GroupID     int    `json:"group_id"`
			Message     string `json:"message"`
			Color       string `json:"color"`
			Confirm     bool   `json:"confirm"`
			SortOrder   int    `json:"sort_order"`
			Active      bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		a := *cur
		a.Name, a.Description, a.Message = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description), strings.TrimSpace(p.Message)
		a.Color, a.Confirm, a.SortOrder, a.Active = p.Color, p.Confirm, p.SortOrder, p.Active
		if p.GroupID > 0 {
			if !sc.allows(p.GroupID) {
				http.Error(w, "Sie verwalten die gewählte Gruppe nicht", http.StatusForbidden)
				return
			}
			a.GroupID = p.GroupID
		}
		if msg := validateAlarmFields(a.Name, a.Message, a.Color); msg != "" {
			http.Error(w, msg, http.StatusUnprocessableEntity)
			return
		}
		if err := s.Alarms.Update(r.Context(), a); err != nil {
			http.Error(w, "could not update alarm (name may already exist)", http.StatusConflict)
			return
		}
		s.audit(r, "alarm_update", a.Name, "")
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		// ?rules=1 removes the MANUAL rule(s) of this alarm as well. A rule the event log already
		// refers to cannot be deleted — it is switched off instead (reported to the caller).
		deleted, deactivated := 0, 0
		if r.URL.Query().Get("rules") == "1" {
			if rules, err := s.Rules.List(r.Context()); err == nil {
				for _, ru := range rules {
					if ru.Source != ManualSource || ru.Keyword != cur.Keyword {
						continue
					}
					if err := s.Rules.Delete(r.Context(), ru.ID); err == nil {
						deleted++
						continue
					}
					ru.Active = false
					if err := s.Rules.Update(r.Context(), ru); err == nil {
						deactivated++
					}
				}
				s.changed()
			}
		}
		if err := s.Alarms.Delete(r.Context(), id); err != nil {
			http.Error(w, "could not delete alarm", http.StatusInternalServerError)
			return
		}
		s.audit(r, "alarm_delete", cur.Name, fmt.Sprintf("Regeln gelöscht: %d, deaktiviert: %d", deleted, deactivated))
		writeJSON(w, map[string]int{"rules_deleted": deleted, "rules_deactivated": deactivated})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func validateAlarmFields(name, message, color string) string {
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "Name ist erforderlich (höchstens 100 Zeichen)"
	}
	if utf8.RuneCountInString(message) > 1000 {
		return "Der Alarmtext ist zu lang (höchstens 1000 Zeichen)"
	}
	if !validColors[color] {
		return "Farbe ungültig"
	}
	return ""
}

// ── Auslösen ───────────────────────────────────────────────────────────────

// cooldown stops accidental double submissions of the same alarm by the same person.
const cooldown = 5 * time.Second

// HandleTrigger serves POST /api/alarms/{id}/trigger {"text": "optional additional text"}.
func (s *AlarmsServer) HandleTrigger(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, ok := userFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, ok := parseIDFromPath(r.URL.Path, "/api/alarms/", "/trigger")
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	a, err := s.Alarms.Get(r.Context(), id)
	if err != nil {
		http.Error(w, "could not load alarm", http.StatusInternalServerError)
		return
	}
	if a == nil || !a.Active {
		http.Error(w, "alarm not found", http.StatusNotFound)
		return
	}
	if !s.canTrigger(r.Context(), u, a) {
		s.audit(r, "alarm_trigger_denied", a.Name, "keine Berechtigung")
		http.Error(w, "Sie dürfen diesen Alarm nicht auslösen (nur Administratoren und Mitglieder der Alarmgruppe).", http.StatusForbidden)
		return
	}
	if !a.RuleActive {
		http.Error(w, fmt.Sprintf("Für diesen Alarm ist keine aktive Regel hinterlegt (Quelle %s, Stichwort %s) — er würde niemanden erreichen.", ManualSource, a.Keyword), http.StatusConflict)
		return
	}
	var p struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	extra := strings.TrimSpace(p.Text)
	if utf8.RuneCountInString(extra) > 500 {
		http.Error(w, "Der Zusatztext ist zu lang (höchstens 500 Zeichen)", http.StatusUnprocessableEntity)
		return
	}

	key := fmt.Sprintf("%d/%d", a.ID, u.ID)
	s.mu.Lock()
	if t, seen := s.lastFired[key]; seen && time.Since(t) < cooldown {
		s.mu.Unlock()
		http.Error(w, "Dieser Alarm wurde gerade eben schon von Ihnen ausgelöst.", http.StatusTooManyRequests)
		return
	}
	s.lastFired[key] = time.Now()
	s.mu.Unlock()

	who := u.FullName
	if who == "" {
		who = u.Username
	}
	text := a.Message
	if text == "" {
		text = a.Name
	}
	if extra != "" {
		text += " — " + extra
	}
	text += " (ausgelöst von " + who + ")"
	raw, _ := json.Marshal(map[string]any{
		"via": "alarmpanel", "alarm_id": a.ID, "alarm": a.Name, "triggered_by": u.Username, "triggered_by_name": who,
		"group": a.GroupName, "extra_text": extra, "ip": clientIP(r),
	})
	ev := core.Event{Source: ManualSource, Keyword: a.Keyword, Text: text, ReceivedAt: time.Now(), RawPayload: raw}
	select {
	case s.Events <- ev:
	default:
		http.Error(w, "Ereigniswarteschlange voll — bitte erneut versuchen.", http.StatusServiceUnavailable)
		return
	}
	s.audit(r, "alarm_trigger", a.Name, "Gruppe "+a.GroupName+extraNote(extra))
	if s.Logger != nil {
		s.Logger.Warn("manual_alarm_triggered", "alarm", a.Name, "keyword", a.Keyword, "group", a.GroupName, "user", u.Username)
	}
	w.WriteHeader(http.StatusAccepted)
	writeJSON(w, map[string]any{"queued": true, "alarm": a.Name, "group": a.GroupName})
}

func extraNote(extra string) string {
	if extra == "" {
		return ""
	}
	return ", Zusatztext: " + extra
}
