package awssso

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/awssso/ssotest"
)

var loginConfig = Config{Method: MethodLogin, SignInRegion: ssotest.Region, RoleARN: ssotest.RoleARN}

func newLoginBroker(t *testing.T) (*Broker, *memStore, *ssotest.Fake) {
	f := ssotest.New(t)
	st := &memStore{m: map[string]State{"u1/a1": {Config: loginConfig}}}
	b := &Broker{Client: &Client{Endpoint: f.Endpoint}, Store: st, SessionName: func(string) string { return "tom" }}
	return b, st, f
}

// loginPaste starts a sign-in and approves it on the fake: the sign-in,
// and what AWS's page shows, its address and the code alone.
func loginPaste(t *testing.T, b *Broker, f *ssotest.Fake) (in *SignIn, shown, page, code string) {
	t.Helper()
	in, err := b.Begin(context.Background(), "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if in.Login == nil {
		t.Fatal("not a console sign-in")
	}
	shown, page, code, err = f.Approve(in.Login.URL)
	if err != nil {
		t.Fatal(err)
	}
	return in, shown, page, code
}

func loginSignIn(t *testing.T, b *Broker, f *ssotest.Fake) {
	t.Helper()
	in, shown, _, _ := loginPaste(t, b, f)
	if err := in.Finish(context.Background(), shown); err != nil {
		t.Fatal(err)
	}
}

func TestLoginSignsInAndAssumesTheRole(t *testing.T) {
	b, store, f := newLoginBroker(t)
	in, shown, _, _ := loginPaste(t, b, f)
	if !strings.HasPrefix(in.Login.URL, f.URL+"/signin/"+ssotest.Region+"/v1/authorize?") {
		t.Fatalf("sign-in page %s", in.Login.URL)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedOut {
		t.Fatalf("before the code: %s", st.Status())
	}
	// A copy from a phone may come with line breaks and spaces.
	if err := in.Finish(context.Background(), " "+shown[:40]+"\n"+shown[40:]+"\n"); err != nil {
		t.Fatal(err)
	}
	st, _ := store.LoadSSO("u1", "a1")
	if st.Status() != StatusSignedIn || st.Login.RefreshToken == "" || !strings.Contains(st.Login.DPoPKey, "EC PRIVATE KEY") ||
		st.Identity() != "arn:aws:iam::123456789012:user/alice" || st.SignedInAt.IsZero() {
		t.Fatalf("after sign-in: %+v", st)
	}
	if got := st.EndsAt(); !got.IsZero() {
		t.Errorf("AWS doesn't say how long a first sign-in lasts: expected to end %v", got)
	}
	cr, err := b.Credentials(context.Background(), "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cr.AccessKeyID, "ASIAROLE") || cr.AccessKeyID == st.Login.Creds.AccessKeyID || cr.Expiration.Before(time.Now().Add(50*time.Minute)) {
		t.Fatalf("role credentials: %+v", cr)
	}
	// As the AWS CLI asks: no DurationSeconds (AWS's default, an hour),
	// in the region of the profile (here none known: the sign-in's). The
	// session is named after the IAM user (Collie's login is tom).
	if len(f.Sessions) != 1 || f.Sessions[0] != "alice" || f.Durations[0] != 0 || f.STSRegions[0] != ssotest.Region {
		t.Errorf("AssumeRole: %v %v %v", f.Sessions, f.Durations, f.STSRegions)
	}
	// Cached until near their end.
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil || f.Count("sts") != 1 {
		t.Fatalf("sts calls %d, %v", f.Count("sts"), err)
	}
	if len(b.Issued("u1")) != 1 || b.Issued("u1")[0] != cr {
		t.Error("handed-out credentials are remembered for masking")
	}
}

func TestLoginTakesThePageAddressOrTheCodeAlone(t *testing.T) {
	for _, which := range []string{"page", "code"} {
		t.Run(which, func(t *testing.T) {
			b, store, f := newLoginBroker(t)
			in, _, page, code := loginPaste(t, b, f)
			paste := page
			if which == "code" {
				paste = code
			}
			if err := in.Finish(context.Background(), paste); err != nil {
				t.Fatal(err)
			}
			if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedIn {
				t.Fatal("not signed in")
			}
		})
	}
}

func TestLoginRefusesOtherCodes(t *testing.T) {
	b, store, f := newLoginBroker(t)
	first, shown, _, code := loginPaste(t, b, f)
	second, err := b.Begin(context.Background(), "u1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	// The first sign-in's code, with its state: refused before AWS sees it.
	if err := second.Finish(context.Background(), shown); !errors.Is(err, ErrOtherSignIn) {
		t.Fatalf("other sign-in: %v", err)
	}
	// Without the state, AWS refuses it: the PKCE verifier doesn't match.
	if err := second.Finish(context.Background(), code); !errors.Is(err, ErrRefused) {
		t.Fatalf("other verifier: %v", err)
	}
	for _, junk := range []string{"", "   ", "ünïcode", "https://x/?state=nope", strings.Repeat("a", 20000)} {
		if err := first.Finish(context.Background(), junk); !errors.Is(err, ErrBadCode) {
			t.Errorf("%.20q: %v", junk, err)
		}
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Login != nil {
		t.Fatal("stored")
	}
	// A code works once.
	if err := first.Finish(context.Background(), shown); err != nil {
		t.Fatal(err)
	}
	if err := first.Finish(context.Background(), shown); !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("used twice: %v", err)
	}
}

func TestLoginFailuresSayWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(*ssotest.Fake)
		want error
	}{
		"no permission": {func(f *ssotest.Fake) { f.LoginNoPermission = true }, ErrNoPermission},
		"refused":       {func(f *ssotest.Fake) { f.LoginRefuse = true }, ErrRefused},
	} {
		t.Run(name, func(t *testing.T) {
			b, store, f := newLoginBroker(t)
			in, shown, _, _ := loginPaste(t, b, f)
			tc.set(f)
			err := in.Finish(context.Background(), shown)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
			noLeak(t, err, shown)
			if st, _ := store.LoadSSO("u1", "a1"); st.Login != nil {
				t.Fatal("stored")
			}
		})
	}
}

