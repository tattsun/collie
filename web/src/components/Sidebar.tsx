import { signal } from '@preact/signals'
import { Brand } from '@collie/brand'
import type { ComponentChildren } from 'preact'
import { memo } from 'preact/compat'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Session } from '../types'
import { attention, canSeeMetrics, clock, conn, desktop, failed, go, groupById, homeChat, homeProject, issues, me, mine, notRun, notifyEnabled, projectById, projects, roomOn, route, schedules, sessionById, sessions, shownStatus, turnFailed, userName, users, version, waitsForAnswer, whereLabel } from '../store'
import { busy, listState } from '../attention'
import { groupSessions, inPlace, orderOf, usesHome, type GroupInput, type Groups } from '../sessionGroups'
import { setNotify } from '../notify'
import { showSide, SIDE, SIDE_ARIA_KEY, SIDE_CLOSE, SIDE_KEY, SIDE_OPEN, sideKey, slashForFilter, toggleSide } from '../side'
import { cls, home, isTouch } from '../util'
import { IArchive, IBell, IBellOff, IBox, IChevron, IClock, IComment, IFolder, IGrid, IHelp, IIssues, IPlus, IBranch, IRoom, ISearch, ISidebar, ITrash, IUsers, IX, Spinner } from './icons'
import { issuesForMe } from './Issues'
import { AgentBadge, Menu, StatusDot } from './ui'
import { Ago } from './Ago'
import { Archivable } from './Archive'
import { ArchiveSessionsModal, RemoveWorktreesModal } from './Tidy'
import { signOut } from '../authflow'
import { ImageIndicator } from './Images'
import { VersionBadge } from './Updates'
import { UsagePanel } from './Usage'
import { t, ts } from '../i18n'
import { fmtWhen } from '../schedule'
import { Checklist, showChecklist } from './Checklist'
import { AlertBanners } from './Alerts'
import { PasskeyBanner } from './Auth'
import { OpsBanner } from './Ops'
import { HomeChip, HomeMark, sharedByMe, WhoMark } from './Marks'
import { hasHome, HomePart, PersonRow } from './SessionGroups'
import { useInSight } from './useInSight'
import { useSteady } from './useSteady'
import { screens } from '../modules'
import { describeTool } from './tools'
import { PaddockMark } from './Paddocks'
import { PullMark } from './PullRequest'
import { HomeBox } from './HomeRows'
import { CancelContinue, continuesText, failedText } from './AutoContinue'
import { rank as fuzzyRank, type Match } from '../fuzzy'
import { Highlighted, ProjectPicker, projectItems, type PickItem } from './ProjectPicker'
import { projectGroups } from './NewSession'
import type { Project } from '../types'

export const listTab = signal<'sessions' | 'projects'>((localStorage.getItem('collie.tab') as any) || 'sessions')
/** Which project's sessions the list shows: '' all, a project's id (Home's too), or NOT_HOME.
 *  Kept under a new key: an older Collie (after a rollback) reads 'collie.filter'
 *  and, with one project, hides the choice, so a Home filter there would stick. */
export const projectFilter = signal<string>(localStorage.getItem('collie.project') ?? localStorage.getItem('collie.filter') ?? '')
/** The filter that leaves out my Home conversations (no project id looks like it). */
const NOT_HOME = '!home'
/** Whose sessions the list shows: 'mine', 'shared' (mine the group can view), '' for everyone's, or a user id. */
export const whoFilter = signal<string>(localStorage.getItem('collie.who') || '')
const showArchived = signal(false)

/** My Home conversation, between turns, with a request to mark issues Done for me to answer. */
const asksMe = (s: Session) => mine(s) && (s.doneAsk || 0) > 0 && (s.status === 'idle' || s.status === 'stopped')
/** What the list says of a session in a word. */
const stateOf = (s: Session) => listState(s, mine(s))

/** What my waiting session asks: the question, or what its agent wants to
 *  do, as the card in the conversation is headed. */
function Asks({ s }: { s: Session }) {
  const a = s.asking
  const homeMay = (s.homeMayAnswer || 0) > clock.value
  if (!a) return <div class="srow-preview warn">{homeMay ? t('Needs your input · Home may answer') : t('Needs your input')}</div>
  const plan = a.tool === 'ExitPlanMode'
  return (
    <div class="srow-preview warn asked">
      <b>
        {plan ? t('Plan ready') : s.waits === 'question' ? t('Question') : t('Approval')}
        {!!a.more && ` 1/${a.more + 1}`}
        {homeMay && ' · ' + t('Home may answer')}
      </b>
      {a.text ? ' ' + ts(a.text) : a.tool && !plan && ' ' + describeTool(a.tool, {}).label}
      {!a.text && a.detail && (
        <>
          {' '}
          <span class="mono">{a.detail}</span>
        </>
      )}
    </div>
  )
}

