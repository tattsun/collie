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

	codes      map[string]string   // code → the PKCE challenge it was issued for
	codeUser   map[string]fakeUser // code → who signed in
	refresh    map[string]bool     // refresh tokens GitHub still accepts
	owners     map[string]fakeUser // access and refresh tokens → whose
	signedIn   fakeUser            // who is signed in on github.com (authorize)
	prompts    []string            // the prompt parameter of each authorize URL
	refreshErr bool                // answer refreshes with 502
	scopes     map[string]string   // tokens of the users' own → their OAuth scopes
	repos      map[string][]string // tokens of the users' own → the repositories they reach
	issued     int
	revoked    []string
	conversion map[string]any
}

// fakeUser is a GitHub account.
type fakeUser struct {
	Login string
	ID    int64
}

var (
	alice     = fakeUser{"alice", 42}
	aliceCorp = fakeUser{"alice-corp", 4242}
)

func newFake(t *testing.T) (*fakeGitHub, *httptest.Server) {
	f := &fakeGitHub{t: t, codes: map[string]string{}, codeUser: map[string]fakeUser{}, refresh: map[string]bool{},
		owners: map[string]fakeUser{}, signedIn: alice}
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
		var who fakeUser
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
			who = f.owners[rt]
		default:
			code := r.Form.Get("code")
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if ch, ok := f.codes[code]; !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
				js(map[string]string{"error": "bad_verification_code"})
				return
			}
			delete(f.codes, code)
			who = f.codeUser[code]
		}
		f.issued++
		rt, at := fmt.Sprintf("ghr_refresh%020d", f.issued), fmt.Sprintf("ghu_access%020d", f.issued)
		f.refresh[rt] = true
		f.owners[rt], f.owners[at] = who, who
		js(map[string]any{"access_token": at, "expires_in": 28800,
			"refresh_token": rt, "refresh_token_expires_in": 15897600, "token_type": "bearer"})
	case r.Method == "GET" && r.URL.Path == "/user":
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		who, ok := f.owners[tok]
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, 401)
			return
		}
		if sc, ok := f.scopes[tok]; ok {
			w.Header().Set("X-OAuth-Scopes", sc)
		}
		js(map[string]any{"login": who.Login, "id": who.ID, "name": strings.ToUpper(who.Login[:1]) + who.Login[1:]})
	case r.Method == "GET" && r.URL.Path == "/user/installations":
		js(map[string]any{"installations": []any{
			map[string]any{"id": 1, "account": map[string]any{"login": "alice", "type": "User"}, "repository_selection": "selected", "html_url": "https://github.com/settings/installations/1"},
			map[string]any{"id": 2, "account": map[string]any{"login": "acme", "type": "Organization"}, "repository_selection": "all"},
		}})
	case r.Method == "GET" && r.URL.Path == "/user/installations/1/repositories":
		js(map[string]any{"total_count": 3, "repositories": []any{map[string]any{"full_name": "alice/b"}, map[string]any{"full_name": "alice/a"}}})
	case r.Method == "GET" && r.URL.Path == "/user/installations/2/repositories":
		js(map[string]any{"total_count": 140, "repositories": []any{map[string]any{"full_name": "acme/api"}}})
	case r.Method == "GET" && r.URL.Path == "/user/repos":
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if _, ok := f.owners[tok]; !ok {
			http.Error(w, `{"message":"Bad credentials"}`, 401)
			return
		}
		page := 1
		fmt.Sscan(r.URL.Query().Get("page"), &page)
		all := f.repos[tok]
		var out []any
		for i := (page - 1) * 100; i < len(all) && i < page*100; i++ {
			owner, _, _ := strings.Cut(all[i], "/")
			out = append(out, map[string]any{"full_name": all[i], "owner": map[string]any{"login": owner}})
		}
		if out == nil {
			out = []any{}
		}
		js(out)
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

// authorize plays the user approving on GitHub, as whoever is signed in
// there: a code for the sign-in that authorizeURL started (its PKCE
// challenge).
func (f *fakeGitHub) authorize(authorizeURL, code string) (state string) {
	u, _ := url.Parse(authorizeURL)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[code] = u.Query().Get("code_challenge")
	f.codeUser[code] = f.signedIn
	f.prompts = append(f.prompts, u.Query().Get("prompt"))
	return u.Query().Get("state")
}

// signIn plays switching accounts on github.com.
func (f *fakeGitHub) signIn(u fakeUser) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signedIn = u
}

func (f *fakeGitHub) wasRevoked(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.revoked, token)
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

// published plays the sandbox: on Changed, it asks for the token of each
// of the user's projects it knows, as the sandbox does for its folders.
type published struct {
	s        *Service
	mu       sync.Mutex
	projects []string
	last     map[string]string // uid/project → token ("" = none)
	changes  map[string]int    // uid → times told
}

