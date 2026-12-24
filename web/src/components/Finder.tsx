import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import { t } from '../i18n'
import { cls, isTouch } from '../util'
import { highlightParts } from '../fuzzy'
import { hitsIn } from '../modelSearch'
import { IBack, IChevron, ISearch, IX } from './icons'

// Choosing one of maybe thousands by typing: a dialog with a box to type in
// and the list under it, over the whole screen on a phone. What the rows are
// for what is typed is the caller's (ModelPicker.tsx, ProviderPicker.tsx).

export interface FinderRow {
  key: string
  /** A heading: not to be chosen. */
  head?: string
  content?: ComponentChildren
  /** A group that folds, and whether it is open. */
  open?: boolean
  /** In a group that folds. */
  inner?: boolean
  /** The one chosen now. */
  on?: boolean
  act?: () => void
}

/** How many rows are drawn at first, and more each time the end comes near. */
const DRAWN = 80

/** Text with the words typed highlighted. */
export function Found({ text, q }: { text: string; q: string }) {
  const at = q.trim() ? hitsIn(text, q) : []
  if (!at.length) return <>{text}</>
  return (
    <>
      {highlightParts(text, at).map((p, i) => (p.hit ? <mark key={i} class="fz-hit">{p.text}</mark> : <span key={i}>{p.text}</span>))}
    </>
  )
}

