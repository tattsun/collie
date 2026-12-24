package awssso

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/awssso/ssotest"
)

// memStore is a Store in memory.
type memStore struct {
	mu sync.Mutex
	m  map[string]State
}

func (s *memStore) LoadSSO(uid, id string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.m[uid+"/"+id]
	if !ok {
		return State{}, fmt.Errorf("no account: %w", os.ErrNotExist)
	}
	return st, nil
}

func (s *memStore) SignIns() [][2]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out [][2]string
	for k := range s.m {
		uid, id, _ := strings.Cut(k, "/")
		out = append(out, [2]string{uid, id})
	}
	return out
}

func (s *memStore) SaveSSO(uid, id string, st State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[uid+"/"+id]; !ok {
		return errors.New("gone")
	}
	s.m[uid+"/"+id] = st
	return nil
}

var testConfig = Config{StartURL: "https://d-1234567890.awsapps.com/start", Region: ssotest.Region, AccountID: "123456789012", RoleName: "BedrockUser"}

func newTestBroker(t *testing.T) (*Broker, *memStore, *ssotest.Fake) {
	f := ssotest.New(t)
	st := &memStore{m: map[string]State{"u1/a1": {Config: testConfig}}}
	return &Broker{Client: &Client{Endpoint: f.Endpoint}, Store: st}, st, f
}

