package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/bh2005/alarm-core/internal/db"
)

// wizardRequest is everything the "Neuer Alarm" assistant collects.
type wizardRequest struct {
	// 1. Grundlagen
	Name        string `json:"name"`
	Description string `json:"description"`
	Keyword     string `json:"keyword"`
	Message     string `json:"message"`
	Color       string `json:"color"`
	Confirm     *bool  `json:"confirm"`
	// 2. Wer wird alarmiert
	GroupID  int `json:"group_id"`
	NewGroup *struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"new_group"`
	Channels []string `json:"channels"`
	// 3. Verhalten
	Priority           int      `json:"priority"`
	RequireAck         bool     `json:"require_ack"`
	RepeatIntervalSec  int      `json:"repeat_interval_sec"`
	RepeatMax          int      `json:"repeat_max"`
	EscalationPolicyID *int     `json:"escalation_policy_id"`
	EscalationChannels []string `json:"escalation_channels"`
	EscalationDelaySec int      `json:"escalation_delay_seconds"`
	// 4. Ausloeser
	Manual  bool `json:"manual"`  // Button im Alarmbedienfeld (Quelle MANUAL)
	Webhook bool `json:"webhook"` // automatisch per API/Webhook (Quelle WEBHOOK)
}

// validate returns a user-facing message for the first problem, or "".
func (w *wizardRequest) validate() string {
	w.Name = strings.TrimSpace(w.Name)
	w.Keyword = strings.TrimSpace(w.Keyword)
	w.Message = strings.TrimSpace(w.Message)
	w.Description = strings.TrimSpace(w.Description)
	if w.Color == "" {
		w.Color = "red"
	}
	if msg := validateAlarmFields(w.Name, w.Message, w.Color); msg != "" {
		return msg
	}
	if !keywordRE.MatchString(w.Keyword) {
		return "Stichwort: 1–50 Zeichen, nur Buchstaben, Ziffern und . _ - (keine Leerzeichen), z. B. BRAND"
	}
	if !w.Manual && !w.Webhook {
		return "Wählen Sie mindestens einen Auslöser: Bedienfeld-Button und/oder automatisch per Webhook"
	}
	if w.GroupID <= 0 && (w.NewGroup == nil || strings.TrimSpace(w.NewGroup.Name) == "") {
		return "Wählen Sie die Alarmgruppe oder legen Sie eine neue an"
	}
	if len(w.Channels) == 0 {
		return "Wählen Sie mindestens einen Kanal (z. B. sms, voice, email)"
	}
	if w.Priority < 0 || w.Priority > 100 {
		return "Priorität: 0–100 (kleiner = wichtiger)"
	}
	if w.RepeatIntervalSec < 0 || (w.RepeatIntervalSec > 0 && w.RepeatIntervalSec < 30) {
		return "Wiederholung: mindestens 30 Sekunden Abstand"
	}
	if w.RepeatMax < 0 || w.RepeatMax > 20 {
		return "Wiederholung: höchstens 20 Versuche"
	}
	if (w.RepeatIntervalSec > 0 || w.EscalationPolicyID != nil || len(w.EscalationChannels) > 0) && !w.RequireAck {
		return "Wiederholung und Eskalation brauchen „Quittierung erwarten“ — sonst wissen sie nicht, wann sie enden"
	}
	if w.EscalationPolicyID != nil && len(w.EscalationChannels) > 0 {
		return "Eskalation: entweder eine Richtlinie oder eigene Kanäle, nicht beides"
	}
	return ""
}

func (w *wizardRequest) rule(source string, groupID int) db.RuleRecord {
	prio := w.Priority
	if prio == 0 {
		prio = 10
	}
	delay := w.EscalationDelaySec
	if len(w.EscalationChannels) > 0 && delay <= 0 {
		delay = 120
	}
	esc := w.EscalationChannels
	if esc == nil {
		esc = []string{}
	}
	return db.RuleRecord{
		Source: source, Keyword: w.Keyword, TargetGroupID: groupID, Channels: w.Channels, Priority: prio, Active: true,
		RequireAck: w.RequireAck, EscalationChannels: esc, EscalationDelaySec: delay,
		RepeatIntervalSec: w.RepeatIntervalSec, RepeatMax: w.RepeatMax, EscalationPolicyID: w.EscalationPolicyID,
	}
}

// HandleWizard serves POST /api/alarms/wizard: creates (optionally) the group, the alarm button and
// the rule(s) in one step; everything is rolled back if one part fails.
func (s *AlarmsServer) HandleWizard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sc, ok := s.requireScope(w, r)
	if !ok {
		return
	}
	var req wizardRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if !sc.all {
		// Group administrators: manual alarms of their own groups only (no new groups, no API-triggered rules).
		if req.NewGroup != nil || !sc.allows(req.GroupID) {
			http.Error(w, "Sie dürfen Alarme nur für Gruppen anlegen, die Sie verwalten", http.StatusForbidden)
			return
		}
		if req.Webhook {
			http.Error(w, "Die automatische Auslösung per API/Webhook ist Administratoren und der Konfigurationsrolle vorbehalten", http.StatusForbidden)
			return
		}
	}
	if msg := req.validate(); msg != "" {
		http.Error(w, msg, http.StatusUnprocessableEntity)
		return
	}
	ctx := r.Context()

	// No clashes: alarm keyword/name and rules with the same source+keyword.
	if exists, err := s.Alarms.KeywordExists(ctx, req.Keyword); err != nil {
		http.Error(w, "could not check keyword", http.StatusInternalServerError)
		return
	} else if exists {
		http.Error(w, fmt.Sprintf("Das Stichwort „%s“ wird schon von einem Alarm verwendet", req.Keyword), http.StatusConflict)
		return
	}
	rules, err := s.Rules.List(ctx)
	if err != nil {
		http.Error(w, "could not check rules", http.StatusInternalServerError)
		return
	}
	for _, ru := range rules {
		if ru.Keyword == req.Keyword && ((req.Manual && ru.Source == ManualSource) || (req.Webhook && ru.Source == "WEBHOOK")) {
			http.Error(w, fmt.Sprintf("Es gibt schon eine Regel für Quelle %s und Stichwort „%s“ — bitte ein anderes Stichwort wählen", ru.Source, ru.Keyword), http.StatusConflict)
			return
		}
	}

	// Rollback bookkeeping.
	var undo []func()
	fail := func(status int, msg string) {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		http.Error(w, msg, status)
	}

	groupID, groupName := req.GroupID, ""
	groups, err := s.Groups.List(ctx)
	if err != nil {
		http.Error(w, "could not load groups", http.StatusInternalServerError)
		return
	}
	if req.NewGroup != nil && strings.TrimSpace(req.NewGroup.Name) != "" {
		g, err := s.Groups.Create(ctx, strings.TrimSpace(req.NewGroup.Name), strings.TrimSpace(req.NewGroup.Description))
		if err != nil {
			http.Error(w, "Die Gruppe konnte nicht angelegt werden (Name vergeben?)", http.StatusConflict)
			return
		}
		groupID, groupName = g.ID, g.Name
		undo = append(undo, func() { _ = s.Groups.Delete(ctx, g.ID) })
	} else {
		for _, g := range groups {
			if g.ID == groupID {
				groupName = g.Name
			}
		}
		if groupName == "" {
			http.Error(w, "Alarmgruppe nicht gefunden", http.StatusUnprocessableEntity)
			return
		}
	}

	result := map[string]any{"group": map[string]any{"id": groupID, "name": groupName, "created": req.NewGroup != nil && groupID != req.GroupID}}
	confirm := true
	if req.Confirm != nil {
		confirm = *req.Confirm
	}

	if req.Manual {
		al, err := s.Alarms.Create(ctx, db.AlarmRecord{Name: req.Name, Description: req.Description, Keyword: req.Keyword,
			GroupID: groupID, Message: req.Message, Color: req.Color, Confirm: confirm, Active: true})
		if err != nil {
			fail(http.StatusConflict, "Der Alarm konnte nicht angelegt werden (Name vergeben?)")
			return
		}
		undo = append(undo, func() { _ = s.Alarms.Delete(ctx, al.ID) })
		result["alarm"] = al
		ru, err := s.Rules.Create(ctx, req.rule(ManualSource, groupID))
		if err != nil {
			fail(http.StatusInternalServerError, "Die Regel für den Button konnte nicht angelegt werden")
			return
		}
		undo = append(undo, func() { _ = s.Rules.Delete(ctx, ru.ID) })
		result["manual_rule"] = ru
	}
	if req.Webhook {
		ru, err := s.Rules.Create(ctx, req.rule("WEBHOOK", groupID))
		if err != nil {
			fail(http.StatusInternalServerError, "Die Regel für den Webhook konnte nicht angelegt werden")
			return
		}
		undo = append(undo, func() { _ = s.Rules.Delete(ctx, ru.ID) })
		result["webhook_rule"] = ru
		text := req.Message
		if text == "" {
			text = req.Name
		}
		result["webhook_example"] = map[string]any{
			"method": "POST", "path": "/api/events", "header": "X-API-Key: <API-Schlüssel>",
			"body": map[string]string{"source": "WEBHOOK", "keyword": req.Keyword, "text": text},
		}
	}
	if al, ok := result["alarm"].(db.AlarmRecord); ok {
		if fresh, err := s.Alarms.Get(ctx, al.ID); err == nil && fresh != nil {
			result["alarm"] = *fresh
		}
	}
	s.changed()
	s.audit(r, "alarm_create", req.Name, fmt.Sprintf("Stichwort %s, Gruppe %s, Kanäle %s, manuell=%t, webhook=%t",
		req.Keyword, groupName, strings.Join(req.Channels, "+"), req.Manual, req.Webhook))
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, result)
}