func TestLoginCredentialsAreRenewedWithANewRefreshToken(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	old := st.Login.RefreshToken
	b.now = func() time.Time { return time.Now().Add(13 * time.Minute) }
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	st, _ = store.LoadSSO("u1", "a1")
	if f.Count("login:refresh") != 1 || st.Login.RefreshToken == old || st.CheckedAt.IsZero() {
		t.Fatalf("refreshes %d, token changed %v", f.Count("login:refresh"), st.Login.RefreshToken != old)
	}
	// The old refresh token no longer works; the new one (saved) does.
	stale := *st.Login
	stale.RefreshToken = old
	if _, err := b.Client.RefreshLogin(context.Background(), ssotest.Region, stale); status(err) != 400 {
		t.Fatalf("old refresh token: %v", err)
	}
	st, _ = store.LoadSSO("u1", "a1")
	if _, err := b.Client.RefreshLogin(context.Background(), ssotest.Region, *st.Login); err != nil {
		t.Fatal(err)
	}
}

func TestLoginRevokedCredentialsAreRenewedOnce(t *testing.T) {
	b, _, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	f.RevokeLogin()
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if f.Count("login:refresh") != 1 || f.Count("sts") != 2 {
		t.Fatalf("refresh %d, sts %d", f.Count("login:refresh"), f.Count("sts"))
	}
}

