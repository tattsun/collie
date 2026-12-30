// Package session owns the live sessions: it starts/resumes agent drivers,
// keeps timelines, and fans events out to connected clients.
package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"mime"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/help"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/store"
)

var errSessionGone = errors.New("session not found")

var errUnknownAgent = errors.New("agent must be claude, codex, antigravity or opencode")

type Config struct {
	ClaudeBin   string
	CodexBin    string
	AgyBin      string // Antigravity CLI
	OpenCodeBin string
	ProjectRoot string
	IdleTimeout time.Duration
	// HostOwner is the user who owns the server user's own agent state (the
	// first admin); legacy data is assigned to them.
	HostOwner string
}

type Manager struct {
	cfg    Config
	st     *store.Store
	hub    *Hub
	sb     *sandbox.Manager
	aws    *awssso.Broker // see awssso.go
	awsFar AWSElsewhere   // nil: sign-ins all live here
	// notesFar: another server's Home watches sessions here
	// (home_watch_elsewhere.go).
	notesFar NotesElsewhere
	// reportsFar: schedules here report to Home conversations on another
	// server (schedule_reports.go).
	reportsFar ReportsElsewhere
	acc        Access
	gh         GitHubChoices // which GitHub connection a user's agents use where (github.go)
	help       *help.Library // the docs Home agents get (home_help.go)
	// hostOwner owns the server user's own agent state (the first admin);
	// only their isolated homes inherit it.
	hostOwner string

	// LostAccess, if set, ends what else users lost when EnforceAccess
	// runs (the server's terminals).
	LostAccess func()
	// TermsInUse reports whether a user has terminals open in a project
	// (set by the server, which owns terminals).
	TermsInUse func(projectID, userID string) bool
	// TermOpenIn reports whether a terminal opened in a session's folder is
	// open (set by the server).
	TermOpenIn func(sessionID string) bool
	// CloseTerms closes a user's terminals in a project (set by the server).
	CloseTerms func(projectID, userID string)
	// CodexChanged, if set, is told that how a user's Codex login stands
	// changed here (OpenAI refused it to an agent): the server tells their
	// pages.
	CodexChanged func(userID string)
	// AgentAccountsChanged, if set, is told that a user's Antigravity or
	// OpenCode sign-in changed here (one made in a terminal became
	// theirs): the server tells their pages.
	AgentAccountsChanged func(userID string)
	// UserActive reports whether a user may still use Collie; schedules of
	// those who may not are skipped and their sessions can't be driven.
	// The server sets it to "exists and isn't disabled", unless a build of
	// Collie set it first (one that also knows users from elsewhere).
	UserActive func(userID string) bool
	ctrMu      sync.Mutex
	ctrActive  map[string]time.Time // "project/user" containers started by this process
	ctrEnsured map[string]time.Time // ...and when an agent or terminal last started one
	// previewUsed is when someone last used a preview of a container's (or
	// host-run project's) servers, by "project/user".
	previewUsed map[string]time.Time
	// oomSeen is the OOM kill count last reported per container (it
	// starts at 0 with each container this process starts).
	oomSeen map[string]int64
	// Sessions Collie's last restart cut off, to be told (ReportRestart),
	// and those whose background work it ended.
	restartMu   sync.Mutex
	restarted   []string
	restartedBg []string
	// schedGo closes when schedules may run and be told of (StartSchedules).
	schedGo     chan struct{}
	schedGoOnce sync.Once
	// shutdown: Collie is stopping, so agents that end leave their
	// sessions as they were (see interruptedByRestart).
	shutdown atomic.Bool
	// remote, when set, has projects and sessions that live elsewhere
	// (SetRemote).
	remote Remote
	// bg is the work going on in the background (see Close).
	bg background

	// Home: one per user (see home.go). toolLn are the agents' tools
	// sockets (see media.go), by toolScope.key.
	homeMu sync.Mutex
	toolLn map[string]net.Listener
	// givingBack: an admin gives a held Home back (GiveBackHome), by
	// user/paddock; no new Home is made there meanwhile. Under homeMu.
	givingBack map[string]bool
	// Notifications to Home agents about the sessions they watch
	// (home_follow.go), by Home session.
	noteMu sync.Mutex
	notes  map[string]*noteBox
	held   map[string]*heldTurn // turn ends held back, by watched session
	// runWork is when the background work of a schedule's session last ended
	// (noteRunWork).
	runWork map[string]time.Time

	mu  sync.Mutex
	rts map[string]*Runtime
	bmu sync.Mutex // serializes session update+broadcast so clients never see stale order
	// crewMu: one session at a time picks its crew member (crew.go).
	// Taken before bmu.
	crewMu sync.Mutex

	// Tools added with AddTool (tools.go).
	toolsMu sync.Mutex
	tools   []Tool

	// Checks running, to stop them, by check (checks.go). checkRunner, in
	// tests, runs them instead of Podman.
	checkMu     sync.Mutex
	checkStop   map[string]context.CancelFunc
	checkRunner func(context.Context, sandbox.CheckSpec) (sandbox.CheckResult, error)

	// OnChange's callers (watch.go).
	watchMu  sync.Mutex
	watchers []watcher
	watchSeq int

	// What agents offer (models, commands) by user, then agent, and what
	// Collie's own probe found (see caps.go).
	cmu    sync.Mutex
	caps   map[string]map[string]model.Caps
	probed map[string]model.Caps
	// OpenCode's models by user and project (opencode_models.go): the
	// lists in memory, how asking for each last went, those being asked
	// for (closed when done), and when the agent image was last built.
	ocMu     sync.Mutex
	ocLists  map[string]*openCodeList
	ocTries  map[string]openCodeAsk
	ocAsking map[string]chan struct{}
	ocBuilt  time.Time
	ocSlots  chan struct{}
	// claudeMu: one probe of Claude's models at a time (caps.go);
	// claudeTried: the version of this machine's Claude Code last probed.
	claudeMu    sync.Mutex
	claudeTried string

	media mediaGate // files show_media copies at once (see media.go)

	// Sessions' comment threads, once read (see comments.go).
	cmtMu sync.Mutex
	books map[string]*commentBook

	// Sign-ins to MCP servers waiting for the browser (see mcpauth.go),
	// by their state.
	mcpMu      sync.Mutex
	mcpSignIns map[string]*mcpSignIn

	// Changes to a project's plugin level, one at a time (see plugins.go,
	// mcpoff.go).
	projPluginsMu sync.Mutex
	// projEnvMu guards changes to projects' secrets.
	projEnvMu sync.Mutex

	// Plan usage by user, then agent (see usage.go).
	umu   sync.Mutex
	usage map[string]map[string]model.Usage

	// Worktrees git is to forget (see cleanup.go), by project.
	pruneMu   sync.Mutex
	needPrune map[string][]string // project → worktrees to forget despite Collie's lock
	// cleanMu serializes the clean-ups of old sessions.
	cleanMu sync.Mutex
	// wtLocks: removing a session's worktree and making it again (before
	// its agent starts) take turns, per session (see worktrees.go).
	wtMu    sync.Mutex
	wtLocks map[string]*sync.Mutex
	// The latest scan of the disk space (Settings → Containers and storage).
	storage storageState

	// Schedules (see schedules.go): schedMu serializes starting runs and
	// changing schedules; clock stands in for time.Now in tests.
	// lastCatchUp is when the latest make-up run started (schedMu).
	schedMu     sync.Mutex
	clock       func() time.Time
	lastCatchUp time.Time

	// Going on after a usage limit (see autocontinue.go): contMu, one pass
	// at a time; lastContinue, when each user's latest session went on.
	contMu       sync.Mutex
	lastContinue map[string]time.Time

	// Issues (see issues.go): issueMu serializes changes to issues and
	// epics; mergeKick asks watchMerges to look for merged branches now;
	// mergedFor and landedFor, if set, stand in for git there (tests).
	issueMu   sync.Mutex
	mergeKick chan struct{}
	mergedFor func(p model.Project, owner string, ss []model.Session) map[string]bool
	landedFor func(p model.Project, o gitutil.LandedOpts) (gitutil.Landed, error)
	// landedFetched: when checkLanded last fetched each project's remote.
	landedMu      sync.Mutex
	landedFetched map[string]time.Time
	// doneAskMu serializes answers to Home's requests to mark issues Done
	// (done_asks.go).
	doneAskMu sync.Mutex
	// issueProjects are projects run elsewhere whose issues are kept
	// here; issuesElsewhere keeps the issues of this server's projects
	// (issues_elsewhere.go).
	issueProjects   IssueProjects
	issuesElsewhere IssuesElsewhere

	// gitHelper, if set, stands in for git in isolated projects' containers
	// (tests).
	gitHelper func(p model.Project, uid string) gitutil.Ops
	// viewHelper, if set, stands in for git in a container of its own on
	// another member's worktree (tests; see sessionGit).
	viewHelper func(p model.Project, s model.Session) gitutil.Ops
	// fetchHelper, if set, stands in for git in a container of its own
	// that copies owner's branch into uid's own repository (tests).
	fetchHelper func(p model.Project, owner, uid string) gitutil.Ops
	// ownWorktrees, if set, says whether uid's container for the project
	// has only their worktrees (tests; see useOwnRepo).
	ownWorktrees func(p model.Project, uid string) bool
	// lockedOld: the worktrees, by project, that have Collie's lock for
	// sure (lockOldWorktrees). Under pruneMu.
	lockedOld map[string]map[string]bool
	locking   map[string]bool // projects lockOldWorktrees is at work on
	// roMounts, if set, stands in for the read-only mounts of a user's
	// container for a project (tests; see homeSees).
	roMounts func(projectID, uid string) ([]string, error)

	// DiskFull, if set, says why nothing new may start (the disk is
	// almost full), else nil: no new sessions, containers or clones then.
	DiskFull func() error

	// pulls: when the sessions' pull requests were asked about (pulls.go).
	pulls pullWatch

	// Notify, if set, hears when a session starts waiting for an approval
	// or answers ("approval" / "question"), finishes its turn ("done") or
	// fails ("error"), to tell its owner on devices where Collie is closed
	// (set by the server, which sends Web Push, unless a build set its
	// own). Not of the turn ends the owner's Home tells them about (see
	// homeTells).
	Notify func(s model.Session, event string)
	// NotifyComment, if set, hears of a new comment in a session by user
	// by, to tell the users it is for on devices where Collie is closed: by
	// user, "mention" (it names them), "reply" (in a thread they wrote in)
	// or "comment" (in their session). It runs in the background. Set as
	// Notify is.
	NotifyComment func(s model.Session, by string, to map[string]string)
	// ProjectsChanged, if set, hears that a project was made, changed or
	// removed (the server then works out claudeMissing again). It must not
	// block.
	ProjectsChanged func()
	// NotifySchedule, if set, tells a schedule's owner that a run couldn't
	// start ("failed": no session tells them) or that the schedule paused
	// itself after failing again and again ("paused").
	NotifySchedule func(sc model.Schedule, event string)
	// Audit records who did what (nil: nothing is recorded).
	Audit *audit.Log
	// HomeAnswerRules, if set, are a user's rules for their Home agent
	// (see home_answers.go), for a build that keeps them elsewhere (on
	// the server where the user's Home is); else they are read from the
	// user's data folder here.
	HomeAnswerRules func(uid string) []AnswerRule
	// PaddockPolicy, if set, may refuse a change to paddocks before Collie
	// makes it (a build's policy, say an admin's): its error goes back to
	// whoever asked. See paddocks.go.
	PaddockPolicy func(a Actor, c PaddockChange) error
	// DefaultHomeWall, if set, may wall the default paddock's Homes off
	// too (a build's policy, say an admin's): then they reach out as a
	// paddock's Homes do (no network of their own, only the agents'
	// services and the hosts in allow; no GitHub connection, none of the
	// agents' own web tools, no Antigravity), still seeing the default
	// paddock's projects. Call DefaultHomeWallChanged when it changes.
	DefaultHomeWall func() (walled bool, allow []string)
	// wallUp: the default paddock's Homes were walled off when
	// DefaultHomeWallChanged last looked (under homeMu).
	wallUp bool
	// paddockMu: one project moves between paddocks at a time.
	paddockMu sync.Mutex
	// pinCk: checks of pinned plugins someone asked for (paddock_pins.go).
	pinCk pinChecks
	// paddockEnvMu: one write at a time of users' variables for
	// paddocks (SetPaddockEnv, CopyPaddockEnv).
	paddockEnvMu sync.Mutex
	// paddockGitHubMu: one choice at a time of users' GitHub connections
	// for paddocks, each made knowing the one there is.
	paddockGitHubMu sync.Mutex
}

