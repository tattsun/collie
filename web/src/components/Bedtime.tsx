import { Fragment } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { effect } from '@preact/signals'
import { api } from '../api'
import { lang, t, ts } from '../i18n'
import { bedtimeAsks, bedtimeAt, bedtimeZone } from '../bedtime'
import { bedtimeAsker } from '../bedtimeAsk'
import { browserTZ } from '../schedule'
import { sessionPrefs, stateLoaded, toastError } from '../store'
import type { SessionPrefs } from '../types'
import { IMoon, Spinner } from './icons'
import { Toggle } from './ui'
import { patchSessionPrefs } from './SessionPrefs'
import { cls } from '../util'

const START = '23:00'
const END = '06:00'

/** "06:00" as this browser shows a time of day: 6:00 AM, 6:00. */
function clock(s: string | undefined): string {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s || '')
  if (!m) return s || ''
  return new Date(2000, 0, 1, +m[1], +m[2]).toLocaleTimeString(lang.value === 'ja' ? 'ja-JP' : undefined, { hour: 'numeric', minute: '2-digit' })
}

/** s as its sentences, a line break allowed only between them: a heading
 *  in Japanese would otherwise break inside a word (時間で|す). */
function sentences(s: string) {
  return (s.match(/[^.?!。？！]+[.?!。？！]*\s*/g) || [s]).map((x, i) => (
    <Fragment key={i}>
      <span>{x.trimEnd()}</span>
      {/\s$/.test(x) && ' '}
    </Fragment>
  ))
}

/**
 * At bedtime, asks whether to go on each time Collie is opened (when, see
 * bedtimeAsk.ts), over the whole app: there is nothing to tap beside it,
 * so only its buttons (or Esc, as Continue) close it. "Go to sleep" is the
 * one it leads to: a page can't close its tab, so the screen then says
 * good night and stays until Collie is opened again, when it asks as
 * always. "Not tonight" is kept on the server, so my other devices stop
 * asking too.
 */
export function BedtimeDialog() {
  // ask: the question; night: good night, after "Go to sleep"
  const [mode, setMode] = useState<'ask' | 'night' | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const p = () => sessionPrefs.peek()
    const a = bedtimeAsker((ms) => bedtimeAt(p(), ms), (ms) => bedtimeAsks(p(), ms), document.hidden, Date.now())
    // Once my preferences are here: at once after boot(), which loads them
    // before the app shows, or when they come. Not again on a reconnect.
    const stop = effect(() => {
      if (stateLoaded.value && a.loaded(Date.now())) setMode('ask')
    })
    const vis = () => a.visibility(document.hidden, Date.now()) && setMode('ask')
    const tick = () => {
      const r = a.tick(document.hidden, Date.now())
      if (r) setMode(r === 'ask' ? 'ask' : null)
    }
    document.addEventListener('visibilitychange', vis)
    const iv = setInterval(tick, 30_000)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', vis)
      clearInterval(iv)
    }
  }, [])
  // "Not tonight" on another device, or bedtime turned off: no question
  // here either; good night goes once it isn't bedtime.
  const p = sessionPrefs.value
  useEffect(() => {
    if ((mode === 'ask' && !bedtimeAsks(p)) || (mode === 'night' && !bedtimeAt(p))) setMode(null)
  }, [p, mode])
  useEffect(() => {
    if (!mode) return
    setErr('')
    // Good night has no buttons: the screen itself holds the focus.
    if (mode === 'night') ref.current?.focus()
    const keys = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && mode === 'ask') setMode(null)
      // Tab stays on the buttons: the app beneath is out of reach.
      if (e.key !== 'Tab' || !ref.current) return
      e.preventDefault()
      const bs = Array.from(ref.current.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'))
      if (!bs.length) return
      const i = bs.indexOf(document.activeElement as HTMLButtonElement)
      bs[(i + (e.shiftKey ? -1 : 1) + bs.length) % bs.length].focus()
    }
    document.addEventListener('keydown', keys)
    return () => document.removeEventListener('keydown', keys)
  }, [mode])
  if (!mode) return null
  const notTonight = async () => {
    setBusy(true)
    setErr('')
    try {
      sessionPrefs.value = await api<SessionPrefs>('POST', '/api/me/bedtime/skip')
      setMode(null)
    } catch (e) {
      // Toasts would be beneath this screen.
      setErr(ts(e instanceof Error ? e.message : String(e)))
    } finally {
      setBusy(false)
    }
  }
  const sleep = () => {
    // Closes the window only where the page may (one a script opened);
    // a tab, the Home Screen app and the desktop app stay: good night.
    window.close()
    setMode('night')
  }
  const end = clock(p.bedtime?.end)
  const night = mode === 'night'
  return (
    <div
      ref={ref}
      class={cls('bedtime-screen', night && 'night')}
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="bedtime-q"
      aria-describedby="bedtime-d"
      tabIndex={-1}
    >
      <div class="bedtime-main">
        <span class="bedtime-moon" aria-hidden="true">
          <IMoon size={38} />
        </span>
        {night ? (
          <>
            <h2 id="bedtime-q">{t('Good night')}</h2>
            <p id="bedtime-d">{t('Collie sends no notifications until {time}.', { time: end })}</p>
          </>
        ) : (
          <>
            <h2 id="bedtime-q">{sentences(t('It’s time to sleep. Continue?'))}</h2>
            <p id="bedtime-d">{t('Collie sends no notifications until {time}. Agents keep working; approvals and questions wait until you’re back.', { time: end })}</p>
          </>
        )}
      </div>
      {!night && (
        <div class="bedtime-actions">
          {err && (
            <p class="bedtime-err" role="alert">
              {err}
            </p>
          )}
          <button class="btn primary bedtime-sleep" onClick={sleep} autoFocus>
            {t('Go to sleep')}
          </button>
          <button class="btn" onClick={() => setMode(null)}>
            {t('Continue')}
          </button>
          <button class="btn ghost" disabled={busy} onClick={notTonight}>
            {busy && <Spinner size={12} />} {t('Not tonight')}
          </button>
        </div>
      )}
    </div>
  )
}

