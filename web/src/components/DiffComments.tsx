// Comments on the lines of a session's changes, for its agent: written in
// the Changes tab, gathered in the message box of the chat, and sent with
// the message there (diffComments.ts has what they are and how they are
// sent). Until then they are drafts of this browser's, like the message
// box's text. Not the Comments tab's (Comments.tsx), which people write to
// each other and the agent doesn't get.
import { signal, type Signal } from '@preact/signals'
import { memo } from 'preact/compat'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import type { FileChange } from '../types'
import { go, toast, toastError } from '../store'
import { cls, isTouch } from '../util'
import { t } from '../i18n'
import { parseDiff, type DiffLine } from '../diff'
import { anchorAt, MAX_RANGE, placeOf, ready, rowsOf, settle, span, type DiffComment, type Line, type Row, type SentComment } from '../diffComments'
import { commentDraft } from './Comments'
import { IComment, IDown, IEdit, ITrash, IX } from './icons'

// ---------------------------------------------------------------- state

const PREFIX = 'collie.diffcomments.'
const lists = new Map<string, Signal<DiffComment[]>>()

function read(sid: string): DiffComment[] {
  try {
    const v = JSON.parse(localStorage.getItem(PREFIX + sid) || '[]')
    // (An empty box left open isn't worth opening again.)
    return Array.isArray(v) ? v.filter((c: DiffComment) => c.text || c.edit?.trim()) : []
  } catch {
    return []
  }
}

/** The session's comments that aren't sent yet, finished or not. */
export function diffComments(sid: string): Signal<DiffComment[]> {
  let s = lists.get(sid)
  if (!s) lists.set(sid, (s = signal(read(sid))))
  return s
}

// Sent or changed in another tab of the browser: the same here.
addEventListener('storage', (e) => {
  const s = e.key?.startsWith(PREFIX) && lists.get(e.key.slice(PREFIX.length))
  if (s) s.value = read(e.key!.slice(PREFIX.length))
})

let full = false
function keep(sid: string) {
  const v = diffComments(sid).peek()
  try {
    if (v.length) localStorage.setItem(PREFIX + sid, JSON.stringify(v))
    else localStorage.removeItem(PREFIX + sid)
    full = false
  } catch (e) {
    if (!full) toastError(e) // (once, not at every key)
    full = true
  }
}

function put(sid: string, list: DiffComment[]) {
  diffComments(sid).value = list
  keep(sid)
}

const change = (sid: string, id: string, to: (c: DiffComment) => DiffComment) => put(sid, diffComments(sid).peek().map((c) => (c.id === id ? to(c) : c)))

/** What is typed, kept as it is typed. Nothing is drawn again for it: the
 *  box shows its own text, and a diff may have thousands of lines. */
function typed(sid: string, id: string, text: string) {
  const c = diffComments(sid).peek().find((x) => x.id === id)
  if (c) c.edit = text
  keep(sid)
}

/** Says what was thrown away, and brings it back if asked. */
function undoable(sid: string, was: DiffComment, said: string) {
  const back = () => {
    const list = diffComments(sid).peek()
    put(sid, list.some((c) => c.id === was.id) ? list.map((c) => (c.id === was.id ? was : c)) : [...list, was])
  }
  toast(said, 'info', { ms: 6000, action: { label: t('Undo'), run: back } })
}

function remove(sid: string, c: DiffComment) {
  put(sid, diffComments(sid).peek().filter((x) => x.id !== c.id))
  undoable(sid, c, t('Comment deleted'))
}

/** Closes a comment's box without keeping what was typed in it. */
function cancel(sid: string, c: DiffComment) {
  const was = { ...c }
  if (c.text) change(sid, c.id, ({ edit, ...x }) => x)
  else put(sid, diffComments(sid).peek().filter((x) => x.id !== c.id))
  if (was.edit?.trim() && was.edit !== c.text) undoable(sid, was, t('What you wrote was discarded'))
}

const isWriting = (c: DiffComment) => c.edit !== undefined
/** Whether a comment is being written in the Changes tab. */
export const writing = (sid: string) => diffComments(sid).peek().some(isWriting)

/** The comments that go with the next message. */
export const toSend = (sid: string) => ready(diffComments(sid).value)

/** Takes away the comments that were sent (not one changed since). */
export function clearSent(sid: string, sent: Pick<DiffComment, 'id' | 'text'>[]) {
  put(sid, diffComments(sid).peek().filter((c) => isWriting(c) || !sent.some((x) => x.id === c.id && x.text === c.text)))
}