func NewManager(cfg Config, st *store.Store, hub *Hub, sb *sandbox.Manager) *Manager {
	m := &Manager{cfg: cfg, st: st, hub: hub, sb: sb, rts: map[string]*Runtime{},
		caps: map[string]map[string]model.Caps{}, probed: map[string]model.Caps{},
		usage:     map[string]map[string]model.Usage{},
		ctrActive: map[string]time.Time{}, ctrEnsured: map[string]time.Time{}, hostOwner: cfg.HostOwner, toolLn: map[string]net.Listener{},
		schedGo: make(chan struct{})}
	if sb != nil {
		sb.SetNetRules(m.netProject)
		sb.SetWalled(m.walledHome)
		sb.SetWalledOpen(m.openHome)
		sb.SetPaddockOf(m.ProjectPaddock)
		sb.SetPaddockRules(m.paddockRules)
		sb.SetDefaultLimits(m.adminLimits)
		// A rebuilt image may have a newer Claude Code (caps.go) and
		// OpenCode (opencode_models.go).
		sb.OnBuilt = func() {
			m.goBg(func() {
				m.probeClaude()
				m.openCodeBuilt()
			})
		}
		m.aws = &awssso.Broker{Client: &awssso.Client{}, Store: sb, SessionName: m.loginName}
	}
	if cfg.HostOwner != "" {
		m.AdoptOrphans(cfg.HostOwner)
	}
	m.migrateUnread()
	m.ownEpicsByPaddock()
	m.backfillCrew()
	m.splitCodexUsage()
	// Nothing is running after a restart: sessions that were at work say
	// why they stopped.
	m.restarted, m.restartedBg = m.interruptedByRestart()
	m.endInterruptedChecks()
	m.mendOnce()
	m.settleAll()
	// What a move left of old container homes when Collie stopped
	// (sandbox/renew.go).
	if sb != nil {
		m.goBg(sb.EmptyHomeTrash)
	}
	for _, p := range st.Projects() {
		git := isRepo(p)
		st.UpdateProject(p.ID, func(x *model.Project) {
			x.Git = git
			x.Pending = nil // its containers are stopped (stopStaleContainers)
			// Its git stopped with Collie (or, in a container, may still
			// be running): it is to be cloned again.
			if x.Status == model.ProjectCloning {
				x.Status, x.Error = model.ProjectCloneFailed, cloneInterrupted
			}
		})
	}
	m.loadCaps()
	m.claimExisting()
	for _, p := range st.Projects() {
		if p.Git && p.Status == "" {
			m.markPrune(p.ID)
		}
	}
	// Before anything can remove a worktree or make one again.
	left := m.leftoverWorktrees()
	m.goBg(func() {
		m.dropLeftoverWorktrees(left)
		m.pruneAtStart()
	})
	m.goBg(m.reaper)
	m.goBg(m.probeCaps)
	m.goBg(m.watchClaude)
	m.mergeKick = make(chan struct{}, 1)
	m.OnChange(m.issueSessionChanged)
	m.goBg(m.watchMerges)
	m.OnChange(m.pullSessionChanged)
	m.goBg(m.watchPulls)
	if m.sb != nil {
		m.goBg(m.watchPins)
	}
	if m.aws != nil {
		m.goBg(m.watchAWS)
	}
	if m.sb != nil {
		m.sb.HoldStarts()
	}
	m.goBg(func() {
		m.stopStaleContainers()
		// After that, so that it does not stop the containers of runs that
		// make up for missed times, nor of sessions that go on after a
		// usage limit.
		m.goBg(m.runContinues)
		select {
		case <-m.schedGo: // (see StartSchedules)
			m.runSchedules()
		case <-m.bg.stopped():
		}
	})
	return m
}

func (m *Manager) Sandbox() *sandbox.Manager { return m.sb }

// migrateUnread turns the one read flag sessions had (Unread, for
// everyone) into per-user read state: unread for all.
func (m *Manager) migrateUnread() {
	for _, s := range m.st.Sessions() {
		if s.Unread {
			m.st.UpdateSession(s.ID, func(x *model.Session) {
				x.Unread = false
				if x.UnreadAt == 0 {
					x.UnreadAt = max(x.UpdatedAt, 1)
					x.SeenBy = nil
				}
			})
		}
	}
}

// adminLimits are the default limits of containers an admin chose under
// Settings → Containers and storage (sandbox.Limits).
func (m *Manager) adminLimits() sandbox.Limits {
	st := m.st.Settings()
	return sandbox.Limits{Memory: st.ContainerMemory, CPUs: st.ContainerCPUs, Pids: st.ContainerPids}
}

