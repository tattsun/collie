// Comments: the people who can see a session talk about it among
// themselves, in threads about the session or one of its timeline items
// (a message, a reply, files the agent showed). They never reach the agent:
// only the session's owner can quote one in a message of theirs (the
// composer then sends it along). See the server's session/comments.go.
import { signal } from '@preact/signals'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import type { Comment, Item, Session, Thread } from '../types'
import { api } from '../api'
import { go, groupById, me, mine, projectById, timeline, toastError, userById, userName, users } from '../store'
import { ago, cls, isTouch } from '../util'
import { t } from '../i18n'
import { ICheck, IComment, IMore, IQuote, IReply, ISend, IUsers, IX, Spinner } from './icons'
import { Menu, Segmented } from './ui'
import { ReactButton, ReactionRow } from './Reactions'
import { useComposition } from '../ime'

// ---------------------------------------------------------------- state

/** What a new comment is about: a reply in a thread, else a timeline item
 *  (and a passage of its text). None: the session as a whole. */
export type Target = { thread: string; label: string } | { item: string; label: string; quote?: string }

/** What the comment being written is about. In the session's owner's
 *  chat, the composer writes comments (not messages) while this is set for
 *  the session with a target; other people's sessions only take comments
 *  (about the whole session without one). */
export const commentDraft = signal<{ sid: string; to: Target | null } | null>(null)

/** Comments the owner is quoting in the message they're writing. */
export const quoteDraft = signal<{ sid: string; ids: string[] } | null>(null)

/** A timeline item or thread to scroll to in the chat (Timeline does). */
export const jumpTo = signal<{ sid: string; item: string; thread?: string; at: number } | null>(null)

/** When I had last caught up with the session's comments as I opened it:
 *  later comments of others are marked new. */
export const commentsNewSince = signal<{ sid: string; at: number } | null>(null)

/** Whether the owner's chat composer writes a comment (see commentDraft). */
export const ownerCommenting = (sid: string) => commentDraft.value?.sid === sid && !!commentDraft.value.to

export function writeComment(s: Session, to: Target | null) {
  commentDraft.value = { sid: s.id, to }
  // The composer is at the bottom of the chat and the Comments tab.
  setTimeout(() => document.querySelector<HTMLTextAreaElement>('.cbox textarea')?.focus(), 0)
}

export function quoteInMessage(s: Session, c: Comment) {
  const cur = quoteDraft.value?.sid === s.id ? quoteDraft.value.ids : []
  if (!cur.includes(c.id)) quoteDraft.value = { sid: s.id, ids: [...cur, c.id] }
  // The message composer, in the chat.
  if (commentDraft.value?.sid === s.id) commentDraft.value = null
  go(`#/s/${s.id}`, { replace: true })
  setTimeout(() => document.querySelector<HTMLTextAreaElement>('.composer-box textarea')?.focus(), 0)
}

/** Whether comments are a thing in this session: only group projects
 *  share sessions (my own projects and Home are mine alone). */
export function commentsOn(s: Session): boolean {
  const p = projectById.value.get(s.projectId)
  return !!p?.ownerGroup && !p.home && (!!s.shared || !!s.commentAt)
}

/** The people who can see the session (and so read and get its comments). */
export function viewers(s: Session): string[] {
  const out = new Set<string>()
  if (s.owner) out.add(s.owner)
  const p = projectById.value.get(s.projectId)
  if (s.shared && p?.ownerGroup) for (const id of Object.keys(groupById.value.get(p.ownerGroup)?.members || {})) out.add(id)
  return [...out]
}

export function findComment(sid: string, cid: string): { thread: Thread; comment: Comment } | null {
  for (const th of timeline(sid).threads.value) {
    const c = th.comments.find((x) => x.id === cid)
    if (c) return { thread: th, comment: c }
  }
  return null
}

export function upsertThread(sid: string, th: Thread) {
  const tl = timeline(sid)
  const list = tl.threads.value.slice()
  const i = list.findIndex((x) => x.id === th.id)
  if (i >= 0) list[i] = th
  else list.push(th)
  tl.threads.value = list
}

/** What a thread is about, in a few words. */
export function anchorLabel(th: Thread): string {
  const a = th.anchor
  if (a.quote) return a.quote
  if (a.label) return a.label
  if (a.kind === 'media') return t('Files the agent showed')
  return a.item ? t('A message') : t('The whole session')
}

