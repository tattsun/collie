// Whose plan usage the pages show, and by what names (components/Usage.tsx).
// No imports but types: scripts/usage-check.mjs loads it on its own.
import type { Agent, AgentUsage, UsageWindow } from './types'

const agents: Agent[] = ['claude', 'codex']

export interface Plan {
  key: string
  agent: Agent
  u: AgentUsage
  /** What tells it apart from my other plans of the agent; '' with only one. */
  name: string
  /** Codex: the paddock its sign-in is for ('' the default one). */
  paddock: string
}

/** My plans with usage to show: Claude's (one for each of my accounts that
 * reported), then Codex's (one for each paddock with a sign-in that did, the
 * default one's first). Codex's go by their paddock, once I have more than
 * one: signedIn are the paddocks ('' the default one) where Codex is signed
 * in to a plan, reported or not. nameOf names a paddock, undefined for one I
 * don't see. */
export function plansOf(usage: Record<string, AgentUsage>, signedIn: string[], nameOf: (paddock: string) => string | undefined): Plan[] {
  const all = Object.entries(usage)
    .map(([key, u]) => ({ key, u, agent: (u.agent || key.split(':')[0]) as Agent, name: u.name || '', paddock: u.paddock || '' }))
    .filter((p) => agents.includes(p.agent) && p.u.windows?.length && nameOf(p.paddock) !== undefined)
  const codex = new Set([...signedIn.filter((pd) => nameOf(pd) !== undefined), ...all.filter((p) => p.agent === 'codex').map((p) => p.paddock)])
  for (const p of all) if (p.agent === 'codex' && codex.size > 1) p.name = nameOf(p.paddock)!
  return all.sort(
    (a, b) => agents.indexOf(a.agent) - agents.indexOf(b.agent) || Number(!!a.paddock) - Number(!!b.paddock) || a.name.localeCompare(b.name) || a.key.localeCompare(b.key),
  )
}

/** The windows of a whole plan, five hours and a week: the rest are for a model. */
const WHOLE = ['five_hour', 'primary', 'seven_day', 'secondary']

/** Which of a plan's windows its one line in the sidebar has: the whole
 * plan's, and any other once it is close to its limit (from 70%, where the
 * bars change color). A plan with none of these has the first ones it does. */
export function lineWindows(windows: UsageWindow[]): UsageWindow[] {
  const some = windows.filter((w) => WHOLE.includes(w.id) || w.pct >= 70)
  return some.length ? some : windows.slice(0, 2)
}

/** The plan a session of mine runs on; paddock is its project's. One that
 * hasn't started yet names only its agent: then Codex's sign-in for the
 * paddock, or Claude's plan, if there is just one. */
export function sessionPlan(plans: Plan[], s: { agent: string; usageKey?: string }, paddock: string): Plan | undefined {
  const by = (key: string) => plans.find((p) => p.key === key)
  if (s.usageKey) return by(s.usageKey)
  if (s.agent === 'codex') return by(paddock ? `codex:${paddock}` : 'codex')
  const same = plans.filter((p) => p.agent === s.agent)
  return by(s.agent) || (same.length === 1 ? same[0] : undefined)
}