/** Moves the comments along to the diff about to be shown. */
export function settleComments(sid: string, files: FileChange[]) {
  const list = diffComments(sid).peek()
  if (!list.length) return
  const rows = new Map<string, Row[]>()
  for (const f of files) if (!rows.has(f.path) && !f.binary && list.some((c) => c.path === f.path)) rows.set(f.path, rowsOf(parseDiff(f.diff)))
  const now = settle(list, (p) => rows.get(p))
  if (now.some((c, i) => c !== list[i])) put(sid, now)
}

/** The box or range to focus once it is there, and the comment to show. */
let focusOn: { id: string; range?: boolean } | null = null
let showOn = ''

function start(sid: string, path: string, rows: Row[], a: number) {
  const list = diffComments(sid).peek()
  const open = list.find((c) => c.path === path && isWriting(c) && placeOf(c, rows)?.[1] === a)
  if (open) {
    document.querySelector<HTMLElement>(`[data-dc="${open.id}"] textarea`)?.focus()
    return
  }
  const c: DiffComment = { id: Math.random().toString(36).slice(2), path, ...anchorAt(rows, a, a), text: '', edit: '' }
  focusOn = { id: c.id }
  // A box with nothing in it yet moves here.
  put(sid, [...list.filter((x) => x.text || x.edit?.trim()), c])
}

/** Has a comment be about rows[a..b], or as many of them as it may. */
function setRange(sid: string, id: string, rows: Row[], a: number, b: number, range?: boolean) {
  focusOn = { id, range }
  const anchor = anchorAt(rows, a, Math.min(b, a + MAX_RANGE - 1))
  change(sid, id, ({ twin, ...c }) => ({ ...c, ...anchor }))
}

// ---------------------------------------------------------------- the Changes tab

/** "Line 12", "Lines 12–15"; removed ones have their old numbers. */
function where(lines: Line[]): string {
  const [from, to] = span(lines)
  const s = from === to ? t('Line {n}', { n: from }) : t('Lines {from}–{to}', { from, to })
  const del = lines.filter((l) => l.k === 'del').length
  return !del ? s : del === lines.length ? `${s} (${t('deleted')})` : t('{lines}, {n} deleted', { lines: s, n: del })
}

/** To the button of the line a comment was on, so that the keyboard goes on from there. */
function focusLine(from: Element, end?: number) {
  const file = from.closest('.cfile')
  const to = (end !== undefined && file?.querySelector<HTMLElement>(`.dl-add[data-i="${end}"]`)) || file?.querySelector<HTMLElement>('.row-btn')
  to?.focus({ preventScroll: true })
}

/** A comment under its lines: what it says, or the box it is written in.
 *  place: its rows; without one the diff doesn't show its lines. */
