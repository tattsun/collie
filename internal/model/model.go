// Package model holds the data types shared between the store, the agent
// drivers, the session runtime and the HTTP layer.
package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"
)

type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	CreatedAt int64  `json:"createdAt"`
	// Owner: exactly one of OwnerUser / OwnerGroup is set.
	OwnerUser  string `json:"ownerUser,omitempty"`
	OwnerGroup string `json:"ownerGroup,omitempty"`
	CreatedBy  string `json:"createdBy,omitempty"`
	// Runtime is where agents run: "container" (isolated, one rootless
	// Podman container per project) or "host" ("" = host, for projects
	// created before isolation existed).
	Runtime string `json:"runtime,omitempty"`
	Memory  string `json:"memory,omitempty"` // container limits; "" = server default
	CPUs    string `json:"cpus,omitempty"`
	Pids    int    `json:"pids,omitempty"`
	// Nested lets the project's containers run Podman inside (see
	// sandbox/nested.go); an admin decision, as it widens what agents reach.
	Nested bool `json:"nested,omitempty"`
	// GPU is a device of the server's the project's containers get, by its
	// CDI name ("nvidia.com/gpu=all"; see sandbox/gpu.go), "" none. An
	// admin decision, as it lets agents reach the GPU's kernel driver; a
	// Home's is its user's, who has to be an admin to give it one.
	GPU string `json:"gpu,omitempty"`
	// Network is what the project's containers can connect to: "" the
	// internet (as far as the server's firewall allows), NetAllowlist only
	// the hosts in NetAllow and the agents' own services (sandbox/network.go).
	Network  string   `json:"network,omitempty"`
	NetAllow []string `json:"netAllow,omitempty"`
	// Image is the agent image the project's containers run: "" follows the
	// server's default, "standard" is Collie's own, anything else the ID of
	// an admin-defined image (see sandbox/images.go).
	Image string `json:"image,omitempty"`
	// CheckCommand is what checks a session's committed work in a new
	// container (session/checks.go), as a shell command line: the tests,
	// say. "" = no check.
	CheckCommand string `json:"checkCommand,omitempty"`
	// Home marks a user's Home: a workspace outside any project where the
	// Home agent chats with the user and coordinates their project agents.
	Home bool `json:"home,omitempty"`
	// Paddock is the paddock the project is in ("" the default one; see
	// Paddock), and for a Home, the paddock it is the user's Home in.
	// PaddockAt is when the project went into it (0: it has always been
	// there).
	Paddock   string `json:"paddock,omitempty"`
	PaddockAt int64  `json:"paddockAt,omitempty"`
	// Left is set on a Home in a group's paddock once its user left the
	// group (or was removed from it): Collie holds it for the admins,
	// hidden from the user for good, also should they join again (they get
	// a new Home there then). Only an admin exports it, gives it back or
	// deletes it (session/paddock_leave.go).
	Left *HomeLeft `json:"left,omitempty"`
	// GitHubOwners are the GitHub accounts that owned its repository's
	// remotes when Collie last noted them: when it was made in, cloned
	// into or moved into a paddock, or the paddock's owner asked. Its
	// paddock's GitHubOwners are those of its projects. (Replaced whole,
	// never changed in place.)
	GitHubOwners []string `json:"githubOwners,omitempty"`

	Git bool `json:"git"` // checked again at every start
	// A project made from a repository: Status is "cloning" while the
	// clone runs and "error" once it failed, with the reason (secrets
	// taken out) in Error. CloneURL, without credentials, is where it is
	// cloned from, to clone it again; all three are cleared once it's
	// cloned.
	Status   string `json:"status,omitempty"`
	Error    string `json:"error,omitempty"`
	CloneURL string `json:"cloneUrl,omitempty"`
	// Pending lists the users whose container for the project still runs
	// with older settings or an older image: it was in use when they
	// changed, and restarts once nothing is at work in it (or when someone
	// restarts it). It lives only as long as the containers (see
	// session/pending.go).
	Pending []string `json:"pending,omitempty"`
	// Elsewhere is set, by a build that shows projects of another server
	// (session.Remote), on those: where they run. Never stored.
	Elsewhere *Elsewhere `json:"elsewhere,omitempty"`
}

// HomeLeft says when and from where a Home's user left (Project.Left):
// the group, and the paddock's name then (it stays after the paddock
// goes).
type HomeLeft struct {
	At          int64  `json:"at"`
	Group       string `json:"group"`
	PaddockName string `json:"paddockName"`
}

// Elsewhere is where a project of another server runs.
type Elsewhere struct {
	Name string `json:"name"` // the server's, as users know it
	// GPUs are the devices there a project's containers may get (see GPU).
	GPUs []string `json:"gpus,omitempty"`
	// Issues: this server keeps the project's issues (see
	// session.IssueProjects), so they work as for its own projects.
	Issues bool `json:"issues,omitempty"`
	// Offline: the server can't be reached now. What it last told shows,
	// and what is asked of the project there fails until it is back.
	Offline bool `json:"offline,omitempty"`
}

// Paddock walls some of a user's or a group's projects off for their Home
// agents. Each user has a Home in each paddock they see (one Project with
// Home set and this Paddock), which sees and acts on that paddock's
// projects only, and reaches out only to the agents' own services and the
// hosts on NetAllow. The default paddock, where every project starts, is
// no Paddock: its id is "", and its Home is the one every user has.
// People see all their projects, whatever the paddock: the wall is for
// Home agents.
type Paddock struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Owner: exactly one of OwnerUser / OwnerGroup is set. Only projects
	// with the same owner go into it; its owner (the user, or the
	// group's owners) manages it.
	OwnerUser  string `json:"ownerUser,omitempty"`
	OwnerGroup string `json:"ownerGroup,omitempty"`
	// NetAllow lists what its Homes may connect to besides the agents'
	// own services (see package egress for the form of an entry).
	NetAllow []string `json:"netAllow,omitempty"`
	// HomeNet is what its Homes reach: "" only the agents' services and
	// NetAllow, through Collie's proxy (the default), or PaddockInternet
	// the whole internet, as the default paddock's Home does. Either way,
	// what they can sign in to and read stays the paddock's.
	HomeNet string `json:"homeNet,omitempty"`
	// GitHubOwners are the GitHub accounts that own its projects'
	// repositories (their remotes): what a GitHub connection used in it
	// should reach, and no more. They are what its projects' GitHubOwners
	// say: each noted when that project is made in it, finishes cloning
	// or moves in, and all of them when its owner asks; never on Collie's
	// own from what agents may have written since.
	GitHubOwners []string `json:"githubOwners,omitempty"`
	// GitHubFitOnly: a GitHub connection is used in it only while it
	// reaches nothing but GitHubOwners' repositories (as last checked):
	// otherwise its member has no GitHub there.
	GitHubFitOnly bool `json:"githubFitOnly,omitempty"`
	// Secrets names its secrets: variables its owner sets for every
	// member's Home and sessions in it. Their values are kept by the
	// sandbox, and Collie hands them back to nobody (the members'
	// processes there get them).
	Secrets []string `json:"secrets,omitempty"`
	// AllowOwn: each member may bring in MCP servers and plugins of
	// their own (those they turn on there); AllowConnectors: claude.ai's
	// connectors and Codex's apps (each member who turns them on there).
	// Off, none comes in.
	AllowOwn        bool `json:"allowOwn,omitempty"`
	AllowConnectors bool `json:"allowConnectors,omitempty"`
	// GroupPlugins: of its group's plugins (name@marketplace), those its
	// projects get (its Homes, each member's own, get none).
	GroupPlugins []string `json:"groupPlugins,omitempty"`
	CreatedBy    string   `json:"createdBy,omitempty"`
	CreatedAt    int64    `json:"createdAt"`
	UpdatedAt    int64    `json:"updatedAt"`
}

