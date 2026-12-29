import { lang } from './i18n'
import type { Agent } from './types'

const ja = () => lang.value === 'ja'

/** Compact span ("5m", "3h", "2d" / "5分", "3時間", "2日"), or '' past a week. */
function span(s: number): string {
  if (s < 3600) return ja() ? `${Math.max(1, Math.round(s / 60))}分` : `${Math.max(1, Math.round(s / 60))}m`
  if (s < 86400) return ja() ? `${Math.round(s / 3600)}時間` : `${Math.round(s / 3600)}h`
  if (s < 86400 * 7) return ja() ? `${Math.round(s / 86400)}日` : `${Math.round(s / 86400)}d`
  return ''
}

// What writes dates and times, by language and form. Making one takes a
// phone about half a millisecond, and a list needs one for each row. (Not kept
// for long: the device's time zone and language can change.)
const formats = new Map<string, Intl.DateTimeFormat>()
let made = 0
function format(d: Date, o: Intl.DateTimeFormatOptions): string {
  if (isNaN(+d)) return String(d) // (a formatter throws; toLocaleDateString said "Invalid Date", too)
  const now = Date.now()
  if (Math.abs(now - made) > 10_000) formats.clear(), (made = now)
  const loc = ja() ? 'ja-JP' : undefined
  const key = `${loc} ${Object.entries(o)}`
  let f = formats.get(key)
  if (!f) formats.set(key, (f = new Intl.DateTimeFormat(loc, o)))
  return f.format(d)
}

const date = (ms: number) => format(new Date(ms), { month: 'short', day: 'numeric' })

/** How long ago: "now" / "5m" (en), "たった今" / "5分前" (ja), or a date. */
export function ago(ms: number): string {
  const s = Math.max(0, (Date.now() - ms) / 1000)
  if (s < 45) return ja() ? 'たった今' : 'now'
  const v = span(s)
  if (!v) return date(ms)
  return ja() ? v + '前' : v
}

/** Time left until ms (future): "6d" / "6日". */
export function until(ms: number): string {
  const s = Math.max(0, (ms - Date.now()) / 1000)
  if (s < 45) return ja() ? '1分' : '1m'
  return span(s) || date(ms)
}

/** A length of time ("5m", "3h", "2d" / "5分"…), or '' from a week up. */
export const spanOf = (ms: number) => span(Math.max(60, ms / 1000))

const timeOfDay = (d: Date) => format(d, { hour: '2-digit', minute: '2-digit' })
const dayOf = (d: Date) => format(d, { month: 'numeric', day: 'numeric' })

/** A time of day ("15:00"), with the date when it is not today ("12/3 15:00"). */
export function clockTime(ms: number): string {
  const d = new Date(ms)
  const time = timeOfDay(d)
  if (d.toDateString() === new Date().toDateString()) return time
  return `${dayOf(d)} ${time}`
}

/** The same where there is little room: the time of day of what is less than a day away, else the date alone. */
export const clockOrDay = (ms: number) => (ms - Date.now() < 86400_000 ? timeOfDay : dayOf)(new Date(ms))

export function duration(ms?: number): string {
  if (!ms) return ''
  const s = ms / 1000
  const sec = s < 10 ? s.toFixed(1) : String(Math.round(s))
  if (s < 60) return ja() ? `${sec}秒` : `${sec}s`
  const m = Math.floor(s / 60)
  if (m < 60) return ja() ? `${m}分${Math.round(s % 60)}秒` : `${m}m ${Math.round(s % 60)}s`
  return ja() ? `${Math.floor(m / 60)}時間${m % 60}分` : `${Math.floor(m / 60)}h ${m % 60}m`
}

export function money(usd?: number): string {
  if (!usd) return ''
  return usd < 0.01 ? '<$0.01' : `$${usd.toFixed(2)}`
}

export function tokens(n?: number): string {
  if (!n) return '0'
  if (n < 1000) return String(n)
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`
  return `${(n / 1_000_000).toFixed(1)}M`
}

/** Path relative to base when it is inside it. */
export function rel(p: string | undefined, base: string | undefined): string {
  if (!p) return ''
  if (base && p.startsWith(base + '/')) return p.slice(base.length + 1)
  if (base && p === base) return '.'
  return p
}

export function home(p: string): string {
  return p.replace(/^\/home\/[^/]+/, '~').replace(/^\/root(?=\/|$)/, '~')
}

export function cls(...xs: (string | false | null | undefined)[]): string {
  return xs.filter(Boolean).join(' ')
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    /* fall through */
  }
  // Plain-http fallback (e.g. a tailnet IP without TLS).
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.cssText = 'position:fixed;top:-1000px;opacity:0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  return ok
}

export const isTouch = matchMedia('(pointer: coarse)').matches
/** Opened from its icon (the phone's Home Screen, say), not in a browser's tab. */
export const installed = () => matchMedia('(display-mode: standalone)').matches || (navigator as { standalone?: boolean }).standalone === true
/** A Mac, an iPhone or an iPad: shortcuts take ⌘ there, not Ctrl. */
export const isApple = /Mac|iPhone|iPad|iPod/.test(navigator.platform)

export function firstLine(s: string | undefined, n = 120): string {
  if (!s) return ''
  const line = s.trim().split('\n', 1)[0]
  return line.length > n ? line.slice(0, n - 1) + '…' : line
}

/** The agents, in the order they are offered. */
export const AGENTS: Agent[] = ['claude', 'codex', 'antigravity', 'opencode']
const AGENT_NAMES: Record<Agent, [string, string]> = {
  claude: ['Claude Code', 'Claude'],
  codex: ['Codex', 'Codex'],
  antigravity: ['Antigravity', 'Antigravity'],
  opencode: ['OpenCode', 'OpenCode'],
}
/** An agent's name (not translated); short: as on its badge ("Claude"). */
export const agentName = (a: Agent, short = false) => AGENT_NAMES[a]?.[short ? 1 : 0] || a
/** The command an agent runs as. */
export const agentCommand = (a: Agent) => (a === 'antigravity' ? 'agy' : a)

const SHORT_MODE: Record<string, string> = {
  default: 'Ask first',
  acceptEdits: 'Accept edits',
  plan: 'Plan',
  auto: 'Auto',
  bypassPermissions: 'Bypass',
  dontAsk: "Don't ask",
  untrusted: 'Untrusted',
  'read-only': 'Read only',
  full: 'Full access',
}
/** A permission mode's short name. Not translated, like the effort levels:
 *  they are the names Claude Code and Codex give their modes ("Ask first" is
 *  Claude Code's default mode, and the ACP agents' too: they ask when their
 *  own settings say so). */
export const shortMode = (m: string) => SHORT_MODE[m] || m
/** Modes in which the agent asks nothing before it acts. */
export const riskyMode = (m: string) => m === 'bypassPermissions' || m === 'full'
