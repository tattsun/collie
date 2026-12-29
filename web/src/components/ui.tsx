import { Fragment } from 'preact'
import type { ComponentChildren, JSX } from 'preact'
import { t } from '../i18n'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { backIsSettings, dismissToast, go, me, narrow, toasts, upToSettings } from '../store'
import type { Agent, Status } from '../types'
import { agentName, cls } from '../util'
import { IBack, ICheck, IX } from './icons'

export interface MenuItem {
  label: string
  onClick: () => void
  checked?: boolean
  danger?: boolean
  icon?: JSX.Element
  hint?: string
}

/** Text that a light runs over, while an agent is at work. (What is seen are
 *  two copies of it, in styles.css: screen readers, search and copying find
 *  only the text itself.) */
export function Shimmer({ text }: { text: string }) {
  return (
    <span class="shimmer">
      {text}
      <i class="dim-part" data-text={text} aria-hidden="true" />
      <i class="lit-part" data-text={text} aria-hidden="true" />
    </span>
  )
}

/** Open state of a dropdown that closes on an outside tap or Escape. */
function useDropdown() {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const close = (e: Event) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('pointerdown', close, true)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('pointerdown', close, true)
      document.removeEventListener('keydown', esc)
    }
  }, [open])
  return { open, setOpen, ref }
}

/** A button with a menu. items may be a function, called when it opens
 *  (for menus on many rows of a list). */
