package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Every (project, user) pair gets its own container: the project's files
// are shared between the members of a group project, but each member's
// agents run with their own accounts, history and home directory.

// Name is the container of a project for a user.
func Name(projectID, userID string) string { return "collie-" + projectID + "-" + userID }

// HomeDir is the container home of a user within a project (Claude Code
// state, transcripts, misc dotfiles).
func (m *Manager) HomeDir(projectID, userID string) string {
	return filepath.Join(m.cfg.DataDir, "homes", projectID, userID)
}

// UserDir holds a user's profile, agent accounts and settings.
func (m *Manager) UserDir(userID string) string { return filepath.Join(m.cfg.DataDir, "users", userID) }

// UserEnvPath holds the user's own variables (e.g. CLAUDE_CODE_OAUTH_TOKEN).
func (m *Manager) UserEnvPath(userID string) string { return filepath.Join(m.UserDir(userID), "env") }

// WorktreeRoot is where session worktrees of a project live; it is mounted
// into the project's containers at the same path.
func (m *Manager) WorktreeRoot(projectID string) string {
	return filepath.Join(m.cfg.DataDir, "worktrees", projectID)
}

// MemoryDir is where the members of a group project shared Claude Code's
// memory before each got their own (see oldmemory.go).
func (m *Manager) MemoryDir(projectID string) string {
	return filepath.Join(m.cfg.DataDir, "projmem", projectID)
}

func projectEnvPath(dataDir, projectID string) string {
	return filepath.Join(dataDir, "homes", projectID+".env")
}

// ProjectEnvPath is a per-project env file (KEY=VALUE lines) passed to the
// project's containers, e.g. a GH_TOKEN scoped to that repository.
func (m *Manager) ProjectEnvPath(projectID string) string {
	return projectEnvPath(m.cfg.DataDir, projectID)
}

// SharedEnvPath is the env file exported in every container.
func (m *Manager) SharedEnvPath() string { return filepath.Join(m.SharedPath(), "env") }

func (m *Manager) hostsPath(projectID string) string {
	return filepath.Join(m.cfg.DataDir, "homes", projectID+".hosts")
}

