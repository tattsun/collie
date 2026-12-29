// The session list's one-line rows, for people who use Home: a row for each
// Home conversation with the sessions it started folded under it, and one
// for each other person. What goes where is sessionGroups.ts.
import { signal } from '@preact/signals'
import type { ComponentChildren } from 'preact'
import { memo } from 'preact/compat'
import { useId, useState } from 'preact/hooks'
import type { Session } from '../types'
import { listState, type ListState } from '../attention'
import { rowState, type Branch, type Conversation, type Groups, type Person } from '../sessionGroups'
import { homeChat, homeProject, mine, projectById, route, scheduleById, shownStatus, turnFailed, userById, userName } from '../store'
import { describeTiming } from '../schedule'
import { t } from '../i18n'
import { clockOrDay, cls } from '../util'
import { Ago } from './Ago'
import { Archivable } from './Archive'
import { continuesText, failedText } from './AutoContinue'
import { PaddockHomes } from './HomeRows'
import { IArchive, IChevron, IClock, IComment, IHome, IPlus, IUsers } from './icons'
import { sharedByMe, sharedTitle } from './Marks'
import { PaddockMark } from './Paddocks'
import { PullMark } from './PullRequest'
import { ArchiveSessionsModal } from './Tidy'
import { StatusDot } from './ui'

const KEY = 'collie.list.open'
/** The rows opened in the list (each device remembers them): all are closed at first. */
const openRows = signal<ReadonlySet<string>>(
  (() => {
    try {
      return new Set<string>(JSON.parse(localStorage.getItem(KEY) || '[]'))
    } catch {
      return new Set<string>()
    }
  })(),
)

function toggleRow(k: string) {
  const next = new Set(openRows.value)
  if (!next.delete(k)) next.add(k)
  openRows.value = next
  // (The latest opened: rows long gone don't pile up.)
  localStorage.setItem(KEY, JSON.stringify([...next].slice(-200)))
}

/** What the rows go by besides the sessions under them. */
interface View {
  /** the session on screen: shown though the row it is under is closed */
  active?: string
  /** the one that was, while the rows are to stay where they are */
  pinned?: string
  /** archived sessions are shown: a row stays where it is once archived */
  keep: boolean
}

// ---------------------------------------------------------------- what a row says at its end

function stateWord(s: Session, st: ListState): string {
  switch (st) {
    case 'needs':
      return t('Needs you')
    case 'waiting':
      return t('Waiting for {name}', { name: userName(s.owner) })
    case 'failed':
      return turnFailed(s) === 'limit' ? t('Usage limit') : t('Error')
    case 'working':
      return s.status === 'idle' || s.status === 'stopped' ? t('Background') : t('Working')
    case 'later':
      // (In words: next to it is another time, when it stopped. The tooltip has the day and the time.)
      return t('Continues {time}', { time: clockOrDay(s.resetsAt || s.autoContinue!.at) })
    case 'new':
      return homeChat(s) ? t('New reply') : t('New result')
    default:
      return ''
  }
}

/** More about it, for the pointer. */
const stateTitle = (s: Session, st: ListState) => (st === 'failed' ? failedText(s) : st === 'later' ? continuesText(s) : undefined)

function countWord(st: ListState, n: number): string {
  switch (st) {
    case 'needs':
      return n === 1 ? t('1 needs you') : t('{n} need you', { n })
    case 'failed':
      return t('{n} failed', { n })
    case 'working':
      return t('{n} working', { n })
    case 'new':
      return n === 1 ? t('1 new result') : t('{n} new results', { n })
    default:
      return ''
  }
}

/** The end of every row: its state in a word, when there is one to speak of,
 *  and always how long ago something last happened in it. (Only the time makes
 *  room for the button to archive. The comma is for screen readers: "2 new
 *  results, 5m".) */
function End({ st, word, title, at }: { st: ListState; word: string; title?: string; at: number }) {
  return (
    <>
      {word && (
        <span class={cls('lrow-state', 'is-' + st)} title={title}>
          {word}
        </span>
      )}
      <span class="lrow-time sw-hide">
        <span class="sr-only">{t(', ')}</span>
        <Ago at={at} />
      </span>
    </>
  )
}

function CommentMark({ n }: { n?: number }) {
  if (!n) return null
  const title = t('{n} new comments', { n })
  return (
    <span class="srow-cm" role="img" title={title} aria-label={title}>
      <IComment size={11} />
      {n}
    </span>
  )
}