function Card({ sid, c, rows, place }: { sid: string; c: DiffComment; rows: Row[]; place?: [number, number] }) {
  const root = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLTextAreaElement>(null)
  const range = useRef<HTMLSelectElement>(null)
  const editing = isWriting(c)
  const [text, setText] = useState(c.edit ?? c.text)
  useLayoutEffect(() => setText(c.edit ?? c.text), [c])
  useLayoutEffect(() => {
    if (focusOn?.id === c.id) {
      const el = focusOn.range ? range.current : box.current
      focusOn = null
      el?.focus({ preventScroll: true })
      root.current?.scrollIntoView({ block: 'nearest' }) // (its buttons, too)
    }
    if (showOn === c.id) {
      showOn = ''
      root.current?.scrollIntoView({ block: 'center' })
      root.current?.classList.add('flash')
    }
  })
  const end = place && rows[place[1]].i
  const act = (fn: () => void) => () => {
    const el = root.current!
    fn()
    focusLine(el, end)
  }
  const on = where(c.lines)
  if (!editing) {
    return (
      <div class="dc" data-dc={c.id} ref={root} role="group" aria-label={t('Comment: {where}', { where: on })}>
        <div class="dc-body">
          {(c.lines.length > 1 || !place) && <div class="dc-where">{on}</div>}
          <div class="dc-text">{c.text}</div>
        </div>
        <button
          type="button"
          class="icon-btn"
          aria-label={t('Edit')}
          title={t('Edit')}
          onClick={() => {
            focusOn = { id: c.id }
            change(sid, c.id, (x) => ({ ...x, edit: x.text }))
          }}
        >
          <IEdit size={15} />
        </button>
        <button type="button" class="icon-btn" aria-label={t('Delete')} title={t('Delete')} onClick={act(() => remove(sid, c))}>
          <ITrash size={15} />
        </button>
      </div>
    )
  }
  const save = act(() => change(sid, c.id, ({ edit, ...x }) => ({ ...x, text: text.trim() })))
  const quit = act(() => cancel(sid, c))
  // The lines a range can end at: those after its first, in the same hunk.
  const ends = place ? rows.slice(place[0], place[0] + MAX_RANGE).filter((r) => r.h === rows[place[0]].h) : []
  return (
    <div class="dc edit" data-dc={c.id} ref={root} role="group" aria-label={t('Comment: {where}', { where: on })}>
      <div class="dc-where">
        <span>{on}</span>
        {place && ends.length > 1 && (
          // The phone's own picker, with the lines in it, under a short button.
          <span class="dc-range">
            {t('Select lines')} <IDown size={12} />
            <select
              ref={range}
              aria-label={t('Up to which line')}
              value={String(place[1] - place[0])}
              onChange={(e) => setRange(sid, c.id, rows, place[0], place[0] + Number((e.target as HTMLSelectElement).value), true)}
            >
              {ends.map((r, i) => (
                <option key={i} value={String(i)}>
                  {r.n} {r.k === 'add' ? '+' : r.k === 'del' ? '−' : ''} {r.t.trim().slice(0, 60)}
                </option>
              ))}
            </select>
          </span>
        )}
      </div>
      <textarea
        ref={box}
        class="input"
        rows={3}
        value={text}
        aria-label={t('Comment: {where}', { where: on })}
        placeholder={t('What should the agent do here?')}
        onInput={(e) => {
          const v = (e.target as HTMLTextAreaElement).value
          setText(v)
          typed(sid, c.id, v)
        }}
        onKeyDown={(e) => {
          // (229: Safari's Enter that ends a conversion comes after it.)
          if (e.isComposing || e.keyCode === 229) return
          if (e.key === 'Escape') {
            e.stopPropagation()
            quit()
          } else if (e.key === 'Enter' && !e.shiftKey && (!isTouch || e.metaKey || e.ctrlKey)) {
            e.preventDefault()
            if (text.trim()) save()
          }
        }}
      />
      <div class="dc-foot">
        <button type="button" class="btn small" onClick={quit}>
          {t('Cancel')}
        </button>
        <button type="button" class="btn small primary" disabled={!text.trim()} onClick={save}>
          {c.text ? t('Save') : t('Add comment')}
        </button>
      </div>
    </div>
  )
}

/** Lines as a comment quotes them. */
function Quoted({ lines, max = 6 }: { lines: Line[]; max?: number }) {
  const [all, setAll] = useState(false)
  const cut = !all && lines.length > max + 2
  return (
    <>
      <div class="diff flat dc-quote">
        {(cut ? lines.slice(0, max) : lines).map((l, i) => (
          <div key={i} class={'dl ' + l.k}>
            {(l.k === 'add' ? '+' : l.k === 'del' ? '-' : ' ') + l.t}
          </div>
        ))}
      </div>
      {cut && (
        <button type="button" class="btn small show-all" onClick={() => setAll(true)}>
          {t('Show all ({n} lines)', { n: lines.length })}
        </button>
      )}
    </>
  )
}

/** Comments whose lines the diff no longer has, kept with what those said. */
export function LostComments({ sid, list, path }: { sid: string; list: DiffComment[]; path?: boolean }) {
  return (
    <div class="dc-lost">
      <p class="small">{list.length === 1 ? t('This comment’s lines changed or are gone. It is still sent, with the lines as they were.') : t('These comments’ lines changed or are gone. They are still sent, with the lines as they were.')}</p>
      {list.map((c) => (
        <div key={c.id}>
          {path && <div class="mono small dc-path">{c.path}</div>}
          <Quoted lines={c.lines} />
          <Card sid={sid} c={c} rows={[]} />
        </div>
      ))}
    </div>
  )
}

type Placed = { c: DiffComment; place: [number, number] }

interface ChunkProps {
  sid: string
  lines: DiffLine[]
  rows: Row[]
  from: number
  to: number
  /** the comments that end in it, in order */
  cards: Placed[]
  /** the lines in it that comments are about ("12-14 20-20") */
  hit: string
}

/** Some of a diff's lines. A long diff is drawn in pieces, so that a
 *  comment only has the piece it is in drawn again. */