/** from: among the sessions of a list that has them by Home conversation, it says which one started it. */
const SessionRow = memo(function SessionRow({ s, active, project, home, keep, pj, from }: { s: Session; active: boolean; project?: string; home?: boolean; keep: boolean; pj?: Project; from?: boolean }) {
  // Unread for me: each person has their own read state.
  const unread = s.unread
  return (
    <Archivable s={s} keep={keep}>
      <a href={`#/s/${s.id}`} class={cls('srow', active && 'active', unread && 'unread', s.archived && 'archived', from && 'asks')} aria-current={active ? 'page' : undefined}>
        <StatusDot status={asksMe(s) ? 'waiting' : shownStatus(s)} unread={unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
        <div class="srow-main">
          <div class="srow-top">
            <span class="srow-title">{s.title}</span>
            <span class="srow-time sw-hide">
              <Ago at={s.updatedAt} />
            </span>
          </div>
          <div class="srow-meta">
            {home && <HomeChip />}
            <AgentBadge agent={s.agent} small />
            <HomeMark s={s} named={from} />
            {s.schedule && (
              <span class="srow-sched" title={t('Started by a schedule')}>
                <IClock size={11} />
              </span>
            )}
            {project && !home && <span class="srow-proj">{project}</span>}
            <PaddockMark project={pj} />
            <WhoMark s={s} />
            {s.worktree && s.branch && (
              <span class="srow-branch">
                <IBranch size={11} />
                {s.branch.replace(/^collie\//, '')}
              </span>
            )}
            <PullMark s={s} />
            {!!s.tasks?.length && (
              <span class="srow-bg" title={s.tasks.map((x) => x.title).join('\n')}>
                {t('{n} in background', { n: s.tasks.length })}
              </span>
            )}
            {!!s.commentsUnread && (
              <span class="srow-cm" title={t('{n} new comments', { n: s.commentsUnread })}>
                <IComment size={11} />
                {s.commentsUnread}
              </span>
            )}
          </div>
          {s.status === 'waiting' && mine(s) ? (
            <Asks s={s} />
          ) : (s.doneAsk || 0) > 0 && mine(s) ? (
            <div class="srow-preview warn">{t('Home asks to mark {n} issues Done', { n: s.doneAsk || 0 })}</div>
          ) : s.status === 'waiting' ? (
            <div class="srow-preview">{t('Waiting for {name}', { name: userName(s.owner) })}</div>
          ) : s.autoContinue ? (
            <div class={cls('srow-preview auto', mine(s) && 'can-cancel')}>{continuesText(s)}</div>
          ) : turnFailed(s) ? (
            <div class="srow-preview err">{failedText(s)}</div>
          ) : s.preview ? (
            <div class="srow-preview">{s.preview}</div>
          ) : null}
        </div>
      </a>
      {/* (Not in the link: a button of its own on the row.) */}
      {s.autoContinue && mine(s) && !waitsForAnswer(s) && <CancelContinue s={s} class="srow-cancel" />}
    </Archivable>
  )
})

function SessionList() {
  const r = route.value
  const pmap = projectById.value
  const h = homeProject.value
  // A project that is gone (or no Home to leave out): all of them.
  const filter = projectFilter.value === NOT_HOME ? (h ? NOT_HOME : '') : pmap.has(projectFilter.value) ? projectFilter.value : ''
  const shown = (s: Session) => !filter || (filter === NOT_HOME ? !homeChat(s) : s.projectId === filter)
  // The people whose sessions I can see, besides me.
  const others = useMemo(() => {
    const ids = new Set<string>()
    for (const s of sessions.value) if (s.owner && s.owner !== me.value?.id) ids.add(s.owner)
    return users.value.filter((u) => ids.has(u.id))
  }, [sessions.value, users.value])
  // A person who has no session in view any more: everyone's.
  const who = whoFilter.value === 'mine' || whoFilter.value === 'shared' || others.some((u) => u.id === whoFilter.value) ? whoFilter.value : ''
  const activeId = r.name === 'session' ? r.id : undefined
  const match = (s: Session) => (!filter || shown(s)) && (who === 'mine' ? mine(s) : who === 'shared' ? sharedByMe(s) : !who || s.owner === who)
  const archivedCount = sessions.value.filter((s) => s.archived && match(s)).length

  // The rows, by what they are to me once I use Home. One person's sessions
  // alone are a plain list, as everything is without Home.
  const plain = (!!who && who !== 'mine' && who !== 'shared') || !usesHome({ sessions: sessions.value, mine, homeChat })
  const input: GroupInput = { sessions: sessions.value, match, showArchived: showArchived.value, mine, homeChat, state: stateOf, busy, name: userName, active: activeId, plain, now: Date.now() }
  const box = useRef<HTMLDivElement>(null)
  const steady = useSteady(box, '.srow, .lrow')
  const last = useRef<{ asked: string; g: Groups; pinned?: string } | null>(null)
  const asked = JSON.stringify([filter, who, showArchived.value, plain])
  const same = last.current?.asked === asked
  if (same && steady.held()) {
    const get = (id: string) => {
      const s = sessionById.value.get(id)
      return s && (showArchived.value || !s.archived) ? s : undefined
    }
    last.current = { ...last.current!, g: inPlace(last.current!.g, get, stateOf) }
  } else {
    if (same) steady.news()
    last.current = { asked, g: groupSessions(input), pinned: activeId }
  }
  const { g, pinned } = last.current
  useInSight(box, activeId, asked, orderOf(g))
  const view = { active: activeId, pinned, keep: showArchived.value }
  const homePart = hasHome(g)
  const above = g.needs.length > 0 || homePart
  const [tidy, setTidy] = useState<'' | 'archive' | 'worktrees'>('')
  // Archiving many at once: my own sessions, when the list shows them.
  const archivable = (who === '' || who === 'mine') && sessions.value.some((s) => mine(s) && !s.archived && shown(s) && !homeChat(s))
  // Removing archived sessions' worktrees, when the list shows those.
  const parked =
    showArchived.value &&
    (who === '' || who === 'mine') &&
    sessions.value.some((s) => mine(s) && s.archived && s.worktree && !s.worktreeRemoved && shown(s) && !homeChat(s))
  // The tidy dialogs never list Home conversations: Home's filter can't open them.
  const tidyProject = filter && filter !== NOT_HOME ? filter : undefined
  // Choosing a project: when there are several, or Home conversations besides
  // one; and always while one is chosen, so the choice can be undone.
  const byProject = projects.value.length > 1 || (projects.value.length > 0 && sessions.value.some(homeChat)) || !!filter

  const row = (s: Session, from?: boolean) => (
    <SessionRow key={s.id} s={s} active={s.id === activeId} project={pmap.get(s.projectId)?.name} home={homeChat(s)} keep={showArchived.value} pj={pmap.get(s.projectId)} from={from} />
  )
  return (
    <>
      <SideNav home={!homePart} />
      <div class="slist" ref={box}>
        {(byProject || others.length > 0) && (
          <div class="filters">
            {others.length > 0 && (
              <select
                class="select filter"
                value={who}
                aria-label={t('Whose sessions')}
                onChange={(e) => {
                  whoFilter.value = (e.target as HTMLSelectElement).value
                  localStorage.setItem('collie.who', whoFilter.value)
                }}
              >
                <option value="">{t('Whole team')}</option>
                <option value="mine">{t('Mine')}</option>
                <option value="shared">{t('Mine · shared')}</option>
                {others.map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.displayName}
                  </option>
                ))}
              </select>
            )}
            {byProject && (
              <ProjectPicker
                small
                items={[
                  { id: '', name: t('All projects'), group: '', kind: 'all' } as PickItem,
                  ...(h ? [{ id: NOT_HOME, name: t('All except Home'), group: '', kind: 'all' } as PickItem] : []),
                  ...projectItems({ home: h, groups: projectGroups(projects.value) }),
                ]}
                value={filter}
                onChange={(id) => {
                  projectFilter.value = id
                  localStorage.setItem('collie.project', id)
                }}
              />
            )}
          </div>
        )}
        {g.needs.length > 0 && <GroupHead warn>{t('Needs you · {n}', { n: g.needs.length })}</GroupHead>}
        {g.needs.map((s) => row(s, !plain))}
        {homePart && <HomePart g={g} view={view} />}
        {above && g.own.length > 0 && <GroupHead>{t('Sessions')}</GroupHead>}
        {g.own.map((s) => row(s))}
        {g.people.length > 0 && <GroupHead>{t('Other members')}</GroupHead>}
        {g.people.map((p) => (
          <PersonRow key={p.id} p={p} view={view} />
        ))}
        {!above && g.own.length + g.people.length === 0 && (
          <div class="empty dim">
            {projects.value.length === 0 ? t('Create a project to get started.') : who || filter ? t('No sessions here.') : t('No sessions yet.')}
            <button class="btn primary" onClick={() => go(projects.value.length ? '#/new' : '#/projects?new=1')}>
              <IPlus size={15} /> {projects.value.length ? t('New session') : t('New project')}
            </button>
          </div>
        )}
        {(archivable || archivedCount > 0) && (
          <div class="list-foot">
            {archivable && (
              <button type="button" class="btn ghost small" onClick={() => setTidy('archive')}>
                <IArchive size={14} /> {t('Archive sessions…')}
              </button>
            )}
            {parked && (
              <button type="button" class="btn ghost small" onClick={() => setTidy('worktrees')}>
                <ITrash size={14} /> {t('Remove worktrees…')}
              </button>
            )}
            {archivedCount > 0 && (
              <button type="button" class="btn ghost small" onClick={() => (showArchived.value = !showArchived.value)}>
                {showArchived.value ? t('Hide archived ({n})', { n: archivedCount }) : t('Show archived ({n})', { n: archivedCount })}
              </button>
            )}
          </div>
        )}
        {tidy === 'archive' && <ArchiveSessionsModal projectId={tidyProject} onClose={() => setTidy('')} />}
        {tidy === 'worktrees' && <RemoveWorktreesModal projectId={tidyProject} onClose={() => setTidy('')} />}
      </div>
    </>
  )
}

