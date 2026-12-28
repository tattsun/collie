// Runs my agents' sign-ins that are going on (signInsBegun.ts): asks the
// server how they stand, on whatever screen I am, and notes when one is done.
// SignInSteps.tsx shows what there is to do.
import { batch, effect, signal } from '@preact/signals'
import { useEffect } from 'preact/hooks'
import { api, ApiError } from './api'
import { askMyClaude, type ClaudeAccounts } from './myClaude'
import { begin as keep, begunBy, end, forget, sameAs, signInsAt as at, tick, type Begun, type What } from './signInsBegun'
import { type AntigravityStatus, antigravityStatusIn, type CodexStatus, codexStatusIn, me, setSignIn, signInBase, toast } from './store'

/** How one stands, as the server says. */
export interface SignIn {
  id: string
  /** link, code, url: something is to be done on the maker's page. */
  state: 'starting' | 'link' | 'url' | 'code' | 'saving' | 'checking' | 'done' | 'error'
  url: string
  host?: string
  /** The code to enter there, or to compare. */
  userCode?: string
  /** Why it failed, or still at code why what was pasted didn't do; when
   *  done, a warning. */
  reason?: string
  /** What the agent, AWS or Collie said. */
  detail?: string
  /** AWS: the role session name Collie sent. */
  sessionName?: string
  /** Claude: why it failed, in words. */
  error?: string
  codex?: CodexStatus
  antigravity?: AntigravityStatus
}

/** How long the server waits for me, with the time it takes to start the agent. */
const TTL: Record<What, number> = { claude: 12 * 60_000, aws: 16 * 60_000, codex: 18 * 60_000, antigravity: 18 * 60_000 }

/** What the server last said of each, by its id: in this page only. */
const heard = signal<Record<string, SignIn>>({})
/** The last one that was done, by what it is for, until it is looked at. */
const finished = signal<Record<string, SignIn>>({})
const key = (what: What, of: string) => what + ' ' + of
/** What a screen shows now: it says itself when it is done. */
const watched = new Map<string, number>()

const accountIn = (d: ClaudeAccounts, id: string) => d.accounts.find((a) => a.id === id)
/** What there is now for it, to tell a sign-in from another. */
async function there(what: What, of: string, fresh?: boolean): Promise<string> {
  if (what === 'codex') {
    if (fresh) setSignIn(of, 'codex', await api<CodexStatus | null>('GET', `${signInBase(of)}/codex`))
    const l = codexStatusIn(of)?.login
    return l && !l.refused ? String(l.at) : ''
  }
  if (what === 'antigravity') {
    if (fresh) setSignIn(of, 'antigravity', await api<AntigravityStatus | null>('GET', `${signInBase(of)}/antigravity`))
    return String(antigravityStatusIn(of)?.login?.at || '')
  }
  const d = await askMyClaude()
  if (what === 'aws') {
    const s = accountIn(d, of)?.sso
    return s?.status === 'signed-in' ? String(s.signedInAt || '') : ''
  }
  return of ? String(accountIn(d, of)?.signedInAt || '') : String(d.accounts.filter((a) => a.kind === 'subscription').length)
}

/** Begins one on the server, which may ask for my passkey first. It goes on
 *  until it is done, has ended or I cancel it. */
export async function beginSignIn(what: What, of: string, body?: { name: string }): Promise<void> {
  const uid = me.value?.id || ''
  const was = await there(what, of).catch(() => '')
  const l =
    what === 'claude'
      ? // (Without an account: a new one, even when another plan is signed in already.)
        await api<SignIn>('POST', at(what, of), { id: of, name: body?.name || '', new: !of })
      : await api<SignIn>('POST', what === 'aws' ? `/api/me/claude/accounts/${of}/aws-login` : at(what, of))
  if (me.value?.id !== uid) return
  // (Of the others, the server ends the one before by itself.)
  for (const x of begunBy(uid)) if (what === 'claude' && !x.ended && sameAs(x, { what, of })) void api('DELETE', `${at(what, x.of)}/${x.id}`).catch(() => {})
  seen(what, of)
  heard.value = { ...heard.value, [l.id]: l }
  keep(uid, { what, of, id: l.id, until: Date.now() + TTL[what], was })
  if (l.state === 'error') end(l.id, l.reason || 'failed')
}

