// Release notes (relnotes.ts): the card that says what's new when Collie
// has been updated, the page under Help where every version can be read,
// and the rows and dots that lead there. The card waits beneath the
// bedtime screen, which covers the whole app: that question comes first.
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { renderDoc } from '../docmd'
import { lang, t } from '../i18n'
import { allNotes, hasUnreadNotes, headlines, markNotesRead, NOTES_HASH, NOTES_PAGE, unreadNotes, type NotesView } from '../relnotes'
import { route } from '../store'
import { cls } from '../util'
import { docOptions } from './Help'
import { IChevron, IX, Spinner } from './icons'

/** The notes' own mark: sparkles, apart from Getting started's one. */
export function INotes({ size = 16 }: { size?: number }) {
  return (
    <svg class="icon" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M10 4l1.6 4.4L16 10l-4.4 1.6L10 16l-1.6-4.4L4 10l4.4-1.6z" />
      <path d="M18 14l.8 2.2L21 17l-2.2.8L18 20l-.8-2.2L15 17l2.2-.8zM18 2.5l.6 1.4 1.4.6-1.4.6-.6 1.4-.6-1.4-1.4-.6 1.4-.6z" />
    </svg>
  )
}

/** The anchor of a version's section, as GitHub makes it of its heading
 *  ("v0.7.68" → "v0768"), so that Home's links into the page lead there. */
export const versionAnchor = (v: string) => v.toLowerCase().replace(/[^\p{L}\p{N}_-]/gu, '')

/** "v0.7.66 – v0.7.68": the versions there are to read. */
function span(unread: string[]) {
  return unread.length > 1 ? `${unread[unread.length - 1]} – ${unread[0]}` : unread[0]
}

const onNotesPage = () => {
  const r = route.value
  return r.name === 'help' && (r.tab === 'releases' || r.tab === NOTES_PAGE)
}

/** What's new: on opening Collie after it has been updated, until I open
 *  the notes or put the card away (which counts as read as well). */
export function WhatsNewCard() {
  const v = unreadNotes.value
  if (!v || !v.unread.length || onNotesPage()) return null
  const items = v.notes.flatMap((n) => [...headlines(n.text), ...headlines(n.admin)])
  return (
    <div class="whatsnew" role="region" aria-label={t('What’s new in Collie')}>
      <a class="whatsnew-main" href={NOTES_HASH}>
        <span class="whatsnew-mark">
          <INotes size={18} />
        </span>
        <span class="whatsnew-text">
          <span class="whatsnew-title">
            <b>{t('What’s new in Collie')}</b> <span class="whatsnew-ver">{span(v.unread)}</span>
          </span>
          {items.length > 0 && <span class="whatsnew-items">{items.join(' · ')}</span>}
        </span>
        <IChevron size={16} />
      </a>
      <button type="button" class="icon-btn whatsnew-x" onClick={() => void markNotesRead(v.unread[0])} aria-label={t('Mark as read')} title={t('Mark as read')}>
        <IX size={15} />
      </button>
    </div>
  )
}

/** The way to the notes in a menu: More, Help's contents. */
export function NotesRow({ class: c }: { class: string }) {
  return (
    <a href={NOTES_HASH} class={c}>
      <INotes size={16} />
      <span class="srow-title">{t('Release notes')}</span>
      {hasUnreadNotes.value && <span class="pill notes-new">{t('Unread')}</span>}
      <IChevron size={15} />
    </a>
  )
}

/**
 * Every version's notes, newest first, those I hadn't read marked New.
 * Opening the page reads them: the card and the dots go, while the page
 * keeps its marks until it is left. section: a version's anchor to go to.
 */
export function ReleaseNotes({ section }: { section: string | null }) {
  const l = lang.value
  const [view, setView] = useState<NotesView | null>(null)
  const [err, setErr] = useState('')
  // What was new when the page opened (reading it doesn't change that).
  const fresh = useRef<Set<string> | null>(null)
  useEffect(() => {
    let live = true
    setErr('')
    allNotes()
      .then((v) => {
        if (!live) return
        fresh.current ??= new Set(v.unread)
        setView(v)
        if (v.unread.length) void markNotesRead(v.unread[0])
      })
      .catch((e) => live && setErr(e.message || String(e)))
    return () => {
      live = false
    }
  }, [l])
  const html = useMemo(
    () =>
      (view?.notes || []).map((n) => {
        const o = { ...docOptions(`releases/${n.version}.md`), toc: undefined }
        return { ...n, text: n.text ? renderDoc(n.text, o) : '', admin: n.admin ? renderDoc(n.admin, o) : '' }
      }),
    [view],
  )
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const root = ref.current
    const el = section && root?.querySelector(`[id="${CSS.escape(section)}"]`)
    if (el) el.scrollIntoView({ block: 'start' })
    else root?.closest('.page')?.scrollTo({ top: 0 })
  }, [html, section])
  if (err) return <p class="error">{err}</p>
  if (!view)
    return (
      <div class="center pad">
        <Spinner />
      </div>
    )
  return (
    <div ref={ref} class="md doc notes-page">
      <h1>{t('Release notes')}</h1>
      <p class="dim">{t('What changed in each version, newest first. When Collie has been updated, it says so the first time you open it.')}</p>
      {html.length === 0 && <p class="dim">{t('No release notes yet.')}</p>}
      {html.map((n) => {
        const isNew = fresh.current?.has(n.version)
        return (
          <section key={n.version} class={cls('notes-version', isNew && 'new')} lang={n.lang}>
            <h2 id={versionAnchor(n.version)}>
              {n.version}
              {isNew && <span class="pill notes-new">{t('New to you')}</span>}
            </h2>
            {n.text && <div dangerouslySetInnerHTML={{ __html: n.text }} />}
            {n.admin && (
              <>
                <h3 class="notes-admin">{t('For admins')}</h3>
                <div dangerouslySetInnerHTML={{ __html: n.admin }} />
              </>
            )}
          </section>
        )
      })}
    </div>
  )
}
