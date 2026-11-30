package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/db"
)

type memChannelStore struct{ m map[string]db.ChannelConfig }

func (s *memChannelStore) LoadAll(context.Context) ([]db.ChannelConfig, error) {
	var out []db.ChannelConfig
	for _, v := range s.m {
		out = append(out, v)
	}
	return out, nil
}
func (s *memChannelStore) Load(_ context.Context, ch string) (*db.ChannelConfig, error) {
	if v, ok := s.m[ch]; ok {
		return &v, nil
	}
	return nil, nil
}
func (s *memChannelStore) Save(_ context.Context, ch string, enabled bool, cfg map[string]string) error {
	s.m[ch] = db.ChannelConfig{Channel: ch, Enabled: enabled, Config: cfg}
	return nil
}

func putChannel(t *testing.T, s *ConfigServer, ch, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/config/channels/"+ch, strings.NewReader(body))
	w := httptest.NewRecorder()
	s.HandleChannel(w, req)
	return w
}

func TestConfig_EmailSaveAppliesImmediatelyAndKeepsPassword(t *testing.T) {
	store := &memChannelStore{m: map[string]db.ChannelConfig{}}
	s := NewConfigServer(store)
	var gotCfg map[string]string
	var gotEnabled bool
	s.OnChange = func(ch string, enabled bool, cfg map[string]string) bool {
		gotCfg, gotEnabled = cfg, enabled
		return ch == "email"
	}

	w := putChannel(t, s, "email", `{"enabled":true,"config":{"host":"mail.example","port":"25","username":"u","password":"geheim","from":"a@example.org","tls":"none"}}`)
	var resp map[string]bool
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if w.Code != 200 || !resp["applied"] || !gotEnabled || gotCfg["tls"] != "none" {
		t.Fatalf("code=%d body=%s cfg=%v", w.Code, w.Body, gotCfg)
	}

	// The UI sends "***" for an unchanged password → the stored one is kept.
	putChannel(t, s, "email", `{"enabled":true,"config":{"host":"mail.example","port":"25","username":"u","password":"***","from":"a@example.org","tls":"insecure"}}`)
	if store.m["email"].Config["password"] != "geheim" || store.m["email"].Config["tls"] != "insecure" {
		t.Fatalf("stored: %v", store.m["email"].Config)
	}

	// Other channels still need a restart.
	if w := putChannel(t, s, "teams", `{"enabled":true,"config":{"webhook_url":"https://x"}}`); !strings.Contains(w.Body.String(), `"applied":false`) {
		t.Fatalf("teams must report applied=false: %s", w.Body)
	}
}

func TestConfig_EmailFieldsOfferTheEncryptionChoice(t *testing.T) {
	var tls *fieldMeta
	for i := range emailFields {
		if emailFields[i].Key == "tls" {
			tls = &emailFields[i]
		}
	}
	if tls == nil || len(tls.Options) != 3 || tls.Default != "none" {
		t.Fatalf("tls field: %+v", tls)
	}
}

func postTest(t *testing.T, s *ConfigServer, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/config/channels/email/test", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.HandleChannel(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestConfig_EmailTestUsesFormValuesAndStoredPasswordAndReportsErrors(t *testing.T) {
	store := &memChannelStore{m: map[string]db.ChannelConfig{"email": {Channel: "email", Config: map[string]string{"password": "gespeichert"}}}}
	s := NewConfigServer(store)
	var used map[string]string
	var sentTo string
	var fail error
	s.Test = func(_ context.Context, ch string, cfg map[string]string, to string) error {
		used, sentTo = cfg, to
		return fail
	}

	code, out := postTest(t, s, `{"to":"anna@example.org","config":{"host":"neu.example","port":"25","password":"***","from":"a@example.org","tls":"none"}}`)
	if code != 200 || out["ok"] != true || sentTo != "anna@example.org" || used["host"] != "neu.example" || used["password"] != "gespeichert" {
		t.Fatalf("code=%d out=%v used=%v to=%s", code, out, used, sentTo)
	}

	fail = errors.New("x509: certificate is valid for other.example")
	_, out = postTest(t, s, `{"to":"anna@example.org","config":{"host":"h"}}`)
	if out["ok"] != false || !strings.Contains(out["error"].(string), "certificate") {
		t.Fatalf("the real SMTP error must be shown: %v", out)
	}

	if code, _ := postTest(t, s, `{"to":"keine-adresse","config":{}}`); code != 400 {
		t.Fatalf("invalid address must be rejected, got %d", code)
	}
}

func TestConfig_TeamsTestNeedsNoAddressUsesStoredWebhookAndOffersFormat(t *testing.T) {
	store := &memChannelStore{m: map[string]db.ChannelConfig{"teams": {Channel: "teams", Config: map[string]string{"webhook_url": "https://gespeichert.example/hook"}}}}
	s := NewConfigServer(store)
	var gotCh string
	var used map[string]string
	s.Test = func(_ context.Context, ch string, cfg map[string]string, _ string) error {
		gotCh, used = ch, cfg
		return nil
	}
	req := httptest.NewRequest(http.MethodPost, "/api/config/channels/teams/test", strings.NewReader(`{"config":{"webhook_url":"***","format":"adaptive"}}`))
	w := httptest.NewRecorder()
	s.HandleChannel(w, req)
	if w.Code != 200 || gotCh != "teams" || used["webhook_url"] != "https://gespeichert.example/hook" || used["format"] != "adaptive" {
		t.Fatalf("code=%d ch=%s used=%v body=%s", w.Code, gotCh, used, w.Body)
	}
	var f *fieldMeta
	for i := range teamsFields {
		if teamsFields[i].Key == "format" {
			f = &teamsFields[i]
		}
	}
	if f == nil || len(f.Options) != 2 {
		t.Fatalf("format field: %+v", f)
	}
}
