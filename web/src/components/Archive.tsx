// Archiving a session straight from a list: swipe a row left on a phone,
// or press the button that shows on a hovered (or keyboard-focused) row.
import type { ComponentChildren } from 'preact'
import { signal } from '@preact/signals'
import { useEffect, useRef, useState } from 'preact/hooks'
import type { Session } from '../types'
import { api } from '../api'
import { mine, sessionById, sessions, toast, toastError } from '../store'
import { t } from '../i18n'
import { cls, installed } from '../util'
import { IArchive, IUnarchive } from './icons'

/** Whether the server lets me archive s: only the person who started it
 *  (other people's sessions are view-only). */
export function canArchive(s: Session): boolean {
  return mine(s)
}

function setLocal(id: string, archived: boolean) {
  sessions.value = sessions.value.map((x) => (x.id === id ? { ...x, archived } : x))
}

/** Archives a session (or brings it back) right away; the toast can undo it. */
export async function setArchived(s: Session, archived: boolean, undoable = true): Promise<boolean> {
  setLocal(s.id, archived)
  try {
    await api('PATCH', `/api/sessions/${s.id}`, { archived })
  } catch (e) {
    setLocal(s.id, !archived)
    toastError(e)
    return false
  }
  if (!undoable) return true
  // Archiving only tidies the list: an agent at work carries on.
  const busy = s.status === 'running' || s.status === 'starting' || !!s.tasks?.length
  const detail = !archived
    ? undefined
    : s.status === 'waiting'
      ? t('Archiving doesn’t stop its agent: it still waits for you.')
      : busy
        ? t('Archiving doesn’t stop its agent: it keeps working.')
        : undefined
  toast(archived ? t('Archived “{title}”', { title: s.title }) : t('Unarchived “{title}”', { title: s.title }), 'info', {
    detail,
    ms: 6000,
    action: { label: t('Undo'), run: () => void setArchived(s, !archived, false) },
  })
  return true
}

const ACT = 104 // width of the button a swipe uncovers
const FULL = 0.5 // swiping past this share of the row archives on release
const SLOP = 10
// In a browser tab, touches starting this close to a side of the screen
// are left to the browser: Safari's back and forward swipes start there.
// The Home Screen app has no such swipes, and a thumb often starts there.
const EDGE = 24

/** The row swiped open, showing its button (one at a time). */
const openRow = signal<object | null>(null)
/** Until when a tap on a row only closes the row that was open. */
let swallowUntil = 0

const SLIDE = 200 // ms a swiped row takes to slide away
const CLOSE = 200 // ms the rows below then take to close up (.sw.closing)
const SETTLE = 300 // ms they are safe from a stray press after that

/** A row that leaves brings others under the finger or pointer, which may
 *  press again (a double click). For ms, a press on a row, or on the button
 *  under the list, does nothing. */
function holdRows(ms: number) {
  const hold = (e: MouseEvent) => {
    // (detail is 0 from the keyboard: its focus doesn't move with the rows.)
    if (!e.detail || !(e.target as Element).closest?.('.sw, .srow, .lrow, .prow-card, .list-foot')) return
    e.preventDefault()
    e.stopPropagation()
  }
  document.addEventListener('click', hold, true)
  setTimeout(() => document.removeEventListener('click', hold, true), ms)
}

/** Wraps a session's row (its link) with the archive actions. keep: the
 *  row stays where it is once archived (the sidebar, showing archived ones). */
