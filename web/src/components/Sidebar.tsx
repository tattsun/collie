import { signal } from '@preact/signals'
import { Brand } from '@collie/brand'
import { memo } from 'preact/compat'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Session } from '../types'
import { attention, canSeeMetrics, clock, conn, desktop, failed, go, groupById, homeChat, homeProject, issues, me, mine, notifyEnabled, projectById, projects, roomOn, route, schedules, sessions, shownStatus, turnFailed, userName, users, version, waitsForAnswer, whereLabel } from '../store'
import { setNotify } from '../notify'
import { dialogOpen, showSide, SIDE, SIDE_ARIA_KEY, SIDE_CLOSE, SIDE_KEY, SIDE_OPEN, sideKey, toggleSide } from '../side'
import { ago, cls, home, clockTime, isTouch } from '../util'
import { IArchive, IBell, IBox, IClock, IComment, IFolder, IHelp, IIssues, IPlus, IBranch, IRoom, ISearch, ISidebar, ITrash, IUsers, IX, Spinner } from './icons'
import { issuesForMe } from './Issues'
import { AgentBadge, Menu, StatusDot } from './ui'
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
import { screens } from '../modules'
import { PaddockMark } from './Paddocks'
import { PullMark } from './PullRequest'
import { HomeBox } from './HomeRows'
import { CancelContinue, continuesText } from './AutoContinue'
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

// Busy: its agent is working, in a turn or in the background.
const busy = (s: Session) => s.status === 'running' || s.status === 'starting' || !!s.tasks?.length
/** Needs me: my session waits for me or failed (other people's are theirs). */
const needsMe = (s: Session) => mine(s) && (waitsForAnswer(s) || failed(s))
/** My Home conversation, between turns, with a request to mark issues Done for me to answer. */
const asksMe = (s: Session) => mine(s) && (s.doneAsk || 0) > 0 && (s.status === 'idle' || s.status === 'stopped')
const rank = (s: Session) => (needsMe(s) ? (waitsForAnswer(s) ? 0 : 1) : busy(s) ? 2 : 3)