// PaddockInternet is Paddock.HomeNet for Homes on the whole internet.
const PaddockInternet = "internet"

// Project.Status values.
const (
	ProjectCloning     = "cloning"
	ProjectCloneFailed = "error"
)

// Isolated reports whether the project's agents run in a container.
func (p *Project) Isolated() bool { return p.Runtime == "container" }

// NetAllowlist is Project.Network for a project whose containers reach only
// the hosts on its list.
const NetAllowlist = "allowlist"

// Allowlisted reports whether the project's containers reach only the
// hosts on its allowlist.
func (p *Project) Allowlisted() bool { return p.Isolated() && p.Network == NetAllowlist }

// Session statuses.
const (
	StatusStarting = "starting"
	StatusRunning  = "running"
	StatusWaiting  = "waiting" // blocked on an approval / question
	StatusIdle     = "idle"    // process alive, turn finished
	StatusStopped  = "stopped" // no process; resumes on next message
	StatusError    = "error"
)

// Session.Waits values: what a waiting session waits for.
const (
	WaitsApproval = "approval"
	WaitsQuestion = "question"
)

// Asking is what a waiting session's latest open request asks.
type Asking struct {
	// Text is the (first) question; or what an approval is for, in the
	// agent's words, as the request's card is headed.
	Text string `json:"text,omitempty"`
	// Tool and Detail stand for an approval that doesn't say what it is
	// for: the tool, and what it is to work on (a command, a file, an
	// address).
	Tool   string `json:"tool,omitempty"`
	Detail string `json:"detail,omitempty"`
	// More is how many other questions and approvals wait with it.
	More int `json:"more,omitempty"`
}

