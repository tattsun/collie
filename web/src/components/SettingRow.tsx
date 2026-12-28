// The parts a topic's page in Settings is made of: a block for each setting
// (or a few that go together), with a row for each thing in it. A row says
// what it is set to. It is changed right there (a switch, a choice of a
// few), or opens under itself for what takes more room.
//
// They get all they show, and say what was done: none of them asks the
// server or knows the settings. `at` is the mark ?at= leads to (jump.ts),
// one in settingsIndex.ts: settings-check.mjs fails for a row without.
import type { ComponentChildren } from 'preact'
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { t } from '../i18n'
import { jumpTo, keepHere, keptHere } from '../store'
import { cls } from '../util'
import { IAlert, IChevron, IEdit, Spinner } from './icons'

/** A few rows that belong together, under a heading. */
export function SettingBlock({ at, title, lead, children }: { at?: string; title: string; lead?: ComponentChildren; children: ComponentChildren }) {
  const id = useId()
  return (
    <section class="sb" aria-labelledby={id} data-at={at}>
      <h2 id={id} class="sb-title">
        {title}
      </h2>
      {lead && <p class="sb-lead">{lead}</p>}
      <div class="sb-rows">{children}</div>
    </section>
  )
}

interface Said {
  at?: string
  name: string
  /** Whom it is for, or what it does. */
  sub?: ComponentChildren
}

function Head({ name, sub }: Said) {
  return (
    <span class="sr-head">
      <span class="sr-name">{name}</span>
      {sub && <span class="sr-sub">{sub}</span>}
    </span>
  )
}

/** Says that something typed isn't saved: in words, not by its color alone. */
export function Unsaved() {
  return (
    <span class="chip sr-unsaved">
      <IEdit size={11} /> {t('Not saved yet')}
    </span>
  )
}

/** Changed right in the row: a choice of a few. */
export function SettingField(p: Said & { children: ComponentChildren }) {
  return (
    <label class="sr sr-field" data-at={p.at}>
      <Head {...p} />
      <span class="sr-control">{p.children}</span>
    </label>
  )
}

/** Turned on and off right in the row, all of which can be tapped. */
export function SettingSwitch(p: Said & { checked: boolean; disabled?: boolean; onChange: (v: boolean) => void }) {
  return (
    <label class="sr sr-field toggle" data-at={p.at}>
      <Head {...p} />
      <input type="checkbox" role="switch" checked={p.checked} disabled={p.disabled} onChange={(e) => p.onChange((e.target as HTMLInputElement).checked)} />
      <span class="track">
        <span class="knob" />
      </span>
    </label>
  )
}

/** Opens under itself, also when an address leads to it, and once `open`
 *  says there is something to do in it. What is in it is drawn once it is first opened, and stays
 *  when it is closed again. */
export function SettingRow(p: Said & { value?: ComponentChildren; unsaved?: boolean; open?: boolean; children: () => ComponentChildren }) {
  const marks = jumpTo.value
  const wanted = !!marks?.some((m) => p.at?.split(' ').includes(m))
  const [open, setOpen] = useState(wanted || !!p.open)
  const [drawn, setDrawn] = useState(open)
  const show = () => {
    setDrawn(true)
    setOpen(true)
  }
  useEffect(() => void (wanted && show()), [marks])
  useEffect(() => void (p.open && show()), [!!p.open])
  const id = useId()
  return (
    <div class={cls('sr', open && 'open')} data-at={p.at}>
      <button
        type="button"
        class="sr-btn"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => {
          setDrawn(true)
          setOpen(!open)
        }}
      >
        <Head {...p} />
        <span class="sr-value">
          {p.unsaved && <Unsaved />}
          <span class="sr-text">{p.value}</span>
        </span>
        <IChevron size={15} />
      </button>
      <div id={id} class="sr-body" hidden={!open}>
        {drawn && p.children()}
      </div>
    </div>
  )
}

/** Only says what is. */
export function SettingFixed(p: Said & { value: ComponentChildren }) {
  return (
    <div class="sr sr-fixed" data-at={p.at}>
      <Head {...p} />
      <span class="sr-value">
        <span class="sr-text">{p.value}</span>
      </span>
    </div>
  )
}