// ContainerLimitsChanged is called after an admin changed the default
// limits: the pages learn them, and each running container that has to
// restart for them does once nothing is at work in it, as for a project's
// own limits (pending.go).
func (m *Manager) ContainerLimitsChanged() {
	if m.sb == nil {
		return
	}
	m.sb.LimitsChanged()
	m.goBg(func() { m.applyPendingIn("") })
}

// mayStart says why the user's container for the project may not start
// now, if it isn't running: the disk is full, or they have as many running
// as an admin allows (MaxContainers).
func (m *Manager) mayStart(p model.Project, uid string) error {
	full := m.diskFull()
	limit := m.st.Settings().MaxContainers
	if p.Home {
		limit = 0
	}
	if (full == nil && limit <= 0) || m.sb.Running(p.ID, uid) {
		return nil
	}
	if full != nil {
		return full
	}
	n := 0
	for _, c := range m.sb.List() {
		if !c.Running || c.UserID != uid || c.ProjectID == p.ID {
			continue
		}
		if cp, ok := m.st.Project(c.ProjectID); ok && cp.Home {
			continue
		}
		n++
	}
	if n >= limit {
		idle := ""
		if m.cfg.IdleTimeout > 0 {
			idle = fmt.Sprintf(", or wait: containers stop by themselves after %d minutes without use", int(m.cfg.IdleTimeout.Minutes()))
		}
		return fmt.Errorf("you already have %d project containers running, the most an admin allows per person. Stop one first (Project → Settings → Stop mine)%s", n, idle)
	}
	return nil
}

func (m *Manager) diskFull() error {
	if m.DiskFull == nil {
		return nil
	}
	return m.DiskFull()
}

// stopStaleContainers stops project containers left running by a previous
// collie process: nothing in them is attached any more, and the next start
// picks up configuration changes.
//
// Containers start only after this (HoldStarts): the migrations move files
// they mount (an agent resuming before its Codex thread moved would start a
// new one), and only the containers listed before them are stopped.
func (m *Manager) stopStaleContainers() {
	if m.sb == nil {
		return
	}
	defer m.sb.ReleaseStarts()
	if !m.sb.Available() {
		return
	}
	m.sb.RemoveLeftoverRuns()
	var stale []sandbox.ContainerInfo
	for _, c := range m.sb.All() {
		if c.Running {
			stale = append(stale, c)
		}
	}
	m.sb.MigrateLayout(m.hostOwner)
	m.sb.MigrateCodex(m.st.Projects())
	for _, c := range stale {
		_ = m.sb.Stop(c.ProjectID, c.UserID, false)
	}
}

// ensureContainer makes sure the user's container for the project (and
// the image) is up. The container is only re-created for configuration
// changes when nothing in it is in use.
// Notices for a session whose agent waits for its container.
const (
	noticeBuildingImage = "Building the agent container image (first time only — this takes a few minutes)…"
	noticeSlowStart     = "Starting the container. The first start after an image update can take a few minutes…"
)

// ensureContainer starts the user's container for the project; notify, if
// set, is told when that takes long (an image build, a slow first start).
func (m *Manager) ensureContainer(p model.Project, uid string, notify func(string)) error {
	if m.sb == nil || !m.sb.Available() {
		return errors.New("this project runs isolated, but podman is not installed on the server")
	}
	if err := folderThere(p); err != nil {
		return err
	}
	if err := m.mayStart(p, uid); err != nil {
		return err
	}
	var onBuild func()
	if notify != nil {
		onBuild = func() { notify(noticeBuildingImage) }
	}
	image, err := m.sb.WaitImage(p.Image, 45*time.Minute, onBuild)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		// As it is now: it may have moved to another paddock (or changed
		// its network) while the image was waited for.
		if np, ok := m.st.Project(p.ID); ok {
			p = np
		}
		wall := m.homeWall(p)
		sp, err := m.specFor(p, uid, image)
		if err != nil {
			return err
		}
		if notify != nil {
			sp.OnSlowStart = func() { notify(noticeSlowStart) }
		}
		if err := m.sb.Ensure(sp, !m.projectBusy(p.ID, uid)); err != nil {
			return fmt.Errorf("start project container: %w", err)
		}
		// A project moved to another paddock while a Home's container
		// started: it may have come up with a folder its Home may no
		// longer read (enforceHomes saw no running container then). Or
		// the wall around the default paddock's Homes went up or came
		// down, or a paddock's Homes went on or off the internet
		// (DefaultHomeWallChanged and homesNetChanged saw none either).
		if !p.Home {
			break
		}
		lost, err := m.homeMountsLost(uid, p)
		if err != nil {
			// Not stopped for it: other conversations may be at work in
			// it, and an access change checks it again (enforceHomes).
			log.Printf("what %s's Home container %s mounts: %v", uid, p.ID, err)
			return errors.New("couldn't check what this Home's container reads: try again")
		}
		if !lost && m.homeWall(p) == wall {
			break
		}
		_ = m.sb.Stop(p.ID, uid, true)
		if try > 0 {
			return errors.New("what this Home may read changed while its container started: try again")
		}
	}
	now := time.Now()
	m.ctrMu.Lock()
	m.ctrActive[p.ID+"/"+uid] = now
	if m.ctrEnsured == nil {
		m.ctrEnsured = map[string]time.Time{}
	}
	m.ctrEnsured[p.ID+"/"+uid] = now
	m.ctrMu.Unlock()
	m.setPending(p.ID, uid, m.sb.Stale(p.ID, uid))
	// Before any prune, here or by git in this container (viewgit.go).
	m.lockOldWorktrees(p, uid)
	m.goBg(func() { m.pruneSoon(p, uid) })
	return nil
}

// containerSpec is the container the user gets for the project now, for
// an image that is ready (no build is waited for).
func (m *Manager) containerSpec(p model.Project, uid string) (sandbox.Spec, error) {
	image, err := m.sb.WaitImage(p.Image, 0, nil)
	if err != nil {
		return sandbox.Spec{}, err
	}
	return m.specFor(p, uid, image)
}

func (m *Manager) specFor(p model.Project, uid, image string) (sandbox.Spec, error) {
	// The user's own sessions only: no other member's worktree is in
	// their container (sandbox/worktrees.go).
	var dirs []string
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID && s.Owner == uid {
			dirs = append(dirs, s.Cwd)
		}
	}
	sp := sandbox.Spec{Project: p, UserID: uid, SessionDirs: dirs, MigrateHostState: uid == m.hostOwner && m.hostOwner != "", Image: image}
	if p.Home {
		if err := m.homeSpec(&sp, uid); err != nil {
			return sp, fmt.Errorf("prepare Home: %w", err)
		}
	} else if err := m.toolsSpec(&sp, toolScope{uid: uid, project: p.ID}); err != nil {
		// The agents just go without Collie's tools.
		log.Printf("project %s: tools socket for %s: %v", p.ID, uid, err)
	}
	return sp, nil
}

// EnsureContainer is ensureContainer for terminals; it does not wait for
// an image build.
func (m *Manager) EnsureContainer(p model.Project, uid string) error {
	if m.sb == nil || !m.sb.Available() {
		return errors.New("podman is not installed on the server")
	}
	if _, err := m.sb.WaitImage(p.Image, 0, nil); err != nil {
		return err
	}
	return m.ensureContainer(p, uid, nil)
}

// projectBusy reports whether any of the user's agent processes or
// terminals in the project is running.
func (m *Manager) projectBusy(projectID, uid string) bool {
	if m.TermsInUse != nil && m.TermsInUse(projectID, uid) {
		return true
	}
	m.mu.Lock()
	rts := make([]*Runtime, 0, len(m.rts))
	for _, r := range m.rts {
		rts = append(rts, r)
	}
	m.mu.Unlock()
	for _, r := range rts {
		s, ok := m.st.Session(r.id)
		if !ok || s.ProjectID != projectID || s.Owner != uid {
			continue
		}
		if r.driver() != nil {
			return true
		}
	}
	return false
}

func (m *Manager) projectRuntimes(projectID string) []*Runtime {
	var out []*Runtime
	for _, s := range m.st.Sessions() {
		if s.ProjectID != projectID {
			continue
		}
		m.mu.Lock()
		r := m.rts[s.ID]
		m.mu.Unlock()
		if r != nil {
			out = append(out, r)
		}
	}
	return out
}

