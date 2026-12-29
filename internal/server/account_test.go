package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-webauthn/webauthn/webauthn"
)

// What Settings shows of an account (Devices and sign-in, Notifications,
// Activity) is its user's alone: neither an admin nor the owner of one's
// group reads another's or changes anything there, and what lets one in
// (a cookie, a passkey's key) is told to nobody.
func TestAccountIsItsUsers(t *testing.T) {
	s := newAuditedServer(t, Options{})
	people := map[string]string{}
	as := map[string]reqOpt{"nobody": func(*http.Request) {}}
	for _, name := range []string{"alice", "bob", "carol", "dave"} {
		u, err := s.users.CreateUser(name, "", name == "alice")
		if err != nil {
			t.Fatal(err)
		}
		people[name] = u.ID
		as[name] = s.signIn(t, u.ID)
		if err := s.users.AddPasskey(u.ID, webauthn.Credential{ID: []byte("two-" + name), PublicKey: []byte("sesame-" + name)}, "own-"+name+"-key"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.users.NewSignIn(u.ID, "own-"+name+"-device", "198.51.100."+itoa(len(people)), true); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.users.CreateGroup("acme", people["carol"])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, people["bob"], "member"); err != nil {
		t.Fatal(err)
	}
	for name := range people {
		if w := s.do("PATCH", "/api/me/session-prefs", `{"timezone":"UTC","bedtime":{"on":true,"start":"2`+itoa(len(name)-3)+`:00","end":"06:00"}}`, as[name]); w.Code != http.StatusOK {
			t.Fatalf("bedtime of %s: %d %s", name, w.Code, w.Body.String())
		}
	}

	var secrets []string
	for _, uid := range people {
		for _, x := range s.users.Sessions(uid) {
			secrets = append(secrets, x.Hash)
		}
	}
	type mine struct {
		Passkeys []struct{ ID, Name string }
		Sessions []struct {
			ID, Agent string
			Current   bool
		}
	}
	read := func(name string) (m mine) {
		t.Helper()
		w := s.do("GET", "/api/me", "", as[name])
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s reads their account: %d %v", name, w.Code, err)
		}
		return m
	}

	for viewer := range as {
		for _, path := range []string{"/api/me", "/api/me/audit", "/api/me/audit?recent=1", "/api/state"} {
			w := s.do("GET", path, "", as[viewer])
			if viewer == "nobody" {
				if w.Code != http.StatusUnauthorized {
					t.Errorf("not signed in, GET %s: %d", path, w.Code)
				}
				continue
			}
			text := w.Body.String()
			for _, x := range append(slices.Clone(secrets), "sesame", "publicKey") {
				if strings.Contains(text, x) {
					t.Errorf("%s reads %q in %s", viewer, x, path)
				}
			}
			for other := range people {
				if other != viewer && strings.Contains(text, "own-"+other) {
					t.Errorf("%s reads what is %s’s in %s", viewer, other, path)
				}
			}
		}
		if viewer != "nobody" {
			if m := read(viewer); len(m.Passkeys) != 2 || len(m.Sessions) != 2 {
				t.Errorf("%s has %d passkeys and %d devices, not 2 and 2", viewer, len(m.Passkeys), len(m.Sessions))
			}
		}
		// Everyone's activity is the admins'.
		want := map[string]int{"alice": http.StatusOK, "nobody": http.StatusUnauthorized}[viewer]
		if want == 0 {
			want = http.StatusForbidden
		}
		if w := s.do("GET", "/api/admin/audit", "", as[viewer]); w.Code != want {
			t.Errorf("%s reads everyone’s activity: %d, not %d", viewer, w.Code, want)
		}
	}

	// By their ids, another's are as good as not there.
	bobs := read("bob")
	for viewer := range as {
		if viewer == "bob" {
			continue
		}
		want := http.StatusNotFound
		if viewer == "nobody" {
			want = http.StatusUnauthorized
		}
		for _, x := range []struct{ method, path, body string }{
			{"PATCH", "/api/me/passkeys/" + bobs.Passkeys[1].ID, `{"name":"x"}`},
			{"DELETE", "/api/me/passkeys/" + bobs.Passkeys[1].ID, ""},
			{"DELETE", "/api/me/sessions/" + bobs.Sessions[0].ID, ""},
			{"DELETE", "/api/me/sessions/" + bobs.Sessions[1].ID, ""},
		} {
			if w := s.do(x.method, x.path, x.body, as[viewer]); w.Code != want {
				t.Errorf("%s on bob’s, %s %s: %d %s, not %d", viewer, x.method, x.path, w.Code, w.Body.String(), want)
			}
		}
	}
	// Signing out the others is about one's own.
	if w := s.do("POST", "/api/me/signout-others", "", as["alice"]); w.Code != http.StatusOK {
		t.Fatalf("alice signs out the others: %d %s", w.Code, w.Body.String())
	}
	if m := read("alice"); len(m.Sessions) != 1 || !m.Sessions[0].Current {
		t.Errorf("alice signed out the others, and is signed in on %+v", m.Sessions)
	}
	if after := read("bob"); len(after.Passkeys) != 2 || after.Passkeys[1].Name != "own-bob-key" || len(after.Sessions) != 2 {
		t.Errorf("bob’s account changed: %+v", after)
	}
}
