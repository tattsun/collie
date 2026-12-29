export type Agent = 'claude' | 'codex' | 'antigravity' | 'opencode'

/** The model and reasoning effort my new sessions of an agent start with ('' = the agent's own). */
export interface AgentDefaults {
  model?: string
  effort?: string
}

/** What the sessions I start get unless I choose otherwise. */
export interface SessionPrefs {
  agents: Partial<Record<Agent, AgentDefaults>>
  /** added to the system prompt of every agent I start */
  instructions?: string
  /** the web UI's color theme (none: follow the device) */
  theme?: string
  /** my browser's time zone, as it last told the server */
  timezone?: string
  /** no Web Push about comments */
  noCommentPush?: boolean
  /** show the room; unset: as the server's setting (roomDefault) */
  room?: boolean
  /** the room's character for my agents (room/avatars.ts); unset: the sheep */
  avatar?: string
  /** bedtime mode (bedtime.ts) */
  bedtime?: Bedtime
  /** go on by itself with a session that hit the usage limit, once that resets */
  autoContinue?: boolean
  /** what I chose in each project's sessions, where it isn't the default (startChoices.ts) */
  projects?: Record<string, ProjectPrefs>
}

/** What I last started a session with in one project, where it isn't the default. */
export interface ProjectPrefs {
  /** the permission mode, by agent */
  modes?: Partial<Record<Agent, string>>
  /** I turned the worktree off */
  noWorktree?: boolean
}

/** Every night from start to end ("23:00", "06:00", on my clock), Collie
 *  asks whether to go on each time I open it, and sends no notifications. */
export interface Bedtime {
  on: boolean
  start: string
  end: string
  /** "Not tonight" was pressed: not asked again until then (ms; the end of that night's bedtime) */
  skipUntil?: number
}

export interface Project {
  id: string
  name: string
  path: string
  createdAt: number
  ownerUser?: string
  ownerGroup?: string
  createdBy?: string
  runtime?: '' | 'host' | 'container'
  memory?: string
  cpus?: string
  pids?: number
  /** the containers may run Podman inside (admins decide) */
  nested?: boolean
  /** a GPU of the server's the containers get, by its CDI name (admins decide) */
  gpu?: string
  /** what the containers can connect to: '' the internet, 'allowlist' only netAllow's hosts */
  network?: '' | 'allowlist'
  netAllow?: string[]
  /** agent image: '' = the server's default, 'standard' = Collie's, else a custom image's id */
  image?: string
  /** what checks a session's committed work in a new container (its managers set it) */
  checkCommand?: string
  git: boolean
  /** a project made from a repository: 'cloning' while it is cloned, 'error' once that failed (why: error) */
  status?: '' | 'cloning' | 'error'
  error?: string
  /** where it is cloned from (without credentials), until it is cloned */
  cloneUrl?: string
  /** the user's Home: chats outside any project, coordinating the projects */
  home?: boolean
  /** the paddock it is in ('' or none: the default one); a Home's, the paddock it is the Home of */
  paddock?: string
  /** when it went into its paddock */
  paddockAt?: number
  /** a project of another server, shown here: where it runs, its GPUs, and
   *  whether this server keeps its issues */
  elsewhere?: { name: string; gpus?: string[]; issues?: boolean; offline?: boolean }
  /** users whose container still runs with older settings or an older image (in use when they changed) */
  pending?: string[]
}

/** A wall between my Homes: the Home of a paddock sees only its projects,
 *  and reaches out only to the agents' services and its allowlist. */
export interface Paddock {
  id: string
  name: string
  ownerUser?: string
  ownerGroup?: string
  netAllow?: string[]
  /** What its Homes reach: '' only the agents' services and netAllow
   *  (through Collie's proxy), 'internet' the whole internet. */
  homeNet?: '' | 'internet'
  /** The GitHub accounts owning its projects' repositories, as Collie
   *  last noted them: what a GitHub connection used there should reach. */
  githubOwners?: string[]
  /** Only GitHub connections that reach nothing but githubOwners'
   *  repositories (as last checked) are used there. */
  githubFitOnly?: boolean
  /** The names of its secrets (their values never leave the server). */
  secrets?: string[]
  /** Members may bring in MCP servers and plugins of their own (those
   *  each turns on there), and claude.ai's connectors with Codex's apps. */
  allowOwn?: boolean
  allowConnectors?: boolean
  /** Of its group's plugins (name@marketplace), those its projects get. */
  groupPlugins?: string[]
  createdBy?: string
  createdAt: number
  updatedAt: number
}

