import { memo } from 'preact/compat'
import { createContext, type ComponentChildren } from 'preact'
import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState } from 'preact/hooks'
import { computed, type ReadonlySignal } from '@preact/signals'
import type { Item, Session, Ask, PlanStep, Note, Question, Reaction, Thread } from '../types'
import { antigravityStatusIn, clock, codexStatusIn, go, me, mine, projectById, projectPaddock, scheduleById, sessionById, signInsPage, timeline, toast, toastError, userName } from '../store'
import { api } from '../api'
import { mathReady, renderBlocks } from '../markdown'
import { showBlocks } from '../blocks'
import { diagramsDrawn } from '../diagram'
import { parseDiff, diffStats, type DiffLine } from '../diff'
import { readComments } from '../diffComments'
import { SentComments } from './DiffComments'
import { describeTool, riskLabel, riskTags } from './tools'
import { AskDetail, MaskedNote, Seen, askHead, editLines, useAsWritten } from './AskDetail'
import { seen } from '../asked'
import { ancestors, arrange, type Tree } from '../timelineTree'
import { followsAfter, placeAt, type Place, type Stick } from '../timelineScroll'
import { clockTime, cls, copyText, duration, firstLine, isTouch, shortMode } from '../util'
import { AutoMessage, LimitNotice } from './AutoContinue'
import { stopReports, unwatch } from './Follows'
import { fmtWhen } from '../schedule'
import { t, ts } from '../i18n'
import { ICheck, IX, IChevron, IBrain, IShield, IDown, IStop, IBell, IBot, IClock, Spinner } from './icons'
import { MediaCard, Thumbstrip, imagesAsMedia, openMedia } from './Media'
import { FileChips } from './attach'
import { rich, Shimmer } from './ui'
import { deniedProfile } from '../awsConfig'
import { CommentOn, ItemThreads, commentsOn, itemLabel, jumpTo, writeComment } from './Comments'
import { IHelp } from './icons'
import { ReplyButton, replyTo, SelectionBar, SentReplies } from './Replies'
import { findPassage, passage } from '../passage'
import { ReactButton, ReactionRow } from './Reactions'
import { AntigravitySignInButton } from './AgentSignIns'
import { CodexSignInButton } from './Codex'
import { DoneAskCard } from './DoneAsk'
import { sessionUsage } from './Usage'

// ---------------------------------------------------------------- shared bits

function onMdClick(e: MouseEvent) {
  const el = e.target as HTMLElement
  if (el.dataset && 'copy' in el.dataset) {
    const code = el.closest('.code')?.querySelector('code')?.textContent || ''
    copyText(code).then((ok) => {
      el.textContent = ok ? t('Copied') : t('Failed')
      setTimeout(() => (el.textContent = t('Copy')), 1200)
    })
  }
}

export function Markdown({ text, class: c }: { text: string; class?: string }) {
  // Drawn again when KaTeX has loaded, for the formulas shown as TeX till
  // then, as diagrams are drawn (diagram.ts), and as its code gets its
  // colors (codeColors.ts): computed notes which of them this text waits for.
  const blocks = useMemo(() => computed(() => renderBlocks(text)), [text]).value
  const el = useRef<HTMLDivElement>(null)
  const was = useRef<string[] | null>(null)
  useLayoutEffect(() => {
    showBlocks(el.current!, blocks, was.current)
    was.current = blocks
  }, [blocks])
  return <div ref={el} class={cls('md', c)} onClick={onMdClick} />
}

/** A diff. fold: in the chat, only its first lines until asked for all,
 *  rather than a box that scrolls inside the scrolling chat; with rest, the
 *  button says how many are left. show: how a line's text is drawn. */
export function DiffView({ lines, max = 1500, fold, flat, rest, show }: { lines: DiffLine[]; max?: number; fold?: number; flat?: boolean; rest?: boolean; show?: (text: string) => ComponentChildren }) {
  const [all, setAll] = useState(false)
  const folded = !!fold && !all && lines.length > fold + 6
  const limit = folded ? fold! : max
  const shown = lines.length > limit ? lines.slice(0, limit) : lines
  return (
    <>
      <div class={cls('diff', (!!fold || flat) && 'flat')}>
        {shown.map((l, i) => (
          <div key={i} class={'dl ' + l.k}>
            {(show && l.t ? show(l.t) : l.t) || ' '}
          </div>
        ))}
        {!folded && lines.length > max && <div class="dl meta">{t('… {n} more lines', { n: lines.length - max })}</div>}
      </div>
      {folded && <ShowAll n={lines.length} left={rest ? lines.length - fold! : 0} onClick={() => setAll(true)} />}
    </>
  )
}

function ShowAll({ n, left, onClick }: { n: number; left?: number; onClick: () => void }) {
  return (
    <button class="btn small show-all" onClick={onClick}>
      {left ? t('Show the other {n} lines', { n: left }) : t('Show all ({n} lines)', { n })}
    </button>
  )
}

const FOLD = 14

/** Long output in the chat: its last lines (or first, head) until asked for all. */
function LongPre({ text, class: c, head }: { text: string; class?: string; head?: boolean }) {
  const [all, setAll] = useState(false)
  const lines = useMemo(() => text.replace(/\n$/, '').split('\n'), [text])
  if (all || lines.length <= FOLD + 6) return <Pre class={cls('fold', c)} text={text} />
  const part = head ? lines.slice(0, FOLD) : lines.slice(-FOLD)
  const skipped = t('⋯ {n} lines not shown', { n: lines.length - FOLD })
  return (
    <>
      <Pre class={cls('fold', c)} text={head ? part.join('\n') + '\n' + skipped : skipped + '\n' + part.join('\n')} />
      <ShowAll n={lines.length} onClick={() => setAll(true)} />
    </>
  )
}

function Stats({ lines }: { lines: DiffLine[] }) {
  const { add, del } = diffStats(lines)
  if (!add && !del) return null
  return (
    <span class="stats">
      {add > 0 && <span class="add">+{add}</span>}
      {del > 0 && <span class="del">−{del}</span>}
    </span>
  )
}

function Pre({ text, class: c }: { text: string; class?: string }) {
  return <pre class={cls('out', c)}>{text}</pre>
}

// ---------------------------------------------------------------- items

/** A question asked from a page of Help ends with a note that links the
 *  page (NewSession's withHelpPage): "(… “title” … #/help/page?s=anchor)". */
