package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/ops"
)

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.3.0", "0.2.0", 1},
		{"v0.3.0", "0.3.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"1.0.0", "0.99.0", 1},
		{"0.3.0", "0.3.0-rc.1", 1},
		{"0.3.0-rc.2", "0.3.0-rc.1", 1},
		{"0.3.0-rc.10", "0.3.0-rc.9", 1},
		{"0.3.0-beta", "0.3.0-alpha", 1},
		{"0.3.0-4-gabc1234", "0.3.0", 1}, // built after the 0.3.0 tag
		{"0.3.1", "0.3.0-4-gabc1234", 1}, // the next release is newer still
		{"0.3.0-5-gdef5678", "0.3.0-4-gabc1234", 1},
		{"0.3.0-dirty", "0.3.0", 1},
		{"0.3.0", "dev", 1}, // anything beats an unknown build
		{"dev-abc1234", "dev", 0},
	} {
		if got := compare(parseVersion(c.a), parseVersion(c.b)); got != c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := compare(parseVersion(c.b), parseVersion(c.a)); got != -c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
	for v, rel := range map[string]bool{"0.3.0": true, "v1.2.3": true, "0.4.0-rc.1": true,
		"0.3.0-4-gabc1234": false, "0.3.0-dirty": false, "dev": false, "dev-abc1234": false} {
		if got := parseVersion(v).release(); got != rel {
			t.Errorf("release(%q) = %v, want %v", v, got, rel)
		}
	}
}

func TestSignatures(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	sums := []byte(strings.Repeat("ab", 32) + "  collie-linux-amd64\n" + strings.Repeat("cd", 32) + " *collie-linux-arm64\n")
	sig := Sign(priv, "v0.3.0", sums)

	table, err := verifySums([]ed25519.PublicKey{other, pub}, "v0.3.0", sums, sig)
	if err != nil {
		t.Fatal(err)
	}
	if table["collie-linux-amd64"] != strings.Repeat("ab", 32) || table["collie-linux-arm64"] != strings.Repeat("cd", 32) {
		t.Errorf("checksums: %v", table)
	}
	if _, err := verifySums([]ed25519.PublicKey{pub}, "v0.4.0", sums, sig); err == nil {
		t.Error("signature accepted for another tag")
	}
	tampered := append([]byte(nil), sums...)
	tampered[0] = 'f'
	if _, err := verifySums([]ed25519.PublicKey{pub}, "v0.3.0", tampered, sig); err == nil {
		t.Error("signature accepted for changed checksums")
	}
	if _, err := verifySums([]ed25519.PublicKey{other}, "v0.3.0", sums, sig); err == nil {
		t.Error("signature accepted with the wrong key")
	}
	if _, err := verifySums(nil, "v0.3.0", sums, sig); err != errNoKeys {
		t.Errorf("no keys: %v", err)
	}

	// Keys round-trip through release.pub's format.
	keys, err := ParseKeys("# comment\n\n" + b64(pub) + "\n")
	if err != nil || len(keys) != 1 || !keys[0].Equal(pub) {
		t.Errorf("ParseKeys: %v %v", keys, err)
	}
	if _, err := ParseKeys("not-a-key\n"); err == nil {
		t.Error("ParseKeys accepted garbage")
	}
	if _, err := ParsePrivateKey(b64(priv.Seed())); err != nil {
		t.Error(err)
	}
	// The shipped key file parses (it may hold no key yet).
	if _, err := ParseKeys(releasePub); err != nil {
		t.Errorf("release.pub: %v", err)
	}
}

func TestUnitFromCgroup(t *testing.T) {
	for path, want := range map[string]string{
		"/user.slice/user-1000.slice/user@1000.service/app.slice/collie.service":    "collie.service",
		"/user.slice/user-1000.slice/user@1000.service/app.slice/my-collie.service": "my-collie.service",
		"/user.slice/user-1000.slice/session-3.scope":                               "",
		"/system.slice/collie.service":                                              "",
		"/user.slice/user-1000.slice/user@1000.service":                             "",
		"/": "",
	} {
		if got := unitFromCgroup(path); got != want {
			t.Errorf("unitFromCgroup(%q) = %q, want %q", path, got, want)
		}
	}
}