func (p *published) changed(uid string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.changes[uid]++
	for _, pid := range p.projects {
		_, tok := p.s.ForProject(uid, pid)
		p.last[uid+"/"+pid] = tok
	}
}

// get is the token the user's project p1 has.
func (p *published) get(uid string) string { return p.in(uid, "p1") }

func (p *published) in(uid, project string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last[uid+"/"+project]
}

func newService(t *testing.T, srv *httptest.Server, now *time.Time) (*Service, *published) {
	dir := t.TempDir()
	pub := &published{projects: []string{"p1", "p2", "p3"}, last: map[string]string{}, changes: map[string]int{}}
	s := New(Config{
		DataDir: dir,
		UserDir: func(uid string) string { return filepath.Join(dir, "users", uid) },
		Changed: pub.changed,
		Web:     srv.URL, API: srv.URL, Client: srv.Client(),
		Now: func() time.Time { return *now },
	})
	pub.s = s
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

// connect signs uid in through the browser's round trip, as whoever is
// signed in on GitHub.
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
	c, _, err := s.Finish(context.Background(), uid, "s-"+uid, "ucode", q.Get("state"))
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
	// At an address GitHub can't reach, the manifest has no webhook: GitHub
	// refuses its URL there.
	_, manifest, err = s.Manifest("root", "s-root", "http://localhost:7878", "")
	if err != nil || strings.Contains(manifest, "hook_attributes") || !strings.Contains(manifest, `"redirect_url":"http://localhost:7878/github/app"`) {
		t.Errorf("local manifest: %s %v", manifest, err)
	}
	if !strings.Contains(manifestFor(t, s, "https://collie.example.com"), `"hook_attributes":{"active":false,"url":"https://collie.example.com/github/webhook"}`) {
		t.Error("public manifest lost its inactive hook")
	}
	for host, want := range map[string]bool{
		"localhost": true, "app.localhost": true, "127.0.0.1": true, "::1": true, "192.168.1.5": true, "10.1.2.3": true,
		"172.20.0.5": true, "100.101.102.103": true, "fe80::1": true, "fd7a:115c:a1e0::1": true, "nas": true, "box.local": true,
		"box.lan": true, "box.home.arpa": true, "collie.example.com": false, "box.tail1234.ts.net": false, "203.0.113.7": false,
		"2001:db8::1": false, "COLLIE.EXAMPLE.COM.": false,
	} {
		if onlyLocal(host) != want {
			t.Errorf("onlyLocal(%s) = %v", host, !want)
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
	if _, _, err := s.Finish(context.Background(), "bob", "s-bob", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("bob finished alice's sign-in: %v", err)
	}
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("a sign-in someone else presented still works: %v", err)
	}
	// Alice's other sign-in (Safari next to the Home Screen app) can't
	// finish it either, but doesn't end it: the code is pasted where it
	// started.
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode")
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice-safari", "ucode", state); !errors.Is(err, ErrOtherSignIn) {
		t.Errorf("another sign-in of alice: %v", err)
	}
	// A code issued for someone else's sign-in doesn't work here, even
	// pasted into one's own: GitHub ties it to the other's PKCE challenge.
	bobURL, _ := s.AuthorizeURL("bob", "s-bob")
	f.authorize(bobURL, "bobs-code")
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "bobs-code", state); err == nil {
		t.Error("alice redeemed a code from bob's sign-in")
	}
	// A wrong code doesn't use the sign-in up...
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "typo", state); err == nil || errors.Is(err, ErrBadState) {
		t.Errorf("wrong code: %v", err)
	}
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); err != nil {
		t.Errorf("after a wrong code: %v", err)
	}
	// ...but a finished one can't be used again.
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode", state); !errors.Is(err, ErrBadState) {
		t.Errorf("finished twice: %v", err)
	}
	// Five wrong codes end it; so does time.
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode2")
	for range maxTries {
		_, _, _ = s.Finish(context.Background(), "alice", "s-alice", "typo", state)
	}
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode2", state); !errors.Is(err, ErrBadState) {
		t.Errorf("after %d wrong codes: %v", maxTries, err)
	}
	au, _ = s.AuthorizeURL("alice", "s-alice")
	state = f.authorize(au, "ucode3")
	saved := now
	now = now.Add(pendingTTL + time.Second)
	if _, _, err := s.Finish(context.Background(), "alice", "s-alice", "ucode3", state); !errors.Is(err, ErrBadState) {
		t.Errorf("expired: %v", err)
	}
	now = saved
	if _, err := s.Disconnect(context.Background(), "alice", connID(alice.ID)); err != nil {
		t.Fatal(err)
	}
	f.revoked = nil

	c := connect(t, s, f, "alice")
	if c.Login != "alice" || c.GitHubID != 42 || c.ID != "42" || c.Expires != now.Unix()+28800 || c.RefreshToken == "" {
		t.Fatalf("conn: %+v", c)
	}
	if pub.get("alice") != c.AccessToken {
		t.Errorf("published %q", pub.get("alice"))
	}
	if st, ok := firstConn(s, "alice"); !ok || st.Login != "alice" || st.Label != "alice" {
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
	if tok, _ := s.Token(context.Background(), "alice", c.ID); tok != c.AccessToken {
		t.Errorf("renewed early: %s", tok)
	}
	// Within the hour: renewed, and the new token handed out.
	now = now.Add(7*time.Hour + 30*time.Minute)
	s.RefreshDue(context.Background())
	c2 := only(t, s, "alice")
	if c2.AccessToken == c.AccessToken || c2.RefreshToken == c.RefreshToken || pub.get("alice") != c2.AccessToken {
		t.Fatalf("not renewed: %+v (published %q)", c2, pub.get("alice"))
	}
	// GitHub not answering: the token is kept, to try again.
	f.refreshErr = true
	now = now.Add(7*time.Hour + 30*time.Minute)
	s.RefreshDue(context.Background())
	if c3 := only(t, s, "alice"); c3.AccessToken != c2.AccessToken || c3.Broken != "" {
		t.Errorf("transient error broke the connection: %+v", c3)
	}
	f.refreshErr = false

	now = now.Add(26 * time.Minute)
	repos, err := s.Repos(context.Background(), "alice", c.ID) // renews first: about to expire
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || repos[0].All || strings.Join(repos[0].Repos, ",") != "alice/a,alice/b" || repos[0].More != 1 || !repos[1].All || repos[1].Account != "acme" {
		t.Errorf("repos: %+v", repos)
	}
	c4 := only(t, s, "alice")
	if c4.AccessToken == c2.AccessToken || pub.get("alice") != c4.AccessToken {
		t.Error("Repos used a token about to expire, or didn't hand out the renewed one")
	}
	if _, err := s.Repos(context.Background(), "alice", "7"); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("repos of no connection: %v", err)
	}

	revoked, err := s.Disconnect(context.Background(), "alice", c.ID)
	if err != nil || !revoked || len(f.revoked) != 1 || f.revoked[0] != c4.AccessToken {
		t.Errorf("disconnect: %v %v %v", revoked, err, f.revoked)
	}
	if _, ok := firstConn(s, "alice"); ok || pub.get("alice") != "" {
		t.Error("still connected")
	}
	if _, err := os.Stat(s.connPath("alice")); !os.IsNotExist(err) {
		t.Errorf("github.json kept with nothing in it: %v", err)
	}
	if _, err := s.Disconnect(context.Background(), "alice", c.ID); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("second disconnect: %v", err)
	}
}