/** Gives one the code from the maker's page. */
export async function sendCode(b: Begun, code: string) {
  const l = await api<SignIn>('POST', `${at(b.what, b.of)}/${b.id}/code`, { code })
  // (Claude's sign-in says what comes of it only later.)
  if (b.what !== 'claude') hear(b, l)
}

export function cancelSignIn(b: Begun) {
  if (!b.ended) void api('DELETE', `${at(b.what, b.of)}/${b.id}`).catch(() => {})
  forget(b.id)
}

/** That one was done has been looked at. */
export function seen(what: What, of: string) {
  const { [key(what, of)]: x, ...rest } = finished.value
  if (x) finished.value = rest
}

/** The one for this that I have begun, if any, how it stands, and how the
 *  last one went that was done while I am here. shown: what calls this says
 *  so then; else a toast does. */
export function useSignIn(what: What, of: string, shown?: boolean) {
  const k = key(what, of)
  useEffect(() => {
    if (!shown) return
    watched.set(k, (watched.get(k) || 0) + 1)
    return () => {
      watched.set(k, watched.get(k)! - 1)
      if (!watched.get(k)) seen(what, of)
    }
  }, [k, shown])
  const b = begunBy(me.value?.id).find((x) => x.what === what && x.of === of)
  return { begun: b, going: !!b && !b.ended, now: b && heard.value[b.id], done: finished.value[k] }
}
/** Whether one is going on, for this or without one for any. */
export const signingIn = (what?: What, of?: string) => begunBy(me.value?.id).some((b) => !b.ended && Date.now() < b.until && (!what || (b.what === what && (of === undefined || b.of === of))))

let onDone = (_: Begun, l: SignIn) => toast(l.id)
/** What to say when one is done that no screen shows (SignInSteps.tsx). */
export const sayDone = (f: typeof onDone) => void (onDone = f)

function hear(b: Begun, l: SignIn) {
  const k = key(b.what, b.of)
  batch(() => {
    heard.value = { ...heard.value, [b.id]: l }
    if (l.state === 'error') end(b.id, l.reason || 'failed')
    if (l.state !== 'done') return
    if (l.codex) setSignIn(b.of, 'codex', l.codex)
    if (l.antigravity) setSignIn(b.of, 'antigravity', l.antigravity)
    forget(b.id)
    if (watched.get(k)) finished.value = { ...finished.value, [k]: l }
  })
  if (l.state !== 'done') return
  if (b.what === 'claude' || b.what === 'aws') void askMyClaude().catch(() => {})
  if (!watched.get(k)) onDone(b, l)
}

async function look(b: Begun) {
  try {
    const l = await api<SignIn>('GET', `${at(b.what, b.of)}/${b.id}`)
    if (still(b)) hear(b, l)
  } catch (e) {
    // The server no longer has it: it is over for a while, or Collie
    // restarted. (Without an answer it is asked again.)
    if (!(e instanceof ApiError) || e.status !== 404) return
    const now = await there(b.what, b.of, true).catch(() => null)
    if (now === null || !still(b)) return
    // (For a new Claude account, how many there are.)
    if (b.what === 'claude' && !b.of ? Number(now) > Number(b.was) : now && now !== b.was) hear(b, { id: b.id, state: 'done', url: '' })
    else end(b.id, 'expired')
  }
}
/** I may have cancelled it, or signed out, while the server was asked. */
const still = (b: Begun) => begunBy(me.peek()?.id).some((x) => x.id === b.id && !x.ended)

/** How often the server is asked: where I look at one, and where not. */
const OFTEN = 1500
const NOW_AND_THEN = 5000
let timer: ReturnType<typeof setTimeout> | undefined
let looking = false
async function round() {
  if (looking) return
  clearTimeout(timer)
  looking = true
  tick()
  const mine = begunBy(me.peek()?.id).filter((b) => !b.ended)
  if (mine.length && document.visibilityState !== 'hidden') await Promise.allSettled(mine.map(look))
  looking = false
  const on = begunBy(me.peek()?.id).filter((b) => !b.ended)
  if (on.length) timer = setTimeout(round, on.some((b) => watched.get(key(b.what, b.of))) ? OFTEN : NOW_AND_THEN)
}
// Begun here or in another window, or found again after a reload.
effect(() => {
  if (begunBy(me.value?.id).some((b) => !b.ended)) setTimeout(round)
})
// Back from the maker's page.
document.addEventListener('visibilitychange', () => document.visibilityState === 'visible' && void round())
