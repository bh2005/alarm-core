package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/bh2005/alarm-core/internal/db"
)

// knownChannels defines the order channels appear in the UI and their
// human-readable labels. New channels must be added here to be visible.
var knownChannels = []channelMeta{
	{ID: "voice", Label: "Voice (Asterisk)", Fields: voiceFields},
	{ID: "voice-smseagle", Label: "Voice (SMSEagle)", Fields: smseagleVoiceFields},
	{ID: "sms", Label: "SMS (SMSEagle)", Fields: smseagleFields},
	{ID: "email", Label: "E-Mail (SMTP)", Fields: emailFields},
	{ID: "teams", Label: "Microsoft Teams", Fields: teamsFields},
	{ID: "imap", Label: "IMAP-Polling (Eingangskanal)", Fields: imapFields},
}

type channelMeta struct {
	ID     string
	Label  string
	Fields []fieldMeta
}

type fieldMeta struct {
	Key       string     `json:"key"`
	Label     string     `json:"label"`
	Sensitive bool       `json:"sensitive"`
	Default   string     `json:"default,omitempty"`
	Hint      string     `json:"hint,omitempty"`
	Options   []fieldOpt `json:"options,omitempty"` // set = the UI shows a selection instead of free text
}

type fieldOpt struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

var voiceFields = []fieldMeta{
	{Key: "host", Label: "AMI Host"},
	{Key: "port", Label: "AMI Port", Default: "5038"},
	{Key: "ami_user", Label: "AMI User"},
	{Key: "ami_password", Label: "AMI Password", Sensitive: true},
	{Key: "channel_template", Label: "Channel Template", Default: "PJSIP/{number}"},
	{Key: "announcement", Label: "Announcement Sound", Default: "alarm-announcement"},
	{Key: "sounds_dir", Label: "Sounds Directory", Default: "/var/lib/asterisk/sounds/custom"},
	{Key: "tts_enabled", Label: "TTS aktivieren (true/false)", Default: "false"},
	{Key: "tts_voice", Label: "TTS Voice", Default: "de"},
	{Key: "tts_speed", Label: "TTS Speed (0 = Standard)", Default: "0"},
}

var smseagleVoiceFields = []fieldMeta{
	{Key: "base_url", Label: "SMSEagle Base URL"},
	{Key: "login", Label: "Login"},
	{Key: "password", Label: "Password", Sensitive: true},
	{Key: "api_key", Label: "API Key (alternativ zu Login/Passwort)", Sensitive: true},
}

var smseagleFields = []fieldMeta{
	{Key: "base_url", Label: "SMSEagle Base URL"},
	{Key: "login", Label: "Login"},
	{Key: "password", Label: "Password", Sensitive: true},
	{Key: "api_key", Label: "API Key (alternativ zu Login/Passwort)", Sensitive: true},
}

var emailFields = []fieldMeta{
	{Key: "host", Label: "SMTP Host"},
	{Key: "port", Label: "SMTP Port", Default: "587"},
	{Key: "username", Label: "Username"},
	{Key: "password", Label: "Password", Sensitive: true},
	{Key: "from", Label: "Absender (From)"},
	{Key: "tls", Label: "Verschlüsselung", Default: "none", Options: []fieldOpt{
		{Value: "none", Label: "Keine (unverschlüsselt)"},
		{Value: "verify", Label: "STARTTLS mit Zertifikatsprüfung"},
		{Value: "insecure", Label: "STARTTLS ohne Zertifikatsprüfung"},
	}, Hint: "Port 25 = meist keine Verschlüsselung, 587 = STARTTLS"},
}

var teamsFields = []fieldMeta{
	{Key: "webhook_url", Label: "Webhook-URL", Sensitive: true,
		Hint: "Teams → Workflows → „Webhook-Anfrage empfangen“ (Nachricht in einem Kanal posten) → URL kopieren"},
	{Key: "format", Label: "Nachrichtenformat", Default: "adaptive", Options: []fieldOpt{
		{Value: "adaptive", Label: "Adaptive Card (Teams Workflows)"},
		{Value: "text", Label: "Einfacher Text (alter Office-365-Connector)"},
	}},
}

var imapFields = []fieldMeta{
	{Key: "host", Label: "IMAP-Server (Hostname/IP)"},
	{Key: "port", Label: "Port", Default: "993"},
	{Key: "tls", Label: "IMAPS (TLS)", Default: "true"},
	{Key: "username", Label: "Benutzername / E-Mail"},
	{Key: "password", Label: "Passwort", Sensitive: true},
	{Key: "folder", Label: "Ordner", Default: "INBOX"},
	{Key: "poll_sec", Label: "Abfrageintervall (Sekunden)", Default: "60"},
	{Key: "source", Label: "Event-Source (wird in Regeln abgeglichen)", Default: "imap"},
}

const sensitiveMarker = "***"

// ChannelConfigResponse is what the API returns per channel.
type ChannelConfigResponse struct {
	Channel string            `json:"channel"`
	Label   string            `json:"label"`
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"`
	Fields  []fieldMeta       `json:"fields"`
}

// ChannelConfigStore is implemented by db.ChannelConfigStore.
type ChannelConfigStore interface {
	LoadAll(ctx context.Context) ([]db.ChannelConfig, error)
	Load(ctx context.Context, channel string) (*db.ChannelConfig, error)
	Save(ctx context.Context, channel string, enabled bool, cfg map[string]string) error
}