func (m *Manager) lock(key string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.locks[key]
	if !ok {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	return l
}

type containerState struct {
	exists  bool
	running bool
	config  string
	network string // collie.network label ("" for the internet)
	paddock string // collie.paddock label ("" for the default paddock)
	// collie.connectors label: "on" where a paddock's member turned
	// connectors on (connectorsLabel).
	connectors string
}

func (m *Manager) inspect(ctx context.Context, name string) containerState {
	out, err := m.podman(ctx, "container", "inspect", "--format",
		`{{.State.Running}}|{{index .Config.Labels "collie.config"}}|{{index .Config.Labels "collie.network"}}|{{index .Config.Labels "collie.paddock"}}|{{index .Config.Labels "collie.connectors"}}`, name)
	if err != nil {
		return containerState{}
	}
	f := strings.Split(strings.TrimSpace(out), "|")
	st := containerState{exists: true, running: f[0] == "true"}
	if len(f) > 1 {
		st.config = f[1]
	}
	if len(f) > 2 && f[2] != "<no value>" {
		st.network = f[2]
	}
	if len(f) > 3 && f[3] != "<no value>" {
		st.paddock = f[3]
	}
	if len(f) > 4 && f[4] != "<no value>" {
		st.connectors = f[4]
	}
	return st
}

// Spec describes the container to run for a user in a project.
type Spec struct {
	Project model.Project
	UserID  string
	// SessionDirs are the working folders of the user's own sessions in
	// the project: worktrees from before move into the user's folder
	// (worktrees.go), and those Collie didn't make are mounted.
	SessionDirs []string
	// MigrateHostState copies the server user's Claude Code state for this
	// project into the home on first use; only for the user who owns that
	// state (the server's owner), never for anyone else.
	MigrateHostState bool
	// Home containers: the user's projects, mounted read-only at their paths.
	ReadOnly []string
	// The host directory holding Collie's socket for the agents' tools
	// (mounted at CollieRunDir), and Collie's own binary, which bridges an
	// agent's MCP stdio to that socket (at CollieBinPath).
	CollieRun string
	CollieBin string
	// OnSlowStart, if set, is called when creating the container takes a
	// while (see containerCreateTimeout).
	OnSlowStart func()
	// Image is the tag to run (from WaitImage); "" = the standard image.
	Image string
}

func (m *Manager) imageTag(sp Spec) string {
	if sp.Image != "" {
		return sp.Image
	}
	return m.tag
}

// Creating a container can take minutes: the first one on a new image gets
// a copy of the image's files owned by the container's ids, unless the
// kernel can map them on the fly (not when Podman itself runs in a
// container, nor on some filesystems). The other podman calls are quick.
const containerCreateTimeout = 20 * time.Minute

var slowStartAfter = 15 * time.Second // a variable for tests

// OOMScoreAdj is the containers' oom_score_adj: the kernel's OOM killer
// picks their processes first.
const OOMScoreAdj = 500

// Where a container sees Collie's socket directory and binary.
const (
	CollieRunDir  = "/run/collie"
	CollieBinPath = "/usr/local/lib/collie/collie"
)

// HoldStarts makes Ensure wait, until ReleaseStarts, before it starts
// anything: start-up moves files that containers mount (MigrateLayout,
// MigrateCodex) and stops what an earlier process left running.
func (m *Manager) HoldStarts() {
	m.mu.Lock()
	if m.held == nil {
		m.held = make(chan struct{})
	}
	m.mu.Unlock()
}

// ReleaseStarts lets Ensure start containers again.
func (m *Manager) ReleaseStarts() {
	m.mu.Lock()
	if m.held != nil {
		close(m.held)
		m.held = nil
	}
	m.mu.Unlock()
}

// Ensure starts the container, creating (or re-creating, when its
// configuration changed and recreate is allowed) it as needed. It goes by
// the project as it is now (SetNetRules' lookup), not as sp had it: sp may
// have been made before a move or a change of its network.
func (m *Manager) Ensure(sp Spec, recreate bool) error {
	for try := 0; ; try++ {
		sp.Project = m.current(sp.Project)
		pd, net := m.paddock(sp.Project.ID), networkMode(sp.Project)
		if err := m.ensure(sp, recreate); err != nil {
			return err
		}
		// The project moved to another paddock, or its network changed,
		// while its container was made (the move's or the change's stop
		// may have come before it ran): what reached in is the old
		// paddock's, or it reaches out as it no longer may, so it is made
		// again. (A change from here on stops it: those changes are made
		// first and then stop the containers.)
		if m.paddock(sp.Project.ID) == pd && networkMode(m.current(sp.Project)) == net {
			return nil
		}
		if try == 2 {
			return errors.New("the project keeps moving between paddocks or changing its network: try again")
		}
		recreate = true
	}
}

func (m *Manager) ensure(sp Spec, recreate bool) error {
	m.mu.Lock()
	held, blocked := m.held, m.blocked
	m.mu.Unlock()
	if blocked != nil {
		return blocked
	}
	if !m.available {
		return ErrUnavailable
	}
	if held != nil {
		<-held
	}
	p := sp.Project
	l := m.lock(p.ID + "/" + sp.UserID)
	l.Lock()
	defer l.Unlock()
	// A home made for another paddock is made anew first (renew.go), in
	// time of its own.
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Minute)
	err := m.settleHome(sctx, p, sp.UserID)
	scancel()
	if err != nil {
		return fmt.Errorf("make its container home anew for the paddock it is in: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := m.prepare(sp); err != nil {
		return err
	}
	withCollieBin(&sp)
	if err := m.prepareNetwork(&sp); err != nil {
		return fmt.Errorf("start the network proxy: %w", err)
	}
	args, want, _ := m.wantConfig(ctx, sp)
	name := Name(p.ID, sp.UserID)
	st := m.inspect(ctx, name)
	otherPaddock := st.exists && st.paddock != paddockLabel(m.paddock(p.ID))
	// (Whether connectors come in as args say: read once for both.)
	wantConn := ""
	if slices.Contains(args, connectorsLabel) {
		wantConn = "on"
	}
	// Connectors turned off while it was readied with them: it goes again
	// (the next start makes it anew, without).
	connGone := func() error {
		if wantConn != "" && !m.connectorsOn(p.ID, sp.UserID) {
			_, _ = m.podman(ctx, "rm", "-f", "-t", "5", name)
			return errConnectorsMeanwhile
		}
		return nil
	}
	if st.exists && (st.network != networkMode(p) || otherPaddock || st.connectors != wantConn) {
		// What the container can reach changed, or the paddock it is in
		// (and so what reaches in), or whether its agents get connectors
		// there: that can't wait until nothing uses it.
		recreate = true
	}
	if st.exists && (st.config == want || !recreate) {
		outdated := st.config != want
		noTools := outdated && !m.toolsMounted(ctx, name, sp)
		m.mu.Lock()
		m.stale[name], m.noTools[name] = outdated, noTools
		m.mu.Unlock()
		if !st.running {
			if _, err := m.podman(ctx, "start", name); err != nil {
				return err
			}
		}
		return connGone()
	}
	m.mu.Lock()
	delete(m.stale, name)
	delete(m.noTools, name)
	m.mu.Unlock()
	if st.exists {
		if _, err := m.podman(ctx, "rm", "-f", "-t", "5", name); err != nil {
			return err
		}
	}
	if otherPaddock {
		// Its agents may have written sign-ins into the home until it was
		// gone, also after the move dropped them: dropped again, now that
		// nothing of the other paddock runs. (The links stay; what the
		// agents need is put in again before they start.)
		m.dropHomeSignIns(p.ID, sp.UserID)
	}
	if p.GPU != "" && !HasGPU(p.GPU) {
		return errGPUGone(p.GPU)
	}
	m.adoptWorktrees(sp)
	full := append([]string{"run", "-d", "--label", "collie.config=" + want}, args...)
	runCtx, cancelRun := context.WithTimeout(context.Background(), containerCreateTimeout)
	defer cancelRun()
	if sp.OnSlowStart != nil {
		slow := time.AfterFunc(slowStartAfter, sp.OnSlowStart)
		defer slow.Stop()
	}
	if _, err := m.podman(runCtx, full...); err != nil {
		return err
	}
	if st.exists {
		m.background(m.PruneImages) // the old container may have held on to an old image
	}
	return connGone()
}

// withCollieBin fills in Collie's own binary, which Collie runs git in the
// container with (gitutil.Helper).
func withCollieBin(sp *Spec) {
	if sp.CollieBin == "" {
		if exe, err := os.Executable(); err == nil {
			sp.CollieBin = exe
		}
	}
}

// wantConfig is the container sp describes: its run options and the
// configuration label that tells whether a container still matches them.
// ok is false when the image's ID couldn't be read (then the label can't
// be trusted to match).
func (m *Manager) wantConfig(ctx context.Context, sp Spec) (args []string, want string, ok bool) {
	args = m.runArgs(sp, m.extraMounts(sp.Project, sp.SessionDirs))
	id := m.imageID(ctx, m.imageTag(sp))
	return args, configHash(append(args, "image-id="+id)), id != ""
}

// ApplyResult is what Apply found and did.
type ApplyResult int

const (
	Current ApplyResult = iota // the container matches, or isn't running
	Pending                    // it still runs with the older configuration
	Applied                    // it was stopped, to start anew next time
	Unknown                    // it is being started or stopped right now
)

// Apply looks at the user's running container for the project: when it
// still runs with an older configuration than sp describes (its settings
// or image changed while it was in use) and free reports that nothing in
// it is at work any more, it is stopped, so that the next agent or
// terminal gets a container that matches. free runs with the container's
// start lock held, so nothing starts in it through Ensure meanwhile.
func (m *Manager) Apply(sp Spec, free func() bool) ApplyResult {
	if !m.available {
		return Current
	}
	name := Name(sp.Project.ID, sp.UserID)
	l := m.lock(sp.Project.ID + "/" + sp.UserID)
	if !l.TryLock() {
		return Unknown
	}
	defer l.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	withCollieBin(&sp)
	_, want, ok := m.wantConfig(ctx, sp)
	st := m.inspect(ctx, name)
	res := Current
	switch {
	case !st.exists || !st.running || st.config == want:
	case !ok:
		return Unknown // the image's ID is unknown: so is whether it matches
	case !free():
		res = Pending
	default:
		if _, err := m.podman(ctx, "stop", "-t", "5", name); err != nil && m.inspect(ctx, name).running {
			log.Printf("stop %s to apply its new configuration: %v", name, err)
			res = Pending
		} else {
			res = Applied
		}
	}
	m.mu.Lock()
	m.stale[name] = res == Pending
	m.mu.Unlock()
	return res
}

// toolsMounted reports whether a container has the socket directory and
// binary for Collie's tools mounted as sp has them.
func (m *Manager) toolsMounted(ctx context.Context, name string, sp Spec) bool {
	if sp.CollieRun == "" {
		return false
	}
	out, err := m.podman(ctx, "container", "inspect", "--format", "{{json .Mounts}}", name)
	if err != nil {
		return false
	}
	var ms []struct{ Source, Destination string }
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &ms) != nil {
		return false
	}
	run, bin := false, false
	for _, x := range ms {
		run = run || (x.Destination == CollieRunDir && x.Source == sp.CollieRun)
		bin = bin || (x.Destination == CollieBinPath && x.Source == sp.CollieBin)
	}
	return run && bin
}