/** How one of my GitHub connections fits a paddock (session/paddock_github.go). */
export interface PaddockGitHub {
  conn: string
  /** ok: it reaches only the paddock's owners' repositories; warn: others too. */
  state: 'ok' | 'warn' | 'none' | 'unknown'
  owners: string[]
  inside: number
  insideRepos?: string[]
  outside?: string[]
  outsideRepos?: number
  more?: boolean
  checkedAt?: number
  error?: string
  /** The paddock takes only connections that fit, and this one doesn't
   *  (yet): its agents get no GitHub token from it. */
  unused?: boolean
}

/** A paddock's secrets, by name (session/paddock_secrets.go). */
export interface PaddockSecrets {
  keys: string[]
  /** Names an older file still has, which nobody gets. */
  ignored: string[]
  /** Names that reach the paddock's projects only, not its Homes (not
   *  a credential's). */
  notInHome: string[]
  /** Which one each is now, for those who manage them: another once it is
   *  replaced, and nothing of its value. */
  revs?: Record<string, string>
}

/** How each member's GitHub connection fits a paddock, for its owners:
 *  never which connection it is or where it reaches. */
export interface PaddockMembersGitHub {
  members: { user: string; name: string; state: 'ok' | 'warn' | 'none' | 'unknown'; used: boolean }[]
  /** The paddock's secrets have a GitHub token, used instead. */
  secretToken?: boolean
}

/** One of my own MCP servers or plugins, and whether it comes into a
 *  paddock (session/paddock_bring.go). */
export interface BringItem {
  kind: 'mcp' | 'plugin'
  name: string
  /** The host of an MCP server that runs elsewhere. */
  remote?: string
  agents?: ('claude' | 'codex')[]
  on: boolean
  /** Turned on, but changed in my profile since: out until turned on again. */
  changed?: boolean
}

/** What of mine I may bring into a paddock, and do. */
export interface PaddockBring {
  allowOwn: boolean
  allowConnectors: boolean
  items: BringItem[]
  connectors: boolean
}

/** A pinned plugin on a paddock's page (session/paddock_pins.go): what it
 *  came in at, an update its marketplace lists now (to take in), why the
 *  last check couldn't tell. Not pinned: it stays out until one is. */
export interface PinView {
  id: string
  pinned: boolean
  version?: string
  commit?: string
  at?: number
  /** Where its files come from (for those who take its updates in). */
  source?: string
  /** An update to take in: hash, to take in just that one; moved, its
   *  files come from another repository or folder than now. */
  update?: { version?: string; commit: string; hash?: string; source?: string; moved?: boolean }
  problem?: string
  /** "changed": changed in my profile since (a member's own). */
  out?: string
}

/** A pinned plugin dropped as its marketplace no longer lists it. */
export interface DroppedPin {
  id: string
  version?: string
  commit: string
  at: number
}

/** A paddock's pinned plugins: its group's (only its owners take their
 *  updates in) and my own there. */
export interface PaddockPins {
  group: PinView[]
  groupDropped: DroppedPin[]
  groupChecked?: number
  own: PinView[]
  ownDropped: DroppedPin[]
  ownChecked?: number
  canTake: boolean
}

/** My own variables for a paddock (session/paddock_env.go). */
export interface PaddockEnv {
  /** Not with ?names=1. */
  env: string
  /** The names in it. */
  keys: string[]
  /** The agents' keys of My environment, which reach inside all the same. */
  fromMine: string[]
  /** The keys of my default Claude account that don't reach inside. */
  accountLeft?: string[]
}

/** What moving a project to another paddock takes along or leaves behind. */
export interface PaddockMove {
  from: string
  to: string
  /** archived: out of my list, but its Home still reads it */
  conversations: { id: string; title: string; updatedAt: number; archived?: boolean }[]
  memory?: boolean
  others?: number
  schedules?: string[]
  rules?: number
  epics?: string[]
  githubOwners?: string[]
  /** How many people chose a GitHub connection for the project itself:
   *  the move drops those choices. */
  githubChoices?: number
  /** How many people's containers for it run: the move stops them. */
  running?: number
  /** Its network in the paddock it goes into: an allowlist of its hosts. */
  network?: { fromInternet?: boolean; fromHosts?: string[]; hosts: string[] }
  /** How many people have a container home for it: the move makes each
   *  anew, with only the agents' conversations (after: how many it did). */
  homes?: number
  /** What changes for my own agents in the paddock it goes into. */
  mine?: {
    /** My variables that don't reach in there: of My environment
     *  (envFrom ''), or mine for the paddock it leaves. */
    envLeft?: string[]
    envFrom?: string
    /** My own MCP servers and plugins that don't come in there. */
    left?: { kind: 'mcp' | 'plugin'; name: string }[]
    /** claude.ai connectors and Codex apps reach my agents there. */
    connectors?: boolean
  }
  /** The group's plugins that don't come in (not chosen for it). */
  groupPluginsLeft?: string[]
  /** Owners its remotes had at the move that the preview didn't show:
   *  not noted (the result only). */
  ownersLeftOut?: string[]
  blocked?: string[]
  archived?: number
  deleted?: number
}

