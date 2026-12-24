// What is typed in a session's message box and not sent yet: a draft of this
// browser's. It is kept here and not in the box, which comes and goes with
// the chat's tab, the session and the page.
import { signal, type Signal } from '@preact/signals'
import type { Item } from './types'

const PREFIX = 'collie.draft.'
const drafts = new Map<string, Signal<string>>()

function read(sid: string): string {
  try {
    return localStorage.getItem(PREFIX + sid) || ''
  } catch {
    return ''
  }
}

export function draft(sid: string): Signal<string> {
  let s = drafts.get(sid)
  if (!s) drafts.set(sid, (s = signal(read(sid))))
  return s
}

/** Saved at once, at every key: another tab or session, a reload, or a phone
 *  that stops the page in the background may come right after the last one. */
export function setDraft(sid: string, text: string) {
  draft(sid).value = text
  try {
    if (text) localStorage.setItem(PREFIX + sid, text)
    else localStorage.removeItem(PREFIX + sid)
  } catch {
    /* full, or not allowed: in memory only */
  }
}

// Typed or sent in another tab of the browser: the same here.
addEventListener('storage', (e) => {
  const s = e.key?.startsWith(PREFIX) && drafts.get(e.key.slice(PREFIX.length))
  if (s) s.value = e.newValue || ''
})

/** Puts a message that couldn't be sent back, above what was typed since. */
export function putBack(sid: string, text: string) {
  setDraft(sid, [text, draft(sid).peek()].filter((x) => x.trim()).join('\n\n'))
}

/** A message whose answer never came. It may have arrived all the same: a
 *  phone drops the connections of a page in the background, and a page that
 *  is left gives up those it still waits for, while it goes on for a while. */
export interface Unanswered {
  /** as it was sent, and what of it was in the box */
  message: string
  text: string
  /** the session's time then: the same may have been said before */
  since: number
  /** what else went with it: comments on the changes, what it replies to,
   *  and attachments' ids */
  notes: { id: string; text: string }[]
  replies?: { item: string; quote: string }[]
  atts: (string | undefined)[]
}

export function arrived(u: Pick<Unanswered, 'message' | 'since'>, items: Item[]): boolean {
  return items.some((it) => it.kind === 'user' && !it.via && it.ts > u.since && (it.text || '').trimEnd() === u.message.trimEnd())
}

// Such a message is back in the box; this page or the next takes it out
// again when it turns up in the chat (see Composer).
const UNANSWERED = 'collie.unanswered.'

export function unanswered(sid: string): Unanswered | null {
  try {
    return JSON.parse(localStorage.getItem(UNANSWERED + sid) || 'null')
  } catch {
    return null
  }
}

export function setUnanswered(sid: string, u: Unanswered | null) {
  try {
    if (u) localStorage.setItem(UNANSWERED + sid, JSON.stringify(u))
    else localStorage.removeItem(UNANSWERED + sid)
  } catch {
    /* as with the drafts */
  }
}

/** Takes a message that was put back out again, unless it was changed. */
export function takeOut(sid: string, text: string) {
  const now = draft(sid).peek()
  if (now === text) setDraft(sid, '')
  else if (text && now.startsWith(text + '\n\n')) setDraft(sid, now.slice(text.length + 2))
}