type Session struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Agent     string `json:"agent"` // "claude" | "codex"
	Title     string `json:"title"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	Mode      string `json:"mode"`
	Cwd       string `json:"cwd"`
	Worktree  bool   `json:"worktree,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Base      string `json:"base,omitempty"` // commit the worktree branch was created from
	// OwnRepo: the worktree is from its owner's own repository for the
	// project (group projects; gitutil/ownrepo.go), so its branch and
	// commits are there, not in the project's repository.
	OwnRepo bool `json:"ownRepo,omitempty"`
	// WorktreeRemoved: its owner removed the worktree's folder to free
	// disk (it was archived, with nothing uncommitted). The branch stays,
	// and the worktree is made again from it, at Cwd, before the agent
	// starts again. WorktreeTip is the commit it had checked out, to make
	// the branch again from if it is deleted meanwhile.
	WorktreeRemoved bool   `json:"worktreeRemoved,omitempty"`
	WorktreeTip     string `json:"worktreeTip,omitempty"`
	// StartCommit (sessions without a worktree) is the project folder's
	// HEAD when the session was created, gitutil.NullCommit if it had no
	// commits yet: its changes are shown from there, commits included.
	StartCommit string `json:"startCommit,omitempty"`
	// AgentRef is the agent-native conversation id (Claude session uuid or
	// Codex thread id) used to resume after the process is restarted.
	AgentRef string `json:"agentRef,omitempty"`
	Started  bool   `json:"started,omitempty"` // agent has persisted the conversation at least once
	Status   string `json:"status"`
	// Waits is what it waits for while waiting (StatusWaiting), as its
	// latest open request is: WaitsApproval or WaitsQuestion. The page's
	// notifications say it as Web Push does.
	Waits string `json:"waits,omitempty"`
	// Asking is what it asks while waiting, in a line, for the session
	// list: masked as in the conversation, and cut short. Not for
	// notifications, which show on lock screens. Sent only to the owner,
	// who is the one to answer. Replaced as a whole.
	Asking *Asking `json:"asking,omitempty"`
	// Unread is whether the user it is sent to has not seen the session
	// since it last finished a turn, started waiting or stopped with an
	// error (see ForUser). The web app shows a failure only until then. Read
	// state is kept per user: UnreadAt is when that last happened, SeenBy
	// when each user caught up with it (persisted by the store, never sent).
	Unread   bool             `json:"unread,omitempty"`
	UnreadAt int64            `json:"unreadAt,omitempty"`
	SeenBy   map[string]int64 `json:"-"`
	// Failed: the last turn ended with an error ("error"), or because the
	// account hit its plan's usage limit ("limit", until ResetsAt (unix ms)
	// if known). Cleared when the next turn starts.
	Failed   string `json:"failed,omitempty"`
	ResetsAt int64  `json:"resetsAt,omitempty"`
	// AutoContinue: Collie sends the agent a message to go on with, once
	// the usage limit that stopped it has reset (see
	// session/autocontinue.go). Replaced as a whole.
	AutoContinue *AutoContinue `json:"autoContinue,omitempty"`
	// AutoSent is how many messages in a row Collie sent the agent on its
	// own, since a person last wrote to it or asked Collie to go on (see
	// session/autosend.go).
	AutoSent int `json:"autoSent,omitempty"`
	// AutoOff: the owner cancelled an automatic continuation, so their
	// setting books no other until they write or ask for one.
	AutoOff bool `json:"autoOff,omitempty"`
	// HomeTells: the owner's Home agent tells them the latest news of the
	// session, what it is unread for: how a turn ended that Home started
	// and watches, or a question Home answered for them. So Collie doesn't
	// notify them of it on their devices, nor count the session among
	// those with news for them. It goes with the unread mark: it stays when
	// the next turn starts or the agent stops, until there is other news.
	// Sent only to the owner.
	HomeTells bool `json:"homeTells,omitempty"`
	// Quiet: the code that started the session (see
	// session.CreateSessionReq.Quiet) runs it unattended, keeps an eye on
	// how its turns end and tells the owner what matters, so Collie
	// doesn't notify them of its turns ending, failing or being cut off.
	// It still does when the session waits for them (an approval or a
	// question): only they can answer.
	Quiet bool `json:"quiet,omitempty"`
	// Sealed: its agent runs sealed off from the rest of its container
	// (see session.CreateSessionReq.Seal and package seal): it has a home
	// and temporary folders of its own, and sees none of the project's
	// folders but its own worktree and the repository behind it.
	Sealed  bool   `json:"sealed,omitempty"`
	Preview string `json:"preview,omitempty"`
	// CostUSD is what its agent's calls cost at API prices, an estimate;
	// Spend says it by model, with the tokens behind it. Its costs add up
	// to CostUSD, less what was counted before sessions kept them.
	CostUSD   float64      `json:"costUsd,omitempty"`
	Spend     []ModelSpend `json:"spend,omitempty"`
	CtxUsed   int64        `json:"ctxUsed,omitempty"`
	CtxMax    int64        `json:"ctxMax,omitempty"`
	Archived  bool         `json:"archived,omitempty"`
	CreatedAt int64        `json:"createdAt"`
	UpdatedAt int64        `json:"updatedAt"`
	// UsageKey is whose plan usage its agent reports (see
	// session.UsageKey): for Claude, the owner's account it started with;
	// for Codex, their sign-in for the project's paddock.
	// Set when its agent starts; sent only to the owner.
	UsageKey string `json:"usageKey,omitempty"`
	// Owner started the session; its agent runs with the owner's agent
	// accounts, and only the owner acts on it. In group projects a Shared
	// session is visible to every member of the group (view-only).
	Owner  string `json:"owner,omitempty"`
	Shared bool   `json:"shared,omitempty"`
	// Tasks is the work the agent has running in the background (commands,
	// sub-agents...), which goes on after its turn has ended. It lives only
	// as long as the agent process.
	Tasks []Task `json:"tasks,omitempty"`
	// MCPAuth lists the MCP servers the agent can't use until its owner
	// signs in to them (OAuth), by the agent's names for them. Like Tasks,
	// it lives only as long as the agent process.
	MCPAuth []string `json:"mcpAuth,omitempty"`
	// MCPConnectors lists those of MCPAuth that are connectors of the
	// owner's claude.ai account, rather than servers somebody set up for
	// the agent: an account lists connectors nobody ever connected.
	MCPConnectors []string `json:"mcpConnectors,omitempty"`
	// Schedule is the schedule that started the session, if one did.
	Schedule string `json:"schedule,omitempty"`
	// From is the session this one continues (another member's, see
	// session.ContinueSession), if it does.
	From string `json:"from,omitempty"`
	// StartedByHome: the owner's Home agent started the session. It is the
	// Home conversation that did (start_session), or HomeUnknown when no one
	// conversation did (a run of a schedule Home made). Sent only to the
	// owner.
	StartedByHome string `json:"startedByHome,omitempty"`
	// Watching (Home conversations only) lists the sessions whose changes
	// Collie reports to this conversation's agent. Replaced as a whole,
	// like Tasks.
	Watching []string `json:"watching,omitempty"`
	// WatchedElsewhere lists the users whose Home on another server
	// watches this session (see session.NotesElsewhere). Never sent to
	// users.
	WatchedElsewhere []string `json:"watchedElsewhere,omitempty"`
	// Comments (see session/comments.go): Threads is how many of its
	// comment threads are open (not resolved), CommentAt when the latest
	// comment was written. CommentSeenBy is when each user last caught up
	// with its comments (persisted by the store, never sent). Sent to a
	// user (see session.Manager.ForUser): CommentsUnread, how many comments
	// others wrote since then, and CommentsSeen, when that was.
	Threads        int              `json:"threads,omitempty"`
	CommentAt      int64            `json:"commentAt,omitempty"`
	CommentSeenBy  map[string]int64 `json:"-"`
	CommentsUnread int              `json:"commentsUnread,omitempty"`
	CommentsSeen   int64            `json:"commentsSeen,omitempty"`
	// Checks are the latest runs of the project's check command on the
	// session's committed work, newest first (session/checks.go).
	Checks []Check `json:"checks,omitempty"`
	// PR is the pull request of its branch on GitHub, once Collie found one
	// (session/pulls.go). It was read with the owner's GitHub access, so it
	// is sent only to the owner.
	PR *PullRequest `json:"pr,omitempty"`
	// Activity is what the agent is doing in its turn right now, for the
	// room view: the kind of tool it runs ("edit", "run", "read", "web",
	// "agent", "tool"), or "think" / "write" while it thinks or writes its
	// reply. ActivityLabel says a little more: a file's name, a command's
	// first words, a search, a site. Both are cleared when the turn ends
	// (see session/activity.go).
	Activity      string `json:"activity,omitempty"`
	ActivityLabel string `json:"activityLabel,omitempty"`
	// Crew is which of its owner's crew members the room draws for it, from 1
	// (0: none yet, or a Home conversation). Each of the owner's sessions
	// in the room has another; see session/crew.go.
	Crew int `json:"crew,omitempty"`
	// Issue is the issue the session works on, if it was started from
	// one (session/issues.go).
	Issue string `json:"issue,omitempty"`
	// HomeMayAnswer (while it waits): until then (unix ms), Collie holds
	// back the owner's notification of the question it asks, as their
	// Home agent may answer it under their rules (see
	// session/home_answers.go). Sent only to the owner.
	HomeMayAnswer int64 `json:"homeMayAnswer,omitempty"`
	// DoneAsk (Home conversations): how many issues its agent asks the
	// owner to mark Done, in requests they haven't answered yet (items of
	// KindDoneAsk; see session/done_asks.go). Sent only to the owner.
	DoneAsk int `json:"doneAsk,omitempty"`
}

// AutoContinue is a message Collie is to send a session by itself.
type AutoContinue struct {
	// At is the earliest it is sent (unix ms), a little after the limit
	// resets.
	At int64 `json:"at"`
	// BySetting: the owner's setting booked it, not the owner for this
	// session.
	BySetting bool `json:"bySetting,omitempty"`
	// Account tells the agent account that hit the limit from another one
	// (a fingerprint, see session.Manager.limitAccount). Never sent to
	// users.
	Account string `json:"account,omitempty"`
}

// Check is a run of the project's check command on a session's
// committed work, in a new container.
type Check struct {
	ID      string `json:"id"`
	Status  string `json:"status"` // CheckRunning, CheckPassed, CheckFailed or CheckError
	Command string `json:"command"`
	// Commit is the commit it ran on (once it is checked out), Exit the
	// command's exit code. Error says why it could not run (CheckError).
	Commit    string `json:"commit,omitempty"`
	Exit      int    `json:"exit,omitempty"`
	Error     string `json:"error,omitempty"`
	StartedAt int64  `json:"startedAt"`
	EndedAt   int64  `json:"endedAt,omitempty"`
}