/** What noting a paddock's owners again would do. */
export interface PaddockOwners {
  noted: string[]
  now: string[]
  added: string[]
  removed: string[]
}

/** Release updates (admins only). */
export interface UpdateStatus {
  current: string
  enabled: boolean
  repo?: string
  latest?: string
  notes?: string
  url?: string
  published?: number
  available: boolean
  canApply: boolean
  why?: string
  devBuild?: boolean
  auto: boolean
  checkedAt?: number
  checkError?: string
  phase?: '' | 'downloading' | 'preparing' | 'waiting' | 'scheduled' | 'restarting'
  /** The update in progress: now, later (announced) or quiet; '' automatic. */
  when?: '' | 'now' | 'later' | 'quiet'
  /** scheduled: when Collie restarts (ms). */
  restartAt?: number
  error?: string
  /** error is a download that didn't get through: automatic updates try again at the next check. */
  retry?: boolean
  busy: number
  last?: { from: string; to: string; ok: boolean; error?: string; at: number; rollback?: boolean }
}

/** How containers and agents stand on the server running a project. */
export interface ProjectRuntime {
  sandbox: SandboxStatus
  agents: Partial<Record<'container' | 'host', Partial<Record<Agent, boolean>>>>
}

export interface SandboxStatus {
  available: boolean
  limits?: boolean
  image?: string
  ready?: boolean
  building?: boolean
  error?: string
  log?: string
  shared?: string
  /** admin-defined images on top of Collie's standard one */
  images?: CustomImageStatus[]
  /** the image projects run unless they pick one ('' = standard) */
  defaultImage?: string
  memory?: string
  cpus?: string
  pids?: number
  /** always allowed on a network allowlist (the agents' own services) */
  netAgents?: string[]
  /** a starting list for a new allowlist */
  netSuggested?: string[]
  /** GPUs (CDI devices) projects can get */
  gpus?: string[]
}

/** A destination a project's containers asked for recently. */
export interface NetEntry {
  host: string
  port: number
  /** why it was refused: not on the list, at a private / local address,
   * or its tunnel carried something other than TLS for that name */
  blocked?: 'list' | 'address' | 'tls'
  /** the server name a tunnel refused for TLS asked for, when it named another */
  asked?: string
  count: number
  last: number
}

export interface CustomImageStatus {
  id: string
  name: string
  /** a build exists that projects can run */
  ready: boolean
  /** ...built from the current definition and standard image */
  current: boolean
  building?: boolean
  error?: string
  log?: string
}

/** A custom image's definition (admins). */
export interface CustomImageDef {
  id: string
  name: string
  containerfile: string
  updatedAt?: number
}

export interface ContainerInfo {
  userId?: string
  projectId?: string
  running?: boolean
  exists?: boolean
  /** runs with older settings or an older image until it restarts */
  outdated?: boolean
  mem?: string
  cpu?: string
  pids?: string
  limitsEnforced?: boolean
}

export type Status = 'starting' | 'running' | 'waiting' | 'idle' | 'stopped' | 'error'

