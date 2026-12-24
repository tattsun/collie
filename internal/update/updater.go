// Package update keeps Collie up to date from its signed GitHub releases.
//
// The running server checks for a newer release, downloads and verifies it,
// builds the new version's agent image and then hands over to a separate
// process (a transient systemd unit, see apply.go) that stops Collie,
// swaps the binary, starts it again and rolls back if the new version does
// not come up. By default admins are notified and update with one tap;
// optionally updates install themselves once nothing is running.
package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/ops"
)

const (
	assetSums = "SHA256SUMS"
	assetSig  = "SHA256SUMS.sig"
	maxBinary = 256 << 20
)

// AssetName is the release file with the binary for this machine.
func AssetName() string { return "collie-" + runtime.GOOS + "-" + runtime.GOARCH }

// Phases of an update in progress.
const (
	PhaseDownloading = "downloading"
	PhasePreparing   = "preparing"  // building the new version's agent image
	PhaseWaiting     = "waiting"    // waiting until nothing is running
	PhaseScheduled   = "scheduled"  // announced: restarts at Status.RestartAt
	PhaseRestarting  = "restarting" // handed over to the apply step
)

// When an update an admin starts restarts Collie (ApplyWhen).
const (
	WhenNow   = "now"   // as soon as the new version is ready
	WhenLater = "later" // Config.Notice after it is ready, announced to everyone
	WhenQuiet = "quiet" // once nothing has been busy for Config.Quiet
)

// Source is where updates come from: the releases of a GitHub repository,
// or of a server that answers the same API, signed with one of Keys.
type Source struct {
	Repo   string              // owner/name the releases come from ("" = no update checks)
	API    string              // API base URL (default https://api.github.com)
	Asset  string              // the release file with the binary (default AssetName())
	Keys   []ed25519.PublicKey // keys a release's checksums may be signed with
	Client *http.Client        // for the requests (default: a client with a 10-minute timeout)
}

func (s Source) asset() string {
	if s.Asset != "" {
		return s.Asset
	}
	return AssetName()
}

func (s Source) github() github {
	return newGitHub(s.API, s.Repo, s.Client)
}

type Config struct {
	Source
	DataDir string
	Current string // the running version
	// Podman is the podman executable when isolated projects are possible:
	// the new version's agent image is built before switching to it.
	Podman string
	// Busy counts what a restart would interrupt right now (running agents,
	// terminals in use). Automatic updates wait until it is 0.
	Busy func() int

	// Filled in from the environment by New; tests set them.
	Exe    string                    // the installed binary that gets replaced
	Unit   string                    // the systemd user unit running Collie
	Launch func(args []string) error // starts the apply step outside Collie's unit
	// NoApply, if set, is why this Collie doesn't install updates itself,
	// whatever the checks below would find.
	NoApply string

	Interval time.Duration // between checks (default 6h)
	Quiet    time.Duration // how long nothing must be busy (default 10m)
	Poll     time.Duration // how often to look (default 30s)
	// Notice is how long before the restart everyone is told, for an
	// update an admin starts "later" (default 5m).
	Notice time.Duration
}

// Status is what admins see.
type Status struct {
	Current    string  `json:"current"`
	Enabled    bool    `json:"enabled"` // update checks are on
	Repo       string  `json:"repo,omitempty"`
	Latest     string  `json:"latest,omitempty"`
	Notes      string  `json:"notes,omitempty"`
	URL        string  `json:"url,omitempty"`
	Published  int64   `json:"published,omitempty"`
	Available  bool    `json:"available"`          // Latest is newer than Current
	CanApply   bool    `json:"canApply"`           // this server can update itself
	Why        string  `json:"why,omitempty"`      // …and if not, why
	DevBuild   bool    `json:"devBuild,omitempty"` // not a release: never updated automatically
	Auto       bool    `json:"auto"`
	CheckedAt  int64   `json:"checkedAt,omitempty"`
	CheckError string  `json:"checkError,omitempty"`
	Phase      string  `json:"phase,omitempty"`
	When       string  `json:"when,omitempty"`      // the update in progress: WhenNow, WhenLater, WhenQuiet ("" automatic)
	RestartAt  int64   `json:"restartAt,omitempty"` // PhaseScheduled: when Collie restarts (unix ms)
	Error      string  `json:"error,omitempty"`
	Busy       int     `json:"busy"`
	Last       *Result `json:"last,omitempty"` // outcome of the last update
	// Pinned is the version updates go to instead of the latest (Pin).
	Pinned string `json:"pinned,omitempty"`
	// Retry: Error is a download that didn't get through (the release
	// host couldn't be reached, timed out or failed), which automatic
	// updates try again at the next check. Other failures they don't try
	// again until Collie restarts.
	Retry bool `json:"retry,omitempty"`
}

