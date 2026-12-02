package github

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
)

// fakeGitHub plays the parts of github.com and api.github.com that Collie
// uses.
type fakeGitHub struct {
	t  *testing.T
	mu sync.Mutex

	codes      map[string]string // code → the PKCE challenge it was issued for
	refresh    map[string]bool   // refresh tokens GitHub still accepts
	refreshErr bool              // answer refreshes with 502
	issued     int
	revoked    []string
	conversion map[string]any
}

func newFake(t *testing.T) (*fakeGitHub, *httptest.Server) {
	f := &fakeGitHub{t: t, codes: map[string]string{}, refresh: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	js := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/app-manifests/"):
		if r.URL.Path != "/app-manifests/mcode/conversions" {
			http.Error(w, `{"message":"Not Found"}`, 404)
			return
		}
		js(f.conversion)
	case r.Method == "POST" && r.URL.Path == "/login/oauth/access_token":
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "Iv1.client" || r.Form.Get("client_secret") != "secret" {
			js(map[string]string{"error": "incorrect_client_credentials"})
			return
		}
		switch {
		case r.Form.Get("grant_type") == "refresh_token":
			if f.refreshErr {
				http.Error(w, "bad gateway", 502)
				return
			}
			rt := r.Form.Get("refresh_token")
			if !f.refresh[rt] {
				js(map[string]string{"error": "bad_refresh_token", "error_description": "The refresh token passed is incorrect or expired."})
				return
			}
			delete(f.refresh, rt) // one use
		default:
			code := r.Form.Get("code")
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if ch, ok := f.codes[code]; !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
				js(map[string]string{"error": "bad_verification_code"})
				return
			}
			delete(f.codes, code)
		}
		f.issued++
		rt := fmt.Sprintf("ghr_refresh%020d", f.issued)
		f.refresh[rt] = true
		js(map[string]any{"access_token": fmt.Sprintf("ghu_access%020d", f.issued), "expires_in": 28800,
			"refresh_token": rt, "refresh_token_expires_in": 15897600, "token_type": "bearer"})
	case r.Method == "GET" && r.URL.Path == "/user":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghu_") {
			http.Error(w, `{"message":"Bad credentials"}`, 401)
			return
		}
		js(map[string]any{"login": "alice", "id": 42, "name": "Alice"})
	case r.Method == "GET" && r.URL.Path == "/user/installations":
		js(map[string]any{"installations": []any{
			map[string]any{"id": 1, "account": map[string]any{"login": "alice", "type": "User"}, "repository_selection": "selected", "html_url": "https://github.com/settings/installations/1"},
			map[string]any{"id": 2, "account": map[string]any{"login": "acme", "type": "Organization"}, "repository_selection": "all"},
		}})
	case r.Method == "GET" && r.URL.Path == "/user/installations/1/repositories":
		js(map[string]any{"total_count": 3, "repositories": []any{map[string]any{"full_name": "alice/b"}, map[string]any{"full_name": "alice/a"}}})
	case r.Method == "DELETE" && r.URL.Path == "/applications/Iv1.client/token":
		user, pass, _ := r.BasicAuth()
		var body struct {
			AccessToken string `json:"access_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if user != "Iv1.client" || pass != "secret" {
			http.Error(w, "", 401)
			return
		}
		f.revoked = append(f.revoked, body.AccessToken)
		w.WriteHeader(204)
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL)
		http.Error(w, "", 404)
	}
}

// authorize plays the user approving on GitHub: a code for the sign-in
// that authorizeURL started (its PKCE challenge).
func (f *fakeGitHub) authorize(authorizeURL, code string) (state string) {
	u, _ := url.Parse(authorizeURL)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[code] = u.Query().Get("code_challenge")
	return u.Query().Get("state")
}

// echo makes the app GitHub creates carry the manifest's description.
func (f *fakeGitHub) echo(t *testing.T, manifest string) {
	var m struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conversion["description"] = m.Description
}

type published struct {
	mu   sync.Mutex
	last map[string]string // uid → token ("" = taken away)
}

func (p *published) get(uid string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last[uid]
}

func newService(t *testing.T, srv *httptest.Server, now *time.Time) (*Service, *published) {
	dir := t.TempDir()
	pub := &published{last: map[string]string{}}
	s := New(Config{
		DataDir: dir,
		UserDir: func(uid string) string { return filepath.Join(dir, "users", uid) },
		Publish: func(uid, login, token string) error {
			pub.mu.Lock()
			defer pub.mu.Unlock()
			pub.last[uid] = token
			return nil
		},
		Web: srv.URL, API: srv.URL, Client: srv.Client(),
		Now: func() time.Time { return *now },
	})
	return s, pub
}

func setUpApp(t *testing.T, s *Service, f *fakeGitHub) App {
	t.Helper()
	f.conversion = map[string]any{"id": 7, "slug": "collie-box", "name": "Collie (box)", "html_url": "https://github.com/apps/collie-box",
		"client_id": "Iv1.client", "client_secret": "secret", "pem": "-----BEGIN RSA PRIVATE KEY-----", "webhook_secret": "whsec",
		"owner": map[string]any{"login": "admin", "type": "User"}}
	action, manifest, err := s.Manifest("root", "s-root", "https://box.example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	f.echo(t, manifest)
	u, _ := url.Parse(action)
	a, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", u.Query().Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// connect signs alice in through the browser's round trip.
func connect(t *testing.T, s *Service, f *fakeGitHub, uid string) Conn {
	t.Helper()
	au, err := s.AuthorizeURL(uid, "s-"+uid)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(au)
	q := u.Query()
	// No redirect_uri: GitHub uses the app's callback URL, which the admin
	// can change there.
	if q.Get("code_challenge_method") != "S256" || q.Has("redirect_uri") || q.Get("client_id") != "Iv1.client" {
		t.Fatalf("authorize URL: %s", au)
	}
	f.authorize(au, "ucode")
	c, err := s.Finish(context.Background(), uid, "s-"+uid, "ucode", q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestManifest(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	_, srv := newFake(t)
	s, _ := newService(t, srv, &now)

	action, manifest, err := s.Manifest("root", "s-root", "https://collie.example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(action, srv.URL+"/settings/apps/new?state=") {
		t.Errorf("action: %s", action)
	}
	var m struct {
		Name         string            `json:"name"`
		Public       bool              `json:"public"`
		RedirectURL  string            `json:"redirect_url"`
		CallbackURLs []string          `json:"callback_urls"`
		SetupURL     string            `json:"setup_url"`
		Perms        map[string]string `json:"default_permissions"`
		Hook         struct {
			Active bool `json:"active"`
		} `json:"hook_attributes"`
	}
	if err := json.Unmarshal([]byte(manifest), &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "Collie (collie)" || !m.Public || m.Hook.Active ||
		m.RedirectURL != "https://collie.example.com/github/app" ||
		len(m.CallbackURLs) != 1 || m.CallbackURLs[0] != "https://collie.example.com/github/callback" ||
		m.SetupURL != "https://collie.example.com/github/installed" {
		t.Errorf("manifest: %s", manifest)
	}
	// Nothing that would let an agent run or change workflows.
	for _, p := range []string{"workflows", "secrets", "administration", "actions"} {
		if lvl, ok := m.Perms[p]; ok && (p != "actions" || lvl != "read") {
			t.Errorf("permission %s: %s", p, lvl)
		}
	}

	action, _, err = s.Manifest("root", "s-root", "https://collie.example.com", "@acme")
	if err != nil || !strings.HasPrefix(action, srv.URL+"/organizations/acme/settings/apps/new?state=") {
		t.Errorf("org: %s %v", action, err)
	}
	for _, bad := range [][2]string{{"https://collie.example.com", "a/b"}, {"https://collie.example.com/x", ""}, {"javascript:alert(1)", ""}, {"", ""}} {
		if _, _, err := s.Manifest("root", "s-root", bad[0], bad[1]); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for host, want := range map[string]string{"localhost": "Collie", "192.168.1.5": "Collie", "a-very-long-server-name-for-collie.example.com": "Collie (a-very-long-server-name-f)"} {
		if got := appName(host); got != want || len(got) > 34 {
			t.Errorf("appName(%s) = %q", host, got)
		}
	}
}

func TestCreateApp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, _ := newService(t, srv, &now)
	f.conversion = map[string]any{"id": 7, "slug": "collie-box", "name": "Collie (box)", "html_url": "https://github.com/apps/collie-box",
		"client_id": "Iv1.client", "client_secret": "secret", "pem": "PRIVATE KEY", "webhook_secret": "whsec",
		"owner": map[string]any{"login": "acme", "type": "Organization"}}
	action, manifest, err := s.Manifest("root", "s-root", "https://box.example.com", "acme")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(action)
	state := u.Query().Get("state")

	// Only in the sign-in that started it, with the state it got. Someone
	// else presenting it ends it; another sign-in of the same admin is told
	// to paste the code where it started.
	if _, err := s.CreateApp(context.Background(), "root", "s-root-phone", "mcode", state); !errors.Is(err, ErrOtherSignIn) {
		t.Errorf("another sign-in of the admin: %v", err)
	}
	if _, err := s.CreateApp(context.Background(), "mallory", "s-mallory", "mcode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("another user: %v", err)
	}
	if _, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("after another user presented it: %v", err)
	}
	if _, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", "guess"); !errors.Is(err, ErrBadState) {
		t.Errorf("unknown state: %v", err)
	}

	// A code for an app made from someone else's form (pasted where this
	// one waits) is refused: the app doesn't carry this form's nonce.
	action, manifest, err = s.Manifest("root", "s-root", "https://box.example.com", "acme")
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(action)
	state = u.Query().Get("state")
	f.conversion["description"] = "Lets the agents of https://box.example.com work with the repositories their users choose. (Collie setup 0123456789abcdef)"
	if _, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", state); !errors.Is(err, ErrNotOurApp) {
		t.Errorf("someone else's app: %v", err)
	}
	if _, ok := s.App(); ok {
		t.Fatal("someone else's app was kept")
	}
	f.echo(t, manifest)
	a, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", state)
	if err != nil {
		t.Fatal(err)
	}
	if a.ClientID != "Iv1.client" || a.OwnerType != "Organization" {
		t.Errorf("app: %+v", a)
	}
	if a.SettingsURL(srv.URL) != srv.URL+"/organizations/acme/settings/apps/collie-box" || a.InstallURL() != "https://github.com/apps/collie-box/installations/new" {
		t.Errorf("urls: %s %s", a.SettingsURL(srv.URL), a.InstallURL())
	}
	// The state is spent.
	if _, err := s.CreateApp(context.Background(), "root", "s-root", "mcode", state); err == nil {
		t.Error("state used twice")
	}
	// The private key and webhook secret aren't kept.
	b, _ := os.ReadFile(s.appPath())
	if strings.Contains(string(b), "PRIVATE KEY") || strings.Contains(string(b), "whsec") {
		t.Errorf("app.json keeps secrets it doesn't need: %s", b)
	}
	if fi, _ := os.Stat(s.appPath()); fi.Mode().Perm() != 0o600 {
		t.Errorf("app.json mode %v", fi.Mode())
	}
	if _, _, err := s.Manifest("root", "s-root", "https://box.example.com", ""); !errors.Is(err, ErrAppExists) {
		t.Errorf("second app: %v", err)
	}
}

func TestConnectRefreshDisconnect(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	if _, err := s.AuthorizeURL("alice", "s-alice"); !errors.Is(err, ErrNoApp) {
		t.Errorf("no app: %v", err)
	}
	setUpApp(t, s, f)

	// A code comes back for the user who started, and only with their
	// state. Someone else presenting it ends it: it may be a lure.
	au, _ := s.AuthorizeURL("alice", "s-alice")
	state := f.authorize(au, "ucode")
	if _, err := s.Finish(context.Background(), "bob", "s-bob", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("bob finished alice's sign-in: %v", err)
	}
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("a sign-in someone else presented still works: %v", err)
	}
	// Alice's other sign-in (Safari next to the Home Screen app) can't
	// finish it either, but doesn't end it: the code is pasted where it
	// started.
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode")
	if _, err := s.Finish(context.Background(), "alice", "s-alice-safari", "ucode", state); !errors.Is(err, ErrOtherSignIn) {
		t.Errorf("another sign-in of alice: %v", err)
	}
	// A code issued for someone else's sign-in doesn't work here, even
	// pasted into one's own: GitHub ties it to the other's PKCE challenge.
	bobURL, _ := s.AuthorizeURL("bob", "s-bob")
	f.authorize(bobURL, "bobs-code")
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "bobs-code", state); err == nil {
		t.Error("alice redeemed a code from bob's sign-in")
	}
	// A wrong code doesn't use the sign-in up...
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "typo", state); err == nil || errors.Is(err, ErrBadState) {
		t.Errorf("wrong code: %v", err)
	}
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); err != nil {
		t.Errorf("after a wrong code: %v", err)
	}
	// ...but a finished one can't be used again.
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("finished twice: %v", err)
	}
	// Five wrong codes end it; so does time.
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode2")
	for range maxTries {
		_, _ = s.Finish(context.Background(), "alice", "s-alice", "typo", state)
	}
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode2", state); !errors.Is(err, ErrBadState) {
		t.Errorf("after %d wrong codes: %v", maxTries, err)
	}
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode3")
	saved := now
	now = now.Add(pendingTTL + time.Second)
	if _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode3", state); !errors.Is(err, ErrBadState) {
		t.Errorf("expired: %v", err)
	}
	now = saved
	if _, err := s.Disconnect(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	f.revoked = nil

	c := connect(t, s, f, "alice")
	if c.Login != "alice" || c.GitHubID != 42 || c.Expires != now.Unix()+28800 || c.RefreshToken == "" {
		t.Fatalf("conn: %+v", c)
	}
	if pub.get("alice") != c.AccessToken {
		t.Errorf("published %q", pub.get("alice"))
	}
	if st, ok := s.Status("alice"); !ok || st.Login != "alice" {
		t.Errorf("status: %+v %v", st, ok)
	}
	if fi, _ := os.Stat(s.connPath("alice")); fi.Mode().Perm() != 0o600 {
		t.Errorf("github.json mode %v", fi.Mode())
	}
	if n := s.Connected(); n != 1 {
		t.Errorf("connected: %d", n)
	}

	// Not due yet: nothing changes.
	s.RefreshDue(context.Background())
	if tok, _ := s.Token(context.Background(), "alice"); tok != c.AccessToken {
		t.Errorf("renewed early: %s", tok)
	}
	// Within the hour: renewed, and the new token handed out.
	now = now.Add(7*time.Hour + 30*time.Minute)
	s.RefreshDue(context.Background())
	c2, _ := s.load("alice")
	if c2.AccessToken == c.AccessToken || c2.RefreshToken == c.RefreshToken || pub.get("alice") != c2.AccessToken {
		t.Fatalf("not renewed: %+v (published %q)", c2, pub.get("alice"))
	}
	// GitHub not answering: the token is kept, to try again.
	f.refreshErr = true
	now = now.Add(7*time.Hour + 30*time.Minute)
	s.RefreshDue(context.Background())
	if c3, _ := s.load("alice"); c3.AccessToken != c2.AccessToken || c3.Broken != "" {
		t.Errorf("transient error broke the connection: %+v", c3)
	}
	f.refreshErr = false

	now = now.Add(26 * time.Minute)
	repos, err := s.Repos(context.Background(), "alice") // renews first: about to expire
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || repos[0].All || strings.Join(repos[0].Repos, ",") != "alice/a,alice/b" || repos[0].More != 1 || !repos[1].All || repos[1].Account != "acme" {
		t.Errorf("repos: %+v", repos)
	}
	c4, _ := s.load("alice")
	if c4.AccessToken == c2.AccessToken {
		t.Error("Repos used a token about to expire")
	}

	revoked, err := s.Disconnect(context.Background(), "alice")
	if err != nil || !revoked || len(f.revoked) != 1 || f.revoked[0] != c4.AccessToken {
		t.Errorf("disconnect: %v %v %v", revoked, err, f.revoked)
	}
	if _, ok := s.Status("alice"); ok || pub.get("alice") != "" {
		t.Error("still connected")
	}
	if _, err := s.Disconnect(context.Background(), "alice"); !errors.Is(err, ErrNotLinked) {
		t.Errorf("second disconnect: %v", err)
	}
}

// GitHub refusing the refresh token (the user revoked Collie, say) breaks
// the connection and takes the token away from the agents.
func TestRefreshRefused(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	c := connect(t, s, f, "alice")
	f.mu.Lock()
	delete(f.refresh, c.RefreshToken)
	f.mu.Unlock()
	now = now.Add(8 * time.Hour)
	s.RefreshDue(context.Background())
	st, ok := s.Status("alice")
	if !ok || st.Broken == "" || pub.get("alice") != "" {
		t.Errorf("status %+v, published %q", st, pub.get("alice"))
	}
	if _, err := s.Token(context.Background(), "alice"); err == nil {
		t.Error("token from a broken connection")
	}
	if s.Connected() != 0 {
		t.Error("counted as connected")
	}
	// Connecting again mends it.
	connect(t, s, f, "alice")
	if st, _ := s.Status("alice"); st.Broken != "" || pub.get("alice") == "" {
		t.Errorf("after reconnecting: %+v", st)
	}
}

// Removing the app forgets everyone's connection.
func TestRemoveApp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	connect(t, s, f, "alice")
	if err := s.RemoveApp(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.App(); ok {
		t.Error("app kept")
	}
	if _, err := os.Stat(s.connPath("alice")); !os.IsNotExist(err) || pub.get("alice") != "" {
		t.Errorf("alice's connection kept: %v %q", err, pub.get("alice"))
	}
}

// A connection to an app that was replaced is ignored.
func TestConnectionOfAnotherApp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	c := connect(t, s, f, "alice")
	c.ClientID = "Iv1.old"
	if err := writeJSON(s.connPath("alice"), c); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Status("alice"); ok {
		t.Error("status of another app's connection")
	}
	s.RefreshDue(context.Background())
	if pub.get("alice") != "" {
		t.Error("another app's token handed out")
	}
}

// A disabled or deleted user's connection ends at once: the token leaves
// their containers and is revoked at GitHub, and nothing is renewed.
func TestInactiveUser(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	var mu sync.Mutex
	disabled := map[string]bool{}
	s.cfg.Active = func(uid string) bool { mu.Lock(); defer mu.Unlock(); return !disabled[uid] }
	setUpApp(t, s, f)
	c := connect(t, s, f, "alice")
	connect(t, s, f, "bob")

	mu.Lock()
	disabled["alice"] = true
	mu.Unlock()
	s.EnforceAccess()
	if _, ok := s.Status("alice"); ok || pub.get("alice") != "" {
		t.Error("a disabled user's connection was kept")
	}
	if _, err := os.Stat(s.connPath("alice")); !os.IsNotExist(err) {
		t.Errorf("the refresh token was kept: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		got := slices.Contains(f.revoked, c.AccessToken)
		f.mu.Unlock()
		if got || time.Now().After(deadline) {
			if !got {
				t.Error("not revoked at GitHub")
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := s.Status("bob"); !ok || pub.get("bob") == "" {
		t.Error("bob's connection went too")
	}

	// Revoke (what deleting a user calls) does the same.
	s.Revoke("bob")
	if _, ok := s.Status("bob"); ok || pub.get("bob") != "" {
		t.Error("bob's connection was kept")
	}
}