// signIn runs the device authorization through, polling fast.
func signIn(t *testing.T, b *Broker) {
	t.Helper()
	ctx := context.Background()
	in, err := b.Begin(ctx, "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	in.Device.Interval = 5 * time.Millisecond
	if err := in.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func noLeak(t *testing.T, err error, secrets ...string) {
	t.Helper()
	if err == nil {
		return
	}
	for _, s := range append(secrets, ssotest.Leak) {
		if s != "" && strings.Contains(err.Error(), s) {
			t.Fatalf("error %q repeats %q", err, s)
		}
	}
}

func TestDeviceFlowSignsInAndGetsRoleCredentials(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.Pending, f.SlowDown = 2, true
	ctx := context.Background()
	in, err := b.Begin(ctx, "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if in.Device.UserCode != "WXYZ-ABCD" || !strings.Contains(in.Device.URL, "user_code=WXYZ-ABCD") {
		t.Fatalf("device: %+v", in.Device)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedOut {
		t.Fatalf("before approval: %s", st.Status())
	}
	in.Device.Interval = 5 * time.Millisecond
	defer func(d time.Duration) { slowDown = d }(slowDown)
	slowDown = 300 * time.Millisecond
	start := time.Now()
	if err := in.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Error("slow_down should lengthen the interval")
	}
	if f.Count("token:device") != 4 {
		t.Errorf("polls: %d", f.Count("token:device"))
	}
	reg := f.Requests[0]
	if reg["clientType"] != "public" || fmt.Sprint(reg["scopes"]) != "[sso:account:access]" {
		t.Errorf("registration: %v", reg)
	}
	st, _ := store.LoadSSO("u1", "a1")
	if st.Status() != StatusSignedIn || st.Token.RefreshToken == "" || st.Registration == nil || st.SignedInAt.IsZero() {
		t.Fatalf("after sign-in: %+v", st)
	}
	cr, err := b.Credentials(ctx, "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cr.AccessKeyID, "ASIA") || cr.Expiration.Before(time.Now().Add(50*time.Minute)) {
		t.Fatalf("credentials: %+v", cr)
	}
	ex := cr.Export()
	if ex["Version"] != 1 || ex["AccessKeyId"] != cr.AccessKeyID || ex["SessionToken"] != cr.SessionToken {
		t.Fatalf("export: %v", ex)
	}
	if _, err := time.Parse(time.RFC3339, ex["Expiration"].(string)); err != nil {
		t.Fatal(err)
	}
}

func TestDeviceFlowDeniedOrExpired(t *testing.T) {
	for name, set := range map[string]func(*ssotest.Fake){
		"denied":  func(f *ssotest.Fake) { f.Deny = true },
		"expired": func(f *ssotest.Fake) { f.ExpireDevice = true },
	} {
		t.Run(name, func(t *testing.T) {
			b, store, f := newTestBroker(t)
			set(f)
			in, err := b.Begin(context.Background(), "u1", "a1")
			if err != nil {
				t.Fatal(err)
			}
			in.Device.Interval = time.Millisecond
			err = in.Wait(context.Background())
			want := map[string]error{"denied": ErrDenied, "expired": ErrDeviceExpired}[name]
			if !errors.Is(err, want) {
				t.Fatalf("got %v, want %v", err, want)
			}
			if st, _ := store.LoadSSO("u1", "a1"); st.Token != nil {
				t.Fatal("no token should be stored")
			}
		})
	}
}

func TestDeviceFlowGivesUpWhenTheCodeRunsOut(t *testing.T) {
	b, _, f := newTestBroker(t)
	f.Pending = 1 << 30
	in, err := b.Begin(context.Background(), "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	in.Device.Interval, in.Device.ExpiresAt = time.Millisecond, time.Now().Add(30*time.Millisecond)
	if err := in.Wait(context.Background()); !errors.Is(err, ErrDeviceExpired) {
		t.Fatalf("got %v", err)
	}
}

// Refresh tokens belong to the registration they were issued with. A new
// sign-in that goes no further (cancelled, refused) must leave the current
// one working, and one that completes brings its own registration.
func TestAbandonedSignInLeavesTheCurrentOne(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.AccessTTL = 10 * time.Minute // refreshed on the next use
	signIn(t, b)
	before, _ := store.LoadSSO("u1", "a1")
	if _, err := b.Begin(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	f.RefuseStart = true
	if _, err := b.Begin(context.Background(), "u1", "a1"); err == nil {
		t.Fatal("began")
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Registration.ClientID != before.Registration.ClientID {
		t.Fatal("an unfinished sign-in replaced the registration")
	}
	b.now = func() time.Time { return time.Now().Add(9 * time.Minute) }
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil || f.Count("token:refresh") != 1 {
		t.Fatalf("refresh with the current registration: %v", err)
	}
	b.now = nil
	f.RefuseStart = false
	signIn(t, b)
	if st, _ := store.LoadSSO("u1", "a1"); st.Registration.ClientID == before.Registration.ClientID || f.Count("register") != 4 {
		t.Fatalf("a new sign-in registers anew: %d", f.Count("register"))
	}
	b.Forget("u1", "a1")
	b.now = func() time.Time { return time.Now().Add(9 * time.Minute) }
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatalf("refresh with the new registration: %v", err)
	}
}

func TestBeginWithAStartURLAWSRefuses(t *testing.T) {
	b, store, _ := newTestBroker(t)
	st, _ := store.LoadSSO("u1", "a1")
	st.Region = "us-west-2" // the fake only serves its own region
	_ = store.SaveSSO("u1", "a1", st)
	_, err := b.Begin(context.Background(), "u1", "a1")
	var ae *Error
	if !errors.As(err, &ae) || ae.Status != 400 {
		t.Fatalf("got %v", err)
	}
	noLeak(t, err)
}

func TestCredentialsAreCachedUntilNearTheirEnd(t *testing.T) {
	b, store, f := newTestBroker(t)
	signIn(t, b)
	ctx := context.Background()
	a, _ := b.Credentials(ctx, "u1", "a1")
	c, _ := b.Credentials(ctx, "u1", "a1")
	if a != c || f.Count("creds") != 1 {
		t.Fatalf("not cached: %d calls", f.Count("creds"))
	}
	// Close to their end: new ones.
	b.now = func() time.Time { return a.Expiration.Add(-10 * time.Minute) }
	f.AccessTTL = 24 * time.Hour
	d, err := b.Credentials(ctx, "u1", "a1")
	if err != nil || d == a {
		t.Fatalf("expected new credentials: %v", err)
	}
	b.now = nil
	// Another role: fetched for it.
	f.Lock()
	f.Roles["123456789012/Other"] = true
	f.Unlock()
	st, _ := store.LoadSSO("u1", "a1")
	st.RoleName = "Other"
	_ = store.SaveSSO("u1", "a1", st)
	n := f.Count("creds")
	if _, err := b.Credentials(ctx, "u1", "a1"); err != nil || f.Count("creds") != n+1 {
		t.Fatalf("role change: %v, %d calls", err, f.Count("creds")-n)
	}
}

func TestAccessTokenIsRefreshedBeforeItExpires(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.AccessTTL = 10 * time.Minute // inside the refresh window
	signIn(t, b)
	before, _ := store.LoadSSO("u1", "a1")
	f.AccessTTL = time.Hour
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	after, _ := store.LoadSSO("u1", "a1")
	if f.Count("token:refresh") != 1 || after.Token.AccessToken == before.Token.AccessToken {
		t.Fatalf("not refreshed: %d", f.Count("token:refresh"))
	}
	// Refresh tokens are single-use here: the new one must be stored.
	if after.Token.RefreshToken == before.Token.RefreshToken || after.Status() != StatusSignedIn {
		t.Fatalf("rotated refresh token not stored: %+v", after.Token)
	}
	b.Forget("u1", "a1")
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
}

func TestIssuedCredentialsAreRemembered(t *testing.T) {
	b, _, f := newTestBroker(t)
	signIn(t, b)
	a, _ := b.Credentials(context.Background(), "u1", "a1")
	if got := b.Issued("u1"); len(got) != 1 || got[0] != a {
		t.Fatalf("issued: %v", got)
	}
	f.CredTTL = 15 * time.Minute // too short to cache: new ones each time
	b.Forget("u1", "a1")
	for range 2 * keepIssued {
		if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
			t.Fatal(err)
		}
	}
	got := b.Issued("u1")
	if len(got) != keepIssued || got[0] == a || len(b.Issued("u2")) != 0 || len(b.Issued("u")) != 0 {
		t.Fatalf("issued: %d", len(got))
	}
}

func TestRevokedTokenIsRefreshedOnce(t *testing.T) {
	b, _, f := newTestBroker(t)
	signIn(t, b)
	f.Revoke()
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if f.Count("token:refresh") != 1 || f.Count("creds") != 2 {
		t.Fatalf("refresh %d, creds %d", f.Count("token:refresh"), f.Count("creds"))
	}
}

func TestEndedSessionNeedsSignIn(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.AccessTTL = 10 * time.Minute
	signIn(t, b)
	st, _ := store.LoadSSO("u1", "a1")
	secrets := []string{st.Token.AccessToken, st.Token.RefreshToken, st.Registration.ClientSecret}
	var mu sync.Mutex
	var ended []string
	done := make(chan struct{}, 4)
	b.OnEnded = func(uid, id string) {
		mu.Lock()
		ended = append(ended, uid+"/"+id)
		mu.Unlock()
		done <- struct{}{}
	}
	f.RefreshEnded = true
	f.Revoke()
	// The token is still valid for a few minutes: used while it lasts.
	b.now = func() time.Time { return time.Now().Add(9*time.Minute + 30*time.Second) }
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if !errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	noLeak(t, err, secrets...)
	<-done
	st, _ = store.LoadSSO("u1", "a1")
	if st.Status() != StatusEnded || st.Token != nil || st.EndedAt.IsZero() {
		t.Fatalf("state: %+v", st)
	}
	if st.Registration == nil {
		t.Error("the registration is kept for the next sign-in")
	}
	calls := f.Count("token:refresh") + f.Count("creds")
	if _, err := b.Credentials(context.Background(), "u1", "a1"); !errors.Is(err, ErrSignIn) {
		t.Fatalf("again: %v", err)
	}
	if f.Count("token:refresh")+f.Count("creds") != calls {
		t.Error("an ended sign-in should not call AWS")
	}
	mu.Lock()
	if len(ended) != 1 || ended[0] != "u1/a1" {
		t.Errorf("OnEnded: %v", ended)
	}
	mu.Unlock()
	// Signing in again brings it back.
	f.RefreshEnded = false
	b.now = nil
	signIn(t, b)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
}

func TestExpiredTokenWithoutRefreshTokenEnds(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.NoRefresh = true
	signIn(t, b)
	b.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := b.Credentials(context.Background(), "u1", "a1"); !errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusEnded {
		t.Fatalf("status %s", st.Status())
	}
}

func TestAWSDownIsNotTheEndOfTheSession(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.AccessTTL = 10 * time.Minute
	signIn(t, b)
	f.RefreshDown = true
	// Still valid: used as it is.
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	// Expired, and AWS can't refresh it right now: an error, but the
	// person stays signed in.
	b.Forget("u1", "a1")
	b.now = func() time.Time { return time.Now().Add(time.Hour) }
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if err == nil || errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedIn {
		t.Fatalf("status %s", st.Status())
	}
	// Unreachable altogether: the same.
	b.Client = &Client{Endpoint: func(string, string) string { return "http://127.0.0.1:1" }}
	if _, err := b.Credentials(context.Background(), "u1", "a1"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestRefusedRoleIsNotTheEndOfTheSession(t *testing.T) {
	b, store, _ := newTestBroker(t)
	signIn(t, b)
	st, _ := store.LoadSSO("u1", "a1")
	st.RoleName = "AdministratorAccess"
	_ = store.SaveSSO("u1", "a1", st)
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if !errors.Is(err, ErrRole) || !strings.Contains(err.Error(), "AdministratorAccess") {
		t.Fatalf("got %v", err)
	}
	noLeak(t, err, st.Token.AccessToken)
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedIn {
		t.Fatal("still signed in")
	}
}

func TestSettingsChangedDuringSignIn(t *testing.T) {
	b, store, _ := newTestBroker(t)
	in, err := b.Begin(context.Background(), "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.LoadSSO("u1", "a1")
	st.StartURL = "https://other.awsapps.com/start"
	_ = store.SaveSSO("u1", "a1", st)
	in.Device.Interval = time.Millisecond
	if err := in.Wait(context.Background()); err == nil {
		t.Fatal("a sign-in for the old start URL must not be stored")
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Token != nil {
		t.Fatal("stored")
	}
}

func TestNotSignedIn(t *testing.T) {
	b, _, f := newTestBroker(t)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); !errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Credentials(context.Background(), "u1", "nope"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown account: %v", err)
	}
	if f.Count("creds") != 0 {
		t.Fatal("called AWS")
	}
}

func TestConfigNormalize(t *testing.T) {
	good := Config{StartURL: " https://d-1.awsapps.com/start/# ", Region: "us-east-1", AccountID: "1234-5678-9012", RoleName: "Bedrock.User"}
	c, err := good.Normalize()
	if err != nil || c.AccountID != "123456789012" || c.StartURL != "https://d-1.awsapps.com/start/#" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []Config{
		{StartURL: "http://d-1.awsapps.com/start", Region: "us-east-1", AccountID: "123456789012", RoleName: "R"},
		{StartURL: "https://user@d-1.awsapps.com/start", Region: "us-east-1", AccountID: "123456789012", RoleName: "R"},
		{StartURL: "https://d-1.awsapps.com/start", Region: "evil.com/x", AccountID: "123456789012", RoleName: "R"},
		{StartURL: "https://d-1.awsapps.com/start", Region: "us-east-1.example.com#", AccountID: "123456789012", RoleName: "R"},
		{StartURL: "https://d-1.awsapps.com/start", Region: "us-east-1", AccountID: "12345", RoleName: "R"},
		{StartURL: "https://d-1.awsapps.com/start", Region: "us-east-1", AccountID: "123456789012", RoleName: "a b"},
	} {
		if _, err := bad.Normalize(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for r, ok := range map[string]bool{"us-east-1": true, "ap-northeast-1": true, "us-gov-west-1": true, "cn-north-1": true, "local": false, "us-east-1.": false, "": false} {
		if ValidRegion(r) != ok {
			t.Errorf("ValidRegion(%q)", r)
		}
	}
	if DNSSuffix("cn-north-1") != "amazonaws.com.cn" || DNSSuffix("eu-west-1") != "amazonaws.com" {
		t.Error("dns suffix")
	}
}

func TestErrorCode(t *testing.T) {
	for _, c := range []struct{ header, body, want string }{
		{"UnauthorizedException:http://internal.amazon.com/coral/", `{"message":"x"}`, "UnauthorizedException"},
		{"", `{"error":"invalid_grant","error_description":"tok"}`, "invalid_grant"},
		{"", `{"__type":"com.amazonaws.sso#ForbiddenException"}`, "ForbiddenException"},
		{"", `not json`, ""},
		{"", `{"error":"has spaces in it"}`, ""},
	} {
		if got := errorCode(c.header, []byte(c.body)); got != c.want {
			t.Errorf("errorCode(%q, %q) = %q, want %q", c.header, c.body, got, c.want)
		}
	}
}

func TestDefaultEndpoints(t *testing.T) {
	c := &Client{}
	if got := c.base("oidc", "ap-northeast-1"); got != "https://oidc.ap-northeast-1.amazonaws.com" {
		t.Error(got)
	}
	if got := c.base("portal", "ap-northeast-1"); got != "https://portal.sso.ap-northeast-1.amazonaws.com" {
		t.Error(got)
	}
}