// Check.Status values.
const (
	CheckRunning = "running"
	CheckPassed  = "passed"
	CheckFailed  = "failed"
	CheckError   = "error"
)

// PullRequest is a session's pull request on GitHub, as Collie last read
// it. Its title, its checks' names and their links are other people's
// text. Replaced as a whole, never changed in place.
type PullRequest struct {
	Repo   string `json:"repo"` // owner/name of the repository it is to
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state"` // "open", "merged" or "closed"
	Draft  bool   `json:"draft,omitempty"`
	Head   string `json:"head,omitempty"` // its latest commit
	Base   string `json:"base,omitempty"` // the branch it is to
	// Review is what its reviews come to: "approved", "changes",
	// "required" or "".
	Review string `json:"review,omitempty"`
	// Conflict: it can't be merged as it is.
	Conflict bool `json:"conflict,omitempty"`
	// How many of its latest commit's checks passed, failed, still run and
	// were stopped (cancelled, or waiting for a person to let them run);
	// Uncounted are more that Collie didn't read. NoChecks: the GitHub
	// connection can't read them.
	Passed    int  `json:"passed,omitempty"`
	Failed    int  `json:"failed,omitempty"`
	Running   int  `json:"running,omitempty"`
	Stopped   int  `json:"stopped,omitempty"`
	Uncounted int  `json:"uncounted,omitempty"`
	NoChecks  bool `json:"noChecks,omitempty"`
	// Checks are the first of those that failed, still run or were
	// stopped, in this order.
	Checks []PullCheck `json:"checks,omitempty"`
	// Others counts the branch's other open pull requests.
	Others int `json:"others,omitempty"`
	// Sent: its agent was sent the checks that failed. SentKey says which
	// they were, so that others failing are news.
	Sent    bool   `json:"sent,omitempty"`
	SentKey string `json:"sentKey,omitempty"`
	// Stale says why this isn't kept up to date for now ("" it is):
	// PullLimit or PullError. AsOf is when it was last read then (unix ms).
	Stale string `json:"stale,omitempty"`
	AsOf  int64  `json:"asOf,omitempty"`
}

// PullRequest.Stale values.
const (
	PullLimit = "limit" // GitHub's API limit is nearly used up
	PullError = "error" // GitHub can't be reached, or answers with errors
)

// PullCheck is a check of a pull request.
type PullCheck struct {
	Name  string `json:"name"`
	State string `json:"state"` // "failed", "running" or "stopped"
	URL   string `json:"url,omitempty"`
	// Job and Run are its job and workflow run in GitHub Actions, if it is
	// one of those.
	Job int64 `json:"job,omitempty"`
	Run int64 `json:"run,omitempty"`
}

// HomeUnknown is Session.StartedByHome when the owner's Home agent started
// the session but no one Home conversation is known to have.
const HomeUnknown = "home"

// UnreadFor reports whether the user hasn't seen the session since it last
// finished a turn or started waiting.
func (s *Session) UnreadFor(uid string) bool {
	return s.UnreadAt > 0 && s.UnreadAt > s.SeenBy[uid]
}

// ForUser is the session as it is sent to a user: Unread is theirs, and
// nobody's read state goes with it, nor, to others, what the owner's Home
// does with it.
func (s Session) ForUser(uid string) Session {
	s.Unread = s.UnreadFor(uid)
	s.SeenBy = nil
	s.CommentsSeen = s.CommentSeenBy[uid]
	s.CommentSeenBy = nil
	s.WatchedElsewhere = nil
	if c := s.AutoContinue; c != nil {
		s.AutoContinue = &AutoContinue{At: c.At, BySetting: c.BySetting}
	}
	if s.Owner != uid {
		s.HomeTells = false
		s.StartedByHome = ""
		s.HomeMayAnswer = 0
		s.Asking = nil
		s.DoneAsk = 0
		s.UsageKey = ""
		s.PR = nil
	}
	return s
}

// Settings are the server-wide settings admins change in Collie. Zero
// values mean the defaults.
type Settings struct {
	// KeepScheduleRuns is how many of each schedule's latest runs keep
	// their sessions: older ones are deleted, with their worktrees (0: the
	// default, DefaultKeepScheduleRuns; below 0: all are kept).
	KeepScheduleRuns int `json:"keepScheduleRuns,omitempty"`
	// ArchiveDays: archived sessions are deleted this many days after
	// their last activity (0: never).
	ArchiveDays int `json:"archiveDays,omitempty"`
	// MaxContainers is how many project containers one person may have
	// running at once, their Home's aside (0: no limit).
	MaxContainers int `json:"maxContainers,omitempty"`
	// ContainerMemory, ContainerCPUs and ContainerPids are the limits of
	// the containers of projects (Homes too) that have none of their own,
	// in place of the server's flags and environment ("", 0: the server's;
	// see sandbox.Limits).
	ContainerMemory string `json:"containerMemory,omitempty"`
	ContainerCPUs   string `json:"containerCpus,omitempty"`
	ContainerPids   int    `json:"containerPids,omitempty"`
	// NoRoom: the web UI doesn't show the room (the agents drawn at work)
	// to those who haven't chosen for themselves (SessionPrefs.Room). By
	// default it does.
	NoRoom bool `json:"noRoom,omitempty"`
	// MetricsPublic: everyone sees the server's metrics (how loaded it is
	// and how much Collie is used, without who). By default only admins do.
	MetricsPublic bool `json:"metricsPublic,omitempty"`
	// Name is what the web UI calls this server in place of "Collie" (the
	// tab, the list's header, the sign-in page, a Home Screen app), so
	// people with several servers can tell them apart ("": Collie).
	Name string `json:"name,omitempty"`
}

// RoomOn reports whether the room shows for those who haven't chosen.
func (s Settings) RoomOn() bool { return !s.NoRoom }

// DefaultKeepScheduleRuns is Settings.KeepScheduleRuns's default.
const DefaultKeepScheduleRuns = 10

// ScheduleRunsKept is how many runs of a schedule keep their sessions (0:
// all of them).
func (s Settings) ScheduleRunsKept() int {
	switch {
	case s.KeepScheduleRuns < 0:
		return 0
	case s.KeepScheduleRuns == 0:
		return DefaultKeepScheduleRuns
	}
	return s.KeepScheduleRuns
}

