import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks'
import { effect } from '@preact/signals'
import type { RefObject } from 'preact'
import type { Caps, Session } from '../types'
import { api, ApiError } from '../api'
import { me, modes, needsAntigravityLogin, needsClaudeAccount, needsCodexLogin, projectById, projectPaddock, timeline, toastError, userName } from '../store'
import { agentName, cls, isTouch, riskyMode, shortMode } from '../util'
import { t, ts } from '../i18n'
import { IClip, IQuote, ISend, IStop, IShield, IX, Spinner } from './icons'
import { findComment, quoteDraft } from './Comments'
import { clearSent, CommentsToSend, toSend } from './DiffComments'
import { clearReplies, RepliesToSend, replyDrafts } from './Replies'
import { withComments } from '../diffComments'
import { arrived, draft, putBack, setDraft, setUnanswered, takeOut, unanswered, type Unanswered } from '../draft'
import { Menu, Modal } from './ui'
import { Thumbs, attachBody, pastedFiles, useAttachments } from './attach'
import { SessionMeter } from './Usage'
import { ClaudeAccountNeeded } from './Checklist'
import { AntigravityLoginNeeded } from './AgentSignIns'
import { CodexLoginNeeded } from './Codex'
import { McpSignInButton } from './McpSignIn'

/** Keeps the composer's bar on one line with Send in view, measured on the
 *  device: where it doesn't fit, the meter leaves out the plan's window
 *  (unless nearly used up; its popover still shows it), then the word
 *  Context. Re-checked when the bar resizes or its contents change. */
function useFitBar(ref: RefObject<HTMLDivElement | null>) {
  useLayoutEffect(() => {
    const bar = ref.current
    if (!bar) return
    // What the bar's items take side by side; popovers don't count.
    const needed = () => {
      const gap = parseFloat(getComputedStyle(bar).columnGap) || 0
      let w = 0
      let n = 0
      for (const c of bar.children) {
        const r = c.getBoundingClientRect()
        if (!r.width && !c.classList.contains('grow')) continue
        if (!c.classList.contains('grow')) w += r.width
        n++
      }
      return w + gap * Math.max(0, n - 1)
    }
    const fit = () => {
      for (const f of ['', 'plan', 'label']) {
        bar.dataset.fit = f
        if (needed() <= bar.clientWidth) return
      }
    }
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(bar)
    const mo = new MutationObserver(fit)
    mo.observe(bar, { childList: true, subtree: true, characterData: true })
    return () => {
      ro.disconnect()
      mo.disconnect()
    }
  }, [])
}

/** Before a mode in which the agent asks nothing: what that lets it do. */
function RiskyModeConfirm({ label, hostRun, onYes, onClose }: { label: string; hostRun: boolean; onYes: () => void; onClose: () => void }) {
  return (
    <Modal title={t('Let it act without asking?')} onClose={onClose}>
      <div class="col gap">
        <p class="small">{t('In “{mode}”, the agent changes files and runs commands without asking you first, including ones that delete files, push to GitHub or send data out.', { mode: label })}</p>
        <p class="small dim">
          {hostRun
            ? t('This project runs on the server itself, so that reaches the server’s files too, as far as Collie’s own user can.')
            : t('It stays inside the project’s container, but what the container can reach (the project’s files, GitHub with your token) may be changed.')}
        </p>
        <div class="modal-actions">
          <button class="btn" onClick={onClose} autoFocus>
            {t('Cancel')}
          </button>
          <button class="btn danger" onClick={onYes}>
            {t('Allow without asking')}
          </button>
        </div>
      </div>
    </Modal>
  )
}

