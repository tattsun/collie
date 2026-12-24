// When Collie asks whether to go on at bedtime (components/Bedtime.tsx),
// apart from the page: it is told what happens and answers whether to
// ask, so scripts/bedtime-check.mjs can run it with a clock of its own.
// It imports nothing for the same reason.

/** Away from Collie this long, coming back to it is opening it again; a
 *  quick look at another app isn't. As long as Collie takes to count you
 *  as no longer using it (pushes hold back for that long). */
export const AWAY = 3 * 60_000

export interface BedtimeAsker {
  /** The first state of this page load or sign-in arrived, with my
   *  preferences: whether to ask. Later ones (a reconnect sends the state
   *  again) don't ask. */
  loaded(ms: number): boolean
  /** The page was hidden or shown: whether to ask. */
  visibility(hidden: boolean, ms: number): boolean
  /** Every 30 seconds: 'ask' when bedtime began while Collie is in view,
   *  'close' when it isn't bedtime (any more). */
  tick(hidden: boolean, ms: number): 'ask' | 'close' | null
}

/**
 * Asks when the page loads (or I sign in), when I come back to it after it
 * was hidden for AWAY or more, and once when bedtime begins while I'm at
 * it (or while it is hidden: then when I come back). at(ms) is whether ms
 * is in bedtime, asks(ms) whether Collie asks then (not "Not tonight"),
 * both by my preferences as they are when called. Until the state has
 * arrived they are the empty ones the page starts with, so nothing is
 * asked or noted before that. hidden: whether the page is hidden at ms.
 */
export function bedtimeAsker(at: (ms: number) => boolean, asks: (ms: number) => boolean, hidden: boolean, ms: number): BedtimeAsker {
  let ready = false
  let was = false // bedtime when last looked
  let began = false // bedtime began while Collie was hidden
  let hiddenAt = hidden ? ms : 0
  // Whether bedtime began since it was last looked at.
  const look = (ms: number) => {
    const now = at(ms)
    const b = now && !was
    was = now
    return b
  }
  return {
    loaded(ms) {
      if (ready) return false
      ready = true
      was = at(ms)
      return asks(ms)
    },
    visibility(h, ms) {
      if (h) {
        hiddenAt = ms
        return false
      }
      // Timers may not run while hidden (iPhone stops the page): look now.
      const away = ready && (began || look(ms) || (hiddenAt > 0 && ms - hiddenAt >= AWAY))
      hiddenAt = 0
      began = false
      return away && asks(ms)
    },
    tick(h, ms) {
      if (!ready) return null
      if (look(ms)) {
        if (h) began = true
        else if (asks(ms)) return 'ask'
      }
      return was ? null : 'close'
    },
  }
}