// ---- the server side: check, download, verify, hand over ----

type fakeRelease struct {
	srv      *httptest.Server
	priv     ed25519.PrivateKey
	pub      ed25519.PublicKey
	tag      string
	files    map[string][]byte
	auth     atomic.Value // last Authorization header seen on the API
	listFail bool
	// newest, if set, is the latest release's tag instead (with no
	// assets): tag is then only found by its tag.
	newest string
	// fault, if set, answers requests for release files first: true
	// when it did.
	fault func(w http.ResponseWriter, name string) bool
	// tries counts the requests for the checksums, the first file each
	// try downloads.
	tries atomic.Int32
}

// newFakeRelease serves a signed release whose "binary" is a script
// printing its version.
func newFakeRelease(t *testing.T, tag string) *fakeRelease {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	f := &fakeRelease{pub: pub, priv: priv, tag: tag, files: map[string][]byte{}}
	f.files[AssetName()] = []byte("#!/bin/sh\necho " + strings.TrimPrefix(tag, "v") + "\n")
	f.resign()
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/releases/latest" && f.newest != "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": f.newest, "assets": []any{}})
			return
		}
		if r.URL.Path == "/repos/o/r/releases/latest" || r.URL.Path == "/repos/o/r/releases/tags/"+f.tag {
			f.auth.Store(r.Header.Get("Authorization"))
			var assets []map[string]any
			for name, b := range f.files {
				assets = append(assets, map[string]any{"name": name, "url": f.srv.URL + "/assets/" + name, "size": len(b)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": f.tag, "body": "notes", "html_url": "https://example/rel",
				"published_at": time.Now().Format(time.RFC3339), "assets": assets})
			return
		}
		if name, ok := strings.CutPrefix(r.URL.Path, "/assets/"); ok && r.Header.Get("Accept") == "application/octet-stream" {
			if name == assetSums {
				f.tries.Add(1)
			}
			if f.fault != nil && f.fault(w, name) {
				return
			}
			if b, ok := f.files[name]; ok {
				_, _ = w.Write(b)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRelease) resign() {
	bin := f.files[AssetName()]
	sum := sha256.Sum256(bin)
	f.files[assetSums] = []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), AssetName()))
	f.files[assetSig] = Sign(f.priv, f.tag, f.files[assetSums])
}

func newTestUpdater(t *testing.T, f *fakeRelease, launch func([]string) error) *Updater {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "collie")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.WriteFile(exe, []byte("old"), 0o755)
	return New(Config{Source: Source{Repo: "o/r", API: f.srv.URL, Keys: []ed25519.PublicKey{f.pub}},
		DataDir: filepath.Join(dir, "data"), Current: "0.2.0", Exe: exe, Unit: "collie.service", Launch: launch,
		Quiet: 50 * time.Millisecond, Poll: 10 * time.Millisecond})
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func argValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestUpdaterAppliesVerifiedRelease(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	if st := u.Status(); !st.CanApply || st.Available {
		t.Fatalf("before checking: %+v", st)
	}
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	st := u.Status()
	if !st.Available || st.Latest != "0.3.0" || st.Notes != "notes" {
		t.Fatalf("after checking: %+v", st)
	}
	if err := u.Apply(false); err != nil {
		t.Fatal(err)
	}
	var args []string
	select {
	case args = <-launched:
	case <-time.After(5 * time.Second):
		t.Fatalf("not launched: %+v", u.Status())
	}
	if args[0] != u.cfg.Exe || args[1] != "update" || args[2] != "apply" {
		t.Errorf("launch: %v", args)
	}
	staged := argValue(args, "--staged")
	sum, err := fileSHA256(staged)
	if err != nil || sum != argValue(args, "--sha256") || argValue(args, "--to") != "0.3.0" || argValue(args, "--from") != "0.2.0" {
		t.Errorf("staged %s: %s %v; args %v", staged, sum, err, args)
	}
	if st := u.Status(); st.Phase != PhaseRestarting {
		t.Errorf("phase %q", st.Phase)
	}
}