// Schedule starts a session with the same instructions at set times (Cron),
// or once (Once). It belongs to the user who made it: only they see it, and
// its sessions run with their agent accounts.
type Schedule struct {
	ID        string `json:"id"`
	Owner     string `json:"owner"`
	ProjectID string `json:"projectId"`
	Title     string `json:"title,omitempty"`
	Prompt    string `json:"prompt"`
	Agent     string `json:"agent"`
	Model     string `json:"model,omitempty"`  // "" = the default
	Effort    string `json:"effort,omitempty"` // "" = the default
	Mode      string `json:"mode"`
	Worktree  bool   `json:"worktree,omitempty"`
	Shared    bool   `json:"shared,omitempty"` // group projects: its sessions are visible to the group
	Cron      string `json:"cron"`             // five fields, see package cron; "" when it runs once
	TZ        string `json:"tz"`               // IANA time zone the expression (or Once) is read in
	Paused    bool   `json:"paused,omitempty"`
	// Once is when a schedule that runs a single time does: the clock's
	// time in TZ, "2026-12-28T12:05". NextAt is that moment until the run
	// starts, or can't. (A Collie from before Once finds no expression
	// then: it notes one failed run, and never runs it.)
	Once string `json:"once,omitempty"`
	// Waits: Once came while an earlier run of the schedule was still
	// going; it starts when that one is over.
	Waits bool `json:"waits,omitempty"`
	// NotRun says why there was no run at Once. Cleared by a run started
	// by hand, or a new time.
	NotRun string `json:"notRun,omitempty"`
	// PausedWhy says why Collie paused the schedule ("" if its owner did,
	// or it isn't paused). Cleared when the owner pauses or resumes it.
	PausedWhy string `json:"pausedWhy,omitempty"`
	// Failures counts the runs in a row that failed; enough of them pause
	// the schedule. A run that succeeds, or resuming it, starts over.
	Failures  int   `json:"failures,omitempty"`
	NextAt    int64 `json:"nextAt,omitempty"` // next planned run (unix ms); 0 = none
	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	// FromHome: the user's Home agent made it (its runs get no more say
	// over host-run projects than Home itself). Paddock is that Home's
	// paddock: its runs start only in the projects (or the Home) of that
	// paddock, as Home could.
	FromHome bool   `json:"fromHome,omitempty"`
	Paddock  string `json:"paddock,omitempty"`
	// Tell is the owner's Home conversation (a session id) that is told how
	// the runs go (see session/schedule_reports.go); "" none. It may be gone.
	Tell string `json:"tell,omitempty"`
	// Untold counts the runs that left the history below before that
	// conversation could be told of them.
	Untold *UntoldRuns `json:"untold,omitempty"`
	// Runs are the latest runs, newest first.
	Runs []ScheduleRun `json:"runs,omitempty"`
}

// UntoldRuns counts runs, and those of them that failed or didn't run.
type UntoldRuns struct {
	Runs   int `json:"runs"`
	Failed int `json:"failed,omitempty"`
}

// Done: it was to run once, and has.
func (s Schedule) Done() bool {
	if s.Once == "" || s.NextAt != 0 || s.Paused || s.NotRun != "" {
		return false
	}
	for _, r := range s.Runs {
		if r.Status == RunRunning {
			return false
		}
	}
	return true
}

// Schedule run triggers and states.
const (
	RunScheduled = "schedule" // at its planned time
	RunCatchUp   = "catchup"  // late: Collie was not running at the planned time
	RunManual    = "manual"   // "run now"

	RunRunning = "running"
	RunOK      = "ok"
	RunError   = "error"
	RunSkipped = "skipped"
)

type ScheduleRun struct {
	ID      string `json:"id"`
	Trigger string `json:"trigger"`
	At      int64  `json:"at"`                // when it started (or was skipped)
	Planned int64  `json:"planned,omitempty"` // the planned time it stands for
	// Missed counts planned times that passed while Collie was not running
	// (a catch-up run stands for all of them).
	Missed    int    `json:"missed,omitempty"`
	Count     int    `json:"count,omitempty"` // repeated skips folded into one entry
	SessionID string `json:"sessionId,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	// Result is how the session's first turn ended ("ok" / "error"), noted
	// when it ends; the run is over once nothing is left running.
	Result  string `json:"result,omitempty"`
	EndedAt int64  `json:"endedAt,omitempty"`
	// Report: the schedule's Home conversation (Schedule.Tell) is still to
	// be told how the run goes; nil when it has been, or there was none to
	// tell. Replaced as a whole, never edited in place: copies share it.
	Report *RunReport `json:"report,omitempty"`
}

// RunReport is what a Home conversation has been told of a run that may
// still have more to tell.
type RunReport struct {
	// Told: "waiting" (it waited for the user), "background" (its turn was
	// over, with work left running), "limit" (it stopped at a usage limit)
	// and "goes-on" (...and Collie was to have it go on by itself).
	Told []string `json:"told,omitempty"`
	// Turn is when the turn last told of ended (unix ms).
	Turn int64 `json:"turn,omitempty"`
}

// Task is one piece of background work. Drivers replace Session.Tasks as a
// whole, never edit it in place: copies of a Session share the slice.
type Task struct {
	ID      string `json:"id"`
	Kind    string `json:"kind,omitempty"` // the agent's task type: local_bash, local_agent...
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"` // latest progress, if the agent reports any
	ToolID  string `json:"toolId,omitempty"`  // the tool call that started it (a timeline item)
	Started int64  `json:"started"`
}

// Item kinds.
const (
	KindUser     = "user"
	KindText     = "text"
	KindThinking = "thinking"
	KindTool     = "tool"
	KindApproval = "approval"
	KindQuestion = "question"
	KindPlan     = "plan"
	KindNotice   = "notice"
	KindError    = "error"
	KindResult   = "result"
	KindMedia    = "media" // files the agent showed the user (show_media)
	// KindDoneAsk: a Home agent asks the user to mark issues Done (DoneAsk).
	KindDoneAsk = "done_ask"
)

