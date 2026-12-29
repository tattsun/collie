import { signal, computed, batch, effect, type ReadonlySignal } from '@preact/signals'
import { t, ts } from './i18n'
import { themeFromServer } from './theme'
import type { Agent, AgentUsage, AnswerRule, SecurityAlerts, Caps, Epic, GroupInfo, Issue, Item, ModeInfo, OpsStatus, Paddock, Project, ProjectRuntime, Reaction, SandboxStatus, Schedule, Session, SessionPrefs, Status, TermInfo, Thread, UpdateStatus, UserInfo } from './types'
import { XHR, frontDoorExpired, signInAtFrontDoor } from './frontdoor'
import { moduleMessage, moduleState, screens } from './modules'
import { appNotify, inApp } from './desktopapp'
import { appName, serverName } from './appname'
import { bedtimeAt } from './bedtime'
import { newer, withDetails } from './issueDetails'
import { api } from './api'
import { keep } from './keep'
import { textIn, tooMany } from './keptChats'
import { sockCheck } from './sockCheck'
import { wantsMe } from './attention'
import { lastOf, openDoneAsks, prepend, rejoin, settled, type Loaded } from './timelineTree'
import { clockTime } from './util'
import { reportChoices } from './schedule'
import { dropPending } from './githubPending'
import { draftsOf, dropDrafts } from './settingsDrafts'
import { dropSignIns } from './signInsBegun'
import { movedTo } from './settingsMoved'

// ---------------------------------------------------------------- state

export const authed = signal<boolean | null>(null)
/** Whether this page load's or sign-in's state has arrived (applyState):
 *  until then my preferences and the rest are the empty ones the page
 *  starts with. A reconnect sends the state again; this stays true. */
export const stateLoaded = signal(false)
export const conn = signal<'connecting' | 'online' | 'offline'>('connecting')
// Work projects; the user's Home (a project too, server-side) is kept apart.
export const projects = signal<Project[]>([])
/** My Home in the default paddock (Home, as it always was). */
export const homeProject = signal<Project | null>(null)
/** My Homes in the other paddocks I see, each made when first opened. */
export const paddockHomes = signal<Project[]>([])
/** The paddocks I see: mine and my groups'. */
export const paddocks = signal<Paddock[]>([])
export const paddockById = computed(() => new Map(paddocks.value.map((p) => [p.id, p])))
export const sessions = signal<Session[]>([])
/** My schedules (nobody else's are ever sent). */
export const schedules = signal<Schedule[]>([])
/** The issues of the projects I see, and the epics of mine and my groups. */
export const issues = signal<Issue[]>([])
export const epics = signal<Epic[]>([])
export const agentCaps = signal<Record<string, Caps>>({})
/** Counts the news about OpenCode's models: my list for the project is another ('': for all of them; openCodeModels.ts). */
export const openCodeNews = signal<{ project: string; n: number }>({ project: '', n: 0 })
/** My agent accounts' plan usage: by agent, Claude's by account and Codex's by paddock (see AgentUsage). */
export const usage = signal<Record<string, AgentUsage>>({})
/** Ticks every 30s, for "resets in…" texts and windows that have reset. */
export const clock = signal(Date.now())
setInterval(() => (clock.value = Date.now()), 30_000)
export const modes = signal<Record<string, ModeInfo[]>>({})
/** The reasoning efforts each agent takes, lowest first (OpenCode: those a model may take, for models whose own are not known yet). */
export const efforts = signal<Record<string, string[]>>({})
/** What the sessions I start get unless I choose otherwise. */
export const sessionPrefs = signal<SessionPrefs>({ agents: {} })
/** Counts the variables saved here: what they decide elsewhere on the page
 *  is asked for again. */
export const varsSaved = signal(0)
/** Which questions my Home agent may answer for me (null: not loaded yet; see HomeAnswers.tsx). */
export const answerRules = signal<AnswerRule[] | null>(null)
/** Which agents can run, by where a project's agents run: in containers
 *  (the image has its own) or on the server (its PATH). */
export const agentsAvail = signal<Partial<Record<'container' | 'host', Partial<Record<Agent, boolean>>>>>({})
/** Whether the agent can run in the project's runtime; only a known "no" says no.
 *  (Antigravity doesn't run in a paddock's Home on its allowlist: its web
 *  search works from Google's servers, past the wall.) */
export const agentAvail = (p: Project | null | undefined, agent: Agent) =>
  !p ||
  (!(p.home && p.paddock && agent === 'antigravity' && paddockById.value.get(p.paddock)?.homeNet !== 'internet') &&
    ((p.elsewhere && farRuntime.value[p.id]?.agents) || agentsAvail.value)[p.runtime === 'container' ? 'container' : 'host']?.[agent] !== false)
export const terms = signal<TermInfo[]>([])
export const sandbox = signal<SandboxStatus>({ available: false })
/** How containers and agents stand on the servers running projects shown
 *  from elsewhere, by project (see runtime.ts). */
export const farRuntime = signal<Record<string, ProjectRuntime>>({})
/** The containers of the server running the project: this one's, or (a
 *  project from elsewhere) that server's, once loadRuntime heard. */
export const projectSandbox = (p: Project): SandboxStatus =>
  p.elsewhere ? farRuntime.value[p.id]?.sandbox || { available: true } : sandbox.value
/** Whether that has been heard: a server that is offline doesn't say. */
export const runtimeKnown = (p: Project) => !p.elsewhere || !!farRuntime.value[p.id]?.sandbox
export const root = signal('')
export const rootBase = signal('')
export const version = signal('')
/** New releases and updating to them (admins only; null for others). */
export const updateStatus = signal<UpdateStatus | null>(null)
export const opsStatus = signal<OpsStatus>({ diskFull: false })
export const me = signal<UserInfo | null>(null)
export const users = signal<UserInfo[]>([])
export const groups = signal<GroupInfo[]>([])
// signed in with the legacy token (no passkey yet): prompt to add one
export const security = signal<SecurityAlerts>({ notices: [] })
/** The recovery links another admin asks for that are mine to approve: not for my own account. */
export const recoveriesForMe = computed(() => (security.value.recoveries || []).filter((x) => x.requestedBy !== me.value?.id && x.user !== me.value?.id))
/** Whether this user may create groups (admins can keep that to themselves). */
export const canCreateGroups = signal(true)
/** The room for those who haven't chosen: on, unless an admin turned it off. */
export const roomDefault = signal(false)
/** Everyone, not only admins, sees the server's metrics (an admin's choice). */
export const metricsPublic = signal(false)
/** Whether the server's metrics are mine to see. Not in the desktop app:
 * Collie reads them from Linux, and a Mac has Activity Monitor. */
export const canSeeMetrics = computed(() => !desktop.value && (!!me.value?.admin || metricsPublic.value))
/** Whether the room shows: my own choice, else the server's. */
export const roomOn = computed(() => sessionPrefs.value.room ?? roomDefault.value)
export const legacyLogin = signal(false)
/** Collie runs for the desktop app: one person on this machine, signed in by
 * the app, so there are no passkeys, invitations or sign-in links. */
export const desktop = signal(false)
export const passkeyCount = signal(0)
/** Projects (Home too) where my Claude Code agents would find no account to
 *  use: sending there would only fail, so the UI asks for one first. */
export const claudeMissing = signal<string[]>([])
/** Of those, the ones where the account I chose, for the project or its
 *  paddock, was deleted: Claude Code waits for me to choose another. */
export const claudeLost = signal<string[]>([])

/** Whether a Claude message in this project would fail for want of an account. */
export const needsClaudeAccount = (projectId: string | undefined, agent: string) =>
  agent === 'claude' && !!projectId && claudeMissing.value.includes(projectId)

