package api

import (
	"strings"
	"testing"

	"github.com/bh2005/alarm-core/internal/auth"
)

func TestLogin_AnySpellingOfTheName(t *testing.T) {
	e := newEnv()
	e.store.add(t, "user01", "long-enough-pw", auth.SourceLocal, auth.RoleViewer)
	for _, in := range []string{"user01", "USER01", "User01", "user01@example.org", "USER01@EXAMPLE.ORG", `EXAMPLE\USER01`} {
		rec := do(e.sess.HandleLogin, "POST", "/auth/login", "", map[string]string{"username": in, "password": "long-enough-pw"})
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"user01"`) {
			t.Errorf("login as %q: %d %s", in, rec.Code, rec.Body.String())
		}
	}
}

func TestUsers_CreateStoresLowerCaseAndRejectsOddNames(t *testing.T) {
	e := newEnv()
	e.store.add(t, "adm", "long-enough-pw", auth.SourceLocal, auth.RoleAdmin)
	tok := e.token(t, "adm", "long-enough-pw")
	h := adminHandler(e, e.users.HandleCreate)
	rec := do(h, "POST", "/api/users/create", tok, map[string]any{"username": " Neu.User ", "password": "long-enough-pw", "roles": []string{"viewer"}})
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"username":"neu.user"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"mit leerzeichen", `DOM\user`, "-lead", "über"} {
		if got := do(h, "POST", "/api/users/create", tok, map[string]any{"username": bad, "password": "long-enough-pw"}).Code; got != 422 {
			t.Errorf("%q: %d, want 422", bad, got)
		}
	}
}