// Item is one entry of the normalized conversation timeline.
type Item struct {
	ID     string     `json:"id"`
	Kind   string     `json:"kind"`
	TS     int64      `json:"ts"`
	Text   string     `json:"text,omitempty"`
	Parent string     `json:"parent,omitempty"` // owning tool call (sub-agents)
	Done   bool       `json:"done,omitempty"`
	Tool   *Tool      `json:"tool,omitempty"`
	Ask    *Ask       `json:"ask,omitempty"`
	Plan   []PlanStep `json:"plan,omitempty"`
	Result *Result    `json:"result,omitempty"`
	// Images are upload names: attached to a user message, or seen by the
	// agent in a tool's result (screenshots, images it read).
	Images []string `json:"images,omitempty"`
	// Files are other files attached to a user message (documents,
	// spreadsheets…), which the agent gets as copies it can read.
	Files []File  `json:"files,omitempty"`
	Media []Media `json:"media,omitempty"`
	// By is the user who sent a user message, answered an approval or a
	// question, or had Collie stop the agent's container (Code
	// "interrupted").
	By  string `json:"by,omitempty"`
	Via string `json:"via,omitempty"` // "home": sent for the user by their Home agent, "schedule": by a schedule, "collie": by Collie itself: its notification to a Home agent (Notes), or a message to go on (Code says why, see session/autosend.go)
	// Notes are what a Collie notification (Via "collie") reports.
	Notes []Note `json:"notes,omitempty"`
	// Code says what one of Collie's own errors (or notices) is about:
	// "oom" (the container ran out of memory), "interrupted" (Collie
	// stopped the agent's container, or restarted: an error when the agent
	// was at work, a notice when only its background work stopped),
	// "codex-login" (OpenAI refused the Codex agent's sign-in, or there
	// was none: the owner signs in again), "signin" (an Antigravity or
	// OpenCode agent isn't signed in, or has no model: the owner signs in
	// under Account).
	Code string `json:"code,omitempty"`
	// Quotes are the comments the session's owner quoted in a message of
	// theirs (see session/comments.go): the agent gets them before the
	// message's text, as part of it.
	Quotes []Quote `json:"quotes,omitempty"`
	// Replies are the agent's messages, or passages of them, that a message
	// of the owner's answers (see session/replies.go): the agent gets them
	// before the message's text, as part of it.
	Replies []Reply `json:"replies,omitempty"`
	// HomeAnswer, on a question, says that the owner's Home agent answered
	// it for them (By is the owner, Via "home"), under one of their rules
	// (see session/home_answers.go). Only Collie sets it.
	HomeAnswer *HomeAnswer `json:"homeAnswer,omitempty"`
	// DoneAsk is a Home agent's request to mark issues Done (KindDoneAsk).
	// Only Collie makes and changes it.
	DoneAsk *DoneAsk `json:"doneAsk,omitempty"`
	// Corrects, on a message of the owner's, is the question whose Home
	// answer it takes back (HomeAnswer.Message names this message).
	Corrects string `json:"corrects,omitempty"`
}

// HomeAnswer is how the owner's Home agent answered a question for them.
type HomeAnswer struct {
	// Conv is the Home conversation that answered ("" if not known).
	Conv string `json:"conv,omitempty"`
	// Rule is the rule it cited, by id, and RuleText that rule's words
	// when it answered.
	Rule     string `json:"rule"`
	RuleText string `json:"ruleText"`
	// Reason is why Home took the rule to cover the question, as it said.
	Reason string `json:"reason,omitempty"`
	// RevokedAt: the owner took the answer back then, answering again
	// with Answer (as Ask.Answer shows answers) in their message Message.
	RevokedAt int64  `json:"revokedAt,omitempty"`
	Answer    string `json:"answer,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Quote is a comment as quoted in a message.
type Quote struct {
	Comment string `json:"comment"` // its id
	Thread  string `json:"thread"`
	By      string `json:"by"`
	Text    string `json:"text"`
	// On is what the comment's thread is about, as told to the agent
	// (Anchor.Quote, or the item's Label); "" for the session as a whole.
	On string `json:"on,omitempty"`
}

// Reply is what a message of the owner's answers: a message of the agent's,
// or a passage of it.
type Reply struct {
	Item string `json:"item"` // the agent's message
	// Text is the passage or, for the message as a whole, what tells which
	// one it is: all of a short one, else its start (Cut).
	Text    string `json:"text"`
	Passage bool   `json:"passage,omitempty"`
	Cut     bool   `json:"cut,omitempty"`
	// Label is how the message a passage is from starts.
	Label string `json:"label,omitempty"`
}

// Thread is a conversation among the people who can see a session, about
// it or one of its timeline items. Comments never go to the agent, unless
// the session's owner quotes one in a message.
type Thread struct {
	ID       string    `json:"id"`
	Anchor   Anchor    `json:"anchor"`
	Comments []Comment `json:"comments"`
	// Resolved: someone in it, or the session's owner, marked it done.
	ResolvedBy string `json:"resolvedBy,omitempty"`
	ResolvedAt int64  `json:"resolvedAt,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	// Deleted marks, in the log, a thread whose last comment was deleted.
	Deleted bool `json:"deleted,omitempty"`
}

// Anchor is what a thread is about.
type Anchor struct {
	// Item is the timeline item ("" = the session as a whole), Quote the
	// part of its text the comment was written on, if any.
	Item  string `json:"item,omitempty"`
	Quote string `json:"quote,omitempty"`
	// Kind is the item's kind (user, text or media) and Label what it
	// showed, as it was when the thread started: the caption or file name
	// of media, the start of a message. Media is the upload id of the
	// file media showed first (a thumbnail in the list of threads).
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label,omitempty"`
	Media string `json:"media,omitempty"`
}

// Comment is one comment of a thread.
type Comment struct {
	ID   string `json:"id"`
	By   string `json:"by"`
	Text string `json:"text"`
	TS   int64  `json:"ts"`
	// Edited is when its author last changed it.
	Edited int64 `json:"edited,omitempty"`
	// Mentions are the users it named with @login (and who could see it).
	Mentions []string `json:"mentions,omitempty"`
	// QuotedIn is the owner's message that quoted it, if one did.
	QuotedIn string `json:"quotedIn,omitempty"`
	// Reactions are the emoji people reacted to it with.
	Reactions []Reaction `json:"reactions,omitempty"`
}

// Reaction is an emoji people reacted to something with, and who, in the
// order they did. Reactions, like comments, never reach the agent.
type Reaction struct {
	Emoji string   `json:"emoji"`
	By    []string `json:"by"`
}

// CloneReactions copies a list of reactions with their own lists of people.
func CloneReactions(list []Reaction) []Reaction {
	if list == nil {
		return nil
	}
	out := make([]Reaction, len(list))
	for i, r := range list {
		out[i] = Reaction{Emoji: r.Emoji, By: append([]string(nil), r.By...)}
	}
	return out
}

// ItemReactions are the reactions to an item of a session's timeline (kept
// beside it, see store.AppendReactions).
type ItemReactions struct {
	Item      string     `json:"item"`
	Reactions []Reaction `json:"reactions"`
}

// Clone copies a thread with its own comments.
func (t *Thread) Clone() *Thread {
	c := *t
	c.Comments = make([]Comment, len(t.Comments))
	for i, x := range t.Comments {
		x.Mentions = append([]string(nil), x.Mentions...)
		x.Reactions = CloneReactions(x.Reactions)
		c.Comments[i] = x
	}
	return &c
}

