// Where the timeline (components/Timeline.tsx) shows each item. A
// sub-agent's items go into the tool call that started it (their parent),
// at any depth. Approvals and questions still waiting on an answer don't:
// a sub-agent's could be far back, folded into its card, with the agent at
// work since. They go at the end, above the composer, whoever asked; once
// answered they go back in place. A Home agent's requests to mark issues
// Done stay in place, as it goes on without an answer: a bar above the
// composer has those still open (components/DoneAsk.tsx).
// No imports but types: scripts/timeline-check.mjs loads it on its own.
import type { Item } from './types'

/** An approval or question no one has answered yet. */
export const openAsk = (it: Item) => (it.kind === 'approval' || it.kind === 'question') && it.ask?.state === 'pending'

/** A Home agent's request to mark issues Done no one has answered yet. */
const openDoneAsk = (it: Item) => it.kind === 'done_ask' && it.doneAsk?.state === 'pending'

/** Those requests, oldest first: what the bar above the composer has. was:
 *  the ones it had, given back as they are while nothing about them changed
 *  (the items change with every word the agent writes). */
export function openDoneAsks(items: Item[], was: Item[] = []): Item[] {
  const now = items.filter(openDoneAsk)
  return same(now, was) ? was : now
}

/** What the page has of a conversation: its items from number start on.
 *  Before them (the first `early` ones) come those from further back that
 *  were still open as it was opened: the messages around them aren't here. */
export interface Loaded {
  items: Item[]
  start: number
  early: number
}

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

const same = (a: Item[], b: Item[]) => a.length === b.length && a.every((it, i) => it === b[i])

/** early: as in Loaded. Those aren't in the timeline itself, answered or
 *  not, until the messages around them are. was: the tree before the items
 *  changed, whose lists are given back as they are while nothing in them
 *  changed (the items change with every word the agent writes; what shows
 *  one of these lists needn't be drawn again for that). */
export function arrange(items: Item[], early = 0, was?: Tree): Tree {
  const byId = new Map(items.map((it) => [it.id, it]))
  const top: Item[] = []
  const kids = new Map<string, Item[]>()
  const asks: Item[] = []
  const asking = new Set<string>()
  for (const [i, it] of items.entries()) {
    if (openAsk(it)) {
      asks.push(it)
      for (const a of ancestors(it, byId)) asking.add(a.id)
    } else if (i < early) {
      continue
    } else if (nests(it, byId)) {
      let k = kids.get(it.parent!)
      if (!k) kids.set(it.parent!, (k = []))
      k.push(it)
    } else top.push(it)
  }
  if (was) {
    for (const [id, l] of kids) {
      const w = was.kids.get(id)
      if (w && same(w, l)) kids.set(id, w)
    }
  }
  return { top, kids, asks: was && same(was.asks, asks) ? was.asks : asks, asking }
}

/** What the page has once the server sends the latest items again (snap),
 *  as it does when the connection was lost: the earlier ones already on the
 *  page (cur) stay above them, so that what one reads doesn't go or move.
 *  stale: the first of those that wasn't finished, whose state now the
 *  snapshot doesn't say. Null when they don't join up (more happened
 *  meanwhile than a snapshot holds). */
export function rejoin(cur: Loaded, snap: Loaded): (Loaded & { stale?: string }) | null {
  if (cur.start >= snap.start) return null
  // (A server from before `early` sends open requests first all the same.)
  const first = snap.items.slice(snap.early).find((it) => !openAsk(it))
  const at = first ? cur.items.findIndex((it) => it.id === first.id) : -1
  if (at <= cur.early) return null
  const fresh = new Map(snap.items.map((it) => [it.id, it]))
  const kept = cur.items.slice(cur.early, at)
  const have = new Set(kept.map((it) => it.id))
  // (Those from further back than the page that aren't in the snapshot have
  // been answered meanwhile.)
  const early = snap.items.slice(0, snap.early).filter((it) => !have.has(it.id))
  return {
    items: [...early, ...kept.map((it) => fresh.get(it.id) ?? it), ...snap.items.slice(snap.early).filter((it) => !have.has(it.id))],
    start: cur.start,
    early: early.length,
    stale: kept.find((it) => !fresh.has(it.id) && !settled(it))?.id,
  }
}

/** What the page has once earlier messages come (older, from number start
 *  on). A request from further back that is among them goes in its place,
 *  as the page has it: it may have been answered since they were asked for. */
export function prepend(cur: Loaded, older: Item[], start: number): Loaded {
  const now = new Map(cur.items.map((it) => [it.id, it]))
  const came = new Set(older.map((it) => it.id))
  const early = cur.items.slice(0, cur.early).filter((it) => !came.has(it.id))
  return {
    items: [...early, ...older.map((it) => now.get(it.id) ?? it), ...cur.items.slice(cur.early).filter((it) => !came.has(it.id))],
    start,
    early: early.length,
  }
}

/** What stays of a conversation I leave: its latest n items, as the server
 *  sends them when it is opened, with the requests from further back that are
 *  still open before them. */
export function lastOf(cur: Loaded, n: number): Loaded {
  const cut = cur.items.length - n
  if (cut <= cur.early) return cur
  const open = cur.items.slice(0, cut).filter((it) => openAsk(it) || openDoneAsk(it))
  return { items: [...open, ...cur.items.slice(cut)], start: cur.start + cut - cur.early, early: open.length }
}

/** Whether an item won't change by itself any more. */
export const settled = (it: Item) => !!it.done && it.tool?.status !== 'running' && it.ask?.state !== 'pending' && !openDoneAsk(it)