/** My Codex login, as Collie can tell: kind '' is one it doesn't know the form of. */
export interface CodexLogin {
  kind: '' | 'chatgpt' | 'apiKey'
  email?: string
  /** The ChatGPT plan: plus, pro, team, business… */
  plan?: string
  /** When it was last written: signed in, or renewed by Codex (ms). */
  at: number
  /** OpenAI refused it to one of my agents since. */
  refused?: boolean
}
/** How my Codex login stands. elsewise: none, but my environment or Codex
 *  config may give Codex a key of its own. Null where Codex runs with the
 *  server's own login (no containers). */
export interface CodexStatus {
  login: CodexLogin | null
  elsewise?: boolean
}
export const codexStatus = signal<CodexStatus | null>(null)

/** Whether a Codex message in this project would fail for want of a login:
 *  my agents there run in a container, with my login for the project's
 *  paddock, and I have none there (or OpenAI refused it). */
export const needsCodexLogin = (projectId: string | undefined, agent: string) => {
  const p = projectId ? projectById.value.get(projectId) : undefined
  const st = p && codexStatusIn(p.paddock)
  if (agent !== 'codex' || !p || !st || p.runtime !== 'container') return false
  return st.login ? !!st.login.refused : !st.elsewise
}

/** My Antigravity sign-in: with Google, or a Gemini API key Collie keeps. */
export interface AntigravityLogin {
  kind: 'google' | 'apiKey'
  /** When I signed in (ms). */
  at: number
}
/** How my Antigravity sign-in stands. elsewise: my environment gives Gemini
 *  an API key. Null where Antigravity runs with the server's own sign-in
 *  (no containers). */
export interface AntigravityStatus {
  login: AntigravityLogin | null
  elsewise?: boolean
}
export const antigravityStatus = signal<AntigravityStatus | null>(null)

/** Whether an Antigravity message in this project would fail for want of a
 *  sign-in: my agents there run in a container, with my own, and I have none. */
export const needsAntigravityLogin = (projectId: string | undefined, agent: string) => {
  const p = projectId ? projectById.value.get(projectId) : undefined
  const st = p && antigravityStatusIn(p.paddock)
  if (agent !== 'antigravity' || !p || !st || p.runtime !== 'container') return false
  return !st.login && !st.elsewise
}

/** A model provider my OpenCode has credentials for: api (a key), oauth
 *  (signed in from a terminal) or wellknown (an organization's). */
export interface OpenCodeProvider {
  id: string
  type: string
}
/** Which providers my OpenCode can use: its own credentials, and those my
 *  environment gives a key to (env). Null without containers. */
export interface OpenCodeStatus {
  providers: OpenCodeProvider[]
  env: string[]
  /** What else a provider with a key takes before it works, by provider. */
  needs?: Record<string, string[]>
  at?: number
}
export const openCodeStatus = signal<OpenCodeStatus | null>(null)

/** My agents' sign-ins for a paddock: each paddock has its own, none
 *  copied from another or from mine outside paddocks (sandbox/signins.go).
 *  Null each where the agent runs with the server's own (no containers). */
export interface PaddockSignIns {
  codex: CodexStatus | null
  antigravity: AntigravityStatus | null
  opencode: OpenCodeStatus | null
}
/** By paddock, for each paddock I see. */
export const paddockSignIns = signal<Record<string, PaddockSignIns>>({})

/** Where the routes for my sign-ins are: mine outside paddocks (no
 *  paddock, or the default one's ''), or mine for a paddock. */
/** The paddock whose sign-ins my agents in the project get ('': mine outside paddocks). */
export const projectPaddock = (projectId?: string) => (projectId && projectById.value.get(projectId)?.paddock) || ''
export const signInBase = (pd?: string) => (pd ? `/api/paddocks/${encodeURIComponent(pd)}` : '/api/me')
/** Where to sign that agent of mine in, for a paddock or outside them. */
export const signInsPage = (agent: 'codex' | 'antigravity' | 'opencode', pd?: string) => `#/settings/${pd ? `paddocks/${pd}` : 'accounts'}?at=${agent}`

export const codexStatusIn = (pd?: string) => (pd ? paddockSignIns.value[pd]?.codex || null : codexStatus.value)
export const antigravityStatusIn = (pd?: string) => (pd ? paddockSignIns.value[pd]?.antigravity || null : antigravityStatus.value)
export const openCodeStatusIn = (pd?: string) => (pd ? paddockSignIns.value[pd]?.opencode || null : openCodeStatus.value)

/** Notes how one of my agents' sign-ins stands now, for a paddock or outside them. */
export function setSignIn<K extends keyof PaddockSignIns>(pd: string | undefined, k: K, v: PaddockSignIns[K]) {
  if (!pd) {
    if (k === 'codex') codexStatus.value = v as CodexStatus | null
    else if (k === 'antigravity') antigravityStatus.value = v as AntigravityStatus | null
    else openCodeStatus.value = v as OpenCodeStatus | null
    return
  }
  const was = paddockSignIns.value[pd] || { codex: null, antigravity: null, opencode: null }
  paddockSignIns.value = { ...paddockSignIns.value, [pd]: { ...was, [k]: v } }
}

const signInsLoading = new Map<string, Promise<unknown>>()
/** Fetches how my sign-ins for a paddock stand (one shared with me since
 *  the page loaded, say). */
export function loadPaddockSignIns(pd: string): Promise<unknown> {
  const going = signInsLoading.get(pd)
  if (!pd || going) return going || Promise.resolve()
  const asked = api<PaddockSignIns>('GET', `${signInBase(pd)}/sign-ins`)
    .then((v) => (paddockSignIns.value = { ...paddockSignIns.value, [pd]: v }))
    .catch(() => {})
    .finally(() => signInsLoading.delete(pd))
  signInsLoading.set(pd, asked)
  return asked
}

export const userById = computed(() => new Map(users.value.map((u) => [u.id, u])))
export const groupById = computed(() => new Map(groups.value.map((g) => [g.id, g])))

export function userName(id?: string): string {
  if (!id) return ''
  return userById.value.get(id)?.displayName || t('(former member)')
}

/** Bob (bob): what someone is called, with their account's name, where it
 *  mustn't be anyone else. */
export function fullName(id: string, name: string): string {
  const shown = userById.value.get(id)?.displayName
  return shown && shown !== name ? `${shown} (${name})` : name
}

/** Where a project of another server runs: that server's name, and that it
 *  can't be reached now. */
export function whereLabel(p: Project): string {
  if (!p.elsewhere) return ''
  return p.elsewhere.offline ? t('{name} (offline)', { name: p.elsewhere.name }) : p.elsewhere.name
}

/** Said of an account or a connection chosen for a project of another server:
 *  what its agents get there isn't known here. */
export const onlyChosen = (server: string) => t('Runs on {name}: a variable used there instead isn’t shown', { name: server })

/** Owner label of a project: "" for my own, else the group name. */
export function ownerLabel(p: Project): string {
  if (p.ownerGroup) return groupById.value.get(p.ownerGroup)?.name || 'group'
  if (p.ownerUser && p.ownerUser !== me.value?.id) return userName(p.ownerUser)
  return ''
}

/** Whether I manage the project: its owner, or an owner of its group. */
export function projectManager(p: Project): boolean {
  return p.ownerUser ? p.ownerUser === me.value?.id : groupById.value.get(p.ownerGroup || '')?.myRole === 'owner'
}

/** Whether I may stop or restart every member's containers of the project
 *  (else only my own): I manage it, or I'm an admin. */
export function mayStopAll(p: Project): boolean {
  return projectManager(p) || !!me.value?.admin
}

/** Whether I started the session. Other people's sessions are view-only:
 *  their agents run with their starters' accounts and tokens. */
export function mine(s: Session): boolean {
  return !s.owner || s.owner === me.value?.id
}