// Note is what Collie told a Home agent: a change in a session it watches,
// or how a run of a schedule went (Schedule is set) that reports to its
// conversation.
type Note struct {
	Session string `json:"session"` // "" for a run without one
	Title   string `json:"title"`   // the session's, or the schedule's name
	Project string `json:"project,omitempty"`
	// Event: done (its turn finished), failed (the turn ended in an error),
	// background (its turn finished a while ago, with work still running
	// in the background), waiting (for an approval), question, error (the
	// agent stopped), or unwatched (Collie stopped watching it after many
	// notifications). Of a run also: stopped (before it finished), limit (it
	// stopped at a usage limit; Collie has it go on by itself at Until, if
	// set), unfinished (after that, it didn't), notstarted, skipped, paused
	// (Collie paused the schedule), or more (runs only counted, see Runs).
	Event  string `json:"event"`
	Detail string `json:"detail,omitempty"`
	// Background (event background) is the work still running.
	Background []string `json:"background,omitempty"`
	// Issue: the session's issue is done, as told to the agent (event
	// issue when there is nothing else to tell).
	Issue string `json:"issue,omitempty"`
	// Rules (event question): the user's rules under which their Home
	// agent may answer it, and until when Collie holds back the user's
	// notification of it (unix ms; 0: it doesn't).
	Rules []NoteRule `json:"rules,omitempty"`
	Until int64      `json:"until,omitempty"`
	// Of a run: its schedule and its id there, what started it (as
	// ScheduleRun has it) and when, for how many planned times it stands
	// (Missed), when the turn told of ended, whether the schedule runs only
	// once, when it runs next (0: not planned) and its time zone.
	Schedule string `json:"schedule,omitempty"`
	Run      string `json:"run,omitempty"`
	Trigger  string `json:"trigger,omitempty"`
	At       int64  `json:"at,omitempty"`
	Missed   int    `json:"missed,omitempty"`
	Turn     int64  `json:"turn,omitempty"`
	Once     bool   `json:"once,omitempty"`
	Next     int64  `json:"next,omitempty"`
	TZ       string `json:"tz,omitempty"`
	// Event more: how many runs it counts, how many of those failed or
	// didn't run, and those among them still in the schedule's history.
	Count  int      `json:"count,omitempty"`
	Failed int      `json:"failed,omitempty"`
	Runs   []string `json:"runs,omitempty"`
}

