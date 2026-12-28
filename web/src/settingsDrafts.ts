// What is typed into Settings and isn't saved yet, by the setting it is for.
// It stays when its row is closed, another one is opened, or the page is
// left for another one of Collie's, and is there again on coming back: the
// row, and its topic in the list, say so (SettingRow.tsx, Settings.tsx).
// Leaving Collie itself asks first, as with a file being edited (Files.tsx).
// Kept in this page only, never stored: it may be a secret.
import { signal } from '@preact/signals'

const drafts = signal<ReadonlyMap<string, unknown>>(new Map())

const guard = (e: Event) => e.preventDefault()
function put(next: Map<string, unknown>) {
  if (next.size) addEventListener('beforeunload', guard)
  else removeEventListener('beforeunload', guard)
  drafts.value = next
}

export interface Draft<T> {
  /** What the field shows: what is typed, or else what is saved. */
  value: T
  set: (v: T) => void
  /** Something is typed that isn't saved. */
  dirty: boolean
  /** Back to what is saved; also once it has been. */
  drop: () => void
}

const same = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b)

/** The draft of a setting, by its key: "<topic>/<setting>". saved is what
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
  }
}

/** Whether something of this topic isn't saved, or without one anything. */
export const hasDraft = (topic?: string) => [...drafts.value.keys()].some((k) => !topic || k.startsWith(topic + '/'))

/** Somebody else has signed in, or I am signing out. */
export const dropDrafts = () => put(new Map())