export function Archivable({ s, card, keep, children }: { s: Session; card?: boolean; keep?: boolean; children: ComponentChildren }) {
  const token = useRef({}).current
  const wrap = useRef<HTMLDivElement>(null)
  const g = useRef<{ id: number; x: number; y: number; base: number; h: boolean; cur: number } | null>(null)
  const quietUntil = useRef(0) // the click a swipe may still fire is not a tap
  const pending = useRef(false) // a double click archives once, not back and forth
  const [drag, setDrag] = useState<number | null>(null)
  const [leaving, setLeaving] = useState(false) // slides away, or has
  const [closing, setClosing] = useState(false) // the rows below take its place
  const [swiped, setSwiped] = useState(false) // at least once: there is something under it
  const open = openRow.value === token

  useEffect(() => {
    if (!open) return
    // A touch elsewhere closes the row; on another row it does only that.
    const outside = (e: PointerEvent) => {
      if (wrap.current?.contains(e.target as Node)) return
      openRow.value = null
      if ((e.target as Element).closest?.('.sw')) swallowUntil = Date.now() + 600
    }
    document.addEventListener('pointerdown', outside, true)
    return () => document.removeEventListener('pointerdown', outside, true)
  }, [open])
  useEffect(
    () => () => {
      if (openRow.value === token) openRow.value = null
    },
    [],
  )

  if (!canArchive(s)) return <>{children}</>

  const width = () => wrap.current?.offsetWidth || 0
  // Where the keyboard focus goes once this row is gone: to the next row's
  // link or, after the last row, to the button under the list.
  const neighbour = () => {
    const el = wrap.current
    const list = el?.parentElement
    const rows = list ? [...list.querySelectorAll<HTMLElement>(':scope > .sw')] : []
    const i = el ? rows.indexOf(el) : -1
    const next = (rows[i + 1] || rows[i - 1])?.querySelector<HTMLElement>('a')
    return () => next || list?.parentElement?.querySelector<HTMLElement>('.list-foot button, .sw a')
  }
  const run = (keyboard: boolean) => {
    if (pending.current) return
    pending.current = true
    const next = keyboard ? neighbour() : null
    if (openRow.value === token) openRow.value = null
    const cur = sessionById.value.get(s.id) || s
    setArchived(cur, !s.archived).then(() => {
      pending.current = false
      if (!wrap.current?.isConnected) next?.()?.focus()
    })
    // (The list has changed by now: a row still in it is back in view.)
    setLeaving(false)
    setClosing(false)
  }
  // From a swipe or a pointer: unless the row stays where it is, it goes
  // first (a swiped one slides away), then the rows below close up. Not
  // when it is unarchived: it goes further up, and those below stay put.
  const commit = (swiped: boolean) => {
    if (leaving || closing || pending.current) return
    if (openRow.value === token) openRow.value = null
    if (keep) return run(false)
    const slide = swiped ? SLIDE : 0
    const close = s.archived ? 0 : CLOSE
    holdRows(slide + close + SETTLE)
    if (swiped) setLeaving(true)
    if (close) setTimeout(() => setClosing(true), slide)
    setTimeout(() => run(false), slide + close)
  }

  const down = (e: PointerEvent) => {
    if (e.pointerType === 'mouse' || !e.isPrimary || leaving || closing) return
    if ((e.clientX < EDGE || e.clientX > innerWidth - EDGE) && !installed()) return
    g.current = { id: e.pointerId, x: e.clientX, y: e.clientY, base: open ? -ACT : 0, h: false, cur: 0 }
  }
  const move = (e: PointerEvent) => {
    const d = g.current
    if (!d || e.pointerId !== d.id) return
    const dx = e.clientX - d.x
    const dy = e.clientY - d.y
    if (!d.h) {
      if (Math.abs(dx) < SLOP && Math.abs(dy) < SLOP) return
      // A scroll, or a right swipe on a closed row: not ours.
      if (Math.abs(dy) >= Math.abs(dx) || (dx > 0 && !d.base)) {
        g.current = null
        return
      }
      d.h = true
      setSwiped(true)
      ;(e.currentTarget as Element).setPointerCapture?.(e.pointerId)
      if (openRow.value && openRow.value !== token) openRow.value = null
    }
    d.cur = Math.max(-width(), Math.min(0, d.base + dx))
    setDrag(d.cur)
  }
  const up = (e: PointerEvent) => {
    const d = g.current
    if (!d || e.pointerId !== d.id) return
    g.current = null
    if (!d.h) return
    quietUntil.current = Date.now() + 400
    setDrag(null)
    if (e.type === 'pointercancel') return
    if (d.cur < -width() * FULL) commit(true)
    else if (d.cur < -ACT / 2) openRow.value = token
    else if (open) openRow.value = null
  }
  const click = (e: MouseEvent) => {
    if ((e.target as Element).closest('.sw-btn')) return
    const now = Date.now()
    if (open || now < quietUntil.current || now < swallowUntil) {
      e.preventDefault()
      e.stopPropagation()
      swallowUntil = 0
      if (open) openRow.value = null
    }
  }

  const offset = drag ?? (open ? -ACT : 0)
  const armed = leaving || (drag !== null && drag < -width() * FULL)
  const label = s.archived ? t('Unarchive') : t('Archive')
  const Icon = s.archived ? IUnarchive : IArchive
  return (
    <div ref={wrap} class={cls('sw', card && 'card-sw', drag !== null && 'dragging', (leaving || offset < 0) && 'swiped', closing && 'closing')}>
      {/* The touch twin of .sw-btn, which is the one for keyboards and screen
          readers. (Once there is a finger for it: long lists have many rows.) */}
      {swiped && (
        <div class={cls('sw-under', armed && 'armed')} aria-hidden="true">
          <button tabIndex={-1} class="sw-act" style={{ width: leaving ? '100%' : `${Math.max(ACT, -offset)}px` }} onClick={() => commit(true)}>
            <Icon size={18} />
            <span>{label}</span>
          </button>
        </div>
      )}
      <div
        class="sw-top"
        style={leaving ? { transform: 'translateX(-100%)' } : offset ? { transform: `translateX(${offset}px)` } : undefined}
        onPointerDown={down}
        onPointerMove={move}
        onPointerUp={up}
        onPointerCancel={up}
        onClickCapture={click}
      >
        {children}
        <button
          class="sw-btn"
          title={label}
          aria-label={s.archived ? t('Unarchive “{title}”', { title: s.title }) : t('Archive “{title}”', { title: s.title })}
          onClick={(e) => (e.detail === 0 ? run(true) : commit(false))}
        >
          <Icon size={15} />
        </button>
      </div>
    </div>
  )
}
