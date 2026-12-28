package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/mountcheck"
)

// RunSpec is a command to run once in a throwaway container (RunOnce).
type RunSpec struct {
	// Image is the image to run ("" = Collie's agent image). Its entrypoint
	// is not used: Cmd is run as it is.
	Image string
	Cmd   []string
	Dir   string   // working directory ("" = the image's)
	Env   []string // KEY=value
	// EnvFiles are files of KEY=value lines whose variables the container
	// gets too (Env comes after them), keeping secrets off the command line.
	EnvFiles []string
	// Mounts are folders (or files) of this machine to put in the
	// container, read-only unless Write is set. None is a link (see
	// openMounts), and Cmd runs only once the container has the very
	// folders that were there when RunOnce was called.
	Mounts []Mount
	// Network is NetNone (the default) or NetInternet: the network of a
	// project without an allowlist, behind the server's firewall.
	Network string
	// User runs Cmd as this user ("" = the image's; the user namespace
	// maps the server's user to itself either way).
	User string
	// CollieBin puts Collie's own binary in the container, at CollieBinPath
	// (as Mounts do: it checks them there).
	CollieBin bool
	// Devices are CDI devices to pass in (a project's GPU).
	Devices []string
	// Limits ("" or 0: none of its own).
	Memory string
	CPUs   string
	Pids   int
	// Timeout ends the run, removing the container (default 10 minutes).
	Timeout time.Duration
	// MaxOutput is how much of each of stdout and stderr is kept (default
	// 1 MiB); the rest is read and dropped.
	MaxOutput int
	// Stdout, if set, gets what Cmd prints on stdout, instead of
	// RunResult.Stdout.
	Stdout io.Writer
	// Stdin, if set, is Cmd's standard input.
	Stdin io.Reader
	// Name starts the container's name (default "collie-once-"); a random
	// ID follows. Labels are added to collie.once (see RemoveLeftoverRuns).
	Name   string
	Labels map[string]string
}

// Mount is a folder or file put in a throwaway container.
type Mount struct {
	Src, Dst string
	Write    bool
}

// Networks of a throwaway container.
const (
	NetNone     = "none"
	NetInternet = "internet"
)

// RunResult is how a RunOnce went.
type RunResult struct {
	Exit           int // Cmd's exit code
	Stdout, Stderr string
	// Truncated: more output came than MaxOutput (the rest was dropped).
	Truncated bool
	Duration  time.Duration
}

const (
	defaultRunTimeout = 10 * time.Minute
	defaultRunOutput  = 1 << 20
)

// RunOnce runs sp.Cmd in a new container, removed afterwards, with no
// capabilities, no new privileges and only what sp puts in it. The error
// says why it could not run; Cmd failing is RunResult.Exit. When ctx ends
// or the timeout passes, the container is removed and the error is the
// context's, with what came out until then.
func (m *Manager) RunOnce(ctx context.Context, sp RunSpec) (RunResult, error) {
	return m.runOnce(ctx, sp, false)
}