const Chunk = memo(
  function Chunk({ sid, lines, rows, from, to, cards, hit }: ChunkProps) {
    const kind = { add: t('added'), del: t('deleted'), ctx: t('unchanged') } as Record<string, string>
    const hits = hit.split(' ').map((x) => x.split('-').map(Number))
    return (
      <div>
        {lines.slice(from, to).flatMap((l, j) => {
          const i = from + j
          return [
            <div key={i} class={cls('dl', l.k, hits.some(([a, b]) => i >= a && i <= b) && 'hit')}>
              {l.n !== undefined && <button type="button" class="dl-add" data-i={i} tabIndex={i === rows[0].i ? 0 : -1} aria-label={t('Comment on line {n} ({kind})', { n: l.n, kind: kind[l.k] })} />}
              {l.t || ' '}
            </div>,
            ...cards.filter((x) => rows[x.place[1]].i === i).map((x) => <Card key={x.c.id} sid={sid} c={x.c} rows={rows} place={x.place} />),
          ]
        })}
      </div>
    )
  },
  (a, b) => a.lines === b.lines && a.rows === b.rows && a.from === b.from && a.to === b.to && a.hit === b.hit && a.cards.length === b.cards.length && a.cards.every((x, i) => x.c === b.cards[i].c),
)

const CHUNK = 100
/** Lines drawn at a time: more than a screen of them. The rest follow in
 *  steps, so that opening a long diff doesn't hold up the page. */
const STEP = 200
/** Lines shown until asked for more, and with each "Show more". */
const PAGE = 1500

/** A file's diff whose lines can be commented on. */
export function CommentLines({ sid, path, lines, rows, placed }: { sid: string; path: string; lines: DiffLine[]; rows: Row[]; placed: Placed[] }) {
  const [asked, setAsked] = useState(PAGE)
  const [drawn, setDrawn] = useState(STEP)
  // As far as the last comment, at least.
  const need = Math.max(0, ...placed.map((x) => rows[x.place[1]].i + 10))
  const all = Math.min(lines.length, Math.max(asked, need))
  const shown = Math.min(all, Math.max(drawn, need))
  useEffect(() => {
    if (shown >= all) return
    const next = setTimeout(() => setDrawn(shown + STEP))
    return () => clearTimeout(next)
  }, [shown, all])
  const root = useRef<HTMLDivElement>(null)
  const ranges = placed.map((x) => [rows[x.place[0]].i, rows[x.place[1]].i])
  const chunks = []
  for (let from = 0; from < shown; from += CHUNK) {
    const to = Math.min(from + CHUNK, shown)
    const hit = ranges.filter(([a, b]) => a < to && b >= from).map((r) => r.join('-'))
    chunks.push(<Chunk key={from} sid={sid} lines={lines} rows={rows} from={from} to={to} cards={placed.filter((_, i) => ranges[i][1] >= from && ranges[i][1] < to)} hit={hit.join(' ')} />)
  }
  const button = (e: Event) => (e.target as Element).closest<HTMLElement>('.dl-add')
  return (
    <>
      {/* One stop for Tab, whatever the diff's length: the arrows go from line to line. */}
      <div
        ref={root}
        class="diff flat cmt"
        role="group"
        aria-label={t('Lines of {path}. The up and down arrows move between them, Enter comments on one.', { path })}
        onClick={(e) => {
          const b = button(e)
          if (!b) return
          const a = rows.findIndex((r) => r.i === Number(b.dataset.i))
          // Shift: the open box is about all the lines up to here.
          const open = e.shiftKey && placed.find((x) => isWriting(x.c) && rows[x.place[0]].h === rows[a].h)
          if (open) setRange(sid, open.c.id, rows, Math.min(a, open.place[0]), Math.max(a, open.place[0]))
          else start(sid, path, rows, a)
        }}
        onMouseDown={(e) => e.shiftKey && button(e) && e.preventDefault() /* (it would select text) */}
        onFocusIn={(e) => {
          const b = button(e)
          if (!b || b.tabIndex === 0) return
          for (const x of root.current!.querySelectorAll<HTMLElement>('.dl-add[tabindex="0"]')) x.tabIndex = -1
          b.tabIndex = 0
        }}
        onKeyDown={(e) => {
          const step = { ArrowDown: 1, ArrowUp: -1, PageDown: 20, PageUp: -20, Home: -rows.length, End: rows.length }[e.key]
          const b = step && button(e)
          if (!step || !b || e.altKey || e.ctrlKey || e.metaKey) return
          e.preventDefault()
          let last = rows.length - 1
          while (last > 0 && rows[last].i >= shown) last--
          const to = Math.max(0, Math.min(last, rows.findIndex((r) => r.i === Number(b.dataset.i)) + step))
          root.current!.querySelector<HTMLElement>(`.dl-add[data-i="${rows[to].i}"]`)?.focus()
        }}
      >
        {chunks}
      </div>
      {all < lines.length && (
        <button type="button" class="btn small dc-more" onClick={() => setAsked(all + PAGE)}>
          {t('Show {n} more lines', { n: Math.min(PAGE, lines.length - all) })}
        </button>
      )}
    </>
  )
}

