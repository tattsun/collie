// Bedtime mode (internal/session/bedtime.go): every night between two
// times, Collie asks whether to go on each time it is opened
// (components/Bedtime.tsx), and sends no notifications: the server holds
// Web Push back, and the page shows none itself (store.ts). The times are
// read on the user's clock, in the time zone their browser last told the
// server, as the server reads them.
import type { SessionPrefs } from './types'
import { browserTZ } from './schedule'

/** "HH:MM" as minutes after midnight (null: not a time). */
function minutes(s: string | undefined): number | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s || '')
  if (!m) return null
  const h = +m[1], mi = +m[2]
  return h < 24 && mi < 60 ? h * 60 + mi : null
}

const clocks = new Map<string, Intl.DateTimeFormat>()

/** The time of day at ms on a clock in tz, in minutes after midnight. */
function clockAt(ms: number, tz: string): number {
  let f = clocks.get(tz)
  if (!f) {
    try {
      f = new Intl.DateTimeFormat('en-GB', { timeZone: tz, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
    } catch {
      f = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
    }
    clocks.set(tz, f)
  }
  const parts = f.formatToParts(ms)
  const n = (type: string) => +(parts.find((p) => p.type === type)?.value || 0)
  return (n('hour') % 24) * 60 + n('minute')
}

/** The time zone bedtime is read in. */
export function bedtimeZone(p: SessionPrefs): string {
  return p.timezone || browserTZ()
}

/** Whether ms is in the user's bedtime. */
export function bedtimeAt(p: SessionPrefs, ms = Date.now()): boolean {
  const b = p.bedtime
  if (!b?.on) return false
  const from = minutes(b.start), to = minutes(b.end)
  if (from === null || to === null || from === to) return false
  const m = clockAt(ms, bedtimeZone(p))
  return from < to ? m >= from && m < to : m >= from || m < to
}

/** Whether Collie asks whether to go on now: bedtime, and not "Not tonight". */
export function bedtimeAsks(p: SessionPrefs, ms = Date.now()): boolean {
  return bedtimeAt(p, ms) && !((p.bedtime?.skipUntil || 0) > ms)
}