// StopProject stops the agents of the project and its containers: only
// user's with user, everyone's with "". With kill, an isolated project's
// containers are killed outright (the emergency stop). Members stop their
// own; everyone's is for whoever manages the project, and admins (see
// mayStopAll). The sessions at work say who did it.
func (m *Manager) StopProject(a Actor, projectID, user string, kill bool) error {
	p, ok := m.st.Project(projectID)
	if !ok || (!m.ProjectVisible(a.ID, p) && !a.Admin) {
		return ErrNotFound
	}
	if user != a.ID && !m.mayStopAll(a, p) {
		return errStopOthers
	}
	why := whyStop
	if kill {
		why = whyKill
	}
	m.dropContinues(projectID, user)
	err := m.stopProject(projectID, user, kill, why, a.ID)
	e := m.projectEntry(p, audit.Entry{Action: audit.ContainerStop, Detail: map[string]any{"kill": kill}})
	if user != "" && user != a.ID {
		e.Detail["of"] = m.userName(user)
	} else if user == "" {
		e.Detail["of"] = "everyone"
	}
	m.record(a, e)
	return err
}

// mayStopAll: a may stop or restart every member's containers of p (and
// so one of another member's): they manage p, or they are an admin.
func (m *Manager) mayStopAll(a Actor, p model.Project) bool {
	return a.Admin || m.ProjectManageable(a.ID, p)
}

var errStopOthers = fmt.Errorf("%w: only the project's owner (for a group project, the group's owners) or an admin can stop or restart other members' containers; you can stop or restart your own", ErrForbidden)

// stopProject stops the project's agents and containers (only user's
// with user); with why, the sessions at work get a record of it, saying
// who did it with by (see interruptedText).
func (m *Manager) stopProject(projectID, user string, kill bool, why, by string) error {
	p, ok := m.st.Project(projectID)
	if !ok {
		return ErrNotFound
	}
	var rts []*Runtime
	for _, r := range m.projectRuntimes(projectID) {
		if s, ok := m.st.Session(r.id); ok && (user == "" || s.Owner == user) {
			rts = append(rts, r)
		}
	}
	for _, r := range rts {
		r.markStopping(why, by)
	}
	var err error
	if p.Isolated() && m.sb != nil && kill {
		err = m.sb.Stop(projectID, user, true)
	}
	var wg sync.WaitGroup
	for _, r := range rts {
		wg.Add(1)
		go func() { defer wg.Done(); r.stop() }()
	}
	wg.Wait()
	if p.Isolated() && m.sb != nil && !kill {
		err = m.sb.Stop(projectID, user, false)
	}
	m.forgetContainer(projectID, user)
	return err
}

// KillContainer is the admin's (by's) emergency stop for one container.
func (m *Manager) KillContainer(projectID, uid, by string) error {
	m.dropContinues(projectID, uid)
	for _, r := range m.projectRuntimes(projectID) {
		if s, ok := m.st.Session(r.id); ok && s.Owner == uid {
			r.markStopping(whyAdmin, by)
		}
	}
	if m.sb == nil {
		return nil
	}
	err := m.sb.Stop(projectID, uid, true)
	m.forgetContainer(projectID, uid)
	return err
}

func (m *Manager) Hub() *Hub           { return m.hub }
func (m *Manager) Store() *store.Store { return m.st }
func (m *Manager) Config() Config      { return m.cfg }