// only is the user's one connection.
func only(t *testing.T, s *Service, uid string) Conn {
	t.Helper()
	acct, _ := s.load(uid)
	if len(acct.Conns) != 1 {
		t.Fatalf("%s's connections: %+v", uid, acct.Conns)
	}
	return acct.Conns[0]
}

// firstConn is the status of the user's first connection.
func firstConn(s *Service, uid string) (ConnStatus, bool) {
	v := s.Connections(uid)
	if len(v.Conns) == 0 {
		return ConnStatus{}, false
	}
	return v.Conns[0], true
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
	st, ok := firstConn(s, "alice")
	if !ok || st.Broken == "" || pub.get("alice") != "" {
		t.Errorf("status %+v, published %q", st, pub.get("alice"))
	}
	if _, err := s.Token(context.Background(), "alice", c.ID); err == nil {
		t.Error("token from a broken connection")
	}
	if s.Connected() != 0 {
		t.Error("counted as connected")
	}
	// Connecting again mends it.
	connect(t, s, f, "alice")
	if st, _ := firstConn(s, "alice"); st.Broken != "" || pub.get("alice") == "" {
		t.Errorf("after reconnecting: %+v", st)
	}
}

// Removing the app forgets everyone's connections.
func TestRemoveApp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	a := connect(t, s, f, "alice")
	f.signIn(aliceCorp)
	b := connect(t, s, f, "alice")
	if err := s.RemoveApp(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.App(); ok {
		t.Error("app kept")
	}
	if _, err := os.Stat(s.connPath("alice")); !os.IsNotExist(err) || pub.get("alice") != "" {
		t.Errorf("alice's connections kept: %v %q", err, pub.get("alice"))
	}
	waitRevoked(t, f, a.AccessToken, b.AccessToken)
}

