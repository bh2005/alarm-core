package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeUserStore is an in-memory UserStore.
type fakeUserStore struct {
	byName map[string]*UserRecord
	nextID int
}

func newStore(recs ...*UserRecord) *fakeUserStore {
	s := &fakeUserStore{byName: map[string]*UserRecord{}, nextID: 100}
	for _, r := range recs {
		s.byName[r.Username] = r
	}
	return s
}

func (f *fakeUserStore) FindByUsername(_ context.Context, username string) (*UserRecord, error) {
	for name, r := range f.byName {
		if strings.EqualFold(name, username) { // wie der echte Store: Gross-/Kleinschreibung egal
			return r, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeUserStore) FindByID(_ context.Context, id int) (*UserRecord, error) {
	for _, r := range f.byName {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeUserStore) CreateDirectoryUser(_ context.Context, username string, p Profile, roles []string) (*UserRecord, error) {
	f.nextID++
	r := &UserRecord{User: User{ID: f.nextID, Username: username, FullName: p.FullName, Email: p.Email, GivenName: p.GivenName, Surname: p.Surname, Telephone: p.Telephone, Mobile: p.Mobile, Roles: roles, Source: SourceLDAP, Active: true}}
	f.byName[username] = r
	return r, nil
}

func (f *fakeUserStore) UpdateDirectoryUser(_ context.Context, id int, p Profile, roles []string, setRoles bool) (*UserRecord, error) {
	r, _ := f.FindByID(context.Background(), id)
	r.FullName, r.Email, r.GivenName, r.Surname, r.Telephone, r.Mobile = p.FullName, p.Email, p.GivenName, p.Surname, p.Telephone, p.Mobile
	if setRoles {
		r.Roles = roles
		r.TokenVersion++
	}
	return r, nil
}

func (f *fakeUserStore) TouchLogin(context.Context, int) error { return nil }

func localUser(t *testing.T, name, password string, roles ...string) *UserRecord {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	return &UserRecord{User: User{ID: 1, Username: name, Roles: roles, Source: SourceLocal, Active: true}, PasswordHash: hash}
}

type fakeDir struct {
	du  *DirectoryUser
	err error
	n   int
}

func (d *fakeDir) Authenticate(context.Context, string, string) (*DirectoryUser, error) {
	d.n++
	return d.du, d.err
}

func svcWithDir(store UserStore, d Directory) *Service {
	s := NewService(store, "test-secret", time.Hour)
	if d != nil {
		s.Directory = func() Directory { return d }
	}
	return s
}

func TestLogin_LocalSuccessReturnsTokenAndAccount(t *testing.T) {
	svc := NewService(newStore(localUser(t, "alice", "correct-horse-1", RoleAdmin)), "test-secret", time.Hour)
	tok, rec, err := svc.Login(context.Background(), "alice", "correct-horse-1")
	if err != nil || tok == "" || rec.Username != "alice" {
		t.Fatalf("login failed: %v", err)
	}
	if _, err := svc.Resolve(context.Background(), tok); err != nil {
		t.Fatalf("fresh token must resolve: %v", err)
	}
}

func TestLogin_WrongPasswordUnknownUserEmptyInput(t *testing.T) {
	svc := NewService(newStore(localUser(t, "alice", "correct-horse-1")), "test-secret", time.Hour)
	for _, c := range [][2]string{{"alice", "wrong"}, {"ghost", "x"}, {"", "x"}, {"alice", ""}} {
		if _, _, err := svc.Login(context.Background(), c[0], c[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%q/%q: err = %v, want ErrInvalidCredentials", c[0], c[1], err)
		}
	}
}

func TestLogin_InactiveLocalUserRejected(t *testing.T) {
	u := localUser(t, "bob", "correct-horse-1")
	u.Active = false
	svc := NewService(newStore(u), "test-secret", time.Hour)
	if _, _, err := svc.Login(context.Background(), "bob", "correct-horse-1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("inactive user must not log in, err = %v", err)
	}
}

func TestLogin_LocalAccountNeverFallsBackToLDAP(t *testing.T) {
	// A local account called "alice" must not be reachable with an AD password.
	dir := &fakeDir{du: &DirectoryUser{Username: "alice", AutoCreate: true}}
	svc := svcWithDir(newStore(localUser(t, "alice", "correct-horse-1")), dir)
	if _, _, err := svc.Login(context.Background(), "alice", "ad-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
	if dir.n != 0 {
		t.Fatal("directory must not be asked for a local account")
	}
}

func TestLogin_LDAPAutoCreateWithDefaultRoles(t *testing.T) {
	dir := &fakeDir{du: &DirectoryUser{Username: "carol", FullName: "Carol", Email: "c@example.com", AutoCreate: true, DefaultRoles: []string{RoleViewer}}}
	store := newStore()
	svc := svcWithDir(store, dir)
	_, rec, err := svc.Login(context.Background(), "carol", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Source != SourceLDAP || len(rec.Roles) != 1 || rec.Roles[0] != RoleViewer || rec.FullName != "Carol" {
		t.Fatalf("created account wrong: %+v", rec.User)
	}
}

func TestLogin_LDAPWithoutDefaultRoleCreatesAccountWithoutRights(t *testing.T) {
	dir := &fakeDir{du: &DirectoryUser{Username: "dave", AutoCreate: true}}
	svc := svcWithDir(newStore(), dir)
	_, rec, err := svc.Login(context.Background(), "dave", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Roles) != 0 {
		t.Fatalf("no default role must mean no rights, got %v", rec.Roles)
	}
}

func TestLogin_LDAPAutoCreateOffRejectsUnknownUser(t *testing.T) {
	dir := &fakeDir{du: &DirectoryUser{Username: "erin", AutoCreate: false}}
	svc := svcWithDir(newStore(), dir)
	if _, _, err := svc.Login(context.Background(), "erin", "pw"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}

func TestLogin_LDAPManualRolesKeptWithoutMapping(t *testing.T) {
	existing := &UserRecord{User: User{ID: 7, Username: "frank", Roles: []string{RoleAdmin}, Source: SourceLDAP, Active: true}}
	dir := &fakeDir{du: &DirectoryUser{Username: "frank", AutoCreate: true, MappingActive: false, DefaultRoles: []string{RoleViewer}}}
	svc := svcWithDir(newStore(existing), dir)
	_, rec, err := svc.Login(context.Background(), "frank", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Roles) != 1 || rec.Roles[0] != RoleAdmin || rec.TokenVersion != 0 {
		t.Fatalf("manual admin role must survive an AD login without group mapping: %+v tv=%d", rec.Roles, rec.TokenVersion)
	}
}

func TestLogin_LDAPMappingReplacesRolesAndBumpsTokenVersion(t *testing.T) {
	existing := &UserRecord{User: User{ID: 8, Username: "gina", Roles: []string{RoleAdmin}, Source: SourceLDAP, Active: true}}
	dir := &fakeDir{du: &DirectoryUser{Username: "gina", Roles: []string{RoleViewer}, MappingActive: true, AutoCreate: true}}
	svc := svcWithDir(newStore(existing), dir)
	_, rec, err := svc.Login(context.Background(), "gina", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Roles) != 1 || rec.Roles[0] != RoleViewer || rec.TokenVersion != 1 {
		t.Fatalf("directory must decide roles when mapped: %+v tv=%d", rec.Roles, rec.TokenVersion)
	}
}

func TestLogin_DeactivatedLDAPAccountStaysLocked(t *testing.T) {
	existing := &UserRecord{User: User{ID: 9, Username: "hans", Source: SourceLDAP, Active: false}}
	dir := &fakeDir{du: &DirectoryUser{Username: "hans", AutoCreate: true}}
	svc := svcWithDir(newStore(existing), dir)
	if _, _, err := svc.Login(context.Background(), "hans", "pw"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
	if dir.n != 0 {
		t.Fatal("a deactivated account must be refused before asking the directory")
	}
}

func TestLogin_DirectoryFailureIsInvalidCredentials(t *testing.T) {
	svc := svcWithDir(newStore(), &fakeDir{err: errors.New("boom")})
	if _, _, err := svc.Login(context.Background(), "x", "y"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolve_TokenVersionChangeInvalidatesSession(t *testing.T) {
	u := localUser(t, "alice", "correct-horse-1", RoleAdmin)
	svc := NewService(newStore(u), "test-secret", time.Hour)
	tok, _, err := svc.Login(context.Background(), "alice", "correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}
	u.TokenVersion++ // password change / role change / "end sessions"
	if _, err := svc.Resolve(context.Background(), tok); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("old token must be invalid after token_version bump, err = %v", err)
	}
}

func TestResolve_DeactivationInvalidatesSessionImmediately(t *testing.T) {
	u := localUser(t, "alice", "correct-horse-1", RoleAdmin)
	svc := NewService(newStore(u), "test-secret", time.Hour)
	tok, _, _ := svc.Login(context.Background(), "alice", "correct-horse-1")
	u.Active = false
	if _, err := svc.Resolve(context.Background(), tok); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestVerify_RejectsTokenSignedWithDifferentSecret(t *testing.T) {
	store := newStore(localUser(t, "alice", "correct-horse-1"))
	tok, _, _ := NewService(store, "secret-one", time.Hour).Login(context.Background(), "alice", "correct-horse-1")
	if _, err := NewService(store, "secret-two", time.Hour).Verify(tok); err == nil {
		t.Fatal("token signed with another secret must be rejected")
	}
}

func TestVerify_RejectsExpiredToken(t *testing.T) {
	svc := NewService(newStore(localUser(t, "alice", "correct-horse-1")), "test-secret", -time.Hour)
	tok, _, err := svc.Login(context.Background(), "alice", "correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Verify(tok); err == nil {
		t.Fatal("expired token must be rejected")
	}
}

func TestRoles_NormalizeParseJoinAndAdminShortcut(t *testing.T) {
	got := NormalizeRoles([]string{"viewer", " Admin ", "boss", "viewer", "konfig"})
	if JoinRoles(got) != "admin,konfig,viewer" {
		t.Fatalf("normalized = %v", got)
	}
	if r := ParseRoles(""); len(r) != 0 {
		t.Fatalf("empty = %v", r)
	}
	if !HasAnyRole([]string{RoleAdmin}, RoleBetrieb) {
		t.Fatal("admin must satisfy any role")
	}
	if HasAnyRole([]string{RoleViewer}, RoleKonfig, RoleBetrieb) {
		t.Fatal("viewer must not satisfy konfig/betrieb")
	}
	if HasAnyRole(nil, RoleViewer) {
		t.Fatal("no roles = no access")
	}
	if LegacyRole([]string{RoleKonfig}) != RoleViewer || LegacyRole([]string{RoleAdmin, RoleKonfig}) != RoleAdmin {
		t.Fatal("legacy role mapping wrong")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("alice", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("short password: %v", err)
	}
	if err := ValidatePassword("alicealice1", "ALICEALICE1"); err == nil {
		t.Fatal("password equal to username must be rejected")
	}
	if err := ValidatePassword("alice", "long-enough-pw"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
}

func TestCheckPassword_RejectsWrongPassword(t *testing.T) {
	hash, _ := HashPassword("right")
	if CheckPassword(hash, "wrong") || !CheckPassword(hash, "right") {
		t.Fatal("CheckPassword wrong")
	}
}

// ── Anmeldename: Gross-/Kleinschreibung, @domain und DOMAIN\ spielen keine Rolle ──────────

type recDir struct {
	du   *DirectoryUser
	got  []string
	fail bool
}

func (d *recDir) Authenticate(_ context.Context, username, _ string) (*DirectoryUser, error) {
	d.got = append(d.got, username)
	if d.fail {
		return nil, errors.New("no")
	}
	return d.du, nil
}

func TestSamName(t *testing.T) {
	for in, want := range map[string]string{
		"USER01": "user01", "user01": "user01", " User01 ": "user01", "user01@example.org": "user01",
		"USER01@EXAMPLE.ORG": "user01", `EXAMPLE\USER01`: "user01", "": "", "@x": "@x",
	} {
		if got := SamName(in); got != want {
			t.Errorf("SamName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogin_LocalAccountIgnoresCaseDomainAndPrefix(t *testing.T) {
	svc := NewService(newStore(localUser(t, "alice", "correct-horse-1")), "test-secret", time.Hour)
	for _, in := range []string{"alice", "ALICE", "Alice", "alice@example.org", "ALICE@EXAMPLE.ORG", `EXAMPLE\Alice`} {
		if _, rec, err := svc.Login(context.Background(), in, "correct-horse-1"); err != nil || rec.Username != "alice" {
			t.Errorf("login as %q failed: %v", in, err)
		}
	}
	if _, _, err := svc.Login(context.Background(), "ALICE@example.org", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password must still fail: %v", err)
	}
}

func TestLogin_LocalAccountNamedLikeAnEmailStillWorks(t *testing.T) {
	svc := NewService(newStore(localUser(t, "max@firma.de", "correct-horse-1")), "test-secret", time.Hour)
	if _, rec, err := svc.Login(context.Background(), "MAX@firma.de", "correct-horse-1"); err != nil || rec.Username != "max@firma.de" {
		t.Fatalf("exact (case-insensitive) match must win over stripping the domain: %v", err)
	}
}

func TestLogin_DirectoryUsesBareLowercaseNameAndOneAccount(t *testing.T) {
	dir := &recDir{du: &DirectoryUser{Username: "USER01", AutoCreate: true, DefaultRoles: []string{RoleViewer}}}
	store := newStore()
	svc := svcWithDir(store, dir)
	for _, in := range []string{"USER01@example.org", "user01", "USER01", `DOM\User01`} {
		if _, rec, err := svc.Login(context.Background(), in, "pw"); err != nil || rec.Username != "user01" {
			t.Fatalf("login as %q: %v", in, err)
		}
	}
	if len(store.byName) != 1 {
		t.Fatalf("all spellings must be ONE account, got %d: %v", len(store.byName), store.byName)
	}
	for _, g := range dir.got {
		if g != "user01" {
			t.Fatalf("directory must be asked with the bare lower-case name, got %q", g)
		}
	}
}

func TestLogin_SignInNameDiffersFromAccountName_NoSecondAccount(t *testing.T) {
	existing := &UserRecord{User: User{ID: 7, Username: "ab123", Roles: []string{RoleKonfig}, Source: SourceLDAP, Active: true}}
	dir := &recDir{du: &DirectoryUser{Username: "AB123", AutoCreate: true, DefaultRoles: []string{RoleViewer}}}
	store := newStore(existing)
	svc := svcWithDir(store, dir)
	_, rec, err := svc.Login(context.Background(), "anna.beispiel@example.org", "pw") // UPN-Präfix != sAMAccountName
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID != 7 || len(store.byName) != 1 {
		t.Fatalf("the existing account must be found via the directory's account name: id=%d accounts=%d", rec.ID, len(store.byName))
	}
	if len(rec.Roles) != 1 || rec.Roles[0] != RoleKonfig {
		t.Fatalf("manual roles must stay: %v", rec.Roles)
	}
}

func TestLogin_ADNameMatchingALocalAccountNeverTakesItOver(t *testing.T) {
	local := localUser(t, "ab123", "correct-horse-1", RoleAdmin)
	dir := &recDir{du: &DirectoryUser{Username: "AB123", AutoCreate: true}}
	svc := svcWithDir(newStore(local), dir)
	if _, _, err := svc.Login(context.Background(), "anna.beispiel@example.org", "any-ad-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("an AD login must not become the local admin account: %v", err)
	}
}
