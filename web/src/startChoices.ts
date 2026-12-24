import type { Agent, ProjectPrefs, Session } from './types'

// What the New session form starts from in each project: the agent, its
// permission mode and the worktree I chose there last. What I choose in one
// project never carries over to another, neither from an earlier session nor
// while the form is open.
//
// The agent is read off my sessions, which every device has: a session keeps
// the agent it was started with. Its mode doesn't stay (it changes while the
// session runs) and doesn't tell a default from a choice, so the server keeps
// the modes and the worktree, where they aren't the default (SessionPrefs).

/** What of a session tells who chose its agent, where and when. */
export type Start = Pick<Session, 'projectId' | 'agent' | 'createdAt' | 'owner' | 'schedule' | 'startedByHome' | 'from' | 'quiet'>

/** What I usually use is looked up in this many projects, those I started a
 *  session in last: a change of habit shows without outvoting every project
 *  I ever had. */
const RECENT = 5
/** Started once, an agent was tried rather than used. */
const USED = 2

/** I started it and chose its agent: not a schedule, my Home or a program,
 *  nor one that continues a member's session, which has their agent. */
const chosen = (s: Start, me?: string) => (!s.owner || s.owner === me) && !s.schedule && !s.startedByHome && !s.from && !s.quiet

/**
 * The agents to start with in the project, the best first: the one I chose
 * there last, then those I usually use (the one last chosen in most of my
 * recent projects first), then the rest in the order they're offered.
 */
export function agentOrder(sessions: Start[], me: string | undefined, projectId: string, agents: readonly Agent[]): Agent[] {
  const last = new Map<string, Start>()
  const uses = new Map<Agent, number>()
  for (const s of sessions) {
    if (!chosen(s, me)) continue
    uses.set(s.agent, (uses.get(s.agent) || 0) + 1)
    const l = last.get(s.projectId)
    if (!l || s.createdAt > l.createdAt) last.set(s.projectId, s)
  }
  const recent = [...last.values()].sort((a, b) => b.createdAt - a.createdAt).slice(0, RECENT)
  const count = (a: Agent) => recent.filter((s) => s.agent === a).length
  const usual = agents
    .filter((a) => count(a) && uses.get(a)! >= USED)
    .sort((a, b) => count(b) - count(a) || uses.get(b)! - uses.get(a)!) // (else as offered)
  const own = last.get(projectId)?.agent
  return [...new Set([...(own ? [own] : []), ...usual, ...agents])]
}

/** What the choices are made from. */
export interface Known {
  sessions: Start[]
  me?: string
  prefs?: Record<string, ProjectPrefs>
}

/** What the form shows. mode '': the agent's default. */
export interface Choices {
  agent: Agent
  mode: string
  worktree: boolean
}

/**
 * The choices of one open form. What I pick in it stays with the project I
 * picked it in: choosing another project shows that one's, and coming back
 * shows my pick again.
 */
export function startChoices(agents: readonly Agent[]) {
  const picked = new Map<string, { agent?: Agent; modes: Partial<Record<Agent, string>>; worktree?: boolean }>()
  const pick = (projectId: string) => {
    let p = picked.get(projectId)
    if (!p) picked.set(projectId, (p = { modes: {} }))
    return p
  }
  // What the project on screen starts from. An untouched form follows what I
  // do on my other devices (on a computer it's the first screen, open all
  // day); from my first word in it on, it stays as I see it.
  let shown: { projectId: string; order: Agent[]; prefs: ProjectPrefs } | null = null
  return {
    /** The project's choices. ready: the page has loaded, and the project with
     *  it; writing: the form has something of mine in it; can: whether an
     *  agent can run there. */
    show(projectId: string, ready: boolean, writing: boolean, known: () => Known, can: (a: Agent) => boolean): Choices {
      const p = picked.get(projectId)
      let from = (writing || p) && shown?.projectId === projectId ? shown : null
      if (!from) {
        const k = known()
        from = { projectId, order: agentOrder(k.sessions, k.me, projectId, agents), prefs: k.prefs?.[projectId] || {} }
        shown = ready ? from : null
      }
      // One that can't run there is no use to start with; when none can, the
      // form says why for the first.
      const agent = p?.agent ?? from.order.find(can) ?? from.order[0]
      return {
        agent,
        mode: p?.modes[agent] ?? from.prefs.modes?.[agent] ?? '',
        worktree: p?.worktree ?? !from.prefs.noWorktree,
      }
    },
    pickAgent(projectId: string, agent: Agent) {
      pick(projectId).agent = agent
    },
    pickMode(projectId: string, agent: Agent, mode: string) {
      pick(projectId).modes[agent] = mode
    },
    pickWorktree(projectId: string, on: boolean) {
      pick(projectId).worktree = on
    },
  }
}

/** What a session was started with, as the server is to keep it for the
 *  project: null when that is what it already has. mode '': the default;
 *  worktree unset: the project takes none (no git). */
export function toRemember(prefs: ProjectPrefs | undefined, was: { agent: Agent; mode: string; worktree?: boolean }) {
  const mode = was.mode !== (prefs?.modes?.[was.agent] || '')
  const worktree = was.worktree !== undefined && was.worktree === !!prefs?.noWorktree
  if (!mode && !worktree) return null
  return { ...(mode && { modes: { [was.agent]: was.mode } }), ...(worktree && { noWorktree: !was.worktree }) }
}