// Result is the outcome of an update, written by the apply step (or of a
// rollback by hand, `collie update --rollback`: then From is the version
// rolled back from, and To the one now running).
type Result struct {
	From     string `json:"from"`
	To       string `json:"to"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	At       int64  `json:"at"`
	Rollback bool   `json:"rollback,omitempty"`
}

type settings struct {
	Auto bool `json:"auto,omitempty"`
}

type Updater struct {
	cfg Config
	dir string
	why string // why this server cannot update itself ("" = it can)

	mu       sync.Mutex
	set      settings
	latest   *release
	checked  time.Time
	checkErr string
	phase    string
	err      string
	last     *Result
	cancel   context.CancelFunc
	now      chan struct{} // skip the wait (for a quiet moment, or the announced time)
	when     string        // of the update in progress ("" automatic)
	at       time.Time     // PhaseScheduled: when it restarts
	pin      string        // the version updates go to ("" the latest)
	// failed are the releases (tags) an update to failed before Collie
	// restarted, other than in downloading them (see transient):
	// automatic updates don't try them again while this process runs (by
	// hand, they can be).
	failed map[string]bool
	// retry: the update failed in downloading the release, and automatic
	// updates try again at the next check.
	retry bool

	// OnChange is called when the status changes.
	OnChange func()
}

func New(cfg Config) *Updater {
	if cfg.Interval <= 0 {
		cfg.Interval = 6 * time.Hour
	}
	if cfg.Quiet <= 0 {
		cfg.Quiet = 10 * time.Minute
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 30 * time.Second
	}
	if cfg.Notice <= 0 {
		cfg.Notice = 5 * time.Minute
	}
	if cfg.Exe == "" {
		if exe, err := os.Executable(); err == nil {
			cfg.Exe, _ = filepath.EvalSymlinks(exe)
		}
	}
	if cfg.Unit == "" {
		cfg.Unit = userUnit()
	}
	viaSystemd := cfg.Launch == nil
	if viaSystemd {
		cfg.Launch = systemdRun
	}
	u := &Updater{cfg: cfg, dir: filepath.Join(cfg.DataDir, "update")}
	u.why = u.cannotApply(viaSystemd)
	if cfg.NoApply != "" {
		u.why = cfg.NoApply
	}
	if b, err := os.ReadFile(filepath.Join(u.dir, "settings.json")); err == nil {
		_ = json.Unmarshal(b, &u.set)
		// Older versions could keep a GitHub token here, for when the
		// repository was private. Don't leave it lying around.
		var old struct{ Token string }
		if json.Unmarshal(b, &old) == nil && old.Token != "" {
			if err := u.saveLocked(); err != nil {
				log.Printf("update: drop the stored GitHub token: %v", err)
			}
		}
	}
	u.last = readResult(u.dir)
	return u
}

// Releases have Linux binaries, and applying one needs systemd.
const errNotLinux = "Collie updates itself on Linux only; update it from source (`git pull`, then `mise run install`)"

// cannotApply says why this server cannot replace and restart itself.
func (u *Updater) cannotApply(viaSystemd bool) string {
	if len(u.cfg.Keys) == 0 {
		return errNoKeys.Error()
	}
	if runtime.GOOS != "linux" && viaSystemd {
		return errNotLinux
	}
	if u.cfg.Unit == "" {
		return "Collie is not running as a systemd user service (install it with `mise run install`)"
	}
	if _, err := exec.LookPath("systemd-run"); err != nil && viaSystemd {
		return "systemd-run is not available"
	}
	if u.cfg.Exe == "" || !dirWritable(filepath.Dir(u.cfg.Exe)) {
		return fmt.Sprintf("the Collie binary (%s) is not in a directory Collie can write to", u.cfg.Exe)
	}
	return ""
}

func (u *Updater) changed() {
	if u.OnChange != nil {
		go u.OnChange()
	}
}

// Start checks for releases in the background (first after a minute,
// then every Interval) and installs them when automatic updates are on.
func (u *Updater) Start() {
	go u.watchResult(3*time.Minute, 2*time.Second)
	if u.cfg.Repo == "" {
		return
	}
	go func() {
		time.Sleep(time.Minute)
		for {
			u.periodic()
			time.Sleep(u.cfg.Interval)
		}
	}()
}

// watchResult picks up the outcome of the update that started this
// process: the apply step writes it only once this version has proven to
// stay up (or, after a rollback, once the previous version is back).
func (u *Updater) watchResult(window, every time.Duration) {
	for end := time.Now().Add(window); time.Now().Before(end); time.Sleep(every) {
		r := readResult(u.dir)
		u.mu.Lock()
		fresh := r != nil && (u.last == nil || *r != *u.last)
		if fresh {
			u.last = r
		}
		u.mu.Unlock()
		if fresh {
			reportResult(*r)
			u.changed()
		}
	}
}

func (u *Updater) periodic() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	err := u.Check(ctx)
	cancel()
	if err == nil {
		u.maybeAuto()
	}
}

// maybeAuto starts an automatic update if one is due.
func (u *Updater) maybeAuto() {
	u.mu.Lock()
	due := u.set.Auto && u.why == "" && u.phase == "" && u.latest != nil &&
		newer(u.latest.Tag, u.cfg.Current) && parseVersion(u.cfg.Current).release() &&
		!u.failedLocked(u.latest.Tag)
	u.mu.Unlock()
	if due {
		if err := u.Apply(true); err != nil {
			log.Printf("update: %v", err)
		}
	}
}

// failedLocked reports whether updating to tag was already tried and
// failed, before the restart (while this process runs) or after it
// (rolled back), or was rolled back by hand: automatic updates don't try
// it again. Each try downloads it and builds its agent image again, and
// tells admins it failed. A download that didn't get through doesn't
// count: the next check tries again.
func (u *Updater) failedLocked(tag string) bool {
	v := strings.TrimPrefix(tag, "v")
	return u.failed[tag] || u.last != nil && (!u.last.OK && u.last.To == v || u.last.Rollback && u.last.From == v)
}

// reportResult tells admins how the update that started this process
// went (once it is known, see watchResult).
func reportResult(r Result) {
	attrs := map[string]any{"from": r.From, "to": r.To}
	switch {
	case r.Rollback:
		ops.Emit(ops.Event{Kind: "update.rolled_back", Level: ops.Warn, Attrs: attrs,
			Text: fmt.Sprintf("Collie was rolled back by hand from %s to %s", r.From, r.To)})
	case r.OK:
		ops.Emit(ops.Event{Kind: "update.done", Attrs: attrs, Text: fmt.Sprintf("Updated Collie from %s to %s", r.From, r.To)})
	default:
		attrs["error"] = r.Error
		ops.Emit(ops.Event{Kind: "update.rolled_back", Level: ops.Error, Alert: true, Attrs: attrs,
			Text: fmt.Sprintf("The update from %s to %s failed: %s", r.From, r.To, r.Error)})
	}
}

func (u *Updater) Status() Status {
	busy := 0
	if u.cfg.Busy != nil {
		busy = u.cfg.Busy()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	st := Status{
		Current: u.cfg.Current, Enabled: u.cfg.Repo != "", Repo: u.cfg.Repo,
		CanApply: u.why == "", Why: u.why, DevBuild: !parseVersion(u.cfg.Current).release(),
		Auto: u.set.Auto, CheckError: u.checkErr,
		Phase: u.phase, Error: u.err, Retry: u.retry, Busy: busy, Last: u.last, Pinned: u.pin,
	}
	if u.phase != "" {
		st.When = u.when
	}
	if u.phase == PhaseScheduled && !u.at.IsZero() {
		st.RestartAt = u.at.UnixMilli()
	}
	if !u.checked.IsZero() {
		st.CheckedAt = u.checked.UnixMilli()
	}
	if r := u.latest; r != nil {
		st.Latest, st.Notes, st.URL = strings.TrimPrefix(r.Tag, "v"), r.Notes, r.URL
		st.Available = newer(r.Tag, u.cfg.Current)
		if !r.Published.IsZero() {
			st.Published = r.Published.UnixMilli()
		}
	}
	return st
}

// Check looks up the latest release (or the pinned one, see Pin).
func (u *Updater) Check(ctx context.Context) error {
	if u.cfg.Repo == "" {
		return errors.New("update checks are turned off")
	}
	u.mu.Lock()
	pin := u.pin
	u.mu.Unlock()
	var rel release
	var err error
	if pin != "" {
		rel, err = u.cfg.github().tagged(ctx, pin)
	} else {
		rel, err = u.cfg.github().latest(ctx)
	}
	u.mu.Lock()
	switch {
	case u.pin != pin:
		// Pinned otherwise meanwhile: that check counts.
	case err != nil:
		u.checked, u.checkErr = time.Now(), err.Error()
	default:
		u.checked, u.checkErr, u.latest = time.Now(), "", &rel
	}
	u.mu.Unlock()
	u.changed()
	return err
}

// Pin has updates go to the release of version v instead of the latest
// ("" the latest again): checks look up that release, and an automatic
// update installs it if it is newer than what runs, and never another.
// It isn't kept across restarts. For servers that are to run one version
// together, set as each starts. It checks again in the background.
func (u *Updater) Pin(v string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	u.mu.Lock()
	if u.pin == v {
		u.mu.Unlock()
		return
	}
	u.pin, u.latest = v, nil
	u.mu.Unlock()
	u.changed()
	if u.cfg.Repo != "" {
		go u.periodic()
	}
}

// SetAuto turns automatic updates on or off. Turning them off also calls
// off an automatic update that is waiting for a quiet moment.
func (u *Updater) SetAuto(on bool) error {
	u.mu.Lock()
	u.set.Auto = on
	err := u.saveLocked()
	u.mu.Unlock()
	u.changed()
	if on {
		go u.maybeAuto()
	}
	return err
}

func (u *Updater) saveLocked() error {
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(u.set, "", "  ")
	return writeFileAtomic(filepath.Join(u.dir, "settings.json"), b, 0o600)
}

// Cancel stops an update that has not restarted Collie yet.
func (u *Updater) Cancel() {
	u.mu.Lock()
	if u.cancel != nil && u.phase != PhaseRestarting {
		u.cancel()
	}
	u.mu.Unlock()
}

// Apply installs the latest release: download and verify it, build its
// agent image, then restart into it. With wait (automatic updates) the
// restart waits until nothing has been busy for a while; otherwise it
// happens as soon as the new version is ready. Calling Apply(false) while
// an update waits restarts right away.
func (u *Updater) Apply(wait bool) error {
	if wait {
		return u.apply("")
	}
	return u.apply(WhenNow)
}

// ApplyWhen is Apply for an update an admin starts: when says when it
// restarts (WhenNow, WhenLater, WhenQuiet). Asked for WhenNow while an
// update waits, it restarts right away.
func (u *Updater) ApplyWhen(when string) error {
	switch when {
	case WhenNow, WhenLater, WhenQuiet:
		return u.apply(when)
	}
	return fmt.Errorf("unknown time %q: now, later or quiet", when)
}

func (u *Updater) apply(when string) error {
	u.mu.Lock()
	switch {
	case u.why != "":
		u.mu.Unlock()
		return errors.New(u.why)
	case (u.phase == PhaseWaiting || u.phase == PhaseScheduled) && when == WhenNow:
		select {
		case u.now <- struct{}{}:
		default:
		}
		u.mu.Unlock()
		return nil
	case u.phase != "":
		u.mu.Unlock()
		return errors.New("an update is already in progress")
	case u.latest == nil || !newer(u.latest.Tag, u.cfg.Current):
		u.mu.Unlock()
		return errors.New("there is no newer release")
	}
	rel := *u.latest
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.now = cancel, make(chan struct{}, 1)
	u.phase, u.err, u.retry, u.when, u.at = PhaseDownloading, "", false, when, time.Time{}
	u.mu.Unlock()
	u.changed()

	go func() {
		err := u.run(ctx, rel, when)
		cancel()
		u.mu.Lock()
		u.cancel = nil
		if err != nil {
			u.phase, u.at = "", time.Time{}
			if !errors.Is(err, context.Canceled) {
				u.err = err.Error()
				// The last try decides: one by hand that didn't get through
				// leaves the release to the next check.
				u.retry = transient(err)
				if u.retry {
					delete(u.failed, rel.Tag)
				} else {
					if u.failed == nil {
						u.failed = map[string]bool{}
					}
					u.failed[rel.Tag] = true
				}
				e := ops.Event{Kind: "update.failed", Level: ops.Error, Alert: true,
					Attrs: map[string]any{"from": u.cfg.Current, "to": strings.TrimPrefix(rel.Tag, "v"), "error": err.Error()},
					Text:  fmt.Sprintf("The update to %s failed before Collie restarted: %v", rel.Tag, err)}
				if u.retry {
					// Not worth a push: it may well pass by the next check.
					e.Level, e.Alert, e.Attrs["retry"] = ops.Warn, false, true
					e.Text = fmt.Sprintf("The update to %s could not be downloaded: %v. Automatic updates try again at the next check.", rel.Tag, err)
				}
				ops.Emit(e)
			}
		}
		// On success the phase stays "restarting" until this process stops.
		u.mu.Unlock()
		u.changed()
	}()
	return nil
}

func (u *Updater) setPhase(p string) {
	u.mu.Lock()
	u.phase = p
	u.mu.Unlock()
	u.changed()
}

func (u *Updater) run(ctx context.Context, rel release, when string) error {
	to := strings.TrimPrefix(rel.Tag, "v")
	staged, sum, err := u.download(ctx, rel)
	if err != nil {
		return err
	}
	if err := selfTest(ctx, staged, to); err != nil {
		return err
	}
	if u.cfg.Podman != "" {
		u.setPhase(PhasePreparing)
		if err := u.prepareImage(ctx, staged); err != nil {
			return err
		}
	}
	switch when {
	case "", WhenQuiet:
		u.setPhase(PhaseWaiting)
		if err := u.waitQuiet(ctx, when == ""); err != nil {
			return err
		}
	case WhenLater:
		at := time.Now().Add(u.cfg.Notice)
		u.mu.Lock()
		u.phase, u.at = PhaseScheduled, at
		now := u.now
		u.mu.Unlock()
		u.changed()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-now:
		case <-time.After(time.Until(at)):
		}
	}
	u.setPhase(PhaseRestarting)
	launched := time.Now()
	log.Printf("updating collie %s → %s", u.cfg.Current, to)
	err = u.cfg.Launch([]string{u.cfg.Exe, "update", "apply",
		"--data", u.cfg.DataDir, "--exe", u.cfg.Exe, "--unit", u.cfg.Unit,
		"--staged", staged, "--sha256", sum, "--from", u.cfg.Current, "--to", to})
	if err != nil {
		return fmt.Errorf("start the update: %w", err)
	}
	// Normally this process is stopped within seconds. If it is still here,
	// the apply step gave up before stopping it.
	deadline := time.After(3 * time.Minute)
	every := min(2*time.Second, u.cfg.Poll)
	for {
		select {
		case <-deadline:
			return errors.New("the update did not go ahead (see `journalctl --user -u 'collie-update-*'`)")
		case <-time.After(every):
		}
		if r := readResult(u.dir); r != nil && r.To == to && r.At >= launched.UnixMilli() && !r.OK {
			u.mu.Lock()
			u.last = r
			u.mu.Unlock()
			return errors.New(r.Error)
		}
	}
}

// download fetches the binary for this machine into update/staged/ and
// checks it against the release's signed checksums.
func (u *Updater) download(ctx context.Context, rel release) (path, sum string, err error) {
	gh := u.cfg.github()
	name := u.cfg.asset()
	bin, ok := rel.assets[name]
	if !ok {
		return "", "", fmt.Errorf("release %s has no build for this machine (%s)", rel.Tag, name)
	}
	sumsA, ok1 := rel.assets[assetSums]
	sigA, ok2 := rel.assets[assetSig]
	if !ok1 || !ok2 {
		return "", "", fmt.Errorf("release %s is not signed (%s / %s missing)", rel.Tag, assetSums, assetSig)
	}
	sums, err := gh.get(ctx, sumsA, 1<<20)
	if err != nil {
		return "", "", err
	}
	sig, err := gh.get(ctx, sigA, 4<<10)
	if err != nil {
		return "", "", err
	}
	table, err := verifySums(u.cfg.Keys, rel.Tag, sums, sig)
	if err != nil {
		return "", "", err
	}
	want, ok := table[name]
	if !ok {
		return "", "", fmt.Errorf("%s does not list %s", assetSums, name)
	}

	dir := filepath.Join(u.dir, "staged")
	_ = os.RemoveAll(dir) // an earlier, unfinished update
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	f, err := os.CreateTemp(dir, "collie-*.part")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	err = gh.fetch(ctx, bin, maxBinary, io.MultiWriter(f, h))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", "", fmt.Errorf("downloaded %s does not match the signed checksum", name)
	}
	path = filepath.Join(dir, "collie-"+strings.TrimPrefix(rel.Tag, "v"))
	if err := os.Chmod(f.Name(), 0o755); err != nil {
		return "", "", err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return "", "", err
	}
	return path, want, nil
}

// selfTest runs the new binary once: it must start on this machine and be
// the version the release says.
func selfTest(ctx context.Context, bin, want string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return fmt.Errorf("the new version does not run on this server: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		return fmt.Errorf("the downloaded binary is version %q, not %q", got, want)
	}
	return nil
}

// prepareImage has the new version build its agent image (if its image
// definition changed), so isolated projects work right after the restart.
func (u *Updater) prepareImage(ctx context.Context, bin string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	var out tail
	cmd := exec.CommandContext(ctx, bin, "--prepare-image", "--data", u.cfg.DataDir, "--podman", u.cfg.Podman)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("building the new version's agent image failed: %v\n%s", err, out.String())
	}
	return nil
}

// waitQuiet returns once nothing has been busy for Config.Quiet, when an
// admin says "update now", or, for an automatic update (auto), with an
// error when automatic updates are turned off meanwhile.
func (u *Updater) waitQuiet(ctx context.Context, auto bool) error {
	var quietSince time.Time
	t := time.NewTicker(u.cfg.Poll)
	defer t.Stop()
	for {
		u.mu.Lock()
		on, now := u.set.Auto, u.now
		u.mu.Unlock()
		if auto && !on {
			return context.Canceled
		}
		switch {
		case u.cfg.Busy != nil && u.cfg.Busy() > 0:
			quietSince = time.Time{}
		case quietSince.IsZero():
			quietSince = time.Now()
		}
		if !quietSince.IsZero() && time.Since(quietSince) >= u.cfg.Quiet {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-now:
			return nil
		case <-t.C:
		}
	}
}

// ---- helpers ----

// userUnit returns the systemd user service this process runs in, from
// its cgroup (…/user@1000.service/app.slice/collie.service), or "".
func userUnit() string {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 || parts[0] != "0" {
			continue
		}
		return unitFromCgroup(parts[2])
	}
	return ""
}

func unitFromCgroup(path string) string {
	if !strings.Contains(path, "/user@") {
		return "" // a system service or a login session, not the user manager
	}
	last := filepath.Base(path)
	if !strings.HasSuffix(last, ".service") || strings.HasPrefix(last, "user@") {
		return ""
	}
	return last
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".collie-write-test-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// systemdRun starts the apply step as a transient user unit: outside
// Collie's own cgroup, so stopping Collie does not stop it.
func systemdRun(args []string) error {
	unit := fmt.Sprintf("collie-update-%d", time.Now().Unix())
	cmd := exec.Command("systemd-run", append([]string{"--user", "--collect", "--quiet",
		"--unit", unit, "--description", "Collie update"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func readResult(dir string) *Result {
	b, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		return nil
	}
	var r Result
	if json.Unmarshal(b, &r) != nil || r.To == "" {
		return nil
	}
	return &r
}

func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	return fsutil.WriteFile(path, b, mode)
}

// tail keeps the last few KB written to it (command output for errors).
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - 4<<10; over > 0 {
		t.b = t.b[over:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(bytes.TrimSpace(t.b))
}