export function Finder(p: {
  label: string
  placeholder: string
  q: string
  onQ: (q: string) => void
  rows: FinderRow[]
  /** The row it opens at. */
  start?: string
  /** In place of the list when there are no rows. */
  none?: ComponentChildren
  /** Under the list, always in sight. */
  foot?: ComponentChildren
  onClose: () => void
}) {
  const [active, setActive] = useState(p.start || '')
  const [drawn, setDrawn] = useState(DRAWN)
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const more = useRef<HTMLDivElement>(null)
  // Whether the keys moved to the row (then it is brought into view).
  const moved = useRef(true)
  const uid = useId()

  const ids = useMemo(() => new Map(p.rows.map((r, i) => [r.key, i])), [p.rows])
  const first = p.rows.find((r) => r.act)?.key || ''
  const at = ids.has(active) ? active : first
  const atRow = ids.get(at) ?? -1

  // Over everything, with the keys kept in it; closing gives them back.
  useLayoutEffect(() => {
    const d = dialog.current!
    d.showModal()
    if (isTouch) d.focus()
    else input.current?.focus()
    return () => d.close()
  }, [])

  // On a phone it takes the room the keyboard leaves.
  useEffect(() => {
    const vv = window.visualViewport
    if (!vv || !isTouch) return
    const fit = () => {
      dialog.current?.style.setProperty('--finder-h', vv.height + 'px')
      dialog.current?.style.setProperty('--finder-top', vv.offsetTop + 'px')
    }
    fit()
    vv.addEventListener('resize', fit)
    vv.addEventListener('scroll', fit)
    return () => {
      vv.removeEventListener('resize', fit)
      vv.removeEventListener('scroll', fit)
    }
  }, [])

  // Typed: from the top, the best one ready for Enter.
  const typed = useRef(p.q)
  useLayoutEffect(() => {
    if (typed.current === p.q) return
    typed.current = p.q
    setActive('')
    setDrawn(DRAWN)
    list.current?.scrollTo(0, 0)
  }, [p.q])

  useLayoutEffect(() => {
    if (atRow >= drawn) return setDrawn(atRow + DRAWN)
    if (!moved.current) return
    moved.current = false
    document.getElementById(`${uid}-${atRow}`)?.scrollIntoView({ block: 'nearest' })
  }, [at, atRow, drawn])

  const rest = p.rows.length > drawn
  useEffect(() => {
    if (!rest || !more.current) return
    const o = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && setDrawn((n) => n + DRAWN), { root: list.current, rootMargin: '600px' })
    o.observe(more.current)
    return () => o.disconnect()
  }, [rest, drawn])

  const go = (from: number, step: number) => {
    let last = -1
    for (let i = from; i >= 0 && i < p.rows.length; i += step > 0 ? 1 : -1) {
      if (!p.rows[i].act) continue
      last = i
      if ((step -= Math.sign(step)) === 0) break
    }
    if (last < 0) return
    moved.current = true
    setActive(p.rows[last].key)
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.isComposing) return
    const row = p.rows[atRow]
    switch (e.key) {
      case 'ArrowDown':
        go(atRow + 1, 1)
        break
      case 'ArrowUp':
        go(atRow - 1, -1)
        break
      case 'PageDown':
        go(atRow + 1, 8)
        break
      case 'PageUp':
        go(atRow - 1, -8)
        break
      case 'Home':
      case 'End':
        if (p.q) return // (moves in the text)
        if (e.key === 'Home') go(0, 1)
        else go(p.rows.length - 1, -1)
        break
      case 'ArrowRight':
        if (p.q || row?.open !== false) return
        row.act?.()
        break
      case 'ArrowLeft': {
        if (p.q || !row) return
        if (row.open) row.act?.()
        else if (row.inner) {
          let i = atRow
          while (i >= 0 && p.rows[i].open === undefined) i--
          if (i < 0) return
          moved.current = true
          setActive(p.rows[i].key)
        } else return
        break
      }
      case 'Enter':
        row?.act?.()
        break
      default:
        return
    }
    e.preventDefault()
  }

  return (
    <dialog
      ref={dialog}
      class="finder"
      aria-label={p.label}
      tabIndex={-1}
      onCancel={(e) => {
        e.preventDefault()
        p.onClose()
      }}
      onKeyDown={(e) => {
        // (Not also the dialog this one is opened from.)
        if (e.key === 'Escape') e.stopPropagation()
      }}
      onPointerDown={(e) => e.target === dialog.current && p.onClose()}
    >
      <div class="finder-in">
        <div class="pick-search finder-search">
          <button type="button" class="icon-btn finder-back" aria-label={t('Close')} onClick={p.onClose}>
            <IBack size={18} />
          </button>
          <ISearch size={15} />
          <input
            ref={input}
            class="pick-input"
            type="text"
            role="combobox"
            aria-expanded="true"
            aria-haspopup="tree"
            aria-controls={uid + '-list'}
            aria-autocomplete="list"
            aria-activedescendant={atRow >= 0 ? `${uid}-${atRow}` : undefined}
            aria-label={p.placeholder}
            placeholder={p.placeholder}
            autocomplete="off"
            autocapitalize="off"
            autocorrect="off"
            spellcheck={false}
            enterkeyhint="go"
            value={p.q}
            onInput={(e) => p.onQ((e.target as HTMLInputElement).value)}
            onKeyDown={onKey}
          />
          {p.q && (
            <button
              type="button"
              class="icon-btn"
              aria-label={t('Clear the search')}
              onClick={() => {
                p.onQ('')
                input.current?.focus()
              }}
            >
              <IX size={14} />
            </button>
          )}
        </div>
        <div class="finder-list" role="tree" id={uid + '-list'} aria-label={p.label} ref={list}>
          {p.rows.slice(0, drawn).map((r, i) =>
            r.head !== undefined ? (
              <div key={r.key} class="pick-h" role="presentation">
                {r.head}
              </div>
            ) : (
              <div
                key={r.key}
                id={`${uid}-${i}`}
                role="treeitem"
                aria-level={r.inner ? 2 : 1}
                aria-expanded={r.open}
                aria-selected={r.open === undefined ? !!r.on : undefined}
                class={cls('finder-row', r.open !== undefined && 'group', r.inner && 'inner', r.key === at && 'active', r.on && 'on')}
                onMouseDown={(e) => e.preventDefault()}
                onMouseMove={() => r.key !== at && setActive(r.key)}
                onClick={() => {
                  setActive(r.key)
                  r.act?.()
                }}
              >
                {r.open !== undefined && <IChevron size={13} class={cls('finder-fold', r.open && 'open')} />}
                {r.content}
              </div>
            ),
          )}
          {rest && <div ref={more} class="finder-more" />}
          {!p.rows.length && <div class="pick-none dim">{p.none}</div>}
        </div>
        {p.foot && <div class="finder-foot">{p.foot}</div>}
      </div>
    </dialog>
  )
}