func TestLoginEndedNeedsSignIn(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	secrets := []string{st.Login.RefreshToken, st.Login.Creds.SecretAccessKey, st.Login.Creds.SessionToken}
	var mu sync.Mutex
	var ended []string
	done := make(chan struct{}, 4)
	b.OnEnded = func(uid, id string) {
		mu.Lock()
		ended = append(ended, uid+"/"+id)
		mu.Unlock()
		done <- struct{}{}
	}
	f.LoginEnded = true
	b.now = func() time.Time { return time.Now().Add(14 * time.Minute) }
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if !errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	noLeak(t, err, secrets...)
	<-done
	st, _ = store.LoadSSO("u1", "a1")
	if st.Status() != StatusEnded || st.Login != nil || st.NotifiedAt.IsZero() {
		t.Fatalf("state: %+v", st)
	}
	if st.LengthSec != 0 {
		t.Errorf("a sign-in Collie didn't see good lately says nothing about its length: %d", st.LengthSec)
	}
	b.Remind("u1", "a1") // already told
	calls := f.Count("login:refresh") + f.Count("sts")
	if _, err := b.Credentials(context.Background(), "u1", "a1"); !errors.Is(err, ErrSignIn) {
		t.Fatalf("again: %v", err)
	}
	if f.Count("login:refresh")+f.Count("sts") != calls {
		t.Error("an ended sign-in should not call AWS")
	}
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if len(ended) != 1 {
		t.Errorf("OnEnded: %v", ended)
	}
	mu.Unlock()
	// Signing in again brings it back.
	f.LoginEnded = false
	b.now = nil
	loginSignIn(t, b, f)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); !st.NotifiedAt.IsZero() || !st.EndedAt.IsZero() {
		t.Fatal("a new sign-in starts afresh")
	}
}

func TestLoginRoleRefusedSaysWhatAWSSaid(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	f.ExternalID = "needs-this"
	_, err := b.Credentials(context.Background(), "u1", "a1")
	const said = "AccessDenied: User: arn:aws:iam::123456789012:user/alice is not authorized to perform: sts:AssumeRole on resource: " + ssotest.RoleARN
	if !errors.Is(err, ErrRole) || !strings.Contains(err.Error(), ssotest.RoleARN) || Detail(err) != said {
		t.Fatalf("got %v (%q)", err, Detail(err))
	}
	st, _ := store.LoadSSO("u1", "a1")
	noLeak(t, err, st.Login.Creds.SessionToken, st.Login.Creds.SecretAccessKey, st.Login.RefreshToken)
	if st.Status() != StatusSignedIn || st.RoleError != said {
		t.Fatalf("status %s, role error %q", st.Status(), st.RoleError)
	}
	st.ExternalID = "needs-this"
	_ = store.SaveSSO("u1", "a1", st)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.RoleError != "" {
		t.Fatalf("still %q", st.RoleError)
	}
}

// A trust policy that requires sts:RoleSessionName = ${aws:username}, as
// the role in the first real test did.
func TestLoginSessionNameTheTrustPolicyAsksFor(t *testing.T) {
	b, store, f := newLoginBroker(t)
	f.SessionNameMustBe = "alice"
	st := store.m["u1/a1"]
	st.SessionName = "someone-else"
	store.m["u1/a1"] = st
	loginSignIn(t, b, f)
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if !errors.Is(err, ErrRole) || !strings.HasPrefix(Detail(err), "AccessDenied: User: arn:aws:iam::123456789012:user/alice is not authorized") {
		t.Fatalf("got %v", err)
	}
	st, _ = store.LoadSSO("u1", "a1")
	if st.RoleSession != "someone-else" || st.RoleError == "" {
		t.Fatalf("the name that was sent: %q (%q)", st.RoleSession, st.RoleError)
	}
	// Left empty: the IAM user's name, which the trust policy takes.
	st.SessionName = ""
	_ = store.SaveSSO("u1", "a1", st)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.RoleSession != "" || st.RoleError != "" {
		t.Fatalf("still %q %q", st.RoleSession, st.RoleError)
	}
}

