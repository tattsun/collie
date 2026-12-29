// How the session list is laid out once I use Home: what needs me, my Home
// conversations with the sessions each started under it, the sessions I
// opened myself, and other people's, a row for each person. Someone who
// doesn't use Home has the list plain: what needs them, then the rest.
// No imports but types: scripts/session-groups-check.mjs loads it on its own.
import type { ListState } from './attention'
import type { Session } from './types'

/** The sessions under one row. */
export interface Branch {
  /** something goes on in them, or I haven't read them; the latest active first */
  live: Session[]
  /** finished and read, in one line until opened; the latest active first */
  done: Session[]
  /** the most pressing state among them, and how many are in it ('done', 0: none to speak of) */
  state: ListState
  n: number
  /** unread comments on them */
  comments: number
  /** when something last happened in one of them (for a conversation, itself
   *  included): what its row says, and conversations are sorted by (ms) */
  at: number
}

/** A Home conversation. Those a schedule starts are one row, the latest
 *  one's: the earlier are under it, with the sessions they started. */
export interface Conversation extends Branch {
  s: Session
  /** its own state, not that of what is under it */
  own: ListState
}

export interface Person extends Branch {
  id: string
}

export interface Groups {
  needs: Session[]
  home: Conversation[]
  /** Home conversations nothing has happened in for days */
  quiet: Conversation[]
  /** started by my Home, with no conversation in the list to be under */
  loose: Branch
  /** the sessions I opened myself; all the others in a plain list */
  own: Session[]
  people: Person[]
}

export interface GroupInput {
  sessions: Session[]
  /** what the filters above the list let through */
  match: (s: Session) => boolean
  showArchived: boolean
  mine: (s: Session) => boolean
  homeChat: (s: Session) => boolean
  state: (s: Session) => ListState
  busy: (s: Session) => boolean
  /** a person's name, to sort them by */
  name: (user: string) => string
  /** the session on screen: it is never put away with the quiet ones */
  active?: string
  /** the list as it is for someone who doesn't use Home */
  plain?: boolean
  now: number
}

/** After this long without anything happening, a Home conversation is put away with the quiet ones. */
export const QUIET_AFTER = 3 * 24 * 3600_000

/** Whether I use Home: I have a conversation there, or sessions it started. */
export const usesHome = (x: Pick<GroupInput, 'sessions' | 'mine' | 'homeChat'>) => x.sessions.some((s) => x.mine(s) && (!!s.startedByHome || x.homeChat(s)))

/** The states a row speaks of, the most pressing first. */
const PRESSING: ListState[] = ['needs', 'failed', 'working', 'new']

/** What a conversation's row says at its end: the most pressing state in
 *  it, with how many are in it; the conversation's own (n 0) when that
 *  presses more, or there is none to speak of. */
export function rowState(c: Conversation): { state: ListState; n: number } {
  const own = PRESSING.indexOf(c.own)
  return c.state === 'done' || (own >= 0 && own < PRESSING.indexOf(c.state)) ? { state: c.own, n: 0 } : { state: c.state, n: c.n }
}

function summary(list: Session[], state: GroupInput['state']): Pick<Branch, 'state' | 'n' | 'comments' | 'at'> {
  const n = new Map<ListState, number>()
  let comments = 0
  let at = 0
  for (const s of list) {
    const st = state(s)
    n.set(st, (n.get(st) || 0) + 1)
    comments += s.commentsUnread || 0
    at = Math.max(at, s.updatedAt)
  }
  const top = PRESSING.find((st) => n.has(st))
  return { state: top || 'done', n: top ? n.get(top)! : 0, comments, at }
}

/** A conversation, with what is under it. */
const headed = (s: Session, b: Branch, state: GroupInput['state']): Conversation => ({ ...b, s, own: state(s), at: Math.max(s.updatedAt, b.at) })

/** The latest active first. A session's updatedAt moves when it is sent a
 *  message, waits, or its turn ends, not while its agent writes: rows don't
 *  trade places all the time. (Those a restart of Collie cut off have the
 *  same one.) */
const latestFirst = (a: Session, b: Session) => b.updatedAt - a.updatedAt || b.createdAt - a.createdAt

function branch(list: Session[], state: GroupInput['state']): Branch {
  const finished = (s: Session) => state(s) === 'done' && !s.commentsUnread
  return {
    live: list.filter((s) => !finished(s)).sort(latestFirst),
    done: list.filter(finished).sort(latestFirst),
    ...summary(list, state),
  }
}

const push = (m: Map<string, Session[]>, k: string, s: Session) => {
  const l = m.get(k)
  if (l) l.push(s)
  else m.set(k, [s])
}