const GroupHead = ({ warn, children }: { warn?: boolean; children: ComponentChildren }) => (
  <div class={cls('group-h', warn && 'warn')} role="heading" aria-level={2}>
    {children}
  </div>
)

/** Above the list: on a phone, these are tabs of the tab bar, or under its
 *  More. home: false where the list has a part for Home itself. */
function SideNav({ home }: { home: boolean }) {
  return (
    <div class="side-nav">
      {home && <HomeBox />}
      <IssuesRow />
      <SchedulesRow />
      <ToolRows />
    </div>
  )
}

/** What the project list is narrowed to: kept while the list is out of sight (a phone showing a project). */
const projectQuery = signal('')
/** From this many projects, the list has a filter box at its top. */
const FILTER_FROM = 6

function ProjectList() {
  const r = route.value
  const sections = useMemo(() => {
    // Labels are translated at render time (this memo doesn't depend on the language).
    const out: { key: string; label: string; items: typeof projects.value }[] = []
    const mine = projects.value.filter((p) => !p.ownerGroup)
    if (mine.length) out.push({ key: 'me', label: '', items: mine })
    const byGroup = new Map<string, typeof projects.value>()
    for (const p of projects.value) {
      if (!p.ownerGroup) continue
      if (!byGroup.has(p.ownerGroup)) byGroup.set(p.ownerGroup, [])
      byGroup.get(p.ownerGroup)!.push(p)
    }
    for (const [gid, items] of byGroup) out.push({ key: gid, label: groupById.value.get(gid)?.name || '', items })
    return out
  }, [projects.value, groupById.value])
  const q = projectQuery.value
  // Each section keeps its place; in it, the projects that match, best first.
  const shown = useMemo(
    () =>
      sections
        .map((sec) => ({ ...sec, rows: fuzzyRank(sec.items, q, (p) => p.name, (p) => p.id).map(({ item, match }) => ({ p: item, match: q.trim() ? match : undefined as Match | undefined })) }))
        .filter((sec) => sec.rows.length),
    [sections, q],
  )
  const counts = useMemo(() => {
    const m = new Map<string, { n: number; busy: number }>()
    for (const s of sessions.value) {
      if (s.archived) continue
      const c = m.get(s.projectId) || { n: 0, busy: 0 }
      c.n++
      if (busy(s) || s.status === 'waiting') c.busy++
      m.set(s.projectId, c)
    }
    return m
  }, [sessions.value])
  const filterable = projects.value.length >= FILTER_FROM || !!q
  const box = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!filterable) return
    const key = (e: KeyboardEvent) => {
      const f = box.current
      if (!f || !slashForFilter(e)) return
      showSide()
      // (Not when the list is out of sight: a phone showing another screen.)
      if (!f.offsetParent) return
      e.preventDefault()
      f.focus()
      f.select()
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [filterable])
  const setQ = (v: string) => (projectQuery.value = v)
  return (
    <div class="slist" ref={list}>
      {filterable && (
        <div class="side-filter">
          <ISearch size={13} />
          <input
            ref={box}
            class="side-filter-input"
            type="text"
            value={q}
            placeholder={t('Filter projects')}
            aria-label={t('Filter projects')}
            autocomplete="off"
            autocapitalize="off"
            spellcheck={false}
            enterkeyhint="go"
            onInput={(e) => setQ((e.target as HTMLInputElement).value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                e.preventDefault()
                if (q) setQ('')
                else box.current?.blur()
              } else if (e.key === 'Enter') {
                // The best match.
                const first = shown[0]?.rows[0]?.p
                if (q.trim() && first) {
                  e.preventDefault()
                  go(`#/p/${first.id}`)
                }
              } else if (e.key === 'ArrowDown') {
                const a = list.current?.querySelector<HTMLAnchorElement>('a.prow')
                if (a) {
                  e.preventDefault()
                  a.focus()
                }
              }
            }}
          />
          {q ? (
            <button type="button" class="icon-btn tiny" aria-label={t('Clear the search')} onClick={() => (setQ(''), box.current?.focus())}>
              <IX size={12} />
            </button>
          ) : (
            !isTouch && <kbd class="side-filter-kbd" title={t('Press / to filter')}>/</kbd>
          )}
        </div>
      )}
      {shown.map((sec) => (
        <div key={sec.key} class="slist">
          {sections.length > 1 && (
            <div class="group-h">
              {sec.key !== 'me' && <IUsers size={11} />} {sec.key === 'me' ? t('Personal') : sec.label || t('Group')}
            </div>
          )}
          {sec.rows.map(({ p, match }) => {
        const c = counts.get(p.id)
        return (
          <a key={p.id} href={`#/p/${p.id}`} class={cls('prow', r.name === 'project' && r.id === p.id && 'active')}>
            {p.runtime === 'container' ? <IBox size={16} /> : <IFolder size={16} />}
            <div class="srow-main">
              <div class="srow-top">
                <span class="srow-title">
                  <Highlighted text={p.name} match={match} />
                </span>
                <PaddockMark project={p} />
                {p.status === 'cloning' && <Spinner size={12} />}
                {c && <span class="srow-time">{c.busy ? t('{busy} active · {n}', { busy: c.busy, n: c.n }) : c.n}</span>}
              </div>
              <div class="srow-preview mono">{p.status === 'error' ? ts(p.error || '') : (p.elsewhere ? whereLabel(p) + ' · ' : '') + home(p.path)}</div>
            </div>
          </a>
        )
      })}
        </div>
      ))}
      {sections.length > 0 && shown.length === 0 && <div class="empty dim">{t('No projects match.')}</div>}
      {sections.length === 0 && (
        <div class="empty dim">
          {t('Create a project to get started.')}
          <button class="btn primary" onClick={() => go('#/projects?new=1')}>
            <IPlus size={15} /> {t('New project')}
          </button>
        </div>
      )}
    </div>
  )
}