const Dot = ({ s }: { s: Session }) => (
  <StatusDot status={mine(s) && listState(s, true) === 'needs' ? 'waiting' : shownStatus(s)} unread={s.unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
)

// ---------------------------------------------------------------- the sessions under a row

/** A session under another row. project: which one it is in, when that isn't the same for all of them. */
const Kid = memo(function Kid({ s, active, project, keep }: { s: Session; active: boolean; project?: string; keep: boolean }) {
  const st = listState(s, mine(s))
  return (
    <Archivable s={s} keep={keep}>
      <a
        href={`#/s/${s.id}`}
        class={cls('lrow kid', active && 'active', s.unread && 'unread', s.archived && 'archived', st === 'done' && 'done')}
        aria-current={active ? 'page' : undefined}
        title={[s.title, projectById.value.get(s.projectId)?.name].filter(Boolean).join(' · ')}
      >
        <Dot s={s} />
        <span class="lrow-title">{s.title}</span>
        {s.schedule && !homeChat(s) && (
          <span class="srow-sched" role="img" title={t('Started by a schedule')} aria-label={t('Started by a schedule')}>
            <IClock size={11} />
          </span>
        )}
        <PullMark s={s} />
        <CommentMark n={s.commentsUnread} />
        {project && (
          <span class="lrow-chip">
            <span>{project}</span>
          </span>
        )}
        {sharedByMe(s) && (
          <span class="lrow-chip shared" title={sharedTitle(s)}>
            <IUsers size={11} />
            <span>{t('Shared')}</span>
          </span>
        )}
        <End st={st} word={stateWord(s, st)} title={stateTitle(s, st)} at={s.updatedAt} />
      </a>
    </Archivable>
  )
})

/** What is under a row: what goes on, then the finished in one line of
 *  their own. Closed, only the session on screen. */
function Under({ id, k, b, label, open, tidy, view }: { id: string; k: string; b: Branch; label: string; open: boolean; tidy?: boolean; view: View }) {
  const doneKey = 'done:' + k
  const doneOpen = openRows.value.has(doneKey)
  const [archiving, setArchiving] = useState<string[] | null>(null)
  const all = [...b.live, ...b.done]
  const work = all.filter((s) => !homeChat(s))
  const several = new Set(work.map((s) => s.projectId)).size > 1
  const kid = (s: Session) => (
    <Kid key={s.id} s={s} active={s.id === view.active} keep={view.keep} project={several && !homeChat(s) ? projectById.value.get(s.projectId)?.name : undefined} />
  )
  const shown = (l: Session[]) => l.filter((s) => s.id === view.active || s.id === view.pinned)
  if (!open) return <>{shown(all).map(kid)}</>
  const archived = b.done.filter((s) => s.archived).length
  const n = b.done.length - archived
  const mayArchive = tidy ? work.filter((s) => !s.archived).map((s) => s.id) : []
  return (
    <div id={id} class="lkids" role="group" aria-label={label}>
      {b.live.map(kid)}
      {b.done.length > 0 && (
        <div class="lrow more">
          <button type="button" class="lrow-go" aria-expanded={doneOpen} aria-controls={doneOpen ? id + '-done' : undefined} onClick={() => toggleRow(doneKey)}>
            <IChevron size={12} class="chev" />
            <span class="lrow-title">
              {[n > 0 && t('{n} finished', { n }), archived > 0 && t('{n} archived', { n: archived })].filter(Boolean).join(' · ')}
            </span>
          </button>
          {doneOpen && mayArchive.length > 0 && (
            <button type="button" class="btn ghost small" onClick={() => setArchiving(mayArchive)}>
              <IArchive size={13} /> {t('Archive…')}
            </button>
          )}
        </div>
      )}
      {doneOpen ? (
        <div id={id + '-done'} class="lkids" role="group" aria-label={t('{n} finished', { n: b.done.length })}>
          {b.done.map(kid)}
        </div>
      ) : (
        shown(b.done).map(kid)
      )}
      {archiving && <ArchiveSessionsModal ids={archiving} of={label} onClose={() => setArchiving(null)} />}
    </div>
  )
}

/** A row that only opens and closes what is under it. */
function FoldRow({ k, id, children, class: c }: { k: string; id: string; children: ComponentChildren; class?: string }) {
  const open = openRows.value.has(k)
  return (
    <button type="button" class={cls('lrow fold', c)} aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => toggleRow(k)}>
      <span class="lrow-tog">
        <IChevron size={14} class="chev" />
      </span>
      {children}
    </button>
  )
}

// ---------------------------------------------------------------- Home

