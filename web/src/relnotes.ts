// The release notes I haven't read yet (internal/relnotes): the card on
// opening Collie and the dots on the way to the notes show while there
// are some. Who read what is kept on the server, so reading them on one
// device quiets the others too, the next time they look: when Collie is
// opened or comes back to the screen, and after the server was updated.
import { computed, effect, signal } from '@preact/signals'
import { api } from './api'
import { lang } from './i18n'
import { authed, me, version } from './store'

export interface NotesView {
  /** The version I read up to ('' none). */
  read: string
  /** The versions after it, newest first. */
  unread: string[]
  notes: VersionNotes[]
}
export interface VersionNotes {
  version: string
  /** The language they are in (the other one when not written in mine). */
  lang: string
  text?: string
  /** For admins only. */
  admin?: string
}

/** Help's page of the notes (Help.tsx shows it its own way). */
export const NOTES_PAGE = 'releases/README'
/** The address of the notes, as links put it. */
export const NOTES_HASH = '#/help/releases'

/** My unread notes, only those (null until known). */
export const unreadNotes = signal<NotesView | null>(null)
export const hasUnreadNotes = computed(() => (unreadNotes.value?.unread.length ?? 0) > 0)

/** Coming back to Collie after this long looks again. */
const AGAIN = 60_000
let loaded = 0
let loading: Promise<void> | null = null

function load() {
  if (loading) return loading
  loaded = Date.now()
  loading = api<NotesView>('GET', `/api/release-notes?unread=1&lang=${lang.peek()}`)
    .then((v) => {
      unreadNotes.value = v
    })
    .catch(() => {
      /* no notes to show: nothing is said */
    })
    .finally(() => {
      loading = null
    })
  return loading
}

/** Reads the notes, all of them, in my language. */
export function allNotes(): Promise<NotesView> {
  return api<NotesView>('GET', `/api/release-notes?lang=${lang.peek()}`)
}

/** I read the notes up to v: the card and the dots go, here and on my
 *  other devices. */
export async function markNotesRead(v: string) {
  unreadNotes.value = { read: v, unread: [], notes: [] }
  try {
    unreadNotes.value = await api<NotesView>('POST', `/api/release-notes/read?unread=1&lang=${lang.peek()}`, { version: v })
  } catch {
    void load()
  }
}

// Signed in, in my language, on the server's version (a new one after an
// update, when the page reconnects): look.
effect(() => {
  const on = authed.value === true && !!me.value
  version.value
  lang.value
  if (on) void load()
  else unreadNotes.value = null
})
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && authed.peek() === true && Date.now() - loaded >= AGAIN) void load()
  })
}

const plain = (s: string) =>
  s
    .replace(/\*\*|__|`/g, '')
    .replace(/\s+/g, ' ')
    .trim()

/** What a version's items are about: their bold leads ("**Bedtime
 *  mode**: …"), or the start of the items that have none. */
export function headlines(md: string | undefined): string[] {
  const out: string[] = []
  for (const line of (md || '').split('\n')) {
    const m = /^[-*] (.*)$/.exec(line)
    if (!m) continue
    const lead = /^\*\*(.+?)\*\*/.exec(m[1])
    const s = lead ? plain(lead[1]) : plain(m[1])
    out.push(s.length > 48 ? s.slice(0, 47).trimEnd() + '…' : s)
  }
  return out
}
