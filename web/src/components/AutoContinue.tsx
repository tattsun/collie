// Going on by itself after a usage limit: the notice where a turn stopped
// at one, what is booked (there and in the lists), the message Collie then
// sends, and the setting that books it every time.
import { useState } from 'preact/hooks'
import type { Item, Session } from '../types'
import { api } from '../api'
import { clock, me, mine, sessionById, sessionPrefs, toastError, turnFailed, userName } from '../store'
import { t, ts } from '../i18n'
import { clockTime, cls } from '../util'
import { IClock, Spinner } from './icons'
import { patchSessionPrefs } from './SessionPrefs'
import { rich, Toggle } from './ui'

/** As the server has it (maxAutoSent in internal/session/autosend.go). */
const MAX_SENT = 3

/** When a session of which that is booked goes on, in words. */
export const continuesText = (s: Session) => t('Continues automatically around {time}', { time: clockTime(s.resetsAt || s.autoContinue!.at) })

/** What a failed last turn says in the list. */
export function failedText(s: Session): string {
  if (turnFailed(s) !== 'limit') return t('Ended with an error')
  return s.resetsAt && s.resetsAt > Date.now() ? t('Usage limit reached · resets around {time}', { time: clockTime(s.resetsAt) }) : t('Usage limit reached')
}

/** Asks for it, or takes it back; the session comes back with it (a message to every page). */
function useContinue(s: Session) {
  const [busy, setBusy] = useState(false)
  const run = (on: boolean) => {
    setBusy(true)
    api(on ? 'POST' : 'DELETE', `/api/sessions/${s.id}/auto-continue`)
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  return { busy, run }
}

export function CancelContinue({ s, class: c }: { s: Session; class?: string }) {
  const { busy, run } = useContinue(s)
  return (
    <button type="button" class={cls('btn small', c)} disabled={busy} aria-label={t('Don’t continue “{title}” automatically', { title: s.title })} onClick={() => run(false)}>
      {t('Cancel')}
    </button>
  )
}

function ContinueButton({ s }: { s: Session }) {
  const { busy, run } = useContinue(s)
  return (
    <button type="button" class="btn small primary" disabled={busy} onClick={() => run(true)}>
      {busy ? <Spinner size={12} /> : <IClock size={14} />} {t('Continue automatically at {time}', { time: clockTime(s.resetsAt!) })}
    </button>
  )
}

/** Where a turn stopped at the plan's usage limit, which lifts at `at` if
 *  known. On the latest turn (last): going on by itself then. */
export function LimitNotice({ at, sid, last }: { at?: number; sid: string; last?: boolean }) {
  const s = sessionById.value.get(sid)
  const stopped = !!last && !!s && s.failed === 'limit' && (s.status === 'idle' || s.status === 'stopped') && !s.archived
  if (stopped && s.resetsAt) at = s.resetsAt
  const soon = at && at > clock.value
  const booked = stopped && !!s.autoContinue
  const own = !!s && mine(s)
  const offered = stopped && !booked && own && !s.doneAsk && (s.resetsAt || 0) > clock.value
  return (
    <div class="notice limit-note">
      <b>{soon && !booked ? t('Reached the plan’s usage limit. It can continue around {time}.', { time: clockTime(at!) }) : t('Reached the plan’s usage limit.')}</b>
      {booked ? (
        <span>
          {continuesText(s)}
          {own && s.autoContinue!.bySetting && <> {rich(t('(Your setting, under {where}.)'), { where: <a href="#/account/agents">{t('Agent accounts')}</a> })}</>}
        </span>
      ) : last && (
        <>
          {stopped && own && (s.autoSent || 0) >= MAX_SENT && <span>{t('Collie has continued it {n} times without a message from you, so it waits for you now.', { n: s.autoSent! })}</span>}
          <span>{soon ? t('Send a message such as “continue” then and it picks up where it stopped.') : t('Once it resets, send a message such as “continue” and it picks up where it stopped. The usage panel shows when.')}</span>
        </>
      )}
      {booked && own && (
        <div>
          <CancelContinue s={s} />
        </div>
      )}
      {offered && (
        <div>
          <ContinueButton s={s} />
        </div>
      )}
    </div>
  )
}

/** A message Collie sent the agent on its own. (Its head says who wrote it
 *  here; to the agent, the words in brackets it starts with do.) */
export function AutoMessage({ item }: { item: Item }) {
  const by = item.by
  return (
    <div class="collie-note">
      <div class="cn-head">
        <IClock size={12} /> {t('Sent automatically by Collie')}
        {by && <span>· {by === me.value?.id ? t('as you asked') : t('as {name} asked', { name: userName(by) })}</span>}
      </div>
      <div class="cn-detail whole">{ts(item.text || '').replace(/^(\[[^\]]*\]|［[^］]*］)\s*/, '')}</div>
    </div>
  )
}

/** Account → Agent accounts: go on by itself after every usage limit. */
export function AutoContinueCard() {
  return (
    <section class="card col gap" data-at="auto-continue">
      <h3>{t('Usage limits')}</h3>
      <Toggle
        checked={!!sessionPrefs.value.autoContinue}
        onChange={(v) => patchSessionPrefs({ autoContinue: v }).catch(toastError)}
        label={t('Continue automatically once the limit resets')}
        hint={t('When your plan’s usage limit stops one of your sessions and resets within hours, Collie then has its agent go on: up to 3 times in a row without a message from you. This uses your plan while you are away. In Home, and for a limit that is back only days later, such as the weekly one, choose it on the session.')}
      />
    </section>
  )
}
