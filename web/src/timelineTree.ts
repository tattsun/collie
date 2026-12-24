// Where the timeline (components/Timeline.tsx) shows each item. A
// sub-agent's items go into the tool call that started it (their parent),
// at any depth. Approvals and questions still waiting on an answer don't:
// a sub-agent's could be far back, folded into its card, with the agent at
// work since. They go at the end, above the composer, whoever asked; once
// answered they go back in place.
// No imports but types: scripts/timeline-check.mjs loads it on its own.
import type { Item } from './types'

/** An approval or question no one has answered yet. */
export const openAsk = (it: Item) => (it.kind === 'approval' || it.kind === 'question') && it.ask?.state === 'pending'

export interface Tree {
  /** the items shown in the timeline itself, in order */
  top: Item[]
  /** the items inside a tool call (a sub-agent's), by its id */
  kids: Map<string, Item[]>
  /** the approvals and questions still open, from anywhere, in order: shown at the end */
  asks: Item[]
  /** the tool calls an open one is inside (at any depth) */
  asking: Set<string>
}

/** The tool calls an item is inside, outermost first (none for the agent's
 *  own, or when its parent isn't loaded). */
export function ancestors(it: Item, byId: Map<string, Item>): Item[] {
  const out: Item[] = []
  const seen = new Set([it.id])
  for (let p = it.parent; p && !seen.has(p); ) {
    seen.add(p)
    const a = byId.get(p)
    if (!a) break
    out.unshift(a)
    p = a.parent
  }
  return out
}

/** Whether an item goes inside its parent: the parent is loaded, and
 *  following parents leads out to an item shown in the timeline itself
 *  (not round in a loop, which would show none of them). */
function nests(it: Item, byId: Map<string, Item>): boolean {
  if (!it.parent || !byId.has(it.parent)) return false
  const seen = new Set([it.id])
  for (let p: string | undefined = it.parent; p; p = byId.get(p)?.parent) {
    if (seen.has(p)) return false
    if (!byId.has(p)) return true
    seen.add(p)
  }
  return true
}

export function arrange(items: Item[]): Tree {
  const byId = new Map(items.map((it) => [it.id, it]))
  const top: Item[] = []
  const kids = new Map<string, Item[]>()
  const asks: Item[] = []
  const asking = new Set<string>()
  for (const it of items) {
    if (openAsk(it)) {
      asks.push(it)
      for (const a of ancestors(it, byId)) asking.add(a.id)
    } else if (nests(it, byId)) {
      let k = kids.get(it.parent!)
      if (!k) kids.set(it.parent!, (k = []))
      k.push(it)
    } else top.push(it)
  }
  return { top, kids, asks, asking }
}

/** The timeline once the server sends its latest items again (snap, from
 *  number start on), as it does when the connection was lost: the earlier
 *  ones already on the page (cur, from curStart on) stay above them, so that
 *  what one reads doesn't go or move. stale: the first of those that wasn't
 *  finished, whose state now the snapshot doesn't say. Null when they don't
 *  join up (more happened meanwhile than a snapshot holds). */
export function rejoin(cur: Item[], curStart: number, snap: Item[], start: number): { items: Item[]; start: number; stale?: string } | null {
  if (curStart >= start) return null
  // (Open requests from before the snapshot's start come first in it.)
  const first = snap.find((it) => !openAsk(it))
  const at = first ? cur.findIndex((it) => it.id === first.id) : -1
  if (at <= 0) return null
  const fresh = new Map(snap.map((it) => [it.id, it]))
  const kept = cur.slice(0, at)
  const have = new Set(kept.map((it) => it.id))
  return {
    items: [...kept.map((it) => fresh.get(it.id) ?? it), ...snap.filter((it) => !have.has(it.id))],
    start: curStart,
    stale: kept.find((it) => !fresh.has(it.id) && !settled(it))?.id,
  }
}

/** Whether an item won't change by itself any more. */
export const settled = (it: Item) => !!it.done && it.tool?.status !== 'running' && it.ask?.state !== 'pending'
