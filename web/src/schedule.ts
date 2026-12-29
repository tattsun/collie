// Schedule timing: the simple choices the form offers, as cron expressions
// (minute hour day-of-month month day-of-week) and back, and how to show
// them. Anything else is a custom expression the server checks. A schedule
// that runs once has a date and time on the clock instead.
import { lang, t } from './i18n'
import type { Schedule, Session } from './types'

export type Freq = 'once' | 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'hourly' | 'custom'

export interface Timing {
  freq: Freq
  /** YYYY-MM-DD (once) */
  date: string
  /** HH:MM (once, daily, weekdays, weekly, monthly) */
  time: string
  /** 0 = Sunday (weekly) */
  days: number[]
  /** day of the month (monthly) */
  dom: number
  /** minute past the hour (hourly) */
  minute: number
  /** the expression itself (custom) */
  cron: string
}

export const defaultTiming = (): Timing => ({ freq: 'daily', date: '', time: '09:00', days: [1], dom: 1, minute: 0, cron: '0 9 * * *' })

const pad = (n: number) => String(n).padStart(2, '0')

/** The expression ('' of a schedule that runs once: see toOnce). */
export function toCron(x: Timing): string {
  const [h, m] = (x.time || '09:00').split(':').map((v) => parseInt(v, 10) || 0)
  switch (x.freq) {
    case 'once':
      return ''
    case 'daily':
      return `${m} ${h} * * *`
    case 'weekdays':
      return `${m} ${h} * * 1-5`
    case 'weekly':
      return `${m} ${h} * * ${[...new Set(x.days)].sort((a, b) => a - b).join(',') || '1'}`
    case 'monthly':
      return `${m} ${h} ${x.dom} * *`
    case 'hourly':
      return `${x.minute} * * * *`
  }
  return x.cron.trim()
}

const num = (s: string, lo: number, hi: number) => (/^\d{1,2}$/.test(s) && +s >= lo && +s <= hi ? +s : null)

/** Reads an expression back into the simple choices, or as custom. */
export function fromCron(expr: string): Timing {
  const base = { ...defaultTiming(), freq: 'custom' as Freq, cron: expr }
  const f = expr.trim().split(/\s+/)
  if (f.length !== 5) return base
  const [mi, ho, dom, mon, dow] = f
  const m = num(mi, 0, 59)
  if (m === null || mon !== '*') return base
  if (ho === '*' && dom === '*' && dow === '*') return { ...base, freq: 'hourly', minute: m }
  const h = num(ho, 0, 23)
  if (h === null) return base
  const time = `${pad(h)}:${pad(m)}`
  if (dom === '*' && dow === '*') return { ...base, freq: 'daily', time }
  if (dom === '*' && dow === '1-5') return { ...base, freq: 'weekdays', time }
  if (dom === '*' && /^[0-7](,[0-7])*$/.test(dow)) {
    const days = [...new Set(dow.split(',').map((d) => +d % 7))].sort((a, b) => a - b)
    return { ...base, freq: 'weekly', time, days }
  }
  const d = num(dom, 1, 31)
  if (d !== null && dow === '*') return { ...base, freq: 'monthly', time, dom: d }
  return base
}

/** The date and time of one that runs once, as the server takes it ('' until both are chosen). */
export const toOnce = (x: Timing) => (x.freq === 'once' && x.date && x.time ? `${x.date}T${x.time}` : '')

/** A schedule's timing, as the form has it. */
export function timingOf(s: Schedule): Timing {
  if (!s.once) return fromCron(s.cron)
  const [date, time] = s.once.split('T')
  return { ...defaultTiming(), freq: 'once', date, time }
}

/** What a clock in tz shows at ms: "2026-12-28T12:05". */
export function clockIn(ms: number, tz: string): string {
  const opts: Intl.DateTimeFormatOptions = { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }
  const f = Object.fromEntries(new Intl.DateTimeFormat('en-US', opts).formatToParts(ms).map((p) => [p.type, p.value]))
  return `${f.year}-${f.month}-${f.day}T${f.hour}:${f.minute}`
}

