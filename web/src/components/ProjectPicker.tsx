import { useEffect, useId, useMemo, useRef, useState } from 'preact/hooks'
import type { Project } from '../types'
import { t } from '../i18n'
import { cls, isTouch } from '../util'
import { highlightParts, rank, type Match } from '../fuzzy'
import { IBox, IChevron, IFolder, IHome, IList, ILock, ISearch, IX } from './icons'
import { PaddockMark, paddockName } from './Paddocks'

// Choosing a project by typing part of its name (fuzzy, as in a file
// finder), in the new-session and schedule forms and the Sessions list's
// filter: a button showing the one chosen, and a list under it with a box to
// type in. In the forms, recently used projects come first.

/** One project (or Home) to choose. */
export interface PickItem {
  id: string
  /** What is shown, and matched against what is typed. */
  name: string
  /** The section it's under: '' for Home and the paddocks' Homes (first, no heading), else Personal or the group's name. */
  group: string
  /** all: a choice that isn't one project (the Sessions filter's "All projects"). */
  kind: 'home' | 'paddock-home' | 'project' | 'all'
  project?: Project
  disabled?: boolean
  /** Shown after the name ("cloning…"). */
  note?: string
}

// ---- recently used

const RECENT_KEY = 'collie.recentProjects'
const RECENT_MAX = 8

/** The projects I last started a session or a schedule in, most recent first (this device). */
export function recentProjects(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(RECENT_KEY) || '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, RECENT_MAX) : []
  } catch {
    return []
  }
}

/** Notes that a session or schedule was just started in the project. */
export function noteProjectUsed(id: string) {
  if (!id) return
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify([id, ...recentProjects().filter((x) => x !== id)].slice(0, RECENT_MAX)))
  } catch {
    /* storage full or off: not remembered */
  }
}

// ---- what is listed

/**
 * The choices, in the order the form lists them: my Home, my paddocks'
 * Homes, then the projects as projectGroups sections them (Personal, then
 * each group). busyOff: projects still cloning, or whose clone failed,
 * are listed but can't be chosen.
 */
export function projectItems(o: { home?: Project | null; paddockHomes?: Project[]; groups: [string, Project[]][]; busyOff?: boolean }): PickItem[] {
  const out: PickItem[] = []
  if (o.home) out.push({ id: o.home.id, name: t('Home'), group: '', kind: 'home', project: o.home })
  for (const h of o.paddockHomes || []) out.push({ id: h.id, name: t('Home · {name}', { name: paddockName(h.paddock) }), group: '', kind: 'paddock-home', project: h })
  for (const [label, items] of o.groups) {
    for (const p of items) {
      const note = p.status === 'cloning' ? t('cloning…') : p.status === 'error' ? t('clone failed') : ''
      out.push({ id: p.id, name: p.name, group: label, kind: 'project', project: p, disabled: !!o.busyOff && !!p.status, note })
    }
  }
  return out
}

/** Below this many choices, the list has no Recent section (it would only repeat what's in sight). */
const RECENT_FROM = 7
const RECENT_SHOWN = 5

interface Section {
  key: string
  label: string
  rows: { item: PickItem; match?: Match; showGroup: boolean }[]
}

/** What the list shows for a query: sections as in the form when nothing is typed (recent first), else the matches, best first. */
export function pickSections(items: PickItem[], query: string, recent: string[]): Section[] {
  if (query.trim()) {
    const rows = rank(items, query, (x) => x.name, (x) => x.id, recent).map(({ item, match }) => ({ item, match, showGroup: true }))
    return rows.length ? [{ key: 'found', label: '', rows }] : []
  }
  const out: Section[] = []
  const used = new Set<string>()
  if (items.filter((x) => !x.disabled).length >= RECENT_FROM) {
    const byId = new Map(items.map((x) => [x.id, x]))
    const rows = recent
      .map((id) => byId.get(id))
      .filter((x): x is PickItem => !!x && !x.disabled)
      .slice(0, RECENT_SHOWN)
      .map((item) => ({ item, showGroup: true }))
    if (rows.length) {
      out.push({ key: 'recent', label: t('Recent'), rows })
      for (const r of rows) used.add(r.item.id)
    }
  }
  for (const item of items) {
    if (used.has(item.id)) continue
    let sec = out.find((s) => s.key === 'g:' + item.group)
    if (!sec) {
      sec = { key: 'g:' + item.group, label: item.group, rows: [] }
      out.push(sec)
    }
    sec.rows.push({ item, showGroup: false })
  }
  return out
}

/** The name with the letters typed highlighted. */
export function Highlighted({ text, match }: { text: string; match?: Match }) {
  if (!match?.at.length) return <>{text}</>
  return (
    <>
      {highlightParts(text, match.at).map((p, i) => (p.hit ? <mark key={i} class="fz-hit">{p.text}</mark> : <span key={i}>{p.text}</span>))}
    </>
  )
}