export const projectById = computed(() => {
  const m = new Map(projects.value.map((p) => [p.id, p]))
  if (homeProject.value) m.set(homeProject.value.id, homeProject.value)
  for (const h of paddockHomes.value) m.set(h.id, h)
  return m
})
/** A conversation in one of my Homes (no one else's Home is ever sent). */
export const homeChat = (s: Session) =>
  (!!homeProject.value && s.projectId === homeProject.value.id) || paddockHomes.value.some((h) => h.id === s.projectId)
export const sessionById = computed(() => new Map(sessions.value.map((s) => [s.id, s])))
export const scheduleById = computed(() => new Map(schedules.value.map((s) => [s.id, s])))
/** Schedules that were to run once and didn't: I run them now or choose a new time. */
export const notRun = computed(() => schedules.value.filter((s) => s.notRun))
/** The Home conversations a schedule in the project can report to. */
export const reportConvs = (projectId: string, s?: Schedule) => {
  const paddock = projectById.value.get(projectId)?.paddock || ''
  // (What a Home wrote stays in its paddock.)
  if (s?.fromHome && (s.paddock || '') !== paddock) return []
  return reportChoices(sessions.value, (h) => (homeChat(h) ? projectById.value.get(h.projectId)?.paddock || '' : undefined), paddock)
}
/** The Home conversation the schedule reports to, if it (still) can. */
export const reportsTo = (s: Schedule) => (s.tell ? reportConvs(s.projectId, s).find((h) => h.id === s.tell) : undefined)
export const issueById = computed(() => new Map(issues.value.map((x) => [x.id, x])))
export const epicById = computed(() => new Map(epics.value.map((e) => [e.id, e])))

// What waits for me, failed or has news for me: attention.ts.
export { failed, turnFailed, waitsForAnswer } from './attention'

/** The status to show: an agent's error I've seen shows as stopped. */
export const shownStatus = (s: Session): Status => (s.status === 'error' && !s.unread ? 'stopped' : s.status)

/** My sessions that need me or have news for me (other people's are theirs to answer). */
export const attention = computed(() => sessions.value.filter((s) => mine(s) && wantsMe(s)))

// ---------------------------------------------------------------- routing

export interface Route {
  name: 'home' | 'new' | 'session' | 'projects' | 'project' | 'settings' | 'schedules' | 'issues' | 'issue' | 'epic' | 'room' | 'help' | 'more' | 'metrics' | 'module'
  /** In Settings, whose page of the topic in tab it is. A module's screen:
   *  its path (modules.ts), with the rest of the address in tab. */
  id?: string
  tab?: string
  query: URLSearchParams
}

