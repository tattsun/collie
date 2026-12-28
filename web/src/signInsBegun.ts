// My agents' sign-ins that I have begun and not finished (Claude, AWS for
// Bedrock, Codex, Antigravity). The maker's page is another one, in a
// browser of its own on a phone, which may reload Collie meanwhile. So a
// sign-in outlives the row or window it was begun in, the screen, and a
// reload, until it is done, has ended or I cancel it.
//
// This browser keeps its id, for whoever began it: the server runs it, and
// answers only them. Neither its address, a code nor a key is kept here.
import { signal } from '@preact/signals'

export type What = 'claude' | 'aws' | 'codex' | 'antigravity'

export interface Begun {
  what: What
  /** What it is for: a Claude account ('' for a new one), or the paddock
   *  ('' for my projects outside them, and my Home). */
  of: string
  id: string
  /** When it is over. */
  until: number
  /** What there was before, by which a new sign-in is told from it once the
   *  server no longer has this one. */
  was: string
  /** Why it isn't going on any more (the server's word for it). */
  ended?: string
}

/** Where the server has them. */
export const signInsAt = (what: What, of: string) => (what === 'claude' ? '/api/me/claude/login' : what === 'aws' ? '/api/me/claude/aws-login' : `${of ? '/api/paddocks/' + encodeURIComponent(of) : '/api/me'}/${what}/login`)

const KEY = 'collie.signins'
/** How long it is still said that it has ended. */
const SAID = 45 * 60_000

const read = (): { uid: string; list: Begun[] } => {
  try {
    const x = JSON.parse(localStorage.getItem(KEY) || 'null')
    if (typeof x?.uid !== 'string' || !Array.isArray(x.list)) return { uid: '', list: [] }
    return { uid: x.uid, list: x.list.filter((b: Begun) => b?.id && Date.now() < b.until + SAID).map((b: Begun) => (b.ended || Date.now() < b.until ? b : { ...b, ended: 'expired' })) }
  } catch {
    return { uid: '', list: [] }
  }
}
const now = signal(read())
const put = (uid: string, list: Begun[]) => {
  try {
    if (list.length) localStorage.setItem(KEY, JSON.stringify({ uid, list }))
    else localStorage.removeItem(KEY)
  } catch {
    /* then only as long as this page */
  }
  now.value = { uid, list }
}
// (Another window of Collie's began or ended one.)
globalThis.addEventListener?.('storage', (e) => (e.key === KEY || e.key === null) && (now.value = read()))

/** This person's. */
export const begunBy = (uid: string | undefined): Begun[] => (uid && now.value.uid === uid ? now.value.list : [])

/** One at a time for each thing, as on the server: the new one takes the place of the one before. */
export function begin(uid: string, b: Begun) {
  put(uid, [...(now.peek().uid === uid ? now.peek().list : []).filter((x) => !sameAs(x, b)), b])
}
/** Whether beginning b ends x. (Codex and Antigravity: one a person, for whichever paddock.) */
export const sameAs = (x: Begun, b: Pick<Begun, 'what' | 'of'>) => x.what === b.what && (x.of === b.of || b.what === 'codex' || b.what === 'antigravity')

const some = (id: string) => now.peek().list.some((x) => x.id === id)
/** It has ended: the first thing said about it counts. */
export const end = (id: string, ended: string) => some(id) && put(now.peek().uid, now.peek().list.map((x) => (x.id === id && !x.ended ? { ...x, ended } : x)))
/** It is done, or I cancelled it. */
export const forget = (id: string) => some(id) && put(now.peek().uid, now.peek().list.filter((x) => x.id !== id))

/** Those whose time is over have ended, whatever the server answers. */
export function tick() {
  if (now.peek().list.some((b) => !b.ended && Date.now() >= b.until)) put(now.peek().uid, now.peek().list.map((b) => (b.ended || Date.now() < b.until ? b : { ...b, ended: 'expired' })))
}

/** Forgets what isn't this person's, who is signed in now; without uid all
 *  of it, as I sign out: returns those that were still going on. */
export function dropSignIns(uid?: string): Begun[] {
  const { uid: whose, list } = now.peek()
  if (uid && whose === uid) return []
  let kept = false
  try {
    kept = localStorage.getItem(KEY) !== null
  } catch {
    /* nothing */
  }
  if (list.length || whose || kept) put('', [])
  return list.filter((b) => !b.ended)
}

/** How long signing out waits for the server to end what was going on. */
const PATIENCE = 3000
/** As I sign out: those that were going on end on the server too, and what
 *  else is at these addresses. It takes a few seconds at most: on a
 *  connection that hangs, they are left to end by themselves. */
export async function endOnServer(list: Begun[], others: string[] = []) {
  const stop = new AbortController()
  const timer = setTimeout(() => stop.abort(), PATIENCE)
  await Promise.all([...list.map((b) => `${signInsAt(b.what, b.of)}/${b.id}`), ...others].map((at) => fetch(at, { method: 'DELETE', credentials: 'same-origin', signal: stop.signal }).catch(() => {})))
  clearTimeout(timer)
}
