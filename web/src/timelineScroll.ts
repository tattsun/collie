// Whether the timeline (components/Timeline.tsx) follows what the agent
// writes, by how it was last scrolled. Told by the direction, not only by
// how near the end is: a finger that has just started up from the end is
// near it, and must not be pulled back.
// No imports: scripts/timeline-check.mjs loads it on its own.

/** What it follows: the very end, the first open request ('ask': its top,
 *  where it doesn't fit above the composer), or nothing. */
export type Stick = 'end' | 'ask' | false

/** Where it is: its scroll position, how far that is below (or, less than
 *  0, above) the open request's place and the end, and where the end is. */
export interface Place {
  y: number
  ask: number
  end: number
  endAt: number
}

/** The place at scroll position y, when the two are at ask and end. iOS lets
 *  one pull the timeline past its end: that is at the end. */
export function placeAt(y: number, ask: number, end: number): Place {
  const in_ = Math.min(y, end)
  return { y, ask: in_ - ask, end: in_ - end, endAt: end }
}

/** How near one has to come for it to follow again. */
const NEAR = 60

/** What it follows after a scroll, having followed was. moved: how far what
 *  was on screen went meanwhile, up (less than 0) or down, if that is known. */
export function followsAfter(was: Stick, from: Place, to: Place, moved: number | null = null): Stick {
  if (to.y === from.y) return was // the timeline's own doing, not the user's
  // Nor the user's when that stayed where it was (but for a pixel or two:
  // positions are rounded, and a finger may be slow): rows above it went or
  // came, and the browser scrolled by as much to keep it in place.
  if (was && moved !== null && Math.abs(moved) <= Math.min(3, Math.abs(to.y - from.y) / 2)) return was
  // Nor when it grew, and the browser kept what is on screen in place: the
  // timeline is about to follow that.
  if (was && to.endAt > from.endAt + 1 && to.y > from.y) return was
  // (Within a pixel: positions are rounded.)
  const there = (a: number, b: number) => Math.abs(b) <= 1 || (Math.abs(b) < NEAR && Math.abs(b) < Math.abs(a) - 1)
  return there(from.ask, to.ask) ? 'ask' : there(from.end, to.end) ? 'end' : false
}