const HELP_NOTE = /\n\n[(（]([^\n]+?) (#\/help\/[^\s)）]*)[)）]\s*$/

/** A message's text, and its note about a page of Help shown as a link. */
export function helpNote(text: string): { text: string; note?: string; href?: string } {
  const m = HELP_NOTE.exec(text)
  return m ? { text: text.slice(0, m.index), note: m[1], href: m[2] } : { text }
}

function UserMsg({ item, sid }: { item: Item; sid: string }) {
  const other = item.by && item.by !== me.value?.id
  const { text, comments } = useMemo(() => readComments(item.text || ''), [item.text])
  const said = helpNote(text)
  return (
    <div class="msg-user">
      {item.via === 'home' ? (
        <div class="msg-by">{other ? t('{name} · via Home', { name: userName(item.by) }) : t('Sent by your Home agent')}</div>
      ) : item.corrects ? (
        <div class="msg-by">{other ? t('{name} · revoked Home’s answer', { name: userName(item.by) }) : t('You revoked Home’s answer')}</div>
      ) : item.via === 'schedule' ? (
        <div class="msg-by">{other ? t('{name} · on a schedule', { name: userName(item.by) }) : t('Sent on your schedule')}</div>
      ) : (
        other && <div class="msg-by">{userName(item.by)}</div>
      )}
      {item.images && item.images.length > 0 && (
        <div class="thumbs">
          {item.images.map((id, i) => (
            <button key={id} class="thumb-btn" onClick={() => openMedia(imagesAsMedia(item.images!), i, item.id)} aria-label={t('Open')}>
              <img src={`/api/uploads/${id}`} loading="lazy" alt="" />
            </button>
          ))}
        </div>
      )}
      {item.files && item.files.length > 0 && <FileChips files={item.files} />}
      {(item.text || !!item.quotes?.length || !!item.replies?.length) && (
        <div class="bubble">
          {item.replies && <SentReplies sid={sid} list={item.replies} />}
          {item.quotes?.map((q) => (
            <button
              key={q.comment}
              class="bq"
              title={t('Show the comment')}
              onClick={() => {
                const el = document.getElementById(`th-${q.thread}`)
                if (el) flash(el)
                else go(`#/s/${sid}/comments`, { replace: true })
              }}
            >
              <b>{t('{name}’s comment', { name: userName(q.by) })}</b>
              <span>{q.text}</span>
            </button>
          ))}
          {said.text}
          {said.note && (
            <a class="msg-help" href={said.href}>
              <IHelp size={13} />
              <span>{said.note}</span>
            </a>
          )}
          {comments.length > 0 && <SentComments list={comments} below={!!text || !!item.quotes?.length || !!item.replies?.length} />}
        </div>
      )}
    </div>
  )
}

/** Marks the first place a passage appears in a reply's text (within one
 *  run of text: a passage across paragraphs or styles isn't marked). */
function markPassage(root: Element, quote: string, thread: string) {
  const want = quote.replace(/\s+/g, ' ').replace(/…$/, '')
  if (want.length < 2) return
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let n = walk.nextNode() as Text | null; n; n = walk.nextNode() as Text | null) {
    if (n.parentElement?.closest('mark, pre, .code, .katex')) continue
    const text = n.data.replace(/\s/g, ' ')
    const i = text.indexOf(want)
    if (i < 0) continue
    const r = document.createRange()
    r.setStart(n, i)
    r.setEnd(n, i + want.length)
    const mark = document.createElement('mark')
    mark.className = 'cq'
    mark.dataset.th = thread
    mark.title = t('Has comments')
    mark.onclick = () => {
      const el = document.getElementById(`th-${thread}`)
      if (el) flash(el)
    }
    r.surroundContents(mark)
    return
  }
}

/** Scrolls to an element (to its top, where it is taller than the
 *  timeline) and marks it a moment. */
function flash(el: Element) {
  const h = el.closest('.timeline')?.clientHeight ?? innerHeight
  const r = el.getBoundingClientRect()
  const block = r.height > h ? 'start' : 'center'
  // Farther than the screen or so: at once, as following the end would stop a long
  // smooth scroll on its way.
  el.scrollIntoView({ block, behavior: Math.abs(r.top) > 2 * h ? 'auto' : 'smooth' })
  el.classList.remove('flash')
  void (el as HTMLElement).offsetWidth
  el.classList.add('flash')
}

function noteLabel(n: Note) {
  switch (n.event) {
    case 'done':
      return t('Finished')
    case 'failed':
      return t('Ended with an error')
    case 'background':
      return t('Finished its turn, still working in the background')
    case 'waiting':
      return t('Waiting for your approval')
    case 'question':
      return t('Has a question for you')
    case 'error':
      return t('Stopped with an error')
    case 'unwatched':
      return t('No longer watched (too many notifications)')
    case 'issue':
      return t('Its issue is done')
    case 'stopped':
      return t('Stopped before it finished')
    case 'limit':
      return n.until ? t('Stopped at the usage limit; goes on by itself around {when}', { when: fmtWhen(n.until) }) : t('Stopped at the usage limit')
    case 'unfinished':
      return t('Didn’t go on after the usage limit')
    case 'notstarted':
      return t('Couldn’t start')
    case 'skipped':
      return n.once ? t('Didn’t run') : t('Skipped')
    case 'paused':
      return t('Paused by Collie')
    case 'more':
      return t('Earlier runs: {n}, of which {failed} failed or didn’t run', { n: n.count || 0, failed: n.failed || 0 })
  }
  return n.event
}

/** What Collie told the Home agent about the sessions it watches and the runs
 *  of the schedules that report here (sid is the Home conversation). */
function CollieNote({ item, sid }: { item: Item; sid: string }) {
  const watching = sessionById.value.get(sid)?.watching || []
  const notes = item.notes || []
  return (
    <div
      class="collie-note"
      title={notes.some((n) => n.schedule) ? t('Collie told your Home agent how runs of schedules that report here went.') : t('Collie told your Home agent how the sessions it watches are doing.')}
    >
      <div class="cn-head">
        <IBell size={12} /> {t('Notification from Collie')}
      </div>
      {notes.map((n, i) =>
        n.schedule ? (
          <ReportRow key={n.schedule + n.run + n.event} n={n} stop={scheduleById.value.get(n.schedule)?.tell === sid && !notes.slice(i + 1).some((x) => x.schedule === n.schedule)} />
        ) : (
          <WatchRow key={n.session + n.event} n={n} stop={n.event !== 'unwatched' && watching.includes(n.session) ? () => unwatch(sid, n.session) : undefined} />
        ),
      )}
    </div>
  )
}

function WatchRow({ n, stop }: { n: Note; stop?: () => void }) {
  const s = sessionById.value.get(n.session)
  return (
    <div class={cls('cn-row', n.event)}>
      <div class="cn-line">
        {s ? (
          <a class="cn-title" href={`#/s/${n.session}`}>
            {s.title || n.title}
          </a>
        ) : (
          <span class="cn-title">{n.title}</span>
        )}
        {n.project && <span class="dim">{n.project}</span>}
        <span class="cn-event">{noteLabel(n)}</span>
      </div>
      {n.detail && <div class="cn-detail">{n.detail}</div>}
      {n.issue && n.event !== 'issue' && <div class="cn-detail">{t('Its issue is done')}</div>}
      {stop && (
        <button class="btn ghost small cn-stop" onClick={stop}>
          {t('Stop watching')}
        </button>
      )}
    </div>
  )
}

/** How a run of a schedule went. stop: the schedule still reports here. */
function ReportRow({ n, stop }: { n: Note; stop: boolean }) {
  const sc = scheduleById.value.get(n.schedule!)
  const ran = !!n.session && sessionById.value.has(n.session)
  return (
    <div class={cls('cn-row', n.event)}>
      <div class="cn-line">
        <IClock size={12} class="cn-clock" />
        {sc ? (
          <a class="cn-title" href={`#/schedules/${n.schedule}`}>
            {n.title}
          </a>
        ) : (
          <span class="cn-title">{n.title}</span>
        )}
        {n.project && <span class="dim">{n.project === 'Home' ? t('Home') : n.project}</span>}
        {!!n.at && (
          <span class="dim">
            {n.trigger === 'manual' ? t('Run now') + ' · ' : n.trigger === 'catchup' ? t('Late run') + ' · ' : ''}
            {fmtWhen(n.at)}
          </span>
        )}
        <span class="cn-event">{noteLabel(n)}</span>
      </div>
      {n.detail && <div class="cn-detail">{ts(n.detail)}</div>}
      {(ran || stop) && (
        <div class="cn-acts">
          {ran && (
            <a class="btn small" href={`#/s/${n.session}`}>
              {t('Open session')}
            </a>
          )}
          {stop && (
            <button class="btn ghost small" onClick={() => stopReports(n.schedule!)}>
              {t('Stop reports')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}

function Thinking({ item }: { item: Item }) {
  const [open, setOpen] = useState(false)
  if (!item.text) {
    if (item.done) return null
    return (
      <div class="thinking">
        <IBrain size={14} /> <Shimmer text={t('Thinking…')} />
      </div>
    )
  }
  return (
    <div class={cls('thinking', open && 'open')}>
      <button class="row-btn" onClick={() => setOpen(!open)}>
        <IBrain size={14} />
        {item.done ? <span>{t('Thought')}</span> : <Shimmer text={t('Thinking…')} />}
        <IChevron size={12} class="chev" />
      </button>
      {open && <Markdown text={item.text} class="dim" />}
    </div>
  )
}

function TodoList({ todos }: { todos: { content?: string; step?: string; status: string; activeForm?: string }[] }) {
  return (
    <ul class="todos">
      {todos.map((t, i) => {
        const st = t.status === 'in_progress' ? 'inProgress' : t.status
        return (
          <li key={i} class={st}>
            <span class="box">{st === 'completed' ? <ICheck size={11} /> : st === 'inProgress' ? <Spinner size={9} /> : null}</span>
            <span>{st === 'inProgress' && t.activeForm ? t.activeForm : t.content ?? t.step}</span>
          </li>
        )
      })}
    </ul>
  )
}

function StatusIcon({ status }: { status: string }) {
  if (status === 'running') return <Spinner size={12} />
  if (status === 'error') return <IX size={13} class="err" />
  if (status === 'denied') return <IX size={13} class="warn" />
  if (status === 'interrupted') return <IStop size={11} class="warn" />
  return <ICheck size={13} class="ok" />
}

/** What the timeline nests (see timelineTree.ts), for the tool calls in it
 *  at any depth: their items, which of them an open request is inside, and
 *  whose session it is. The tree is a signal, and each tool call takes its
 *  own part of it: it changes with every word the agent writes, and would
 *  have all of them drawn again for each. */
const Nest = createContext<{ tree: ReadonlySignal<Tree>; sid: string; owner?: string } | null>(null)

function ToolCall({ item, cwd }: { item: Item; cwd: string }) {
  const tool = item.tool!
  const nest = useContext(Nest)
  const kids = useMemo(() => computed(() => nest?.tree.value.kids.get(item.id)), [nest, item.id]).value
  const asking = useMemo(() => computed(() => !!nest?.tree.value.asking.has(item.id)), [nest, item.id]).value
  const [open, setOpen] = useState(false)
  const v = describeTool(tool.name, tool.input, cwd)
  const elines = useMemo(() => (tool.diff ? parseDiff(tool.diff) : editLines(tool.name, tool.input)), [tool.diff, tool.input, tool.name])
  const Icon = v.icon

  if (tool.name === 'TodoWrite' && Array.isArray(tool.input?.todos)) {
    return (
      <div class="tool todo">
        <div class="row-btn static">
          <Icon size={14} />
          <span class="label">{t('Plan')}</span>
        </div>
        <TodoList todos={tool.input.todos} />
      </div>
    )
  }

  const isAgent = tool.name === 'Task' || tool.name === 'Agent'
  return (
    <div class={cls('tool', open && 'open', tool.status)}>
      <button class="row-btn" onClick={() => setOpen(!open)}>
        <Icon size={14} />
        <span class="label">{v.label}</span>
        {v.detail && <span class={cls('detail', v.mono && 'mono')}>{v.detail}</span>}
        {elines && <Stats lines={elines} />}
        {kids && kids.length > 0 && <span class="count">{kids.length}</span>}
        {/* Its request is at the end of the timeline, above the composer. */}
        {asking && (
          <span class="asking" title={t('Its approval or question is at the end of the conversation.')}>
            <IShield size={11} />
            {t('Waiting for an answer')}
          </span>
        )}
        <span class="st">
          <StatusIcon status={tool.status} />
        </span>
      </button>
      {item.images && item.images.length > 0 && <Thumbstrip ids={item.images} item={item.id} class="tool-shots" />}
      {open && (
        <div class="tool-body">
          {tool.name === 'Bash' && tool.input?.command && <Pre class="cmd" text={'$ ' + tool.input.command} />}
          {elines && <DiffView lines={elines} fold={40} />}
          {isAgent && tool.input?.prompt && <Markdown text={tool.input.prompt} class="dim small" />}
          {kids && kids.length > 0 && (
            <div class="kids">
              {kids.map((k) => (
                <ItemView key={k.id} item={k} sid={nest?.sid} cwd={cwd} owner={nest?.owner} />
              ))}
            </div>
          )}
          {!elines && tool.name !== 'Bash' && !isAgent && tool.input && Object.keys(tool.input).length > 0 && (
            <LongPre class="json" head text={JSON.stringify(tool.input, null, 2)} />
          )}
          {tool.output &&
            (isAgent ? (
              <Markdown text={tool.output} />
            ) : (
              <LongPre text={tool.output} head={tool.name === 'Read'} class={tool.status === 'error' ? 'error' : ''} />
            ))}
          {!tool.output && tool.status === 'running' && <div class="dim small pad">{t('Running…')}</div>}
        </div>
      )}
    </div>
  )
}

/** The one line an approval leads with: why the agent wants to do it. */
function askPurpose(ask: Ask, detail: string): string {
  const i = ask.input && typeof ask.input === 'object' ? ask.input : {}
  const own = typeof i.description === 'string' ? i.description.trim() : ''
  if (own && own !== detail) return own
  const title = (ask.title || '').trim()
  if (title && title !== detail && !detail.endsWith(title)) return ts(title)
  return ''
}

function useReply(sid: string, itemId: string) {
  const [busy, setBusy] = useState<string | null>(null)
  const send = async (body: object, key: string) => {
    setBusy(key)
    try {
      await api('POST', `/api/sessions/${sid}/asks/${itemId}`, body)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(null)
    }
  }
  return [busy, send] as const
}

/** Who answered an approval or a question, when Collie knows. */
function AnsweredBy({ by }: { by?: string }) {
  if (!by) return null
  return <span class="by dim small">{by === me.value?.id ? t('by you') : t('by {name}', { name: userName(by) })}</span>
}

/** In place of the buttons, in someone else's session: only its starter answers. */
function OwnerAnswers({ owner }: { owner?: string }) {
  return <div class="hint">{t('Waiting for {name} to answer. You can only view this session.', { name: userName(owner) })}</div>
}

/** On a request still open: the sub-agent that asks, if not the agent. */
function AskFrom({ from }: { from?: string }) {
  if (from === undefined) return null
  return (
    <div class="ask-from">
      <IBot size={13} />
      <span>{from ? t('From the sub-agent “{name}”', { name: seen(from) }) : t('From a sub-agent')}</span>
    </div>
  )
}

function Approval({ item, sid, cwd, owner, from }: { item: Item; sid: string; cwd: string; owner?: string; from?: string }) {
  const w = useAsWritten(sid, item)
  const { ask, marks } = w
  const [busy, send] = useReply(sid, item.id)
  const v = describeTool(ask.tool || '', ask.input, cwd)
  const Icon = v.icon
  const plan = ask.tool === 'ExitPlanMode'
  const viewOnly = !!owner && owner !== me.value?.id
  // (From when I last had the conversation open: maybe answered since.)
  const old = timeline(sid).kept.value

  if (ask.state !== 'pending') {
    const denied = /deny|denied|keep planning|declin/i.test(ask.answer || '') || ask.state === 'cancelled'
    return (
      <div class={cls('ask-done', denied && 'denied')}>
        {denied ? <IX size={13} /> : <ICheck size={13} />}
        <span class="label">{ask.state === 'cancelled' ? t('Cancelled') : ts(ask.answer || '')}</span>
        <span class="detail mono">{plan ? t('Plan') : seen(`${v.label} ${v.detail}`)}</span>
        {ask.state !== 'cancelled' && <AnsweredBy by={item.by} />}
      </div>
    )
  }
  // What the agent says it is for (Bash's description, a sub-agent's task…),
  // before the command itself.
  const purpose = plan ? '' : askPurpose(ask, v.detail)
  // Why it is asked (Claude's reason), when it isn't the purpose already shown.
  const title = (ask.title || '').trim()
  const reason = !plan && title && title !== v.detail && !v.detail.endsWith(title) && ts(title) !== purpose ? title : ''
  // (A node still on an older version doesn't say: as well as the page can tell.)
  const tags = plan ? [] : ask.risks ? ask.risks.map(riskLabel) : riskTags(ask.tool || '', ask.input, cwd)
  const adding = (ask.options || []).filter((o) => o.adds?.length)
  const head = askHead(ask, cwd)
  return (
    <div class={cls('card ask', plan && 'plan')}>
      <div class="card-head">
        <IShield size={15} />
        <span>{plan ? t('Plan ready') : t('Permission needed')}</span>
      </div>
      <AskFrom from={from} />
      {purpose && (
        <div class="ask-purpose">
          <Seen text={purpose} marks={marks} />
        </div>
      )}
      {tags.length > 0 && (
        <div class="ask-tags">
          {tags.map((x) => (
            <span key={x} class="risk-tag">
              {x}
            </span>
          ))}
        </div>
      )}
      {!plan && (
        <div class="ask-tool">
          <Icon size={14} />
          <b>{seen(v.label)}</b>
          {head && (
            <span class={cls('detail', v.mono && 'mono')}>
              <Seen text={head} marks={marks} />
            </span>
          )}
        </div>
      )}
      {reason && (
        <div class="ask-title">
          <Seen text={ts(reason)} marks={marks} />
        </div>
      )}
      <div class="ask-body">
        <AskDetail ask={ask} cwd={cwd} marks={marks} purpose={purpose} />
      </div>
      <MaskedNote w={w} owner={owner} />
      {viewOnly ? (
        <OwnerAnswers owner={owner} />
      ) : (
        <>
          <div class="ask-actions">
            {(item.ask!.options || []).map((o, i) => {
              const label = seen(ts(ask.options?.[i]?.label ?? o.label))
              // Allowing what is hidden without a look is said, and isn't the button that stands out.
              const blind = w.unseen && o.style !== 'danger'
              return (
                <button key={o.id} class={cls('btn', !blind && o.style)} disabled={!!busy || old} onClick={() => send({ option: o.id }, o.id)}>
                  {busy === o.id ? <Spinner size={12} /> : null}
                  {blind ? t('{option} without looking', { option: label }) : label}
                </button>
              )
            })}
          </div>
          {adding.map((o) => (
            <div key={o.id} class="hint ask-adds">
              {t('“{option}” allows these without asking, until this session ends:', { option: seen(ts(o.label)) })}
              <ul>
                {o.adds!.map((a, i) => (
                  <li key={i}>
                    {a.kind === 'rule' || a.kind === 'other' ? (
                      <code>
                        <Seen text={a.value} marks={marks} />
                      </code>
                    ) : (
                      <Seen text={a.kind === 'dir' ? t('Files in {dir}', { dir: a.value }) : t('Mode: {mode}', { mode: shortMode(a.value) })} marks={marks} />
                    )}
                  </li>
                ))}
              </ul>
            </div>
          ))}
          <div class="hint">{t('Or type a message below to decline with instructions.')}</div>
        </>
      )}
    </div>
  )
}

/** The answers to a question's questions, as the user picks and types them. */
/** wait: it can't be answered just now. own: the same questions as the agent
 *  wrote them, to read (an answer goes by what qs has); marks: as in Seen. */
function QuestionForm({ qs, own = qs, marks, disabled, wait, children }: { qs: Question[]; own?: Question[]; marks?: readonly string[]; disabled?: boolean; wait?: boolean; children: (answers: Record<string, string[]> | null) => ComponentChildren }) {
  const [sel, setSel] = useState<Record<string, string[]>>({})
  const [other, setOther] = useState<Record<string, string>>({})
  const complete = qs.every((q) => (sel[q.id]?.length || 0) > 0 || other[q.id]?.trim())
  const answers = () => {
    const out: Record<string, string[]> = {}
    for (const q of qs) {
      const v = [...(sel[q.id] || [])]
      if (other[q.id]?.trim()) v.push(other[q.id].trim())
      out[q.id] = v
    }
    return out
  }
  const toggle = (qid: string, label: string, multi?: boolean) => {
    const cur = sel[qid] || []
    const next = multi ? (cur.includes(label) ? cur.filter((x) => x !== label) : [...cur, label]) : cur[0] === label ? [] : [label]
    setSel({ ...sel, [qid]: next })
    if (!multi && next.length) setOther({ ...other, [qid]: '' })
  }
  return (
    <>
      {qs.map((q, i) => (
        <div key={q.id} class="q">
          {q.header && (
            <div class="chip">
              <Seen text={own[i]?.header || q.header} marks={marks} />
            </div>
          )}
          <div class="q-text">
            <Seen text={own[i]?.question ?? q.question} marks={marks} />
          </div>
          <div class="q-opts">
            {(q.options || []).map((o, j) => {
              const says = own[i]?.options?.[j] ?? o
              const on = (sel[q.id] || []).includes(o.label)
              return (
                <button key={o.label} class={cls('q-opt', on && 'on', q.multi && 'multi')} disabled={disabled || wait} onClick={() => toggle(q.id, o.label, q.multi)}>
                  <span class="mark" />
                  <span class="q-label">
                    <Seen text={says.label} marks={marks} />
                  </span>
                  {says.description && (
                    <span class="q-desc">
                      <Seen text={says.description} marks={marks} />
                    </span>
                  )}
                </button>
              )
            })}
          </div>
          {!disabled && (q.other || !q.options?.length) && (
            <input
              class="input"
              type={(q.secret ? 'password' : 'text') as 'text'}
              placeholder={q.options?.length ? t('Other…') : t('Your answer')}
              value={other[q.id] || ''}
              onInput={(e) => {
                const v = (e.target as HTMLInputElement).value
                setOther({ ...other, [q.id]: v })
                if (v && !q.multi) setSel({ ...sel, [q.id]: [] })
              }}
            />
          )}
        </div>
      ))}
      {children(complete ? answers() : null)}
    </>
  )
}

function QuestionCard({ item, sid, owner, from }: { item: Item; sid: string; owner?: string; from?: string }) {
  const w = useAsWritten(sid, item)
  const ask = item.ask!
  const qs = ask.questions || []
  const [busy, send] = useReply(sid, item.id)
  const viewOnly = !!owner && owner !== me.value?.id
  const old = timeline(sid).kept.value // (as in Approval)

  if (ask.state !== 'pending') {
    return (
      <>
        <div class="ask-done">
          <ICheck size={13} />
          <span class="label">{ask.state === 'cancelled' ? t('Cancelled') : t('Answered')}</span>
          <span class="detail">{ask.answer === 'Declined' ? ts(ask.answer) : ask.answer}</span>
          {ask.state !== 'cancelled' &&
            (item.homeAnswer ? (
              <span class="by dim small">{viewOnly ? t('by {name}’s Home agent', { name: userName(item.by) }) : t('by your Home agent')}</span>
            ) : (
              <AnsweredBy by={item.by} />
            ))}
        </div>
        {item.homeAnswer && <HomeAnswered item={item} sid={sid} viewOnly={viewOnly} />}
      </>
    )
  }
  // My Home agent may answer it: my notification of it waits till then.
  const held = sessionById.value.get(sid)?.homeMayAnswer || 0
  return (
    <div class="card ask question">
      <div class="card-head">
        <IChevron size={15} />
        <span>{qs.length > 1 ? t('Questions') : t('Question')}</span>
      </div>
      <AskFrom from={from} />
      <QuestionForm qs={qs} own={w.ask.questions} marks={w.marks} disabled={viewOnly} wait={old}>
        {(answers) =>
          viewOnly ? (
            <>
              <MaskedNote w={w} owner={owner} question />
              <OwnerAnswers owner={owner} />
            </>
          ) : (
            <>
              <MaskedNote w={w} owner={owner} question />
              {held > clock.value && (
                <div class="hint home-may">{t('Your Home agent may answer this under your rules. If it doesn’t, you’re notified at {time}. You can answer it yourself now.', { time: clockTime(held) })}</div>
              )}
              <div class="ask-actions">
                <button class="btn primary" disabled={!answers || !!busy || old} onClick={() => answers && send({ option: 'answer', answers }, 'ok')}>
                  {busy === 'ok' && <Spinner size={12} />}
                  {t('Submit')}
                </button>
                <button class="btn" disabled={!!busy || old} onClick={() => send({ option: 'deny' }, 'deny')}>
                  {t('Skip')}
                </button>
              </div>
            </>
          )
        }
      </QuestionForm>
    </div>
  )
}

/** A question my Home agent answered for me: under which rule and why,
 *  and, until I do, a way to take its answer back and answer myself. */
function HomeAnswered({ item, sid, viewOnly }: { item: Item; sid: string; viewOnly: boolean }) {
  const h = item.homeAnswer!
  const [open, setOpen] = useState(false)
  const [stop, setStop] = useState(false)
  const [busy, setBusy] = useState(false)
  const s = sessionById.value.get(sid)
  const working = s?.status === 'running' || s?.status === 'starting'
  const revoke = async (answers: Record<string, string[]>) => {
    setBusy(true)
    try {
      await api('POST', `/api/sessions/${sid}/asks/${item.id}/revoke`, { answers, stop: working && stop })
      setOpen(false)
      toast(t('Sent your answer to the agent'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div class="home-answer">
      <div class="small">
        {t('Rule: “{rule}”', { rule: h.ruleText })}
        {!viewOnly && h.conv && (
          <>
            {' '}
            <a href={`#/s/${h.conv}`}>{t('Open the Home conversation')}</a>
          </>
        )}
      </div>
      {h.reason && <div class="dim small">{t('Why: {reason}', { reason: h.reason })}</div>}
      {h.revokedAt ? (
        <div class="small">{viewOnly ? t('{name} revoked it and answered: {answer}', { name: userName(item.by), answer: h.answer || '' }) : t('You revoked it and answered: {answer}', { answer: h.answer || '' })}</div>
      ) : (
        !viewOnly &&
        (open ? (
          <div class="card ask question">
            <div class="hint">{t('The agent has gone on with Home’s answer: Collie sends yours as a message, which it takes up after its turn. If it waits for an approval then, the message declines it.')}</div>
            <QuestionForm qs={item.ask?.questions || []}>
              {(answers) => (
                <>
                  {working && (
                    <label class="row gap small">
                      <input type="checkbox" checked={stop} onChange={(e) => setStop((e.target as HTMLInputElement).checked)} />
                      {t('Stop its current turn first')}
                    </label>
                  )}
                  <div class="ask-actions">
                    <button class="btn primary" disabled={!answers || busy} onClick={() => answers && revoke(answers)}>
                      {busy && <Spinner size={12} />}
                      {t('Send my answer')}
                    </button>
                    <button class="btn" disabled={busy} onClick={() => setOpen(false)}>
                      {t('Cancel')}
                    </button>
                  </div>
                </>
              )}
            </QuestionForm>
          </div>
        ) : (
          <button class="btn small" onClick={() => setOpen(true)}>
            {t('Revoke and answer again')}
          </button>
        ))
      )}
    </div>
  )
}

function Plan({ steps, text }: { steps: PlanStep[]; text?: string }) {
  return (
    <div class="tool todo">
      <div class="row-btn static">
        <span class="label">{t('Plan')}</span>
        {text && <span class="detail">{text}</span>}
      </div>
      <TodoList todos={steps} />
    </div>
  )
}

/** Why a turn stopped short, in words (Claude Code's result subtypes, Codex's statuses). */
function stopReason(st: string): string {
  switch (st) {
    case 'error_max_turns':
      return t('Stopped: it reached the maximum number of turns')
    case 'error_max_budget_usd':
      return t('Stopped: it reached its spending limit')
    case 'error_max_structured_output_retries':
      return t('Stopped: it could not give its answer in the required format')
    case 'failed':
      return t('Ended with an error')
  }
  return t('Ended with an error ({status})', { status: st.replace(/_/g, ' ') })
}

/** When the plan's limit lifts: as the turn reported it, else from my plan's usage. */
function limitResets(r: { resetsAt?: number }, text: string | undefined, sid: string): number | undefined {
  if (r.resetsAt) return r.resetsAt
  const m = /\|(\d{10})\s*$/.exec(text || '')
  if (m) return Number(m[1]) * 1000
  const s = sessionById.value.get(sid)
  if (!s || (s.owner && s.owner !== me.value?.id)) return undefined
  const full = (sessionUsage(s)?.u.windows || []).filter((w) => w.pct >= 100 && w.resetsAt)
  return full.length ? Math.max(...full.map((w) => w.resetsAt!)) : undefined
}

/** AWS refused the inference profile Claude Code called the model through: the role may allow only others. */
function ProfileNotice({ profile }: { profile: string }) {
  return (
    <div class="notice limit-note">
      <b>{rich(t('AWS refused the inference profile {profile}.'), { profile: <span class="mono">{profile}</span> })}</b>
      <span>
        {rich(t('The account’s role may only allow other inference profiles. Choose one under the account’s Inference profile, in {where}.'), {
          where: <a href="#/settings/accounts?at=claude">{t('Agent accounts')}</a>,
        })}
      </span>
    </div>
  )
}

function ResultLine({ item, sid, last }: { item: Item; sid: string; last?: boolean }) {
  const r = item.result || {}
  const st = r.status || ''
  const interrupted = st === 'interrupted' || st === 'error_during_execution'
  const bad = (r.isError || (st && st !== 'success' && st !== 'completed')) && !interrupted
  // Older servers don't flag it: Claude Code's own words then.
  const limit = r.limit || (bad && /usage limit|hit your limit|\b(5-hour|weekly|daily|session|opus|sonnet) limit reached/i.test(item.text || ''))
  const [open, setOpen] = useState(false)
  // No price per turn: next to every reply it reads like a bill, and on a
  // subscription it isn't one (the meter has the session's estimate).
  const parts = [duration(r.durationMs), r.turns && r.turns > 1 ? t('{n} turns', { n: r.turns }) : ''].filter(Boolean)
  const head = interrupted
    ? t('Interrupted')
    : limit
      ? t('Usage limit reached')
      : bad
        ? st && st !== 'success' && st !== 'completed'
          ? stopReason(st)
          : t('Ended with an error')
        : t('Done')
  // The agent's own words, in English: the first line, the rest on request.
  const text = (bad && !limit && item.text) || ''
  const profile = text && deniedProfile(text)
  const more = text.trim().includes('\n') || text.length > 160
  return (
    <>
      <div class={cls('result', bad && 'bad')}>
        <span class="line" />
        <span>
          {head}
          {parts.length > 0 && ' · ' + parts.join(' · ')}
        </span>
        <span class="line" />
      </div>
      {limit && <LimitNotice at={limitResets(r, item.text, sid)} sid={sid} last={last} />}
      {profile && <ProfileNotice profile={profile} />}
      {text && (
        <div class="result-err">
          {open ? <Pre class="error" text={text} /> : <span class="re-line">{ts(firstLine(text, 160))}</span>}
          {more && (
            <button class="link-btn small" onClick={() => setOpen(!open)}>
              {open ? t('Hide details') : t('Show details')}
            </button>
          )}
        </div>
      )}
    </>
  )
}

/** Claude Code's raw text for a usage limit ("…|<unix time>"), shown as a notice by the result instead. */
const rawLimit = (text: string) => /^Claude AI usage limit reached\|\d+$/.test(text.trim())

const SHOW_MEDIA = 'mcp__collie__show_media'
const ATTACH_FILES = 'mcp__collie__attach_files'
const PROPOSE_DONE = 'mcp__collie__propose_done'
/** A media item with files to show as tiles (attach_files' have only files to download). */
const tiles = (it: Item) => it.kind === 'media' && !!it.media?.length

interface ItemProps {
  item: Item
  sid?: string
  cwd: string
  /** Who started the session: only they answer its approvals and questions. */
  owner?: string
  /** the latest turn's result: what it offers still applies */
  last?: boolean
  /** media: comments on it (see Comments.tsx) */
  action?: ComponentChildren
  /** an open request a sub-agent asks: the sub-agents it is in ("" if not loaded) */
  from?: string
}

export const ItemView = memo(function ItemView({ item, sid = '', cwd, owner, last, action, from }: ItemProps) {
  switch (item.kind) {
    case 'user':
      if (item.via !== 'collie') return <UserMsg item={item} sid={sid} />
      return item.code ? <AutoMessage item={item} /> : <CollieNote item={item} sid={sid} />
    case 'text':
      return item.text && !rawLimit(item.text) ? <Markdown text={item.text} class="msg-text" /> : null
    case 'thinking':
      return <Thinking item={item} />
    case 'tool':
      // These are shown as question / plan cards instead.
      if (!item.tool || item.tool.name === 'AskUserQuestion' || item.tool.name === 'ExitPlanMode') return null
      // What show_media showed (or attach_files attached) follows as a media item.
      // … and what propose_done asked, as its card.
      if ((item.tool.name === SHOW_MEDIA || item.tool.name === ATTACH_FILES || item.tool.name === PROPOSE_DONE) && item.tool.status === 'ok') return null
      return <ToolCall item={item} cwd={cwd} />
    case 'media':
      return <MediaCard item={item} action={action} />
    case 'approval':
      return item.ask ? <Approval item={item} sid={sid} cwd={cwd} owner={owner} from={from} /> : null
    case 'question':
      return item.ask ? <QuestionCard item={item} sid={sid} owner={owner} from={from} /> : null
    case 'done_ask':
      return item.doneAsk ? <DoneAskCard item={item} sid={sid} owner={owner} /> : null
    case 'plan':
      return <Plan steps={item.plan || []} text={item.text} />
    case 'notice':
      return <div class="notice">{ts(item.text || '') + (item.code === 'interrupted' && item.by ? ' ' + stoppedBy(item.by) : '')}</div>
    case 'error':
      return (
        <>
          <Pre class="error-box" text={(item.text ? ts(item.text) : t('Error')) + (item.code === 'interrupted' && item.by ? '\n' + stoppedBy(item.by) : '')} />
          {item.code === 'oom' && <MemoryLimitLink sid={sid} />}
          {item.code === 'codex-login' && (!owner || owner === me.value?.id) && codexSignInDue(sid) && (
            <div class="row gap wrap">
              <CodexSignInButton paddock={sessionPaddock(sid)} />
              <a class="btn small" href={signInsPage('codex', sessionPaddock(sid))}>
                {t('Other ways')}
              </a>
            </div>
          )}
          {item.code === 'signin' && (!owner || owner === me.value?.id) && <SignInHere sid={sid} />}
        </>
      )
    case 'result':
      return <ResultLine item={item} sid={sid} last={last} />
  }
  return null
})

/** The paddock whose sign-ins the session's agent gets. */
const sessionPaddock = (sid: string) => projectPaddock(sessionById.value.get(sid)?.projectId)

/** Whether my Codex login for the session's paddock is still missing, or
 *  refused: a failed turn's "sign in" button is moot once I have signed in
 *  again. */
const codexSignInDue = (sid: string) => {
  const st = codexStatusIn(sessionPaddock(sid))
  return !!st && (!st.login || !!st.login.refused)
}

/** Where an Antigravity or OpenCode agent in a container isn't signed in:
 *  a way to sign it in (its error says what to do). */
function SignInHere({ sid }: { sid: string }) {
  const s = sessionById.value.get(sid)
  if (!s || projectById.value.get(s.projectId)?.runtime !== 'container') return null
  const pd = projectPaddock(s.projectId)
  if (s.agent === 'antigravity') {
    if (antigravityStatusIn(pd)?.login) return null // (signed in since)
    return (
      <div class="row gap wrap">
        <AntigravitySignInButton paddock={pd} label={t('Sign in with Google')} />
        <a class="btn small" href={signInsPage('antigravity', pd)}>
          {t('Other ways')}
        </a>
      </div>
    )
  }
  return (
    <div class="row gap wrap">
      <a class="btn small primary" href={signInsPage('opencode', pd)}>
        {t('Add a provider')}
      </a>
    </div>
  )
}

/** Who had Collie stop the container an agent was at work in. */
function stoppedBy(by: string) {
  return by === me.value?.id ? t('(You did this.)') : t('(Done by {name}.)', { name: userName(by) })
}

/** For admins, where to raise the memory limit of the project an agent ran out of memory in. */
function MemoryLimitLink({ sid }: { sid: string }) {
  const p = projectById.value.get(sessionById.value.get(sid)?.projectId || '')
  if (!me.value?.admin || !p || p.home) return null
  return (
    <div class="notice">
      <a href={`#/p/${p.id}/settings`}>{t('Raise the memory limit in the project’s settings')}</a>
    </div>
  )
}

// ---------------------------------------------------------------- list

function Working({ since, status, owner }: { since: number; status: string; owner?: string }) {
  const [, tick] = useState(0)
  useEffect(() => {
    const t = setInterval(() => tick((x) => x + 1), 1000)
    return () => clearInterval(t)
  }, [])
  const others = !!owner && owner !== me.value?.id
  const label =
    status === 'starting' ? t('Starting agent…') : status === 'waiting' ? (others ? t('Waiting for {name}…', { name: userName(owner) }) : t('Waiting for you…')) : t('Working…')
  return (
    <div class={cls('working', status)}>
      <span class="pulse" />
      <Shimmer text={label} />
      {since > 0 && <span class="dim">{duration(Date.now() - since)}</span>}
    </div>
  )
}

/** Text items people can comment on (a passage of, too). */
const commentable = (it: Item) => it.kind === 'media' || ((it.kind === 'text' || (it.kind === 'user' && it.via !== 'collie')) && !!it.text && !it.parent)

/** Tool calls, and what the agent thinks between them, stand close together. */
const snug = (it: Item, was: Item) => (it.kind === 'tool' && (was.kind === 'tool' || was.kind === 'thinking')) || (it.kind === 'thinking' && was.kind === 'tool')

/** What the session's owner can reply to: the agent's own messages. */
const repliable = (it: Item) => it.kind === 'text' && !!it.text && !rawLimit(it.text) && !it.parent

/** Whether a tap on an item is on the item itself (to show its buttons):
 *  not on a link, a button or an image, and not ending a text selection. */
function tapShows(e: MouseEvent): boolean {
  const el = e.target as Element | null
  if (el?.closest('a, button, input, textarea, select, summary, label, img, video, [role="button"]')) return false
  return !!getSelection()?.isCollapsed
}

interface RowProps {
  item: Item
  sid: string
  cwd: string
  owner?: string
  last: boolean
  /** where it is, for the room above it (styles.css) */
  at: '' | 'first' | 'snug'
  /** the session, where something in the row needs it (else it needn't be
   *  drawn again when the session changes) */
  s?: Session
  /** can be commented on */
  can: boolean
  /** can be replied to */
  reply: boolean
  /** tapped: its buttons show */
  acting: boolean
  threads?: Thread[]
  rx?: Reaction[]
  onTap: (el: Element, item: string) => void
  onDone: () => void
}

/** An item in the timeline itself, with its buttons, reactions and comments.
 *  Only the rows with something new are drawn again: the timeline is with
 *  every word the agent writes (scripts/render-check.mjs counts). */
const Row = memo(function Row({ item: it, sid, cwd, owner, last, at, s, can, reply, acting, threads, rx, onTap, onDone }: RowProps) {
  const count = threads?.find((x) => !x.anchor.quote)?.comments.length
  const target = { item: it.id }
  return (
    <div
      class={cls('it it-' + it.kind, at, (can || reply) && 'can-act', acting && 'act')}
      data-item={it.id}
      data-done={it.done ? '1' : undefined}
      onClick={(can || reply) && isTouch && !tiles(it) ? (e) => tapShows(e) && onTap(e.currentTarget, it.id) : undefined}
    >
      <ItemView
        item={it}
        sid={sid}
        cwd={cwd}
        owner={owner}
        last={last}
        action={
          s && can && tiles(it) ? (
            <>
              <ReactButton s={s} target={target} list={rx} class="media-rx" />
              <CommentOn s={s} item={it} count={count} label={itemLabel(it)} />
            </>
          ) : undefined
        }
      />
      {s && (can || reply) && !tiles(it) && it.done && (
        <span class="hover-cmt">
          {reply && <ReplyButton s={s} item={it} onDone={onDone} />}
          {can && <ReactButton s={s} target={target} list={rx} />}
          {can && <CommentOn s={s} item={it} label={itemLabel(it)} />}
        </span>
      )}
      {s && rx && <ReactionRow s={s} target={target} list={rx} />}
      {s && threads && <ItemThreads s={s} list={threads} />}
    </div>
  )
})

/** Whether the browser keeps what is on screen in place when something above
 *  it changes its height. Safari does since 27. */
const ANCHORS = CSS.supports('overflow-anchor', 'auto')

/** The scrolling has come to rest when nothing has moved for so long (ms). */
const REST = 150

/** A conversation opens with this many rows, the newest. */
const FIRST_ROWS = 30
/** How long drawing more of them may take at a time (ms): a page that draws
 *  hears no tap meanwhile, and doesn't scroll either on some phones. */
const PIECE = 40
/** … but at least so many rows: that all of those below move down takes as
 *  long however few come in. */
const FEWEST = 15

/** Resolves once what was drawn is on screen. */
const painted = () => new Promise<void>((ok) => (document.hidden ? setTimeout(ok) : requestAnimationFrame(() => setTimeout(ok))))

/** How many of these rows aren't drawn yet: those before the first that is
 *  (id), or, when that has gone into a sub-agent's card that just came, before
 *  the next of the earlier ones (was) still there. None is: as at the start. */
function notYet(now: Item[], id: string, was: Item[]) {
  const i = now.findIndex((it) => it.id === id)
  if (i >= 0) return i
  const at = new Map(now.map((it, i) => [it.id, i]))
  for (let j = was.findIndex((it) => it.id === id) + 1; j < was.length; j++) if (at.has(was[j].id)) return at.get(was[j].id)!
  return Math.max(0, now.length - FIRST_ROWS)
}

export function Timeline({ session }: { session: Session }) {
  const tl = timeline(session.id)
  const items = tl.items.value
  const loaded = tl.loaded.value
  const start = tl.start.value
  const threads = tl.threads.value
  const reactions = tl.reactions.value
  const comments = commentsOn(session)
  const own = mine(session)
  // On touch screens (no hover), a tap on an item shows its buttons.
  const [act, setAct] = useState<string | null>(null)
  const byItem = useMemo(() => {
    const m = new Map<string, typeof threads>()
    for (const th of threads) {
      if (!th.anchor.item) continue
      let l = m.get(th.anchor.item)
      if (!l) m.set(th.anchor.item, (l = []))
      l.push(th)
    }
    return m
  }, [threads])
  const scroller = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  // Following new items: at the very end, or at the first open request
  // (its top, where it doesn't fit above the composer: what to read first),
  // or not (scrolled elsewhere).
  const stick = useRef<Stick>('ask')
  const place = useRef<Place>(placeAt(0, 0, 0))
  // The topmost row on screen there, and where, while it follows.
  const seen = useRef<{ el: Element; top: number } | null>(null)
  // What is at the top of the screen, and how far down in it: to be kept
  // there as earlier messages come in above (older), and, once the
  // scrolling has come to rest, whatever changes its height (held; in
  // browsers that don't do it themselves).
  type Held = { el: Element; top: number; height: number; y: number }
  const older = useRef<Held | null>(null)
  const held = useRef<Held | null>(null)
  // The item tapped or selected in: it stays where it is as its buttons
  // come under it, and those of another one above go.
  const tapped = useRef<Held | null>(null)
  // Where the button to the end is taking it, on its way there: the end may
  // be further by then.
  const going = useRef<number | null>(null)
  const scrolledAt = useRef(0)
  // Where the timeline scrolled itself to last: no scrolling of the user's.
  const ours = useRef(-1)
  const onScreen = useRef('')
  onScreen.current = session.id
  const touching = useRef(false)
  const [showJump, setShowJump] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)

  // A sub-agent's items go into its tool call; open requests, from
  // anywhere, at the end (timelineTree.ts).
  const tree = useMemo(() => {
    let was: Tree | undefined
    return computed(() => (was = arrange(tl.items.value, tl.early.value, was)))
  }, [tl])
  const { top, asks } = tree.value
  // The rows are drawn in pieces, from the newest up: those of a conversation
  // that opens, and earlier messages as they come. The items are all there at
  // once; undrawn is how many rows at the top aren't drawn yet.
  const [, redraw] = useReducer((n: number) => n + 1, 0)
  const drawn = useRef({ sid: '', id: '' }) // the first row that is
  const rows = useRef(top)
  const piece = useRef({ rows: FIRST_ROWS, began: 0 })
  const same = drawn.current.sid === session.id
  const undrawn = notYet(top, same ? drawn.current.id : '', same ? rows.current : [])
  if (top.length) drawn.current = { sid: session.id, id: top[undrawn].id }
  rows.current = top
  const nest = useMemo(() => ({ tree, sid: session.id, owner: session.owner }), [tree, session.id, session.owner])
  // Which sub-agent asks each open request: its tool calls, outermost first.
  const from = useMemo(() => {
    const m = new Map<string, string>()
    if (!asks.some((a) => a.parent)) return m
    const byId = new Map(items.map((it) => [it.id, it]))
    for (const a of asks) {
      if (!a.parent) continue
      const names = ancestors(a, byId).map((x) => {
        const v = describeTool(x.tool?.name || '', x.tool?.input, session.cwd)
        return firstLine(v.detail || v.label, 80)
      })
      m.set(a.id, names.join(' › '))
    }
    return m
  }, [asks, items, session.cwd])

  const lastUserTs = useMemo(() => {
    for (let i = items.length - 1; i >= 0; i--) if (items[i].kind === 'user') return items[i].ts
    return 0
  }, [items])

  const lastResult = useMemo(() => {
    for (let i = items.length - 1; i >= 0; i--) if (items[i].kind === 'result' && !items[i].parent) return items[i].id
    return ''
  }, [items])

  // The first open request. They are the timeline's last items: looking for
  // one in all of a long conversation, in every frame, takes too long.
  const firstAsk = () => {
    let ask: Element | null = null
    for (let el = inner.current?.lastElementChild; el; el = el.previousElementSibling) {
      if (el.matches('.open-ask')) ask = el
      else if (el.matches('.it')) break
    }
    return ask
  }
  // Where the timeline rests when it follows: the end, or for 'ask' as far
  // as the top of the first open request where it doesn't fit.
  const restAt = (el: HTMLDivElement, mode: 'end' | 'ask') => {
    const end = el.scrollHeight - el.clientHeight
    const ask = mode === 'ask' && firstAsk()
    if (!ask) return end
    return Math.min(end, el.scrollTop + ask.getBoundingClientRect().top - el.getBoundingClientRect().top - 12)
  }
  // Notes where it is now, and whether it goes on following from there.
  const look = (el: HTMLDivElement) => {
    const from = place.current
    place.current = placeAt(el.scrollTop, restAt(el, 'ask'), restAt(el, 'end'))
    const y = el.getBoundingClientRect().top
    const top = (it: Element) => it.getBoundingClientRect().top - y
    const row = seen.current
    const now = followsAfter(stick.current, from, place.current, row?.el.isConnected ? top(row.el) - row.top : null)
    seen.current = null
    // (From the end up: where it follows, that is a few rows away.)
    for (let it = now && inner.current?.lastElementChild; it && it.getBoundingClientRect().bottom > y; it = it.previousElementSibling) seen.current = { el: it, top: top(it) }
    return now
  }
  const follow = () => {
    const el = scroller.current
    if (!el) return
    // Scrolled up just now, with the scroll event still to come? (Not when
    // the end is nearer than it was: the browser moved it then.)
    if (el.scrollTop < place.current.y - 1 && restAt(el, 'end') >= place.current.endAt) stick.current = look(el)
    if (stick.current) {
      el.scrollTop = restAt(el, stick.current)
      ours.current = el.scrollTop
      look(el)
      return
    }
    if (held.current && !touching.current) keep(el, held.current)
    stick.current = look(el)
  }
  const spot = (el: HTMLDivElement, it: Element): Held => ({ el: it, top: it.getBoundingClientRect().top - el.getBoundingClientRect().top, height: el.scrollHeight, y: el.scrollTop })
  const hold = (el: HTMLDivElement): Held | null => {
    const y = el.getBoundingClientRect().top
    for (const it of inner.current?.querySelectorAll('.it') || []) if (it.getBoundingClientRect().bottom > y) return spot(el, it)
    return null
  }
  const stay = (it: Element | null | undefined) => (tapped.current = it && scroller.current ? spot(scroller.current, it) : null)
  const keep = (el: HTMLDivElement, h: Held) => {
    // Scrolled since, with the scroll event still to come? It stays by that
    // much further. (Not when there is less than was scrolled: the browser
    // moved it then, as it does all the time where it keeps things in place.)
    const end = el.scrollHeight - el.clientHeight
    const top = ANCHORS || (h.y > end && el.scrollTop >= end - 1) ? h.top : h.top - (el.scrollTop - h.y)
    // (Gone into its sub-agent's card, which just came: by the heights then.)
    const moved = h.el.isConnected ? h.el.getBoundingClientRect().top - el.getBoundingClientRect().top - top : el.scrollHeight - h.height
    if (Math.abs(moved) >= 1) el.scrollTop += moved
    ours.current = el.scrollTop // (or the browser has moved it just now)
    // It is where it was: what changes next goes by that, too.
    if (!ANCHORS) held.current = h.el.isConnected ? { el: h.el, top, height: el.scrollHeight, y: el.scrollTop } : hold(el)
  }

  // New session opened: jump to the end, or to an open request (opened
  // from Needs you, it is what it needs).
  useLayoutEffect(() => {
    stick.current = 'ask'
    place.current = placeAt(0, 0, 0)
    seen.current = null
    older.current = held.current = tapped.current = going.current = null
    follow()
  }, [session.id, loaded])

  useLayoutEffect(() => {
    const el = scroller.current
    if (!el) return
    const was = older.current
    older.current = null
    if (stick.current) follow()
    else if (!was) setShowJump(true)
    // (Not followed: this rather than what it held on to. And that at once,
    // not only when the height changes: with less than there was, the browser
    // moves it itself, and tells so first, as if someone had scrolled.)
    const h = was || (touching.current ? null : held.current)
    if (h && !stick.current) {
      keep(el, h)
      look(el)
    }
  }, [items, undrawn])

  // The next piece: a few rows more or less than the last, by how long that took.
  const drawMore = () => {
    const l = rows.current
    const from = l.findIndex((it) => it.id === drawn.current.id)
    if (from <= 0) return
    drawn.current = { sid: session.id, id: l[Math.max(0, from - piece.current.rows)].id }
    piece.current.began = performance.now()
    redraw(0)
  }
  useLayoutEffect(() => {
    const el = scroller.current
    const p = piece.current
    if (!el) return
    // (Reading the height lays the new rows out: part of what they take.)
    const short = el.scrollHeight < 2 * el.clientHeight
    // (At most twice as many as the last time: the next ones may be longer.)
    if (p.began) p.rows = Math.max(FEWEST, Math.min(p.rows * 2, Math.round((p.rows * PIECE) / Math.max(1, performance.now() - p.began))))
    p.began = 0
    // Not even a screen of them: the next one before anything shows.
    if (undrawn && short) drawMore()
  }, [undrawn, session.id])
  useEffect(() => {
    if (!undrawn) return
    let gone = false
    void (async () => {
      await painted()
      await atRest()
      const el = scroller.current
      if (gone || !el) return
      follow() // (scrolled up just now? The browser moves it along with the new rows.)
      older.current = hold(el)
      drawMore()
    })()
    return () => void (gone = true)
  }, [undrawn, session.id])

  useEffect(() => {
    const el = scroller.current
    const box = inner.current
    if (!el || !box) return
    // (The timeline's own box too: banners and the keyboard change it.)
    const ro = new ResizeObserver(follow)
    ro.observe(box)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // A finger on it. (Passive: the browser scrolls without waiting for this.)
  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const on = (e: TouchEvent) => (touching.current = e.touches.length > 0)
    const types = ['touchstart', 'touchend', 'touchcancel'] as const
    for (const x of types) el.addEventListener(x, on, { passive: true })
    return () => types.forEach((x) => el.removeEventListener(x, on))
  }, [])

  const settle = useRef(0)
  useEffect(() => () => clearTimeout(settle.current), [])
  const onScroll = () => {
    const el = scroller.current
    if (!el) return // (the page went on to another screen)
    const from = place.current.y
    stick.current = look(el)
    if (going.current !== null) {
      const left = (y: number) => Math.abs(y - going.current!)
      if (left(el.scrollTop) <= 1) {
        stick.current = 'ask'
        follow()
      }
      // Arrived, or the user took over.
      if (stick.current || left(el.scrollTop) > left(from)) going.current = null
    }
    if (stick.current) setShowJump(false)
    // (Moved by the page itself: it still holds on to what it did. The next
    // rows come every 40 ms, and the server's news in between.)
    if (Math.abs(el.scrollTop - ours.current) < 1) return
    scrolledAt.current = performance.now()
    if (ANCHORS) return
    held.current = null
    clearTimeout(settle.current)
    settle.current = window.setTimeout(() => (held.current = scroller.current && hold(scroller.current)), REST)
  }
  // Setting the scroll position while a finger scrolls, or it still runs on,
  // makes iOS stop short or jump.
  const atRest = async () => {
    while (scroller.current && (touching.current || performance.now() - scrolledAt.current < REST)) await new Promise((r) => setTimeout(r, 50))
  }

  const loadOlder = async () => {
    setLoadingOlder(true)
    try {
      const r = await api<{ items: Item[]; start: number }>('GET', `/api/sessions/${session.id}/items?before=${start}&limit=300`)
      await atRest()
      // (Not when another session has been opened meanwhile.)
      if (scroller.current && onScreen.current === session.id) older.current = hold(scroller.current)
      tl.prepend(r.items, r.start, start)
    } catch (e) {
      toastError(e)
    } finally {
      setLoadingOlder(false)
    }
  }

  const busy = session.status === 'running' || session.status === 'starting'

  // "Show in chat" from the Comments tab: scroll to the item (loading
  // earlier messages as needed) and mark it, or its thread.
  const jump = jumpTo.value
  useEffect(() => {
    if (!jump || jump.sid !== session.id || !loaded) return
    const el = inner.current?.querySelector(`[data-item="${CSS.escape(jump.item)}"]`)
    if (el) {
      jumpTo.value = null
      stick.current = false
      const md = jump.quote && el.querySelector('.msg-text')
      requestAnimationFrame(() => {
        held.current = null
        flash((jump.thread && document.getElementById(`th-${jump.thread}`)) || (md && findPassage(md, jump.quote!)) || el)
      })
    } else if (undrawn > 0) {
      // (Maybe one of those: this runs again with the next piece.)
    } else if (jump.here) {
      jumpTo.value = null
    } else if (start > 0) {
      if (!loadingOlder) loadOlder()
    } else {
      jumpTo.value = null
      toast(t('That part of the conversation isn’t there any more.'))
    }
  }, [jump, loaded, items, start, undrawn])

  // Passages comments are about, marked in the agent's replies.
  useEffect(() => {
    if (!comments) return
    for (const th of threads) {
      const q = th.anchor.quote
      if (!q || !th.anchor.item) continue
      const md = inner.current?.querySelector(`[data-item="${CSS.escape(th.anchor.item)}"][data-done] .md`)
      if (md && !md.querySelector(`mark[data-th="${CSS.escape(th.id)}"]`)) markPassage(md, q, th.id)
    }
  }, [threads, items, comments, undrawn, mathReady.value, diagramsDrawn.value])

  // Select some of a reply's text to reply to it, or comment on it (quote:
  // as comments keep it, passage: as the agent gets it).
  const [sel, setSel] = useState<{ item: Item; quote: string; passage: string; x: number; y: number } | null>(null)
  const noSel = () => setSel((was) => (was && stay(inner.current?.querySelector(`[data-item="${CSS.escape(was.item.id)}"]`)), null))
  useEffect(() => {
    if (!comments && !own) return
    let timer = 0
    const check = () => {
      const s = getSelection()
      if (!s || s.isCollapsed || !s.rangeCount) {
        // (The keyboard is on its buttons.)
        if (!document.activeElement?.closest('.sel-bar')) noSel()
        return
      }
      const r = s.getRangeAt(0)
      const at = (n: Node | null) => (n instanceof Element ? n : n?.parentElement)?.closest('.it.can-act[data-done]')
      const box = at(r.startContainer)
      if (!box || box !== at(r.endContainer) || !inner.current?.contains(box)) return noSel()
      const id = (box as HTMLElement).dataset.item!
      const item = tl.items.value[tl.idx.get(id) ?? -1]
      const quote = s.toString().replace(/\s+/g, ' ').trim()
      if (!item || item.kind === 'media' || !quote) return noSel()
      const md = own && repliable(item) && box.querySelector('.msg-text')
      const part = md ? passage(r, md) : ''
      if (!comments && !part) return noSel()
      stay(box)
      const rect = r.getBoundingClientRect()
      setSel({ item, quote: quote.length > 1000 ? quote.slice(0, 999) + '…' : quote, passage: part, x: rect.left + rect.width / 2, y: rect.bottom })
    }
    // Settle first: handles move while a finger drags them.
    const onChange = () => {
      clearTimeout(timer)
      timer = window.setTimeout(check, 250)
    }
    document.addEventListener('selectionchange', onChange)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('selectionchange', onChange)
    }
  }, [comments, own, session.id])
  const unselect = () => {
    getSelection()?.removeAllRanges()
    noSel()
  }
  useLayoutEffect(() => {
    const el = scroller.current
    const it = tapped.current
    tapped.current = null
    if (!el || !it || stick.current) return
    keep(el, it)
    if (held.current) held.current = hold(el)
  }, [act, sel])
  // (The same functions all the time, for Row's sake.)
  const tap = useCallback((el: Element, id: string) => (stay(el), setAct((was) => (was === id ? null : id))), [])
  const untap = useCallback(() => setAct(null), [])
  const selBar = sel && (
    <SelectionBar
      at={isTouch ? undefined : sel}
      onReply={sel.passage ? () => (unselect(), replyTo(session, sel.item, sel.passage)) : undefined}
      onComment={comments ? () => (unselect(), writeComment(session, { item: sel.item.id, label: itemLabel(sel.item), quote: sel.quote })) : undefined}
      onClose={unselect}
    />
  )

  return (
    <div class="timeline" ref={scroller} onScroll={onScroll}>
      {!isTouch && selBar}
      <div class="timeline-inner" ref={inner}>
        {(start > 0 || undrawn > 0) && (
          <button class="btn ghost small older" onClick={loadOlder} disabled={loadingOlder || undrawn > 0}>
            {loadingOlder || undrawn > 0 ? <Spinner size={12} /> : null} {t('Load earlier messages')}
          </button>
        )}
        {!loaded && (
          <div class="center dim pad">
            <Spinner />
          </div>
        )}
        {loaded && items.length === 0 && !busy && (!session.owner || session.owner === me.value?.id) && <div class="empty-chat dim">{t('Send a message to start.')}</div>}
        <Nest.Provider value={nest}>
        {(undrawn ? top.slice(undrawn) : top).map((it, i) => {
          const above = top[undrawn + i - 1]
          const ths = comments ? byItem.get(it.id) : undefined
          const can = comments && commentable(it)
          const reply = own && repliable(it)
          const rx = can ? reactions[it.id] : undefined
          return (
            <Row
              key={it.id}
              item={it}
              sid={session.id}
              cwd={session.cwd}
              owner={session.owner}
              last={it.id === lastResult}
              at={!above ? 'first' : snug(it, above) ? 'snug' : ''}
              s={can || reply || ths ? session : undefined}
              can={can}
              reply={reply}
              acting={act === it.id && !sel}
              threads={ths}
              rx={rx}
              onTap={tap}
              onDone={untap}
            />
          )
        })}
        {/* Approvals and questions still open, whoever asked, however far back. */}
        {asks.map((it, i) => (
          <div key={it.id} class={cls('it it-' + it.kind, 'open-ask', !i && !top.length && 'first')} data-item={it.id}>
            <ItemView item={it} sid={session.id} cwd={session.cwd} owner={session.owner} from={from.get(it.id)} />
          </div>
        ))}
        </Nest.Provider>
        {(busy || session.status === 'waiting') && <Working since={lastUserTs} status={session.status} owner={session.owner} />}
      </div>
      {isTouch && selBar}
      {showJump && (
        <button
          class="jump"
          onClick={() => {
            setShowJump(false)
            const el = scroller.current!
            const y = Math.round(restAt(el, 'ask'))
            if (Math.abs(el.scrollTop - y) <= 1) stick.current = 'ask'
            else going.current = y
            el.scrollTo({ top: y, behavior: 'smooth' })
          }}
        >
          <IDown size={16} />
        </button>
      )}
    </div>
  )
}