function ItemIcon({ item, size }: { item?: PickItem; size: number }) {
  if (!item) return <IFolder size={size} />
  if (item.kind === 'all') return <IList size={size} />
  if (item.kind === 'home') return <IHome size={size} />
  if (item.kind === 'paddock-home') return <ILock size={size} />
  return item.project?.runtime === 'container' ? <IBox size={size} /> : <IFolder size={size} />
}

/**
 * The project chooser. chip: the round button above the new-session box;
 * otherwise a field like a select. missing: what the button says when value
 * is none of items (a schedule's project I no longer see). small: the
 * Sessions list's filter, as small as the select beside it, with no Recent
 * section (it isn't where sessions are started).
 */
export function ProjectPicker(p: { items: PickItem[]; value: string; onChange: (id: string) => void; chip?: boolean; small?: boolean; placeholder?: string; missing?: string; labelledBy?: string; title?: string }) {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [active, setActive] = useState(-1)
  const [place, setPlace] = useState<{ up: boolean; max: number }>({ up: false, max: 360 })
  const wrap = useRef<HTMLDivElement>(null)
  const btn = useRef<HTMLButtonElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const uid = useId()
  const listId = uid + '-list'
  const valueId = uid + '-value'
  const optId = (i: number) => `${uid}-o${i}`

  const recent = useMemo(() => (open && !p.small ? recentProjects() : []), [open, p.small])
  const sections = useMemo(() => (open ? pickSections(p.items, q, recent) : []), [open, p.items, q, recent])
  const flat = useMemo(() => sections.flatMap((s) => s.rows), [sections])
  const current = p.items.find((x) => x.id === p.value)

  const firstEnabled = (rows: typeof flat, from = 0, step = 1) => {
    for (let i = from; i >= 0 && i < rows.length; i += step) if (!rows[i].item.disabled) return i
    return -1
  }

  // What's typed changed: the best match is the one Enter takes.
  useEffect(() => {
    if (!open) return
    const at = q.trim() ? -1 : flat.findIndex((r) => r.item.id === p.value && !r.item.disabled)
    setActive(at >= 0 ? at : firstEnabled(flat))
  }, [open, q])

  // Room for the list: under the button, or over it when there's more room
  // there (a phone's keyboard takes the bottom of the screen).
  useEffect(() => {
    if (!open) return
    const measure = () => {
      const r = btn.current?.getBoundingClientRect()
      if (!r) return
      const vv = window.visualViewport
      let top = vv ? vv.offsetTop : 0
      let bottom = vv ? vv.offsetTop + vv.height : innerHeight
      // (Nor under the phone's tab bar, which is over the page.)
      const bar = document.querySelector('.tabbar')?.getBoundingClientRect()
      if (bar && bar.height > 0 && bar.top < bottom) bottom = bar.top
      // Nor past the edges of what scrolls it, which would hide its end
      // (the sidebar's list ends above the sidebar's footer).
      for (let el = wrap.current?.parentElement; el && el !== document.body; el = el.parentElement) {
        if (!/auto|scroll|hidden/.test(getComputedStyle(el).overflowY)) continue
        const c = el.getBoundingClientRect()
        top = Math.max(top, c.top)
        bottom = Math.min(bottom, c.bottom)
        break
      }
      const below = bottom - r.bottom - 12
      const above = r.top - top - 12
      const up = below < 180 && above > below
      setPlace({ up, max: Math.max(140, Math.min(420, up ? above : below)) })
    }
    measure()
    const vv = window.visualViewport
    vv?.addEventListener('resize', measure)
    vv?.addEventListener('scroll', measure)
    addEventListener('resize', measure)
    // Closed by a tap or click anywhere else.
    const outside = (e: PointerEvent) => {
      if (!wrap.current?.contains(e.target as Node)) close(false)
    }
    document.addEventListener('pointerdown', outside, true)
    if (!isTouch) input.current?.focus()
    return () => {
      vv?.removeEventListener('resize', measure)
      vv?.removeEventListener('scroll', measure)
      removeEventListener('resize', measure)
      document.removeEventListener('pointerdown', outside, true)
    }
  }, [open])

  useEffect(() => {
    if (open && active >= 0) document.getElementById(optId(active))?.scrollIntoView({ block: 'nearest' })
  }, [open, active])

  const close = (refocus: boolean) => {
    setOpen(false)
    setQ('')
    if (refocus) btn.current?.focus()
  }
  const choose = (item: PickItem) => {
    if (item.disabled) return
    p.onChange(item.id)
    close(!isTouch)
  }
  const move = (step: number) => {
    if (!flat.length) return
    const from = active < 0 ? (step > 0 ? 0 : flat.length - 1) : active + step
    const i = firstEnabled(flat, from, step)
    if (i >= 0) setActive(i)
  }
  const onKey = (e: KeyboardEvent) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        move(1)
        break
      case 'ArrowUp':
        e.preventDefault()
        move(-1)
        break
      case 'Home':
      case 'End':
        if (e.currentTarget === input.current && q) return // (moves in the text)
        e.preventDefault()
        setActive(e.key === 'Home' ? firstEnabled(flat) : firstEnabled(flat, flat.length - 1, -1))
        break
      case 'Enter':
        e.preventDefault()
        if (active >= 0 && flat[active]) choose(flat[active].item)
        break
      case 'Escape':
        e.preventDefault()
        e.stopPropagation()
        close(true)
        break
      case 'Tab':
        close(false)
        break
    }
  }
  // On the button: the arrows open the list, and so does typing, which
  // starts the search with that letter.
  const onButtonKey = (e: KeyboardEvent) => {
    if (open) return onKey(e)
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setOpen(true)
    } else if (e.key.length === 1 && e.key !== ' ' && !e.ctrlKey && !e.metaKey && !e.altKey) {
      e.preventDefault()
      setQ(e.key)
      setOpen(true)
    }
  }

  const name = current ? current.name : p.value && p.missing ? p.missing : p.placeholder || t('Choose a project')
  // (Personal goes without saying.)
  const group = current?.project?.ownerGroup && current.kind === 'project' ? current.group : ''
  let n = -1
  return (
    <div class={cls('pick', p.chip ? 'pick-chip' : 'pick-field', p.small && 'pick-small', open && 'open')} ref={wrap}>
      <button
        ref={btn}
        type="button"
        class={p.chip ? 'proj-chip' : 'select pick-btn'}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-labelledby={p.labelledBy ? `${p.labelledBy} ${valueId}` : undefined}
        aria-label={p.labelledBy ? undefined : `${t('Project')}: ${name}`}
        title={p.title}
        onClick={() => (open ? close(false) : setOpen(true))}
        onKeyDown={onButtonKey}
      >
        <ItemIcon item={current} size={14} />
        <span class={p.chip ? 'pc-name' : 'pick-name'} id={valueId}>
          {name}
        </span>
        {current && <PaddockMark project={current.kind === 'project' ? current.project : undefined} />}
        {group && <span class={p.chip ? 'pc-group' : 'pick-group'}>{group}</span>}
        {p.chip && <IChevron size={12} class="pc-chev" />}
      </button>
      {open && (
        <div class={cls('pick-pop', place.up && 'up')} style={{ maxHeight: place.max + 'px' }}>
          <div class="pick-search">
            <ISearch size={14} />
            <input
              ref={input}
              class="pick-input"
              type="text"
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-autocomplete="list"
              aria-activedescendant={active >= 0 ? optId(active) : undefined}
              aria-label={t('Find a project')}
              placeholder={t('Find a project…')}
              autocomplete="off"
              autocapitalize="off"
              spellcheck={false}
              enterkeyhint="go"
              value={q}
              onInput={(e) => setQ((e.target as HTMLInputElement).value)}
              onKeyDown={onKey}
            />
            {q && (
              <button
                type="button"
                class="icon-btn tiny"
                aria-label={t('Clear the search')}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setQ('')
                  input.current?.focus()
                }}
              >
                <IX size={12} />
              </button>
            )}
          </div>
          <div class="pick-list" role="listbox" id={listId} aria-label={t('Projects')}>
            {sections.map((sec) => (
              <div key={sec.key} role="group" aria-label={sec.label || undefined}>
                {sec.label && (
                  <div class="pick-h" aria-hidden="true">
                    {sec.label}
                  </div>
                )}
                {sec.rows.map(({ item, match, showGroup }) => {
                  const i = ++n
                  return (
                    <div
                      key={sec.key + item.id}
                      id={optId(i)}
                      role="option"
                      aria-selected={item.id === p.value}
                      aria-disabled={item.disabled || undefined}
                      class={cls('pick-opt', i === active && 'active', item.id === p.value && 'on', item.disabled && 'off')}
                      onMouseDown={(e) => e.preventDefault()}
                      onMouseMove={() => !item.disabled && i !== active && setActive(i)}
                      onClick={() => choose(item)}
                    >
                      <ItemIcon item={item} size={14} />
                      <span class="pick-opt-name">
                        <Highlighted text={item.name} match={match} />
                      </span>
                      {item.kind === 'project' && <PaddockMark project={item.project} />}
                      {item.note && <span class="pick-note">{item.note}</span>}
                      <span class="grow" />
                      {showGroup && item.group && <span class="pick-group">{item.group}</span>}
                    </div>
                  )
                })}
              </div>
            ))}
            {!flat.length && <div class="pick-none dim">{t('No projects match.')}</div>}
          </div>
        </div>
      )}
    </div>
  )
}
