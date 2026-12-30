package audit

// Actions. The web UI words them (web/src/components/Activity.tsx); keep
// the two in step.
const (
	SignIn       = "signin"
	SignInFailed = "signin.failed"
	SignOut      = "signout"
	// SignOutDevice: a user signed one of their devices out (detail:
	// device); SignOutOthers: all but the one they used.
	SignOutDevice = "signout.device"
	SignOutOthers = "signout.others"

	PasskeyAdd    = "passkey.add" // detail: name, via (recovery / server / invite / device / account)
	PasskeyRemove = "passkey.remove"
	// PasskeysReset: `collie reset-passkeys` removed everyone's passkeys.
	PasskeysReset = "passkeys.reset"

	DeviceLink       = "link.device"       // a user made a link to add a device
	RecoveryRequest  = "recovery.request"  // an admin asked for a recovery link; another must approve
	RecoveryApprove  = "recovery.approve"  // … and one did (the link is made)
	RecoveryDecline  = "recovery.decline"  // … or one declined (or the asker withdrew it)
	RecoveryLink     = "recovery.link"     // a recovery link was made (detail: approvedBy)
	RecoveryNoticeOK = "recovery.noticeok" // the user acknowledged a passkey a recovery link added
	InviteCreate     = "invite.create"     // detail: admin
	InviteUse        = "invite.use"        // a new user joined with an invitation
	InviteRevoke     = "invite.revoke"     // detail: kind

	UserAdmin   = "user.admin" // detail: admin true/false
	UserDisable = "user.disable"
	UserEnable  = "user.enable"
	UserDelete  = "user.delete"
	UserRename  = "user.rename"

	GroupCreate       = "group.create"
	GroupDelete       = "group.delete"
	GroupMember       = "group.member"        // added, or role changed (detail: role, asAdmin)
	GroupMemberRemove = "group.member.remove" // removed, or left (detail: left)

	EnvGlobal   = "env.global"   // detail: keys
	EnvPersonal = "env.personal" // detail: keys
	EnvProject  = "env.project"  // detail: keys

	SettingsGlobal   = "settings.global"   // the global skills & MCP (detail: path, deleted)
	SettingsPersonal = "settings.personal" // the user's own (detail: path, deleted)
	// SettingsServer: admin settings (detail: what changed; for the
	// default limits of containers, containerLimits: the fields changed,
	// and each one's value and what it was, memory and memoryWas say).
	SettingsServer = "settings.server"
	// InstructionsPersonal: the user's instructions for all sessions
	// (detail: cleared).
	InstructionsPersonal = "settings.instructions"
	// Bedtime: the user turned bedtime mode on or off, or changed its
	// times (detail: on, start, end).
	Bedtime = "settings.bedtime"

	PluginsGlobal   = "plugins.global" // detail: plugins
	PluginsPersonal = "plugins.personal"
	PluginsGroup    = "plugins.group"
	PluginsProject  = "plugins.project"

	ClaudeAccount       = "account.claude"            // a Claude account added or changed (detail: kind, keys)
	ClaudeAccountRename = "account.claude.rename"     // a Claude account given a new name, nothing else changed (detail: kind, from)
	ClaudeAccountDelete = "account.claude.delete"     // detail: kind
	ClaudeAWSSignIn     = "account.claude.aws_signin" // a Claude account signed in to AWS (detail: method, identity, role)
	CodexSignIn         = "account.codex.signin"      // detail: kind (chatgpt, apiKey)
	CodexSignOut        = "account.codex.signout"
	AntigravitySignIn   = "account.antigravity.signin"  // detail: kind (google, apiKey)
	AntigravitySignOut  = "account.antigravity.signout" //
	OpenCodeKey         = "account.opencode.key"        // an API key for an OpenCode provider (detail: provider)
	OpenCodeRemove      = "account.opencode.remove"     // detail: provider
	GitHubConnect       = "account.github"              // detail: login
	GitHubDisconnect    = "account.github.disconnect"   //
	GitHubAuthor        = "account.github.author"       // the commit name or email of a connection changed (detail: login)
	GitHubApp           = "github.app"                  // Collie's GitHub App created or removed (detail: created)
	// ProjectGitHub: the GitHub connection a user's agents use in a
	// project in a paddock (detail: conn, login, paddock).
	ProjectGitHub = "project.github"

	ImagePut     = "image.put"
	ImageDelete  = "image.delete"
	ImageDefault = "image.default"
	ImageBuild   = "image.build"

	ProjectCreate  = "project.create" // detail: runtime, kind, paddock and paddockName (made in one)
	ProjectDelete  = "project.delete"
	ProjectRuntime = "project.runtime" // host or container
	ProjectNetwork = "project.network" // detail: mode, hosts
	// ProjectSettings: its name, limits, containers inside or image
	// (detail: changed).
	ProjectSettings = "project.settings"

	// Paddocks (walls around projects for Home agents): made, renamed or
	// given another allowlist (detail: what changed, hosts), deleted, and
	// a project moved from one to another (detail: from, to, archived).
	PaddockCreate = "paddock.create"
	PaddockChange = "paddock.change"
	PaddockDelete = "paddock.delete"
	PaddockMove   = "paddock.move"
	// PaddockGitHub: the GitHub connection a user chose for their Home
	// and projects in a paddock (detail: conn, login, state: ok, warn,
	// unknown or none); PaddockOwners: its owner had the owners of its
	// repositories noted again (detail: owners).
	PaddockGitHub = "paddock.github"
	PaddockOwners = "paddock.owners"
	// PaddockClaudeAccount: the Claude account a user chose for their Home
	// and projects in a paddock (detail: account, accountName; "" for their
	// default).
	PaddockClaudeAccount = "paddock.claude"
	// PaddockEnv: a user changed their own variables for a paddock
	// (detail: keys).
	PaddockEnv = "paddock.env"
	// PaddockSecrets: a paddock's owner changed its secrets (detail:
	// added, changed, removed: names only, never values).
	PaddockSecrets = "paddock.secrets"
	// PaddockBring: a user changed what of theirs comes into a paddock
	// (detail: mcp, plugins by name, connectors; mcpOff, pluginsOff).
	PaddockBring = "paddock.bring"
	// PaddockPlugins: updates of pinned plugins taken into a paddock, or
	// pinned ones dropped by Collie as their marketplace no longer lists
	// them (detail: scope "group" or "own"; updated: id, from, to,
	// version; dropped: id, commit, version).
	PaddockPlugins = "paddock.plugins"
	// HomeHeld: someone left a group (or was removed from it), and Collie
	// holds their Home in its paddock for the admins (detail: home).
	// HomeExport, HomeRestore and HomeDelete: an admin downloaded such a
	// Home (detail: home, sessions), gave it back to its user, who is in
	// the group again (detail: home, replaced: the Home held in its place),
	// or deleted it (detail: home).
	HomeHeld    = "home.held"
	HomeExport  = "home.export"
	HomeRestore = "home.restore"
	HomeDelete  = "home.delete"

	SessionDelete  = "session.delete"
	SessionArchive = "session.archive" // detail: archived
	SessionMode    = "session.mode"    // detail: mode
	SessionModel   = "session.model"   // detail: model
	SessionEffort  = "session.effort"  // detail: effort ("" the model's default)
	SessionShare   = "session.share"   // detail: shared
	// CommentDelete: the session's owner deleted someone else's comment
	// in it (detail: author).
	CommentDelete = "comment.delete"
	// SessionWorktreeRemove: its worktree's folder removed to free disk
	// (the branch stays); SessionWorktreeRestore: made again from the
	// branch (detail: branchMade).
	SessionWorktreeRemove  = "session.worktree_remove"
	SessionWorktreeRestore = "session.worktree_restore"
	Approval               = "approval" // detail: tool, answer (allow / always / deny / answer)
	// QuestionHome: the user's Home agent answered a question for them
	// (detail: rule, home (its conversation), answer: option or text);
	// QuestionRevoke: the user took that answer back (detail: rule).
	QuestionHome   = "question.home"
	QuestionRevoke = "question.revoke"
	// HomeRules: the user changed which questions their Home agent may
	// answer for them (detail: added, changed, removed, widened).
	HomeRules = "home.rules"

	ContainerStop = "container.stop" // a project's agents and containers (detail: kill)
	ContainerKill = "container.kill" // an admin's emergency stop of one user's container

	ScheduleCreate = "schedule.create"
	ScheduleChange = "schedule.change" // detail: what changed (paused, prompt, when, …)
	ScheduleDelete = "schedule.delete"

	IssueDelete = "issue.delete" // detail: project, key, title
	// IssueDone: Collie marked an issue Done for a commit on its project's
	// default branch that says it closes it (no actor; detail: why
	// "commit", commit, author), or the user did, confirming their Home
	// agent's proposal (detail: why "home", home: that conversation).
	// Detail also: project, key, from (the status before).
	IssueDone  = "issue.done"
	EpicDelete = "epic.delete" // detail: name, group

	UpdateSettings = "update.settings"
	// Updates themselves are package ops's events: update.started (by an
	// admin), update.scheduled, update.done, update.failed and
	// update.rolled_back; so are Collie's own alerts (disk.*, state.*, …).

	Firewall = "firewall" // the check of the agents' firewall changed state (detail: state)

	// LeftOut: entries of an actor (or, for nobody signed in, of an action)
	// that were left out to keep the log from being flooded (detail:
	// leftOut, action).
	LeftOut = "audit.leftout"
)

// SecurityActions are the changes a user should look over after signing
// out a device they lost: what could keep working for someone after that.
var SecurityActions = []string{
	PasskeyAdd, PasskeyRemove, DeviceLink, "recovery.",
	EnvPersonal, SettingsPersonal, InstructionsPersonal, PluginsPersonal,
	ClaudeAccount, ClaudeAccountRename, ClaudeAccountDelete, ClaudeAWSSignIn, GitHubConnect, GitHubDisconnect, GitHubAuthor, ProjectGitHub,
	CodexSignIn, CodexSignOut, AntigravitySignIn, AntigravitySignOut, OpenCodeKey, OpenCodeRemove,
	"schedule.", HomeRules, "paddock.",
}