/** The screen an address opens. */
export function parseHash(hash = location.hash): Route {
  const h = hash.replace(/^#/, '') || '/'
  const [path, qs] = h.split('?')
  const parts = path.split('/').filter(Boolean)
  const query = new URLSearchParams(qs || '')
  if (parts[0] === 's' && parts[1]) return { name: 'session', id: parts[1], tab: parts[2] || 'chat', query }
  if (parts[0] === 'p' && parts[1]) return { name: 'project', id: parts[1], tab: parts[2] || 'sessions', query }
  if (parts[0] === 'projects') return { name: 'projects', query }
  if (parts[0] === 'settings') return { name: 'settings', tab: parts[1], id: parts[2], query }
  if (parts[0] === 'schedules') return { name: 'schedules', id: parts[1], query }
  if (parts[0] === 'issues') return { name: 'issues', tab: parts[1] || 'mine', query }
  if (parts[0] === 'i' && parts[1]) return { name: 'issue', id: parts[1], query }
  if (parts[0] === 'epic' && parts[1]) return { name: 'epic', id: parts[1], query }
  if (parts[0] === 'new') return { name: 'new', query }
  if (parts[0] === 'room') return { name: 'room', id: parts[1], query }
  if (parts[0] === 'help') return { name: 'help', tab: parts.slice(1).join('/'), query }
  if (parts[0] === 'more') return { name: 'more', query }
  if (parts[0] === 'metrics') return { name: 'metrics', query }
  if (parts[0] && screens.value.some((s) => s.path === parts[0])) return { name: 'module', id: parts[0], tab: parts.slice(1).join('/'), query }
  return { name: 'home', query }
}

/** The screens Settings leads to (settingsIndex.ts), and Settings. */
export const isSettings = (r: Route) => r.name === 'settings' || (r.name === 'project' && r.tab === 'settings')

/** The place on a settings screen to go to (jump.ts): the marks to look for, the likeliest first. */
export const jumpTo = signal<string[] | null>(null)

/** The screen the address opens, once ?at= (where on it to go) is taken out
 *  of the address: it is gone to once, not at every return to the screen. */
function openedRoute(): Route {
  const now = movedTo(location.hash)
  if (now !== location.hash) history.replaceState(history.state, '', now)
  const r = parseHash()
  const at = isSettings(r) || r.name === 'project' ? r.query.get('at') : null
  if (at) {
    r.query.delete('at')
    const rest = r.query.toString()
    history.replaceState(history.state, '', location.hash.replace(/\?.*/, '') + (rest ? '?' + rest : ''))
  }
  jumpTo.value = at ? at.split(',') : null
  return r
}

/** Reads the address again: once the modules' screens are known, one of
 *  theirs may be open. */
export function reroute() {
  route.value = parseHash()
}

export const route = signal<Route>(openedRoute())

/** What I looked at last, before Settings and in it: the project, paddock
 *  and group whose settings it then leads to. */
export const lookedAt = signal<{ session?: string; issue?: string; project?: string; paddock?: string; group?: string }>({})
effect(() => {
  const r = route.value
  const was = lookedAt.peek()
  if (r.name === 'session') lookedAt.value = { session: r.id }
  else if (r.name === 'issue') lookedAt.value = { issue: r.id }
  else if (r.name === 'project') lookedAt.value = { project: r.id }
  else if (r.name === 'new') lookedAt.value = { project: r.query.get('project') || undefined }
  else if (r.name === 'settings' && r.tab === 'paddocks' && r.id) lookedAt.value = { ...was, paddock: r.id }
  else if (r.name === 'settings' && r.tab === 'groups' && r.id) lookedAt.value = { ...was, group: r.id }
  // (On a phone, More is on the way to Settings.)
  else if (!isSettings(r) && r.name !== 'more') lookedAt.value = {}
})

/** The phone layout: one screen at a time, with the tab bar at the bottom. */
const narrowQuery = matchMedia('(max-width: 860px)')
export const narrow = signal(narrowQuery.matches)
narrowQuery.addEventListener('change', () => (narrow.value = narrowQuery.matches))

/** The screen a screen's Back leads to when there is no earlier screen to
 *  go back to ('' for a screen that has none: the list, and on a phone the
 *  first screen of each tab). */
export function parentOf(r: Route): string {
  const tabs = narrow.value
  // On a phone, the screens without a tab of their own sit under More.
  const more = tabs ? '#/more' : '#/'
  const settings = '#/settings'
  switch (r.name) {
    case 'home':
      return ''
    case 'more':
      return tabs ? '' : '#/'
    case 'project':
      if (tabs && r.id === homeProject.value?.id) return ''
      // A paddock's Home is reached from the default one's page.
      if (homeProject.value && paddockHomes.value.some((h) => h.id === r.id)) return `#/p/${homeProject.value.id}`
      return '#/'
    case 'session': {
      // A Home conversation sits in its Home.
      const pid = sessionById.value.get(r.id || '')?.projectId
      const h = pid ? projectById.value.get(pid) : undefined
      return h?.home ? `#/p/${h.id}` : '#/'
    }
    case 'new': {
      const p = r.query.get('project')
      return p && projectById.value.has(p) ? `#/p/${p}` : '#/'
    }
    case 'schedules':
      return r.id ? '#/schedules' : tabs ? '' : '#/'
    case 'issues':
      // On a phone, My issues, Board and Epics are all the Issue tab's first screen.
      return tabs ? '' : r.tab && r.tab !== 'mine' ? '#/issues' : '#/'
    case 'issue': {
      // On a phone an issue is under the Issue tab, wherever it was opened from.
      const x = issueById.value.get(r.id || '')
      return x && !tabs ? `#/p/${x.projectId}/issues` : '#/issues'
    }
    case 'epic':
      return '#/issues/epics'
    case 'settings':
      // (One paddock's page sits in the list of paddocks, a group's in that of the groups.)
      return r.id ? `${settings}/${r.tab}` : r.tab ? settings : more
    case 'help':
      return r.tab ? '#/help' : more
    case 'room':
    case 'metrics':
    case 'module':
      return more
    default:
      return '#/'
  }
}

// History. Every entry Collie makes carries its depth in history.state: 0
// for the first screen of this visit, one more for each screen opened on
// top. With it the in-app Back can do what a back swipe (or Android's back
// button) does, history.back(), whenever there is a screen of ours to go
// back to: if it opened the parent screen instead, the next back swipe
// would come back to the screen just left. Screens are opened on top only
// when going deeper (a list → one of its items); tabs, and the screen a
// form leads to once it is sent, take the place of the current entry.
type NavState = {
  collie: number
  overlay?: true
  /** The depth of the Settings this settings screen was opened from. */
  settings?: number
  /** What a screen keeps for coming back to it (keepHere). */
  kept?: unknown
}
const depthOf = (st: unknown): number => {
  const d = (st as NavState | null)?.collie
  return typeof d === 'number' ? d : -1
}
/** How deep Settings is under the current entry, when that is a settings
 *  screen opened from there (at its own depth on Settings itself). */
let settingsAt = (history.state as NavState | null)?.settings
/** The state for hash's entry at depth d, opened from a screen or in its
 *  place. It is the current entry from then on. */
function entryAt(d: number, hash: string, from: Route = route.peek()): NavState {
  const r = parseHash(hash)
  // (On a computer its topics are beside each other, each as good as Settings itself.)
  if (r.name === 'settings' && (!r.tab || !narrow.peek())) settingsAt = d
  else if (!isSettings(r) || !isSettings(from) || settingsAt === undefined || settingsAt >= d) settingsAt = undefined
  return settingsAt === undefined ? { collie: d } : { collie: d, settings: settingsAt }
}
let depth = Math.max(0, depthOf(history.state))
/** Set by backTo: the screen to put in place of the one Back returns to. */
let thenReplace: string | null = null
/** Set by switchTo while history goes back to the first entry: the screens to lay there. */
let relay: string[] | null = null
/** Closes the open overlay (the media viewer), which has a history entry of its own. */
let overlayClose: (() => void) | null = null

function closeOverlay() {
  const close = overlayClose
  overlayClose = null
  close?.()
}

// Back and forward, also between entries with the same address (an overlay).
addEventListener('popstate', () => {
  if (relay) {
    // switchTo went back to the first entry: lay its screens from there.
    const chain = relay
    relay = null
    lay(chain)
    if (overlayClose) closeOverlay()
    route.value = openedRoute()
    return
  }
  const st = history.state as NavState | null
  if (depthOf(st) < 0) return // a new entry from a link: hashchange numbers it
  depth = depthOf(st)
  settingsAt = st?.settings
  if (thenReplace) {
    history.replaceState(entryAt(depth, thenReplace), '', thenReplace)
    thenReplace = null
  }
  if (overlayClose && !st?.overlay) closeOverlay()
  route.value = openedRoute()
})
// A link, an address typed in or a tapped notification opened a screen.
addEventListener('hashchange', () => {
  const d = depthOf(history.state)
  if (d < 0) history.replaceState(entryAt(++depth, location.hash), '')
  else depth = d
  route.value = openedRoute()
})

/** Opens a screen on top of this one. replace: in its place instead (a tab,
 *  or what a sent form leads to), so Back doesn't return to it. */
export function go(to: string, opts: { replace?: boolean } = {}) {
  const hash = movedTo(to)
  // A screen opened over the viewer (a notification) takes the viewer's entry.
  const overOverlay = !!(history.state as NavState | null)?.overlay
  if (overlayClose) closeOverlay()
  if ((location.hash || '#/') === hash && !overOverlay) {
    route.value = parseHash()
    return
  }
  if (opts.replace || overOverlay) history.replaceState(entryAt(depth, hash), '', hash)
  else history.pushState(entryAt(++depth, hash), '', hash)
  route.value = openedRoute()
}

/** From a settings screen up to Settings: back to it when it was opened from
 *  there, else in this screen's place, so that Back still leads to where one
 *  came from. */
export function upToSettings() {
  if (settingsAt !== undefined && settingsAt < depth) history.go(settingsAt - depth)
  else go('#/settings', { replace: true })
}

/** Whether Back leads up to Settings already. */
export const backIsSettings = () => (depth > 0 ? settingsAt === depth - 1 : parentOf(route.value) === '#/settings')

/** Keeps something with the current entry, for when one comes back to it
 *  (what was typed in Settings' search): in this browser tab only. */
export function keepHere(kept: unknown) {
  history.replaceState({ ...(history.state as NavState), kept }, '')
}
export const keptHere = () => (history.state as NavState | null)?.kept

/** The in-app Back: to the previous screen, like a back swipe. With none (a
 *  screen opened from a notification or a link), to parent in its place. */
export function back(parent = parentOf(route.value)) {
  if (depth > 0) history.back()
  else go(parent || '#/', { replace: true })
}

/** Back to the previous screen, with hash in its place: a form opened from
 *  another one returns to it with what it made (a new project, selected). */
export function backTo(hash: string) {
  if (depth > 0) {
    thenReplace = hash
    history.back()
  } else go(hash, { replace: true })
}

/** Shows an overlay (the media viewer) as a history entry of its own, so a
 *  back swipe closes it rather than leaving the screen underneath. */
export function openOverlay(close: () => void) {
  if (overlayClose) return
  overlayClose = close
  history.pushState({ collie: ++depth, overlay: true } satisfies NavState, '')
}

/** Closes the overlay as Back would (its entry goes too). */
export function closeOverlayBack() {
  if ((history.state as NavState | null)?.overlay) history.back()
  else closeOverlay()
}

/** A screen with the screens above it: the list (or on a phone its tab's
 *  first screen) first, the screen itself last. */
function chainOf(hash: string): string[] {
  const chain = [hash]
  for (let p = parentOf(parseHash(hash)); p && chain.length < 4; p = parentOf(parseHash(p))) chain.unshift(p)
  return chain
}

/** Puts chain in the history from this entry on, as if the visit had begun there. */
function lay(chain: string[]) {
  history.replaceState(entryAt(0, chain[0]), '', chain[0])
  for (let i = 1; i < chain.length; i++) history.pushState(entryAt(i, chain[i], parseHash(chain[i - 1])), '', chain[i])
  depth = chain.length - 1
}

/** At start-up (data loaded): a visit that begins on a deeper screen, opened
 *  from a notification or a link, gets the screens above it underneath, so
 *  Back, a back swipe and Android's back button all lead to the list. */
export function seedHistory() {
  if (depthOf(history.state) >= 0) return // reloaded: these entries are ours already
  lay(chainOf(location.hash || '#/'))
}

/** Opens a screen as a tab of the phone's tab bar does: with only the screens
 *  above it underneath, as if the visit had begun there, so Back and a back
 *  swipe stay in that tab instead of returning to the tab left. */
export function switchTo(hash: string) {
  const chain = chainOf(hash)
  if (relay || depth > 0) {
    // Back to the first entry first: the popstate handler lays the chain.
    const pending = !!relay
    relay = chain
    if (!pending) history.go(-depth)
    return
  }
  if (overlayClose) closeOverlay()
  lay(chain)
  route.value = openedRoute()
}

// ---------------------------------------------------------------- toasts

export interface Toast {
  id: number
  text: string
  kind: 'error' | 'info'
  /** a second, quieter line */
  detail?: string
  /** a button in the toast (Undo); pressing it closes the toast */
  action?: { label: string; run: () => void }
}
export const toasts = signal<Toast[]>([])
let toastSeq = 0
export function toast(text: string, kind: Toast['kind'] = 'info', opts: { detail?: string; action?: Toast['action']; ms?: number } = {}) {
  const id = ++toastSeq
  toasts.value = [...toasts.value, { id, text, kind, detail: opts.detail, action: opts.action }]
  setTimeout(() => dismissToast(id), opts.ms ?? (kind === 'error' ? 6000 : 3000))
}
export function dismissToast(id: number) {
  toasts.value = toasts.value.filter((t) => t.id !== id)
}
export function toastError(e: unknown) {
  toast(ts(e instanceof Error ? e.message : String(e)), 'error')
}

// ---------------------------------------------------------------- timelines

export class Timeline {
  items = signal<Item[]>([])
  start = signal(0)
  /** how many of the items, the first ones, are from before start (see Loaded) */
  early = signal(0)
  /** the requests to mark issues Done waiting for an answer, oldest first */
  doneAsks: ReadonlySignal<Item[]> = computed(() => (this.asked = openDoneAsks(this.items.value, this.asked)))
  private asked: Item[] = []
  caps = signal<Caps>({})
  loaded = signal(false)
  idx = new Map<string, number>()
  /** its comment threads, oldest first (see Comments.tsx) */
  threads = signal<Thread[]>([])
  /** the reactions to its items, by item id (see Reactions.tsx) */
  reactions = signal<Record<string, Reaction[]>>({})
  /** Whether it is from when I last left it: the server hasn't sent it again
   *  yet, and what it asks may have been answered since. */
  kept = signal(false)
  /** How much text it has, once left. */
  text = 0

  private get now(): Loaded {
    return { items: this.items.value, start: this.start.value, early: this.early.value }
  }

  private reset({ items, start, early }: Loaded) {
    items = keep(this.items.value, items)
    this.idx.clear()
    items.forEach((it, i) => this.idx.set(it.id, i))
    batch(() => {
      this.items.value = items
      this.start.value = start
      this.early.value = early
      this.loaded.value = true
    })
  }

  /** The latest items, as the server sends them when the session is opened,
   *  and again when the connection was lost meanwhile. The first of the
   *  earlier ones that may have changed since, if any. */
  snap(latest: Loaded, again: boolean): string | undefined {
    const all = (again || this.kept.peek()) && rejoin(this.now, latest)
    batch(() => {
      this.reset(all || latest)
      this.kept.value = false
    })
    return all ? all.stale : undefined
  }

  /** I go on to another one. */
  leave() {
    batch(() => {
      this.reset(lastOf(this.now, PAGE))
      this.kept.value = true
    })
    this.text = textIn([this.items.peek(), this.threads.peek(), this.reactions.peek()])
  }

  /** Nothing of it stays, not even where it is on screen now. */
  clear() {
    batch(() => {
      this.reset({ items: [], start: 0, early: 0 })
      this.threads.value = []
      this.reactions.value = {}
      this.caps.value = {}
      this.loaded.value = this.kept.value = false
    })
  }

  /** How items that weren't finished are now. */
  settle(now: Item[]) {
    const arr = this.items.value.slice()
    for (const it of now) {
      const i = this.idx.get(it.id)
      if (i !== undefined && !settled(arr[i])) arr[i] = it
    }
    this.items.value = arr
  }

  /** Earlier messages, from number start on, up to number before. (I may have
   *  left the conversation since they were asked for, and it begins later.) */
  prepend(older: Item[], start: number, before: number) {
    if (before === this.start.peek()) this.reset(prepend(this.now, older, start))
  }
}

export function setItemReactions(sid: string, item: string, list: Reaction[] | null | undefined) {
  const tl = timelines.get(sid)
  if (!tl) return
  const next = { ...tl.reactions.value }
  if (list?.length) next[item] = list
  else delete next[item]
  tl.reactions.value = next
}

export function upsertThread(sid: string, th: Thread) {
  const tl = timelines.get(sid)
  if (!tl) return
  const list = tl.threads.value.slice()
  const i = list.findIndex((x) => x.id === th.id)
  if (i >= 0) list[i] = th
  else list.push(th)
  tl.threads.value = list
}

/** How many items the server sends of a conversation that is opened. */
const PAGE = 300

/** The open conversation, and those I have left, the last one last. */
const timelines = new Map<string, Timeline>()
function held(sid: string): Timeline {
  let t = timelines.get(sid)
  if (!t) {
    t = new Timeline()
    timelines.set(sid, t)
  }
  return t
}

/** Whether something may have been taken away from me without this page
 *  knowing: the server says so at once, but only while we are connected. */
const unsure = signal(true)
const nothing = new Timeline()

/** A conversation as the page has it. One I left before shows nothing while
 *  I may have lost access to it: in a personal project nobody can take it
 *  away, in a group's they can. */
export function timeline(sid: string): Timeline {
  const t = held(sid)
  if (!t.kept.value || !unsure.value) return t
  const p = projectById.peek().get(sessionById.peek().get(sid)?.projectId || '')
  return p?.ownerUser && !p.paddock ? t : nothing
}

/** I have left a conversation: it stays for when I come back, others may go. */
function left(sid: string) {
  const t = timelines.get(sid)
  timelines.delete(sid)
  pending.delete(sid)
  if (!t?.loaded.peek()) return
  t.leave()
  timelines.set(sid, t)
  const kept = [...timelines].filter(([, t]) => t.kept.peek()).map(([sid, t]) => ({ sid, text: t.text }))
  for (const x of tooMany(kept)) timelines.delete(x)
}

/** Drops the conversations I may not see any more, or that aren't there. */
function forget(gone: (sid: string) => boolean) {
  for (const [sid, t] of timelines) {
    if (!gone(sid)) continue
    timelines.delete(sid)
    pending.delete(sid)
    t.clear()
  }
}
authed.subscribe((on) => on === false && forget(() => true))

/** Reads again the items before number before, back to the one with the
 *  id: they weren't finished when the connection was lost. */
async function catchUp(sid: string, before: number, id: string) {
  const tl = held(sid)
  while (before > tl.start.value) {
    const r = await api<{ items: Item[]; start: number }>('GET', `/api/sessions/${sid}/items?before=${before}&limit=300`)
    tl.settle(r.items)
    if (r.start >= before || r.items.some((it) => it.id === id)) return
    before = r.start
  }
}

// Live updates are queued and applied once per animation frame so a fast
// token stream re-renders at most ~60 times a second.
type Op = { t: 'item'; item: Item } | { t: 'delta'; id: string; f: string; d: string }
const pending = new Map<string, Op[]>()
let flushScheduled = false

function scheduleFlush() {
  if (flushScheduled) return
  flushScheduled = true
  const run = () => {
    flushScheduled = false
    flush()
  }
  if (document.hidden) setTimeout(run, 250)
  else requestAnimationFrame(run)
}

function flush() {
  batch(() => {
    for (const [sid, ops] of pending) {
      const tl = timelines.get(sid)
      if (!tl || !tl.loaded.value || tl.kept.value) continue
      let arr: Item[] | null = null
      for (const op of ops) {
        if (!arr) arr = tl.items.value.slice()
        if (op.t === 'item') {
          const i = tl.idx.get(op.item.id)
          if (i === undefined) {
            tl.idx.set(op.item.id, arr.length)
            arr.push(op.item)
          } else arr[i] = op.item
        } else {
          const i = tl.idx.get(op.id)
          if (i === undefined) continue
          const it = arr[i]
          if (op.f === 'output') {
            if (it.tool) arr[i] = { ...it, tool: { ...it.tool, output: (it.tool.output || '') + op.d } }
          } else arr[i] = { ...it, text: (it.text || '') + op.d }
        }
      }
      if (arr) tl.items.value = arr
    }
    pending.clear()
  })
}

function queue(sid: string, op: Op) {
  let ops = pending.get(sid)
  if (!ops) pending.set(sid, (ops = []))
  ops.push(op)
  scheduleFlush()
}

// ---------------------------------------------------------------- websocket

let ws: WebSocket | null = null
let ready = false
let retry = 0
let retryTimer: number | undefined
/** The session whose page is open. */
let subscribed: string | null = null
/** Whether this connection has been asked for it (ask). */
let asked = false
/** Whether its items have come since it was opened. */
let snapped = false
// Whether the socket still works (see sockCheck.ts). Date.now(), not
// performance.now(), which may stand still while a phone sleeps.
const check = sockCheck()
let checkTimer: number | undefined

/** A second socket, beside one that hasn't answered yet (sockCheck.ts): the
 *  first of the two to bring something is ws from then on, the other goes. */
let spare: { sock: WebSocket; at: number } | null = null

/** Where the state is, with the issues in brief (issueDetails.ts). */
export const STATE = '/api/state?issues=brief'

const newSocket = () => new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/api/ws?issues=brief`)

export function connect() {
  if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return
  clearTimeout(retryTimer)
  conn.value = 'connecting'
  use(newSocket(), Date.now())
}

/** Goes on with a socket, made at a time: its init is still to come. */
function use(sock: WebSocket, at: number) {
  ws = sock
  ready = false
  unsure.value = true
  check.made(at)
  watchSocket()
  sock.onopen = () => {
    retry = 0
  }
  sock.onmessage = (ev) => {
    // One given up for a new one (reconnect) may still bring something.
    if (ws !== sock) return
    if (check.heard(Date.now())) {
      clearTimeout(checkTimer)
      dropSpare()
    }
    onMessage(JSON.parse(ev.data))
  }
  sock.onclose = (ev) => {
    if (ws !== sock) return
    clearTimeout(checkTimer)
    if (ev.code === 4401) {
      // signed out elsewhere / session revoked
      ws = null
      dropSpare()
      authed.value = false
      return
    }
    ws = null
    ready = false
    unsure.value = true
    if (useSpare()) return
    conn.value = 'offline'
    retry++
    const delay = Math.min(5000, 300 * 2 ** Math.min(retry, 4))
    retryTimer = window.setTimeout(async () => {
      if (retry > 2) {
        // Maybe the cookie expired: check before hammering the socket.
        const r = await fetch(STATE, { credentials: 'same-origin', redirect: 'manual', headers: { [XHR]: 'XMLHttpRequest' } }).catch(() => null)
        // Or the sign-in of a proxy in front of Collie (Cloudflare Access)
        // did: it answers with a redirect to its login page, or a 401 of
        // its own. Reloading lets it ask.
        if (r && (r.type === 'opaqueredirect' || frontDoorExpired(r.status, r.headers.get('Content-Type'))) && signInAtFrontDoor()) return
        if (r && r.status === 401) {
          authed.value = false
          return
        }
      }
      connect()
    }, delay)
  }
}

export function disconnect() {
  const s = ws
  ws = null
  unsure.value = true
  clearTimeout(checkTimer)
  dropSpare()
  s?.close()
}

/** Makes the second socket. It says nothing (which page shows what, say)
 *  and brings nothing to the page unless it wins. */
function addSpare() {
  const sock = newSocket()
  spare = { sock, at: Date.now() }
  check.spared()
  sock.onmessage = (ev) => {
    if (spare?.sock !== sock) return
    const old = ws
    spare = null
    use(sock, Date.now())
    check.swapped()
    retry = 0
    old?.close()
    sock.onmessage?.(ev) // now the one use() gave it
  }
  sock.onclose = () => {
    if (spare?.sock !== sock) return
    spare = null
    check.spareFailed(Date.now())
    watchSocket()
  }
}

function dropSpare() {
  const s = spare
  spare = null
  s?.sock.close()
}

/** Goes on with the second socket, which has brought nothing yet either,
 *  as the first is gone. */
function useSpare(): boolean {
  if (!spare) return false
  const s = spare
  spare = null
  conn.value = 'connecting'
  use(s.sock, s.at)
  return true
}

/** Makes a second socket when this one doesn't answer soon, and gives it up
 *  when it brought nothing in time (sockCheck.ts), for a new one whose init
 *  brings everything again. */
function watchSocket() {
  clearTimeout(checkTimer)
  const sock = ws
  const at = check.due()
  if (!sock || at === null) return
  checkTimer = window.setTimeout(
    () => {
      if (ws !== sock) return
      const ms = Date.now()
      if (check.dead(ms)) return reconnect()
      if (check.spare(ms)) addSpare()
      watchSocket()
    },
    Math.max(0, at - Date.now()),
  )
}

function reconnect() {
  const old = ws
  ws = null
  ready = false
  unsure.value = true
  clearTimeout(checkTimer)
  old?.close()
  if (!useSpare()) connect()
}

/** Back in front of the user, or online: a phone may have dropped the
 *  socket without a word, or left it connecting for ever. Ask the server
 *  whether it still hears us; connect again if not. */
function backAgain() {
  if (!authed.value) return
  if (!ws) return connect()
  const ms = Date.now()
  // What a timer would have said, had it run while the page was stopped.
  if (check.dead(ms)) return reconnect()
  if (check.front(ms) === 'ping') {
    unsure.value = true // until the pong
    send({ t: 'ping' })
    watchSocket()
  }
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && authed.value) {
    backAgain()
    if (pending.size) scheduleFlush()
  }
})
addEventListener('online', backAgain)
addEventListener('offline', () => (unsure.value = true))

function send(msg: object) {
  if (ws && ready) ws.send(JSON.stringify(msg))
}

export function subscribe(sid: string | null) {
  if (subscribed === sid) return
  if (subscribed) {
    send({ t: 'unsub', sid: subscribed })
    left(subscribed)
  }
  subscribed = sid
  asked = snapped = false
  ask()
}

/** Asks the server for the open session once it is in my list, and again when
 *  it comes back there: the page has dropped the conversation then (forget),
 *  and the server doesn't follow it for me any more. (Not up to its page, which
 *  doesn't notice one that is back before it is drawn.) */
function ask() {
  if (!subscribed || !sessionById.value.has(subscribed)) asked = false
  else if (ready && !asked) {
    asked = true
    send({ t: 'sub', sid: subscribed })
  }
}
sessionById.subscribe(ask)

export function markSeen(sid: string) {
  send({ t: 'seen', sid })
}

/** I caught up with the session's comments. */
export function markCommentsSeen(sid: string) {
  send({ t: 'comments_seen', sid })
}

let loadedBuild: string | null = null

/** Has a signal say what the server sent, so that only what changed counts as
 *  changed (keep.ts). */
function put<T>(s: { value: T; peek(): T }, now: T) {
  s.value = keep(s.peek(), now)
}

export function applyState(d: any) {
  // The server was upgraded since this page loaded: pick up the new UI.
  if (d.build) {
    if (loadedBuild && loadedBuild !== d.build) {
      location.reload()
      return
    }
    loadedBuild = d.build
  }
  batch(() => {
    // Somebody else has signed in: nothing of what I had open is theirs to see.
    const same = !me.peek() || me.peek()?.id === d.me?.id
    draftsOf(d.me?.id || '')
    if (!same) answerRules.value = null
    dropPending(d.me?.id)
    dropSignIns(d.me?.id)
    const all: Project[] = d.projects || []
    put(homeProject, all.find((p) => p.home && !p.paddock) || null)
    put(paddockHomes, all.filter((p) => p.home && p.paddock))
    put(paddocks, d.paddocks || [])
    put(projects, all.filter((p) => !p.home))
    put(sessions, d.sessions || [])
    forget((sid) => !same || !sessionById.value.has(sid))
    put(schedules, d.schedules || [])
    put(issues, withDetails(issueById.peek(), d.issues || []))
    put(epics, d.epics || [])
    put(agentCaps, d.agentCaps || {})
    put(usage, d.usage || {})
    put(modes, d.modes || {})
    put(efforts, d.efforts || {})
    put(sessionPrefs, d.prefs || { agents: {} })
    themeFromServer(d.prefs?.theme)
    put(agentsAvail, d.agents || {})
    put(terms, d.terms || [])
    put(sandbox, d.sandbox || { available: false })
    put(me, d.me || null)
    put(users, d.users || [])
    put(groups, d.groups || [])
    legacyLogin.value = !!d.legacy
    desktop.value = !!d.desktop
    passkeyCount.value = d.passkeys || 0
    put(claudeMissing, d.claudeMissing || [])
    put(claudeLost, d.claudeLost || [])
    put(codexStatus, d.codex || null)
    put(antigravityStatus, d.antigravity || null)
    put(openCodeStatus, d.opencode || null)
    put(paddockSignIns, d.paddockSignIns || {})
    root.value = d.root || ''
    rootBase.value = d.rootBase || ''
    version.value = d.version || ''
    put(updateStatus, d.update || null)
    put(opsStatus, d.ops || { diskFull: false })
    put(security, d.security || { notices: [] })
    canCreateGroups.value = d.canCreateGroups !== false
    roomDefault.value = d.roomDefault !== false
    metricsPublic.value = !!d.metricsPublic
    serverName.value = d.serverName || ''
    stateLoaded.value = true
  })
  moduleState(d)
}

function upsertSession(s: Session) {
  const prev = sessionById.value.get(s.id)
  const list = sessions.value.slice()
  const i = list.findIndex((x) => x.id === s.id)
  if (i >= 0) list[i] = s
  else list.unshift(s)
  sessions.value = list
  maybeNotify(prev, s)
}

function onMessage(m: any) {
  if (m.t === 'init') {
    ready = true
    asked = false
    batch(() => {
      conn.value = 'online'
      applyState(m)
      unsure.value = false
    })
    ask()
    reportVisibility()
    return
  }
  if (!ready) return
  switch (m.t) {
    case 'state':
      // users / groups changed: a fresh view
      applyState(m)
      break
    case 'session':
      upsertSession(m.session)
      break
    case 'session_del':
      batch(() => {
        sessions.value = sessions.value.filter((s) => s.id !== m.id)
        forget((sid) => sid === m.id)
      })
      break
    case 'schedule': {
      const list = schedules.value.slice()
      const i = list.findIndex((x) => x.id === m.schedule.id)
      if (i >= 0) list[i] = m.schedule
      else list.push(m.schedule)
      schedules.value = list
      break
    }
    case 'schedule_del':
      schedules.value = schedules.value.filter((s) => s.id !== m.id)
      break
    case 'issue':
      issues.value = upsert(issues.value, m.issue)
      break
    case 'issue_del':
      issues.value = issues.value.filter((x) => x.id !== m.id)
      break
    case 'epic':
      epics.value = upsert(epics.value, m.epic)
      break
    case 'epic_del':
      epics.value = epics.value.filter((x) => x.id !== m.id)
      break
    case 'project': {
      if (m.project.home && m.project.paddock) {
        paddockHomes.value = upsert(paddockHomes.value, m.project)
        break
      }
      if (m.project.home) {
        homeProject.value = m.project
        break
      }
      const list = projects.value.slice()
      const i = list.findIndex((x) => x.id === m.project.id)
      if (i >= 0) list[i] = m.project
      else list.unshift(m.project)
      projects.value = list
      break
    }
    case 'paddock':
      paddocks.value = upsert(paddocks.value, m.paddock)
      if (sandbox.value.available && !paddockSignIns.value[m.paddock.id]) loadPaddockSignIns(m.paddock.id)
      break
    case 'paddock_del':
      paddocks.value = paddocks.value.filter((x) => x.id !== m.id)
      break
    case 'project_del': {
      const its = new Set(sessions.value.filter((s) => s.projectId === m.id).map((s) => s.id))
      if (its.size) {
        batch(() => {
          sessions.value = sessions.value.filter((s) => !its.has(s.id))
          forget((sid) => its.has(sid))
        })
      }
      if (homeProject.value?.id === m.id) homeProject.value = null
      paddockHomes.value = paddockHomes.value.filter((p) => p.id !== m.id)
      projects.value = projects.value.filter((p) => p.id !== m.id)
      issues.value = issues.value.filter((x) => x.projectId !== m.id)
      dropDrafts(`projects/${m.id}`)
      break
    }
    case 'agentcaps':
      agentCaps.value = { ...agentCaps.value, [m.agent]: m.caps }
      break
    case 'models':
      openCodeNews.value = { project: m.project || '', n: openCodeNews.value.n + 1 }
      break
    case 'usage':
      usage.value = { ...usage.value, [m.key || m.agent]: m.usage }
      break
    case 'usages':
      usage.value = m.usage || {}
      break
    case 'claudeMissing':
      claudeMissing.value = m.projects || []
      claudeLost.value = m.lost || []
      break
    case 'codex':
      codexStatus.value = m.codex || null
      break
    case 'agentAccounts':
      antigravityStatus.value = m.antigravity || null
      openCodeStatus.value = m.opencode || null
      break
    case 'paddockSignIns':
      paddockSignIns.value = { ...paddockSignIns.value, ...(m.signIns || {}) }
      break
    case 'roomDefault':
      roomDefault.value = m.on !== false
      break
    case 'metricsPublic':
      metricsPublic.value = !!m.on
      break
    case 'serverName':
      serverName.value = m.name || ''
      break
    case 'users':
      users.value = m.users || []
      break
    case 'sessionPrefs':
      sessionPrefs.value = m.prefs || { agents: {} }
      themeFromServer(m.prefs?.theme)
      break
    case 'homeAnswers':
      answerRules.value = m.rules || []
      break
    case 'terms':
      terms.value = m.terms || []
      break
    case 'sandbox':
      sandbox.value = m.sandbox || { available: false }
      break
    case 'update':
      updateStatus.value = m.update || null
      break
    case 'ops':
      opsStatus.value = m.ops || { diskFull: false }
      break
    case 'security':
      security.value = m.security || { notices: [] }
      break
    case 'snap': {
      if (m.sid !== subscribed) break // (left meanwhile)
      pending.delete(m.sid)
      const tl = held(m.sid)
      const stale = tl.snap({ items: m.items || [], start: m.start || 0, early: m.early || 0 }, snapped)
      snapped = true
      put(tl.caps, m.caps || {})
      // (Failed, they stay as they were until the session is opened again.)
      if (stale) catchUp(m.sid, m.start, stale).catch(() => {})
      break
    }
    case 'caps':
      put(held(m.sid).caps, m.caps || {})
      break
    case 'item':
      queue(m.sid, { t: 'item', item: m.item })
      break
    case 'delta':
      queue(m.sid, { t: 'delta', id: m.id, f: m.f, d: m.d })
      break
    case 'suberr':
      if (timelines.get(m.sid)?.kept.peek()) forget((sid) => sid === m.sid) // (it won't be brought up to date)
      toast(ts(m.error), 'error')
      break
    case 'threads':
      put(held(m.sid).threads, m.threads || [])
      break
    case 'thread':
      upsertThread(m.sid, m.thread)
      break
    case 'thread_del': {
      const tl = held(m.sid)
      tl.threads.value = tl.threads.value.filter((x) => x.id !== m.id)
      break
    }
    case 'reactions':
      put(held(m.sid).reactions, m.items || {})
      break
    case 'reaction':
      setItemReactions(m.sid, m.item, m.reactions)
      break
    case 'comment_note':
      maybeNotifyComment(m.sid, m.by, m.kind)
      break
    case 'pong': // the socket works (backAgain), and this came after all that was on its way
      unsure.value = false
      break
    default:
      moduleMessage(m)
  }
}

// ---------------------------------------------------------------- notifications

// Turned on and off in notify.ts. In the desktop app they are on until
// turned off: macOS asks whether Collie may notify at the first one.
const notifySaved = localStorage.getItem('collie.notify')
export const notifyEnabled = signal(notifySaved === '1' || (notifySaved === null && inApp))
/** This browser's Web Push registration on the server ('' = none). */
export const pushID = signal('')

/** Whether this page shows notifications itself (maybeNotify). */
function showsNotifications(): boolean {
  return notifyEnabled.value && (inApp || ('Notification' in window && Notification.permission === 'granted'))
}

/** Whether I'm looking at this page. In the desktop app, a window behind other
 *  apps' isn't looked at, and nothing else tells me what happens there. */
function inView(): boolean {
  return !document.hidden && (!inApp || document.hasFocus())
}

// ---------------------------------------------------------------- presence

// performance.now() of the person's last input on this page, and its value
// in the last report. A page that just loaded (Collie reloads itself after
// an update) has none yet.
let lastInput = -Infinity
let reportedInput = -Infinity

/** Tells the server whether this page is in front of the user and in use
 *  (focused, with their input lately), which session it shows, and
 *  whether it shows notifications itself. While they use Collie on some
 *  device, Web Push to their other devices holds back; and browsers where
 *  a page is in front don't get it either. Repeated while visible, since a
 *  phone may freeze the page without a word. */
function reportVisibility() {
  const r = route.value
  reportedInput = lastInput
  send({
    t: 'vis',
    v: !document.hidden,
    f: document.hasFocus(),
    idle: Math.round(Math.min(performance.now() - lastInput, 86_400_000)),
    sid: r.name === 'session' && r.id ? r.id : '',
    n: showsNotifications(),
    push: pushID.value,
  })
}
setInterval(() => !document.hidden && reportVisibility(), 20_000)

function touched() {
  lastInput = performance.now()
  // Back after a pause: say so now, not at the next report.
  if (lastInput - reportedInput > 30_000) reportVisibility()
}
// Not 'scroll': the chat scrolls itself as a reply comes in (the person's
// scrolling starts with one of these). Nor a pointer that doesn't move.
for (const ev of ['pointerdown', 'keydown', 'touchstart', 'wheel']) addEventListener(ev, touched, { capture: true, passive: true })
addEventListener(
  'pointermove',
  (e) => {
    if (e.movementX || e.movementY) touched()
  },
  { capture: true, passive: true },
)
// Bringing Collie to the front is the person's doing too.
const toFront = () => {
  if (!document.hidden && document.hasFocus()) lastInput = performance.now()
  reportVisibility()
}
document.addEventListener('visibilitychange', toFront)
addEventListener('focus', toFront)
addEventListener('blur', () => reportVisibility())
pushID.subscribe(() => reportVisibility())
notifyEnabled.subscribe(() => reportVisibility())
route.subscribe(() => reportVisibility())

function maybeNotify(prev: Session | undefined, s: Session) {
  if (!prev || !mine(s)) return
  // A question my Home agent may answer: I hear of it once its time is up
  // (the server then clears homeMayAnswer), if it still waits for me.
  const heldEnded = prev.status === 'waiting' && s.status === 'waiting' && !!prev.homeMayAnswer && !s.homeMayAnswer
  if ((prev.status === s.status && !heldEnded) || (s.status === 'waiting' && s.homeMayAnswer)) return
  // Bedtime: no notifications at all (the list and the title still say).
  if (bedtimeAt(sessionPrefs.value)) return
  const viewing = route.value.name === 'session' && route.value.id === s.id && inView()
  if (viewing) return
  // In the background, Web Push brings them (with the same tag, so even a
  // race shows them once).
  if (document.hidden && pushID.value) return
  let body = ''
  // (In the words of Web Push: public/sw.js.)
  if (s.status === 'waiting') body = s.waits === 'question' ? t('Has a question for you') : t('Needs your approval')
  else if (s.status === 'idle' && (prev.status === 'running' || prev.status === 'waiting'))
    body = s.failed === 'limit' ? (s.autoContinue ? t('Hit your plan’s usage limit · continues automatically around {time}', { time: clockTime(s.resetsAt || s.autoContinue.at) }) : t('Hit your plan’s usage limit')) : s.failed ? t('Ended with an error') : s.preview || t('Finished')
  else if (s.status === 'error') body = t('Stopped with an error')
  // Home tells me about it, or the code that started a quiet session does
  // (as Web Push leaves it out).
  if (!body || s.homeTells || (s.quiet && s.status !== 'waiting')) return
  if (showsNotifications() && inApp) appNotify(s.title, body, s.id, `#/s/${s.id}`).catch(() => {})
  else if (showsNotifications()) {
    const opts: NotificationOptions = { body, tag: s.id, icon: '/icon-192.png', data: { url: `/#/s/${s.id}` } }
    const fallback = () => {
      try {
        const n = new Notification(s.title, opts)
        n.onclick = () => {
          window.focus()
          go(`#/s/${s.id}`)
          n.close()
        }
      } catch {
        /* ignore */
      }
    }
    // Android/installed PWAs only allow notifications via the service worker.
    if (navigator.serviceWorker?.controller) {
      navigator.serviceWorker.ready.then((r) => r.showNotification(s.title, opts)).catch(fallback)
    } else fallback()
  }
}