// Schedules: runs at set times (one line; a page of their own).
function SchedulesRow() {
  const r = route.value
  const on = schedules.value.filter((s) => !s.paused && s.nextAt)
  const next = on.reduce<(typeof on)[number] | null>((a, s) => (!a || s.nextAt! < a.nextAt! ? s : a), null)
  const running = schedules.value.some((s) => s.runs?.[0]?.status === 'running')
  return (
    <a href="#/schedules" class={cls('prow sched-row', r.name === 'schedules' && 'active')}>
      <IClock size={15} />
      <span class="srow-title">{t('Schedules')}</span>
      {running && <Spinner size={11} />}
      {notRun.value.length > 0 ? (
        <span class="srow-time warn">{t('{n} didn’t run', { n: notRun.value.length })}</span>
      ) : (
        <span class="srow-time">{next ? t('next {when}', { when: fmtWhen(next.nextAt!) }) : schedules.value.length ? '' : t('Run at set times')}</span>
      )}
    </a>
  )
}

// Issues: mine, every project's board, epics (one line; pages of their own).
function IssuesRow() {
  const r = route.value
  const uid = me.value?.id
  const mineOpen = issues.value.filter((x) => x.assignee === uid && (x.status === 'todo' || x.status === 'in_progress' || x.status === 'in_review')).length
  const want = issuesForMe()
  return (
    <a href="#/issues" class={cls('prow sched-row', (r.name === 'issues' || r.name === 'issue' || r.name === 'epic') && 'active')}>
      <IIssues size={15} />
      <span class="srow-title">{t('Issues')}</span>
      {want > 0 && <span class="badge">{want}</span>}
      <span class="srow-time">{mineOpen ? t('{n} open for you', { n: mineOpen }) : issues.value.length ? '' : t('Plan the work')}</span>
    </a>
  )
}

