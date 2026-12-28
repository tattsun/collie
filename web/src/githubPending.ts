// What I have begun on GitHub and not finished: connecting an account, or
// creating this Collie's GitHub App. GitHub has me go to a page of its own,
// so it outlives the row it was begun in, the screen, and a reload (an
// iPhone may reload Collie while GitHub is open in Safari), until it is
// done, has ended or I cancel it. It is kept in this browser, for whoever
// began it: what is in it works only in their sign-in. No token is.
import { signal } from '@preact/signals'

/** How long GitHub's page, and the code to enter there, work. */
export const TTL = 15 * 60_000
/** How long it is still said that they no longer do. */
const SAID = 45 * 60_000

/** Why it isn't going on any more: I said no on GitHub, it took too long,
 *  Collie couldn't begin it (setup), or it went wrong. */
export type Ended = 'cancelled' | 'expired' | 'refused' | 'setup' | 'failed'

/** An account being connected: through the app, on GitHub's page (url), or
 *  with GitHub CLI's sign-in, which the server runs (id). prev is when each
 *  connection was made before, to tell which one is new. */
export type Connecting = { prev: Record<string, number> } & ({ how: 'app'; url: string; state: string } | { how: 'cli'; id: string })
/** The app being created: the form for GitHub, and whether it was sent. */
export interface Creating {
  action: string
  manifest: string
  state: string
  waiting?: boolean
}

export interface Pending<T> {
  uid: string
  /** When it is over. */
  until: number
  v: T
  ended?: Ended
}

function pending<T extends object>(key: string) {
  const read = (): Pending<T> | null => {
    try {
      const x: Pending<T> | null = JSON.parse(localStorage.getItem(key) || 'null')
      // (Without uid: from an older Collie.)
      if (!x?.uid || !x.v || Date.now() > x.until + SAID) return null
      return x.ended || Date.now() < x.until ? x : { ...x, ended: 'expired' }
    } catch {
      return null
    }
  }
  const kept = () => {
    try {
      return localStorage.getItem(key) !== null
    } catch {
      return false
    }
  }
  const now = signal(read())
  const put = (x: Pending<T> | null) => {
    try {
      if (x) localStorage.setItem(key, JSON.stringify(x))
      else localStorage.removeItem(key)
    } catch {
      /* then only as long as this page */
    }
    now.value = x
  }
  // The page GitHub comes back to is another one, and says how it went.
  globalThis.addEventListener?.('storage', (e) => (e.key === key || e.key === null) && (now.value = read()))
  return {
    /** This person's, whether or not it has ended. */
    of: (uid: string | undefined) => (uid && now.value?.uid === uid ? now.value : null),
    now: () => now.peek(),
    begin: (uid: string, v: T, ttl = TTL) => put({ uid, until: Date.now() + ttl, v }),
    change: (v: T) => now.peek() && put({ ...now.peek()!, v }),
    end: (ended: Ended) => now.peek() && !now.peek()!.ended && put({ ...now.peek()!, ended }),
    /** It ended once its time is over. */
    tick: () => now.peek() && Date.now() >= now.peek()!.until && !now.peek()!.ended && put({ ...now.peek()!, ended: 'expired' }),
    // (Nothing kept: also not what read() doesn't take.)
    drop: () => (now.peek() || kept()) && put(null),
  }
}

export const connecting = pending<Connecting>('collie.github.connect2')
export const creating = pending<Creating>('collie.github.app')

/** Forgets what isn't this person's, who is signed in now; without uid all
 *  of it, as I sign out. */
export function dropPending(uid?: string) {
  for (const x of [connecting, creating]) if (!uid || x.now()?.uid !== uid) x.drop()
}

/** The sign-in with GitHub CLI that is running for me on the server, if any. */
export function cliRunning(): string {
  const x = connecting.now()
  return x && !x.ended && x.v.how === 'cli' ? x.v.id : ''
}
