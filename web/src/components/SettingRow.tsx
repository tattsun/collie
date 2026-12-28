// The parts a topic's page in Settings is made of: a block for each setting
// (or a few that go together), with a row for each thing in it. A row says
// what it is set to. It is changed right there (a switch, a choice of a
// few), or opens under itself for what takes more room.
//
// They get all they show, and say what was done: none of them asks the
// server or knows the settings. `at` is the mark ?at= leads to (jump.ts),
// one in settingsIndex.ts: settings-check.mjs fails for a row without.
import type { ComponentChildren } from 'preact'
import { useEffect, useId, useState } from 'preact/hooks'
import { t } from '../i18n'
import { jumpTo } from '../store'
import { cls } from '../util'
import { IChevron, IEdit, Spinner } from './icons'

/** A few rows that belong together, under a heading. */
export function SettingBlock({ title, lead, children }: { title: string; lead?: ComponentChildren; children: ComponentChildren }) {
  const id = useId()
  return (
    <section class="sb" aria-labelledby={id}>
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

/** Opens under itself, also when an address leads to it. What is in it is
 *  drawn once it is first opened, and stays when it is closed again. */
export function SettingRow(p: Said & { value?: ComponentChildren; unsaved?: boolean; children: () => ComponentChildren }) {
  const marks = jumpTo.value
  const wanted = !!marks?.some((m) => p.at?.split(' ').includes(m))
  const [open, setOpen] = useState(wanted)
  const [drawn, setDrawn] = useState(wanted)
  useEffect(() => {
    if (!wanted) return
    setDrawn(true)
    setOpen(true)
  }, [marks])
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

/** Leads elsewhere. */
export function SettingLink(p: Said & { href: string; onClick?: () => void }) {
  return (
    <div class="sr" data-at={p.at}>
      <a class="sr-btn sr-go" href={p.href} onClick={p.onClick}>
        <Head {...p} />
        <span />
        <IChevron size={15} />
      </a>
    </div>
  )
}

/** Under what is typed in an open row: back to what is saved, or save it. */
export function SaveBar({ dirty, busy, onDrop }: { dirty: boolean; busy: boolean; onDrop: () => void }) {
  return (
    <div class="sr-save">
      <button type="button" class="btn ghost" disabled={!dirty || busy} onClick={onDrop}>
        {t('Undo')}
      </button>
      <button type="submit" class="btn primary" disabled={!dirty || busy}>
        {busy && <Spinner size={12} />} {t('Save')}
      </button>
    </div>
  )
}