const TOOLS_KEY = 'collie.tools'
/** Whether the tools are listed (each device remembers it). */
const toolsOpen = signal(localStorage.getItem(TOOLS_KEY) === '1')
/** Up to this many tools are listed as they are: folding them would hide them to save a line. */
const TOOLS_FOLD_OVER = 2

// The room and the screens another build adds, folded under "Tools (n)" when
// they are many. Folded, the one I am on still shows. What the others say
// after their names doesn't: it is how things are ("2 at work"), nothing
// that waits for me.
function ToolRows() {
  const names = [...(roomOn.value ? [t('Room')] : []), ...screens.value.map((s) => s.label())]
  if (names.length <= TOOLS_FOLD_OVER) {
    return (
      <>
        <RoomRow />
        <ModuleRows />
      </>
    )
  }
  const r = route.value
  const open = toolsOpen.value
  const toggle = () => {
    toolsOpen.value = !open
    localStorage.setItem(TOOLS_KEY, open ? '0' : '1')
  }
  return (
    <>
      <button type="button" class="prow sched-row tools-head" aria-expanded={open} aria-controls="side-tools" title={names.join(' · ')} onClick={toggle}>
        <IGrid size={15} />
        <span class="srow-title">{t('Tools ({n})', { n: names.length })}</span>
        <IChevron size={12} class="chev" />
      </button>
      <div id="side-tools" class="tools-rows">
        {(open || r.name === 'room') && <RoomRow />}
        <ModuleRows only={open ? undefined : r.name === 'module' ? r.id : ''} />
      </div>
    </>
  )
}

// The room (on unless turned off, by the user or an admin): the agents at work,
// drawn in a pixel-art office.
export function RoomRow() {
  if (!roomOn.value) return null
  const r = route.value
  const n = sessions.value.filter((s) => !s.archived && !homeChat(s) && (s.status === 'running' || s.status === 'starting')).length
  return (
    <a href="#/room" class={cls('prow sched-row', r.name === 'room' && 'active')} aria-current={r.name === 'room' ? 'page' : undefined}>
      <IRoom size={15} />
      <span class="srow-title">{t('Room')}</span>
      <span class="srow-time">{n ? t('{n} at work', { n }) : ''}</span>
    </a>
  )
}

// Screens another build adds (modules.ts), one line each like Schedules; with
// only, just the one with that path.
export function ModuleRows({ only }: { only?: string }) {
  const r = route.value
  return (
    <>
      {screens.value.map((s) => {
        if (only !== undefined && s.path !== only) return null
        const Icon = s.icon
        const note = s.note?.()
        const here = r.name === 'module' && r.id === s.path
        return (
          <a key={s.path} href={`#/${s.path}`} class={cls('prow sched-row', here && 'active')} aria-current={here ? 'page' : undefined}>
            {Icon && <Icon size={15} />}
            <span class="srow-title">{s.label()}</span>
            {note && <span class="srow-time">{note}</span>}
          </a>
        )
      })}
    </>
  )
}

/** Brings the sidebar back when it is put away: at the top left of every
 *  screen, with how many sessions are under Needs you. */
export function SideOpen() {
  useEffect(() => {
    document.addEventListener('keydown', sideKey)
    return () => document.removeEventListener('keydown', sideKey)
  }, [])
  const n = attention.value.filter((s) => waitsForAnswer(s) || failed(s)).length
  const needs = n ? t('Needs you · {n}', { n }) : ''
  return (
    <button
      type="button"
      id={SIDE_OPEN}
      class="icon-btn side-open"
      aria-label={[t('Sidebar'), needs].filter(Boolean).join(', ')}
      aria-expanded={false}
      aria-controls={SIDE}
      aria-keyshortcuts={SIDE_ARIA_KEY}
      title={[t('Show the sidebar ({key})', { key: SIDE_KEY }), needs].filter(Boolean).join('\n')}
      onClick={toggleSide}
    >
      <ISidebar size={18} />
      {n > 0 && <span class="badge">{n}</span>}
    </button>
  )
}

function ConnDot() {
  return <span class={cls('conn', conn.value)} title={conn.value === 'online' ? t('online') : conn.value === 'offline' ? t('offline') : t('connecting')} />
}

export function Sidebar() {
  const tab = listTab.value
  const setTab = (t: 'sessions' | 'projects') => {
    listTab.value = t
    localStorage.setItem('collie.tab', t)
  }
  const n = attention.value.filter(waitsForAnswer).length
  const bell = notifyEnabled.value ? t('Notifications on') : t('Notifications off')
  return (
    <aside class="sidebar" id={SIDE}>
      <header class="side-head">
        <a href="#/" class="brand">
          <Brand where="list" />
          <ConnDot />
        </a>
        {/* What the list below lists, made new: up here, it's there however
            long the list is. */}
        {tab === 'projects' ? (
          <button class="btn primary small" onClick={() => go('#/projects?new=1')}>
            <IPlus size={15} /> {t('New project')}
          </button>
        ) : (
          <button class="btn primary small" onClick={() => go('#/new')} disabled={projects.value.length === 0}>
            <IPlus size={15} /> {t('New')}
          </button>
        )}
      </header>
      {/* On a phone this list is the whole home screen, and the main pane
          with the banners isn't shown: an update's restart, the firewall
          and recovery links waiting for approval show here. */}
      <div class="side-banners">
        <PasskeyBanner />
        <OpsBanner />
        <AlertBanners />
      </div>
      <div class="side-tabs">
        <button class={cls('side-tab', tab === 'sessions' && 'on')} onClick={() => setTab('sessions')}>
          {t('Sessions')}{n > 0 && <span class="badge">{n}</span>}
        </button>
        <button class={cls('side-tab', tab === 'projects' && 'on')} onClick={() => setTab('projects')}>
          {t('Projects')}
        </button>
        <button
          type="button"
          id={SIDE_CLOSE}
          class="icon-btn side-close wide-only"
          aria-label={t('Sidebar')}
          aria-expanded={true}
          aria-controls={SIDE}
          aria-keyshortcuts={SIDE_ARIA_KEY}
          title={t('Hide the sidebar ({key})', { key: SIDE_KEY })}
          onClick={toggleSide}
        >
          <ISidebar size={17} />
        </button>
      </div>
      <div class="side-scroll">
        <Checklist />
        {tab === 'projects' && <SideNav home />}
        {tab === 'sessions' ? <SessionList /> : <ProjectList />}
      </div>
      <div class="wide-only">
        <UsagePanel />
      </div>
      <footer class="side-foot wide-only">
        <Menu
          up
          label={t('Account menu')}
          trigger={
            <span class="acct-trigger" title={me.value?.displayName}>
              <span class="avatar">{(me.value?.displayName || '?').slice(0, 1).toUpperCase()}</span>
              <span class="acct-label">{t('Account')}</span>
            </span>
          }
          items={[
            { label: t('Settings'), onClick: () => go('#/settings') },
            { label: t('Help'), onClick: () => go('#/help') },
            { label: t('Getting started'), onClick: showChecklist },
            ...(canSeeMetrics.value ? [{ label: t('Server metrics'), onClick: () => go('#/metrics') }] : []),
            ...(desktop.value ? [] : [{ label: t('Sign out'), onClick: signOut, danger: true }]),
          ]}
        />
        <button class={cls('foot-btn foot-icon', notifyEnabled.value && 'on')} onClick={() => setNotify(!notifyEnabled.value)} title={bell} aria-label={bell}>
          {notifyEnabled.value ? <IBell size={14} /> : <IBellOff size={14} />}
        </button>
        <span class="foot-end">
          <a href="#/help" class={cls('foot-btn foot-icon', route.value.name === 'help' && 'on')} title={t('Help')} aria-label={t('Help')}>
            <IHelp size={14} />
          </a>
          <VersionBadge version={version.value} />
        </span>
        <ImageIndicator />
      </footer>
    </aside>
  )
}
