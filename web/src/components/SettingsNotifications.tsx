// Settings → Notifications: on this device (and why they can't come here),
// what I hear about, and when nothing should reach me.
import { type ComponentChildren } from 'preact'
import { useRef, useState } from 'preact/hooks'
import { bedtimeAt, bedtimeZone } from '../bedtime'
import { appOnWindows, inApp } from '../desktopapp'
import { t } from '../i18n'
import { notifyShown, pushBlock, pushError, setNotify, testPush } from '../notify'
import { browserTZ } from '../schedule'
import { notifyEnabled, pushID, sessionPrefs, toast, toastError } from '../store'
import { clock } from './Bedtime'
import { patchSessionPrefs } from './SessionPrefs'
import { Needs, SettingAct, SettingBlock, SettingField, SettingSwitch } from './SettingRow'

export function NotificationsTopic() {
  return (
    <>
      <ThisDevice />
      <SettingBlock title={t('What you hear about')}>
        <SettingSwitch
          at="comment-notifications"
          name={t('Comments')}
          sub={t('A comment in a session of yours, a reply in a thread you wrote in, or a comment that mentions you. On all your devices; they say who wrote it, not what.')}
          checked={!sessionPrefs.value.noCommentPush}
          onChange={(v) => patchSessionPrefs({ noCommentPush: !v }).catch(toastError)}
        />
      </SettingBlock>
      <Bedtime />
    </>
  )
}

/** The desktop app shows them while it runs, with macOS's (or Windows')
 *  permission; a browser gets them from the server too, where it can. */
function about() {
  if (appOnWindows)
    return t('When a session needs your approval or an answer, finishes, or stops with an error, while the app runs — also with its window closed. They show only the session’s title and its state, never what was said. To turn them off, or change how they look, open Settings → System → Notifications → Collie.')
  if (inApp)
    return t('When a session needs your approval or an answer, finishes, or stops with an error, while the app runs — also with its window closed. They show only the session’s title and its state, never what was said. macOS asks at the first one whether Collie may notify you. To change that, or how they look, open System Settings → Notifications → Collie.')
  return t('When a session needs your approval or an answer, finishes, or stops with an error — also while Collie is closed. They show only the project, the session’s title and its state, never what was said.')
}

function ThisDevice() {
  const [busy, setBusy] = useState(false)
  const block = inApp ? '' : pushBlock()
  const on = notifyEnabled.value
  const denied = !inApp && 'Notification' in window && Notification.permission === 'denied'
  const test = async () => {
    setBusy(true)
    try {
      await testPush()
      if (!inApp) toast(bedtimeAt(sessionPrefs.value) ? t('Test notification sent. It should arrive in a few seconds; others wait until bedtime ends.') : t('Test notification sent. It should arrive in a few seconds.'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const hint: Record<string, string> = {
    'ios-install': t('On iPhone and iPad, notifications need Collie on the Home Screen: Share → Add to Home Screen, then open it from there (iOS 16.4 or later).'),
    'ios-old': t('This iOS version can’t deliver notifications from web apps. Update to iOS 16.4 or later.'),
    insecure: t('Notifications need the HTTPS address of Collie.'),
    unsupported: t('This browser can’t receive notifications while Collie is closed; you get them only while it is open.'),
  }
  const said: ComponentChildren[] = [
    block && hint[block],
    denied && t('Notifications for Collie are blocked in this browser’s settings. Allow them there, then turn them on here.'),
    on && !block && !pushID.value && pushError.value && t('Couldn’t set up notifications for while Collie is closed: {error}', { error: pushError.value }),
  ]
    .filter(Boolean)
    .map((x, i) => (
      <span key={i} class="sr-line">
        <Needs>{x}</Needs>
      </span>
    ))
  return (
    <SettingBlock title={t('This device')} lead={about()}>
      <SettingSwitch
        at="notifications"
        name={t('Notifications on this device')}
        sub={said.length ? said : on && (pushID.value || inApp) && t('This device is set up for them.')}
        checked={notifyShown.value}
        disabled={block === 'ios-install' || block === 'ios-old' || (!on && denied)}
        // (Browsers ask for permission only right at a tap.)
        onChange={(v) => void setNotify(v).catch(toastError)}
      />
      <SettingAct
        name={t('Test notification')}
        label={t('Send')}
        of={t('Test notification')}
        busy={busy}
        disabled={busy || !on || (!pushID.value && !inApp)}
        onClick={() => void test()}
      />
    </SettingBlock>
  )
}

const START = '23:00'
const END = '06:00'

/** On or off every night, and its times: for all my devices. */
function Bedtime() {
  const p = sessionPrefs.value
  const b = p.bedtime
  const start = b?.start || START
  const end = b?.end || END
  // The server reads the times in my browser's time zone, which it may not know yet.
  const save = (bedtime: { on?: boolean; start?: string; end?: string }) => patchSessionPrefs({ bedtime, ...(p.timezone ? {} : { timezone: browserTZ() }) })
  return (
    <SettingBlock
      at="bedtime"
      title={t('Bedtime mode')}
      lead={t('Each time you open Collie between these times, it asks whether you want to continue. No notifications go to any of your devices then. Agents, schedules and Home keep working; approvals and questions wait for you.')}
    >
      <SettingSwitch
        name={t('Every night')}
        sub={
          <>
            {bedtimeAt(p) && <span class="sr-line">{t('now, until {time}', { time: clock(b?.end) })}</span>}
            {t('“Not tonight” stops the question for the rest of the night; notifications stay off until bedtime ends either way. If anything came up in the night, one notification then says how many sessions need you.')}
          </>
        }
        checked={!!b?.on}
        onChange={(on) => save({ on, start, end }).catch(toastError)}
      />
      <TimeOfDay name={t('From')} sub={t('On your clock ({zone})', { zone: bedtimeZone(p) })} saved={start} save={(x) => save({ start: x })} />
      <TimeOfDay name={t('Until')} saved={end} save={(x) => save({ end: x })} />
    </SettingBlock>
  )
}

/** A time, saved as it is changed: what is typed next waits for that, and
 *  the last one is what stays. */
function TimeOfDay({ name, sub, saved, save }: { name: string; sub?: string; saved: string; save: (v: string) => Promise<void> }) {
  /** What the field shows while that isn't what is saved ('': one is typing).
   *  With nothing to save it is null: another device may change it. */
  const [typed, setTyped] = useState<string | null>(null)
  const last = useRef('')
  const saving = useRef(false)
  const put = async (v: string) => {
    last.current = v
    if (saving.current) return
    saving.current = true
    try {
      for (let now = ''; now !== last.current; ) await save((now = last.current))
    } catch (e) {
      toastError(e)
    }
    saving.current = false
    setTyped((x) => x && null)
  }
  return (
    <SettingField name={name} sub={sub}>
      <input
        class="input time"
        type="time"
        required
        value={typed ?? saved}
        onChange={(e) => {
          const v = (e.target as HTMLInputElement).value
          if (!saving.current && v === saved) return setTyped(null)
          setTyped(v)
          if (v && !(saving.current && v === last.current)) void put(v)
        }}
        onBlur={() => typed === '' && setTyped(null)}
      />
    </SettingField>
  )
}
