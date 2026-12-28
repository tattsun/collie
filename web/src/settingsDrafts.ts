// What is typed into Settings and isn't saved yet, by the setting it is for.
// It stays when its row is closed, another one is opened, or the page is
// left for another one of Collie's, and is there again on coming back: the
// row, and its topic in the list, say so (SettingRow.tsx, Settings.tsx).
// Leaving Collie itself asks first, as with a file being edited (Files.tsx).
// Kept in this page only, never stored: it may be a secret. But for the long
// text among them (STORED), which is none: a phone ends pages in the
// background, and what was written there is there again.
import { signal } from '@preact/signals'

const drafts = signal<ReadonlyMap<string, unknown>>(new Map())

/** The drafts this browser keeps, for whoever typed them, until they are
 *  saved or undone, or somebody signs out or in. */
const STORED = ['behavior/instructions']
const STORE = 'collie.settings.drafts'
let owner = ''
let stored = false // by this page, or read by it
const forget = () => {
  stored = false
  try {
    localStorage.removeItem(STORE)
  } catch {
    /* there is none */
  }
}

const guard = (e: Event) => e.preventDefault()
function put(next: Map<string, unknown>) {
  if (next.size) addEventListener('beforeunload', guard)
  else removeEventListener('beforeunload', guard)
  drafts.value = next
  const kept = STORED.filter((k) => next.has(k)).map((k) => [k, next.get(k)])
  if (!kept.length || !owner) return void (stored && forget())
  stored = true
  try {
    localStorage.setItem(STORE, JSON.stringify({ uid: owner, drafts: Object.fromEntries(kept) }))
  } catch {
    /* full, or not allowed: in this page only */
  }
}

/** This person is signed in. Whoever it was before: what they typed is not
 *  this one's to see. */
export function draftsOf(uid: string) {
  if (uid === owner) return
  let mine: [string, unknown][] = []
  try {
    const x = JSON.parse(localStorage.getItem(STORE) || 'null')
    if (uid && x?.uid === uid) mine = Object.entries(x.drafts || {}).filter(([k]) => STORED.includes(k))
    if (x && !mine.length) forget()
  } catch {
    /* none */
  }
  owner = uid
  if (mine.length || drafts.peek().size) put(new Map(mine))
}

export interface Draft<T> {
  /** What the field shows: what is typed, or else what is saved. */
  value: T
  set: (v: T) => void
  /** Something is typed that isn't saved. */
  dirty: boolean
  /** Back to what is saved. */
  drop: () => void
  /** It has been saved as this. What was typed since then stays. */
  done: (v: T) => void
}

export const same = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b)

/** The draft of a setting, by its key: "<topic>/<setting>", with more parts
 *  where there is more than one text in it. saved is what
 *  the server has; typed back to that, there is no draft. */
export function draftOf<T>(key: string, saved: T): Draft<T> {
  const now = drafts.value
  const dirty = now.has(key) && !same(now.get(key), saved)
  const drop = () => {
    if (!drafts.peek().has(key)) return
    const next = new Map(drafts.peek())
    next.delete(key)
    put(next)
  }
  // (Saved elsewhere just as it is typed here: nothing is left to save. Not
  // while a screen that shows it is being drawn.)
  if (now.has(key) && !dirty) queueMicrotask(() => same(drafts.peek().get(key), saved) && drop())
  return {
    value: dirty ? (now.get(key) as T) : saved,
    set: (v) => (same(v, saved) ? drop() : put(new Map(drafts.peek()).set(key, v))),
    dirty,
    drop,
    done: (v) => {
      if (same(drafts.peek().get(key), v)) drop()
    },
  }
}

export interface DraftOver<T> extends Draft<T> {
  /** What it was typed over: the server gets it too. */
  was: T
  /** That isn't what is saved any more: another device changed it. */
  changed: boolean
  /** It has been saved as v, and is kept as now. */
  done: (v: T, now?: T) => void
  /** What is saved has become now by something else done on this page: what
   *  is typed goes on from that, with the same done to it. */
  over: (now: T, same: (v: T) => T) => void
}

/** A draft, as draftOf's, of what may be changed on another device
 *  meanwhile: nothing is saved over without a word. */
export function draftOver<T>(key: string, saved: T): DraftOver<T> {
  const d = draftOf(key, { v: saved, was: saved })
  const { v, was } = d.value
  const dirty = d.dirty && !same(v, saved)
  // (Saved there just as it is typed here.)
  if (d.dirty && !dirty) queueMicrotask(() => same((drafts.peek().get(key) as { v: T } | undefined)?.v, v) && d.drop())
  return {
    value: v,
    was: dirty ? was : saved,
    set: (x) => (same(x, was) && same(was, saved) ? d.drop() : d.set({ v: x, was: d.dirty ? was : saved })),
    dirty,
    drop: d.drop,
    done: (x, now = x) => {
      const typed = drafts.peek().get(key) as { v: T; was: T } | undefined
      if (!typed) return
      if (same(typed.v, x)) d.drop()
      // (Typed since then: over what is saved now.)
      else put(new Map(drafts.peek()).set(key, { v: typed.v, was: now }))
    },
    over: (now, f) => {
      const typed = drafts.peek().get(key) as { v: T; was: T } | undefined
      if (!typed) return
      const x = f(typed.v)
      if (same(x, now)) d.drop()
      else put(new Map(drafts.peek()).set(key, { v: x, was: now }))
    },
    changed: dirty && !same(was, saved),
  }
}

const isOf = (key: string, of?: string) => !of || key === of || key.startsWith(of + '/')

/** Whether something of this topic, or of this setting, isn't saved; or
 *  without one anything. */
export const hasDraft = (of?: string) => [...drafts.value.keys()].some((k) => isOf(k, of))

/** What it was typed for is gone. Without `of` all of it: somebody else has
 *  signed in, or I am signing out. */
export function dropDrafts(of?: string) {
  put(new Map([...drafts.peek()].filter(([k]) => !isOf(k, of))))
  if (!of) forget() // (another tab's too)
}

/** The keys of the drafts of this setting. */
export const draftKeys = (of: string) => [...drafts.value.keys()].filter((k) => isOf(k, of))
