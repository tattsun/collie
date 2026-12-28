// The server sends the whole state, and the open conversation, again
// whenever the page connects: at its start, right after it was loaded, and
// each time it comes back to a connection that was lost. Mostly it says what
// the page has already. As every object in it is a new one, though, the page
// would take it all for changed and draw it all again.
//
// This file imports nothing, so scripts/keep-check.mjs can run it as it is.

/** What is there now, made of the very objects there were before wherever
 *  they say the same: all of `was` if nothing changed. `now` is used up for
 *  it. (Things in a list are found again by their id, wherever they went.) */
export function keep<T>(was: unknown, now: T): T {
  if (was === now || !was || !now || typeof was !== 'object' || typeof now !== 'object') return now
  if (Array.isArray(was) !== Array.isArray(now)) return now
  return Array.isArray(now) ? (keepList(was as any[], now) as T) : keepObject(was as Obj, now as T & Obj)
}

type Obj = Record<string, unknown>

function keepList(was: any[], now: any[]) {
  let same = was.length === now.length
  let byId: Map<string, unknown> | undefined
  for (let i = 0; i < now.length; i++) {
    const id = now[i]?.id
    let old = was[i]
    if (typeof id === 'string' && old?.id !== id) {
      byId ??= new Map(was.map((x) => [x?.id, x]))
      old = byId.get(id)
    }
    now[i] = keep(old, now[i])
    same &&= now[i] === was[i]
  }
  return same ? was : now
}

function keepObject<T extends Obj>(was: Obj, now: T): T {
  const keys = Object.keys(now)
  let same = keys.length === Object.keys(was).length
  for (const k of keys) {
    const v = keep(was[k], now[k])
    if (v !== now[k]) (now as Obj)[k] = v
    same &&= v === was[k] && k in was
  }
  return same ? (was as T) : now
}
