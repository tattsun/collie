import { useState } from 'preact/hooks'
import type { DoneAsk, Item } from '../types'
import { api } from '../api'
import { issueById, me, toastError, userName } from '../store'
import { cls } from '../util'
import { t } from '../i18n'
import { ICheck, IIssues, IX, Spinner } from './icons'
import { StatusIcon, statusLabel } from './Issues'

/**
 * A Home agent's request to mark issues Done, as a card in its conversation.
 * Collie changes nothing until I confirm it here (Home can't): every issue
 * starts ticked, I untick those I don't want, then confirm, or decline.
 */
export function DoneAskCard({ item, sid, owner }: { item: Item; sid: string; owner?: string }) {
  const d = item.doneAsk!
  const [off, setOff] = useState<Set<string>>(() => new Set())
  const [busy, setBusy] = useState<'' | 'confirm' | 'decline'>('')
  const mineToAnswer = !owner || owner === me.value?.id
  const ticked = d.issues.filter((x) => !off.has(x.id))

  if (d.state !== 'pending') return <DoneAskAnswered d={d} by={item.by} />

  const toggle = (id: string) => {
    const next = new Set(off)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    setOff(next)
  }
  const answer = async (decline: boolean) => {
    setBusy(decline ? 'decline' : 'confirm')
    try {
      await api('POST', `/api/sessions/${sid}/done-asks/${item.id}`, decline ? { decline: true } : { confirm: ticked.map((x) => x.id) })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return (
    <div class="card ask done-ask">
      <div class="card-head">
        <IIssues size={15} />
        <span>{d.issues.length === 1 ? t('Home asks to mark this issue Done') : t('Home asks to mark these {n} issues Done', { n: d.issues.length })}</span>
      </div>
      {d.reason && <div class="ask-purpose">{d.reason}</div>}
      <ul class="done-ask-list">
        {d.issues.map((x) => {
          const now = issueById.value.get(x.id)
          const status = now?.status || x.status
          return (
            <li key={x.id}>
              <label class={cls('done-ask-row', off.has(x.id) && 'off')}>
                <input type="checkbox" checked={!off.has(x.id)} disabled={!mineToAnswer || !!busy} onChange={() => toggle(x.id)} />
                <span title={statusLabel(status)}>
                  <StatusIcon status={status} />
                </span>
                <span class="done-ask-text">
                  <span class="done-ask-title">
                    <a class="done-ask-key mono" href={`#/i/${x.id}`}>
                      {now?.key || x.key}
                    </a>{' '}
                    {now?.title || x.title}
                  </span>
                  {x.project && <span class="done-ask-proj dim">{x.project}</span>}
                </span>
              </label>
            </li>
          )
        })}
      </ul>
      {mineToAnswer ? (
        <>
          <div class="ask-actions">
            <button class="btn primary" disabled={!!busy || ticked.length === 0} onClick={() => answer(false)}>
              {busy === 'confirm' ? <Spinner size={12} /> : <ICheck size={14} />}
              {ticked.length === d.issues.length ? t('Mark Done') : t('Mark {n} Done', { n: ticked.length })}
            </button>
            <button class="btn" disabled={!!busy} onClick={() => answer(true)}>
              {busy === 'decline' ? <Spinner size={12} /> : <IX size={14} />}
              {d.issues.length === 1 ? t('Keep it open') : t('Keep them open')}
            </button>
          </div>
          <div class="hint">{t('Nothing changes until you confirm. Home can’t confirm it for you.')}</div>
        </>
      ) : (
        <div class="hint">{t('Waiting for {name} to answer. You can only view this session.', { name: userName(owner) })}</div>
      )}
    </div>
  )
}

/** What came of the request, in a line. */
function DoneAskAnswered({ d, by }: { d: DoneAsk; by?: string }) {
  const declined = d.state === 'declined'
  const done = d.done?.length || 0
  const skipped = d.skipped?.length || 0
  const keys = (ids?: string[]) =>
    d.issues
      .filter((x) => !ids || ids.includes(x.id))
      .map((x) => x.key)
      .join(', ')
  let label = t('Kept them open: {n} issues', { n: d.issues.length })
  if (!declined) label = done === 1 ? t('Marked 1 issue Done') : t('Marked {n} issues Done', { n: done })
  return (
    <div class={cls('ask-done', (declined || done === 0) && 'denied')}>
      {declined ? <IX size={13} /> : <ICheck size={13} />}
      <span class="label">{label}</span>
      <span class="detail mono">{declined ? keys() : keys(d.done)}</span>
      {skipped > 0 && <span class="detail">{t('{n} left as they were: done, canceled or out of reach by then', { n: skipped })}</span>}
      {by && <span class="by dim small">{by === me.value?.id ? t('by you') : t('by {name}', { name: userName(by) })}</span>}
    </div>
  )
}
