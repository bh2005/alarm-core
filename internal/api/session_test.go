package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

// memUsers implements auth.UserStore, SessionUsers and UsersStore in memory.
type memUsers struct {
	byID   map[int]*auth.UserRecord
	nextID int
}

func newMem() *memUsers { return &memUsers{byID: map[int]*auth.UserRecord{}, nextID: 0} }

func (m *memUsers) add(t *testing.T, name, password, source string, roles ...string) *auth.UserRecord {
	t.Helper()
	m.nextID++
	hash := ""
	if password != "" {
		var err error
		if hash, err = auth.HashPassword(password); err != nil {
			t.Fatal(err)
		}
	}
	r := &auth.UserRecord{User: auth.User{ID: m.nextID, Username: name, Roles: roles, Source: source, Active: true}, PasswordHash: hash}
	m.byID[r.ID] = r
	return r
}

func (m *memUsers) FindByUsername(_ context.Context, n string) (*auth.UserRecord, error) {
	for _, r := range m.byID {
		if strings.EqualFold(r.Username, n) { // wie der echte Store
			return r, nil
		}
	}
	return nil, auth.ErrNotFound
}
func (m *memUsers) FindByID(_ context.Context, id int) (*auth.UserRecord, error) {
	if r, ok := m.byID[id]; ok {
		return r, nil
	}
	return nil, auth.ErrNotFound
}
func (m *memUsers) CreateDirectoryUser(context.Context, string, auth.Profile, []string) (*auth.UserRecord, error) {
	return nil, nil
}
func (m *memUsers) UpdateDirectoryUser(context.Context, int, auth.Profile, []string, bool) (*auth.UserRecord, error) {
	return nil, nil
}
func (m *memUsers) TouchLogin(context.Context, int) error { return nil }
func (m *memUsers) List(context.Context) ([]auth.User, error) {
	out := []auth.User{}
	for _, r := range m.byID {
		out = append(out, r.User)
	}
	return out, nil
}
func (m *memUsers) Create(_ context.Context, p db.CreateParams) (*auth.UserRecord, error) {
	m.nextID++
	r := &auth.UserRecord{User: auth.User{ID: m.nextID, Username: p.Username, Roles: auth.NormalizeRoles(p.Roles), Source: auth.SourceLocal, Active: true}, PasswordHash: p.PasswordHash}
	m.byID[r.ID] = r
	return r, nil
}
func (m *memUsers) SetRoles(_ context.Context, id int, roles []string) error {
	m.byID[id].Roles = auth.NormalizeRoles(roles)
	m.byID[id].TokenVersion++
	return nil
}
func (m *memUsers) SetActive(_ context.Context, id int, a bool) error {
	m.byID[id].Active = a
	m.byID[id].TokenVersion++
	return nil
}
func (m *memUsers) SetPassword(_ context.Context, id int, hash string) error {
	m.byID[id].PasswordHash = hash
	m.byID[id].TokenVersion++
	return nil
}
func (m *memUsers) RevokeSessions(_ context.Context, id int) error {
	m.byID[id].TokenVersion++
	return nil
}
func (m *memUsers) SetProfile(context.Context, int, auth.Profile) error {
	return nil
}
func (m *memUsers) SetRecipientID(_ context.Context, id int, rid *int) error {
	m.byID[id].RecipientID = rid
	return nil
}
func (m *memUsers) Delete(_ context.Context, id int) error { delete(m.byID, id); return nil }
func (m *memUsers) CountActiveAdminsExcept(_ context.Context, id int) (int, error) {
	n := 0
	for _, r := range m.byID {
		if r.ID != id && r.Active && auth.HasRole(r.Roles, auth.RoleAdmin) {
			n++
		}
	}
	return n, nil
}

type memAudit struct{ entries []string }

func (a *memAudit) Write(_ context.Context, actor, action, target, detail, ip string) error {
	a.entries = append(a.entries, action+":"+target)
	return nil
}
func (a *memAudit) has(entry string) bool {
	for _, e := range a.entries {
		if e == entry {
			return true
		}
	}
	return false
}

