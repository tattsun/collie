import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { lang, t } from '../i18n'
import { bedtimeAsks, bedtimeAt, bedtimeZone } from '../bedtime'
import { browserTZ } from '../schedule'
import { sessionPrefs, toastError } from '../store'
import type { SessionPrefs } from '../types'
import { IMoon, Spinner } from './icons'
import { Toggle } from './ui'
import { patchSessionPrefs } from './SessionPrefs'

/** Away from Collie this long, coming back to it is opening it again; a
 *  quick look at another app isn't. As long as Collie takes to count you
 *  as no longer using it (pushes hold back for that long). */
const AWAY = 3 * 60_000

const START = '23:00'
const END = '06:00'

/** "06:00" as this browser shows a time of day: 6:00 AM, 6:00. */
function clock(s: string | undefined): string {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s || '')
  if (!m) return s || ''
  return new Date(2000, 0, 1, +m[1], +m[2]).toLocaleTimeString(lang.value === 'ja' ? 'ja-JP' : undefined, { hour: 'numeric', minute: '2-digit' })
}

/**
 * At bedtime, asks whether to go on each time Collie is opened: when the
 * page loads (or I sign in), when I come back to it after it was hidden
 * for a few minutes, and once when bedtime begins while I'm at it. Not on
 * moving between Collie's pages. "Not tonight" is kept on the server, so
 * my other devices stop asking too.
 */
export function BedtimeDialog() {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    const ask = () => bedtimeAsks(sessionPrefs.peek()) && setOpen(true)
    ask()
    let hiddenAt = document.hidden ? Date.now() : 0
    let began = false // bedtime began while Collie was hidden
    let was = bedtimeAt(sessionPrefs.peek())
    const vis = () => {
      if (document.hidden) {
        hiddenAt = Date.now()
        return
      }
      if (began || (hiddenAt && Date.now() - hiddenAt >= AWAY)) ask()
      hiddenAt = 0
      began = false
    }
    const tick = () => {
      const now = bedtimeAt(sessionPrefs.peek())
      if (now && !was) {
        if (document.hidden) began = true
        else ask()
      }
      if (!now) setOpen(false)
      was = now
    }
    document.addEventListener('visibilitychange', vis)
    const iv = setInterval(tick, 30_000)
    return () => {
      document.removeEventListener('visibilitychange', vis)
      clearInterval(iv)
    }
  }, [])
  // "Not tonight" on another device, or bedtime turned off: not here either.
  const p = sessionPrefs.value
  useEffect(() => {
    if (open && !bedtimeAsks(p)) setOpen(false)
  }, [p, open])
  useEffect(() => {
    if (!open) return
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('keydown', esc)
    return () => document.removeEventListener('keydown', esc)
  }, [open])
  if (!open) return null
  const notTonight = async () => {
    setBusy(true)
    try {
      sessionPrefs.value = await api<SessionPrefs>('POST', '/api/me/bedtime/skip')
      setOpen(false)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div class="modal-bg" onPointerDown={(e) => e.target === e.currentTarget && setOpen(false)}>
      <div class="modal bedtime-ask" role="alertdialog" aria-labelledby="bedtime-q" aria-describedby="bedtime-d">
        <span class="bedtime-moon" aria-hidden="true">
          <IMoon size={26} />
        </span>
        <h2 id="bedtime-q">{t('It’s time to sleep. Continue?')}</h2>
        <p id="bedtime-d" class="dim small">
          {t('Collie sends no notifications until {time}. Agents keep working; approvals and questions wait until you’re back.', { time: clock(p.bedtime?.end) })}
        </p>
        <div class="bedtime-actions">
          <button class="btn" disabled={busy} onClick={notTonight}>
            {busy && <Spinner size={12} />} {t('Not tonight')}
          </button>
          <button class="btn primary" onClick={() => setOpen(false)} autoFocus>
            {t('Continue')}
          </button>
        </div>
      </div>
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
    <section class="card col gap bedtime-card">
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