export function Composer({ session, caps }: { session: Session; caps: Caps }) {
  const text = draft(session.id).value
  const setText = (v: string) => setDraft(session.id, v)
  const { atts, setAtts, add: addFiles, remove, uploading } = useAttachments()
  const [sending, setSending] = useState(false)
  const [pick, setPick] = useState(0)
  const ta = useRef<HTMLTextAreaElement>(null)
  const file = useRef<HTMLInputElement>(null)
  const bar = useRef<HTMLDivElement>(null)
  useFitBar(bar)

  useEffect(() => setAtts([]), [session.id])

  useEffect(() => {
    const el = ta.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.4) + 'px'
  }, [text])

  const slash = useMemo(() => {
    const m = /^\/([\w:-]*)$/.exec(text)
    if (!m || !caps.commands?.length) return []
    const q = m[1].toLowerCase()
    return caps.commands.filter((c) => c.name.toLowerCase().includes(q)).slice(0, 8)
  }, [text, caps.commands])

  const running = session.status === 'running' || session.status === 'starting'
  // My agent would have no Claude account to run on (others' run on theirs).
  const [anyway, setAnyway] = useState(false)
  const mine = !session.owner || session.owner === me.value?.id
  const noAccount = !anyway && mine && needsClaudeAccount(session.projectId, session.agent)
  const noCodex = !anyway && mine && needsCodexLogin(session.projectId, session.agent)
  const noAgy = !anyway && mine && needsAntigravityLogin(session.projectId, session.agent)
  // Comments of the session quoted before the text (see Comments.tsx).
  const qd = quoteDraft.value
  const quotes = qd?.sid === session.id ? qd.ids.map((id) => findComment(session.id, id)).filter((x) => !!x) : []
  // Comments on the lines of the changes (see DiffComments.tsx).
  const notes = toSend(session.id)
  // What the message replies to (see Replies.tsx): it needs words of its own.
  const replies = replyDrafts(session.id).value
  const canSend = (text.trim().length > 0 || atts.length > 0 || quotes.length > 0 || notes.length > 0) && !uploading && !sending && !noAccount && !noCodex && !noAgy

  const submit = async () => {
    if (!canSend) return
    const sid = session.id
    const msg: Unanswered = { message: withComments(text, notes), text, since: session.updatedAt, notes: notes.map((n) => ({ id: n.id, text: n.text })), atts: atts.map((a) => a.id), replies }
    const body = { text: msg.message, ...attachBody(atts), quotes: quotes.map((q) => q.comment.id), replies: replies.map(({ item, quote }) => ({ item, quote })) }
    const sent = () => {
      if (quoteDraft.value?.sid === sid) quoteDraft.value = null
      clearSent(sid, notes)
      clearReplies(sid, replies)
    }
    setText('')
    setAtts([])
    setSending(true)
    setUnanswered(sid, null)
    try {
      await api('POST', `/api/sessions/${sid}/messages`, body)
      sent()
    } catch (e) {
      // Without the server's own no, it may be in the chat, now or in a moment.
      const refused = e instanceof ApiError && e.status < 500
      const came = () => !refused && arrived(msg, timeline(sid).items.peek())
      for (let i = 0; i < 15 && !refused && !came(); i++) await new Promise((r) => setTimeout(r, 100))
      if (came()) sent()
      else {
        toastError(e)
        putBack(sid, text) // (also when the chat isn't shown anymore)
        setAtts((now) => [...atts, ...now])
        if (!refused) setUnanswered(sid, msg)
      }
    } finally {
      setSending(false)
      if (!isTouch) ta.current?.focus()
    }
  }

  // A message put back for want of an answer turns up in the chat: it had arrived.
  useEffect(() => {
    let u = sending ? null : unanswered(session.id)
    if (!u) return
    return effect(() => {
      if (!u || !arrived(u, timeline(session.id).items.value)) return
      const { text, notes, replies, atts } = u
      u = null
      setUnanswered(session.id, null)
      takeOut(session.id, text)
      clearSent(session.id, notes)
      clearReplies(session.id, replies ?? [])
      setAtts((now) => now.filter((a) => !atts.includes(a.id)))
    })
  }, [session.id, sending])

  const interrupt = () => api('POST', `/api/sessions/${session.id}/interrupt`).catch(toastError)

  const onKey = (e: KeyboardEvent) => {
    if (slash.length) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        setPick((p) => (p + (e.key === 'ArrowDown' ? 1 : -1) + slash.length) % slash.length)
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
        e.preventDefault()
        setText('/' + slash[Math.min(pick, slash.length - 1)].name + ' ')
        setPick(0)
        return
      }
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && (!isTouch || e.metaKey || e.ctrlKey)) {
      e.preventDefault()
      submit()
    }
    if (e.key === 'Escape' && running) interrupt()
  }

  const modeList = modes.value[session.agent] || []
  const modeLabel = shortMode(session.mode)
  const [risky, setRisky] = useState<string | null>(null)
  const patchMode = (mode: string) => api('PATCH', `/api/sessions/${session.id}`, { mode }).catch(toastError)
  const setMode = (mode: string) => (riskyMode(mode) && !riskyMode(session.mode) ? setRisky(mode) : patchMode(mode))

  return (
    <div
      class="composer"
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault()
        if (e.dataTransfer?.files) addFiles(e.dataTransfer.files)
      }}
    >
      {slash.length > 0 && (
        <div class="slash">
          {slash.map((c, i) => (
            <button
              key={c.name}
              class={cls('slash-item', i === pick && 'on')}
              onMouseDown={(e) => {
                e.preventDefault()
                setText('/' + c.name + ' ')
                ta.current?.focus()
              }}
            >
              <span class="mono">/{c.name}</span>
              {c.hint && <span class="dim mono small"> {c.hint}</span>}
              {c.description && <span class="dim small desc">{c.description}</span>}
            </button>
          ))}
        </div>
      )}
      {noAccount && <ClaudeAccountNeeded projectId={session.projectId} sendAnyway={() => setAnyway(true)} />}
      {noCodex && <CodexLoginNeeded paddock={projectPaddock(session.projectId)} sendAnyway={() => setAnyway(true)} />}
      {noAgy && <AntigravityLoginNeeded paddock={projectPaddock(session.projectId)} sendAnyway={() => setAnyway(true)} />}
      <div class="composer-box">
        {quotes.map(({ comment: c }) => (
          <div key={c.id} class="chip-to q">
            <IQuote size={13} />
            <span>
              {t('{name}’s comment', { name: userName(c.by) })}: {c.text}
            </span>
            <button
              class="icon-btn tiny"
              aria-label={t('Remove')}
              title={t('Remove')}
              onClick={() => (quoteDraft.value = { sid: session.id, ids: (quoteDraft.value?.ids || []).filter((x) => x !== c.id) })}
            >
              <IX size={14} />
            </button>
          </div>
        ))}
        <RepliesToSend s={session} />
        <CommentsToSend sid={session.id} />
        <Thumbs atts={atts} remove={remove} />
        <textarea
          ref={ta}
          rows={1}
          value={text}
          placeholder={session.status === 'waiting' ? t('Reply to decline with instructions…') : running ? t('Send a follow-up…') : t('Message {agent}…', { agent: agentName(session.agent, true) })}
          onInput={(e) => {
            setText((e.target as HTMLTextAreaElement).value)
            setPick(0)
          }}
          onKeyDown={onKey}
          onPaste={(e) => {
            const files = pastedFiles(e)
            if (files.length) {
              e.preventDefault()
              addFiles(files)
            }
          }}
        />
        <div class="composer-bar" ref={bar}>
          <button class="icon-btn" onClick={() => file.current?.click()} aria-label={t('Attach files')} title={t('Attach files')}>
            <IClip size={18} />
          </button>
          <input ref={file} type="file" multiple hidden onChange={(e) => {
            const t = e.target as HTMLInputElement
            if (t.files) addFiles(t.files)
            t.value = ''
          }} />
          <Menu
            label={t('Permissions: {mode}', { mode: modeLabel })}
            trigger={
              <span class={cls('mode-chip', session.mode)}>
                <IShield size={13} />
                {modeLabel}
              </span>
            }
            items={modeList.map((m) => ({ label: ts(m.label), checked: m.id === session.mode, onClick: () => setMode(m.id) }))}
            up
          />
          <McpSignInButton s={session} />
          <span class="grow" />
          <SessionMeter s={session} up />
          {running && !canSend ? (
            <button class="send stop" onClick={interrupt} aria-label={t('Stop')} title={t('Stop (Esc)')}>
              <IStop size={14} />
            </button>
          ) : (
            <button class="send" disabled={!canSend} onClick={submit} aria-label={t('Send')} title={t('Send (Enter)')}>
              {sending ? <Spinner size={14} /> : <ISend size={17} />}
            </button>
          )}
        </div>
      </div>
      {quotes.length > 0 && <div class="chint">{t('The quoted comments go to the agent as part of your message.')}</div>}
      {risky && (
        <RiskyModeConfirm
          label={ts(modeList.find((m) => m.id === risky)?.label || risky)}
          hostRun={projectById.value.get(session.projectId)?.runtime !== 'container'}
          onClose={() => setRisky(null)}
          onYes={() => {
            setRisky(null)
            patchMode(risky)
          }}
        />
      )}
    </div>
  )
}