export function Menu({ trigger, items, up, align = 'left', label }: { trigger: ComponentChildren; items: MenuItem[] | (() => MenuItem[]); up?: boolean; align?: 'left' | 'right'; label?: string }) {
  const { open, setOpen, ref } = useDropdown()
  return (
    <div class="menu-wrap" ref={ref}>
      <button type="button" class="menu-trigger" onClick={() => setOpen(!open)} aria-haspopup="menu" aria-expanded={open} aria-label={label}>
        {trigger}
      </button>
      {open && (
        <div class={cls('menu', up && 'up', align)} role="menu">
          {(typeof items === 'function' ? items() : items).map((it, i) => (
            <button
              type="button"
              key={i}
              role="menuitem"
              class={cls('menu-item', it.danger && 'danger')}
              onClick={() => {
                setOpen(false)
                it.onClick()
              }}
            >
              <span class="mi-icon">{it.checked ? <ICheck size={14} /> : it.icon}</span>
              <span class="mi-label">{it.label}</span>
              {it.hint && <span class="mi-hint">{it.hint}</span>}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

/** A button that opens a panel of arbitrary content (like Menu, not a list). */
export function Popover({ trigger, children, up, align = 'left', label, title }: { trigger: ComponentChildren; children: ComponentChildren; up?: boolean; align?: 'left' | 'right'; label?: string; title?: string }) {
  const { open, setOpen, ref } = useDropdown()
  const panel = useRef<HTMLDivElement>(null)
  // Keep the panel on screen (a phone is narrower than it may be wide).
  useLayoutEffect(() => {
    const el = panel.current
    if (!open || !el) return
    el.style.transform = ''
    const r = el.getBoundingClientRect()
    const dx = r.left < 8 ? 8 - r.left : r.right > innerWidth - 8 ? innerWidth - 8 - r.right : 0
    if (dx) el.style.transform = `translateX(${dx}px)`
  }, [open])
  return (
    <div class="menu-wrap" ref={ref}>
      <button type="button" class="menu-trigger" onClick={() => setOpen(!open)} aria-haspopup="dialog" aria-expanded={open} aria-label={label} title={title}>
        {trigger}
      </button>
      {open && (
        <div ref={panel} class={cls('menu pop', up && 'up', align)} role="dialog" aria-label={label}>
          {children}
        </div>
      )}
    </div>
  )
}

/** A tab of a screen. It switches in place (no new history entry), so Back
 *  leaves the screen rather than stepping back through its tabs. A click
 *  with a modifier key still opens it in a new tab. */
export function TabLink({ href, on, children }: { href: string; on: boolean; children: ComponentChildren }) {
  // On a phone the tabs scroll sideways: keep the open one in sight.
  const ref = useRef<HTMLAnchorElement>(null)
  useEffect(() => {
    if (on) ref.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [on])
  return (
    <a
      ref={ref}
      href={href}
      class={cls('tab', on && 'on')}
      onClick={(e) => {
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        go(href, { replace: true })
      }}
    >
      {children}
    </a>
  )
}

/** The way up from a settings screen to Settings, above its title. (Not on a
 *  phone when its Back leads there: a computer has no Back.) */
export function ToSettings() {
  if (narrow.value && backIsSettings()) return null
  return (
    <a
      class="to-settings"
      href="#/settings"
      onClick={(e) => {
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        upToSettings()
      }}
    >
      <IBack size={14} /> {t('Settings')}
    </a>
  )
}

/** kind: a class for the dialog's own layout. */
export function Modal({ title, onClose, children, wide, kind }: { title: string; onClose: () => void; children: ComponentChildren; wide?: boolean; kind?: string }) {
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    document.addEventListener('keydown', esc)
    return () => document.removeEventListener('keydown', esc)
  }, [onClose])
  return (
    <div class="modal-bg" onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
      <div class={cls('modal', wide && 'wide', kind)} role="dialog" aria-label={title}>
        <div class="modal-head">
          <h2>{title}</h2>
          <button type="button" class="icon-btn" onClick={onClose} aria-label={t('Close')}>
            <IX size={18} />
          </button>
        </div>
        <div class="modal-body">{children}</div>
      </div>
    </div>
  )
}

/** For a window a key is typed into: whether somebody else has signed in
 *  since it was opened. What is in it isn't theirs, so it closes. */
export function useSomebodyElse(onClose: () => void): boolean {
  const mine = useRef(me.value?.id)
  const gone = me.value?.id !== mine.current
  useEffect(() => void (gone && onClose()), [gone])
  return gone
}

export function Toasts() {
  return (
    <div class="toasts" aria-live="polite">
      {toasts.value.map((x) => (
        <div key={x.id} class={cls('toast', x.kind, x.action && 'has-act')}>
          <div class="toast-text">
            <div class="toast-main">{x.text}</div>
            {x.detail && <div class="toast-detail">{x.detail}</div>}
          </div>
          {x.action && (
            <button
              type="button"
              class="toast-act"
              onClick={() => {
                dismissToast(x.id)
                x.action!.run()
              }}
            >
              {x.action.label}
            </button>
          )}
        </div>
      ))}
    </div>
  )
}

const statusLabel: Record<string, string> = {
  starting: 'Starting',
  running: 'Working',
  waiting: 'Needs you',
  idle: 'Ready',
  stopped: 'Ready',
  error: 'Error',
}

// bg: the turn is over but the agent still has work running in the
// background (it reports back when that ends). failed: the last turn ended
// with an error ('limit': the plan's usage limit), see turnFailed.
type Failed = 'error' | 'limit' | undefined
const label = (status: Status, bg?: boolean, failed?: Failed) =>
  failed === 'limit'
    ? t('Usage limit')
    : failed
      ? t('Error')
      : bg && status === 'idle'
        ? t('In background')
        : statusLabel[status]
          ? t(statusLabel[status])
          : status

export function StatusDot({ status, unread, bg, failed }: { status: Status; unread?: boolean; bg?: boolean; failed?: Failed }) {
  return <span class={cls('dot', failed ? 'error' : status, unread && 'unread', bg && status === 'idle' && !failed && 'bg')} title={label(status, bg, failed)} />
}

export function StatusPill({ status, bg, failed }: { status: Status; bg?: boolean; failed?: Failed }) {
  const b = bg && status === 'idle' && !failed
  const st = failed ? 'error' : status
  return (
    <span class={cls('pill', st, b && 'bg')}>
      <span class={cls('dot', st, b && 'bg')} />
      {label(status, bg, failed)}
    </span>
  )
}

export function AgentBadge({ agent, small }: { agent: Agent; small?: boolean }) {
  return <span class={cls('agent', agent, small && 'small')}>{agentName(agent, true)}</span>
}

export function Segmented<T extends string>({ value, options, onChange, class: c, label }: { value: T; options: { value: T; label: ComponentChildren; disabled?: boolean }[]; onChange: (v: T) => void; class?: string; label?: string }) {
  return (
    <div class={cls('seg', c)} role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button
          type="button"
          key={o.value}
          role="radio"
          aria-checked={o.value === value}
          class={cls('seg-btn', o.value === value && 'on')}
          disabled={o.disabled}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  )
}

/** at: its mark, for Settings to lead to it (settingsIndex.ts). */
export function Toggle({ checked, onChange, label, hint, disabled, at }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint?: string; disabled?: boolean; at?: string }) {
  return (
    <label class={cls('toggle', disabled && 'disabled')} data-at={at}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange((e.target as HTMLInputElement).checked)} />
      <span class="track">
        <span class="knob" />
      </span>
      <span class="toggle-text">
        <span>{label}</span>
        {hint && <span class="dim small">{hint}</span>}
      </span>
    </label>
  )
}

const UNIT: Record<string, number> = { B: 1, kB: 1e3, KB: 1e3, MB: 1e6, GB: 1e9, TB: 1e12, KiB: 2 ** 10, MiB: 2 ** 20, GiB: 2 ** 30, TiB: 2 ** 40 }

/** Parse podman's "173MB" into bytes. */
function bytes(s: string | undefined): number | null {
  const m = /^([\d.]+)\s*([kKMGT]?i?B)$/.exec((s || '').trim())
  return m && UNIT[m[2]] ? parseFloat(m[1]) * UNIT[m[2]] : null
}

/** Bytes in the units limits are configured with (4g = 4 GiB). */
function size(b: number): string {
  if (b < 2 ** 30) return `${Math.max(1, Math.round(b / 2 ** 20))}MB`
  const g = b / 2 ** 30
  return `${g < 10 ? Math.round(g * 10) / 10 : Math.round(g)}GB`
}

/** "Memory 165MB of 4GB · CPU 1.7% · 21 processes" from podman stats. */
export function ContainerUsage({ mem, cpu, pids, limited }: { mem?: string; cpu?: string; pids?: string; limited?: boolean }) {
  const [u, l] = (mem || '').split('/')
  const used = bytes(u)
  const limit = limited !== false ? bytes(l) : null
  const usedText = used !== null ? size(used) : (u || '').trim()
  const memText = limit ? t('Memory {used} of {limit}', { used: usedText, limit: size(limit) }) : t('Memory {used}', { used: usedText })
  const parts = [memText, cpu && t('CPU {pct}', { pct: cpu }), pids && t('{n} procs', { n: pids })].filter(Boolean)
  return <span class="dim">{parts.join(' · ')}</span>
}

/** Fill a translated sentence's {key} placeholders with elements (code, links…). */
export function rich(s: string, parts: Record<string, ComponentChildren>) {
  return s.split(/\{(\w+)\}/).map((x, i) => <Fragment key={i}>{i % 2 ? parts[x] : x}</Fragment>)
}