// A connection to an app that was replaced is ignored.
func TestConnectionOfAnotherApp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	connect(t, s, f, "alice")
	acct, _ := s.load("alice")
	acct.Conns[0].ClientID = "Iv1.old"
	if err := writeJSON(s.connPath("alice"), acct); err != nil {
		t.Fatal(err)
	}
	if _, ok := firstConn(s, "alice"); ok {
		t.Error("status of another app's connection")
	}
	s.RefreshDue(context.Background())
	if pub.get("alice") != "" {
		t.Error("another app's token handed out")
	}
	if err := s.SetProject("alice", "p1", acct.Conns[0].ID); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("chose another app's connection: %v", err)
	}
	// Connecting the same account again replaces it.
	connect(t, s, f, "alice")
	if acct, _ := s.load("alice"); len(acct.Conns) != 1 || acct.Conns[0].ClientID != "Iv1.client" || pub.get("alice") == "" {
		t.Errorf("after connecting again: %+v", acct)
	}
}

// A disabled or deleted user's connections end at once: the tokens leave
// their containers and are revoked at GitHub, and nothing is renewed.
func TestInactiveUser(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	var mu sync.Mutex
	disabled := map[string]bool{}
	s.cfg.Active = func(uid string) bool { mu.Lock(); defer mu.Unlock(); return !disabled[uid] }
	setUpApp(t, s, f)
	c := connect(t, s, f, "alice")
	f.signIn(aliceCorp)
	corp := connect(t, s, f, "alice")
	if err := s.SetProject("alice", "p2", corp.ID); err != nil {
		t.Fatal(err)
	}
	f.signIn(alice)
	connect(t, s, f, "bob")

	mu.Lock()
	disabled["alice"] = true
	mu.Unlock()
	// Not handed out any more, even before Collie hears of it.
	if _, tok := s.ForProject("alice", "p1"); tok != "" {
		t.Error("a disabled user's token is handed out")
	}
	s.EnforceAccess()
	if v := s.Connections("alice"); len(v.Conns) != 0 || pub.get("alice") != "" || pub.in("alice", "p2") != "" {
		t.Errorf("a disabled user's connections were kept: %+v", v)
	}
	if _, err := os.Stat(s.connPath("alice")); !os.IsNotExist(err) {
		t.Errorf("the refresh tokens were kept: %v", err)
	}
	waitRevoked(t, f, c.AccessToken, corp.AccessToken)
	if _, ok := firstConn(s, "bob"); !ok || pub.get("bob") == "" {
		t.Error("bob's connection went too")
	}

	// Revoke (what deleting a user calls) does the same.
	s.Revoke("bob")
	if _, ok := firstConn(s, "bob"); ok || pub.get("bob") != "" {
		t.Error("bob's connection was kept")
	}
}