func TestIAMUserName(t *testing.T) {
	for in, want := range map[string]string{
		"arn:aws:iam::123456789012:user/alice":               "alice",
		"arn:aws:iam::123456789012:user/teams/dev/bob.s@x":   "bob.s@x",
		"arn:aws-us-gov:iam::123456789012:user/carol":        "carol",
		"arn:aws:iam::123456789012:user/x":                   "", // a session name is 2 characters at least
		"arn:aws:sts::123456789012:assumed-role/Admin/alice": "",
		"arn:aws:iam::123456789012:role/alice":               "",
		"arn:aws:iam::123456789012:root":                     "",
		"alice":                                              "",
		"":                                                   "",
	} {
		if got := iamUserName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestLoginOtherSTSErrors(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	token := st.Login.Creds.SessionToken

	// A request AWS finds wrong: its message as it is.
	f.STSFault = ssotest.STSFault{Status: 400, Code: "ValidationError", Message: "1 validation error detected: Value 'x' at 'roleSessionName' failed to satisfy constraint"}
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if !errors.Is(err, ErrRole) || Detail(err) != "ValidationError: "+f.STSFault.Message || strings.Contains(err.Error(), "trust policy") {
		t.Fatalf("validation: %v", err)
	}
	// Throttled: try again later, not the role's doing.
	f.STSFault = ssotest.STSFault{Status: 400, Code: "Throttling", Message: "Rate exceeded"}
	if _, err := b.Credentials(context.Background(), "u1", "a1"); errors.Is(err, ErrRole) || err == nil {
		t.Fatalf("throttled: %v", err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); !strings.HasPrefix(st.RoleError, "ValidationError") {
		t.Fatalf("role error %q", st.RoleError)
	}
	// SignatureDoesNotMatch spells out the request, session token and all.
	f.STSFault = ssotest.STSFault{Status: 403, Code: "SignatureDoesNotMatch",
		Message: "The request signature we calculated does not match. The Canonical String for this request should have been 'x-amz-security-token:{token}'\n\nThe String-to-Sign should have been '…'"}
	_, err = b.Credentials(context.Background(), "u1", "a1")
	st, _ = store.LoadSSO("u1", "a1")
	if err == nil || errors.Is(err, ErrRole) || !strings.Contains(err.Error(), "clock") {
		t.Fatalf("signature: %v", err)
	}
	noLeak(t, err, token, st.Login.Creds.SessionToken)
	// And a token anywhere else in a message is taken out.
	f.STSFault = ssotest.STSFault{Status: 403, Code: "AccessDenied", Message: "token {token} refused"}
	_, err = b.Credentials(context.Background(), "u1", "a1")
	st, _ = store.LoadSSO("u1", "a1")
	if Detail(err) != "AccessDenied: token [redacted] refused" || st.RoleError != Detail(err) {
		t.Fatalf("redacted: %v / %q", err, st.RoleError)
	}
}

func TestLoginAssumesTheRoleInTheBedrockRegion(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	st.BedrockRegion = "us-west-2"
	_ = store.SaveSSO("u1", "a1", st)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	// Not in another partition: the role is in aws's.
	b.Forget("u1", "a1")
	st, _ = store.LoadSSO("u1", "a1")
	st.BedrockRegion = "cn-north-1"
	_ = store.SaveSSO("u1", "a1", st)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if len(f.STSRegions) != 2 || f.STSRegions[0] != "us-west-2" || f.STSRegions[1] != ssotest.Region {
		t.Fatalf("regions %v", f.STSRegions)
	}
}

func TestCleanMessage(t *testing.T) {
	long := strings.Repeat("ab ", 400)
	for in, want := range map[string]string{
		"User: x\n\tis not\x00 authorized":  "User: x is not authorized",
		"key AKIDEXAMPLE1 and SECRETxyz123": "key [redacted] and [redacted]",
		"bad\u0085sig":                      "bad sig",
		long:                                strings.Repeat("ab ", 200)[:maxMessage] + "…",
	} {
		if got := cleanMessage(in, "AKIDEXAMPLE1", "SECRETxyz123", "short"); got != want {
			t.Errorf("%.30q: %q", in, got)
		}
	}
}

func TestLoginAsARoleSessionChainsForAnHour(t *testing.T) {
	b, store, f := newLoginBroker(t)
	f.Identity = "arn:aws:sts::123456789012:assumed-role/Admin/alice"
	loginSignIn(t, b, f)
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	if f.Sessions[0] != "collie-tom" {
		t.Errorf("a role has no user name: %q", f.Sessions[0])
	}
	st, _ := store.LoadSSO("u1", "a1")
	if !st.EndsAt().IsZero() {
		t.Error("a role session's sign-in length isn't known until one ends")
	}
}

func TestLoginAWSDownIsNotTheEnd(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	f.LoginDown = true
	// Its own credentials are still good: the role is assumed with them.
	b.now = func() time.Time { return time.Now().Add(12*time.Minute + 30*time.Second) }
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err != nil {
		t.Fatal(err)
	}
	b.Forget("u1", "a1")
	b.now = func() time.Time { return time.Now().Add(20 * time.Minute) }
	_, err := b.Credentials(context.Background(), "u1", "a1")
	if err == nil || errors.Is(err, ErrSignIn) {
		t.Fatalf("got %v", err)
	}
	f.LoginDown, f.STSDown = false, true
	if _, err := b.Credentials(context.Background(), "u1", "a1"); err == nil || errors.Is(err, ErrSignIn) || errors.Is(err, ErrRole) {
		t.Fatalf("sts down: %v", err)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedIn {
		t.Fatalf("status %s", st.Status())
	}
}

func TestLoginSettingsChangedDuringSignIn(t *testing.T) {
	b, store, f := newLoginBroker(t)
	in, shown, _, _ := loginPaste(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	st.SignInRegion = "us-west-2"
	_ = store.SaveSSO("u1", "a1", st)
	if err := in.Finish(context.Background(), shown); err == nil {
		t.Fatal("a sign-in for the old region must not be stored")
	}
}

func TestCheckLearnsTheLengthThenWarnsBeforeTheEnd(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	start := st.SignedInAt
	warned := make(chan time.Time, 4)
	ended := make(chan string, 4)
	b.OnEnding = func(uid, id string, at time.Time) { warned <- at }
	b.OnEnded = func(uid, id string) { ended <- uid + "/" + id }
	at := func(d time.Duration) { b.now = func() time.Time { return start.Add(d) } }
	noWarning := func(why string) {
		t.Helper()
		select {
		case got := <-warned:
			t.Fatalf("%s: warned about %v", why, got)
		case <-time.After(20 * time.Millisecond):
		}
	}

	// A first sign-in: its length isn't known, so no end and no warning.
	for _, d := range []time.Duration{10 * time.Hour, 11*time.Hour + 5*time.Minute, 11*time.Hour + 50*time.Minute} {
		at(d)
		b.CheckAll(context.Background()) // renews
		if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusSignedIn || !st.EndsAt().IsZero() || !st.WarnedAt.IsZero() {
			t.Fatalf("at %v: status %s, expected end %v, warned %v", d, st.Status(), st.EndsAt(), st.WarnedAt)
		}
	}
	noWarning("a first sign-in")
	// It ends: Collie finds out at its next check, not when an agent asks.
	f.LoginEnded = true
	at(12*time.Hour + 2*time.Minute)
	b.CheckAll(context.Background())
	if got := <-ended; got != "u1/a1" {
		t.Fatal(got)
	}
	st, _ = store.LoadSSO("u1", "a1")
	if st.Status() != StatusEnded || st.LengthSec != int64((11*time.Hour+50*time.Minute)/time.Second) {
		t.Fatalf("status %s, learned %ds", st.Status(), st.LengthSec)
	}

	// The next sign-in is expected to last as long, and its owner hears
	// an hour before.
	f.LoginEnded = false
	b.now = nil
	loginSignIn(t, b, f)
	st, _ = store.LoadSSO("u1", "a1")
	start = st.SignedInAt
	if st.EndsAt().Sub(start) != 11*time.Hour+50*time.Minute {
		t.Fatalf("expected end %v", st.EndsAt().Sub(start))
	}
	at(10*time.Hour + 45*time.Minute)
	b.CheckAll(context.Background())
	noWarning("too early")
	at(10*time.Hour + 55*time.Minute)
	b.CheckAll(context.Background())
	if got := <-warned; !got.Equal(start.Add(11*time.Hour + 50*time.Minute)) {
		t.Fatalf("warned about %v", got)
	}
	at(11*time.Hour + 30*time.Minute)
	b.CheckAll(context.Background()) // renews; no second warning
	noWarning("warned twice")
}

func TestCheckDropsAnExpectedEndThatPassed(t *testing.T) {
	b, store, f := newLoginBroker(t)
	loginSignIn(t, b, f)
	st, _ := store.LoadSSO("u1", "a1")
	st.LengthSec = int64(12 * time.Hour / time.Second) // learned from the last one
	_ = store.SaveSSO("u1", "a1", st)
	start := st.SignedInAt
	b.now = func() time.Time { return start.Add(12*time.Hour + 15*time.Minute) }
	b.CheckAll(context.Background()) // renews fine: it lasts longer
	st, _ = store.LoadSSO("u1", "a1")
	if st.Status() != StatusSignedIn || st.LengthSec != -1 || !st.EndsAt().IsZero() || !st.WarnedAt.IsZero() {
		t.Fatalf("status %s, length %d, warned %v", st.Status(), st.LengthSec, st.WarnedAt)
	}
}

func TestCheckFindsAnEndedSSOSignIn(t *testing.T) {
	b, store, f := newTestBroker(t)
	f.AccessTTL = 10 * time.Minute
	signIn(t, b)
	ended := make(chan string, 2)
	b.OnEnded = func(uid, id string) { ended <- uid + "/" + id }
	f.RefreshEnded = true
	b.CheckAll(context.Background()) // its access token still works: not yet
	b.now = func() time.Time { return time.Now().Add(9*time.Minute + 30*time.Second) }
	b.CheckAll(context.Background())
	if got := <-ended; got != "u1/a1" {
		t.Fatal(got)
	}
	if st, _ := store.LoadSSO("u1", "a1"); st.Status() != StatusEnded {
		t.Fatal(st.Status())
	}
}

func TestRemindTellsOnceUntilTheNextSignIn(t *testing.T) {
	b, _, f := newLoginBroker(t)
	told := make(chan string, 4)
	b.OnEnded = func(uid, id string) { told <- id }
	b.Remind("u1", "a1")
	b.Remind("u1", "a1")
	b.Remind("u1", "nope")
	<-told
	select {
	case <-told:
		t.Fatal("told twice")
	case <-time.After(20 * time.Millisecond):
	}
	loginSignIn(t, b, f)
	b.Remind("u1", "a1") // signed in: nothing to tell
	f.LoginEnded = true
	b.now = func() time.Time { return time.Now().Add(14 * time.Minute) }
	_, _ = b.Credentials(context.Background(), "u1", "a1")
	<-told
}

func TestParseLoginCode(t *testing.T) {
	const state, code = "abc123", "XYZ-123_abc.defghijk"
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for in, want := range map[string]string{
		b64("some=stuff&state=abc123&code=" + code):                                                       code,
		strings.TrimRight(b64("state=abc123&code="+code+"x"), "="):                                        code + "x", // no padding
		"https://eu-west-1.signin.aws.amazon.com/v1/sessions/confirmation?code=" + code + "&state=abc123": code,
		"https://eu-west-1.signin.aws.amazon.com/v1/sessions/confirmation?code=" + code:                   code,
		"  " + code + "  ": code,
	} {
		got, err := ParseLoginCode(in, state)
		if err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if _, err := ParseLoginCode(b64("state=other&code="+code), state); !errors.Is(err, ErrOtherSignIn) {
		t.Errorf("other state: %v", err)
	}
	for _, bad := range []string{"", "https://x/?nothing=1", "ünïcode", "https://x/?code=a%20b", "XYZ", b64("state=abc123&code=XYZ")} {
		if _, err := ParseLoginCode(bad, state); !errors.Is(err, ErrBadCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestLoginConfigNormalize(t *testing.T) {
	c, err := Config{Method: "login", SignInRegion: " us-east-1 ", RoleARN: " arn:aws:iam::123456789012:role/path/Bedrock.User ",
		ExternalID: "ext-1", SessionName: "me@corp", StartURL: "https://ignored"}.Normalize()
	if err != nil || c.SignInRegion != "us-east-1" || c.RoleARN != "arn:aws:iam::123456789012:role/path/Bedrock.User" || c.StartURL != "" ||
		c.RoleAccount() != "123456789012" {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []Config{
		{Method: "login", SignInRegion: "cn-north-1", RoleARN: ssotest.RoleARN},
		{Method: "login", SignInRegion: "us-gov-west-1", RoleARN: ssotest.RoleARN},
		{Method: "login", SignInRegion: "evil.com/x", RoleARN: ssotest.RoleARN},
		{Method: "login", SignInRegion: "us-east-1", RoleARN: "arn:aws:iam::123456789012:user/alice"},
		{Method: "login", SignInRegion: "us-east-1", RoleARN: "arn:aws-cn:iam::123456789012:role/R"},
		{Method: "login", SignInRegion: "us-east-1", RoleARN: "BedrockUser"},
		{Method: "login", SignInRegion: "us-east-1", RoleARN: ssotest.RoleARN, ExternalID: "a b"},
		{Method: "login", SignInRegion: "us-east-1", RoleARN: ssotest.RoleARN, SessionName: "x"},
		{Method: "magic"},
	} {
		if _, err := bad.Normalize(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	sso, _ := testConfig.Normalize()
	if sso.Method != MethodSSO || (Config{StartURL: sso.StartURL, Region: sso.Region}).SignInKey() != sso.SignInKey() {
		t.Error("an SSO account stored before methods existed keeps its sign-in")
	}
	if c.SignInKey() == (Config{Method: "login", SignInRegion: "us-west-2"}).SignInKey() {
		t.Error("another sign-in region needs a new sign-in")
	}
}

func TestRoleSessionName(t *testing.T) {
	for in, want := range map[string]string{
		"alice":                 "collie-alice",
		"Bob Smith/ü":           "collie-Bob_Smith__",
		strings.Repeat("x", 99): "collie-" + strings.Repeat("x", 57),
	} {
		if got := RoleSessionName(in); got != want || !sessionNameRe.MatchString(got) {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// The signature AWS's SDK for Go (v1.49.0) makes for the same request.
func TestSignV4MatchesTheSDK(t *testing.T) {
	body := []byte("Action=AssumeRole&DurationSeconds=3600&ExternalId=ext-1%2B2&RoleArn=arn%3Aaws%3Aiam%3A%3A123456789012%3Arole%2FBedrockUser&RoleSessionName=collie-alice&Version=2011-06-15")
	req, _ := http.NewRequest(http.MethodPost, "https://sts.us-east-1.amazonaws.com/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	signV4(req, body, Credentials{AccessKeyID: "ASIAEXAMPLE000000001", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		SessionToken: "IQoJb3JpZ2luX2VjEXAMPLETOKEN+/="}, "us-east-1", "sts", time.Date(2026, 12, 3, 4, 5, 6, 0, time.UTC))
	const want = "AWS4-HMAC-SHA256 Credential=ASIAEXAMPLE000000001/20261203/us-east-1/sts/aws4_request, " +
		"SignedHeaders=content-type;host;x-amz-date;x-amz-security-token, Signature=a78ec948749f188e91727abb7d691f3da91710c474e2334910b486298a6f9723"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestDefaultLoginEndpoints(t *testing.T) {
	c := &Client{}
	if c.base("signin", "us-east-1") != "https://us-east-1.signin.aws.amazon.com" || c.base("sts", "eu-west-1") != "https://sts.eu-west-1.amazonaws.com" {
		t.Fatal(c.base("signin", "us-east-1"), c.base("sts", "eu-west-1"))
	}
	req, err := c.StartLogin("us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://us-east-1.signin.aws.amazon.com/v1/authorize?", "client_id=arn%3Aaws%3Asignin%3A%3A%3Adevtools%2Fcross-device",
		"redirect_uri=https%3A%2F%2Fus-east-1.signin.aws.amazon.com%2Fv1%2Fsessions%2Fconfirmation", "code_challenge_method=SHA-256", "scope=openid"} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("%s lacks %s", req.URL, want)
		}
	}
}