export interface Session {
  id: string
  projectId: string
  agent: Agent
  title: string
  model?: string
  effort?: string
  mode: string
  cwd: string
  worktree?: boolean
  /** its owner removed the worktree's folder to free disk (archived then); a message makes it again */
  worktreeRemoved?: boolean
  branch?: string
  base?: string
  agentRef?: string
  status: Status
  /** while waiting: for an approval or an answer to a question (its latest open request) */
  waits?: 'approval' | 'question'
  /** while waiting: what that request asks, in a line (masked and cut by the server); mine only, and not for notifications.
   *  text: the first question, or what an approval is for; else tool and detail: what it is to run or change.
   *  more: how many other questions and approvals wait with it */
  asking?: { text?: string; tool?: string; detail?: string; more?: number }
  /** unread for me (each member has their own) */
  unread?: boolean
  /** its last turn ended with an error ('limit': the plan's usage limit) */
  failed?: 'error' | 'limit'
  /** with failed 'limit': when the limit resets (ms), if known */
  resetsAt?: number
  /** Collie goes on with it by itself after the usage limit: at (ms) or a little later; bySetting: as my setting says */
  autoContinue?: { at: number; bySetting?: boolean }
  /** how many messages in a row Collie sent it on its own, since a person last wrote */
  autoSent?: number
  /** what it is unread for, my Home tells me, not a notification: how a turn Home started and watches ended, or a question Home answered for me */
  homeTells?: boolean
  /** waiting on a question my Home agent may answer under my rules: my notification of it waits until then (ms); mine only */
  homeMayAnswer?: number
  /** a Home conversation of mine: how many issues its agent asks me to mark Done, in requests I haven't answered */
  doneAsk?: number
  /** the code that started it runs it unattended and tells me what matters: no notification of its turns ending, only of waiting for me */
  quiet?: boolean
  preview?: string
  /** what its agent's calls cost at API prices (an estimate); spend says it by model */
  costUsd?: number
  spend?: ModelSpend[]
  ctxUsed?: number
  ctxMax?: number
  /** whose plan usage its agent reports (a key of usage): for Claude, my account it started with; for Codex, my sign-in for the paddock (mine only) */
  usageKey?: string
  archived?: boolean
  createdAt: number
  updatedAt: number
  owner?: string
  shared?: boolean
  /** work the agent has running in the background, past the end of its turn */
  tasks?: BgTask[]
  /** the MCP servers the agent can't use until its owner signs in to them */
  mcpAuth?: string[]
  /** those of mcpAuth that are connectors of its owner's claude.ai account */
  mcpConnectors?: string[]
  /** the schedule that started it */
  schedule?: string
  /** the session (someone else's) it continues */
  from?: string
  /** the issue it works on */
  issue?: string
  /** my Home agent started it: the Home conversation that did, or 'home' when no one conversation did (a schedule Home made); mine only */
  startedByHome?: string
  /** Home conversations: the sessions Collie tells its agent about */
  watching?: string[]
  /** how many of its comment threads are open (not resolved) */
  threads?: number
  /** when its latest comment was written */
  commentAt?: number
  /** how many comments others wrote since I last caught up with them, and when that was */
  commentsUnread?: number
  commentsSeen?: number
  /** the latest runs of the project's check command on its committed work, newest first */
  checks?: Check[]
  /** the pull request of its branch on GitHub, once Collie found one; only its owner gets it */
  pr?: PullRequest
  /** what its agent does in its turn right now (the room draws it): edit, run, read, web, agent, tool, think, write */
  activity?: string
  /** a word or two on it: a file's name, a command, a search, a site */
  activityLabel?: string
  /** which of its owner's crew the room draws it as, from 1 (room/crew.ts) */
  crew?: number
}

/** What calls to one model cost at API prices, with their tokens. */
export interface ModelSpend {
  model: string
  /** input tokens neither read from the prompt cache nor written to it */
  input?: number
  cacheRead?: number
  cacheWrite?: number
  /** output tokens, the reasoning's too */
  output?: number
  costUsd?: number
  /** who priced the tokens: the agent, Collie (at the model's list prices), or no one */
  by?: 'agent' | 'collie' | 'unpriced'
}

/** A run of the project's check command on a session's committed work, in a new container. */
export interface Check {
  id: string
  status: 'running' | 'passed' | 'failed' | 'error'
  command: string
  /** the commit it ran on, once checked out */
  commit?: string
  /** the command's exit code */
  exit?: number
  /** why it could not run ('stopped': its owner stopped it) */
  error?: string
  startedAt: number
  endedAt?: number
}

/** A session's pull request on GitHub, as Collie last read it. */
export interface PullRequest {
  /** the repository it is to: owner/name */
  repo: string
  number: number
  url: string
  title?: string
  state: 'open' | 'merged' | 'closed'
  draft?: boolean
  /** the branch it is to */
  base?: string
  review?: 'approved' | 'changes' | 'required'
  conflict?: boolean
  /** how many of its latest commit's checks passed, failed, still run and were stopped, and how many more there are */
  passed?: number
  failed?: number
  running?: number
  stopped?: number
  uncounted?: number
  /** the GitHub token can't read them */
  noChecks?: boolean
  /** the first of those that failed, still run or were stopped */
  checks?: PullCheck[]
  /** how many other open pull requests the branch has */
  others?: number
  /** its agent was sent the checks that failed */
  sent?: boolean
  /** why it isn't kept up to date for now (little is left of GitHub's API limit, or it can't be reached), and when it was read */
  stale?: 'limit' | 'error'
  asOf?: number
}

export interface PullCheck {
  name: string
  state: 'failed' | 'running' | 'stopped'
  url?: string
}