// headerTransport adds an Authorization header to every request.
type headerTransport string

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", string(h))
	return http.DefaultTransport.RoundTrip(r)
}

// Another build names its binary differently and may need its own client
// (credentials, a proxy).
func TestUpdaterUsesTheSourcesAssetAndClient(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	bin := f.files[AssetName()]
	delete(f.files, AssetName())
	f.files["other-build"] = bin
	sum := sha256.Sum256(bin)
	f.files[assetSums] = []byte(fmt.Sprintf("%s  other-build\n", hex.EncodeToString(sum[:])))
	f.files[assetSig] = Sign(f.priv, f.tag, f.files[assetSums])

	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	u.cfg.Asset = "other-build"
	u.cfg.Client = &http.Client{Transport: headerTransport("Bearer for-this-build")}
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.auth.Load().(string); got != "Bearer for-this-build" {
		t.Errorf("the API saw Authorization %q", got)
	}
	if err := u.Apply(false); err != nil {
		t.Fatal(err)
	}
	select {
	case args := <-launched:
		if staged, _ := os.ReadFile(argValue(args, "--staged")); string(staged) != string(bin) {
			t.Errorf("staged %q", staged)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("not launched: %+v", u.Status())
	}
}

func TestUpdaterRejectsBadReleases(t *testing.T) {
	cases := []struct {
		name  string
		spoil func(f *fakeRelease)
		want  string // in the error
	}{
		{"tampered binary", func(f *fakeRelease) { f.files[AssetName()] = []byte("#!/bin/sh\necho evil\n") }, "does not match the signed checksum"},
		{"wrong signer", func(f *fakeRelease) { _, f.priv, _ = ed25519.GenerateKey(rand.Reader); f.resign() }, "signing key"},
		{"unsigned", func(f *fakeRelease) { delete(f.files, assetSig) }, "is not signed"},
		{"no build for us", func(f *fakeRelease) { delete(f.files, AssetName()) }, "no build for this machine"},
		{"version mismatch", func(f *fakeRelease) { f.files[AssetName()] = []byte("#!/bin/sh\necho 0.2.9\n"); f.resign() }, `is version "0.2.9"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRelease(t, "v0.3.0")
			c.spoil(f)
			u := newTestUpdater(t, f, func([]string) error { t.Error("launched a bad release"); return nil })
			if err := u.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := u.Apply(false); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the update to fail", func() bool { st := u.Status(); return st.Phase == "" && st.Error != "" })
			if st := u.Status(); !strings.Contains(st.Error, c.want) {
				t.Errorf("error %q, want it to mention %q", st.Error, c.want)
			}
		})
	}
}

// A signed pre-release that someone marked as the latest release on GitHub
// is still not installed, by hand or automatically.
func TestUpdaterRefusesPreReleases(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0-rc.1")
	u := newTestUpdater(t, f, func([]string) error { t.Error("launched a pre-release"); return nil })
	if err := u.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	if err := u.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "pre-release") {
		t.Fatalf("check: %v", err)
	}
	u.maybeAuto()
	if st := u.Status(); st.Available || st.Phase != "" {
		t.Fatalf("status: %+v", st)
	}
	if err := u.Apply(false); err == nil {
		t.Fatal("applied a pre-release")
	}
}

func TestUpdaterDropsOldToken(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	u := newTestUpdater(t, f, nil)
	path := filepath.Join(u.dir, "settings.json")
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"auto": true, "token": "secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u2 := New(u.cfg)
	if !u2.Status().Auto {
		t.Error("lost the auto setting")
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "secret") {
		t.Errorf("settings.json still has the token: %s %v", b, err)
	}
	_ = u2.Check(t.Context())
	if got := f.auth.Load(); got != "" {
		t.Errorf("sent Authorization %q", got)
	}
}

func TestAutoUpdateWaitsUntilQuiet(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	var busy atomic.Int32
	busy.Store(1)
	u.cfg.Busy = func() int { return int(busy.Load()) }
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := u.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "waiting", func() bool { return u.Status().Phase == PhaseWaiting })
	select {
	case <-launched:
		t.Fatal("restarted while busy")
	case <-time.After(200 * time.Millisecond):
	}
	busy.Store(0)
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatalf("not launched once quiet: %+v", u.Status())
	}
}

func TestAutoUpdateCanBeCalledOff(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	u := newTestUpdater(t, f, func([]string) error { t.Error("launched"); return nil })
	u.cfg.Busy = func() int { return 1 }
	_ = u.Check(t.Context())
	_ = u.SetAuto(true)
	waitFor(t, "waiting", func() bool { return u.Status().Phase == PhaseWaiting })
	_ = u.SetAuto(false)
	waitFor(t, "called off", func() bool { st := u.Status(); return st.Phase == "" && st.Error == "" })
}

func TestUpdateNowSkipsTheWait(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	u.cfg.Busy = func() int { return 1 }
	_ = u.Check(t.Context())
	_ = u.SetAuto(true)
	waitFor(t, "waiting", func() bool { return u.Status().Phase == PhaseWaiting })
	if err := u.Apply(false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatal("Update now did not restart")
	}
}

func TestAutoUpdateSkipsDevBuildsAndFailedVersions(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	u := newTestUpdater(t, f, func([]string) error { t.Error("launched"); return nil })
	u.cfg.Current = "0.2.0-3-gabc1234"
	_ = u.Check(t.Context())
	_ = u.SetAuto(true)
	time.Sleep(100 * time.Millisecond)
	if st := u.Status(); st.Phase != "" || !st.DevBuild {
		t.Errorf("dev build: %+v", st)
	}

	u2 := newTestUpdater(t, f, func([]string) error { t.Error("launched"); return nil })
	u2.last = &Result{From: "0.2.0", To: "0.3.0", Error: "did not start"}
	_ = u2.Check(t.Context())
	_ = u2.SetAuto(true)
	time.Sleep(100 * time.Millisecond)
	if st := u2.Status(); st.Phase != "" {
		t.Errorf("retried a version that was rolled back: %+v", st)
	}
}

// An update that fails before Collie restarts (here, the apply step
// can't be started; TestAutoUpdateRetriesOnlyDownloads has the other
// ways) isn't tried again automatically at each check: each try
// downloaded the release and built its image again, and alerted admins
// again. By hand it is, and a newer release is tried.
func TestAutoUpdateDoesNotRetryAFailedRelease(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	var tries atomic.Int32
	u := newTestUpdater(t, f, func([]string) error { tries.Add(1); return errors.New("systemd-run failed") })
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := u.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	failed := func(n int32) func() bool {
		return func() bool { st := u.Status(); return tries.Load() == n && st.Phase == "" && st.Error != "" }
	}
	waitFor(t, "the automatic update to fail", failed(1))

	// The next checks: not again.
	for range 3 {
		u.periodic()
		time.Sleep(50 * time.Millisecond)
	}
	if n, st := tries.Load(), u.Status(); n != 1 || st.Phase != "" {
		t.Fatalf("tried %d times, phase %q", n, st.Phase)
	}

	// By hand, it is.
	if err := u.Apply(false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the update by hand to fail", failed(2))

	// A newer release is tried automatically.
	f.tag = "v0.3.1"
	f.files[AssetName()] = []byte("#!/bin/sh\necho 0.3.1\n")
	f.resign()
	u.periodic()
	waitFor(t, "the newer release to be tried", failed(3))
}

// Failures before the restart, by kind. A download that didn't get
// through (the release host unreachable, slow or failing) is tried again
// at the next check, without alerting admins: otherwise one network blip
// would stop automatic updates until someone acts. A failure after the
// download (the release's checksum or signature, its self-test, its image
// build, installing it, or a start that was rolled back) isn't tried
// again automatically until Collie restarts: by hand it is.
func TestAutoUpdateRetriesOnlyDownloads(t *testing.T) {
	// firstTry fails the first request for a release file with fail.
	firstTry := func(file string, fail func(w http.ResponseWriter)) func(*testing.T, *fakeRelease, *Updater) {
		return func(t *testing.T, f *fakeRelease, u *Updater) {
			var done atomic.Bool
			f.fault = func(w http.ResponseWriter, name string) bool {
				if name != file || done.Swap(true) {
					return false
				}
				fail(w)
				return true
			}
		}
	}
	status := func(code int) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { http.Error(w, "nope", code) }
	}
	transient := []struct {
		name string
		set  func(*testing.T, *fakeRelease, *Updater)
		want string // in the error
	}{
		// GitHub sends downloads to another host, which may not answer.
		{"host unreachable", firstTry(assetSums, func(w http.ResponseWriter) {
			w.Header().Set("Location", "http://"+closedAddr(t)+"/sums")
			w.WriteHeader(http.StatusFound)
		}), "connection refused"},
		{"server error", firstTry(AssetName(), status(http.StatusBadGateway)), "502"},
		{"rate limited", firstTry(assetSig, status(http.StatusTooManyRequests)), "429"},
		{"rate limited (403)", firstTry(assetSums, func(w http.ResponseWriter) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			http.Error(w, "rate limit", http.StatusForbidden)
		}), "403"},
		{"cut off", firstTry(AssetName(), func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("#!/bin/sh\n"))
		}), "unexpected EOF"},
		{"timeout", func(t *testing.T, f *fakeRelease, u *Updater) {
			u.cfg.Client = &http.Client{Timeout: 300 * time.Millisecond}
			firstTry(assetSig, func(http.ResponseWriter) { time.Sleep(time.Second) })(t, f, u)
		}, "Timeout"},
	}
	for _, c := range transient {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRelease(t, "v0.3.0")
			launched := make(chan []string, 1)
			u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
			c.set(t, f, u)
			events := watchEvents(t)
			if err := u.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			_ = u.SetAuto(true)
			waitFor(t, "the automatic update to fail", func() bool { st := u.Status(); return st.Phase == "" && st.Error != "" })
			if st := u.Status(); !st.Retry || !strings.Contains(st.Error, c.want) {
				t.Fatalf("retry %v, error %q (want it to mention %q)", st.Retry, st.Error, c.want)
			}
			if e := events(); e.Level != "warn" || e.Alert || e.Attrs["retry"] != true {
				t.Errorf("a blip alerted admins: %+v", e)
			}
			// The next check tries again, and goes ahead.
			u.periodic()
			select {
			case <-launched:
			case <-time.After(5 * time.Second):
				t.Fatalf("not tried again: %+v", u.Status())
			}
			if n := f.tries.Load(); n != 2 {
				t.Errorf("%d tries", n)
			}
		})
	}

	failsImageBuild := "#!/bin/sh\nif [ \"$1\" = --prepare-image ]; then echo 'no space left' >&2; exit 1; fi\necho 0.3.0\n"
	after := []struct {
		name   string
		set    func(*testing.T, *fakeRelease, *Updater)
		launch func(u *Updater, args []string) error
		want   string
	}{
		{"checksum", func(t *testing.T, f *fakeRelease, u *Updater) {
			f.files[AssetName()] = []byte("#!/bin/sh\necho evil\n")
		}, nil,
			"does not match the signed checksum"},
		{"signature", func(t *testing.T, f *fakeRelease, u *Updater) {
			_, f.priv, _ = ed25519.GenerateKey(rand.Reader)
			f.resign()
		}, nil,
			"signing key"},
		{"self-test", func(t *testing.T, f *fakeRelease, u *Updater) {
			f.files[AssetName()] = []byte("#!/bin/sh\necho 0.2.9\n")
			f.resign()
		}, nil, `is version "0.2.9"`},
		{"image build", func(t *testing.T, f *fakeRelease, u *Updater) {
			f.files[AssetName()] = []byte(failsImageBuild)
			f.resign()
			// Never run: the "binary" is the script above.
			u.cfg.Podman = filepath.Join(t.TempDir(), "no-podman")
		}, nil, "agent image failed"},
		{"install", nil, func(u *Updater, args []string) error {
			// The apply step gave up before stopping Collie.
			b, _ := json.Marshal(Result{From: "0.2.0", To: "0.3.0", Error: "replace the binary: read-only file system", At: time.Now().UnixMilli()})
			return os.WriteFile(filepath.Join(u.dir, "result.json"), b, 0o600)
		}, "read-only file system"},
		{"apply step", nil, func(*Updater, []string) error { return errors.New("systemd-run failed") }, "systemd-run failed"},
	}
	for _, c := range after {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRelease(t, "v0.3.0")
			var u *Updater
			u = newTestUpdater(t, f, func(args []string) error {
				if c.launch == nil {
					t.Error("launched a release that failed")
					return nil
				}
				return c.launch(u, args)
			})
			if c.set != nil {
				c.set(t, f, u)
			}
			events := watchEvents(t)
			if err := u.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			_ = u.SetAuto(true)
			waitFor(t, "the automatic update to fail", func() bool { st := u.Status(); return st.Phase == "" && st.Error != "" })
			if st := u.Status(); st.Retry || !strings.Contains(st.Error, c.want) {
				t.Fatalf("retry %v, error %q (want it to mention %q)", st.Retry, st.Error, c.want)
			}
			if e := events(); e.Level != "error" || !e.Alert {
				t.Errorf("admins weren't alerted: %+v", e)
			}
			for range 2 {
				u.periodic()
				time.Sleep(50 * time.Millisecond)
			}
			if n, st := f.tries.Load(), u.Status(); n != 1 || st.Phase != "" {
				t.Fatalf("tried %d times, phase %q", n, st.Phase)
			}
			// By hand, it is.
			if err := u.Apply(false); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the update by hand", func() bool { return f.tries.Load() == 2 && u.Status().Phase == "" })
		})
	}

	t.Run("rolled back after the restart", func(t *testing.T) {
		f := newFakeRelease(t, "v0.3.0")
		launched := make(chan []string, 1)
		u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
		u.last = &Result{From: "0.2.0", To: "0.3.0", Error: "the new version did not start; went back to 0.2.0", At: time.Now().UnixMilli()}
		_ = u.Check(t.Context())
		_ = u.SetAuto(true)
		u.periodic()
		time.Sleep(100 * time.Millisecond)
		if n, st := f.tries.Load(), u.Status(); n != 0 || st.Phase != "" {
			t.Fatalf("tried %d times, phase %q", n, st.Phase)
		}
		if err := u.Apply(false); err != nil {
			t.Fatal(err)
		}
		select {
		case <-launched:
		case <-time.After(5 * time.Second):
			t.Fatalf("not updated by hand: %+v", u.Status())
		}
	})

	// A try by hand that doesn't get through leaves a release that failed
	// otherwise to the next check: the last try decides.
	t.Run("by hand, then a blip", func(t *testing.T) {
		f := newFakeRelease(t, "v0.3.0")
		var fail atomic.Bool
		fail.Store(true)
		launched := make(chan []string, 1)
		u := newTestUpdater(t, f, func(args []string) error {
			if fail.Load() {
				return errors.New("systemd-run failed")
			}
			launched <- args
			return nil
		})
		_ = u.Check(t.Context())
		_ = u.SetAuto(true)
		waitFor(t, "the automatic update to fail", func() bool { st := u.Status(); return st.Phase == "" && st.Error != "" })
		fail.Store(false)
		firstTry(assetSums, status(http.StatusServiceUnavailable))(t, f, u)
		_ = u.Apply(false)
		waitFor(t, "the update by hand to fail", func() bool { st := u.Status(); return st.Phase == "" && st.Retry })
		u.periodic()
		select {
		case <-launched:
		case <-time.After(5 * time.Second):
			t.Fatalf("not tried again: %+v", u.Status())
		}
	})
}

// closedAddr is an address nothing listens on.
func closedAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// watchEvents records the update.failed events from now on: the returned
// func gives the last one.
func watchEvents(t *testing.T) func() ops.Event {
	var mu sync.Mutex
	var last ops.Event
	stop := ops.Subscribe(func(e ops.Event) {
		if e.Kind == "update.failed" {
			mu.Lock()
			last = e
			mu.Unlock()
		}
	})
	t.Cleanup(stop)
	return func() ops.Event {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
}

// An automatic update called off (by turning automatic updates off) didn't
// fail: turned on again, it goes ahead.
func TestCalledOffUpdateIsTriedAgain(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	var busy atomic.Int32
	busy.Store(1)
	u.cfg.Busy = func() int { return int(busy.Load()) }
	_ = u.Check(t.Context())
	_ = u.SetAuto(true)
	waitFor(t, "waiting", func() bool { return u.Status().Phase == PhaseWaiting })
	_ = u.SetAuto(false)
	waitFor(t, "called off", func() bool { st := u.Status(); return st.Phase == "" && st.Error == "" })
	busy.Store(0)
	_ = u.SetAuto(true)
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatalf("not tried again: %+v", u.Status())
	}
}

func TestLaunchFailureIsReported(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	var u *Updater
	u = newTestUpdater(t, f, func(args []string) error {
		// The apply step gives up before stopping Collie and says why.
		b, _ := json.Marshal(Result{From: "0.2.0", To: "0.3.0", Error: "disk full", At: time.Now().UnixMilli()})
		return os.WriteFile(filepath.Join(u.dir, "result.json"), b, 0o600)
	})
	_ = u.Check(t.Context())
	_ = u.Apply(false)
	waitFor(t, "the failure", func() bool { st := u.Status(); return st.Phase == "" && st.Error == "disk full" })
}

func TestCannotApplyOutsideSystemd(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	u := New(Config{Source: Source{Repo: "o/r", API: f.srv.URL, Keys: []ed25519.PublicKey{f.pub}}, DataDir: t.TempDir(), Current: "0.2.0",
		Exe: "/nonexistent/collie", Unit: "", Launch: func([]string) error { return nil }})
	if st := u.Status(); st.CanApply || st.Why == "" {
		t.Errorf("%+v", st)
	}
	_ = u.Check(t.Context())
	if err := u.Apply(false); err == nil {
		t.Error("applied outside systemd")
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestResultWrittenAfterStartIsPickedUp(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	u := newTestUpdater(t, f, nil)
	changed := make(chan struct{}, 4)
	u.OnChange = func() { changed <- struct{}{} }
	go u.watchResult(5*time.Second, 5*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	if u.Status().Last != nil {
		t.Fatal("result before any was written")
	}
	// The apply step finishes after this version started.
	_ = os.MkdirAll(u.dir, 0o700)
	b, _ := json.Marshal(Result{From: "0.1.0", To: "0.2.0", OK: true, At: time.Now().UnixMilli()})
	_ = os.WriteFile(filepath.Join(u.dir, "result.json"), b, 0o600)
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Fatal("result not picked up")
	}
	if l := u.Status().Last; l == nil || !l.OK || l.To != "0.2.0" {
		t.Errorf("last = %+v", l)
	}
}

// "In a few minutes": the restart is announced once the new version is
// ready, and comes at the announced time (or earlier, with "now").
func TestUpdateLaterAnnouncesTheRestart(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	u.cfg.Notice = 300 * time.Millisecond
	_ = u.Check(t.Context())
	start := time.Now()
	if err := u.ApplyWhen(WhenLater); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "scheduled", func() bool { return u.Status().Phase == PhaseScheduled })
	st := u.Status()
	if st.When != WhenLater || st.RestartAt < start.Add(250*time.Millisecond).UnixMilli() {
		t.Fatalf("status %+v", st)
	}
	select {
	case <-launched:
		if time.Since(start) < 250*time.Millisecond {
			t.Fatal("restarted before the announced time")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never restarted")
	}

	// Called off before the time: no restart.
	u2 := newTestUpdater(t, f, func([]string) error { t.Error("launched"); return nil })
	u2.cfg.Notice = time.Hour
	_ = u2.Check(t.Context())
	_ = u2.ApplyWhen(WhenLater)
	waitFor(t, "scheduled", func() bool { return u2.Status().Phase == PhaseScheduled })
	u2.Cancel()
	waitFor(t, "called off", func() bool { st := u2.Status(); return st.Phase == "" && st.Error == "" })

	// "Now" while it waits.
	u3 := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	u3.cfg.Notice = time.Hour
	_ = u3.Check(t.Context())
	_ = u3.ApplyWhen(WhenLater)
	waitFor(t, "scheduled", func() bool { return u3.Status().Phase == PhaseScheduled })
	_ = u3.ApplyWhen(WhenNow)
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatal("now did not restart")
	}
}

// "When quiet" by hand waits like an automatic update, with automatic
// updates off.
func TestUpdateWhenQuietByHand(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	var busy atomic.Int32
	busy.Store(1)
	u.cfg.Busy = func() int { return int(busy.Load()) }
	_ = u.Check(t.Context())
	if err := u.ApplyWhen(WhenQuiet); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "waiting", func() bool { return u.Status().Phase == PhaseWaiting })
	select {
	case <-launched:
		t.Fatal("restarted while busy")
	case <-time.After(150 * time.Millisecond):
	}
	busy.Store(0)
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatal("not launched once quiet")
	}
	if err := u.ApplyWhen("tomorrow"); err == nil {
		t.Fatal("accepted an unknown time")
	}
}

// GitHub answers 404 for a repository without releases and for one it
// won't show: the message tells them apart.
func TestNoReleaseSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		repoVisible bool
		want        string
	}{
		{true, "no release found"},
		{false, "can't see the repository o/r"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/o/r" && tc.repoVisible {
				_, _ = w.Write([]byte(`{"full_name":"o/r"}`))
				return
			}
			http.NotFound(w, r)
		}))
		_, err := newGitHub(srv.URL, "o/r", nil).latest(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("repository visible %v: %v, want %q", tc.repoVisible, err, tc.want)
		}
	}
}

// A pinned server updates to that release, not the latest, and only if it
// is newer than what runs.
func TestPinnedRelease(t *testing.T) {
	f := newFakeRelease(t, "v0.3.0")
	f.newest = "v0.4.0"
	launched := make(chan []string, 1)
	u := newTestUpdater(t, f, func(args []string) error { launched <- args; return nil })
	if err := u.Check(t.Context()); err != nil || u.Status().Latest != "0.4.0" {
		t.Fatalf("latest: %+v, %v", u.Status(), err)
	}
	u.Pin("v0.3.0")
	waitFor(t, "the pinned release", func() bool { st := u.Status(); return st.Latest == "0.3.0" && st.Pinned == "0.3.0" && st.Available })
	if err := u.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-launched:
	case <-time.After(5 * time.Second):
		t.Fatalf("not updated to the pinned release: %+v", u.Status())
	}
	if st := u.Status(); st.Latest != "0.3.0" {
		t.Fatalf("updated to %s", st.Latest)
	}

	// Older than what runs, or not there: nothing to install.
	u2 := newTestUpdater(t, f, func([]string) error { t.Error("launched"); return nil })
	u2.cfg.Current = "0.3.1"
	u2.Pin("0.3.0")
	waitFor(t, "checked", func() bool { return u2.Status().Latest == "0.3.0" })
	if st := u2.Status(); st.Available {
		t.Fatalf("an older release is offered: %+v", st)
	}
	if err := u2.Apply(false); err == nil {
		t.Fatal("applied an older release")
	}
	u2.Pin("0.9.9")
	if err := u2.Check(t.Context()); err == nil || u2.Status().Latest != "" {
		t.Fatalf("a missing release: %v, %+v", err, u2.Status())
	}
	if err := u2.Apply(false); err == nil {
		t.Fatal("applied without a release")
	}
}
