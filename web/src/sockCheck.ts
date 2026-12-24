// Whether the page's WebSocket still works (store.ts), apart from the page:
// it is told what happens and answers whether to give the socket up, so
// scripts/socket-check.mjs can run it with a clock of its own. It imports
// nothing for the same reason.
//
// A phone that put Collie away (an iPhone's Home Screen app) can leave the
// socket open without a word when it comes back, or connecting for ever.
// Nothing comes in then, and the page shows what it had, or what a load cut
// short left it: no usage, no sessions. A new socket's init brings it all.

/** A socket that has brought nothing, not even its init, this long after
 *  it was made is stuck. */
export const OPEN_WAIT = 20_000
/** The server answers a ping at once, after what it had queued: nothing
 *  heard this long after one, the socket is dead. */
export const PONG_WAIT = 6_000

export interface SockCheck {
  /** A new socket was made. */
  made(ms: number): void
  /** Something came in from it: whether it was being waited for. */
  heard(ms: number): boolean
  /** The page came back to the front, or back online: 'ping' when the
   *  server is to be asked, to see that the socket still works. */
  front(ms: number): 'ping' | null
  /** Whether the socket is to be given up for a new one. Timers may not run
   *  while the page is stopped, so this is asked again when it comes back. */
  dead(ms: number): boolean
  /** When dead() may first say so, or null while nothing is waited for. */
  due(): number | null
}

export function sockCheck(): SockCheck {
  let madeAt: number | null = null // null: no socket yet
  let heardAt: number | null = null // last heard from it, null: not yet
  let askedAt: number | null = null // a ping not answered yet, null: none
  return {
    made(ms) {
      madeAt = ms
      heardAt = null
      askedAt = null
    },
    heard(ms) {
      const waited = heardAt === null || askedAt !== null
      heardAt = ms
      askedAt = null
      return waited
    },
    front(ms) {
      // Still waiting for its first message (a big init comes slowly on a
      // phone): OPEN_WAIT says when that is too long. Or a ping is out.
      if (madeAt === null || heardAt === null || askedAt !== null) return null
      askedAt = ms
      return 'ping'
    },
    dead(ms) {
      if (madeAt === null) return false
      if (heardAt === null) return ms - madeAt >= OPEN_WAIT
      return askedAt !== null && ms - askedAt >= PONG_WAIT
    },
    due() {
      if (madeAt === null) return null
      if (heardAt === null) return madeAt + OPEN_WAIT
      return askedAt !== null ? askedAt + PONG_WAIT : null
    },
  }
}