const SessionRow = memo(function SessionRow({ s, active, project, home, keep, pj }: { s: Session; active: boolean; project?: string; home?: boolean; keep: boolean; pj?: Project }) {
  // Unread for me: each person has their own read state.
  const unread = s.unread
  return (
    <Archivable s={s} keep={keep}>
      <a href={`#/s/${s.id}`} class={cls('srow', active && 'active', unread && 'unread', s.archived && 'archived')}>
        <StatusDot status={asksMe(s) ? 'waiting' : shownStatus(s)} unread={unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
        <div class="srow-main">
          <div class="srow-top">
            <span class="srow-title">{s.title}</span>
            <span class="srow-time sw-hide">{ago(s.updatedAt)}</span>
          </div>
          <div class="srow-meta">
            {home && <HomeChip />}
            <AgentBadge agent={s.agent} small />
            <HomeMark s={s} />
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
            <div class="srow-preview warn">{(s.homeMayAnswer || 0) > clock.value ? t('Needs your input · Home may answer') : t('Needs your input')}</div>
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

/** What a failed last turn says in the list. */
export function failedText(s: Session): string {
  if (turnFailed(s) !== 'limit') return t('Ended with an error')
  return s.resetsAt && s.resetsAt > Date.now() ? t('Usage limit reached · resets around {time}', { time: clockTime(s.resetsAt) }) : t('Usage limit reached')
}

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
  const { needs, rest, archivedCount } = useMemo(() => {
    let list = sessions.value
    if (filter) list = list.filter(shown)
    if (who === 'mine') list = list.filter(mine)
    else if (who === 'shared') list = list.filter(sharedByMe)
    else if (who) list = list.filter((s) => s.owner === who)
    const archivedCount = list.filter((s) => s.archived).length
    if (!showArchived.value) list = list.filter((s) => !s.archived)
    const sorted = [...list].sort((a, b) => rank(a) - rank(b) || b.updatedAt - a.updatedAt)
    return {
      needs: sorted.filter(needsMe),
      rest: sorted.filter((s) => !needsMe(s)),
      archivedCount,
    }
  }, [sessions.value, pmap, h, filter, who, showArchived.value])
  const activeId = r.name === 'session' ? r.id : undefined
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

  return (
    <div class="slist">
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
      {needs.length > 0 && <div class="group-h warn">{t('Needs you · {n}', { n: needs.length })}</div>}
      {needs.map((s) => (
        <SessionRow key={s.id} s={s} active={s.id === activeId} project={pmap.get(s.projectId)?.name} home={homeChat(s)} keep={showArchived.value} pj={pmap.get(s.projectId)} />
      ))}
      {needs.length > 0 && rest.length > 0 && <div class="group-h">{t('Sessions')}</div>}
      {rest.map((s) => (
        <SessionRow key={s.id} s={s} active={s.id === activeId} project={pmap.get(s.projectId)?.name} home={homeChat(s)} keep={showArchived.value} pj={pmap.get(s.projectId)} />
      ))}
      {needs.length + rest.length === 0 && (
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
  )
}

/** What the project list is narrowed to: kept while the list is out of sight (a phone showing a project). */
const projectQuery = signal('')
/** From this many projects, the list has a filter box at its top. */
const FILTER_FROM = 6

/** Whether the "/" typed is the shortcut to the filter: not while typing somewhere, nor with a dialog open. */
function slashForFilter(e: KeyboardEvent): boolean {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return false
  const el = e.target as HTMLElement | null
  if (el?.closest?.('input, textarea, select, [contenteditable]:not([contenteditable="false"]), .xterm')) return false
  return !dialogOpen()
}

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
      <span class="srow-time">{next ? t('next {when}', { when: fmtWhen(next.nextAt!) }) : schedules.value.length ? '' : t('Run at set times')}</span>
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

// The room (on unless turned off, by the user or an admin): the agents at work,
// drawn in a pixel-art office.
export function RoomRow() {
  if (!roomOn.value) return null
  const r = route.value
  const n = sessions.value.filter((s) => !s.archived && !homeChat(s) && (s.status === 'running' || s.status === 'starting')).length
  return (
    <a href="#/room" class={cls('prow sched-row', r.name === 'room' && 'active')}>
      <IRoom size={15} />
      <span class="srow-title">{t('Room')}</span>
      <span class="srow-time">{n ? t('{n} at work', { n }) : ''}</span>
    </a>
  )
}

// Screens another build adds (modules.ts), one line each like Schedules.
export function ModuleRows() {
  const r = route.value
  return (
    <>
      {screens.value.map((s) => {
        const Icon = s.icon
        const note = s.note?.()
        return (
          <a key={s.path} href={`#/${s.path}`} class={cls('prow sched-row', r.name === 'module' && r.id === s.path && 'active')}>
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

export function Sidebar() {
  const tab = listTab.value
  const setTab = (t: 'sessions' | 'projects') => {
    listTab.value = t
    localStorage.setItem('collie.tab', t)
  }
  const n = attention.value.filter(waitsForAnswer).length
  return (
    <aside class="sidebar" id={SIDE}>
      <header class="side-head">
        <a href="#/" class="brand">
          <Brand where="list" />
        </a>
        <span class={cls('conn', conn.value)} title={conn.value === 'online' ? t('online') : conn.value === 'offline' ? t('offline') : t('connecting')} />
        <span class="grow" />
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
        {/* On a phone these are tabs of the tab bar, or under its More. */}
        <div class="side-nav">
          <HomeBox />
          <IssuesRow />
          <SchedulesRow />
          <RoomRow />
          <ModuleRows />
        </div>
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
            { label: t('{name} — account', { name: me.value?.displayName || '' }), onClick: () => go('#/account') },
            { label: t('Agent accounts'), onClick: () => go('#/account/agents') },
            ...(desktop.value ? [] : [{ label: t('Groups'), onClick: () => go('#/groups') }]),
            { label: t('Help'), onClick: () => go('#/help') },
            { label: t('Getting started'), onClick: showChecklist },
            ...(canSeeMetrics.value ? [{ label: t('Server metrics'), onClick: () => go('#/metrics') }] : []),
            ...(me.value?.admin ? [{ label: t('Admin'), onClick: () => go('#/admin') }] : []),
            ...(desktop.value ? [] : [{ label: t('Sign out'), onClick: signOut, danger: true }]),
          ]}
        />
        <button class={cls('foot-btn', notifyEnabled.value && 'on')} onClick={() => setNotify(!notifyEnabled.value)} title={t('Notifications')}>
          <IBell size={14} /> {notifyEnabled.value ? t('Notifications on') : t('Notifications off')}
        </button>
        <ImageIndicator />
        <span class="grow" />
        <a href="#/help" class={cls('foot-btn help-btn', route.value.name === 'help' && 'on')} title={t('Help')} aria-label={t('Help')}>
          <IHelp size={14} />
        </a>
        <VersionBadge version={version.value} />
      </footer>
    </aside>
  )
}