// extraMounts lists session directories not covered by the standard mounts.
func (m *Manager) extraMounts(p model.Project, sessionDirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range sessionDirs {
		d = filepath.Clean(d)
		if d == "" || seen[d] || within(d, p.Path) || within(d, m.WorktreeRoot(p.ID)) {
			continue
		}
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func (m *Manager) runArgs(sp Spec, extra []string) []string {
	p, uid := sp.Project, sp.UserID
	home := m.HomeDir(p.ID, uid)
	eff := m.effectiveFor(p.ID, uid)
	signIns := m.SignInsOf(p.ID, uid)
	lim := m.Limits(p)
	args := []string{
		"--name", Name(p.ID, uid),
		"--label", "collie.project=" + p.ID,
		"--label", "collie.user=" + uid,
		"--hostname", hostname(p.Name),
		"--init",
		// Run as the server user (files stay owned by it) with its own home.
		"--userns=keep-id",
		"--passwd-entry", fmt.Sprintf("%s:*:$UID:$GID::%s:/bin/bash", currentUser(), Home),
		"--cap-drop", "all",
	}
	if pd := paddockLabel(m.paddock(p.ID)); pd != "" {
		// Ensure makes a container anew when the project moved to another
		// paddock: what reaches in differs (the profile, the policy).
		args = append(args, "--label", "collie.paddock="+pd)
	}
	// Whether the user's agents get connectors there, read once for the
	// label and the policy.
	conn := m.connectorsOn(p.ID, uid)
	if conn {
		// Ensure makes it anew when connectors are turned off or on (its
		// policy differs).
		args = append(args, "--label", connectorsLabel)
	}
	if m.selinux {
		// The container shares the project's files with the host by design,
		// and SELinux would keep it from them (or relabel them for
		// containers only). Its other walls stay: the user namespace, no
		// capabilities, seccomp, the mounts.
		args = append(args, "--security-opt", "label=disable")
	}
	args = append(args, m.networkArgs(p, uid)...)
	args = append(args,
		// Our own minimal /etc/hosts: podman's would add host aliases and
		// copy the server's entries.
		"--no-hosts",
		"-v", m.hostsPath(p.ID)+":/etc/hosts:ro",
		"-e", "HOME="+Home,
		"-e", "COLLIE_PROJECT="+p.Name,
		"-v", home+":"+Home,
		// The Codex login only: CODEX_HOME is ~/.codex, per project
		// (codex.go); the login is the one for the project's paddock
		// (signins.go).
		"-v", m.codexAuthDir(signIns)+":"+codexAuthMount,
		// OpenCode's credentials, shared the same way (opencode.go).
		"-v", m.openCodeAuthDir(signIns)+":"+openCodeAuthMount,
		"-v", p.Path+":"+p.Path,
		// The user's own worktrees, at the paths they have (worktrees.go).
		"-v", m.MemberWorktrees(p.ID, uid)+":"+m.WorktreeRoot(p.ID),
		"-v", eff+":"+ProfileDir+":ro",
		// The token of the GitHub connection the user chose for the
		// project, and only that one (github.go).
		"-v", m.GitHubDir(p.ID, uid)+":"+gitHubMount+":ro",
		"-w", p.Path,
	)
	args = append(args, m.nestedArgs(p, uid)...)
	for _, d := range extra {
		args = append(args, "-v", d+":"+d)
	}
	for _, d := range sp.ReadOnly {
		args = append(args, "-v", d+":"+d+":ro")
	}
	if sp.CollieRun != "" {
		// Read-only: connecting needs no write access, and the agent can't
		// swap the socket for something else.
		args = append(args, "-v", sp.CollieRun+":"+CollieRunDir+":ro")
	}
	if sp.CollieBin != "" {
		args = append(args, "-v", sp.CollieBin+":"+CollieBinPath+":ro")
	}
	// The merged (global + personal) profile where the agents look for it.
	ro := func(src, dst string) { args = append(args, "-v", src+":"+dst+":ro") }
	ro(filepath.Join(eff, "claude", "CLAUDE.md"), Home+"/.claude/CLAUDE.md")
	ro(filepath.Join(eff, "claude", "skills"), Home+"/.claude/skills")
	ro(filepath.Join(eff, "claude", "agents"), Home+"/.claude/agents")
	ro(filepath.Join(eff, "claude", "commands"), Home+"/.claude/commands")
	ro(filepath.Join(eff, "codex", "AGENTS.md"), Home+"/.codex/AGENTS.md")
	ro(filepath.Join(eff, "codex", "skills"), Home+"/.codex/skills")
	ro(filepath.Join(eff, "gitconfig"), Home+"/.gitconfig")
	// The agents' policy (walled.go, paddock.go).
	args = append(args, m.policyMounts(m.policyWith(p, conn))...)
	// Claude Code's memory stays in the home, each member's own, in group
	// projects too (see oldmemory.go).
	if lim.Memory != "" && lim.Memory != "0" {
		args = append(args, "--memory", lim.Memory, "--memory-swap", lim.Memory)
	}
	if lim.CPUs != "" && lim.CPUs != "0" {
		args = append(args, "--cpus", lim.CPUs)
	}
	if lim.Pids > 0 {
		args = append(args, "--pids-limit", strconv.Itoa(lim.Pids))
	}
	if p.GPU != "" {
		args = append(args, "--device", p.GPU)
	}
	// When the server (or the cap on Collie's user, see setup-host.sh) runs
	// out of memory, the kernel ends a container's processes before Collie
	// itself, sshd or tailscaled. (Rootless Podman can only raise it.)
	args = append(args, "--oom-score-adj", strconv.Itoa(OOMScoreAdj))
	if tag := m.imageTag(sp); tag != m.tag {
		// A custom image runs like the standard one: as the server user
		// (keep-id alone would honor the image's USER) and Collie's command.
		args = append(args, "--user", userSpec(), "--entrypoint", "")
	}
	// No env files here: Exec passes them to every process instead.
	args = append(args, m.imageTag(sp))
	return append(args, mainCommand(p)...)
}

// envFiles lists the env files for the user's container for the project.
// Later files override earlier ones: global < user < project < the user's
// Claude account for the project, which the project's secrets can't
// override (see projectenv.go). In a paddock, the user's are the agents'
// keys from My environment and what they set for the paddock (paddock.go).
func (m *Manager) envFiles(projectID, userID string) []string {
	// Later ones win: the global environment, My environment (behind a
	// paddock's fence the agents' keys from it), the paddock's secrets,
	// the member's own variables for the paddock (which its owner's
	// secrets don't override: in the member's Home they are the member's
	// alone), the project's secrets, then the member's own account.
	own := m.ownEnvFiles(projectID, userID)
	files := []string{m.SharedEnvPath(), own[0], m.paddockSecretsFile(projectID, userID)}
	files = append(files, own[1:]...)
	files = append(files, m.projectEnvFile(projectID, userID), m.accountFile(projectID, userID))
	var out []string
	for _, f := range files {
		if f != "" && fileNonEmpty(f) {
			out = append(out, f)
		}
	}
	return out
}

// maskedFiles are the env files whose values are kept out of what others
// see of the user's work in the project: those its processes get, all of
// the project's secrets and its paddock's, My environment and the user's
// variables for every paddock (which don't reach everywhere, but may be
// pasted anywhere).
//
// It writes nothing: the files come whole, not as the copies made of them
// for the user's processes (envFiles), which would otherwise be made for
// anyone whose work is read, also someone who left the paddock's group.
func (m *Manager) maskedFiles(projectID, userID string) []string {
	files := []string{m.SharedEnvPath(), m.UserEnvPath(userID), m.PaddockSecretsPath(m.paddock(projectID)), m.ProjectEnvPath(projectID), m.accountPath(projectID, userID)}
	others, _ := filepath.Glob(filepath.Join(m.UserDir(userID), "paddocks", "*", "env"))
	var out []string
	for _, p := range append(files, others...) {
		if p != "" && fileNonEmpty(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// EnvValues lists the values the env files give the user's container for
// the project (tokens, mostly), and the tokens of all of their GitHub
// connections, to keep them out of messages that others may see: all of
// the project's secrets, those the user doesn't get too. Each also comes
// without the quotes it may be written in.
func (m *Manager) EnvValues(projectID, userID string) []string {
	var out []string
	for _, f := range m.maskedFiles(projectID, userID) {
		for _, v := range readEnv(f) {
			out = append(out, v)
			if t := strings.Trim(strings.TrimSpace(v), `"'`); t != v {
				out = append(out, t)
			}
		}
	}
	if t := m.gitHubToken(projectID, userID); t != "" {
		out = append(out, t)
	}
	if src := m.gitHubSource(); src != nil {
		out = append(out, src.Tokens(userID)...)
	}
	return out
}

// EnvPairs lists the variables (key, value) of the files EnvValues reads,
// to mask their values in what the user's agents print (see
// session.redactor).
func (m *Manager) EnvPairs(projectID, userID string) [][2]string {
	var out [][2]string
	for _, f := range m.maskedFiles(projectID, userID) {
		for k, v := range readEnv(f) {
			out = append(out, [2]string{k, v})
		}
	}
	if t := m.gitHubToken(projectID, userID); t != "" {
		out = append(out, [2]string{"GITHUB_CONNECTION_TOKEN", t})
	}
	if src := m.gitHubSource(); src != nil {
		for _, t := range src.Tokens(userID) {
			out = append(out, [2]string{"GITHUB_CONNECTION_TOKEN", t})
		}
	}
	return out
}

// HostEnv is what the env files give the user's agents, shells and clones
// in a project that runs on the host rather than in a container: the same
// KEY=VALUE lines, later files winning, to add to the server's own
// environment. A GH_TOKEN (or GITHUB_TOKEN) among them is also git's
// credential for https://github.com there, as gh's credential helper makes
// it in the containers: after the server user's own helpers, which come
// first. Unless the user's own env files have one, the GitHub connection
// they chose for the project is (gitHubEnv), ahead of a global GH_TOKEN or
// one the server itself was started with.
func (m *Manager) HostEnv(projectID, userID string) []string {
	if m.paddock(projectID) != "" {
		// Paddocks take no host-run project (Collie refuses the agents,
		// terminals and clones of one from before): what Collie still
		// runs for it on the server (git) gets nothing of the paddock's or
		// the user's, and no GitHub token, not even the server's own.
		out := make([]string, 0, len(gitHubTokenVars)+3)
		for _, k := range gitHubTokenVars {
			out = append(out, k+"=")
		}
		return append(out, gitHelpers(nil, os.Getenv("GIT_CONFIG_COUNT"), "")...)
	}
	var out []string
	for _, f := range m.envFiles(projectID, userID) {
		vals := readEnv(f)
		for _, k := range slices.Sorted(maps.Keys(vals)) {
			out = append(out, k+"="+vals[k])
		}
	}
	own, all := m.envFileVars(projectID, userID, false), m.envFileVars(projectID, userID, true)
	count := os.Getenv("GIT_CONFIG_COUNT")
	m.syncGitHub(projectID, userID)
	if !hasGitHubToken(own) {
		server := slices.Clone(all)
		for _, k := range gitHubTokenVars {
			server = append(server, k+"="+os.Getenv(k))
		}
		if gh := m.gitHubEnv(projectID, userID, own, server, m.GitHubDir(projectID, userID), count); gh != nil {
			return append(out, gh...)
		}
	}
	return append(out, gitHubCredential(all, count)...)
}

// gitHubHelper answers git's credential requests for https://github.com
// with the token in the environment.
const gitHubHelper = `!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=${GH_TOKEN:-$GITHUB_TOKEN}"; }; f`

// gitHubCredential adds gitHubHelper to git's configuration through the
// environment when env has a token (see gitCredential).
func gitHubCredential(env []string, count string) []string {
	if !hasGitHubToken(env) {
		return nil
	}
	return gitCredential(env, count, gitHubHelper)
}

// gitCredential adds helper for https://github.com to git's configuration
// through the environment (GIT_CONFIG_COUNT/KEY/VALUE, after the count
// entries the environment has already), and leaves git alone when env sets
// such entries itself.
func gitCredential(env []string, count, helper string) []string {
	return gitHelpers(env, count, helper)
}

// gitHelpers is gitCredential for several helpers, in order (an empty one
// drops the helpers git has before it).
func gitHelpers(env []string, count string, helpers ...string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_CONFIG_") {
			return nil
		}
	}
	n := 0
	if count != "" {
		var err error
		if n, err = strconv.Atoi(count); err != nil || n < 0 {
			return nil
		}
	}
	out := []string{fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+len(helpers))}
	for i, h := range helpers {
		out = append(out,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=credential.https://github.com.helper", n+i),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n+i, h))
	}
	return out
}

func fileNonEmpty(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Size() > 0
}

func configHash(args []string) string {
	h := sha256.New()
	for _, a := range args {
		h.Write([]byte(a))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func hostname(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 50 {
		s = s[:50]
	}
	if s == "" {
		s = "project"
	}
	return s
}

func currentUser() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "agent"
}

// prepare creates the host directories the container mounts.
func (m *Manager) prepare(sp Spec) error {
	p, uid := sp.Project, sp.UserID
	home := m.HomeDir(p.ID, uid)
	signIns := m.SignInsOf(p.ID, uid)
	if err := m.checkSignIns(signIns); err != nil {
		return err
	}
	codexAuth, openCodeAuth := m.codexAuthDir(signIns), m.openCodeAuthDir(signIns)
	for _, d := range []string{home, codexAuth, openCodeAuth, m.MemberWorktrees(p.ID, uid)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	if p.Nested {
		if err := m.prepareNested(p, uid); err != nil {
			return err
		}
	}
	if err := m.BuildEffective(uid); err != nil {
		return fmt.Errorf("build profile: %w", err)
	}
	if pd := m.paddock(p.ID); m.fenced(p.ID) {
		if err := m.buildEffective(uid, m.effectiveFor(p.ID, uid), true, pd); err != nil {
			return fmt.Errorf("build the profile for the paddock: %w", err)
		}
		// The Codex config Collie copied into the home may be the one of
		// where the project was before (prepareCodexIn): copy it anew.
		if err := m.PrepareCodex(p.ID, uid); err != nil {
			return fmt.Errorf("prepare Codex: %w", err)
		}
	}
	// Every one (which the container mounts is read again when its
	// arguments are made).
	if err := m.writePolicies(); err != nil {
		return fmt.Errorf("write the agents' policy: %w", err)
	}
	if err := os.MkdirAll(m.GitHubDir(p.ID, uid), 0o700); err != nil {
		return err
	}
	m.syncGitHub(p.ID, uid)
	m.repairOwnership(home)
	m.repairOwnership(codexAuth)
	m.repairOwnership(openCodeAuth)
	// Create every mount point ourselves (podman would create them as the
	// namespace's root, i.e. a subuid the agent cannot write as), and do it
	// through os.Root: the agent controls these directories and may have
	// planted symlinks.
	mk := func(dir string, dirs, files []string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		for _, d := range dirs {
			if err := root.MkdirAll(d, 0o700); err != nil {
				return fmt.Errorf("prepare %s: %w", d, err)
			}
		}
		for _, f := range files {
			if _, err := root.Lstat(f); errors.Is(err, os.ErrNotExist) {
				fh, err := root.OpenFile(f, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
				if err != nil {
					return fmt.Errorf("prepare %s: %w", f, err)
				}
				fh.Close()
			}
		}
		return nil
	}
	homeDirs := []string{".claude", ".claude/skills", ".claude/agents", ".claude/commands", ".codex", ".codex/skills", ".codex-auth", ".opencode-auth"}
	if p.Nested {
		homeDirs = append(homeDirs, strings.TrimPrefix(nestedStorageMount, Home+"/"))
	}
	if err := mk(home, homeDirs, []string{".claude/CLAUDE.md", ".gitconfig", ".codex/AGENTS.md"}); err != nil {
		return err
	}
	if err := func() error {
		root, err := os.OpenRoot(home)
		if err != nil {
			return err
		}
		defer root.Close()
		// Antigravity doesn't run in a walled Home without the internet:
		// a sign-in left from signing in there goes (antigravity.go), but
		// one being made now.
		if m.antigravityShut(p.ID) && !antigravitySigningInNow(p.ID, uid) {
			removeAntigravity(root)
		}
		// Nothing of another paddock's sign-ins is taken in (signins.go).
		return m.withSignIns(root, p.ID, uid, func(s SignIns) error {
			if err := m.linkCodexAuth(root, s); err != nil {
				return fmt.Errorf("prepare the Codex login: %w", err)
			}
			if err := m.linkOpenCodeAuth(root, s); err != nil {
				return fmt.Errorf("prepare OpenCode's credentials: %w", err)
			}
			return nil
		})
	}(); err != nil {
		return err
	}
	hosts := fmt.Sprintf("127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost ip6-loopback\n127.0.1.1\t%s\n", hostname(p.Name))
	if err := os.WriteFile(m.hostsPath(p.ID), []byte(hosts), 0o644); err != nil {
		return err
	}
	// The server user's state is of the default paddock: none of it goes
	// into a paddock (nor again into a home made anew for one, renew.go).
	if sp.MigrateHostState && m.paddock(p.ID) == "" {
		root, err := os.OpenRoot(home)
		if err != nil {
			return err
		}
		defer root.Close()
		hostHome, _ := os.UserHomeDir()
		return migrateClaudeState(p, root, sp.SessionDirs, hostHome)
	}
	return nil
}

// repairOwnership fixes a directory whose entries were created by the
// container's root (owned by a subuid): inside `podman unshare`, uid 0 is
// the server user.
func (m *Manager) repairOwnership(dir string) {
	uid := os.Getuid()
	bad := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || bad {
			return nil
		}
		if info, err := d.Info(); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != uid {
				bad = true
			}
		}
		return nil
	})
	if !bad {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// -h: change symlinks themselves, never what they point to.
	if _, err := m.podman(ctx, "unshare", "chown", "-R", "-h", "0:0", dir); err != nil {
		log.Printf("repair ownership of %s: %v", dir, err)
	}
}

// Exec returns the argv that runs command inside the user's container for
// the project (in dir, attached to stdio), and a function that signals it.
// id must be unique per running process.
func (m *Manager) Exec(projectID, userID, dir, id string, tty bool, env []string, command []string) ([]string, func(sig string)) {
	return m.exec(projectID, userID, dir, id, tty, true, env, nil, command)
}

// ExecWith is Exec (no terminal) with more env files after the user's: a
// secret only this command is to get (the Gemini API key Collie keeps for
// Antigravity, say), out of the command line other users of the server
// can see.
func (m *Manager) ExecWith(projectID, userID, dir, id string, envFiles []string, command []string) ([]string, func(sig string)) {
	return m.exec(projectID, userID, dir, id, false, true, nil, envFiles, command)
}

// ExecBare is Exec without the env files: for Collie's own work in the
// container (git for the Changes tab, say), which needs none of the user's
// tokens and may run what an agent planted in the repository.
func (m *Manager) ExecBare(projectID, userID, dir, id string, command []string) ([]string, func(sig string)) {
	return m.exec(projectID, userID, dir, id, false, false, nil, nil, command)
}

func (m *Manager) exec(projectID, userID, dir, id string, tty, envFiles bool, env, moreFiles []string, command []string) ([]string, func(sig string)) {
	argv := append([]string{m.cfg.Podman}, m.global...)
	// Where GitHub tokens from the env files may come only from the
	// paddock's secrets (gitHubShut), keep has those: every other is
	// blanked below.
	shut := m.gitHubShut(projectID)
	var keep []string
	argv = append(argv, "exec", "-i", "-w", dir)
	// The env files are read at every exec rather than baked into the
	// container, so saved variables (a new Claude token, say) reach the next
	// agent or shell even while an open terminal keeps the container from
	// being re-created. Explicit -e values below take precedence.
	if envFiles {
		for _, f := range m.envFiles(projectID, userID) {
			argv = append(argv, "--env-file", f)
		}
		for _, f := range moreFiles {
			if fileNonEmpty(f) {
				argv = append(argv, "--env-file", f)
			}
		}
		// The GitHub connection the user chose for the project (unless
		// their own env files or env bring a token): a container has no
		// GIT_CONFIG_* entries of its own to come after.
		m.syncGitHub(projectID, userID)
		own := append(m.envFileVars(projectID, userID, false), env...)
		all := append(m.envFileVars(projectID, userID, true), env...)
		if shut {
			// The paddock's secrets' come in a file of their own, last,
			// over the member's Claude account and the project's secrets;
			// else the connection chosen there, if it may be used.
			var f string
			if keep, f = m.secretGitHubFile(projectID, userID); f != "" {
				argv = append(argv, "--env-file", f)
			}
			own, all = append(withoutGitHubTokens(own), keep...), append(withoutGitHubTokens(all), keep...)
		} else if m.paddock(projectID) != "" {
			// The paddock's secrets' GitHub tokens win over the member's
			// own variables for it too, which otherwise come after them.
			if _, f := m.secretGitHubFile(projectID, userID); f != "" {
				argv = append(argv, "--env-file", f)
			}
		}
		for _, e := range m.gitHubEnv(projectID, userID, own, all, gitHubMount, "") {
			argv = append(argv, "-e", e)
		}
	}
	if tty {
		argv = append(argv, "-t", "-e", "TERM=xterm-256color", "-e", "COLORTERM=truecolor")
	}
	for _, e := range env {
		argv = append(argv, "-e", e)
	}
	if shut {
		for _, k := range gitHubTokenVars {
			if !hasVar(keep, k) {
				argv = append(argv, "-e", k+"=")
			}
		}
	}
	if (m.isWalled(projectID) || m.paddock(projectID) != "") && !m.connectorsOn(projectID, userID) {
		// No connectors (as the policy says, which a process started
		// otherwise than through Claude Code doesn't read).
		argv = append(argv, "-e", connectorsOff)
	}
	name := Name(projectID, userID)
	argv = append(argv, name, "collie-exec", id)
	argv = append(argv, command...)
	kill := func(sig string) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = m.podman(ctx, "exec", name, "collie-kill", id, sig)
	}
	return argv, kill
}

// BridgeArgv is the command line that runs Collie's port bridge in the
// user's container for the project (see package preview): HTTP/2 on its
// stdio, which reaches the servers listening in the container. It gets
// none of the env files (no secrets) and no detach keys, which would
// otherwise cut the binary stream.
func (m *Manager) BridgeArgv(p model.Project, userID string) []string {
	argv := append([]string{m.cfg.Podman}, m.global...)
	argv = append(argv, "exec", "-i", "--detach-keys=", Name(p.ID, userID), CollieBinPath, "port-bridge")
	if p.Allowlisted() {
		// The bridge to Collie's network proxy: not a server of the agent's.
		_, port, _ := strings.Cut(ProxyAddr, ":")
		argv = append(argv, "--skip", port)
	}
	return argv
}

// Running reports whether the user's container for the project is running.
func (m *Manager) Running(projectID, userID string) bool {
	_, running := m.State(projectID, userID)
	return running
}

// State reports whether the user has a container for the project and
// whether it runs (a stopped or only created one doesn't).
func (m *Manager) State(projectID, userID string) (exists, running bool) {
	if !m.available {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st := m.inspect(ctx, Name(projectID, userID))
	return st.exists, st.running
}

// ExecSaysNotRunning reports whether what a failed `podman exec` printed
// is podman saying the container isn't running (stopped, or only created)
// or doesn't exist. Its exit code doesn't tell: podman passes on the
// command's own, and uses 255 for a container that isn't running and 125
// for one that doesn't exist. Whatever runs in the container can print the
// same, so this only ever means "try starting it".
func ExecSaysNotRunning(stderr string) bool {
	return strings.Contains(stderr, "can only create exec sessions on running containers") ||
		strings.Contains(stderr, "container state improper") ||
		strings.Contains(stderr, "no such container")
}

// Stale reports whether the user's container for the project runs with an
// older configuration than Collie would give it now (it was in use when
// that changed), as last seen by Ensure or Apply.
func (m *Manager) Stale(projectID, userID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stale[Name(projectID, userID)]
}

// ToolsMissing reports whether the user's container for the project was
// kept from before it got the mounts for Collie's tools.
func (m *Manager) ToolsMissing(projectID, userID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.noTools[Name(projectID, userID)]
}

// OOMKills is how many processes the kernel's OOM killer has ended in the
// user's container for the project since the container started (the
// oom_kill count of its cgroup's memory.events).
func (m *Manager) OOMKills(projectID, userID string) (int64, error) {
	b, err := m.ReadFile(projectID, userID, "/sys/fs/cgroup/memory.events", 4<<10)
	if err != nil {
		return 0, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), " "); ok && k == "oom_kill" {
			return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return 0, errors.New("no oom_kill count in memory.events")
}

// MemoryLimit is the memory limit in bytes the user's container for the
// project runs with (0: none).
func (m *Manager) MemoryLimit(projectID, userID string) (int64, error) {
	b, err := m.ReadFile(projectID, userID, "/sys/fs/cgroup/memory.max", 64)
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(b))
	if s == "max" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

// ReadFile reads a file as the user's agents see it in their container for
// the project, with the agents' permissions. It fails for files larger
// than limit bytes.
func (m *Manager) ReadFile(projectID, userID, path string, limit int64) ([]byte, error) {
	return m.ReadFileAs(projectID, userID, nil, path, limit)
}

// ReadFileAs is ReadFile in the view the command line prefix runs a
// command in (a sealed session's agent's: SealPrefix).
func (m *Manager) ReadFileAs(projectID, userID string, prefix []string, path string, limit int64) ([]byte, error) {
	out, err := m.readEnd(projectID, userID, prefix, "head", path, limit)
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > limit {
		return nil, fmt.Errorf("%s is larger than %d MB", path, limit>>20)
	}
	return out, nil
}

// TailFile reads the last limit bytes of a file as the user's agents see
// it in their container for the project; more reports that the file holds
// more before them.
func (m *Manager) TailFile(projectID, userID, path string, limit int64) (data []byte, more bool, err error) {
	out, err := m.readEnd(projectID, userID, nil, "tail", path, limit)
	if err != nil {
		return nil, false, err
	}
	if int64(len(out)) > limit {
		return out[1:], true, nil
	}
	return out, false, nil
}

// readEnd runs head or tail in the container for up to limit+1 bytes of
// one end of a file, so the caller can tell whether there is more.
func (m *Manager) readEnd(projectID, userID string, prefix []string, end, path string, limit int64) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("path must be absolute")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := append(append(append(append([]string(nil), m.global...), "exec", Name(projectID, userID)), prefix...),
		end, "-c", strconv.FormatInt(limit+1, 10), "--", path)
	cmd := exec.CommandContext(ctx, m.cfg.Podman, args...)
	// The container's head or tail may not be the real one (an agent with
	// root in a nested project can swap it): never keep more than asked.
	out := &cappedBuffer{max: int(limit + 1), full: cancel}
	errb := &cappedBuffer{max: 16 << 10}
	cmd.Stdout = out
	cmd.Stderr = errb
	err := cmd.Run()
	if out.over {
		return nil, fmt.Errorf("%s in the container answered with more than it was asked for", end)
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(strings.TrimPrefix(msg, end+": "))
	}
	return out.Bytes(), nil
}

// containers lists collie's containers, optionally only one project's
// (none if Podman can't say).
func (m *Manager) containers(ctx context.Context, projectID string) []ContainerInfo {
	res, _ := m.containersErr(ctx, projectID)
	return res
}

// containersErr lists collie's containers, optionally only one project's,
// or says why Podman couldn't.
func (m *Manager) containersErr(ctx context.Context, projectID string) ([]ContainerInfo, error) {
	args := []string{"ps", "-a", "--format", "json", "--filter", "label=collie.project"}
	if projectID != "" {
		args = append(args, "--filter", "label=collie.project="+projectID)
	}
	out, err := m.podman(ctx, args...)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, fmt.Errorf("podman ps: %w", err)
	}
	var res []ContainerInfo
	for _, c := range raw {
		ci := ContainerInfo{ID: c.ID, ProjectID: c.Labels["collie.project"], UserID: c.Labels["collie.user"], Running: c.State == "running", Exists: true}
		if len(c.Names) > 0 {
			ci.Name = c.Names[0]
		}
		ci.Outdated = ci.Running && m.Stale(ci.ProjectID, ci.UserID)
		res = append(res, ci)
	}
	return res, nil
}

// Stop stops (or kills) one user's container of a project; with userID ""
// all of the project's containers.
func (m *Manager) Stop(projectID, userID string, kill bool) error {
	if !m.available {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var names []string
	if userID != "" {
		names = []string{Name(projectID, userID)}
	} else {
		for _, c := range m.containers(ctx, projectID) {
			if c.Running {
				names = append(names, c.Name)
			}
		}
	}
	var firstErr error
	for _, n := range names {
		var err error
		if kill {
			_, err = m.podman(ctx, "kill", n)
		} else {
			_, err = m.podman(ctx, "stop", "-t", "5", n)
		}
		if err != nil && !strings.Contains(err.Error(), "no such container") && !strings.Contains(err.Error(), "not running") && m.inspect(ctx, n).running && firstErr == nil {
			// (Podman can fail after the container stopped all the same,
			// e.g. on cleaning up an exec session when it runs nested.)
			firstErr = err
		}
	}
	return firstErr
}

// Remove deletes the project's containers and per-project data.
func (m *Manager) Remove(projectID string) {
	if m.available {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		for _, c := range m.containers(ctx, projectID) {
			_, _ = m.podman(ctx, "rm", "-f", "-t", "3", c.Name)
		}
		cancel()
	}
	// Also what an agent made read-only there (the memory of a Home kept
	// after its user left a group, among others, must go).
	removeTree(filepath.Join(m.cfg.DataDir, "homes", projectID))
	for _, kind := range []string{"home-sign-ins", "home-made"} {
		notes, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", kind, projectID))
		for _, n := range notes {
			_ = os.Remove(n) // (signins.go, renew.go)
		}
	}
	lists, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "opencode-models", projectID+".json"))
	for _, n := range lists {
		_ = os.Remove(n) // (what each one's OpenCode offered in it)
	}
	_ = os.RemoveAll(m.MemoryDir(projectID))
	_ = os.Remove(projectEnvPath(m.cfg.DataDir, projectID))
	m.dropPaddockCopies(projectID)
	_ = os.Remove(m.hostsPath(projectID))
	_ = os.Remove(m.ProjectPluginsPath(projectID))
	m.removeNested(filepath.Join(m.nestedDir(), projectID))
	m.EmptyHomeTrash() // (its old homes among them: renew.go)
	m.egress.Close(projectID, "")
	_ = os.RemoveAll(filepath.Join(m.cfg.DataDir, "netsock", projectID))
	m.removeGitHub(projectID)
}

// RemoveUser deletes a user's containers and data (not project files).
func (m *Manager) RemoveUser(userID string) {
	if m.available {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		for _, c := range m.containers(ctx, "") {
			if c.UserID == userID {
				_, _ = m.podman(ctx, "rm", "-f", "-t", "3", c.Name)
			}
		}
		cancel()
	}
	// (Their Homes' workspaces are in it, and their agents may have made
	// folders there, as in their container homes, read-only.)
	removeTree(m.UserDir(userID))
	homes, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "homes"))
	for _, h := range homes {
		if h.IsDir() {
			removeTree(filepath.Join(m.cfg.DataDir, "homes", h.Name(), userID))
		}
	}
	nested, _ := os.ReadDir(m.nestedDir())
	for _, n := range nested {
		if n.IsDir() {
			m.removeNested(m.NestedStorage(n.Name(), userID))
		}
	}
	m.EmptyHomeTrash() // (their old homes among them: renew.go)
	m.egress.CloseUser(userID)
	socks, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "netsock"))
	for _, d := range socks {
		if d.IsDir() {
			_ = os.RemoveAll(m.netDir(d.Name(), userID))
		}
	}
}

