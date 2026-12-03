package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