func (m *Manager) runtime(sid string) (*Runtime, error) {
	if _, ok := m.st.Session(sid); !ok {
		return nil, errSessionGone
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rts[sid]
	if !ok {
		r = newRuntime(m, sid)
		m.rts[sid] = r
	}
	return r, nil
}

func (m *Manager) updateSession(sid string, fn func(*model.Session)) (model.Session, bool) {
	m.bmu.Lock()
	defer m.bmu.Unlock()
	before, _ := m.st.Session(sid)
	s, ok := m.st.UpdateSession(sid, func(x *model.Session) {
		fn(x)
		if x.AutoContinue != nil && continueOver(x) {
			x.AutoContinue = nil
		}
	})
	if ok && !reflect.DeepEqual(s, before) {
		m.pushSession(s)
		m.trackRun(before, s)
		m.noteChange(before, s)
		m.pendingFreed(before, s)
		m.tellWatchers(before, s)
	}
	return s, ok
}

func (m *Manager) setStatus(sid, status string) { m.setStatusOutcome(sid, status, turnFail{}) }

// turnFail is how a turn that just ended failed (see turnFailure).
type turnFail struct {
	// "" (it didn't), "error" or "limit"; or, going to StatusError,
	// "interrupted": Collie stopped the agent at work (see interruptedText).
	kind     string
	resetsAt int64
	// again: "limit" once more, right as Collie went on after it as asked
	// (see triedInVain).
	again bool
}

// setStatusOutcome is setStatus for the end of a turn, with how it ended.
func (m *Manager) setStatusOutcome(sid, status string, f turnFail) {
	// Whether the turn this ends (if it does) is for Home to tell the
	// owner about: worked out first, as it reads other sessions.
	var homeTells bool
	// Starting to wait on a question: whether the owner's notification of
	// it waits for their Home agent first (see home_answers.go).
	var homeMay int64
	var waits string
	var asking *model.Asking
	if status == model.StatusWaiting {
		waits, asking = m.asking(sid)
	}
	// Whether Collie goes on by itself after a usage limit.
	var goOn *model.AutoContinue
	if cur, ok := m.st.Session(sid); ok {
		if f.kind == "limit" {
			if f.resetsAt == 0 {
				f.resetsAt = m.limitResets(cur)
			}
			goOn = m.continueAfter(cur, f)
		}
		if turnEnds(cur.Status, status) {
			homeTells = m.homeTells(cur, f) || status == model.StatusIdle && f.kind == "" && m.reportsRun(cur)
		}
		if status == model.StatusWaiting && cur.Status != model.StatusWaiting {
			homeMay = m.homeMayAnswerUntil(cur)
		}
	}
	// A turn starting: the room's crew member for it, unless another took it.
	crew, newCrew := 0, false
	if status == model.StatusStarting || status == model.StatusRunning {
		m.crewMu.Lock()
		defer m.crewMu.Unlock()
		crew, newCrew = m.startCrew(sid)
	}
	var prev string
	s, ok := m.updateSession(sid, func(s *model.Session) {
		prev = s.Status
		s.Status = status
		s.Waits, s.Asking = waits, asking
		if newCrew {
			s.Crew = crew
		}
		if prev != status {
			// Only with news: until then the session stays unread for what
			// it was, and Home the one that tells the owner of it.
			switch statusEvent(prev, status) {
			case "done", "error":
				s.HomeTells = homeTells
			case "waiting":
				s.HomeTells = false
			}
			s.HomeMayAnswer = 0
			if status == model.StatusWaiting {
				s.HomeMayAnswer = homeMay
			}
		}
		switch status {
		case model.StatusIdle:
			if prev == model.StatusRunning || prev == model.StatusWaiting {
				markUnread(s)
				s.UpdatedAt = model.NowMs()
				s.Failed, s.ResetsAt = f.kind, f.resetsAt
				if s.AutoContinue = goOn; s.AutoOff || (goOn != nil && s.AutoSent >= maxAutoSent) {
					s.AutoContinue = nil
				}
			}
		case model.StatusWaiting:
			markUnread(s)
			s.UpdatedAt = model.NowMs()
			s.Failed, s.ResetsAt = "", 0
		case model.StatusStarting, model.StatusRunning:
			s.Failed, s.ResetsAt = "", 0
		case model.StatusError:
			// News until seen, like a turn's end: the web app shows a
			// failure only while it is unread.
			if prev != model.StatusError {
				markUnread(s)
				s.UpdatedAt = model.NowMs()
			}
		}
		if !inTurn(status) {
			s.Activity, s.ActivityLabel = "", ""
		}
	})
	ev := statusEvent(prev, status)
	if ev == "done" && s.Failed != "" {
		ev = "error" // the turn ended, but with an error
	}
	if ok && ev == "waiting" && s.HomeMayAnswer > 0 {
		m.holdQuestion(sid, s.HomeMayAnswer)
	} else if ok && ev != "" && m.Notify != nil && !s.HomeTells && (!s.Quiet || ev == "waiting") {
		m.goBg(func() { m.notifyStatus(s, ev) })
	}
}

// turnEnds: going from prev to status ends the agent's turn (or its try
// at one, when it fails to start).
func turnEnds(prev, status string) bool {
	if ev := statusEvent(prev, status); ev == "done" || ev == "error" {
		return true
	}
	return status == model.StatusStopped && (prev == model.StatusStarting || prev == model.StatusRunning || prev == model.StatusWaiting)
}

// homeTells reports whether the owner hears how the session's turn that
// is ending went from their Home agent rather than from Collie: Home
// started the turn (see Runtime.endTurn), and one of the owner's Home
// conversations watches the session (see homeFollows). Collie still tells
// the owner directly
//   - when the session waits for an approval or an answer (that is not a
//     turn end): only they can give it;
//   - when the turn hit the plan's usage limit: Home most likely runs on
//     the same plan, so it couldn't tell them, and they decide whether to
//     wait or switch;
//   - when Collie cut the turn off, stopping the agent's container or
//     itself (see ReportRestart): the work stays stopped until someone
//     sends a message, and that is rare.
func (m *Manager) homeTells(s model.Session, f turnFail) bool {
	m.mu.Lock()
	r := m.rts[s.ID]
	m.mu.Unlock()
	if r == nil || !r.endTurn() { // ends the turn's count either way
		return false
	}
	return f.kind != "limit" && f.kind != "interrupted" && m.homeFollows(s)
}

// markUnread makes the session unread for everyone: nobody has seen it
// since now.
func markUnread(s *model.Session) {
	s.UnreadAt = max(model.NowMs(), s.UnreadAt+1)
	s.SeenBy = nil
}

// statusEvent names the status changes a session's owner is told about.
func statusEvent(prev, status string) string {
	switch {
	case prev == status:
		return ""
	case status == model.StatusWaiting:
		return "waiting"
	case status == model.StatusIdle && (prev == model.StatusRunning || prev == model.StatusWaiting):
		return "done"
	case status == model.StatusError:
		return "error"
	}
	return ""
}

func (m *Manager) notifyStatus(s model.Session, ev string) {
	if ev == "waiting" {
		ev, _ = m.asking(s.ID)
	}
	m.Notify(s, ev)
}

// ---- sessions ----

// sealable are the agents a session can be sealed off with
// (CreateSessionReq.Seal): those whose sign-in Collie puts into a sealed
// home (sandbox.SealPrefix).
var sealable = []string{"claude", "codex", "antigravity"}

type CreateSessionReq struct {
	ProjectID string   `json:"projectId"`
	Shared    *bool    `json:"shared"` // group projects: visible to the group (default true)
	Agent     string   `json:"agent"`
	Mode      string   `json:"mode"`
	Model     string   `json:"model"`
	Effort    string   `json:"effort"`
	Title     string   `json:"title"`
	Prompt    string   `json:"prompt"`
	Images    []string `json:"images"`
	Files     []string `json:"files"`
	Worktree  bool     `json:"worktree"`
	// Issue is the issue the session works on (its id or key): one of
	// the project's, out of Triage. The session's worktree branch is
	// named after it, and starting moves it to In Progress.
	Issue string `json:"issue"`
	// FromRev, with Worktree, is the revision (a commit, branch or tag) the
	// session's worktree branches from instead of the project's HEAD. Only
	// for callers in Go: ContinueSession sets it to the session it
	// continues.
	FromRev string `json:"-"`
	// fromOwner, with FromRev a branch, is the member whose own
	// repository it is in (see ownrepo.go).
	fromOwner string
	// Created, if set, is called once the session exists, before its first
	// message goes out: Home's start_session watches it from its first
	// turn on.
	Created func(model.Session) `json:"-"`
	// Quiet, only for callers in Go that run the session unattended:
	// Session.Quiet. The caller watches how the session's turns end
	// (OnChange) and tells its owner what matters itself.
	Quiet bool `json:"-"`
	// Seal, only for callers in Go: Session.Sealed. For an agent that
	// mustn't see what its owner's other sessions in the project may have
	// left in the container (their conversations, files and worktrees). It needs a worktree, a container and an agent
	// whose sign-in Collie puts into its home of its own (sealable).
	Seal bool `json:"-"`
	// Set by schedules: the new session's id, and the schedule starting it.
	id, schedule string
	// Set by ContinueSession: the session continued.
	from string
	// Set by Home's start_session and the runs of schedules Home made:
	// Session.StartedByHome.
	home string
}

func (m *Manager) CreateSession(a Actor, req CreateSessionReq) (model.Session, error) {
	return m.createSession(a, req, "")
}

// createSession: via marks the first message as sent by the Home agent
// ("home") or a schedule ("schedule").
func (m *Manager) createSession(a Actor, req CreateSessionReq, via string) (model.Session, error) {
	p, err := m.visibleProject(a.ID, req.ProjectID)
	if err != nil {
		return model.Session{}, err
	}
	if !m.reaches(a, p) {
		return model.Session{}, ErrNotFound // a Home agent, behind its paddock's wall
	}
	if m.homeShut(p) && !paddockAgent(req.Agent) {
		return model.Session{}, errPaddockAgent
	}
	if m.PaddockHostRun(p) {
		return model.Session{}, errPaddockHostRun
	}
	if req.FromRev != "" && !req.Worktree {
		return model.Session{}, errors.New("a session starts from a given revision only in a worktree of its own")
	}
	if req.Seal {
		switch {
		case !req.Worktree:
			return model.Session{}, errors.New("a sealed session needs a worktree of its own")
		case !p.Isolated() || p.Home:
			return model.Session{}, errors.New("a session is sealed off only in a project's container")
		case !slices.Contains(sealable, req.Agent):
			return model.Session{}, errors.New("only Claude Code, Codex and Antigravity sessions can be sealed off")
		}
	}
	if !p.Isolated() && !a.Admin {
		return model.Session{}, errHostOnly
	}
	if err := projectReady(p); err != nil {
		return model.Session{}, err
	}
	if err := m.diskFull(); err != nil {
		return model.Session{}, err
	}
	if !agent.Known(req.Agent) {
		return model.Session{}, errUnknownAgent
	}
	if req.Mode == "" {
		req.Mode = agent.DefaultMode(req.Agent)
	}
	if !validMode(req.Agent, req.Mode) {
		return model.Session{}, fmt.Errorf("unknown mode %q", req.Mode)
	}
	req.Effort = strings.TrimSpace(req.Effort)
	if err := m.checkEffort(a.ID, req.Agent, req.Effort); err != nil {
		return model.Session{}, err
	}
	var iss model.Issue
	if strings.TrimSpace(req.Issue) != "" {
		if iss, err = m.issueForSession(a.ID, p, req.Issue); err != nil {
			return model.Session{}, err
		}
	}
	sid := cmp.Or(req.id, model.NewID())
	now := model.NowMs()
	s := model.Session{
		ID: sid, ProjectID: p.ID, Agent: req.Agent, Mode: req.Mode,
		Model: strings.TrimSpace(req.Model), Effort: req.Effort,
		Cwd: p.Path, Status: model.StatusStopped, CreatedAt: now, UpdatedAt: now,
		Title: strings.TrimSpace(req.Title), Owner: a.ID, Schedule: req.schedule, From: req.from,
		StartedByHome: req.home, Issue: iss.ID, Quiet: req.Quiet, Sealed: req.Seal,
	}
	if p.OwnerGroup != "" {
		s.Shared = req.Shared == nil || *req.Shared
	}
	if s.Title == "" && iss.ID != "" {
		s.Title = deriveTitle(iss.Key + " " + iss.Title)
	}
	if s.Title == "" {
		s.Title = deriveTitle(req.Prompt)
	}
	if req.Worktree {
		// Grouped per project; in an isolated project, its folder is in
		// the starter's folder of worktrees (sandbox/worktrees.go).
		wt := filepath.Join(m.st.WorktreesDir(), p.ID, sid)
		if err := os.MkdirAll(filepath.Dir(wt), 0o700); err != nil {
			return model.Session{}, err
		}
		branch := "collie/" + sid[:8]
		if iss.ID != "" {
			branch = issueBranch(iss.Key, sid)
		}
		base, own, err := m.newWorktree(p, a, sid, wt, branch, req)
		if err != nil {
			return model.Session{}, err
		}
		m.linkWorktree(p, a.ID, wt)
		s.Cwd, s.Worktree, s.Branch, s.Base, s.OwnRepo = wt, true, branch, base, own
	} else if p.Isolated() {
		// Read rather than asked of git in the container, which the agent
		// starts in afterwards, in the background.
		s.Branch = gitutil.HeadBranch(p.Path)
		s.StartCommit = gitutil.HeadCommitFile(p.Path)
	} else {
		s.Branch = gitutil.CurrentBranch(p.Path)
		s.StartCommit = gitutil.StartCommit(p.Path)
	}
	if s.Agent == "claude" {
		s.AgentRef = model.NewUUID()
	}
	m.crewMu.Lock()
	s.Crew = m.crewFor(s)
	m.bmu.Lock()
	m.st.PutSession(s)
	m.pushSession(s)
	m.tellWatchers(model.Session{}, s)
	m.bmu.Unlock()
	m.crewMu.Unlock()
	if iss.ID != "" {
		m.linkSession(a, map[string]string{"home": "home", "schedule": "collie"}[via], iss.ID, s)
	}
	if req.Created != nil {
		req.Created(s)
	}
	if strings.TrimSpace(req.Prompt) != "" || len(req.Images) > 0 || len(req.Files) > 0 {
		if err := m.send(a, sid, req.Prompt, req.Images, req.Files, via, Quoting{}); err != nil {
			return s, err
		}
	}
	s, _ = m.st.Session(sid)
	return s, nil
}

// Why a session can't get a worktree of its own (see gitutil.CheckWorktrees).
var (
	errNoRepo    = gitutil.ErrNoRepo
	errNoCommits = gitutil.ErrNoCommits
)

// initialAuthor authors the empty initial commit a repository without
// commits gets for its first worktree: whoever the actor's agents commit
// as there.
func (m *Manager) initialAuthor(a Actor, p model.Project) gitutil.Author {
	var name, email string
	if p.Isolated() && m.sb != nil {
		name, email = m.sb.GitIdentityIn(p.ID, a.ID)
	}
	if name == "" || email == "" {
		name, email = a.Name, sandbox.NoReplyEmail(a.Name)
	}
	// On the host, git's own identity there comes first.
	return gitutil.Author{Name: name, Email: email, PreferGit: !p.Isolated()}
}

// isRepo reports whether the project is a git repository. For an isolated
// one it only looks: git would read the repository's configuration, which
// its agents can write.
func isRepo(p model.Project) bool {
	if p.Isolated() {
		return gitutil.HasGitDir(p.Path)
	}
	return gitutil.IsRepo(p.Path)
}

func deriveTitle(prompt string) string {
	t := strings.TrimSpace(prompt)
	if i := strings.IndexByte(t, '\n'); i >= 0 {
		t = t[:i]
	}
	r := []rune(t)
	if len(r) > 60 {
		t = string(r[:59]) + "…"
	}
	if t == "" {
		t = "New session"
	}
	return t
}

func validMode(agentName, mode string) bool {
	for _, x := range agent.Modes[agentName] {
		if x.ID == mode {
			return true
		}
	}
	return agentName == "claude" && mode == "dontAsk"
}

func (m *Manager) Send(a Actor, sid, text string, imageIDs, fileIDs []string) error {
	return m.send(a, sid, text, imageIDs, fileIDs, "", Quoting{})
}

// SendQuoting is Send with comments of the session (see comments.go), or
// what the message replies to (see replies.go), quoted before the text:
// the agent gets them as part of the message.
func (m *Manager) SendQuoting(a Actor, sid, text string, imageIDs, fileIDs []string, q Quoting) error {
	return m.send(a, sid, text, imageIDs, fileIDs, "", q)
}

func (m *Manager) send(a Actor, sid, text string, imageIDs, fileIDs []string, via string, q Quoting) error {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return err
	}
	if !m.reachesSession(a, sess) {
		return ErrNotFound // a Home agent, behind its paddock's wall
	}
	if !m.sessionDrivable(sess) {
		return errOwnerGone
	}
	if err := m.hostCheck(a, sess); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	var imgs []agent.Image
	for _, id := range imageIDs {
		p, ok := m.UploadPath(id)
		if !ok {
			return fmt.Errorf("bad image id %q", id)
		}
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("image %q not found", id)
		}
		imgs = append(imgs, agent.Image{Path: p, Mime: mime.TypeByExtension(filepath.Ext(p))})
	}
	files, err := m.attachedFiles(fileIDs)
	if err != nil {
		return err
	}
	text = strings.TrimRight(text, " \t\r\n")
	quotes, err := m.quotesFor(sid, q.Comments)
	if err != nil {
		return err
	}
	replies, err := m.repliesFor(r, q.Replies)
	if err != nil {
		return err
	}
	if text == "" && len(imgs) == 0 && len(files) == 0 && len(quotes) == 0 {
		return errors.New("empty message")
	}
	if err := m.ownUnsent(a.ID, imageIDs, files); err != nil {
		return err
	}
	if via == "home" {
		if err := m.homeMaySend(r); err != nil {
			return err
		}
	}
	if err := m.claimSent(sid, imageIDs, files); err != nil {
		return err
	}
	it := &model.Item{ID: "u-" + model.NewID(), Kind: model.KindUser, Text: text, Images: imageIDs, Files: files, Done: true, By: a.ID, Via: via, Quotes: quotes, Replies: replies}
	m.postUser(r, sid, it, agent.Input{ItemID: it.ID, Text: m.quotedText(it), Images: imgs}, files)
	return nil
}