type ContainerInfo struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	UserID    string `json:"userId"`
	Running   bool   `json:"running"`
	Exists    bool   `json:"exists"`
	// Outdated: it runs with an older configuration (settings or image)
	// until nothing is at work in it, or until it is restarted.
	Outdated bool   `json:"outdated,omitempty"`
	Mem      string `json:"mem,omitempty"`
	CPU      string `json:"cpu,omitempty"`
	Pids     string `json:"pids,omitempty"`
	// LimitsEnforced is false when the host cannot apply resource limits
	// to rootless containers (no systemd user session / cgroup delegation).
	LimitsEnforced bool `json:"limitsEnforced"`
}

// Inspect reports the state and usage of the containers of a project (all
// users, or one).
func (m *Manager) Inspect(projectID, userID string) []ContainerInfo {
	if !m.available {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out []ContainerInfo
	for _, c := range m.containers(ctx, projectID) {
		if userID != "" && c.UserID != userID {
			continue
		}
		out = append(out, m.withStats(ctx, c))
	}
	return out
}

// All lists every collie container with usage (admin overview).
func (m *Manager) All() []ContainerInfo {
	if !m.available {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out []ContainerInfo
	for _, c := range m.containers(ctx, "") {
		out = append(out, m.withStats(ctx, c))
	}
	return out
}

func (m *Manager) withStats(ctx context.Context, c ContainerInfo) ContainerInfo {
	if !c.Running {
		return c
	}
	if out, err := m.podman(ctx, "exec", c.Name, "cat", "/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/pids.max"); err == nil {
		f := strings.Fields(out)
		c.LimitsEnforced = len(f) == 2 && (f[0] != "max" || f[1] != "max") && m.LimitsSupported()
	}
	if out, err := m.podman(ctx, "stats", "--no-stream", "--no-reset", "--format", "{{.MemUsage}}|{{.CPUPerc}}|{{.PIDs}}", c.Name); err == nil {
		f := strings.Split(strings.TrimSpace(out), "|")
		if len(f) == 3 {
			c.Mem, c.CPU, c.Pids = strings.TrimSpace(f[0]), strings.TrimSpace(f[1]), strings.TrimSpace(f[2])
		}
	}
	if !c.LimitsEnforced {
		// Without its own cgroup, podman reports the parent's usage (the
		// whole service or host); add up the container's processes instead.
		// CPU usage has no per-container figure there; leave it out.
		c.CPU, c.Pids = "", ""
		if out, err := m.podman(ctx, "exec", c.Name, "ps", "-eo", "rss="); err == nil {
			var kb int64
			procs := strings.Fields(out)
			for _, f := range procs {
				n, _ := strconv.ParseInt(f, 10, 64)
				kb += n
			}
			// minus the ps process itself
			c.Mem, c.Pids = fmt.Sprintf("%.1fMB", float64(kb)*1024/1e6), strconv.Itoa(max(len(procs)-1, 0))
		}
	}
	return c
}

// MigrateLayout converts data from the single-user version: per-project
// homes move under the given owner, the server user's Codex login is
// copied to the owner, and old-style containers are removed.
func (m *Manager) MigrateLayout(ownerID string) {
	homes := filepath.Join(m.cfg.DataDir, "homes")
	entries, _ := os.ReadDir(homes)
	for _, e := range entries {
		dir := filepath.Join(homes, e.Name())
		if !e.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, ".claude")); err != nil {
			continue // already per-user
		}
		m.repairOwnership(dir)
		tmp := dir + ".migrating"
		if err := os.Rename(dir, tmp); err != nil {
			log.Printf("migrate %s: %v", dir, err)
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err == nil {
			if err := os.Rename(tmp, filepath.Join(dir, ownerID)); err != nil {
				log.Printf("migrate %s: %v", dir, err)
			}
		}
		// That version's ~/.codex predates the shared Codex login.
		_ = os.RemoveAll(filepath.Join(dir, ownerID, ".codex"))
	}
	if h, err := os.UserHomeDir(); err == nil {
		src := filepath.Join(h, ".codex", "auth.json")
		dir := m.CodexAuthDir(ownerID)
		if fileNonEmpty(src) && !fileNonEmpty(filepath.Join(dir, "auth.json")) && !fileNonEmpty(filepath.Join(m.legacyCodexDir(ownerID), "auth.json")) {
			if err := os.MkdirAll(dir, 0o700); err == nil {
				if b, err := os.ReadFile(src); err == nil && len(b) <= maxCodexAuth {
					if root, err := os.OpenRoot(dir); err == nil {
						_ = writeBytesInto(root, "auth.json", b)
						root.Close()
					}
				}
			}
		}
	}
	if m.available {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, c := range m.containers(ctx, "") {
			if c.UserID == "" {
				_, _ = m.podman(ctx, "rm", "-f", "-t", "3", c.Name)
			}
		}
	}
}