/** When a clock in tz shows at ("2026-12-28T12:05"), for showing it: the server decides. */
export function momentOf(at: string, tz: string): number {
  const utc = Date.parse(at + 'Z')
  let ms = utc
  // (Twice: the time zone's offset may be another one at the first guess.)
  for (let i = 0; i < 2; i++) ms += utc - Date.parse(clockIn(ms, tz) + 'Z')
  return ms
}

/** The next day a clock in tz shows time ("09:00"): "2026-12-29". */
export function nextDate(time: string, tz: string, now = Date.now()): string {
  const [today, at] = clockIn(now, tz).split('T')
  return time > at ? today : new Date(Date.parse(today + 'T00:00Z') + 86400_000).toISOString().slice(0, 10)
}

/** When a schedule that runs once was, or is, to run. */
export const onceAt = (s: Schedule) => s.nextAt || momentOf(s.once!, s.tz)

/** It was to run once, and has (as the server's Schedule.Done). */
export const isDone = (s: Schedule) => !!s.once && !s.nextAt && !s.paused && !s.notRun && !s.runs?.some((r) => r.status === 'running')

/** It is paused, and the time it was to run once has passed: it takes a new one. */
export const pausedPast = (s: Schedule, now: number) => !!s.once && !!s.paused && momentOf(s.once, s.tz) <= now

/** The conversations a schedule in a project of the paddock can report to (as
 *  the server's reportHome), the latest active first. homeIn: the paddock of
 *  the Home of mine a conversation is in, undefined for other sessions. */
export const reportChoices = (all: Session[], homeIn: (s: Session) => string | undefined, paddock: string) =>
  all.filter((s) => homeIn(s) === paddock && !s.archived && !s.schedule).sort((a, b) => b.updatedAt - a.updatedAt)

const locale = () => (lang.value === 'ja' ? 'ja-JP' : 'en-US')

/** Short weekday name, 0 = Sunday. */
export function weekday(d: number): string {
  return new Intl.DateTimeFormat(locale(), { weekday: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2023, 0, 1 + d)))
}

/** "Every day at 09:00", "Fridays at 18:00"… or the expression itself. */
export function describeCron(expr: string): string {
  const x = fromCron(expr)
  switch (x.freq) {
    case 'daily':
      return t('Every day at {time}', { time: x.time })
    case 'weekdays':
      return t('Weekdays at {time}', { time: x.time })
    case 'weekly':
      return t('Every {days} at {time}', { days: x.days.map(weekday).join(lang.value === 'ja' ? '・' : ', '), time: x.time })
    case 'monthly':
      return t('Day {day} of every month at {time}', { day: x.dom, time: x.time })
    case 'hourly':
      return t('Every hour at :{minute}', { minute: pad(x.minute) })
  }
  return expr
}

/** The same of a schedule, also one that runs once: "Once, Mon, 12/28, 12:05". */
export const describeTiming = (s: Schedule) => (s.once ? t('Once, {when}', { when: fmtWhen(onceAt(s), s.tz) }) : describeCron(s.cron))

export const browserTZ = () => Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'

/** Time zones to choose from (the browser's own first). */
export function timeZones(current: string): string[] {
  let all: string[] = []
  try {
    all = Intl.supportedValuesOf('timeZone')
  } catch {
    /* older browsers: just the ones below */
  }
  return [...new Set([current, browserTZ(), 'UTC', ...all].filter(Boolean))]
}

/** A moment, as a weekday, date and time in tz (named when it isn't the
 *  browser's), with the year when it isn't this one. */
export function fmtWhen(ms: number, tz?: string): string {
  const opts: Intl.DateTimeFormatOptions = { weekday: 'short', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
  try {
    const zone = tz || browserTZ()
    if (clockIn(ms, zone).slice(0, 4) !== clockIn(Date.now(), zone).slice(0, 4)) opts.year = 'numeric'
    if (zone !== browserTZ()) {
      opts.timeZone = zone
      opts.timeZoneName = 'short'
    }
    return new Intl.DateTimeFormat(locale(), opts).format(new Date(ms))
  } catch {
    delete opts.timeZone
    delete opts.timeZoneName
    return new Intl.DateTimeFormat(locale(), opts).format(new Date(ms))
  }
}