// runOnce is RunOnce; probe lets the firewall check's own run through
// while the firewall block is on (the others on the agents' network wait
// for a check that passes, like the agents' containers).
func (m *Manager) runOnce(ctx context.Context, sp RunSpec, probe bool) (RunResult, error) {
	if !m.available {
		return RunResult{}, ErrUnavailable
	}
	if sp.Network == NetInternet && !probe {
		m.mu.Lock()
		blocked := m.blocked
		m.mu.Unlock()
		if blocked != nil {
			return RunResult{}, blocked
		}
	}
	if len(sp.Cmd) == 0 {
		return RunResult{}, errors.New("nothing to run")
	}
	if len(sp.Mounts) > 0 {
		opened, checks, err := m.openMounts(sp.Mounts)
		// Open until the run is over: nothing else is taken for them.
		defer func() {
			for _, f := range opened {
				f.Close()
			}
		}()
		if err != nil {
			return RunResult{}, err
		}
		check, err := mountcheck.Args(checks, sp.Cmd)
		if err != nil {
			return RunResult{}, err
		}
		sp.Cmd, sp.CollieBin = append([]string{CollieBinPath}, check...), true
	}
	exe := ""
	if sp.CollieBin {
		var err error
		if exe, err = os.Executable(); err != nil {
			return RunResult{}, err
		}
	}
	name := sp.Name
	if name == "" {
		name = "collie-once-"
	}
	name += model.NewID()
	args, err := m.runOnceArgs(sp, name, exe)
	if err != nil {
		return RunResult{}, err
	}
	timeout := sp.Timeout
	if timeout <= 0 {
		timeout = defaultRunTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	max := sp.MaxOutput
	if max <= 0 {
		max = defaultRunOutput
	}
	out, errb := &keepFirst{max: max}, &keepFirst{max: max}
	cmd := exec.Command(m.cfg.Podman, append(append([]string(nil), m.global...), args...)...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = out, errb, sp.Stdin
	if sp.Stdout != nil {
		cmd.Stdout = sp.Stdout
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return RunResult{}, err
	}
	done := make(chan struct{})
	var removed sync.WaitGroup
	removed.Add(1)
	go func() {
		defer removed.Done()
		select {
		case <-done:
		case <-ctx.Done():
			// Killing `podman run` would leave the container running.
			rctx, rcancel := context.WithTimeout(context.Background(), time.Minute)
			defer rcancel()
			_, _ = m.podman(rctx, "rm", "-f", "-t", "0", name)
		}
	}()
	waitErr := cmd.Wait()
	close(done)
	removed.Wait()
	res := RunResult{Stdout: out.String(), Stderr: errb.String(), Truncated: out.over || errb.over, Duration: time.Since(start)}
	if ctx.Err() != nil {
		res.Exit = -1
		return res, ctx.Err()
	}
	var ee *exec.ExitError
	switch {
	case waitErr == nil:
	case errors.As(waitErr, &ee):
		res.Exit = ee.ExitCode()
		// Podman's own failure, not Cmd's: 125, or 126/127 with its
		// "Error: " (a device it couldn't set up, a runtime failure).
		if res.Exit == 125 || (res.Exit == 126 || res.Exit == 127) && strings.HasPrefix(res.Stderr, "Error: ") {
			msg := strings.TrimSpace(res.Stderr)
			if _, why, ok := strings.Cut(msg, mountcheck.Failed); ok && len(sp.Mounts) > 0 {
				return res, fmt.Errorf("the container didn't run its command: %s", why)
			}
			if msg == "" {
				msg = waitErr.Error()
			}
			return res, fmt.Errorf("podman run: %s", msg)
		}
	default:
		return res, waitErr
	}
	return res, nil
}

// openMounts opens the mounts' sources and says what must be at each
// destination in the container. A source is never a link, nor reached
// through one within Collie's data folder, where the agents write (its own
// entries may be links: a folder an admin moved to another disk).
func (m *Manager) openMounts(mounts []Mount) ([]*os.File, []mountcheck.Mount, error) {
	var opened []*os.File
	checks := make([]mountcheck.Mount, 0, len(mounts))
	for _, mt := range mounts {
		under := ""
		if rel, err := filepath.Rel(m.cfg.DataDir, mt.Src); err == nil && within(mt.Src, m.cfg.DataDir) {
			first, _, _ := strings.Cut(rel, "/")
			under = filepath.Join(m.cfg.DataDir, first)
		}
		f, id, err := mountcheck.Open(mt.Src, under)
		if err != nil {
			return opened, nil, err
		}
		opened = append(opened, f)
		checks = append(checks, mountcheck.Mount{Dst: mt.Dst, ID: id})
	}
	return opened, checks, nil
}

func (m *Manager) runOnceArgs(sp RunSpec, name, exe string) ([]string, error) {
	image := sp.Image
	if image == "" {
		image = m.tag
	}
	args := []string{"run", "--rm", "--name", name, "--label", onceLabel + "=" + onceRun,
		"--userns=keep-id", "--cap-drop", "all", "--security-opt", "no-new-privileges", "--no-hosts",
		// Ended before Collie when memory runs out, like the agents' containers.
		"--oom-score-adj", strconv.Itoa(OOMScoreAdj)}
	keys := make([]string, 0, len(sp.Labels))
	for k := range sp.Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--label", k+"="+sp.Labels[k])
	}
	if m.selinux {
		args = append(args, "--security-opt", "label=disable")
	}
	switch sp.Network {
	case "", NetNone:
		args = append(args, "--network", "none")
	case NetInternet:
		args = append(args, pastaNetwork()...)
	default:
		return nil, fmt.Errorf("unknown network %q", sp.Network)
	}
	if sp.User != "" {
		args = append(args, "--user", sp.User)
	}
	if sp.Stdin != nil {
		args = append(args, "-i")
	}
	if sp.Memory != "" && sp.Memory != "0" {
		args = append(args, "--memory", sp.Memory, "--memory-swap", sp.Memory)
	}
	if sp.CPUs != "" && sp.CPUs != "0" {
		args = append(args, "--cpus", sp.CPUs)
	}
	if sp.Pids > 0 {
		args = append(args, "--pids-limit", fmt.Sprint(sp.Pids))
	}
	for _, d := range sp.Devices {
		if !ValidDeviceName(d) {
			return nil, fmt.Errorf("bad device %q", d)
		}
		args = append(args, "--device", d)
	}
	for _, mt := range sp.Mounts {
		if mt.Src == "" || mt.Dst == "" || strings.Contains(mt.Src+mt.Dst, ":") {
			return nil, fmt.Errorf("bad mount %q → %q", mt.Src, mt.Dst)
		}
		v := mt.Src + ":" + mt.Dst
		if !mt.Write {
			v += ":ro"
		}
		args = append(args, "-v", v)
	}
	if exe != "" {
		args = append(args, "-v", exe+":"+CollieBinPath+":ro")
	}
	for _, f := range sp.EnvFiles {
		if f == "" {
			return nil, errors.New("empty env file name")
		}
		args = append(args, "--env-file", f)
	}
	for _, e := range sp.Env {
		args = append(args, "-e", e)
	}
	if sp.Dir != "" {
		args = append(args, "-w", sp.Dir)
	}
	args = append(args, "--entrypoint", "", image)
	return append(args, sp.Cmd...), nil
}

// onceLabel marks the containers RunOnce makes, with the run of Collie
// that made them (onceRun) as its value.
const onceLabel = "collie.once"

var onceRun = model.NewID()

// RemoveLeftoverRuns removes the containers of RunOnce calls that an
// earlier run of Collie left behind (it stopped while they ran: nothing
// waits for them any more).
func (m *Manager) RemoveLeftoverRuns() {
	if !m.available {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := m.podman(ctx, "ps", "-a", "--filter", "label="+onceLabel, "--format", `{{.Names}} {{index .Labels "`+onceLabel+`"}}`)
	if err != nil {
		return
	}
	for _, l := range strings.Split(out, "\n") {
		name, run, _ := strings.Cut(strings.TrimSpace(l), " ")
		if name != "" && run != onceRun {
			_, _ = m.podman(ctx, "rm", "-f", "-t", "0", name)
		}
	}
}

// keepFirst keeps the first max bytes written to it and drops the rest.
type keepFirst struct {
	mu   sync.Mutex
	b    []byte
	max  int
	over bool
}

func (k *keepFirst) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if room := k.max - len(k.b); room < len(p) {
		k.over = true
		if room > 0 {
			k.b = append(k.b, p[:room]...)
		}
		return len(p), nil
	}
	k.b = append(k.b, p...)
	return len(p), nil
}

func (k *keepFirst) String() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return string(k.b)
}