function ConversationRow({ c, view }: { c: Conversation; view: View }) {
  const id = useId()
  const { s } = c
  const k = s.schedule ? 's:' + s.schedule : 'h:' + s.id
  const open = openRows.value.has(k)
  const has = c.live.length + c.done.length > 0
  const { state, n } = rowState(c)
  const sched = s.schedule ? scheduleById.value.get(s.schedule) : undefined
  // (Said of the clock, not written next to it: "5 12 29 12 *", cut short, read as 5 minutes ago.)
  const when = s.schedule ? [t('Started by a schedule'), sched && describeTiming(sched)].filter(Boolean).join(' · ') : ''
  const active = s.id === view.active
  return (
    <div class="lgroup">
      <Archivable s={s} keep={view.keep}>
        <div class={cls('lrow conv', active && 'active', s.unread && 'unread', s.archived && 'archived')}>
          {has ? (
            <button
              type="button"
              class="lrow-tog"
              aria-expanded={open}
              aria-controls={open ? id : undefined}
              aria-label={t('Sessions started from “{title}”', { title: s.title })}
              onClick={() => toggleRow(k)}
            >
              <IChevron size={14} class="chev" />
            </button>
          ) : (
            <span class="lrow-tog">
              <Dot s={s} />
            </span>
          )}
          <a class="lrow-go" href={`#/s/${s.id}`} aria-current={active ? 'page' : undefined} title={s.title}>
            <span class="lrow-title">{s.title}</span>
            {/* (What is under it speaks at the row's end: this is the conversation itself.) */}
            {has && c.own !== 'done' && <Dot s={s} />}
            <PaddockMark project={projectById.value.get(s.projectId)} />
            {when && (
              <span class="lrow-sched" role="img" title={when} aria-label={when}>
                <IClock size={11} />
              </span>
            )}
            <span class="grow" />
            <CommentMark n={c.comments + (s.commentsUnread || 0)} />
            <End st={state} word={n ? countWord(state, n) : stateWord(s, state)} title={n ? undefined : stateTitle(s, state)} at={c.at} />
          </a>
        </div>
      </Archivable>
      {has && <Under id={id} k={k} b={c} label={t('Sessions started from “{title}”', { title: s.title })} open={open} tidy view={view} />}
    </div>
  )
}

/** Sessions my Home started, with no conversation of it in the list: that
 *  one is archived or deleted, or a schedule Home made started them. */
function LooseRow({ b, view }: { b: Branch; view: View }) {
  const id = useId()
  const name = t('Other sessions Home started')
  return (
    <div class="lgroup">
      <FoldRow k="loose" id={id}>
        <span class="lrow-title">{name}</span>
        <CommentMark n={b.comments} />
        <End st={b.state} word={countWord(b.state, b.n)} at={b.at} />
      </FoldRow>
      <Under id={id} k="loose" b={b} label={name} open={openRows.value.has('loose')} tidy view={view} />
    </div>
  )
}

/** Whether the list has a part for Home. */
export const hasHome = (g: Groups) => g.home.length + g.quiet.length + g.loose.live.length + g.loose.done.length > 0

/** The list's part for Home. Its heading is the way to Home's own page and
 *  to a new conversation, in place of the sidebar's Home (HomeBox). */
export function HomePart({ g, view }: { g: Groups; view: View }) {
  const id = useId()
  const h = homeProject.value
  const conv = (c: Conversation) => <ConversationRow key={c.s.schedule || c.s.id} c={c} view={view} />
  const here = !!h && route.value.name === 'project' && route.value.id === h.id
  return (
    <>
      <div class="group-h home-h">
        <span role="heading" aria-level={2}>
          {h ? (
            <a href={`#/p/${h.id}`} aria-current={here ? 'page' : undefined} title={t('Talk about anything · coordinate your projects')}>
              <IHome size={12} /> {t('Home')}
            </a>
          ) : (
            t('Home')
          )}
        </span>
        {h && (
          <a class="icon-btn tiny wide-only" href={`#/new?project=${h.id}`} aria-label={t('New conversation with Home')} title={t('New conversation with Home')}>
            <IPlus size={14} />
          </a>
        )}
      </div>
      {g.home.map(conv)}
      {g.quiet.length > 0 && (
        <div class="lgroup">
          <FoldRow k="quiet" id={id} class="more">
            <span class="lrow-title">{t('Not used lately · {n}', { n: g.quiet.length })}</span>
          </FoldRow>
          {openRows.value.has('quiet') && (
            <div id={id} class="lkids" role="group" aria-label={t('Not used lately · {n}', { n: g.quiet.length })}>
              {g.quiet.map(conv)}
            </div>
          )}
        </div>
      )}
      {g.loose.live.length + g.loose.done.length > 0 && <LooseRow b={g.loose} view={view} />}
      {/* (On a phone, Home's page has them.) */}
      <div class="wide-only">
        <PaddockHomes />
      </div>
    </>
  )
}

// ---------------------------------------------------------------- other people

/** Someone else's sessions. (Nothing here can tell what their Home does: the server doesn't say.) */
export function PersonRow({ p, view }: { p: Person; view: View }) {
  const id = useId()
  const k = 'p:' + p.id
  const name = userName(p.id) || t('(former member)')
  return (
    <div class="lgroup">
      <FoldRow k={k} id={id}>
        <span class="avatar" aria-hidden="true">
          {(userById.value.get(p.id)?.displayName || '?').slice(0, 1).toUpperCase()}
        </span>
        <span class="lrow-title">{name}</span>
        <CommentMark n={p.comments} />
        <End st={p.state} word={countWord(p.state, p.n)} at={p.at} />
      </FoldRow>
      <Under id={id} k={k} b={p} label={t('{name}’s sessions', { name })} open={openRows.value.has(k)} view={view} />
    </div>
  )
}