// NoteRule is one of the user's rules for their Home agent, as a
// notification told it.
type NoteRule struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Media is one file the agent showed the user, copied into the uploads
// when it was shown (later changes to the file do not affect it).
type Media struct {
	ID      string `json:"id"` // upload name (/api/uploads/<id>)
	Mime    string `json:"mime"`
	Caption string `json:"caption,omitempty"`
	Name    string `json:"name,omitempty"` // file name it was shown from
	// An image's size in pixels, when Collie can tell it.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// File is a file the user attached to a message (/api/files/<id>).
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Tool struct {
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input,omitempty"`
	Output string          `json:"output,omitempty"`
	Diff   string          `json:"diff,omitempty"`
	Status string          `json:"status"` // running | ok | error | denied
}

type Ask struct {
	Tool      string          `json:"tool,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Title     string          `json:"title,omitempty"`
	Body      string          `json:"body,omitempty"`
	BodyKind  string          `json:"bodyKind,omitempty"` // md | code | diff
	Options   []Option        `json:"options,omitempty"`
	Questions []Question      `json:"questions,omitempty"`
	State     string          `json:"state"` // pending | answered | cancelled
	Answer    string          `json:"answer,omitempty"`
	// Masked: a part of what the agent asks is masked here. The session's
	// owner can have it as it is (session.AskAsWritten).
	Masked bool `json:"masked,omitempty"`
	// Risks are what an approval's card warns of (Risk…), from the request
	// before masking: empty when there is nothing to warn of, and left out
	// where it wasn't looked at (a question).
	Risks []string `json:"risks,omitzero"`
}

// What an approval's card warns of (Ask.Risks).
const (
	RiskNetwork = "network"
	RiskGitPush = "git-push"
	RiskDeletes = "deletes"
	RiskOutside = "outside" // reaches beyond the session's folder
)

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Style string `json:"style,omitempty"` // primary | danger
	// Adds is what choosing it allows from then on ("Allow for this
	// session"), as the agent proposed it.
	Adds []PermAdd `json:"adds,omitempty"`
}

// PermAdd is one permission an option adds: a rule ("Bash(npm test:*)",
// or a bare tool name), a directory the agent may work in, a mode, or
// something else, as the agent wrote it.
type PermAdd struct {
	Kind  string `json:"kind"` // rule | dir | mode | other
	Value string `json:"value"`
}

type Question struct {
	ID       string    `json:"id"`
	Header   string    `json:"header,omitempty"`
	Question string    `json:"question"`
	Options  []QOption `json:"options,omitempty"`
	Multi    bool      `json:"multi,omitempty"`
	Other    bool      `json:"other,omitempty"`
	Secret   bool      `json:"secret,omitempty"`
}

type QOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type PlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"` // pending | inProgress | completed
}

type Result struct {
	DurationMs int64   `json:"durationMs,omitempty"`
	CostUSD    float64 `json:"costUsd,omitempty"`
	Turns      int     `json:"turns,omitempty"`
	IsError    bool    `json:"isError,omitempty"`
	Status     string  `json:"status,omitempty"`
	// Limit: the turn failed because the account hit its plan's usage
	// limit, which resets at ResetsAt (unix ms; 0 if not known).
	Limit    bool  `json:"limit,omitempty"`
	ResetsAt int64 `json:"resetsAt,omitempty"`
}

// ModelSpend is what calls to one model cost at API prices (an estimate,
// not a bill), with their tokens.
type ModelSpend struct {
	Model string `json:"model"`
	// Input are the input tokens not read from the prompt cache nor
	// written to it; CacheRead and CacheWrite those that were. Output
	// counts the model's reasoning too.
	Input      int64   `json:"input,omitempty"`
	CacheRead  int64   `json:"cacheRead,omitempty"`
	CacheWrite int64   `json:"cacheWrite,omitempty"`
	Output     int64   `json:"output,omitempty"`
	CostUSD    float64 `json:"costUsd,omitempty"`
	// By says who priced the tokens (SpendByAgent...).
	By string `json:"by,omitempty"`
}

// Who priced a ModelSpend's tokens.
const (
	// SpendByAgent: the agent said what its calls cost.
	SpendByAgent = "agent"
	// SpendByCollie: Collie priced them, at the model's list prices.
	SpendByCollie = "collie"
	// SpendUnpriced: no one: the agent didn't say, and Collie doesn't know
	// the model's prices (CostUSD is 0).
	SpendUnpriced = "unpriced"
)

// Tokens are all its tokens.
func (m ModelSpend) Tokens() int64 { return m.Input + m.CacheRead + m.CacheWrite + m.Output }

// AddSpend is list with d added to the model's line priced the same way
// (a new line if there is none). It leaves list as it was: copies of a
// session share it. A d with nothing in it changes nothing.
func AddSpend(list []ModelSpend, d ModelSpend) []ModelSpend {
	if d.Tokens() == 0 && d.CostUSD == 0 {
		return list
	}
	list = append([]ModelSpend(nil), list...)
	for i := range list {
		if l := &list[i]; l.Model == d.Model && l.By == d.By {
			l.Input += d.Input
			l.CacheRead += d.CacheRead
			l.CacheWrite += d.CacheWrite
			l.Output += d.Output
			l.CostUSD += d.CostUSD
			return list
		}
	}
	return append(list, d)
}

// SpendCost is what the lines in list cost together.
func SpendCost(list []ModelSpend) float64 {
	var c float64
	for _, l := range list {
		c += l.CostUSD
	}
	return c
}

// Usage is how much of an agent account's plan allowance is used, per
// rate-limit window, as last reported by one of the account's sessions.
type Usage struct {
	Windows []UsageWindow `json:"windows"`
	// Status is Claude's overall state: allowed | allowed_warning | rejected.
	Status    string `json:"status,omitempty"`
	Plan      string `json:"plan,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

type UsageWindow struct {
	// ID names the window: five_hour, seven_day, seven_day_opus… (Claude);
	// primary, secondary (Codex; "<limit id>:primary" for other buckets).
	ID       string  `json:"id"`
	Label    string  `json:"label,omitempty"`    // server-supplied name, when there is one
	Pct      float64 `json:"pct"`                // share used, 0-100 (can run past 100)
	ResetsAt int64   `json:"resetsAt,omitempty"` // unix ms
	Mins     int64   `json:"mins,omitempty"`     // window length, when known
	Status   string  `json:"status,omitempty"`
	// At is when it was reported (unix ms; 0 if not known: then its
	// Usage's UpdatedAt).
	At int64 `json:"at,omitempty"`
}

// MergeUsage lays an update over the last known usage: windows it reports
// replace the ones with the same id, the others are kept (updates can be
// sparse, and a fresh agent process knows nothing until its first reply).
func MergeUsage(old, upd Usage) Usage {
	out := Usage{Status: old.Status, Plan: old.Plan, UpdatedAt: upd.UpdatedAt}
	if upd.Status != "" {
		out.Status = upd.Status
	}
	if upd.Plan != "" {
		out.Plan = upd.Plan
	}
	seen := map[string]bool{}
	for _, w := range upd.Windows {
		seen[w.ID] = true
	}
	for _, w := range old.Windows {
		if !seen[w.ID] {
			out.Windows = append(out.Windows, w)
		}
	}
	out.Windows = append(out.Windows, upd.Windows...)
	sort.SliceStable(out.Windows, func(i, j int) bool { return out.Windows[i].ID < out.Windows[j].ID })
	return out
}

// Caps describes what an agent offers (reported once it has started).
type Caps struct {
	Commands []Command  `json:"commands,omitempty"`
	Models   []ModelOpt `json:"models,omitempty"`
	// Version is the agent's own version that listed Models, where it
	// says (Claude Code: "2.1.353").
	Version string `json:"version,omitempty"`
	// Cut is how many more models the agent listed than are in Models: more
	// than Collie keeps, or with IDs it doesn't take.
	Cut int `json:"cut,omitempty"`
	// Model is the one a session runs with, of an agent whose list its page
	// asks for apart (OpenCode's may have thousands).
	Model *ModelOpt `json:"model,omitempty"`
}

type ModelOpt struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Efforts are the reasoning efforts the model takes, lowest first, and
	// DefaultEffort the one it uses when none is chosen, where the agent
	// says (Codex, OpenCode); Default marks the model the agent uses when
	// none is chosen. Efforts is nil where they aren't known, and empty for
	// a model known to take none.
	Efforts       []string `json:"efforts,omitzero"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	Default       bool     `json:"default,omitempty"`
	// Provider is who serves it, where the agent has many (OpenCode); Label
	// is then the model's own name. Price and Context, in tokens, are what
	// the agent says of it, if it does.
	Provider string      `json:"provider,omitempty"`
	Price    *ModelPrice `json:"price,omitempty"`
	Context  int64       `json:"context,omitempty"`
}

// ModelPrice is what a model costs, in US dollars per million tokens.
type ModelPrice struct {
	In  float64 `json:"in"`
	Out float64 `json:"out"`
}

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

// CombineUsage puts together two known states of one account's usage, as
// kept by different servers whose sessions run with it: of each window,
// what was reported last; the overall state and plan of the one updated
// last.
func CombineUsage(a, b Usage) Usage {
	newer, older := a, b
	if b.UpdatedAt > a.UpdatedAt {
		newer, older = b, a
	}
	out := Usage{Status: newer.Status, Plan: newer.Plan, UpdatedAt: newer.UpdatedAt}
	if out.Status == "" {
		out.Status = older.Status
	}
	if out.Plan == "" {
		out.Plan = older.Plan
	}
	byID := map[string]UsageWindow{}
	for _, u := range []Usage{older, newer} {
		for _, w := range u.Windows {
			if w.At == 0 {
				w.At = u.UpdatedAt
			}
			if have, ok := byID[w.ID]; !ok || w.At >= have.At {
				byID[w.ID] = w
			}
		}
	}
	for _, w := range byID {
		out.Windows = append(out.Windows, w)
	}
	sort.Slice(out.Windows, func(i, j int) bool { return out.Windows[i].ID < out.Windows[j].ID })
	return out
}

func NowMs() int64 { return time.Now().UnixMilli() }

// NewID returns a short random hex id.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NewUUID returns a random RFC 4122 v4 UUID.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// Clone returns a deep-enough copy of the item so that it can be handed to
// another goroutine while the original keeps being mutated.
func (it *Item) Clone() *Item {
	c := *it
	if it.Tool != nil {
		t := *it.Tool
		c.Tool = &t
	}
	if it.Ask != nil {
		a := *it.Ask
		c.Ask = &a
	}
	if it.Result != nil {
		r := *it.Result
		c.Result = &r
	}
	if it.Plan != nil {
		c.Plan = append([]PlanStep(nil), it.Plan...)
	}
	if it.Images != nil {
		c.Images = append([]string(nil), it.Images...)
	}
	if it.Media != nil {
		c.Media = append([]Media(nil), it.Media...)
	}
	if it.Notes != nil {
		c.Notes = append([]Note(nil), it.Notes...)
	}
	if it.Quotes != nil {
		c.Quotes = append([]Quote(nil), it.Quotes...)
	}
	if it.Replies != nil {
		c.Replies = append([]Reply(nil), it.Replies...)
	}
	if it.HomeAnswer != nil {
		h := *it.HomeAnswer
		c.HomeAnswer = &h
	}
	if it.DoneAsk != nil {
		d := *it.DoneAsk
		d.Issues = append([]DoneAskIssue(nil), it.DoneAsk.Issues...)
		d.Done = append([]string(nil), it.DoneAsk.Done...)
		d.Skipped = append([]string(nil), it.DoneAsk.Skipped...)
		c.DoneAsk = &d
	}
	return &c
}
