package ldap

import (
	"context"
	"strings"
	"testing"
)

type memStore struct{ m map[string]string }

func (s *memStore) Get(_ context.Context, k string) (string, bool, error) {
	v, ok := s.m[k]
	return v, ok, nil
}
func (s *memStore) Set(_ context.Context, k, v string) error { s.m[k] = v; return nil }

func TestURLs_SplitsOnSpaceCommaSemicolon(t *testing.T) {
	s := Settings{URL: "ldaps://a:636, ldaps://b:636;ldap://c  "}
	got := s.URLs()
	if len(got) != 3 || got[0] != "ldaps://a:636" || got[2] != "ldap://c" {
		t.Fatalf("urls = %v", got)
	}
}

func TestActive_NeedsEnabledURLAndDomainOrBindDN(t *testing.T) {
	base := Defaults()
	if base.Active() {
		t.Fatal("defaults must be inactive")
	}
	base.Enabled, base.URL = true, "ldaps://a"
	if base.Active() {
		t.Fatal("without domain/bind_dn must be inactive")
	}
	base.Domain = "example.com"
	if !base.Active() {
		t.Fatal("enabled + url + domain must be active")
	}
}

func TestValidate(t *testing.T) {
	ok := Defaults()
	ok.Enabled, ok.URL, ok.Domain, ok.BaseDN = true, "ldaps://dc1:636 ldaps://dc2:636", "example.com", "DC=corp,DC=example,DC=com"
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid settings rejected: %v", err)
	}
	cases := map[string]func(*Settings){
		"url scheme":      func(s *Settings) { s.URL = "http://x" },
		"base dn missing": func(s *Settings) { s.BaseDN = "" },
		"filter":          func(s *Settings) { s.UserFilter = "(sAMAccountName=x)" },
		"admin default":   func(s *Settings) { s.DefaultRoles = []string{"admin"} },
		"unknown default": func(s *Settings) { s.DefaultRoles = []string{"boss"} },
		"unknown mapping": func(s *Settings) { s.GroupRoles = map[string]string{"boss": "CN=x"} },
		"bad pem":         func(s *Settings) { s.CAPEM = "not a cert" },
	}
	for name, mut := range cases {
		s := ok
		s.GroupRoles = map[string]string{}
		mut(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

func TestRolesFromGroups_OrderAndMembership(t *testing.T) {
	gr := map[string]string{"viewer": "CN=v", "admin": "CN=a", "betrieb": "CN=b", "konfig": ""}
	member := func(g string) bool { return g == "CN=v" || g == "CN=a" }
	got := RolesFromGroups(gr, member)
	if strings.Join(got, ",") != "admin,viewer" {
		t.Fatalf("roles = %v, want admin,viewer in AllRoles order", got)
	}
	if got := RolesFromGroups(gr, func(string) bool { return false }); len(got) != 0 {
		t.Fatalf("no membership must give no roles, got %v", got)
	}
}

func TestMappingActive(t *testing.T) {
	s := Defaults()
	if s.MappingActive() {
		t.Fatal("no mapping = inactive")
	}
	s.GroupRoles = map[string]string{"admin": "  "}
	if s.MappingActive() {
		t.Fatal("blank DN is no mapping")
	}
	s.GroupRoles["admin"] = "CN=a"
	if !s.MappingActive() {
		t.Fatal("DN present = active")
	}
}

func TestManager_SaveKeepsBindPasswordAndHidesItInPublic(t *testing.T) {
	st := &memStore{m: map[string]string{}}
	m := NewManager(st, nil)
	en := true
	url, dom, base, pw := "ldaps://dc1:636", "example.com", "DC=x", "geheim"
	if _, err := m.Save(context.Background(), Patch{Enabled: &en, URL: &url, Domain: &dom, BaseDN: &base, BindPassword: &pw}); err != nil {
		t.Fatal(err)
	}
	empty := ""
	pub, err := m.Save(context.Background(), Patch{BindPassword: &empty}) // empty = keep
	if err != nil {
		t.Fatal(err)
	}
	if !pub.BindPasswordSet || pub.Settings.BindPassword != "" {
		t.Fatalf("public must flag but not expose the password: %+v", pub)
	}
	if m.Get().BindPassword != "geheim" {
		t.Fatal("empty bind_password must keep the stored value")
	}
	if _, err := m.Save(context.Background(), Patch{ClearBindPassword: true}); err != nil {
		t.Fatal(err)
	}
	if m.Get().BindPassword != "" {
		t.Fatal("clear_bind_password must clear it")
	}
	// reload from the store
	m2 := NewManager(st, nil)
	if err := m2.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !m2.Get().Active() {
		t.Fatal("stored settings must be active after reload")
	}
}

func TestManager_DirectoryNilWhenOff(t *testing.T) {
	m := NewManager(&memStore{m: map[string]string{}}, nil)
	if m.Directory() != nil {
		t.Fatal("LDAP must be off by default")
	}
}

func TestAuthenticate_RejectsEmptyPasswordAndBadUsername(t *testing.T) {
	s := Defaults()
	s.Enabled, s.URL, s.Domain, s.BaseDN = true, "ldaps://127.0.0.1:1", "example.com", "DC=x"
	a := New(s, nil)
	for _, c := range [][2]string{{"user", ""}, {"us*er", "pw"}, {"", "pw"}} {
		if _, err := a.Authenticate(context.Background(), c[0], c[1]); err == nil {
			t.Errorf("%q/%q must be rejected before any network access", c[0], c[1])
		}
	}
}

func TestDiagnose_WithoutUserUPNModeAsksForCredentials(t *testing.T) {
	s := Defaults()
	s.Enabled, s.URL, s.Domain, s.BaseDN = true, "ldaps://127.0.0.1:1", "example.com", "DC=x"
	d := Diagnose(s, "", "", nil)
	if !d.OK || len(d.Steps) != 1 {
		t.Fatalf("diagnosis = %+v", d)
	}
}