/** A conversation among the people who can see a session, about it or one
 *  of its timeline items. Comments never go to the agent, unless the
 *  session's owner quotes one in a message. */
export interface Thread {
  id: string
  anchor: Anchor
  comments: Comment[]
  resolvedBy?: string
  resolvedAt?: number
  createdAt: number
  updatedAt: number
}

/** What a thread is about: a timeline item (and a passage of its text), or the session as a whole (no item). */
export interface Anchor {
  item?: string
  quote?: string
  /** the item's kind, and what it showed when the thread started (a caption, the start of a message) */
  kind?: 'user' | 'text' | 'media'
  label?: string
  /** upload id of the image media showed first */
  media?: string
}

export interface Comment {
  id: string
  by: string
  text: string
  ts: number
  edited?: number
  mentions?: string[]
  /** the owner's message that quoted it */
  quotedIn?: string
  reactions?: Reaction[]
}

/** An emoji people reacted with, and who, in the order they did (see Reactions.tsx). */
export interface Reaction {
  emoji: string
  by: string[]
}

/** A comment as the owner quoted it in a message of theirs. */
export interface Quote {
  comment: string
  thread: string
  by: string
  text: string
}

/** What a message replies to: a message of the agent's, or a passage of it. */
export interface Reply {
  item: string
  /** the passage; for the message as a whole, all of a short one, else its start (cut) */
  text: string
  passage?: boolean
  cut?: boolean
}

/** Starts a session with the same instructions at set times, or once (mine only). */
export interface Schedule {
  id: string
  owner: string
  projectId: string
  title?: string
  prompt: string
  agent: Agent
  model?: string
  effort?: string
  mode: string
  worktree?: boolean
  shared?: boolean
  /** five-field cron expression, read in tz ('' when it runs once) */
  cron: string
  tz: string
  /** the date and time it runs at, once: "2026-12-28T12:05", in tz */
  once?: string
  /** once: its time came while an earlier run was going; it starts after that one */
  waits?: boolean
  /** once: why it didn't run at its time */
  notRun?: string
  paused?: boolean
  /** why Collie paused it (not set when its owner did) */
  pausedWhy?: string
  /** runs in a row that failed */
  failures?: number
  /** next planned run (unix ms) */
  nextAt?: number
  /** the Home conversation told how its runs go (it may be gone: reportsTo) */
  tell?: string
  /** made by a Home agent, in this paddock */
  fromHome?: boolean
  paddock?: string
  createdAt: number
  updatedAt: number
  /** newest first */
  runs?: ScheduleRun[]
}

export interface ScheduleRun {
  id: string
  /** schedule: on time · catchup: late, Collie was not running · manual: run now */
  trigger: 'schedule' | 'catchup' | 'manual'
  at: number
  planned?: number
  /** planned times this one run stands for (Collie was not running) */
  missed?: number
  /** repeated skips folded into one entry */
  count?: number
  sessionId?: string
  status: 'running' | 'ok' | 'error' | 'skipped'
  error?: string
  endedAt?: number
}

export interface BgTask {
  id: string
  /** the agent's task type: local_bash, local_agent, monitor... */
  kind?: string
  title: string
  summary?: string
  /** the tool call that started it (a timeline item) */
  toolId?: string
  started: number
}

export interface Tool {
  name: string
  input?: any
  output?: string
  diff?: string
  status: 'running' | 'ok' | 'error' | 'denied' | 'interrupted'
}

export interface Option {
  id: string
  label: string
  style?: 'primary' | 'danger'
  /** what "Allow for this session" adds: a rule, a folder, a mode, or something else as the agent wrote it */
  adds?: { kind: 'rule' | 'dir' | 'mode' | 'other'; value: string }[]
}

export interface QOption {
  label: string
  description?: string
}

export interface Question {
  id: string
  header?: string
  question: string
  options?: QOption[]
  multi?: boolean
  other?: boolean
  secret?: boolean
}

export interface Ask {
  tool?: string
  input?: any
  title?: string
  body?: string
  bodyKind?: 'md' | 'code' | 'diff'
  options?: Option[]
  questions?: Question[]
  state: 'pending' | 'answered' | 'cancelled'
  answer?: string
  /** a part of it is masked; its owner can have it as it is (GET …/asks/<id>) */
  masked?: boolean
  /** what an approval's card warns of (riskLabel); unset from an older server */
  risks?: string[]
}

export interface PlanStep {
  step: string
  status: 'pending' | 'inProgress' | 'completed'
}

export interface Result {
  durationMs?: number
  costUsd?: number
  turns?: number
  isError?: boolean
  status?: string
  /** the turn hit the plan's usage limit */
  limit?: boolean
  /** with limit: when it resets (ms), if known */
  resetsAt?: number
}