/** Account → Bedtime mode: on or off, and its times (for all my devices). */
export function BedtimeCard() {
  const p = sessionPrefs.value
  const b = p.bedtime
  const on = !!b?.on
  const now = bedtimeAt(p)
  const [start, setStart] = useState(b?.start || START)
  const [end, setEnd] = useState(b?.end || END)
  useEffect(() => {
    setStart(b?.start || START)
    setEnd(b?.end || END)
  }, [b?.start, b?.end])
  const save = (patch: { on?: boolean; start?: string; end?: string }) =>
    // The server reads the times in my browser's time zone, which it may not know yet.
    patchSessionPrefs({ bedtime: patch, ...(p.timezone ? {} : { timezone: browserTZ() }) }).catch((e) => {
      setStart(b?.start || START)
      setEnd(b?.end || END)
      toastError(e)
    })
  const time = (v: string, set: (v: string) => void, key: 'start' | 'end') => (e: Event) => {
    const x = (e.target as HTMLInputElement).value
    set(x)
    if (x && x !== v) save({ [key]: x })
  }
  return (
    <section class="card col gap bedtime-card" data-at="bedtime">
      <h3>
        <IMoon size={15} /> {t('Bedtime mode')}
        {now && <span class="chip">{t('now, until {time}', { time: clock(b?.end) })}</span>}
      </h3>
      <Toggle
        checked={on}
        onChange={(v) => save({ on: v, start, end })}
        label={t('Every night')}
        hint={t('Each time you open Collie between these times, it asks whether you want to continue. No notifications go to any of your devices then. Agents, schedules and Home keep working; approvals and questions wait for you.')}
      />
      <div class="row gap wrap bedtime-times">
        <label class="field">
          <span class="field-l">{t('From')}</span>
          <input class="input time" type="time" required value={start} onChange={time(b?.start || START, setStart, 'start')} />
        </label>
        <label class="field">
          <span class="field-l">{t('Until')}</span>
          <input class="input time" type="time" required value={end} onChange={time(b?.end || END, setEnd, 'end')} />
        </label>
      </div>
      <p class="dim small">
        {t('Times on your clock ({zone}), for all your devices. “Not tonight” stops the question for the rest of the night; notifications stay off until bedtime ends either way. If anything came up in the night, one notification then says how many sessions need you.', { zone: bedtimeZone(p) })}
      </p>
    </section>
  )
}
