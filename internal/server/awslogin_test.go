package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/awssso/ssotest"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/store"
	"github.com/tattsun/collie/internal/term"
)

// The AWS sign-in runs in Collie: the browser gets the link and the code to
// compare, and sees how it ended, but never a token.
func TestAWSSignInFromTheBrowser(t *testing.T) {
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := users.EnsureBootstrapAdmin("admin")
	sb := sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: data})
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
	// Before the temporary folders go (cleanups run last registered first):
	// the manager's background work would still write into them.
	t.Cleanup(mgr.Close)
	mgr.SetAccess(users)
	f := ssotest.New(t)
	mgr.AWSSSO().Client = &awssso.Client{Endpoint: f.Endpoint}
	s := &testServer{Server: New(mgr, term.NewManager(), users, Options{Owner: owner, Token: "t"}), users: users, data: data, owner: owner}
	as := func(uid string) reqOpt {
		secret, err := users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	admin := as(owner)
	bob, _ := users.CreateUser("bob", "Bob", false)

	w := s.do("POST", "/api/me/claude/accounts", `{"name":"Work","kind":"bedrock","values":{"AWS_REGION":"us-east-1"},
		"sso":{"startUrl":"https://d-1234567890.awsapps.com/start","region":"`+ssotest.Region+`","accountId":"123456789012","roleName":"BedrockUser"}}`, admin)
	var created struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	w = s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", admin)
	var l struct {
		ID, State, URL, Host, UserCode, Reason string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || l.State != "link" || l.UserCode != "WXYZ-ABCD" ||
		l.Host != "device.sso."+ssotest.Region+".amazonaws.com" || !strings.Contains(l.URL, "user_code=WXYZ-ABCD") {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	// The device code and Collie's client secret stay on the server.
	if strings.Contains(w.Body.String(), "device-") || strings.Contains(w.Body.String(), "secret-") {
		t.Fatalf("leaked: %s", w.Body)
	}
	// Someone else's sign-in is not there for bob, nor bob's account.
	if w := s.do("GET", "/api/me/claude/aws-login/"+l.ID, "", as(bob.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("bob: %d", w.Code)
	}
	if w := s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", as(bob.ID)); w.Code != http.StatusNotFound {
		t.Fatalf("bob signs in the admin's account: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for l.State == "link" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		w = s.do("GET", "/api/me/claude/aws-login/"+l.ID, "", admin)
		_ = json.Unmarshal(w.Body.Bytes(), &l)
	}
	if l.State != "done" || l.Reason != "" {
		t.Fatalf("after approval: %s", w.Body)
	}
	w = s.do("GET", "/api/me/claude/accounts", "", admin)
	if !strings.Contains(w.Body.String(), `"status":"signed-in"`) {
		t.Fatalf("accounts: %s", w.Body)
	}
	for _, leak := range []string{"at-", "rt-", "secret-", "ASIA"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("accounts list has %q: %s", leak, w.Body)
		}
	}

	// A role the person doesn't have: signed in, with a warning.
	w = s.do("PUT", "/api/me/claude/accounts/"+created.ID, `{"name":"Work","values":{},
		"sso":{"startUrl":"https://d-1234567890.awsapps.com/start","region":"`+ssotest.Region+`","accountId":"123456789012","roleName":"Admin"}}`, admin)
	if w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	w = s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", admin)
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	deadline = time.Now().Add(10 * time.Second)
	for l.State == "link" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		w = s.do("GET", "/api/me/claude/aws-login/"+l.ID, "", admin)
		_ = json.Unmarshal(w.Body.Bytes(), &l)
	}
	if l.State != "done" || l.Reason != "role" {
		t.Fatalf("refused role: %s", w.Body)
	}

	// A start URL in another region: AWS refuses at once.
	w = s.do("PUT", "/api/me/claude/accounts/"+created.ID, `{"name":"Work","values":{},
		"sso":{"startUrl":"https://d-1234567890.awsapps.com/start","region":"us-west-2","accountId":"123456789012","roleName":"BedrockUser"}}`, admin)
	if w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	w = s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", admin)
	_ = json.Unmarshal(w.Body.Bytes(), &l)
	if l.State != "error" || l.Reason != "config" || strings.Contains(w.Body.String(), ssotest.Leak) {
		t.Fatalf("wrong region: %s", w.Body)
	}
	// Keys accounts can't start one.
	w = s.do("POST", "/api/me/claude/accounts", `{"name":"Keys","kind":"bedrock","values":{"AWS_BEARER_TOKEN_BEDROCK":"x"}}`, admin)
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if w := s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", admin); w.Code != http.StatusNotFound {
		t.Fatalf("keys account: %d %s", w.Code, w.Body)
	}
}