// ---------------------------------------------------------------- bits

const AVATAR_COLORS = ['#b45309', '#1d4ed8', '#0f766e', '#7c3aed', '#be123c', '#4d7c0f', '#0369a1', '#9d174d']

export function Avatar({ uid, small }: { uid: string; small?: boolean }) {
  const name = userName(uid)
  let h = 0
  for (const ch of uid) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return (
    <span class={cls('av', small && 'small')} style={{ background: AVATAR_COLORS[h % AVATAR_COLORS.length] }} aria-hidden="true">
      {[...name][0]?.toUpperCase() || '?'}
    </span>
  )
}

const MENTION = /(^|[^\w.@-])@([A-Za-z0-9][\w.-]*[\w-]|[A-Za-z0-9])/g

/** A comment's text, with @login shown as the person's name. */
function CommentText({ text }: { text: string }) {
  const parts: ComponentChildren[] = []
  const byLogin = new Map(users.value.map((u) => [u.name, u]))
  let last = 0
  for (const m of text.matchAll(MENTION)) {
    const u = byLogin.get(m[2])
    if (!u) continue
    const at = m.index! + m[1].length
    parts.push(text.slice(last, at))
    parts.push(
      <span class="mention" title={'@' + u.name}>
        @{u.displayName || u.name}
      </span>,
    )
    last = at + 1 + m[2].length
  }
  parts.push(text.slice(last))
  return <div class="cm-t">{parts}</div>
}

/** The logins a comment names that can see the session. */
function mentionsIn(text: string, s: Session): string[] {
  const can = new Set(viewers(s))
  const out: string[] = []
  const byLogin = new Map(users.value.map((u) => [u.name, u]))
  for (const m of text.matchAll(MENTION)) {
    const u = byLogin.get(m[2])
    if (u && can.has(u.id) && u.id !== me.value?.id && !out.includes(u.id)) out.push(u.id)
  }
  return out
}