export type Kind = 'user' | 'text' | 'thinking' | 'tool' | 'approval' | 'question' | 'plan' | 'notice' | 'error' | 'result' | 'media' | 'done_ask'

/** A file the agent showed the user (show_media), stored as an upload. */
export interface Media {
  id: string
  mime: string
  caption?: string
  name?: string
  /** an image's size in pixels, when the server can tell it */
  width?: number
  height?: number
}

export interface Item {
  id: string
  kind: Kind
  ts: number
  text?: string
  parent?: string
  done?: boolean
  tool?: Tool
  ask?: Ask
  plan?: PlanStep[]
  result?: Result
  /** upload names: attached to a user message, or images in a tool's result */
  images?: string[]
  /** other files attached to a user message (/api/files/<id>) */
  files?: AttachedFile[]
  media?: Media[]
  /** who sent a user message, answered an approval or question, or had Collie stop the agent (code interrupted) */
  by?: string
  /** home: sent for the user by their Home agent; schedule: by one of their schedules; collie: by Collie itself: its notification to Home (notes), or a message to go on (code says why) */
  via?: 'home' | 'schedule' | 'collie'
  notes?: Note[]
  /** what one of Collie's own errors is about: oom (out of memory), interrupted (Collie stopped the container or restarted), codex-login (OpenAI refused the Codex agent's sign-in, or there was none); on a message of Collie's own: limit (the usage limit that stopped the agent has reset) */
  code?: 'oom' | 'interrupted' | 'codex-login' | 'signin' | 'limit'
  /** comments the session's owner quoted in this message of theirs */
  quotes?: Quote[]
  /** the agent's messages, or passages of them, this message of the owner's replies to */
  replies?: Reply[]
  /** on a question: the owner's Home agent answered it for them, under one of their rules */
  homeAnswer?: HomeAnswer
  /** on a message of the owner's: the question whose Home answer it takes back */
  corrects?: string
  /** done_ask: the Home agent asks me to mark these issues Done (only I confirm it) */
  doneAsk?: DoneAsk
}

/** A Home agent's request to mark issues Done, which only its user answers. */
export interface DoneAsk {
  /** the issues, as they were when Home asked */
  issues: DoneAskIssue[]
  /** why Home asks, in its words */
  reason?: string
  state: 'pending' | 'confirmed' | 'declined'
  /** confirmed: the ones marked Done, and those left as they were (done, canceled or out of reach by then) */
  done?: string[]
  skipped?: string[]
  /** when it was answered */
  at?: number
}

export interface DoneAskIssue {
  id: string
  key: string
  title: string
  /** its project's name */
  project?: string
  status: IssueStatus
}

/** How the owner's Home agent answered a question for them. */
export interface HomeAnswer {
  /** the Home conversation that answered */
  conv?: string
  /** the rule it cited, and that rule's words then */
  rule: string
  ruleText: string
  /** why Home took the rule to cover the question */
  reason?: string
  /** the owner took it back then, answering `answer` in their message `message` */
  revokedAt?: number
  answer?: string
  message?: string
}

/** One kind of question my Home agent may answer for me ('' project: all of mine). */
export interface AnswerRule {
  id: string
  text: string
  project?: string
  /** the paddock whose Home follows it ('' or none: the default one) */
  paddock?: string
  createdAt: number
  updatedAt: number
}

/** A file a user attached to a message. */
export interface AttachedFile {
  id: string
  name: string
  size: number
}

/** What Collie told a Home agent: a change in a session it watches, or how a
 *  run of a schedule that reports to its conversation went (schedule is set). */
export interface Note {
  /** '' for a run without one */
  session: string
  title: string
  project?: string
  event:
    | 'done'
    | 'failed'
    | 'background'
    | 'waiting'
    | 'question'
    | 'error'
    | 'unwatched'
    | 'issue'
    // of a run
    | 'stopped'
    | 'limit'
    | 'unfinished'
    | 'notstarted'
    | 'skipped'
    | 'paused'
    | 'more'
  detail?: string
  /** the session's issue is done (as told to the Home agent) */
  issue?: string
  /** question: the rules under which Home may answer it, and until when my notification waited */
  rules?: { id: string; text: string }[]
  /** limit: when it goes on by itself */
  until?: number
  schedule?: string
  run?: string
  trigger?: ScheduleRun['trigger']
  at?: number
  once?: boolean
  /** more: how many runs, and how many of them failed or didn't run */
  count?: number
  failed?: number
}