// A console sign-in (as `aws login` does): the browser gets AWS's sign-in
// page and sends back the code it shows; the tokens and the key they are
// bound to stay on the server.
func TestAWSConsoleSignInFromTheBrowser(t *testing.T) {
	data := t.TempDir()
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	users, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := users.EnsureBootstrapAdmin("admin")
	sb := sandbox.New(sandbox.Config{Podman: filepath.Join(t.TempDir(), "no-podman"), DataDir: data})
	mgr := session.NewManager(session.Config{ClaudeBin: "/nonexistent/claude", CodexBin: "/nonexistent/codex", ProjectRoot: t.TempDir(), HostOwner: owner}, st, session.NewHub(), sb)
	t.Cleanup(mgr.Close)
	mgr.SetAccess(users)
	f := ssotest.New(t)
	mgr.AWSSSO().Client = &awssso.Client{Endpoint: f.Endpoint}
	log, err := audit.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	s := &testServer{Server: New(mgr, term.NewManager(), users, Options{Owner: owner, Token: "t", Audit: log}), users: users, data: data, owner: owner}
	secret, _ := users.NewSession(owner, "test", "")
	admin := cookie(sessionCookie, secret)

	w := s.do("POST", "/api/me/claude/accounts", `{"name":"Console","kind":"bedrock","values":{"AWS_REGION":"us-east-1"},
		"sso":{"method":"login","signInRegion":"`+ssotest.Region+`","roleArn":"`+ssotest.RoleARN+`"}}`, admin)
	var created struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var l struct {
		ID, State, URL, Host, Reason, Detail, SessionName string
	}
	start := func() {
		t.Helper()
		w := s.do("POST", "/api/me/claude/accounts/"+created.ID+"/aws-login", "", admin)
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || l.State != "code" || l.Host != "127.0.0.1" {
			t.Fatalf("start: %d %s", w.Code, w.Body)
		}
	}
	paste := func(code string) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"code": code})
		w := s.do("POST", "/api/me/claude/aws-login/"+l.ID+"/code", string(b), admin)
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 || strings.Contains(w.Body.String(), ssotest.Leak) {
			t.Fatalf("paste: %d %s", w.Code, w.Body)
		}
	}
	start()
	shown, _, _, err := f.Approve(l.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Not a code: try again.
	paste("hello? ünïcode")
	if l.State != "code" || l.Reason != "code" {
		t.Fatalf("junk: %+v", l)
	}
	paste(shown)
	if l.State != "done" || l.Reason != "" {
		t.Fatalf("done: %+v", l)
	}
	w = s.do("GET", "/api/me/claude/accounts", "", admin)
	if !strings.Contains(w.Body.String(), `"status":"signed-in"`) || !strings.Contains(w.Body.String(), `"identity":"arn:aws:iam::123456789012:user/alice"`) {
		t.Fatalf("accounts: %s", w.Body)
	}
	for _, leak := range []string{"loginrt", "EC PRIVATE", "loginSecret", "IQoJlogin", "ASIA"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Fatalf("accounts list has %q: %s", leak, w.Body)
		}
	}
	got := s.entries(t, audit.Filter{Actions: []string{audit.ClaudeAWSSignIn}})
	if len(got) != 1 || got[0].Actor != owner || got[0].Detail["method"] != "login" || got[0].Detail["role"] != ssotest.RoleARN ||
		got[0].Detail["identity"] != "arn:aws:iam::123456789012:user/alice" {
		t.Fatalf("audit: %+v", got)
	}
	// A code works once; a finished sign-in takes no more.
	paste(shown)
	if l.State != "done" {
		t.Fatalf("again: %+v", l)
	}

	// Five wrong pastes end it.
	start()
	for i := 0; i < 5; i++ {
		paste("x")
		if i < 4 && (l.State != "code" || l.Reason != "code") {
			t.Fatalf("try %d: %+v", i, l)
		}
	}
	if l.State != "error" || l.Reason != "code" {
		t.Fatalf("five tries: %+v", l)
	}
	// AWS turns the client down (if it ever stops accepting other tools).
	start()
	shown, _, _, _ = f.Approve(l.URL)
	f.Lock()
	f.LoginRefuse = true
	f.Unlock()
	paste(shown)
	if l.State != "error" || l.Reason != "refused" {
		t.Fatalf("refused: %+v", l)
	}
	f.Lock()
	f.LoginRefuse = false
	f.TrustedRoles = map[string]bool{}
	f.Unlock()
	// The role refuses: signed in, with a warning.
	start()
	shown, _, _, _ = f.Approve(l.URL)
	paste(shown)
	if l.State != "done" || l.Reason != "role" ||
		l.Detail != "AccessDenied: User: arn:aws:iam::123456789012:user/alice is not authorized to perform: sts:AssumeRole on resource: "+ssotest.RoleARN ||
		l.SessionName != "alice" {
		t.Fatalf("role: %+v", l)
	}
	// The account says so too, until the role works.
	if w := s.do("GET", "/api/me/claude/accounts", "", admin); !strings.Contains(w.Body.String(), `"roleError":"AccessDenied: User: arn:aws:iam::123456789012:user/alice is not authorized`) ||
		!strings.Contains(w.Body.String(), `"roleSession":"alice"`) {
		t.Fatalf("accounts: %s", w.Body)
	}
	// Someone else can't paste into it.
	bob, _ := users.CreateUser("bob", "Bob", false)
	bs, _ := users.NewSession(bob.ID, "test", "")
	start()
	if w := s.do("POST", "/api/me/claude/aws-login/"+l.ID+"/code", `{"code":"x"}`, cookie(sessionCookie, bs)); w.Code != http.StatusNotFound {
		t.Fatalf("bob: %d", w.Code)
	}
}