export function groupSessions(x: GroupInput): Groups {
  const { state, mine, homeChat } = x
  const there = x.showArchived ? x.sessions : x.sessions.filter((s) => !s.archived)
  const listed = there.filter(x.match)
  const needsMe = (s: Session) => mine(s) && (state(s) === 'needs' || state(s) === 'failed')
  const rank = (s: Session) => (needsMe(s) ? (state(s) === 'needs' ? 0 : 1) : x.busy(s) ? 2 : 3)
  const sorted = (l: Session[]) => l.sort((a, b) => rank(a) - rank(b) || b.updatedAt - a.updatedAt)
  const needs = sorted(listed.filter(needsMe))
  if (x.plain) return { needs, home: [], quiet: [], loose: branch([], state), own: sorted(listed.filter((s) => !needsMe(s))), people: [] }

  // The conversation whose row each of my conversations is under: its own,
  // or that of the latest its schedule started.
  const convs = there.filter((s) => mine(s) && homeChat(s))
  const latest = new Map<string, Session>()
  for (const c of convs) {
    if (!c.schedule) continue
    const l = latest.get(c.schedule)
    if (!l || c.createdAt > l.createdAt) latest.set(c.schedule, c)
  }
  const row = new Map(convs.map((c) => [c.id, (c.schedule && latest.get(c.schedule)?.id) || c.id]))

  const under = new Map<string, Session[]>()
  const loose: Session[] = []
  const own: Session[] = []
  const theirs = new Map<string, Session[]>()
  for (const s of listed) {
    if (!mine(s)) push(theirs, s.owner || '', s)
    else if (homeChat(s)) row.get(s.id) !== s.id && push(under, row.get(s.id)!, s)
    else if (s.startedByHome) {
      const r = row.get(s.startedByHome)
      if (r) push(under, r, s)
      else loose.push(s)
    } else if (!needsMe(s)) own.push(s)
  }

  const home: Conversation[] = []
  const quiet: Conversation[] = []
  for (const s of convs) {
    const list = under.get(s.id) || []
    // (A filter that leaves the conversation out still has it as the head
    // of the sessions it lets through.)
    if (row.get(s.id) !== s.id || (!x.match(s) && !list.length)) continue
    const c = headed(s, branch(list, state), state)
    const still = c.own === 'done' && !s.commentsUnread && !c.live.length && !s.archived
    const open = s.id === x.active || list.some((k) => k.id === x.active)
    ;(still && !open && x.now - c.at > QUIET_AFTER ? quiet : home).push(c)
  }
  // By when something last happened in them, or in a session under them.
  const byLast = (a: Conversation, b: Conversation) => b.at - a.at || b.s.createdAt - a.s.createdAt
  return {
    needs,
    home: home.sort(byLast),
    quiet: quiet.sort(byLast),
    loose: branch(loose, state),
    own: sorted(own),
    people: [...theirs]
      .map(([id, l]) => ({ id, ...branch(l, state) }))
      .sort((a, b) => x.name(a.id).localeCompare(x.name(b.id)) || (a.id < b.id ? -1 : 1)),
  }
}

/** The rows by their ids, to tell whether they moved. */
export function orderOf(g: Groups): string {
  const ids = (l: Session[]) => l.map((s) => s.id)
  const under = (b: Branch) => [ids(b.live), ids(b.done)]
  const convs = (l: Conversation[]) => l.map((c) => [c.s.id, under(c)])
  return JSON.stringify([ids(g.needs), convs(g.home), convs(g.quiet), under(g.loose), ids(g.own), g.people.map((p) => [p.id, under(p)])])
}

/** The same rows in the same places, with what is in them as it is now:
 *  for while a finger or the pointer is at them. A session that is gone
 *  (get has none) leaves; a new one waits for groupSessions. */
export function inPlace(g: Groups, get: (id: string) => Session | undefined, state: GroupInput['state']): Groups {
  const now = (l: Session[]) => l.flatMap((s) => get(s.id) || [])
  const fresh = <B extends Branch>(b: B): B => {
    const live = now(b.live)
    const done = now(b.done)
    return { ...b, live, done, ...summary([...live, ...done], state) }
  }
  const convs = (l: Conversation[]) =>
    l.flatMap((c) => {
      const s = get(c.s.id)
      return s ? [headed(s, fresh(c), state)] : []
    })
  return { needs: now(g.needs), home: convs(g.home), quiet: convs(g.quiet), loose: fresh(g.loose), own: now(g.own), people: g.people.map(fresh) }
}