export type IssueStatus = 'triage' | 'backlog' | 'todo' | 'in_progress' | 'in_review' | 'done' | 'canceled'

/** A piece of work in one project (see session/issues.go). */
export interface Issue {
  id: string
  projectId: string
  number: number
  /** API-41 */
  key: string
  title: string
  description?: string
  status: IssueStatus
  /** 0 none, 1 urgent, 2 high, 3 medium, 4 low */
  priority?: number
  /** a person, never an agent */
  assignee?: string
  labels?: string[]
  epic?: string
  /** issues that must be done first */
  blockedBy?: string[]
  checklist?: CheckItem[]
  /** sessions started from it, oldest first */
  sessions?: string[]
  /** the session whose agent proposed it (it starts in Triage) */
  proposedBy?: string
  /** on a proposal: the status its agent suggests accepting it into (none: todo) */
  suggested?: IssueStatus
  /** the issue it came from in another tracker: its key there (ENG-52) and address */
  externalKey?: string
  externalUrl?: string
  createdBy?: string
  createdAt: number
  updatedAt: number
  doneAt?: number
  events?: IssueEvent[]
  /** its description and events are left out (issueDetails.ts) */
  brief?: boolean
}

export interface CheckItem {
  text: string
  done?: boolean
  /** who ticked it: a user id, or 'agent' */
  by?: string
}

export interface IssueEvent {
  at: number
  by?: string
  /** agent (a session's agent), home, or collie (Collie did it) */
  via?: string
  session?: string
  kind: string
  from?: string
  to?: string
  /** a status change's reason: merged (its branch), commit (see commit), home (a person confirmed their Home's proposal; session: that conversation) */
  text?: string
  /** the commit on the default branch that says it closes the issue */
  commit?: { hash: string; author?: string; subject?: string }
}

/** Issues grouped across projects, with what their work shares. */
export interface Epic {
  id: string
  name: string
  description?: string
  ownerUser?: string
  ownerGroup?: string
  /** projects linked to it by hand (ids); its projects are these and those of its issues */
  projects?: string[]
  lead?: string
  /** YYYY-MM-DD */
  target?: string
  contract?: string
  version?: number
  contractAt?: number
  contractBy?: string
  notes?: EpicNote[]
  closed?: boolean
  createdBy?: string
  createdAt: number
  updatedAt: number
}

export interface EpicNote {
  id: string
  at: number
  by?: string
  via?: string
  session?: string
  issue?: string
  text: string
}

export interface Command {
  name: string
  description?: string
  hint?: string
}

export interface ModelOpt {
  id: string
  label: string
  description?: string
  /** The reasoning efforts the model takes, lowest first, where the agent says (Codex, OpenCode); empty when it takes none. */
  efforts?: string[]
  /** The effort it uses when none is chosen. */
  defaultEffort?: string
  /** The model the agent uses when none is chosen. */
  default?: boolean
  /** Who serves it, where the agent has many providers (OpenCode). */
  provider?: string
  /** US dollars per million tokens. */
  price?: { in: number; out: number }
  /** How many tokens it takes. */
  context?: number
}

export interface Caps {
  commands?: Command[]
  models?: ModelOpt[]
  /** The one the session runs with, of an agent whose list is asked for apart (OpenCode: openCodeModels.ts). */
  model?: ModelOpt
}

/** One rate-limit window of an agent account's plan. */
export interface UsageWindow {
  /** five_hour | seven_day | seven_day_opus… (Claude); primary | secondary (Codex) */
  id: string
  label?: string
  /** share used, 0-100 (can run past 100) */
  pct: number
  /** unix ms */
  resetsAt?: number
  /** window length in minutes, when known */
  mins?: number
  status?: string
  /** when it was reported (unix ms) */
  at?: number
}

/** An agent account's plan usage, as last reported by one of my sessions:
 * by agent, and for Claude by account ("claude:<account id>"; "claude" for
 * Claude Code signed in without one of my accounts), for Codex by paddock
 * ("codex:<paddock id>"; "codex" for the default one's sign-in). */
export interface AgentUsage {
  agent?: Agent
  /** my Claude account's id */
  account?: string
  /** its name, when I have more than one Claude account with a plan */
  name?: string
  /** Codex: the paddock whose sign-in it is of (none: the default one's) */
  paddock?: string
  windows: UsageWindow[]
  /** Claude: allowed | allowed_warning | rejected */
  status?: string
  plan?: string
  updatedAt: number
}

export interface ModeInfo {
  id: string
  label: string
}

export interface TermInfo {
  id: string
  cwd: string
  title: string
  owner?: string
  project?: string
  isolated?: boolean
  createdAt: number
}