func waitRevoked(t *testing.T, f *fakeGitHub, tokens ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for _, tok := range tokens {
		for !f.wasRevoked(tok) {
			if time.Now().After(deadline) {
				t.Fatalf("%s not revoked at GitHub", tok)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// Several accounts: each a connection of its own, with a default for
// projects without a choice, and a choice per project (or none). A project
// gets only the token chosen there.
func TestSeveralConnections(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	ctx := context.Background()

	// The first connection becomes the default, for every project.
	personal := connect(t, s, f, "alice")
	if v := s.Connections("alice"); v.Default != personal.ID || len(v.Conns) != 1 {
		t.Fatalf("after the first: %+v", v)
	}
	for _, p := range []string{"p1", "p2", "p3"} {
		if pub.in("alice", p) != personal.AccessToken {
			t.Errorf("%s: %q", p, pub.in("alice", p))
		}
	}

	// Connecting another account: GitHub is asked for its account picker,
	// and connects whoever is signed in there (switched beforehand).
	f.signIn(aliceCorp)
	corp := connect(t, s, f, "alice")
	if got := f.prompts[len(f.prompts)-1]; got != "select_account" {
		t.Errorf("second sign-in's prompt: %q (first: %q)", got, f.prompts[0])
	}
	if f.prompts[0] != "" {
		t.Errorf("the first sign-in asked for the account picker: %q", f.prompts[0])
	}
	if corp.ID == personal.ID || corp.Login != "alice-corp" {
		t.Fatalf("second connection: %+v", corp)
	}
	v := s.Connections("alice")
	if len(v.Conns) != 2 || v.Default != personal.ID {
		t.Fatalf("after the second: %+v", v)
	}
	// Nothing changes for projects until one is chosen.
	if pub.in("alice", "p2") != personal.AccessToken {
		t.Errorf("p2 changed by connecting another account: %q", pub.in("alice", "p2"))
	}
	if err := s.SetProject("alice", "p2", corp.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProject("alice", "p3", None); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p1") != personal.AccessToken || pub.in("alice", "p2") != corp.AccessToken || pub.in("alice", "p3") != "" {
		t.Errorf("per project: p1 %q, p2 %q, p3 %q", pub.in("alice", "p1"), pub.in("alice", "p2"), pub.in("alice", "p3"))
	}
	if login, _ := s.ForProject("alice", "p2"); login != "alice-corp" {
		t.Errorf("p2's login: %s", login)
	}
	if v := s.Connections("alice"); v.Projects["p2"] != corp.ID || v.Projects["p3"] != None || len(v.Projects) != 2 {
		t.Errorf("choices: %+v", v.Projects)
	}
	for _, bad := range []string{"7", "../x", "default"} {
		if err := s.SetProject("alice", "p1", bad); !errors.Is(err, ErrUnknownConn) {
			t.Errorf("chose %q: %v", bad, err)
		}
		if err := s.SetDefault("alice", bad); !errors.Is(err, ErrUnknownConn) {
			t.Errorf("default %q: %v", bad, err)
		}
		if err := s.CheckChoice("alice", bad); !errors.Is(err, ErrUnknownConn) {
			t.Errorf("checked %q: %v", bad, err)
		}
	}
	// Bob can't choose Alice's connection.
	if err := s.SetProject("bob", "p1", corp.ID); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("bob chose alice's connection: %v", err)
	}
	// The default may be none: then only chosen projects get a token.
	if err := s.SetDefault("alice", None); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p1") != "" || pub.in("alice", "p2") != corp.AccessToken {
		t.Errorf("default none: p1 %q, p2 %q", pub.in("alice", "p1"), pub.in("alice", "p2"))
	}
	if err := s.SetDefault("alice", personal.ID); err != nil {
		t.Fatal(err)
	}
	// "" goes back to the default.
	if err := s.SetProject("alice", "p3", ""); err != nil || pub.in("alice", "p3") != personal.AccessToken {
		t.Errorf("back to the default: %v %q", err, pub.in("alice", "p3"))
	}

	// Names.
	if err := s.Rename("alice", corp.ID, " 会社 "); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("alice", corp.ID, "a\nb"); err == nil {
		t.Error("a name with a line break")
	}
	if err := s.Rename("alice", corp.ID, strings.Repeat("x", 61)); err == nil {
		t.Error("a long name")
	}

	// Connecting an account that is connected renews its connection: no
	// second one, the name and choices stay, and the old token is revoked.
	f.signIn(aliceCorp)
	au, _ := s.AuthorizeURL("alice", "s-alice")
	state := f.authorize(au, "again")
	again, updated, err := s.Finish(ctx, "alice", "s-alice", "again", state)
	if err != nil || !updated || again.ID != corp.ID {
		t.Fatalf("again: %+v %v %v", again, updated, err)
	}
	v = s.Connections("alice")
	if len(v.Conns) != 2 || v.Conns[1].Label != "会社" || v.Projects["p2"] != corp.ID {
		t.Errorf("after connecting again: %+v", v)
	}
	if pub.in("alice", "p2") != again.AccessToken || !f.wasRevoked(corp.AccessToken) {
		t.Errorf("p2 has %q, old token revoked: %v", pub.in("alice", "p2"), f.wasRevoked(corp.AccessToken))
	}
	if toks := s.Tokens("alice"); !slices.Contains(toks, personal.AccessToken) || !slices.Contains(toks, again.AccessToken) || len(toks) != 2 {
		t.Errorf("tokens: %q", toks)
	}

	// Disconnecting one revokes only its token. Projects that chose it get
	// none, rather than the other account's.
	f.revoked = nil
	if revoked, err := s.Disconnect(ctx, "alice", corp.ID); err != nil || !revoked {
		t.Fatalf("disconnect: %v %v", revoked, err)
	}
	if !slices.Equal(f.revoked, []string{again.AccessToken}) {
		t.Errorf("revoked: %q", f.revoked)
	}
	if pub.in("alice", "p2") != "" || pub.in("alice", "p1") != personal.AccessToken {
		t.Errorf("after disconnecting: p1 %q, p2 %q", pub.in("alice", "p1"), pub.in("alice", "p2"))
	}
	if v := s.Connections("alice"); v.Projects["p2"] != None || len(v.Conns) != 1 {
		t.Errorf("after disconnecting: %+v", v)
	}
	// Disconnecting the default leaves none: no other account takes over.
	f.signIn(aliceCorp)
	corp = connect(t, s, f, "alice")
	if v := s.Connections("alice"); v.Default != personal.ID {
		t.Errorf("a second connection became the default: %+v", v)
	}
	if _, err := s.Disconnect(ctx, "alice", personal.ID); err != nil {
		t.Fatal(err)
	}
	if v := s.Connections("alice"); v.Default != "" || pub.in("alice", "p1") != "" || pub.in("alice", "p3") != "" {
		t.Errorf("after disconnecting the default: %+v, p1 %q", v, pub.in("alice", "p1"))
	}
}

// A connection kept before there could be several becomes the first
// connection and the default: nothing changes for projects.
func TestMigrateOneConnection(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	setUpApp(t, s, f)
	old := `{
  "login": "alice",
  "githubId": 42,
  "name": "Alice",
  "clientId": "Iv1.client",
  "accessToken": "ghu_old0123456789abcdefghijklmn",
  "expires": ` + fmt.Sprint(now.Unix()+3*3600) + `,
  "refreshToken": "ghr_old0123456789abcdefghijklmn",
  "refreshExpires": ` + fmt.Sprint(now.Unix()+3600*24*180) + `,
  "connectedAt": 1700000000
}`
	if err := os.MkdirAll(filepath.Dir(s.connPath("alice")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.connPath("alice"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	// Read as it is, before anything is written.
	v := s.Connections("alice")
	if len(v.Conns) != 1 || v.Conns[0].ID != "42" || v.Conns[0].Login != "alice" || v.Default != "42" || v.Conns[0].ConnectedAt != 1700000000 {
		t.Fatalf("migrated: %+v", v)
	}
	if _, tok := s.ForProject("alice", "any"); tok != "ghu_old0123456789abcdefghijklmn" {
		t.Errorf("a project's token: %q", tok)
	}
	// The refresher (which runs when Collie starts) writes it anew, and
	// tells the sandbox.
	s.RefreshDue(context.Background())
	b, _ := os.ReadFile(s.connPath("alice"))
	var acct account
	if err := json.Unmarshal(b, &acct); err != nil || len(acct.Conns) != 1 || acct.Default != "42" || acct.Conns[0].RefreshToken != "ghr_old0123456789abcdefghijklmn" {
		t.Errorf("rewritten: %s", b)
	}
	if pub.get("alice") != "ghu_old0123456789abcdefghijklmn" || pub.changes["alice"] == 0 {
		t.Errorf("published %q", pub.get("alice"))
	}
	// Connecting the same account again renews that connection.
	c := connect(t, s, f, "alice")
	if acct, _ := s.load("alice"); len(acct.Conns) != 1 || acct.Conns[0].AccessToken != c.AccessToken {
		t.Errorf("after connecting again: %+v", acct)
	}
	if !f.wasRevoked("ghu_old0123456789abcdefghijklmn") {
		t.Error("the replaced token wasn't revoked")
	}
}

func manifestFor(t *testing.T, s *Service, origin string) string {
	t.Helper()
	_, m, err := s.Manifest("root", "s-root", origin, "")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Tokens of the users' own (GitHub CLI's sign-in, or pasted) work without
// the app, next to it, and after it is removed; Collie only forgets them,
// and finds out within the hour when GitHub stops taking one.
func TestTokenConnections(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	ctx := context.Background()
	cli, pat := "gho_"+strings.Repeat("c", 36), "ghp_"+strings.Repeat("p", 36)
	f.mu.Lock()
	f.owners[cli], f.owners[pat] = alice, aliceCorp
	f.scopes = map[string]string{cli: "repo, read:org, gist", pat: "repo"}
	f.mu.Unlock()

	// Refused: an app's tokens (they last hours), what isn't a token, and
	// what GitHub doesn't take.
	for tok, want := range map[string]error{"ghu_" + strings.Repeat("u", 36): ErrShortToken, "ghs_" + strings.Repeat("s", 36): ErrShortToken,
		"not a token": ErrNotToken, "ghp_" + strings.Repeat("x", 36): ErrBadToken} {
		if _, _, err := s.AddToken(ctx, "alice", tok, KindToken); !errors.Is(err, want) {
			t.Errorf("AddToken(%.8s…) = %v, want %v", tok, err, want)
		}
	}
	if _, _, err := s.AddToken(ctx, "alice", cli, "app"); err == nil {
		t.Error("a token of an unknown kind was taken")
	}

	// Without the app: the first becomes the default.
	c, updated, err := s.AddToken(ctx, "alice", " "+cli+"\n", KindGH)
	if err != nil || updated || c.ID != "token-42" || c.Kind != KindGH || c.Login != "alice" || c.Scopes != "repo, read:org, gist" {
		t.Fatalf("AddToken: %+v %v %v", c, updated, err)
	}
	if v := s.Connections("alice"); v.Default != c.ID || len(v.Conns) != 1 || v.Conns[0].TokenType != "oauth" || len(v.Conns[0].Scopes) != 3 {
		t.Errorf("connections: %+v", v)
	}
	if pub.get("alice") != cli {
		t.Errorf("p1 got %q", pub.get("alice"))
	}
	if tok, err := s.Token(ctx, "alice", c.ID); err != nil || tok != cli {
		t.Errorf("Token: %q %v", tok, err)
	}
	corp, _, err := s.AddToken(ctx, "alice", pat, KindToken)
	if err != nil || corp.ID != "token-4242" {
		t.Fatalf("second token: %+v %v", corp, err)
	}
	if err := s.SetProject("alice", "p2", corp.ID); err != nil {
		t.Fatal(err)
	}
	if pub.get("alice") != cli || pub.in("alice", "p2") != pat {
		t.Errorf("p1 %q, p2 %q", pub.get("alice"), pub.in("alice", "p2"))
	}

	// With the app, its connection to the same account is another one.
	setUpApp(t, s, f)
	viaApp := connect(t, s, f, "alice")
	if viaApp.ID != "42" || len(s.Connections("alice").Conns) != 3 {
		t.Fatalf("connected through the app: %+v %+v", viaApp, s.Connections("alice"))
	}
	if err := s.SetProject("alice", "p3", viaApp.ID); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p3") != viaApp.AccessToken {
		t.Errorf("p3 got %q", pub.in("alice", "p3"))
	}
	if s.Connected() != 1 {
		t.Errorf("Connected() = %d", s.Connected())
	}
	// Removing the app ends its connection only; projects that chose it
	// get none.
	if err := s.RemoveApp(); err != nil {
		t.Fatal(err)
	}
	waitRevoked(t, f, viaApp.AccessToken)
	v := s.Connections("alice")
	if len(v.Conns) != 2 || v.Default != c.ID || v.Projects["p3"] != None || pub.get("alice") != cli || pub.in("alice", "p2") != pat || pub.in("alice", "p3") != "" {
		t.Errorf("after removing the app: %+v; p1 %q p2 %q p3 %q", v, pub.get("alice"), pub.in("alice", "p2"), pub.in("alice", "p3"))
	}

	// Revoked on GitHub: found out within the hour, not at every round.
	f.mu.Lock()
	delete(f.owners, cli)
	f.mu.Unlock()
	now = now.Add(30 * time.Minute)
	s.RefreshDue(ctx)
	if pub.get("alice") != cli {
		t.Error("checked again within the hour")
	}
	now = now.Add(31 * time.Minute)
	s.RefreshDue(ctx)
	st, _ := firstConn(s, "alice")
	if pub.get("alice") != "" || st.Broken == "" || pub.in("alice", "p2") != pat {
		t.Errorf("after GitHub stopped taking it: %+v; p1 %q p2 %q", st, pub.get("alice"), pub.in("alice", "p2"))
	}
	if _, err := s.Token(ctx, "alice", c.ID); err == nil {
		t.Error("a broken connection's token")
	}
	// Signing in again mends it.
	f.mu.Lock()
	f.owners[cli] = alice
	f.mu.Unlock()
	if _, updated, err := s.AddToken(ctx, "alice", cli, KindGH); err != nil || !updated || pub.get("alice") != cli {
		t.Errorf("again: %v %v %q", updated, err, pub.get("alice"))
	}

	// Disconnecting forgets the token, which GitHub isn't asked to revoke.
	f.mu.Lock()
	f.revoked = nil
	f.mu.Unlock()
	if revoked, err := s.Disconnect(ctx, "alice", corp.ID); err != nil || revoked {
		t.Errorf("Disconnect: %v %v", revoked, err)
	}
	if pub.in("alice", "p2") != "" || s.Connections("alice").Projects["p2"] != None {
		t.Errorf("p2 after disconnecting: %q", pub.in("alice", "p2"))
	}
	s.Revoke("alice")
	time.Sleep(50 * time.Millisecond)
	if f.wasRevoked(cli) || pub.get("alice") != "" {
		t.Error("a token of the user's own was revoked at GitHub, or kept")
	}
}

// A connection's commit name and email are used where the connection is,
// whether or not it works now, and go with it. Connecting the same account
// again, or pasting another token for it, keeps them, as its name.
func TestCommitAuthor(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	s.cfg.PaddockOf = func(p string) string { return map[string]string{"acme1": "acme", "acme2": "acme"}[p] }
	// The paddock takes no connection that wasn't looked over.
	s.cfg.PaddockFits = func(_, _, _ string, r *Reach) bool { return r != nil }
	setUpApp(t, s, f)
	ctx := context.Background()
	str := func(v string) *string { return &v }
	is := func(what, wantName, wantEmail string) {
		t.Helper()
		var name, email string
		if pd, ok := strings.CutPrefix(what, "home:"); ok {
			name, email = s.AuthorForPaddockHome("alice", pd)
		} else {
			name, email = s.AuthorForProject("alice", what)
		}
		if name != wantName || email != wantEmail {
			t.Errorf("%s: %q <%s>, want %q <%s>", what, name, email, wantName, wantEmail)
		}
	}

	personal := connect(t, s, f, "alice")
	f.signIn(aliceCorp)
	corp := connect(t, s, f, "alice")
	is("p1", "", "")
	calls := pub.changes["alice"]
	authored, err := s.Edit("alice", corp.ID, ConnEdit{AuthorName: str(" Alice Example "), AuthorEmail: str("alice@acme.example")})
	if err != nil || !authored {
		t.Fatalf("Edit: %v %v", authored, err)
	}
	if pub.changes["alice"] == calls {
		t.Error("nobody was told that the author changed")
	}
	is("p1", "", "") // (the default is the other connection)
	for _, set := range []error{s.SetProject("alice", "p2", corp.ID), s.SetProject("alice", "p3", None), s.SetPaddock("alice", "acme", corp.ID), s.SetProject("alice", "acme2", personal.ID)} {
		if set != nil {
			t.Fatal(set)
		}
	}
	is("p2", "Alice Example", "alice@acme.example")
	is("p3", "", "")
	// The paddock's connection, though it may not be used there yet.
	if _, tok := s.ForProject("alice", "acme1"); tok != "" {
		t.Fatalf("acme1 has a token")
	}
	is("acme1", "Alice Example", "alice@acme.example")
	is("home:acme", "Alice Example", "alice@acme.example")
	is("acme2", "", "")
	is("home:other", "", "")
	is("home:", "", "")
	if name, email := s.AuthorForProject("bob", "p2"); name != "" || email != "" {
		t.Errorf("bob commits as alice: %q %q", name, email)
	}

	// Each on its own; what isn't given stays, and a refused value changes
	// nothing of the rest.
	if authored, err := s.Edit("alice", corp.ID, ConnEdit{AuthorName: str("")}); err != nil || !authored {
		t.Errorf("Edit: %v %v", authored, err)
	}
	is("p2", "", "alice@acme.example")
	if authored, err := s.Edit("alice", corp.ID, ConnEdit{Label: str("Acme"), AuthorEmail: str("alice@acme.example")}); err != nil || authored {
		t.Errorf("the same email again: %v %v", authored, err)
	}
	for _, e := range []ConnEdit{
		{Label: str("x"), AuthorName: str("Al"), AuthorEmail: str("not an address")},
		{Label: str("x"), AuthorEmail: str("al@example.com"), AuthorName: str("a\n[core]\n\tpager = sh")},
		{AuthorName: str("Al"), Label: str("a\nb")},
	} {
		if _, err := s.Edit("alice", corp.ID, e); err == nil {
			t.Errorf("Edit took %+v", e)
		}
	}
	is("p2", "", "alice@acme.example")
	if err := s.Rename("alice", corp.ID, "Acme"); err != nil {
		t.Fatal(err)
	}
	is("p2", "", "alice@acme.example")
	if _, err := s.Edit("alice", "9", ConnEdit{AuthorName: str("Al")}); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("no such connection: %v", err)
	}

	// Connected again.
	if again := connect(t, s, f, "alice"); again.ID != corp.ID || again.AccessToken == corp.AccessToken {
		t.Fatalf("connected again: %+v", again)
	}
	is("p2", "", "alice@acme.example")
	v := s.Connections("alice")
	if c := v.Conns[1]; c.Label != "Acme" || c.AuthorEmail != "alice@acme.example" || c.AuthorName != "" || c.GitHubID != aliceCorp.ID {
		t.Errorf("after connecting again: %+v", c)
	}

	// A token's connection: renewed by name, by Replace, and broken.
	toks := []string{"ghp_" + strings.Repeat("a", 36), "ghp_" + strings.Repeat("b", 36), "ghp_" + strings.Repeat("c", 36)}
	f.mu.Lock()
	for _, tok := range toks {
		f.owners[tok] = aliceCorp
	}
	f.mu.Unlock()
	c, _, err := s.AddTokenAs(ctx, "alice", toks[0], KindToken, TokenOpts{Label: "Client"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Edit("alice", c.ID, ConnEdit{AuthorName: str("A. Example"), AuthorEmail: str("a@client.example")}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProject("alice", "p4", c.ID); err != nil {
		t.Fatal(err)
	}
	for i, opt := range []TokenOpts{{Label: "client"}, {Replace: c.ID}} {
		if x, updated, err := s.AddTokenAs(ctx, "alice", toks[i+1], KindToken, opt); err != nil || !updated || x.ID != c.ID {
			t.Fatalf("renewed %+v: %+v %v %v", opt, x, updated, err)
		}
		is("p4", "A. Example", "a@client.example")
	}
	f.mu.Lock()
	delete(f.owners, toks[2])
	f.mu.Unlock()
	if st, err := s.Check(ctx, "alice", c.ID); err == nil && st.Broken == "" {
		t.Fatalf("still works: %+v", st)
	}
	if _, tok := s.ForProject("alice", "p4"); tok != "" {
		t.Fatal("a broken connection's token is used")
	}
	is("p4", "A. Example", "a@client.example")

	// Disconnected, they are gone; connected again, there are none.
	if _, err := s.Disconnect(ctx, "alice", corp.ID); err != nil {
		t.Fatal(err)
	}
	is("p2", "", "")
	is("home:acme", "", "")
	connect(t, s, f, "alice")
	is("p2", "", "")
	if b, _ := os.ReadFile(s.connPath("alice")); strings.Contains(string(b), "alice@acme.example") {
		t.Errorf("the address is still kept: %s", b)
	}
}
