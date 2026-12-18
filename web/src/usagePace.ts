// When plan usage figures were taken, and the pace they show
// (components/Usage.tsx). Collie hears of usage only when an agent replies,
// so figures can be hours old: the pace is worked out as of when they came
// in, not now, and not at all once they are too old for their window.
// No imports but types: scripts/usage-check.mjs loads it on its own.
import type { AgentUsage, UsageWindow } from './types'

/** Figures older than this say how old they are. */
export const STALE = 10 * 60_000

/** When a window's figure came in: a window not reported by the latest
 * update keeps the time it was. */
export const takenAt = (w: UsageWindow, u: AgentUsage) => w.at || u.updatedAt

/** When an account's figures last came in (its newest window). */
export const accountTakenAt = (u: AgentUsage) => (u.windows || []).reduce((m, w) => Math.max(m, takenAt(w, u)), 0) || u.updatedAt

/** Whether figures taken at ms are old enough to say so. */
export const isStale = (ms: number, now: number) => !!ms && now - ms > STALE

/** A window's length in ms: as the agent said, or as its name says (Claude
 * doesn't send it); 0 when unknown. */
export function windowMs(w: UsageWindow): number {
  if (w.mins) return w.mins * 60_000
  if (w.id === 'five_hour') return 5 * 3600_000
  if (w.id.startsWith('seven_day')) return 7 * 86400_000
  return 0
}

/** How old a window's figure may be and still give a pace. What was used
 * since is unknown, but the pace is the average since the window began, so
 * the longer the window, the longer an old figure still says a lot: an hour
 * of five, a day of a week, a fifth of any other window. */
export function paceMaxAge(w: UsageWindow): number {
  if (w.id === 'five_hour') return 3600_000
  if (w.id.startsWith('seven_day')) return 86400_000
  return windowMs(w) / 5
}

export interface Pace {
  /** how much of the window had passed when the figure came in, 0-100:
   * where the bar would be, used evenly over it */
  mark: number
  /** when it would be used up at the pace so far, if after now and before
   * it resets */
  full?: number
}

/** Where a window stood against time when its figure came in (at): the
 * share of it gone, and when it would be used up if it goes on as it had
 * since the window began (Collie keeps only the latest figures, so the
 * pace is the average so far). Dividing an old figure by the time gone
 * until now would make the pace look slower than it was. None too early
 * in a window, when a guess says little, nor for figures older than
 * paceMaxAge, or a window that has reset since. */
export function pace(w: UsageWindow, at: number, now: number): Pace | null {
  const len = windowMs(w)
  if (!len || !w.resetsAt || w.resetsAt <= now || now - at > paceMaxAge(w)) return null
  const gone = len - (w.resetsAt - at)
  if (gone <= 0) return null
  const p: Pace = { mark: (gone / len) * 100 }
  if (w.pct > 0 && w.pct < 100 && gone >= len / 20) {
    const full = at + ((100 - w.pct) * gone) / w.pct
    if (full > now && full < w.resetsAt) p.full = full
  }
  return p
}
