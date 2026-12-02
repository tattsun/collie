package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/github"
)

// fakeGH creates the app (carrying the description of the manifest it
// was given) and signs anyone in as "alice".
type fakeGH struct {
	*httptest.Server
	mu          sync.Mutex
	description string
	revoked     []string
}

func (f *fakeGH) wasRevoked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.revoked)
}

func fakeGitHubServer(t *testing.T) *fakeGH {
	f := &fakeGH{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app-manifests/mcode/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "slug": "collie-box", "name": "Collie (box)", "html_url": "https://github.com/apps/collie-box",
				"description": f.description, "client_id": "Iv1.client", "client_secret": "secret", "pem": "KEY", "owner": map[string]string{"login": "admin", "type": "User"}})
		case "/login/oauth/access_token":
			_, _ = w.Write([]byte(`{"access_token":"ghu_0123456789abcdefghij0123456789","expires_in":28800,"refresh_token":"ghr_0123456789abcdefghij0123456789"}`))
		case "/user":
			_, _ = w.Write([]byte(`{"login":"alice","id":42}`))
		case "/applications/Iv1.client/token":
			var b struct {
				AccessToken string `json:"access_token"`
			}
			_ = json.NewDecoder(r.Body).Decode(&b)
			f.revoked = append(f.revoked, b.AccessToken)
			w.WriteHeader(204)
		default:
			http.Error(w, "{}", 404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestGitHubConnection(t *testing.T) {
	gh := fakeGitHubServer(t)
	data := t.TempDir()
	var pmu sync.Mutex
	var published []string
	lastPublished := func(uid string) (string, bool) {
		pmu.Lock()
		defer pmu.Unlock()
		for i := len(published) - 1; i >= 0; i-- {
			if u, tok, _ := strings.Cut(published[i], ":"); u == uid {
				return tok, true
			}
		}
		return "", false
	}
	var s *testServer
	svc := github.New(github.Config{DataDir: data, UserDir: func(uid string) string { return filepath.Join(data, "users", uid) },
		Publish: func(uid, login, token string) error {
			pmu.Lock()
			defer pmu.Unlock()
			published = append(published, uid+":"+token)
			return nil
		},
		Active: func(uid string) bool { u, ok := s.users.User(uid); return ok && !u.Disabled },
		Web:    gh.URL, API: gh.URL, Client: gh.Client()})
	s = newTestServer(t, Options{GitHub: svc})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c0")}, ""); err != nil {
		t.Fatal(err)
	}
	adminSess, _ := s.users.NewSession(s.owner, "Mac", "")
	member, _ := s.users.CreateUser("member", "", false)
	_ = s.users.AddPasskey(member.ID, webauthn.Credential{ID: []byte("c1")}, "")
	memberSess, _ := s.users.NewSession(member.ID, "iPhone", "")
	other, _ := s.users.CreateUser("other", "", false)
	_ = s.users.AddPasskey(other.ID, webauthn.Credential{ID: []byte("c2")}, "")
	otherSess, _ := s.users.NewSession(other.ID, "iPhone", "")
	origin := header("Origin", "https://collie.example.com")
	app := func(r *http.Request) { origin(r); overHTTPS(r) }
	admin, me, them := cookie(sessionCookie, adminSess), cookie(sessionCookie, memberSess), cookie(sessionCookie, otherSess)

	// The page may post the manifest to GitHub (here, the stand-in).
	if csp := s.do("GET", "/", "").Header().Get("Content-Security-Policy"); !strings.HasSuffix(csp, "form-action 'self' "+gh.URL) {
		t.Errorf("CSP: %s", csp)
	}
	real := newTestServer(t, Options{GitHub: github.New(github.Config{DataDir: t.TempDir(), UserDir: func(string) string { return t.TempDir() }})})
	if csp := real.do("GET", "/", "").Header().Get("Content-Security-Policy"); !strings.HasSuffix(csp, "form-action 'self' https://github.com") {
		t.Errorf("CSP with GitHub: %s", csp)
	}
	if csp := newTestServer(t, Options{}).do("GET", "/", "").Header().Get("Content-Security-Policy"); !strings.HasSuffix(csp, "form-action 'self'") {
		t.Errorf("CSP without GitHub: %s", csp)
	}

	// Not set up yet.
	if w := s.do("POST", "/api/me/github/connect", "", me, app); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Admin") {
		t.Errorf("connect without an app: %d %s", w.Code, w.Body.String())
	}
	// Admins only, with a recent passkey check.
	if w := s.do("POST", "/api/admin/github/manifest", `{}`, me, app); w.Code != http.StatusForbidden {
		t.Errorf("member creating the app: %d", w.Code)
	}
	s.stalePasskeyCheck(t)
	if w := s.do("POST", "/api/admin/github/manifest", `{}`, admin, app); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "reauth") {
		t.Errorf("without a recent passkey check: %d %s", w.Code, w.Body.String())
	}
	_, sess, _ := s.users.SessionUser(adminSess, "")
	if err := s.users.MarkVerified(sess.Hash); err != nil {
		t.Fatal(err)
	}
	w := s.do("POST", "/api/admin/github/manifest", `{}`, admin, app)
	var mf struct{ Action, Manifest string }
	if err := json.Unmarshal(w.Body.Bytes(), &mf); err != nil || w.Code != 200 {
		t.Fatalf("manifest: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(mf.Manifest, `"redirect_url":"https://collie.example.com/github/app"`) {
		t.Errorf("manifest for another address: %s", mf.Manifest)
	}
	var m struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal([]byte(mf.Manifest), &m)
	gh.mu.Lock()
	gh.description = m.Description
	gh.mu.Unlock()
	au, _ := url.Parse(mf.Action)
	state := au.Query().Get("state")
	// Another sign-in of the same admin is told to paste the code where it
	// started (409), which keeps the state.
	adminPhone, _ := s.users.NewSession(s.owner, "iPhone", "")
	if w := s.do("POST", "/api/admin/github/app", `{"code":"mcode","state":"`+state+`"}`, cookie(sessionCookie, adminPhone), app); w.Code != http.StatusConflict {
		t.Fatalf("create app from another sign-in: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/admin/github/app", `{"code":"mcode","state":"`+state+`"}`, admin, app); w.Code != 200 {
		t.Fatalf("create app: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "/api/admin/github", "", admin, app)
	if !strings.Contains(w.Body.String(), `"installUrl":"https://github.com/apps/collie-box/installations/new"`) || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("admin view: %s", w.Body.String())
	}
	if w := s.do("GET", "/api/admin/github", "", me, app); w.Code != http.StatusForbidden {
		t.Errorf("member reads the admin view: %d", w.Code)
	}

	// A member connects; nobody else can finish their sign-in.
	w = s.do("POST", "/api/me/github/connect", "", me, app)
	var c struct{ URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, err := url.Parse(c.URL)
	if err != nil || !strings.HasPrefix(c.URL, gh.URL+"/login/oauth/authorize?") {
		t.Fatalf("connect: %d %s", w.Code, w.Body.String())
	}
	finish := `{"code":"ucode","state":"` + cu.Query().Get("state") + `"}`
	if w := s.do("POST", "/api/me/github/finish", finish, them, app); w.Code == 200 {
		t.Fatalf("another user finished the sign-in: %s", w.Body.String())
	}
	// ...which ended it.
	if w := s.do("POST", "/api/me/github/finish", finish, me, app); w.Code == 200 {
		t.Fatalf("a sign-in someone else presented still works: %s", w.Body.String())
	}
	w = s.do("POST", "/api/me/github/connect", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, _ = url.Parse(c.URL)
	finish = `{"code":"ucode","state":"` + cu.Query().Get("state") + `"}`
	if w := s.do("POST", "/api/me/github/finish", finish, me, app); w.Code != 200 || !strings.Contains(w.Body.String(), `"login":"alice"`) {
		t.Fatalf("finish: %d %s", w.Code, w.Body.String())
	}
	if tok, _ := lastPublished(member.ID); tok != "ghu_0123456789abcdefghij0123456789" {
		t.Errorf("published: %q", published)
	}
	w = s.do("GET", "/api/me/github", "", me, app)
	if !strings.Contains(w.Body.String(), `"login":"alice"`) || strings.Contains(w.Body.String(), "ghu_") || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("status: %s", w.Body.String())
	}
	if w := s.do("GET", "/api/me/github", "", them, app); strings.Contains(w.Body.String(), "alice") {
		t.Errorf("another user sees the connection: %s", w.Body.String())
	}
	if b, err := os.ReadFile(filepath.Join(data, "users", member.ID, "github.json")); err != nil || !strings.Contains(string(b), "ghr_") {
		t.Errorf("refresh token not kept: %v", err)
	} else if fi, _ := os.Stat(filepath.Join(data, "users", member.ID, "github.json")); fi.Mode().Perm() != 0o600 {
		t.Errorf("github.json mode %v", fi.Mode())
	}
	if fi, err := os.Stat(filepath.Join(data, "github", "app.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("app.json: %v %v", fi, err)
	}

	// Disabling the member ends their connection: the token leaves their
	// containers and is revoked at GitHub.
	if _, err := s.users.UpdateUser(member.ID, nil, nil, ptr(true)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the disabled member's token taken away", func() bool {
		tok, _ := lastPublished(member.ID)
		return tok == "" && gh.wasRevoked() == 1
	})
	if _, err := s.users.UpdateUser(member.ID, nil, nil, ptr(false)); err != nil {
		t.Fatal(err)
	}
	memberSess, _ = s.users.NewSession(member.ID, "iPhone", "") // disabling signed them out
	me = cookie(sessionCookie, memberSess)
	if w := s.do("GET", "/api/me/github", "", me, app); strings.Contains(w.Body.String(), "conn") {
		t.Errorf("re-enabled, still connected: %s", w.Body.String())
	}

	// Deleting a user does too, before their folder goes.
	w = s.do("POST", "/api/me/github/connect", "", them, app)
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, _ = url.Parse(c.URL)
	if w := s.do("POST", "/api/me/github/finish", `{"code":"ucode","state":"`+cu.Query().Get("state")+`"}`, them, app); w.Code != 200 {
		t.Fatalf("other connects: %d %s", w.Code, w.Body.String())
	}
	_ = s.users.MarkVerified(sess.Hash)
	if w := s.do("DELETE", "/api/admin/users/"+other.ID, "", admin, app); w.Code != 200 {
		t.Fatalf("delete user: %d %s", w.Code, w.Body.String())
	}
	if tok, _ := lastPublished(other.ID); tok != "" {
		t.Error("the deleted user's token was kept")
	}
	waitFor(t, "the deleted user's token revoked", func() bool { return gh.wasRevoked() == 2 })

	// Removing the app asks for the passkey too, and ends every connection.
	s.stalePasskeyCheck(t)
	if w := s.do("DELETE", "/api/admin/github/app", "", admin, app); w.Code != http.StatusForbidden {
		t.Errorf("remove without a recent passkey check: %d", w.Code)
	}
	_ = s.users.MarkVerified(sess.Hash)
	if w := s.do("DELETE", "/api/admin/github/app", "", admin, app); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/me/github", "", me, app); strings.TrimSpace(w.Body.String()) != "{}" {
		t.Errorf("after removing the app: %s", w.Body.String())
	}
}

func ptr[T any](v T) *T { return &v }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