/** A comment for me (in my session, a thread I wrote in, or naming me):
 *  this page shows it, as Web Push holds back while I use Collie. */
function maybeNotifyComment(sid: string, by: string, kind: string) {
  const s = sessionById.value.get(sid)
  if (!s || sessionPrefs.value.noCommentPush || bedtimeAt(sessionPrefs.value)) return
  const r = route.value
  if (r.name === 'session' && r.id === sid && inView()) return
  if (document.hidden && pushID.value) return
  if (!showsNotifications()) return
  const who = userName(by)
  const body = kind === 'mention' ? t('{name} mentioned you in a comment', { name: who }) : kind === 'reply' ? t('{name} replied in a thread', { name: who }) : t('{name} commented', { name: who })
  if (inApp) {
    appNotify(s.title, body, 'collie-comment-' + sid, `#/s/${sid}/comments`).catch(() => {})
    return
  }
  const url = `/#/s/${sid}/comments`
  const opts: NotificationOptions = { body, tag: 'collie-comment-' + sid, icon: '/icon-192.png', data: { url } }
  const fallback = () => {
    try {
      const n = new Notification(s.title, opts)
      n.onclick = () => {
        window.focus()
        go(`#/s/${sid}/comments`)
        n.close()
      }
    } catch {
      /* ignore */
    }
  }
  if (navigator.serviceWorker?.controller) {
    navigator.serviceWorker.ready.then((reg) => reg.showNotification(s.title, opts)).catch(fallback)
  } else fallback()
}

// The tab's title: the server's name, with the number of sessions needing
// attention. The desktop app's window has the same title.
effect(() => {
  const n = attention.value.length
  document.title = n ? `(${n}) ${appName.value}` : appName.value
})

/** list with x in place of the item with its id, or added. */
function upsert<T extends { id: string }>(list: T[], x: T): T[] {
  const out = list.slice()
  const i = out.findIndex((o) => o.id === x.id)
  if (i >= 0) out[i] = x
  else out.push(x)
  return out
}

/** Puts what the server answered in place at once (its push follows). */
export function putIssue(x: Issue) {
  const had = issueById.value.get(x.id)
  if (had && had.updatedAt > x.updatedAt) return
  issues.value = upsert(issues.value, x)
}

/** Gets an issue's description and events, which the state leaves out
 *  (issueDetails.ts). */
export async function getDetails(id: string) {
  const x = await api<Issue>('GET', `/api/issues/${id}`)
  if (newer(issueById.value.get(id), x)) issues.value = upsert(issues.value, x)
}
export function putEpic(e: Epic) {
  epics.value = upsert(epics.value, e)
}