/** Leads elsewhere, where it is changed: another screen, or with onClick a
 *  question first. */
export function SettingLink(p: Omit<Said, 'at'> & { value?: ComponentChildren } & ({ href: string } | { onClick: () => void })) {
  const link = useRef<HTMLAnchorElement>(null)
  // Coming back from there: on the row it was opened from.
  useLayoutEffect(() => {
    if ('href' in p && (keptHere() as { link?: string } | undefined)?.link === p.href) link.current?.focus()
  }, [])
  const inside = (
    <>
      <Head {...p} />
      <span class="sr-value">
        <span class="sr-text">{p.value}</span>
      </span>
      <IChevron size={15} />
    </>
  )
  return (
    <div class="sr">
      {'href' in p ? (
        <a ref={link} class="sr-btn sr-go" href={p.href} onClick={() => keepHere({ link: p.href })}>
          {inside}
        </a>
      ) : (
        <button type="button" class="sr-btn sr-go" aria-haspopup="dialog" onClick={p.onClick}>
          {inside}
        </button>
      )}
    </div>
  )
}

/** In a row's value: something is to be done. */
export const Needs = ({ children }: { children: ComponentChildren }) => (
  <span class="warn">
    <IAlert size={12} /> {children}
  </span>
)

/** Between the rows, what came of what I just did, until I close it. */
export function SettingSaid({ children, onClose }: { children: ComponentChildren; onClose: () => void }) {
  return (
    <div class="sr sr-said small" role="status">
      <span class="grow">{children}</span>
      <button type="button" class="link-btn" onClick={onClose}>
        {t('Close')}
      </button>
    </div>
  )
}

/** In an open row, one of a few ways to do it: its button, and what it means. */
export function SettingWay({ label, hint, primary, busy, disabled, onClick }: { label: string; hint: ComponentChildren; primary?: boolean; busy?: boolean; disabled?: boolean; onClick: () => void }) {
  return (
    <div class="sr-way">
      <button type="button" class={cls('btn small', primary && 'primary')} disabled={disabled} onClick={onClick}>
        {busy && <Spinner size={12} />} {label}
      </button>
      <p class="dim small">{hint}</p>
    </div>
  )
}

/** Marks a row as set for this one alone, and not as the rows above: in
 *  words, in a frame, and in no color. */
export function OwnChip({ children }: { children: ComponentChildren }) {
  return <span class="sr-own">{children}</span>
}

/** Under what is typed, in the place of SaveBar, once another device has
 *  saved something else there: what that is, and which of the two it is to be. */
export function ChangedElsewhere({ now, busy, onTake, onSave }: { now: ComponentChildren; busy: boolean; onTake: () => void; onSave: () => void }) {
  return (
    <div class="sr-changed" role="alert">
      <p class="warn small">
        <IAlert size={12} /> {t('This was changed on another device while you were typing. It is now:')}
      </p>
      <div class="sr-now small">{now}</div>
      <div class="sr-save">
        <button type="button" class="btn" disabled={busy} onClick={onTake}>
          {t('Keep that one')}
        </button>
        <button type="button" class="btn" disabled={busy} onClick={onSave}>
          {busy && <Spinner size={12} />} {t('Save mine instead')}
        </button>
      </div>
    </div>
  )
}

/** Under what is typed in an open row: back to what is saved, or save it.
 *  Without onSave it submits the form it is in. */
export function SaveBar({ dirty, ready = true, busy, onDrop, onSave }: { dirty: boolean; /** all it takes is there */ ready?: boolean; busy: boolean; onDrop: () => void; onSave?: () => void }) {
  return (
    <div class="sr-save">
      <button type="button" class="btn ghost" disabled={!dirty || busy} onClick={onDrop}>
        {t('Undo')}
      </button>
      <button type={onSave ? 'button' : 'submit'} class="btn primary" disabled={!dirty || !ready || busy} onClick={onSave}>
        {busy && <Spinner size={12} />} {t('Save')}
      </button>
    </div>
  )
}