// postUser puts a message to the agent on the session's timeline, and
// hands it to the agent.
func (m *Manager) postUser(r *Runtime, sid string, it *model.Item, in agent.Input, files []model.File) {
	r.mu.Lock()
	r.ensureLoaded()
	r.put(it)
	r.sentBy(it.Via)
	m.updateSession(sid, func(s *model.Session) {
		s.UpdatedAt = model.NowMs()
		if s.Archived {
			s.Archived = false
		}
		// The work goes on with this message, not with one of Collie's own
		// (autosend.go), which count from the last a person wrote.
		s.AutoContinue = nil
		if it.Via == "" {
			s.AutoSent, s.AutoOff = 0, false
		}
	})
	r.mu.Unlock()
	if len(it.Quotes) > 0 {
		m.markQuoted(sid, it.ID, it.Quotes)
	}
	r.enqueue(in, files)
}

// hostCheck refuses non-admins commanding an agent that runs directly on
// the server (that would hand them Collie's own user account).
func (m *Manager) hostCheck(a Actor, s model.Session) error {
	p, ok := m.st.Project(s.ProjectID)
	if ok && !p.Isolated() && !a.Admin {
		return errHostOnly
	}
	if ok && m.PaddockHostRun(p) {
		return errPaddockHostRun
	}
	return nil
}

var errOwnerGone = errors.New("the person who started this session no longer has access to the project (or their account is disabled), so it is read-only")

func (m *Manager) Interrupt(a Actor, sid string) error {
	if _, err := m.ownSession(a.ID, sid); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	m.dropContinue(sid)
	d := r.driver()
	if d == nil {
		return nil
	}
	return d.Interrupt()
}

// StopTask stops one of the agent's background tasks.
func (m *Manager) StopTask(a Actor, sid, taskID string) error {
	if _, err := m.ownSession(a.ID, sid); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	d, ok := r.driver().(agent.TaskStopper)
	if !ok {
		return errors.New("the agent is not running anymore")
	}
	return d.StopTask(taskID)
}

func (m *Manager) Reply(a Actor, sid, askID string, rep agent.Reply) error {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return err
	}
	if !m.sessionDrivable(sess) {
		return errOwnerGone
	}
	if err := m.hostCheck(a, sess); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	d := r.driver()
	if d == nil {
		return errors.New("the agent is not running anymore; send a message to resume")
	}
	// The request as the agent knows it (see sink).
	id, ok := r.agentAskID(askID)
	if !ok {
		return errors.New("this request is no longer pending")
	}
	if err := d.Reply(id, r.inAgentsWords(askID, rep)); err != nil {
		return err
	}
	r.answeredBy(askID, a.ID)
	// Who answered what, at the same point as the card's "answered by".
	m.record(a, m.sessionEntry(sess, audit.Entry{Action: audit.Approval,
		Detail: map[string]any{"tool": r.askTool(askID), "answer": answerKind(rep), "option": rep.Option}}))
	return nil
}

// answerKind is what an answer to an agent's request amounts to: allow,
// always (for the rest of the session), deny, or answer (to a question).
func answerKind(rep agent.Reply) string {
	switch rep.Option {
	case "allow", "approve", "approve_accept", "turn":
		return "allow"
	case "always", "session":
		return "always"
	case "deny":
		return "deny"
	}
	return "answer"
}

type PatchSessionReq struct {
	Shared *bool   `json:"shared"`
	Title  *string `json:"title"`
	Mode   *string `json:"mode"`
	Model  *string `json:"model"`
	// Effort: only OpenCode's can change once the session exists.
	Effort   *string `json:"effort"`
	Archived *bool   `json:"archived"`
}

type modelSetter interface{ SetModel(string) error }

// effortSetter is an agent whose effort can change while it runs, together
// with its model (nil: as it is). It returns the effort it has then.
type effortSetter interface {
	SetEffort(effort string, model *string) (string, error)
}

