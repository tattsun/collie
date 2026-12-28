package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/github"
	"github.com/tattsun/collie/internal/model"
)

// fakeGH creates the app (carrying the description of the manifest it
// was given) and signs in "alice" (code "ucode") or "alice-corp" (code
// "corpcode").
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

// revokedAll reports whether each of tokens was revoked, as often as it
// is listed.
func (f *fakeGH) revokedAll(tokens ...string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	left := append([]string(nil), f.revoked...)
	for _, tok := range tokens {
		i := slices.Index(left, tok)
		if i < 0 {
			return false
		}
		left = slices.Delete(left, i, i+1)
	}
	return true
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
			_ = r.ParseForm()
			if r.Form.Get("code") == "corpcode" {
				_, _ = w.Write([]byte(`{"access_token":"` + corpToken + `","expires_in":28800,"refresh_token":"ghr_corp456789abcdefghij0123456789"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"` + aliceToken + `","expires_in":28800,"refresh_token":"ghr_0123456789abcdefghij0123456789"}`))
		case "/user":
			if r.Header.Get("Authorization") == "Bearer "+corpToken {
				_, _ = w.Write([]byte(`{"login":"alice-corp","id":4242}`))
				return
			}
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

const (
	aliceToken = "ghu_0123456789abcdefghij0123456789"
	corpToken  = "ghu_corp456789abcdefghij0123456789"
)

func TestGitHubConnection(t *testing.T) {
	gh := fakeGitHubServer(t)
	data := t.TempDir()
	var s *testServer
	var svc *github.Service
	// What the sandbox would hand a project of the user's (it asks when
	// told of a change).
	var pmu sync.Mutex
	published := map[string]string{}
	lastPublished := func(uid string) (string, bool) {
		pmu.Lock()
		defer pmu.Unlock()
		tok, ok := published[uid]
		return tok, ok
	}
	svc = github.New(github.Config{DataDir: data, UserDir: func(uid string) string { return filepath.Join(data, "users", uid) },
		Changed: func(uid string) {
			_, tok := svc.ForProject(uid, "any")
			pmu.Lock()
			defer pmu.Unlock()
			published[uid] = tok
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
	admin, me, them := cookie(hostSessionCookie, adminSess), cookie(hostSessionCookie, memberSess), cookie(hostSessionCookie, otherSess)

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
	if w := s.do("POST", "/api/me/github/connect", "", me, app); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Settings → GitHub → GitHub App") {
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
	if w := s.do("POST", "/api/admin/github/app", `{"code":"mcode","state":"`+state+`"}`, cookie(hostSessionCookie, adminPhone), app); w.Code != http.StatusConflict {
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
	if tok, _ := lastPublished(member.ID); tok != aliceToken {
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

	// A second account: GitHub is asked for its account picker, and the
	// answer says which account was connected.
	w = s.do("POST", "/api/me/github/connect", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, _ = url.Parse(c.URL)
	if cu.Query().Get("prompt") != "select_account" {
		t.Errorf("connecting another account: %s", c.URL)
	}
	finish = `{"code":"corpcode","state":"` + cu.Query().Get("state") + `"}`
	w = s.do("POST", "/api/me/github/finish", finish, me, app)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"login":"alice-corp"`) || !strings.Contains(w.Body.String(), `"updated":false`) || strings.Contains(w.Body.String(), "ghu_") {
		t.Fatalf("finish the second: %d %s", w.Code, w.Body.String())
	}
	var mine struct {
		Conns []struct {
			ID, Label, Login string
		}
		Default  string
		Projects map[string]string
		Conn     struct{ Login string }
	}
	readMine := func() {
		t.Helper()
		mine.Projects = nil
		w := s.do("GET", "/api/me/github", "", me, app)
		if err := json.Unmarshal(w.Body.Bytes(), &mine); err != nil || strings.Contains(w.Body.String(), "ghu_") || strings.Contains(w.Body.String(), "ghr_") {
			t.Fatalf("my GitHub: %s", w.Body.String())
		}
	}
	readMine()
	if len(mine.Conns) != 2 || mine.Default != "42" || mine.Conns[1].ID != "4242" || mine.Conns[1].Label != "alice-corp" || mine.Conn.Login != "alice" {
		t.Fatalf("two connections: %+v", mine)
	}
	// Connecting the same account again renews it.
	w = s.do("POST", "/api/me/github/connect", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, _ = url.Parse(c.URL)
	w = s.do("POST", "/api/me/github/finish", `{"code":"corpcode","state":"`+cu.Query().Get("state")+`"}`, me, app)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"updated":true`) {
		t.Fatalf("connect again: %d %s", w.Code, w.Body.String())
	}
	if readMine(); len(mine.Conns) != 2 {
		t.Fatalf("connecting again added one: %+v", mine)
	}
	if w := s.do("PATCH", "/api/me/github/conns/4242", `{"label":"会社"}`, me, app); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PATCH", "/api/me/github/conns/9", `{"label":"x"}`, me, app); w.Code != http.StatusNotFound {
		t.Errorf("rename no connection: %d", w.Code)
	}

	// The member chooses per project: their own, and a group's they are in;
	// not one they can't see.
	g, err := s.users.CreateGroup("team", s.owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.users.SetMember(g.ID, member.ID, "member"); err != nil {
		t.Fatal(err)
	}
	st := s.m.Store()
	st.PutProject(model.Project{ID: "pm", Name: "mine", Path: t.TempDir(), OwnerUser: member.ID, Runtime: "container"})
	st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: g.ID, Runtime: "container"})
	st.PutProject(model.Project{ID: "po", Name: "theirs", Path: t.TempDir(), OwnerUser: other.ID, Runtime: "container"})
	if w := s.do("PUT", "/api/me/github/projects/pt", `{"id":"4242"}`, me, app); w.Code != 200 {
		t.Fatalf("choose for the group's project: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PUT", "/api/me/github/projects/pm", `{"id":"none"}`, me, app); w.Code != 200 {
		t.Fatalf("choose none: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PUT", "/api/me/github/projects/po", `{"id":"4242"}`, me, app); w.Code != http.StatusNotFound {
		t.Errorf("chose for someone else's project: %d", w.Code)
	}
	if w := s.do("PUT", "/api/me/github/projects/pt", `{"id":"9"}`, me, app); w.Code != http.StatusNotFound {
		t.Errorf("chose no connection: %d", w.Code)
	}
	if readMine(); mine.Projects["pt"] != "4242" || mine.Projects["pm"] != "none" || len(mine.Projects) != 2 {
		t.Errorf("choices: %+v", mine.Projects)
	}
	tokenIn := func(uid, pid string) string { _, tok := svc.ForProject(uid, pid); return tok }
	if tokenIn(member.ID, "pt") != corpToken || tokenIn(member.ID, "pm") != "" || tokenIn(member.ID, "other") != aliceToken {
		t.Errorf("tokens: pt %q, pm %q, the rest %q", tokenIn(member.ID, "pt"), tokenIn(member.ID, "pm"), tokenIn(member.ID, "other"))
	}
	// Each member chooses for themselves: the admin's choice there is theirs.
	if tokenIn(s.owner, "pt") != "" {
		t.Error("the member's choice reached another member")
	}
	if w := s.do("PUT", "/api/me/github/default", `{"id":"none"}`, me, app); w.Code != 200 {
		t.Fatalf("default none: %d %s", w.Code, w.Body.String())
	}
	if readMine(); mine.Default != "" || tokenIn(member.ID, "other") != "" || mine.Conn.Login != "alice" {
		t.Errorf("default none: %+v", mine)
	}
	if w := s.do("PUT", "/api/me/github/default", `{"id":"4242"}`, me, app); w.Code != 200 || tokenIn(member.ID, "other") != corpToken {
		t.Errorf("default corp: %d %s", w.Code, w.Body.String())
	}
	// Disconnecting one revokes it; its projects get none.
	if w := s.do("DELETE", "/api/me/github/conns/4242", "", me, app); w.Code != 200 || !strings.Contains(w.Body.String(), `"revoked":true`) {
		t.Fatalf("disconnect one: %d %s", w.Code, w.Body.String())
	}
	if tokenIn(member.ID, "pt") != "" || tokenIn(member.ID, "other") != "" || gh.wasRevoked() != 2 {
		t.Errorf("after disconnecting: pt %q, the rest %q, revoked %d", tokenIn(member.ID, "pt"), tokenIn(member.ID, "other"), gh.wasRevoked())
	}
	if w := s.do("DELETE", "/api/me/github/conns/4242", "", me, app); w.Code != http.StatusNotFound {
		t.Errorf("disconnect it again: %d", w.Code)
	}
	if w := s.do("PUT", "/api/me/github/default", `{"id":"42"}`, me, app); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	gh.mu.Lock()
	gh.revoked = nil // the replaced and the disconnected one
	gh.mu.Unlock()

	// Disabling the member ends all of their connections: the tokens leave
	// their containers and are revoked at GitHub. Here with `collie
	// disable`, which changes the users file from another process; the
	// server notices it (CheckFile, every few seconds).
	w = s.do("POST", "/api/me/github/connect", "", me, app)
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	cu, _ = url.Parse(c.URL)
	if w := s.do("POST", "/api/me/github/finish", `{"code":"corpcode","state":"`+cu.Query().Get("state")+`"}`, me, app); w.Code != 200 {
		t.Fatalf("connect the second again: %d %s", w.Code, w.Body.String())
	}
	if readMine(); len(mine.Conns) != 2 || tokenIn(member.ID, "pt") != "" || tokenIn(member.ID, "other") != aliceToken {
		t.Fatalf("before disabling: %+v", mine)
	}
	cli, err := auth.Open(s.data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.UpdateUser(member.ID, nil, nil, ptr(true)); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second) // (file systems with coarse mtimes)
	_ = os.Chtimes(filepath.Join(s.data, "auth.json"), later, later)
	if !s.users.CheckFile() {
		t.Fatal("the server didn't notice the command line's change")
	}
	waitFor(t, "the disabled member's tokens taken away", func() bool {
		tok, _ := lastPublished(member.ID)
		return tok == "" && gh.revokedAll(aliceToken, corpToken)
	})
	if b, err := os.ReadFile(filepath.Join(data, "users", member.ID, "github.json")); err == nil {
		t.Errorf("the disabled member's connections were kept: %s", b)
	}
	if _, err := s.users.UpdateUser(member.ID, nil, nil, ptr(false)); err != nil {
		t.Fatal(err)
	}
	memberSess, _ = s.users.NewSession(member.ID, "iPhone", "") // disabling signed them out
	me = cookie(hostSessionCookie, memberSess)
	if w := s.do("GET", "/api/me/github", "", me, app); strings.Contains(w.Body.String(), `"conn"`) || strings.Contains(w.Body.String(), "alice") {
		t.Errorf("re-enabled, still connected: %s", w.Body.String())
	}

	// Deleting a user does too, for every connection, before their folder
	// goes.
	for _, code := range []string{"ucode", "corpcode"} {
		w = s.do("POST", "/api/me/github/connect", "", them, app)
		_ = json.Unmarshal(w.Body.Bytes(), &c)
		cu, _ = url.Parse(c.URL)
		if w := s.do("POST", "/api/me/github/finish", `{"code":"`+code+`","state":"`+cu.Query().Get("state")+`"}`, them, app); w.Code != 200 {
			t.Fatalf("other connects: %d %s", w.Code, w.Body.String())
		}
	}
	gh.mu.Lock()
	gh.revoked = nil
	gh.mu.Unlock()
	_ = s.users.MarkVerified(sess.Hash)
	if w := s.do("DELETE", "/api/admin/users/"+other.ID, "", admin, app); w.Code != 200 {
		t.Fatalf("delete user: %d %s", w.Code, w.Body.String())
	}
	if tok, _ := lastPublished(other.ID); tok != "" {
		t.Error("the deleted user's token was kept")
	}
	waitFor(t, "the deleted user's tokens revoked", func() bool { return gh.revokedAll(aliceToken, corpToken) })

	// Removing the app asks for the passkey too, and ends every connection.
	s.stalePasskeyCheck(t)
	if w := s.do("DELETE", "/api/admin/github/app", "", admin, app); w.Code != http.StatusForbidden {
		t.Errorf("remove without a recent passkey check: %d", w.Code)
	}
	_ = s.users.MarkVerified(sess.Hash)
	if w := s.do("DELETE", "/api/admin/github/app", "", admin, app); w.Code != 200 {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/me/github", "", me, app); strings.Contains(w.Body.String(), `"app"`) || strings.Contains(w.Body.String(), `"conn"`) || !strings.Contains(w.Body.String(), `"conns":[]`) {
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