export interface FileChange {
  path: string
  status: string
  diff: string
  binary?: boolean
}

export interface Changes {
  repo: boolean
  branch?: string
  files: FileChange[]
  commits?: string[]
  moreCommits?: boolean
  base?: string
  to?: string
  // A session's changes: since its worktree branch was made ("branch"), or
  // since it started in the project folder ("start").
  since?: 'branch' | 'start'
  // Compared from where the branch meets upstream (origin/main) rather
  // than from movedFrom, which upstream already has.
  upstream?: string
  movedFrom?: string
  inUpstream?: string
}

export interface UserInfo {
  id: string
  name: string
  displayName: string
  admin?: boolean
  /** the room's character for their agents; unset: the sheep */
  avatar?: string
}

/** Something about the user's own account they should know (see Alerts.tsx). */
export interface Notice {
  /** recovery-used: a passkey someone else's link added; recovery-link: an admin's link for this account is open */
  kind: 'recovery-used' | 'recovery-link'
  passkey?: string
  name?: string
  /** recovery (an admin's link) or server (made with `collie link`) */
  via?: string
  by?: string
  approved?: string
  at: number
  expires?: number
}

/** A recovery link waiting for a second admin. */
export interface PendingRecovery {
  id: string
  user: string
  userName: string
  requestedBy: string
  requestedByName: string
  createdAt: number
  expiresAt: number
}

/** The firewall check (admins only). */
export interface FirewallState {
  checked: boolean
  state: 'ok' | 'exposed' | 'unverified' | 'error' | ''
  at: number
  problems?: string[]
  error?: string
  blocking?: boolean
  direct?: boolean
  running?: boolean
}

export interface SecurityAlerts {
  notices: Notice[]
  recoveries?: PendingRecovery[]
  firewall?: FirewallState
}

/** An audit log entry (internal/audit). */
export interface AuditEntry {
  t: number
  action: string
  scope: string
  actor?: string
  actorName?: string
  user?: string
  userName?: string
  group?: string
  groupName?: string
  target?: string
  targetName?: string
  ip?: string
  device?: string
  agent?: string
  via?: string
  detail?: Record<string, any>
}

export interface GroupInfo {
  id: string
  name: string
  members: Record<string, 'owner' | 'member'>
  myRole?: 'owner' | 'member' | ''
}

export interface ProfileFile {
  path: string
  size: number
  dir?: boolean
}

/** What things are called, and how many more there are whose name isn't told (what looks like an address or a key). */
export interface Names {
  names: string[]
  others: number
}

/** What each level gives the agents, by name and number (GET /api/settings/tools). */
export interface PluginNames {
  on: Names
  off: Names
}
export interface ProfileLevel {
  skills: Names
  mcp: Names
  /** null: they can't be read. */
  plugins: PluginNames | null
  env: number
}
export interface ToolLevels {
  server: ProfileLevel
  me: ProfileLevel
  groups: Record<string, PluginNames | null>
  projects: Record<string, { plugins: PluginNames | null; env: number }>
  paddocks: Record<string, { env: number; secrets: number; own: number }>
  /** Other servers whose projects aren't among these: they couldn't be read. */
  unread?: string[]
}

/** Claude Code plugins of one level (Claude Code's own settings keys). */
export interface MarketplaceSource {
  source: string // github | git | url (directory: from a repository)
  repo?: string
  url?: string
  path?: string
}

export interface PluginSet {
  enabledPlugins?: Record<string, boolean>
  extraKnownMarketplaces?: Record<string, { source: MarketplaceSource }>
}

export type PluginLevel = 'global' | 'group' | 'personal' | 'project' | 'repo'

export interface EffectivePlugin {
  id: string
  enabled: boolean
  from: PluginLevel
}

export interface CatalogPlugin {
  id: string
  name: string
  description?: string
}

/** Something admins should know about the server (Go: ops.Event). */
export interface OpsEvent {
  id: string
  at: number
  kind: string
  level: 'info' | 'warn' | 'error'
  actor?: string
  text: string
  attrs?: Record<string, string | number | boolean>
  alert?: boolean
}

export interface DiskUsage {
  paths: string[]
  total: number
  free: number
  used: number
  pct: number
  level: 'ok' | 'warn' | 'full'
  error?: string
}

/** The server's state a page shows: alerts and disks for admins. */
export interface OpsStatus {
  diskFull: boolean
  alerts?: OpsEvent[]
  disks?: DiskUsage[]
  /** A coming restart for an update, shown to everyone. */
  restart?: { phase: 'scheduled' | 'restarting'; at?: number; version?: string }
}