func (m *Manager) Patch(a Actor, sid string, req PatchSessionReq) (model.Session, error) {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return s, err
	}
	if req.Shared != nil {
		p, _ := m.st.Project(s.ProjectID)
		if p.OwnerGroup == "" {
			return s, errors.New("only sessions in group projects can be shared")
		}
	}
	r, err := m.runtime(sid)
	if err != nil {
		return s, err
	}
	if req.Mode != nil && *req.Mode != s.Mode {
		if !validMode(s.Agent, *req.Mode) {
			return s, fmt.Errorf("unknown mode %q", *req.Mode)
		}
		if d := r.driver(); d != nil {
			if err := d.SetMode(*req.Mode); err != nil {
				return s, err
			}
		}
	}
	if req.Model != nil && s.Agent == "claude" {
		p, _ := m.st.Project(s.ProjectID)
		req.Model = new(m.claudeModel(p, s.Owner, strings.TrimSpace(*req.Model)))
	}
	if req.Effort != nil {
		effort := pickSetting(*req.Effort, "")
		req.Effort = nil
		if effort != s.Effort {
			if s.Agent != "opencode" {
				return s, errors.New("this agent's effort can't be changed once its session runs")
			}
			if err := m.checkEffort(s.Owner, s.Agent, effort); err != nil {
				return s, err
			}
			req.Effort = &effort
		}
	}
	if d, ok := r.driver().(effortSetter); ok && d != nil && req.Effort != nil {
		var to *string
		if req.Model != nil && *req.Model != s.Model {
			to = req.Model
		}
		effort, err := d.SetEffort(*req.Effort, to)
		if err != nil {
			return s, err
		}
		req.Effort = &effort
	} else if req.Model != nil && *req.Model != s.Model {
		if d, ok := r.driver().(modelSetter); ok && d != nil {
			if err := d.SetModel(*req.Model); err != nil {
				return s, err
			}
		}
	}
	before := s
	s, _ = m.updateSession(sid, func(x *model.Session) {
		if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
			x.Title = strings.TrimSpace(*req.Title)
		}
		if req.Mode != nil {
			x.Mode = *req.Mode
		}
		if req.Model != nil {
			x.Model = strings.TrimSpace(*req.Model)
		}
		if req.Effort != nil {
			x.Effort = *req.Effort
		}
		if req.Archived != nil {
			x.Archived = *req.Archived
		}
		if req.Shared != nil {
			x.Shared = *req.Shared
		}
	})
	for _, c := range []struct {
		changed bool
		action  string
		detail  map[string]any
	}{
		{req.Mode != nil && *req.Mode != before.Mode, audit.SessionMode, map[string]any{"mode": s.Mode, "was": before.Mode, "agent": s.Agent}},
		{req.Model != nil && s.Model != before.Model, audit.SessionModel, map[string]any{"model": s.Model, "was": before.Model, "agent": s.Agent}},
		{s.Effort != before.Effort && req.Effort != nil, audit.SessionEffort, map[string]any{"effort": s.Effort, "was": before.Effort, "agent": s.Agent}},
		{req.Archived != nil && *req.Archived != before.Archived, audit.SessionArchive, map[string]any{"archived": s.Archived}},
		{req.Shared != nil && *req.Shared != before.Shared, audit.SessionShare, map[string]any{"shared": s.Shared}},
	} {
		if c.changed {
			m.record(a, m.sessionEntry(s, audit.Entry{Action: c.action, Detail: c.detail}))
		}
	}
	return s, nil
}

// Seen marks the session read for the user (only them: the others who
// see it keep their own read state).
func (m *Manager) Seen(a Actor, sid string) {
	if m.remoteID(sid) {
		m.remote.Seen(a, sid)
		return
	}
	if s, err := m.visibleSession(a.ID, sid); err != nil || !s.UnreadFor(a.ID) {
		return
	}
	m.updateSession(sid, func(x *model.Session) {
		if !x.UnreadFor(a.ID) {
			return
		}
		// A new map: copies handed out earlier share the old one.
		seen := make(map[string]int64, len(x.SeenBy)+1)
		maps.Copy(seen, x.SeenBy)
		seen[a.ID] = x.UnreadAt
		x.SeenBy = seen
	})
}

func (m *Manager) Stop(a Actor, sid string) error {
	if _, err := m.ownSession(a.ID, sid); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	m.dropContinue(sid)
	m.goBg(r.stop)
	return nil
}

func (m *Manager) DeleteSession(a Actor, sid string, removeWorktree bool) error {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return err
	}
	if err := m.deleteSession(sid, removeWorktree); err != nil {
		return err
	}
	m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.SessionDelete, Detail: map[string]any{"worktree": removeWorktree}}))
	return nil
}

func (m *Manager) deleteSession(sid string, removeWorktree bool) error {
	// Not while its worktree is removed or made again, or a message
	// gets to its agent.
	unlock := m.wtLock(sid)
	defer unlock()
	return m.deleteSessionLocked(sid, removeWorktree)
}

// deleteSessionLocked is deleteSession with the session's worktree lock
// held.
func (m *Manager) deleteSessionLocked(sid string, removeWorktree bool) error {
	s, ok := m.st.Session(sid)
	if !ok {
		return errSessionGone
	}
	var rf refs
	if r, err := m.runtime(sid); err == nil {
		r.stop()
		rf = r.refs()
	}
	if p, ok := m.st.Project(s.ProjectID); ok && s.Worktree {
		switch {
		case removeWorktree:
			m.removeWorktree(p, s)
		case s.WorktreeRemoved && m.worktreeFolderGone(s):
			// The branch stays; what kept its commits for making the
			// worktree again goes.
			_, _ = m.git(p, s.Owner, false).RetireWorktree(m.sessionRepo(p, s), s.Cwd, gitutil.RetireOpts{DropRef: gitutil.KeepRef(s.ID)})
		}
	}
	if p, ok := m.st.Project(s.ProjectID); ok && s.Sealed {
		m.goBg(func() { m.dropSealed(p, s) })
	}
	m.mu.Lock()
	delete(m.rts, sid)
	m.mu.Unlock()
	m.deleteAttachments(s, rf)
	m.stopChecks(s)
	_ = os.RemoveAll(m.checksDir(sid))
	m.st.DeleteSession(sid)
	m.runDeleted(s)
	m.dropBook(sid)
	m.dropWtLock(sid)
	m.pushSessionDeleted(sid)
	m.bmu.Lock()
	m.tellWatchers(s, model.Session{})
	m.bmu.Unlock()
	return nil
}

func (m *Manager) Items(a Actor, sid string, before, limit int) ([]*model.Item, int, error) {
	if _, err := m.visibleSession(a.ID, sid); err != nil {
		return nil, 0, err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return nil, 0, err
	}
	items, start := r.page(before, limit)
	return items, start, nil
}

// Changes is what a session changed, for its Changes tab: since its
// worktree branch was made, or since it started in the project folder
// (commits and uncommitted work alike).
func (m *Manager) Changes(a Actor, sid string) (*gitutil.Changes, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return nil, ErrNotFound
	}
	return m.sessionChanges(a, s, p, gitutil.DiffOpts{})
}

// sessionChanges diffs the session's folder as o says, by default from
// where the session began (see Changes), or from where its branch meets
// the remote's default branch when that is later (gitutil.DiffOpts.
// Upstream). A session from before Collie recorded where it began, or
// whose start commit is gone (history rewritten), gets its uncommitted
// changes.
// WorktreeStatus is what removing a session's worktree (deleting the
// session) would affect: uncommitted files are lost; the branch, with the
// session's commits (pushed or not), stays.
type WorktreeStatus struct {
	Worktree bool `json:"worktree"`
	// Removed: its folder was removed already (with nothing uncommitted).
	Removed     bool   `json:"removed,omitempty"`
	Branch      string `json:"branch,omitempty"`
	Uncommitted int    `json:"uncommitted"`
	Commits     int    `json:"commits"`
	Unpushed    int    `json:"unpushed"`
}

// WorktreeStatus says what deleting the session would lose, for the
// question asked before.
func (m *Manager) WorktreeStatus(a Actor, sid string) (WorktreeStatus, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return WorktreeStatus{}, err
	}
	if !s.Worktree {
		return WorktreeStatus{}, nil
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return WorktreeStatus{}, ErrNotFound
	}
	out := WorktreeStatus{Worktree: true, Branch: s.Branch, Removed: s.WorktreeRemoved}
	if s.WorktreeRemoved {
		return out, nil
	}
	ops := m.sessionGit(p, s, a.ID)
	ch, err := ops.Diff(s.Cwd, gitutil.DiffOpts{})
	if err != nil {
		return out, err
	}
	out.Uncommitted = len(ch.Files)
	if s.Base != "" {
		if ch, err := ops.Diff(s.Cwd, gitutil.DiffOpts{Base: s.Base, Upstream: true}); err == nil {
			out.Commits, out.Unpushed = len(ch.Commits), ch.Unpushed
		}
	}
	return out, nil
}