// ConfigServer serves channel configuration for the UI settings page.
type ConfigServer struct {
	Store ChannelConfigStore
	// OnChange is called after a channel was saved; it returns true if the change is already
	// active (no restart needed).
	OnChange func(channel string, enabled bool, cfg map[string]string) (applied bool)
	// Test sends a test message through the channel with the given (unsaved) settings; "to" is the
	// recipient address (email only).
	Test func(ctx context.Context, channel string, cfg map[string]string, to string) error
	// Audit is optional (who changed which channel).
	Audit AuditWriter
}

func (s *ConfigServer) audit(r *http.Request, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	actor := ""
	if u, ok := userFromContext(r.Context()); ok {
		actor = u.Username
	}
	_ = s.Audit.Write(r.Context(), actor, action, target, detail, clientIP(r))
}

func NewConfigServer(store ChannelConfigStore) *ConfigServer {
	return &ConfigServer{Store: store}
}

// HandleChannels serves GET /api/config/channels — all channels with
// sensitive fields masked.
func (s *ConfigServer) HandleChannels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	saved, err := s.Store.LoadAll(r.Context())
	if err != nil {
		http.Error(w, "could not load channel configs", http.StatusInternalServerError)
		return
	}

	byChannel := make(map[string]db.ChannelConfig, len(saved))
	for _, cc := range saved {
		byChannel[cc.Channel] = cc
	}

	var out []ChannelConfigResponse
	for _, meta := range knownChannels {
		resp := ChannelConfigResponse{
			Channel: meta.ID,
			Label:   meta.Label,
			Fields:  meta.Fields,
			Config:  make(map[string]string),
		}
		if cc, ok := byChannel[meta.ID]; ok {
			resp.Enabled = cc.Enabled
			for _, f := range meta.Fields {
				if f.Sensitive {
					if cc.Config[f.Key] != "" {
						resp.Config[f.Key] = sensitiveMarker
					}
				} else {
					resp.Config[f.Key] = cc.Config[f.Key]
				}
			}
		} else {
			for _, f := range meta.Fields {
				if !f.Sensitive {
					resp.Config[f.Key] = ""
				}
			}
		}
		out = append(out, resp)
	}

	writeJSON(w, map[string][]ChannelConfigResponse{"channels": out})
}

// HandleChannel serves PUT /api/config/channels/{channel}.
// Sensitive fields sent as "***" are kept unchanged in the DB.
func (s *ConfigServer) HandleChannel(w http.ResponseWriter, r *http.Request) {
	channel := strings.TrimPrefix(r.URL.Path, "/api/config/channels/")
	if ch, ok := strings.CutSuffix(channel, "/test"); ok && (ch == "email" || ch == "teams") {
		s.handleChannelTest(w, r, ch)
		return
	}
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if channel == "" {
		http.Error(w, "channel required", http.StatusBadRequest)
		return
	}

	var meta *channelMeta
	for i := range knownChannels {
		if knownChannels[i].ID == channel {
			meta = &knownChannels[i]
			break
		}
	}
	if meta == nil {
		http.Error(w, "unknown channel", http.StatusBadRequest)
		return
	}

	var body struct {
		Enabled bool              `json:"enabled"`
		Config  map[string]string `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}

	// Load existing config to preserve sensitive fields when marker is sent.
	existing, _ := s.Store.Load(r.Context(), channel)
	existingCfg := map[string]string{}
	if existing != nil {
		existingCfg = existing.Config
	}

	merged := make(map[string]string, len(body.Config))
	for _, f := range meta.Fields {
		v := body.Config[f.Key]
		if f.Sensitive && v == sensitiveMarker {
			merged[f.Key] = existingCfg[f.Key] // keep existing
		} else {
			merged[f.Key] = v
		}
	}

	if err := s.Store.Save(r.Context(), channel, body.Enabled, merged); err != nil {
		http.Error(w, "could not save config", http.StatusInternalServerError)
		return
	}
	applied := false
	if s.OnChange != nil {
		applied = s.OnChange(channel, body.Enabled, merged)
	}
	{
		s.audit(r, "channel_config", channel, "aktiv="+strconv.FormatBool(body.Enabled)+", sofort wirksam="+strconv.FormatBool(applied))
	}
	writeJSON(w, map[string]bool{"applied": applied})
}

// handleChannelTest serves POST /api/config/channels/{email|teams}/test: sends a real test message
// with the settings from the form (so they can be tried before saving) and reports the error verbatim.
func (s *ConfigServer) handleChannelTest(w http.ResponseWriter, r *http.Request, channel string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.Test == nil {
		http.Error(w, "Testmail nicht verfügbar", http.StatusNotImplemented)
		return
	}
	var body struct {
		To     string            `json:"to"`
		Config map[string]string `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	body.To = strings.TrimSpace(body.To)
	if channel == "email" {
		if _, err := mail.ParseAddress(body.To); err != nil {
			http.Error(w, "Bitte eine gültige Empfängeradresse angeben", http.StatusBadRequest)
			return
		}
	}
	var fields []fieldMeta
	for _, k := range knownChannels {
		if k.ID == channel {
			fields = k.Fields
		}
	}
	cfg := map[string]string{}
	existing, _ := s.Store.Load(r.Context(), channel)
	for _, f := range fields {
		v := body.Config[f.Key]
		if f.Sensitive && v == sensitiveMarker && existing != nil {
			v = existing.Config[f.Key]
		}
		cfg[f.Key] = v
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	target := body.To
	if channel != "email" {
		target = "Kanal"
	}
	if err := s.Test(ctx, channel, cfg, body.To); err != nil {
		s.audit(r, "channel_test", channel, "Test ("+target+") fehlgeschlagen: "+err.Error())
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.audit(r, "channel_test", channel, "Test ("+target+") gesendet")
	writeJSON(w, map[string]any{"ok": true})
}