/** A comment, with what its author (and the session's owner) can do with it. */
function CommentRow({ s, th, c }: { s: Session; th: Thread; c: Comment }) {
  const [editing, setEditing] = useState(false)
  const [text, setText] = useState(c.text)
  const [busy, setBusy] = useState(false)
  const own = mine(s)
  const myComment = c.by === me.value?.id
  const since = commentsNewSince.value
  const isNew = !myComment && since?.sid === s.id && c.ts > since.at
  const save = async () => {
    setBusy(true)
    try {
      upsertThread(s.id, await api<Thread>('PATCH', `/api/sessions/${s.id}/comments/${c.id}`, { text, mentions: mentionsIn(text, s) }))
      setEditing(false)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const del = async () => {
    if (!confirm(myComment ? t('Delete your comment?') : t('Delete {name}’s comment?', { name: userName(c.by) }))) return
    await api('DELETE', `/api/sessions/${s.id}/comments/${c.id}`).catch(toastError)
  }
  const items = [
    ...(myComment ? [{ label: t('Edit'), onClick: () => (setText(c.text), setEditing(true)) }] : []),
    ...(myComment || own ? [{ label: t('Delete'), danger: true, onClick: del }] : []),
  ]
  return (
    <div class="cm" id={`c-${c.id}`}>
      <Avatar uid={c.by} />
      <div class="cm-body">
        <div class="cm-h">
          <b>{userName(c.by)}</b>
          <time title={new Date(c.ts).toLocaleString()}>{ago(c.ts)}</time>
          {c.edited && <span class="faint">{t('(edited)')}</span>}
          {isNew && <span class="new-dot" title={t('New')} />}
          <span class="grow" />
          <ReactButton s={s} target={{ comment: c.id }} list={c.reactions} class="cm-rx" />
          {items.length > 0 && <Menu align="right" label={t('Comment menu')} trigger={<IMore size={15} />} items={items} />}
        </div>
        {editing ? (
          <div class="cm-edit">
            <textarea class="input" rows={3} value={text} onInput={(e) => setText((e.target as HTMLTextAreaElement).value)} />
            <div class="row gap">
              <button class="btn small" onClick={() => setEditing(false)}>
                {t('Cancel')}
              </button>
              <button class="btn small primary" disabled={busy || !text.trim()} onClick={save}>
                {busy && <Spinner size={11} />} {t('Save')}
              </button>
            </div>
          </div>
        ) : (
          <CommentText text={c.text} />
        )}
        <ReactionRow s={s} target={{ comment: c.id }} list={c.reactions} />
        {c.quotedIn ? (
          <button class="qmark" onClick={() => showInChat(s, c.quotedIn!)}>
            <IQuote size={12} /> {own ? t('You quoted it in a message') : t('{name} quoted it in a message', { name: userName(s.owner) })}
          </button>
        ) : (
          own &&
          !myComment && (
            <button class="lbtn quote" onClick={() => quoteInMessage(s, c)}>
              <IQuote size={12} /> {t('Quote in message')}
            </button>
          )
        )}
      </div>
    </div>
  )
}

export function showInChat(s: Session, item: string, thread?: string) {
  jumpTo.value = { sid: s.id, item, thread, at: Date.now() }
  go(`#/s/${s.id}`, { replace: true })
}

/** A thread: its comments, and replying and resolving. */
export function ThreadView({ s, th, head, collapsible }: { s: Session; th: Thread; head?: ComponentChildren; collapsible?: boolean }) {
  const resolved = !!th.resolvedAt
  const [open, setOpen] = useState(!resolved)
  useEffect(() => setOpen(!resolved), [resolved])
  const meId = me.value?.id
  const canResolve = mine(s) || th.comments.some((c) => c.by === meId)
  const resolve = (v: boolean) => api<Thread>('POST', `/api/sessions/${s.id}/threads/${th.id}/resolve`, { resolved: v }).then((x) => upsertThread(s.id, x), toastError)
  if (collapsible && resolved && !open) {
    return (
      <button class="thread-folded" onClick={() => setOpen(true)}>
        <ICheck size={12} /> {t('Resolved thread · {n} comments', { n: th.comments.length })}
      </button>
    )
  }
  return (
    <div class={cls('thread', resolved && 'resolved')} id={`th-${th.id}`}>
      {head}
      {th.anchor.quote && (
        <div class="anchor-q">
          <IQuote size={11} /> <span>{th.anchor.quote}</span>
        </div>
      )}
      {th.comments.map((c) => (
        <CommentRow key={c.id} s={s} th={th} c={c} />
      ))}
      <div class="th-foot">
        <button class="lbtn" onClick={() => writeComment(s, { thread: th.id, label: anchorLabel(th) })}>
          <IReply size={13} /> {t('Reply')}
        </button>
        {canResolve &&
          (resolved ? (
            <button class="lbtn" onClick={() => resolve(false)}>
              {t('Reopen')}
            </button>
          ) : (
            <button class="lbtn" onClick={() => resolve(true)}>
              <ICheck size={13} /> {t('Resolve')}
            </button>
          ))}
        {resolved && <span class="faint small">{t('Resolved by {name}', { name: userName(th.resolvedBy) })}</span>}
      </div>
    </div>
  )
}

/** The threads about a timeline item, under it in the chat. */
export function ItemThreads({ s, list }: { s: Session; list: Thread[] }) {
  return (
    <div class="item-threads">
      {list.map((th) => (
        <ThreadView key={th.id} s={s} th={th} collapsible />
      ))}
    </div>
  )
}

/** Comment on a timeline item (in its corner). */
export function CommentOn({ s, item, count, label }: { s: Session; item: Item; count?: number; label: string }) {
  return (
    <button
      class={cls('cmt-btn', !count && 'empty')}
      title={t('Comment')}
      aria-label={t('Comment')}
      onClick={(e) => {
        e.stopPropagation()
        const th = timeline(s.id).threads.value.find((x) => x.anchor.item === item.id && !x.anchor.quote)
        writeComment(s, th ? { thread: th.id, label: anchorLabel(th) } : { item: item.id, label })
      }}
    >
      <IComment size={14} />
      {!!count && count}
    </button>
  )
}

/** What a timeline item is called in the comment composer's chip. */
export function itemLabel(it: Item): string {
  if (it.kind === 'media') {
    const m = it.media?.[0]
    return m?.caption || m?.name || t('Files the agent showed')
  }
  const text = (it.text || '').replace(/\s+/g, ' ').trim()
  return text.length > 60 ? text.slice(0, 59) + '…' : text
}

// ---------------------------------------------------------------- composer

const draftKey = (sid: string) => `collie.cdraft.${sid}`

/** Writes a comment: a blue box, apart from the agent's composer. */
export function CommentComposer({ s }: { s: Session }) {
  const d = commentDraft.value
  const to = d?.sid === s.id ? d.to : null
  const [text, setTextOnly] = useState(() => localStorage.getItem(draftKey(s.id)) || '')
  const [busy, setBusy] = useState(false)
  const [pick, setPick] = useState(0)
  const ta = useRef<HTMLTextAreaElement>(null)
  const ime = useComposition(ta)

  useEffect(() => setTextOnly(localStorage.getItem(draftKey(s.id)) || ''), [s.id])
  // Saved as it changes: the chat and the Comments tab each have a box,
  // and switching tabs right after typing must not lose the last of it.
  const setText = (v: string) => {
    setTextOnly(v)
    if (v) localStorage.setItem(draftKey(s.id), v)
    else localStorage.removeItem(draftKey(s.id))
  }
  useEffect(() => {
    const el = ta.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.35) + 'px'
  }, [text])

  // @ names someone who can see the session.
  const people = useMemo(() => {
    const m = /(^|[^\w.@-])@([\w.-]*)$/.exec(text)
    if (!m) return []
    const q = m[2].toLowerCase()
    return viewers(s)
      .filter((id) => id !== me.value?.id)
      .map((id) => userById.value.get(id))
      .filter((u) => !!u && (u.name.toLowerCase().startsWith(q) || (u.displayName || '').toLowerCase().includes(q)))
      .slice(0, 6) as { id: string; name: string; displayName: string }[]
  }, [text, s])
  const mention = (login: string) => {
    ime.settle()
    setText(text.replace(/@([\w.-]*)$/, '@' + login + ' '))
    setPick(0)
    ta.current?.focus()
  }

  // (The owner's chat then shows the message composer again.)
  const clearTo = () => (commentDraft.value = null)
  const send = async () => {
    const body = text.trim()
    if (!body || busy) return
    // The box keeps what was shown, in case posting fails.
    ime.settle()
    setText(text)
    setBusy(true)
    try {
      const req: Record<string, unknown> = { text: body, mentions: mentionsIn(body, s) }
      if (to && 'thread' in to) req.thread = to.thread
      else if (to) {
        req.item = to.item
        if (to.quote) req.quote = to.quote
      }
      const th = await api<Thread>('POST', `/api/sessions/${s.id}/comments`, req)
      upsertThread(s.id, th)
      setText('')
      if (commentDraft.value?.sid === s.id) commentDraft.value = null
      // Show where it went.
      setTimeout(() => document.getElementById(`th-${th.id}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }), 50)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const onKey = (e: KeyboardEvent) => {
    if (people.length) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        setPick((p) => (p + (e.key === 'ArrowDown' ? 1 : -1) + people.length) % people.length)
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
        e.preventDefault()
        mention(people[Math.min(pick, people.length - 1)].name)
        return
      }
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && (!isTouch || e.metaKey || e.ctrlKey)) {
      e.preventDefault()
      send()
    }
    if (e.key === 'Escape' && to) clearTo()
  }
  const shared = !!s.shared
  return (
    <div class="ccomp">
      {people.length > 0 && (
        <div class="slash">
          {people.map((u, i) => (
            <button
              key={u.id}
              class={cls('slash-item', i === pick && 'on')}
              onMouseDown={(e) => {
                e.preventDefault()
                mention(u.name)
              }}
            >
              <Avatar uid={u.id} small /> <span>{u.displayName || u.name}</span> <span class="dim mono small">@{u.name}</span>
            </button>
          ))}
        </div>
      )}
      <div class="cbox">
        {to && (
          <div class="chip-to">
            {'thread' in to ? <IReply size={13} /> : to.quote ? <IQuote size={13} /> : <IComment size={13} />}
            <span>
              {'thread' in to
                ? t('Reply in the thread on “{what}”', { what: to.label })
                : to.quote
                  ? to.quote
                  : t('Comment on “{what}”', { what: to.label })}
            </span>
            <button class="icon-btn tiny" onClick={clearTo} aria-label={t('Cancel')} title={t('Cancel')}>
              <IX size={14} />
            </button>
          </div>
        )}
        <textarea
          ref={ta}
          rows={1}
          value={text}
          placeholder={to ? t('Write a comment…') : t('Comment on the whole session…')}
          onInput={(e) => {
            setText((e.target as HTMLTextAreaElement).value)
            setPick(0)
          }}
          onKeyDown={onKey}
          {...ime.props}
        />
        <div class="composer-bar">
          <button class="icon-btn at" onClick={() => (ime.settle(), setText(text + (text && !/\s$/.test(text) ? ' @' : '@')), ta.current?.focus())} aria-label={t('Mention someone')} title={t('Mention someone')}>
            @
          </button>
          <span class="grow" />
          <button class="send cm" disabled={!text.trim() || busy} onClick={send} aria-label={t('Post comment')} title={t('Post comment')}>
            {busy ? <Spinner size={14} /> : <ISend size={17} />}
          </button>
        </div>
      </div>
      <div class="chint">{shared ? t('People who can see this session see it. It doesn’t go to the agent.') : t('Only you see it: the session isn’t shared. It doesn’t go to the agent.')}</div>
    </div>
  )
}

// ---------------------------------------------------------------- the Comments tab

export function CommentsView({ s }: { s: Session }) {
  const threads = timeline(s.id).threads.value
  const open = threads.filter((x) => !x.resolvedAt)
  const [filter, setFilter] = useState<'open' | 'resolved' | 'all'>('open')
  const shown = (filter === 'open' ? open : filter === 'resolved' ? threads.filter((x) => x.resolvedAt) : threads)
    .slice()
    .sort((a, b) => b.updatedAt - a.updatedAt)
  return (
    <div class="comments-tab">
      <div class="comments-list">
        <div class="comments-inner">
          {threads.length > 0 && (
            <Segmented
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'open', label: t('Open {n}', { n: open.length }) },
                { value: 'resolved', label: t('Resolved {n}', { n: threads.length - open.length }) },
                { value: 'all', label: t('All {n}', { n: threads.length }) },
              ]}
            />
          )}
          {threads.length === 0 && (
            <div class="empty-chat dim">
              <IComment size={20} />
              <p>{t('No comments yet.')}</p>
              <p class="small">
                {mine(s)
                  ? t('People who can see this session can comment on it, on the agent’s replies and on files it showed. Comments don’t go to the agent; you can quote one in a message.')
                  : t('Comment on the session, on the agent’s replies (select some text) or on files it showed. Comments don’t go to the agent; {name} can quote one in a message.', { name: userName(s.owner) })}
              </p>
            </div>
          )}
          {threads.length > 0 && shown.length === 0 && <p class="dim small pad">{filter === 'open' ? t('No open threads.') : t('No resolved threads.')}</p>}
          {shown.map((th) => (
            <div key={th.id} class="tcard">
              <div class="tc-anchor">
                {th.anchor.media ? (
                  <img class="thumb" src={`/api/uploads/${encodeURIComponent(th.anchor.media)}`} alt="" loading="lazy" />
                ) : th.anchor.item ? (
                  <IComment size={13} />
                ) : (
                  <IUsers size={13} />
                )}
                {/* the passage of a quote thread shows in the thread itself */}
                <span>{th.anchor.item ? th.anchor.label || anchorLabel(th) : t('The whole session')}</span>
                {th.anchor.item && (
                  <button class="go" onClick={() => showInChat(s, th.anchor.item!, th.id)}>
                    {t('Show in chat')} ›
                  </button>
                )}
              </div>
              <ThreadView s={s} th={th} />
            </div>
          ))}
        </div>
      </div>
      <div class="composer">
        <CommentComposer s={s} />
      </div>
    </div>
  )
}

/** The Comments tab's label: open threads, and whether there's news. */
export function CommentsTabLabel({ s }: { s: Session }) {
  return (
    <>
      <IComment size={14} /> {t('Comments')}
      {!!(s.threads || s.commentsUnread) && <span class={cls('cnt', !!s.commentsUnread && 'hot')}>{s.commentsUnread || s.threads}</span>}
    </>
  )
}