func (m *Manager) sessionChanges(a Actor, s model.Session, p model.Project, o gitutil.DiffOpts) (*gitutil.Changes, error) {
	if err := worktreeThere(s); err != nil {
		return nil, err
	}
	ops := m.sessionGit(p, s, a.ID)
	if o != (gitutil.DiffOpts{}) {
		return ops.Diff(s.Cwd, o)
	}
	base, since := s.Base, "branch"
	if base == "" {
		base, since = s.StartCommit, "start"
	}
	if base == "" {
		return ops.Diff(s.Cwd, o)
	}
	// What the remote's default branch had already is not the session's
	// work: compared from where they meet, as a pull request would be.
	ch, err := ops.Diff(s.Cwd, gitutil.DiffOpts{Base: base, Upstream: true})
	if errors.Is(err, gitutil.ErrUnknownCommit) {
		return ops.Diff(s.Cwd, gitutil.DiffOpts{})
	}
	if err == nil && ch.Base != "" {
		ch.Since = since
	}
	return ch, err
}

// Subscribe registers the client for a session's live events and queues a
// snapshot first, atomically, so no event is lost or duplicated.
func (m *Manager) Subscribe(c *Client, sid string) error {
	if m.remoteID(sid) {
		if ok, err := m.remote.Subscribe(c, sid); ok || err != nil {
			return err
		}
	}
	if err := m.subscribe(c, sid); err != nil {
		return err
	}
	m.sendThreads(c, sid)
	return nil
}

func (m *Manager) subscribe(c *Client, sid string) error {
	if _, err := m.visibleSession(c.UserID, sid); err != nil {
		return err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	snap := r.snapshot(300)
	b, err := jsonMarshal(snap)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.subs[sid] = true
	c.mu.Unlock()
	// Access is checked again once the subscription is on the list, where
	// losing it (pushSession, Revalidate) takes it off.
	if _, err := m.visibleSession(c.UserID, sid); err != nil {
		c.unsubscribe(sid)
		return err
	}
	c.enqueue(b)
	return nil
}

func (m *Manager) Unsubscribe(c *Client, sid string) {
	if m.remoteID(sid) {
		m.remote.Unsubscribe(c, sid)
	}
	c.mu.Lock()
	delete(c.subs, sid)
	c.mu.Unlock()
}

// Shutdown stops every agent process. Their sessions keep their status,
// so that the next start can tell those that were at work (see
// interruptedByRestart).
func (m *Manager) Shutdown() {
	m.shutdown.Store(true)
	m.mu.Lock()
	rts := make([]*Runtime, 0, len(m.rts))
	for _, r := range m.rts {
		rts = append(rts, r)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, r := range rts {
		wg.Add(1)
		go func() { defer wg.Done(); r.stop() }()
	}
	wg.Wait()
	_ = m.st.Flush()
}

// BusySessions counts the sessions a restart would interrupt: agents that
// are starting or working, those with work running in the background (a
// dev server, a build), those waiting for an answer — unless the
// question has gone unanswered for longer than staleWaiting — and those
// with a check running.
func (m *Manager) BusySessions(staleWaiting time.Duration) int {
	cutoff := model.NowMs() - staleWaiting.Milliseconds()
	n := 0
	for _, s := range m.st.Sessions() {
		switch {
		case s.Status == model.StatusStarting, s.Status == model.StatusRunning:
			n++
		case s.Status == model.StatusWaiting && s.UpdatedAt >= cutoff:
			n++
		case len(s.Tasks) > 0 && s.Status != model.StatusStopped && s.Status != model.StatusError:
			n++ // background work dies with the agent process
		case slices.ContainsFunc(s.Checks, func(c model.Check) bool { return c.Status == model.CheckRunning }):
			n++
		}
	}
	return n
}

// AtWork reports whether an agent is starting or working on a turn, or a
// check is running: work that ends by itself. (Not background work such as
// a dev server, which may run for days, nor questions waiting for the
// user.)
func (m *Manager) AtWork() bool {
	for _, s := range m.st.Sessions() {
		if s.Status == model.StatusStarting || s.Status == model.StatusRunning ||
			slices.ContainsFunc(s.Checks, func(c model.Check) bool { return c.Status == model.CheckRunning }) {
			return true
		}
	}
	return false
}

// Activity is how many of someone's sessions are at work and waiting.
type Activity struct {
	// Working: their agents are starting or running a turn.
	Working int
	// Waiting: they wait for an answer (an approval or a question).
	Waiting int
}

// ActivityByOwner counts the sessions at work and waiting, by owner.
func (m *Manager) ActivityByOwner() map[string]Activity {
	out := map[string]Activity{}
	m.st.EachSession(func(x *model.Session) {
		a := out[x.Owner]
		switch x.Status {
		case model.StatusStarting, model.StatusRunning:
			a.Working++
		case model.StatusWaiting:
			a.Waiting++
		default:
			return
		}
		out[x.Owner] = a
	})
	return out
}

// PreviewsInUse counts the containers (and host-run sessions' owners)
// whose dev servers someone had open in a preview within the last d.
func (m *Manager) PreviewsInUse(d time.Duration) int {
	m.ctrMu.Lock()
	defer m.ctrMu.Unlock()
	n := 0
	for _, at := range m.previewUsed {
		if time.Since(at) < d {
			n++
		}
	}
	return n
}

// reaper stops idle agent processes and unloads unused timelines.
func (m *Manager) reaper() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	stop := m.bg.stopped()
	var swept time.Time
	tick := 0
	for {
		select {
		case <-t.C:
		case <-stop:
			return
		}
		if tick++; tick%2 == 0 {
			m.checkOOM()
		}
		if time.Since(swept) > time.Hour {
			m.sweepAttachments()
			m.sweepChecks()
			m.cleanMu.Lock()
			m.expireArchived(time.Now())
			m.cleanMu.Unlock()
			swept = time.Now()
		}
		m.mu.Lock()
		rts := make([]*Runtime, 0, len(m.rts))
		for _, r := range m.rts {
			rts = append(rts, r)
		}
		m.mu.Unlock()
		for _, r := range rts {
			s, ok := m.st.Session(r.id)
			if !ok {
				continue
			}
			r.mu.Lock()
			idleFor := time.Since(r.lastActive)
			d := r.drv
			// Background tasks die with the agent process, and it is the one
			// told when they end: keep it while any are running.
			if d != nil && m.cfg.IdleTimeout > 0 && idleFor > m.cfg.IdleTimeout && s.Status == model.StatusIdle && len(s.Tasks) == 0 {
				r.closing = true
				m.goBg(d.Close)
			}
			if d == nil && r.loaded && idleFor > 20*time.Minute && m.hub.subscribers(r.id) == 0 {
				r.items, r.idx, r.loaded = nil, map[string]int{}, false
			}
			r.mu.Unlock()
		}
		m.reapContainers()
		// E.g. an image that was updated meanwhile.
		m.applyPendingIn("")
	}
}

// reapContainers stops project containers nothing has used for a while.
func (m *Manager) reapContainers() {
	if m.sb == nil || m.cfg.IdleTimeout <= 0 {
		return
	}
	m.ctrMu.Lock()
	ids := make([]string, 0, len(m.ctrActive))
	for id := range m.ctrActive {
		ids = append(ids, id)
	}
	m.ctrMu.Unlock()
	for _, id := range ids {
		if pid, uid, _ := strings.Cut(id, "/"); m.projectBusy(pid, uid) || m.atWork(pid, uid) {
			m.ctrMu.Lock()
			m.ctrActive[id] = time.Now()
			m.ctrMu.Unlock()
			continue
		}
		m.ctrMu.Lock()
		last := m.ctrActive[id]
		m.ctrMu.Unlock()
		if time.Since(last) < m.cfg.IdleTimeout {
			continue
		}
		pid, uid, _ := strings.Cut(id, "/")
		m.stopAgents(pid, uid, whyIdle, "") // none, unless one got in just now
		if err := m.sb.Stop(pid, uid, false); err != nil {
			log.Printf("stop idle container %s: %v", id, err)
		}
		m.forgetContainer(pid, uid)
	}
}
