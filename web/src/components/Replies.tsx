// Replies: the session's owner answers one of the agent's messages, or a
// passage of it they selected, in a message of theirs. What they reply to
// is quoted in the message box until the message is sent; the server then
// keeps it with the message and tells the agent (session/replies.go). Not
// the Comments tab's replies, which people write to each other.
import { signal, type Signal } from '@preact/signals'
import { useEffect, useRef } from 'preact/hooks'
import type { Item, Reply, Session } from '../types'
import { sessionById, toastError } from '../store'
import { agentName, cls } from '../util'
import { t } from '../i18n'
import { shown } from '../passage'
import { commentDraft, jumpTo } from './Comments'
import { IComment, IReply, IX } from './icons'

// ---------------------------------------------------------------- state

/** What the message being written replies to: the message item, or the
 *  passage quote of it. start is how the message starts, to show it. */
export interface ReplyDraft {
  item: string
  quote: string
  start: string
}

const MAX = 10 // (as the server's maxReplies)
const PREFIX = 'collie.replies.'
const lists = new Map<string, Signal<ReplyDraft[]>>()

function read(sid: string): ReplyDraft[] {
  try {
    const v = JSON.parse(localStorage.getItem(PREFIX + sid) || '[]')
    return Array.isArray(v) ? v.filter((x) => typeof x?.item === 'string' && typeof x.quote === 'string' && typeof x.start === 'string') : []
  } catch {
    return []
  }
}

/** What the message being written in the session replies to: a draft of
 *  this browser's, like the message's text. */
export function replyDrafts(sid: string): Signal<ReplyDraft[]> {
  let s = lists.get(sid)
  if (!s) lists.set(sid, (s = signal(read(sid))))
  return s
}

// Sent or changed in another tab of the browser: the same here.
addEventListener('storage', (e) => {
  const sid = e.key?.startsWith(PREFIX) ? e.key.slice(PREFIX.length) : ''
  const s = lists.get(sid)
  if (s) s.value = read(sid)
})

function put(sid: string, list: ReplyDraft[]) {
  replyDrafts(sid).value = list
  try {
    if (list.length) localStorage.setItem(PREFIX + sid, JSON.stringify(list))
    else localStorage.removeItem(PREFIX + sid)
  } catch (e) {
    toastError(e)
  }
}

type To = Pick<ReplyDraft, 'item' | 'quote'>
const same = (a: To, b: To) => a.item === b.item && a.quote === b.quote

/** Quotes a message of the agent's (or a passage of it) in the message box,
 *  and goes there. */
export function replyTo(s: Session, item: Item, quote = '') {
  const d = { item: item.id, quote: quote.length > 4000 ? quote.slice(0, 3999) + '…' : quote, start: (item.text || '').trim().slice(0, 400) }
  const list = replyDrafts(s.id).peek()
  if (!list.some((x) => same(x, d))) {
    if (list.length >= MAX) return toastError('one message can reply to at most 10 messages or passages')
    put(s.id, [...list, d])
  }
  // At once where the box is there: iPhones open the keyboard only from
  // within the tap. (The comment box may be in its place.)
  const focus = () => document.querySelector<HTMLTextAreaElement>('.composer-box textarea')?.focus()
  if (commentDraft.value?.sid === s.id) commentDraft.value = null
  if (document.querySelector('.composer-box textarea')) focus()
  else setTimeout(focus, 0)
}

/** Takes away what was sent (not what was added since). */
export function clearReplies(sid: string, sent: To[]) {
  put(sid, replyDrafts(sid).peek().filter((x) => !sent.some((y) => same(x, y))))
}

// ---------------------------------------------------------------- the chat

/** Reply to a message of the agent's (among its buttons). */
export function ReplyButton({ s, item, onDone }: { s: Session; item: Item; onDone: () => void }) {
  return (
    <button
      type="button"
      class="cmt-btn to-agent"
      title={t('Reply')}
      aria-label={t('Reply to this message')}
      onClick={(e) => {
        e.stopPropagation()
        replyTo(s, item)
        onDone()
      }}
    >
      <IReply size={14} />
      <span>{t('Reply')}</span>
    </button>
  )
}

/** The buttons for a passage selected in the chat: under it (at), or on a
 *  touch screen at the bottom of the chat, out of the way of the phone's
 *  own menu and handles, and near the thumb. */
export function SelectionBar({ at, onReply, onComment, onClose }: { at?: { x: number; y: number }; onReply?: () => void; onComment?: () => void; onClose: () => void }) {
  const bar = useRef<HTMLDivElement>(null)
  // The keyboard gets here from the selection (nothing has the focus then).
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const inside = bar.current?.contains(document.activeElement)
      if (!inside && document.activeElement !== document.body) return
      if (e.key === 'Tab' && !inside && !e.shiftKey) {
        e.preventDefault()
        bar.current?.querySelector('button')?.focus()
      } else if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  })
  const buttons = (
    <div
      ref={bar}
      class="sel-bar"
      role="group"
      aria-label={t('Selected text')}
      style={at && { left: Math.min(Math.max(at.x, 110), innerWidth - 110) + 'px', top: Math.min(at.y + 10, innerHeight - 120) + 'px' }}
      onPointerDown={(e) => e.preventDefault()}
    >
      {onReply && (
        <button type="button" onClick={onReply}>
          <IReply size={15} /> {t('Reply')}
        </button>
      )}
      {onComment && (
        <button type="button" onClick={onComment}>
          <IComment size={15} /> {t('Comment')}
        </button>
      )}
    </div>
  )
  return at ? buttons : <div class="sel-dock">{buttons}</div>
}

/** In the message box: what the message replies to. */
export function RepliesToSend({ s }: { s: Session }) {
  const list = replyDrafts(s.id).value
  if (!list.length) return null
  return (
    <ul class={cls('reply-chips', list.length > 2 && 'many')} aria-label={t('Replying to')}>
      {list.map((d) => {
        const q = shown(d.quote || d.start)
        const text = q.text.replace(/\n\s*\n/g, '\n')
        return (
          <li key={d.item + d.quote}>
            <IReply size={13} />
            <button type="button" class={cls('rq', q.code && 'mono')} title={t('Show the message')} onClick={() => showReplied(s.id, d.item, d.quote)}>
              {text}
            </button>
            <button type="button" class="icon-btn tiny" title={t('Remove')} aria-label={t('Remove the quote: {text}', { text: text.slice(0, 60) })} onClick={() => clearReplies(s.id, [d])}>
              <IX size={14} />
            </button>
          </li>
        )
      })}
    </ul>
  )
}

const showReplied = (sid: string, item: string, quote?: string) => (jumpTo.value = { sid, item, quote, at: Date.now() })

/** In a message that was sent: what it replies to. */
export function SentReplies({ sid, list }: { sid: string; list: Reply[] }) {
  const s = sessionById.value.get(sid)
  const to = t('Reply to {agent}', { agent: s ? agentName(s.agent, true) : t('the agent') })
  return (
    <div class="bq-re" role="group" aria-label={to}>
      <b>{to}</b>
      {list.map((r, i) => {
        const q = shown(r.text)
        const text = q.code ? q.text : q.text.replace(/\n\s*\n/g, '\n')
        return (
          <button key={i} type="button" class="bq" title={t('Show the message')} onClick={() => showReplied(sid, r.item, r.passage ? r.text : undefined)}>
            <span class={cls(q.code && 'mono')}>{text.slice(0, 600) + (r.cut || text.length > 600 ? '…' : '')}</span>
          </button>
        )
      })}
    </div>
  )
}