type env struct {
	store *memUsers
	svc   *auth.Service
	sess  *SessionServer
	users *UsersServer
	audit *memAudit
}

func newEnv() *env {
	m := newMem()
	svc := auth.NewService(m, "test-secret", time.Hour)
	au := &memAudit{}
	sess := NewSessionServer(svc)
	sess.Audit, sess.Users = au, m
	return &env{store: m, svc: svc, sess: sess, users: NewUsersServer(m, au), audit: au}
}

func (e *env) token(t *testing.T, name, pw string) string {
	t.Helper()
	tok, _, err := e.svc.Login(context.Background(), name, pw)
	if err != nil {
		t.Fatalf("login %s: %v", name, err)
	}
	return tok
}

func do(h http.HandlerFunc, method, path, token string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func ok200(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func TestRequireRole_Matrix(t *testing.T) {
	e := newEnv()
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	e.store.add(t, "nor", "long-enough-pw", auth.SourceLocal)
	h := e.sess.RequireRole(ok200, auth.RoleKonfig)

	cases := map[string]int{"adm": 200, "kon": 200, "vie": 403, "nor": 403}
	for user, want := range cases {
		if got := do(h, "GET", "/", e.token(t, user, "long-enough-pw"), nil).Code; got != want {
			t.Errorf("%s: code %d, want %d", user, got, want)
		}
	}
	if got := do(h, "GET", "/", "", nil).Code; got != http.StatusUnauthorized {
		t.Errorf("no token: %d, want 401", got)
	}
	if got := do(h, "GET", "/", "garbage", nil).Code; got != http.StatusUnauthorized {
		t.Errorf("bad token: %d, want 401", got)
	}
}

func TestRequireRoleRW_ReadAndWriteRolesDiffer(t *testing.T) {
	e := newEnv()
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	e.store.add(t, "bet", "long-enough-pw", auth.SourceLocal, auth.RoleBetrieb)
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	h := e.sess.RequireRoleRW(ok200, auth.AllRoles, []string{auth.RoleKonfig})

	for _, c := range []struct {
		user, method string
		want         int
	}{
		{"vie", "GET", 200}, {"bet", "GET", 200}, {"kon", "GET", 200},
		{"vie", "POST", 403}, {"bet", "DELETE", 403}, {"kon", "POST", 200}, {"kon", "PUT", 200},
	} {
		if got := do(h, c.method, "/", e.token(t, c.user, "long-enough-pw"), nil).Code; got != c.want {
			t.Errorf("%s %s: %d, want %d", c.user, c.method, got, c.want)
		}
	}
}

func TestAccountWithoutRoles_CanReadMeButNothingElse(t *testing.T) {
	e := newEnv()
	e.store.add(t, "nor", "long-enough-pw", auth.SourceLocal)
	tok := e.token(t, "nor", "long-enough-pw")

	rec := do(e.sess.RequireSession(e.sess.HandleMe), "GET", "/auth/me", tok, nil)
	if rec.Code != 200 {
		t.Fatalf("/auth/me: %d", rec.Code)
	}
	var me MeResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	if !me.NoRights || len(me.Roles) != 0 {
		t.Fatalf("no_rights must be set: %+v", me)
	}
	if got := do(e.sess.RequireAnyRole(ok200), "GET", "/", tok, nil).Code; got != 403 {
		t.Fatalf("RequireAnyRole for rightless account: %d, want 403", got)
	}
}

func TestRoleChangeTakesEffectImmediately(t *testing.T) {
	e := newEnv()
	u := e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	tok := e.token(t, "kon", "long-enough-pw")
	h := e.sess.RequireRole(ok200, auth.RoleKonfig)
	if do(h, "GET", "/", tok, nil).Code != 200 {
		t.Fatal("precondition")
	}
	_ = e.store.SetRoles(context.Background(), u.ID, []string{auth.RoleViewer}) // bumps token_version
	if got := do(h, "GET", "/", tok, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("old token after role change: %d, want 401", got)
	}
}

func TestDeactivationEndsSessionImmediately(t *testing.T) {
	e := newEnv()
	u := e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	tok := e.token(t, "vie", "long-enough-pw")
	u.Active = false
	if got := do(e.sess.RequireAnyRole(ok200), "GET", "/", tok, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("deactivated account: %d, want 401", got)
	}
}

func TestLogin_FailuresAreAuditedAndRateLimited(t *testing.T) {
	e := newEnv()
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	bad := map[string]string{"username": "vie", "password": "wrong"}
	for i := 0; i < 8; i++ {
		if got := do(e.sess.HandleLogin, "POST", "/auth/login", "", bad).Code; got != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d, want 401", i, got)
		}
	}
	if got := do(e.sess.HandleLogin, "POST", "/auth/login", "", bad).Code; got != http.StatusTooManyRequests {
		t.Fatalf("9th attempt: %d, want 429", got)
	}
	// Even the correct password is refused while blocked.
	good := map[string]string{"username": "vie", "password": "long-enough-pw"}
	if got := do(e.sess.HandleLogin, "POST", "/auth/login", "", good).Code; got != http.StatusTooManyRequests {
		t.Fatalf("blocked address with right password: %d, want 429", got)
	}
	if !e.audit.has("login_failed:vie") || !e.audit.has("login_blocked:vie") {
		t.Fatalf("audit entries missing: %v", e.audit.entries)
	}
}

func TestLogin_SuccessIsAuditedAndReturnsUser(t *testing.T) {
	e := newEnv()
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	rec := do(e.sess.HandleLogin, "POST", "/auth/login", "", map[string]string{"username": "vie", "password": "long-enough-pw"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"token"`) || !strings.Contains(rec.Body.String(), `"roles":["viewer"]`) {
		t.Fatalf("login response: %d %s", rec.Code, rec.Body.String())
	}
	if !e.audit.has("login:vie") {
		t.Fatalf("audit: %v", e.audit.entries)
	}
}

func TestChangeOwnPassword(t *testing.T) {
	e := newEnv()
	e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	old := e.token(t, "vie", "long-enough-pw")
	h := e.sess.RequireSession(e.sess.HandlePassword)

	if got := do(h, "POST", "/auth/password", old, map[string]string{"current_password": "nope", "new_password": "another-long-pw"}).Code; got != 403 {
		t.Errorf("wrong current password: %d, want 403", got)
	}
	if got := do(h, "POST", "/auth/password", old, map[string]string{"current_password": "long-enough-pw", "new_password": "short"}).Code; got != 422 {
		t.Errorf("weak new password: %d, want 422", got)
	}
	rec := do(h, "POST", "/auth/password", old, map[string]string{"current_password": "long-enough-pw", "new_password": "another-long-pw"})
	if rec.Code != 200 {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if _, err := e.svc.Resolve(context.Background(), out["token"]); err != nil {
		t.Errorf("returned token must work: %v", err)
	}
	if _, err := e.svc.Resolve(context.Background(), old); err == nil {
		t.Error("old token must be invalid after a password change")
	}
	if _, _, err := e.svc.Login(context.Background(), "vie", "another-long-pw"); err != nil {
		t.Errorf("new password must work: %v", err)
	}
}

func TestChangeOwnPassword_RefusedForDirectoryAccounts(t *testing.T) {
	e := newEnv()
	u := e.store.add(t, "ad", "", auth.SourceLDAP, auth.RoleViewer)
	tok, _ := e.svc.IssueToken(u)
	h := e.sess.RequireSession(e.sess.HandlePassword)
	if got := do(h, "POST", "/auth/password", tok, map[string]string{"current_password": "x", "new_password": "another-long-pw"}).Code; got != http.StatusConflict {
		t.Fatalf("AD account: %d, want 409", got)
	}
}

func adminHandler(e *env, h http.HandlerFunc) http.HandlerFunc { return e.sess.RequireAdmin(h) }

func TestUsers_OnlyAdminsMayManage(t *testing.T) {
	e := newEnv()
	e.store.add(t, "kon", "long-enough-pw", auth.SourceLocal, auth.RoleKonfig)
	if got := do(adminHandler(e, e.users.HandleList), "GET", "/api/users", e.token(t, "kon", "long-enough-pw"), nil).Code; got != 403 {
		t.Fatalf("konfig must not list users: %d", got)
	}
}

func TestUsers_CreateValidatesPasswordAndNormalizesRoles(t *testing.T) {
	e := newEnv()
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	tok := e.token(t, "adm", "long-enough-pw")
	h := adminHandler(e, e.users.HandleCreate)

	if got := do(h, "POST", "/api/users/create", tok, map[string]any{"username": "neu", "password": "kurz", "roles": []string{"viewer"}}).Code; got != 422 {
		t.Errorf("weak password: %d, want 422", got)
	}
	rec := do(h, "POST", "/api/users/create", tok, map[string]any{"username": "neu", "password": "long-enough-pw", "roles": []string{"viewer", "boss", "konfig"}})
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"roles":["konfig","viewer"]`) {
		t.Errorf("roles not normalized: %s", rec.Body.String())
	}
	if !e.audit.has("user_create:neu") {
		t.Errorf("audit: %v", e.audit.entries)
	}
}

func TestUsers_LastAdminIsProtected(t *testing.T) {
	e := newEnv()
	a1 := e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	tok := e.token(t, "adm", "long-enough-pw")
	roles := adminHandler(e, e.users.HandleSetRoles)
	active := adminHandler(e, e.users.HandleSetActive)
	del := adminHandler(e, e.users.HandleDelete)
	path := "/api/users/" + itoa(a1.ID)

	if got := do(roles, "POST", path+"/roles", tok, map[string]any{"roles": []string{"viewer"}}).Code; got != 409 {
		t.Errorf("removing admin role from last admin: %d, want 409", got)
	}
	if got := do(active, "POST", path+"/active", tok, map[string]any{"active": false}).Code; got != 409 {
		t.Errorf("deactivating own account: %d, want 409", got)
	}
	if got := do(del, "DELETE", path, tok, nil).Code; got != 409 {
		t.Errorf("deleting own account: %d, want 409", got)
	}
	// With a second admin the first one may be demoted.
	e.store.add(t, "adm2", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	if got := do(roles, "POST", path+"/roles", tok, map[string]any{"roles": []string{"viewer"}}).Code; got != 204 {
		t.Errorf("demoting with second admin present: %d, want 204", got)
	}
}

func TestUsers_ResetPasswordLocalOnlyAndEndsSessions(t *testing.T) {
	e := newEnv()
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	local := e.store.add(t, "vie", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	ad := e.store.add(t, "ad", "", auth.SourceLDAP, auth.RoleViewer)
	tok := e.token(t, "adm", "long-enough-pw")
	viewerTok := e.token(t, "vie", "long-enough-pw")
	h := adminHandler(e, e.users.HandleResetPassword)

	if got := do(h, "POST", "/api/users/"+itoa(ad.ID)+"/password", tok, map[string]string{"password": "brand-new-password"}).Code; got != 409 {
		t.Errorf("AD account: %d, want 409", got)
	}
	if got := do(h, "POST", "/api/users/"+itoa(local.ID)+"/password", tok, map[string]string{"password": "short"}).Code; got != 422 {
		t.Errorf("weak: %d, want 422", got)
	}
	if got := do(h, "POST", "/api/users/"+itoa(local.ID)+"/password", tok, map[string]string{"password": "brand-new-password"}).Code; got != 204 {
		t.Fatalf("reset: %d, want 204", got)
	}
	if _, err := e.svc.Resolve(context.Background(), viewerTok); err == nil {
		t.Error("user's old session must end after an admin password reset")
	}
	if !e.audit.has("password_reset:vie") {
		t.Errorf("audit: %v", e.audit.entries)
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }
