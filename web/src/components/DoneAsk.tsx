import { signal, type Signal } from '@preact/signals'
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'preact/hooks'
import type { DoneAsk, Item, Session } from '../types'
import { api } from '../api'
import { seen } from '../asked'
import { issueById, me, timeline, toastError, userName } from '../store'
import { cls, isTouch } from '../util'
import { t } from '../i18n'
import { ICheck, IChevron, IIssues, IX, Spinner } from './icons'
import { StatusIcon, statusLabel } from './Issues'

// A Home agent's requests to mark issues Done. Each is a card in its
// conversation, where Home asked. Home goes on without the answer, so the
// card is soon far up: those still open are also in a bar above the
// composer (DoneAsksBar), which opens in place to answer them.

/** A request as I am answering it: the issues I unticked, and the answer on
 *  its way. Shared, so that its card and the bar always show the same. */
interface Draft {
  off: Signal<ReadonlySet<string>>
  busy: Signal<'' | 'confirm' | 'decline'>
}
const drafts = new Map<string, Draft>()
function draft(id: string): Draft {
  let d = drafts.get(id)
  if (!d) drafts.set(id, (d = { off: signal(new Set()), busy: signal('') }))
  return d
}

/** A request where Home asked, or once answered, what came of it. */
export function DoneAskCard({ item, sid, owner }: { item: Item; sid: string; owner?: string }) {
  const d = item.doneAsk!
  if (d.state !== 'pending') return <DoneAskAnswered d={d} by={item.by} />
  return (
    <div class="card ask done-ask">
      <DoneAskForm item={item} sid={sid} owner={owner} />
    </div>
  )
}

/** A request to answer. Collie changes nothing until I confirm it here
 *  (Home can't): every issue starts ticked, I untick those I don't want,
 *  then confirm, or decline. onAnswer: called as I do; false: not now. */
function DoneAskForm({ item, sid, owner, onAnswer }: { item: Item; sid: string; owner?: string; onAnswer?: () => boolean }) {
  const d = item.doneAsk!
  const head = useId()
  const { off: offSig, busy: busySig } = draft(item.id)
  const off = offSig.value
  const busy = busySig.value
  const mineToAnswer = !owner || owner === me.value?.id
  // (From when I last had the conversation open: maybe answered since.)
  const old = timeline(sid).kept.value
  const ticked = d.issues.filter((x) => !off.has(x.id))

  const toggle = (id: string) => {
    const next = new Set(off)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    offSig.value = next
  }
  const answer = async (decline: boolean) => {
    if (onAnswer?.() === false) return
    busySig.value = decline ? 'decline' : 'confirm'
    try {
      await api('POST', `/api/sessions/${sid}/done-asks/${item.id}`, decline ? { decline: true } : { confirm: ticked.map((x) => x.id) })
    } catch (e) {
      toastError(e)
    } finally {
      busySig.value = ''
    }
  }
  return (
    <div role="group" aria-labelledby={head}>
      <div class="card-head">
        <IIssues size={15} />
        <span id={head}>{d.issues.length === 1 ? t('Home asks to mark this issue Done') : t('Home asks to mark these {n} issues Done', { n: d.issues.length })}</span>
      </div>
      {d.reason && <div class="ask-purpose">{seen(d.reason)}</div>}
      <ul class="done-ask-list">
        {d.issues.map((x) => {
          const now = issueById.value.get(x.id)
          const status = now?.status || x.status
          return (
            <li key={x.id}>
              <label class={cls('done-ask-row', off.has(x.id) && 'off')}>
                <input type="checkbox" checked={!off.has(x.id)} disabled={!mineToAnswer || !!busy || old} onChange={() => toggle(x.id)} />
                <span title={statusLabel(status)}>
                  <StatusIcon status={status} />
                </span>
                <span class="done-ask-text">
                  <span class="done-ask-title">
                    <a class="done-ask-key mono" href={`#/i/${x.id}`}>
                      {now?.key || x.key}
                    </a>{' '}
                    {seen(now?.title || x.title)}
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
            <button class="btn primary" disabled={!!busy || old || ticked.length === 0} onClick={() => answer(false)}>
              {busy === 'confirm' ? <Spinner size={12} /> : <ICheck size={14} />}
              {ticked.length === d.issues.length ? t('Mark Done') : t('Mark {n} Done', { n: ticked.length })}
            </button>
            <button class="btn" disabled={!!busy || old} onClick={() => answer(true)}>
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

/** How long (ms) an answer isn't taken after the bar opened or a card in it
 *  went: another card's buttons are then where one just tapped, and the
 *  second tap of a double tap isn't meant for them. */
const SETTLE = 400

/** Above the composer, while requests wait for an answer: a line that says
 *  so, however far the conversation has gone on, and opens to answer them
 *  without leaving where one reads. */
export function DoneAsksBar({ s }: { s: Session }) {
  const asks = timeline(s.id).doneAsks.value
  const [open, setOpen] = useState(false)
  const list = useId()
  const head = useRef<HTMLButtonElement>(null)
  const moved = useRef(0)
  const had = useRef(0)
  const answered = useRef('')
  const n = asks.length
  // Nothing waits any more: what comes next is folded again.
  useEffect(() => {
    if (!n) setOpen(false)
  }, [n])
  useLayoutEffect(() => {
    // (Not as one more comes: it goes below.)
    if (n <= had.current) moved.current = performance.now()
    had.current = n
    if (!answered.current || asks.some((x) => x.id === answered.current)) return
    answered.current = ''
    // The button pressed went with its card: the focus goes on from here,
    // unless it is somewhere else by now.
    if (document.activeElement && document.activeElement !== document.body) return
    if (n) head.current?.focus({ preventScroll: true })
    else if (!isTouch) document.querySelector<HTMLTextAreaElement>('.composer-box textarea')?.focus()
  }, [asks, open])
  const label = !n ? '' : n === 1 ? t('1 request to mark Done is waiting') : t('{n} requests to mark Done are waiting', { n })
  const keys = asks.flatMap((x) => x.doneAsk!.issues.map((i) => issueById.value.get(i.id)?.key || i.key))
  const onAnswer = (id: string) => {
    if (performance.now() - moved.current < SETTLE) return false
    answered.current = id
    return true
  }
  return (
    <>
      <span class="sr-only" role="status">
        {label}
      </span>
      {n > 0 && (
        <div class={cls('done-bar', open && 'open')}>
          <div class="done-bar-card">
            <button class="done-bar-head" onClick={() => setOpen(!open)} aria-expanded={open} aria-controls={open ? list : undefined} ref={head}>
              <IIssues size={14} />
              <span class="done-bar-n">{label}</span>
              <span class="done-bar-keys">{!open && [...new Set(keys)].slice(0, 12).join(', ')}</span>
              <IChevron size={13} class="chev" />
            </button>
            {open && (
              // (role: Safari drops a list's without bullets)
              <ul class="done-bar-list" role="list" id={list}>
                {asks.map((x) => (
                  <li key={x.id} class="done-ask">
                    <DoneAskForm item={x} sid={s.id} owner={s.owner} onAnswer={() => onAnswer(x.id)} />
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      )}
    </>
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