/** At the bottom of the Changes tab: that the diff has moved on while a
 *  comment is being written (it isn't pulled away from under it), and on
 *  to the chat, where the comments are sent. */
export function SendBar({ sid, stale, onShow }: { sid: string; stale: boolean; onShow: () => void }) {
  const n = toSend(sid).length
  return (
    <div class="dc-bar" role="status">
      {stale && (
        <div class="dc-stale">
          <span>{t('The changes have been updated.')}</span>
          <button type="button" class="btn small" onClick={onShow}>
            {t('Show')}
          </button>
        </div>
      )}
      {n > 0 && (
        <button
          type="button"
          class="btn primary dc-send"
          onClick={() => {
            if (commentDraft.value?.sid === sid) commentDraft.value = null // (the message box, not the comment box)
            go(`#/s/${sid}`, { replace: true })
            // Not on a phone: the keyboard would cover the chat.
            if (!isTouch) setTimeout(() => document.querySelector<HTMLTextAreaElement>('.composer-box textarea')?.focus(), 0)
          }}
        >
          <IComment size={15} /> {n === 1 ? t('1 comment: send it in the chat') : t('{n} comments: send them in the chat', { n })}
        </button>
      )}
    </div>
  )
}

// ---------------------------------------------------------------- the chat

const at = (path: string, [from, to]: [number, number]) => `${path}:${from}${to !== from ? `–${to}` : ''}`

/** In the message box: the comments that go with the message. */
export function CommentsToSend({ sid }: { sid: string }) {
  const list = toSend(sid)
  const half = diffComments(sid).value.filter((c) => isWriting(c) && (c.text || c.edit?.trim()))
  const show = (id: string) => {
    showOn = id
    go(`#/s/${sid}/changes`, { replace: true })
  }
  return (
    <>
      {list.length > 0 && (
        <details class="dc-chips" open={list.length <= 3}>
          <summary>
            <IComment size={13} />
            <span>{list.length === 1 ? t('1 comment on the changes') : t('{n} comments on the changes', { n: list.length })}</span>
            <IDown size={13} class="chev" />
          </summary>
          <ul>
            {list.map((c) => (
              <li key={c.id}>
                <button type="button" class="dc-chip" title={t('Show in Changes')} onClick={() => show(c.id)}>
                  <span class="mono">{at(c.path.replace(/^.*\//, ''), span(c.lines))}</span> <span>{c.text}</span>
                </button>
                <button type="button" class="icon-btn tiny" aria-label={t('Remove the comment on {where}', { where: at(c.path, span(c.lines)) })} title={t('Remove')} onClick={() => remove(sid, c)}>
                  <IX size={14} />
                </button>
              </li>
            ))}
          </ul>
        </details>
      )}
      {half.length > 0 && (
        <button type="button" class="dc-half" onClick={() => show(half[0].id)}>
          {half.length === 1 ? t('1 comment isn’t finished: it stays in Changes') : t('{n} comments aren’t finished: they stay in Changes', { n: half.length })}
        </button>
      )}
    </>
  )
}

/** In a message that was sent: the comments that went with it, below its
 *  text if it had any (below). */
export function SentComments({ list, below }: { list: SentComment[]; below: boolean }) {
  return (
    <ul class={cls('dc-sent', below && 'below')} aria-label={list.length === 1 ? t('1 comment on the changes') : t('{n} comments on the changes', { n: list.length })}>
      {list.map((c, i) => (
        <li key={i}>
          <div class="dc-path">
            <span class="mono">{at(c.path, [c.from, c.to])}</span> {c.gone && t('(its lines had changed)')}
          </div>
          <Quoted lines={c.lines} />
          <div class="dc-text">{c.text}</div>
        </li>
      ))}
    </ul>
  )
}
