// Issues: the work of each project on a board, across projects in epics
// (Epics.tsx), one issue on its page (IssueView.tsx). Who may do what is
// the server's (session/issues.go): people move issues anywhere, agents
// up to In Review, Home there or to Canceled, and Collie to Done once
// their branches are merged.
import { computed, signal } from '@preact/signals'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import type { Epic, Issue, IssueStatus, Project, Session } from '../types'
import { api } from '../api'
import { t, ts } from '../i18n'
import { back, epicById, epics, go, groupById, issueById, issues, me, projectById, projects, putIssue, route, sessionById, toast, toastError, userById, userName } from '../store'
import { cls, isTouch } from '../util'
import { Ago } from './Ago'
import { IBack, IBranch, ICheck, IIssues, IList, IPlus, ISearch, IX } from './icons'
import { AgentBadge, Modal, StatusDot, TabLink } from './ui'
import { EpicList, NewEpicModal } from './Epics'
import { AttachTextarea, uploadingIn } from './AttachText'

/** The projects that can have issues: those on this server, and those on
 *  another server whose issues this one keeps. */
export const issueProjects = computed(() => projects.value.filter(hasIssues))

/** Whether a project's issues are this server's to show. */
export function hasIssues(p: Project): boolean {
  return !p.home && (!p.elsewhere || !!p.elsewhere.issues)
}

export const STATUSES: IssueStatus[] = ['triage', 'backlog', 'todo', 'in_progress', 'in_review', 'done', 'canceled']
const STATUS_LABEL: Record<IssueStatus, string> = {
  triage: 'Triage',
  backlog: 'Backlog',
  todo: 'Todo',
  in_progress: 'In Progress',
  in_review: 'In Review',
  done: 'Done',
  canceled: 'Canceled',
}
/** Status names are Linear's, untranslated (standard terms). */
export const statusLabel = (s: IssueStatus) => STATUS_LABEL[s] || s
const PRIORITY_LABEL = ['No priority', 'Urgent', 'High', 'Medium', 'Low']
export const priorityLabel = (p = 0) => t(PRIORITY_LABEL[p] || PRIORITY_LABEL[0])
/** Urgent first, then high … low, then none. */
export const priorityRank = (p = 0) => (p === 0 ? 5 : p)
export const isOpen = (x: Issue) => x.status !== 'done' && x.status !== 'canceled'

/** The issues x waits for that aren't done yet. */
export function waitingFor(x: Issue): Issue[] {
  const out: Issue[] = []
  for (const id of x.blockedBy || []) {
    const b = issueById.value.get(id)
    if (b && isOpen(b)) out.push(b)
  }
  return out
}

/** The people who see a project: who an issue of it can be assigned to. */
export function projectPeople(p: Project | undefined): string[] {
  if (!p) return []
  if (p.ownerGroup) return Object.keys(groupById.value.get(p.ownerGroup)?.members || {})
  return [p.ownerUser || me.value?.id || ''].filter(Boolean)
}

/** Whether the project has the epic's owner: then its issues can be in
 *  the epic, and it can be linked to the epic. */
export function sameOwner(e: Pick<Epic, 'ownerUser' | 'ownerGroup'>, p: Project): boolean {
  return (e.ownerGroup || '') === (p.ownerGroup || '') && (!!e.ownerGroup || e.ownerUser === (p.ownerUser || me.value?.id))
}

/** The epic's projects: those linked to it by hand, then those of its
 *  issues (which count without being linked). */
export function epicProjects(e: Epic): { linked: string[]; through: string[] } {
  const linked = (e.projects || []).filter((id) => projectById.value.has(id))
  const through: string[] = []
  for (const x of issues.value) if (x.epic === e.id && !linked.includes(x.projectId) && !through.includes(x.projectId)) through.push(x.projectId)
  return { linked, through }
}

/** Whether the project is one of the epic's: linked to it, or through an issue. */
export const epicHasProject = (e: Epic, pid: string) => !!e.projects?.includes(pid) || issues.value.some((x) => x.epic === e.id && x.projectId === pid)

/** The epics an issue of the project can be in: those of the project's
 *  owner, the project's own first (linked to it, then through its issues). */
export function epicsFor(p: Project | undefined): Epic[] {
  if (!p) return []
  const rank = (e: Epic) => (e.projects?.includes(p.id) ? 0 : epicHasProject(e, p.id) ? 1 : 2)
  return epics.value.filter((e) => !e.closed && sameOwner(e, p)).sort((a, b) => rank(a) - rank(b))
}

/** The project chosen above All issues and Epics: one choice for both,
 *  remembered. '' for all projects. */
export const issuesProject = signal(localStorage.getItem('collie.issues.project') || '')

/** The chosen project, if it is still there. */
export const chosenProject = () => (projectById.value.has(issuesProject.value) ? issuesProject.value : '')

/** The project filter of All issues and Epics. */
export function ProjectFilter() {
  return (
    <select
      class="select tiny"
      aria-label={t('Project')}
      value={chosenProject()}
      onChange={(e) => {
        const v = (e.target as HTMLSelectElement).value
        issuesProject.value = v
        localStorage.setItem('collie.issues.project', v)
      }}
    >
      <option value="">{t('All projects')}</option>
      {issueProjects.value.map((p) => (
        <option key={p.id} value={p.id}>
          {p.name}
        </option>
      ))}
    </select>
  )
}

/** The project's short name for keys (API), from any of its issues. */
export const projectName = (pid: string) => projectById.value.get(pid)?.name || t('(project not available)')

/** Changes an issue (the board shows the change at once). */
export async function patchIssue(x: Issue, body: Record<string, unknown>) {
  try {
    putIssue(await api<Issue>('PATCH', `/api/issues/${x.id}`, body))
    return true
  } catch (e) {
    toastError(e)
    return false
  }
}

// ---------------------------------------------------------------- small parts

/** The status's icon, drawn as Linear-like circles. */
export function StatusIcon({ status, size = 14 }: { status: IssueStatus; size?: number }) {
  const c = 'st-ic st-' + status
  const r = 6
  switch (status) {
    case 'triage':
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2 2" />
          <path d="M6 8h4M8.5 6.5L10 8 8.5 9.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
        </svg>
      )
    case 'backlog':
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.2 2.2" />
        </svg>
      )
    case 'todo':
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" stroke-width="1.6" />
        </svg>
      )
    case 'in_progress':
    case 'in_review': {
      // A pie: half for in progress, three quarters in review.
      const d = status === 'in_progress' ? `M8 4 A4 4 0 0 1 8 12 Z` : `M8 4 A4 4 0 1 1 4 8 L8 8 Z`
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r={r} fill="none" stroke="currentColor" stroke-width="1.6" />
          <path d={d} fill="currentColor" />
        </svg>
      )
    }
    case 'done':
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="7" fill="currentColor" />
          <path d="M5 8.2l2 2 4-4.2" fill="none" stroke="var(--bg)" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      )
    default:
      return (
        <svg class={c} width={size} height={size} viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="8" cy="8" r="7" fill="currentColor" />
          <path d="M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4" fill="none" stroke="var(--bg)" stroke-width="1.6" stroke-linecap="round" />
        </svg>
      )
  }
}

export function PriorityIcon({ p = 0 }: { p?: number }) {
  if (p === 1)
    return (
      <span class="prio urgent" title={priorityLabel(1)}>
        !
      </span>
    )
  // Bars: high 3, medium 2, low 1; none: three faint dots.
  const n = p === 2 ? 3 : p === 3 ? 2 : p === 4 ? 1 : 0
  return (
    <svg class={cls('prio', !p && 'none')} width="14" height="14" viewBox="0 0 14 14" aria-label={priorityLabel(p)} role="img">
      {p === 0 ? (
        [3, 7, 11].map((x) => <rect key={x} x={x - 1} y="6.2" width="2" height="1.6" rx=".5" fill="currentColor" />)
      ) : (
        [0, 1, 2].map((i) => <rect key={i} x={2 + i * 4} y={9 - i * 3} width="2.4" height={3 + i * 3} rx=".6" fill="currentColor" opacity={i < n ? 1 : 0.25} />)
      )}
    </svg>
  )
}

export function Avatar({ uid, size = 20 }: { uid?: string; size?: number }) {
  if (!uid) return <span class="iavatar none" style={{ width: size, height: size }} title={t('Unassigned')} />
  const name = userName(uid)
  return (
    <span class={cls('iavatar', uid === me.value?.id && 'me')} style={{ width: size, height: size, fontSize: Math.round(size * 0.5) }} title={name}>
      {(name || '?').slice(0, 1).toUpperCase()}
    </span>
  )
}

export function EpicChip({ id, link }: { id?: string; link?: boolean }) {
  const e = id ? epicById.value.get(id) : undefined
  if (!e) return null
  const body = (
    <>
      <span class="epic-dot" />
      {e.name}
    </>
  )
  return link ? (
    <a class="ichip epic" href={`#/epic/${e.id}`} onClick={(ev) => ev.stopPropagation()}>
      {body}
    </a>
  ) : (
    <span class="ichip epic">{body}</span>
  )
}

/** The issue's latest session, if one is at work or waits for someone. */
function liveSession(x: Issue): Session | undefined {
  for (const id of [...(x.sessions || [])].reverse()) {
    const s = sessionById.value.get(id)
    if (s && !s.archived) return s
  }
  return undefined
}

export function SessionLine({ s }: { s: Session }) {
  const label =
    s.status === 'waiting'
      ? t('Needs {name}', { name: s.owner === me.value?.id ? t('you') : userName(s.owner) })
      : s.status === 'running' || s.status === 'starting'
        ? s.activityLabel || t('Working')
        : t('Turn finished')
  return (
    <span class={cls('isess', s.status)}>
      <StatusDot status={s.status} bg={!!s.tasks?.length} />
      <AgentBadge agent={s.agent} small />
      <span class="ellipsis">{label}</span>
    </span>
  )
}

function checkCount(x: Issue) {
  const all = x.checklist?.length || 0
  if (!all) return null
  const done = x.checklist!.filter((c) => c.done).length
  return (
    <span class={cls('icheck', done === all && 'all')}>
      <ICheck size={11} /> {done}/{all}
    </span>
  )
}

/** One issue on the board. */
function IssueCard({ x, withProject, onPointerDown, sel }: { x: Issue; withProject?: boolean; onPointerDown?: (e: PointerEvent) => void; sel?: Selection }) {
  const waits = waitingFor(x)
  const s = liveSession(x)
  const picking = !!sel?.on
  return (
    <a
      href={`#/i/${x.id}`}
      class={cls('icard', x.status === 'canceled' && 'canceled', picking && 'picking', picking && sel!.ids.has(x.id) && 'picked')}
      data-issue={x.id}
      onPointerDown={picking ? undefined : onPointerDown}
      onClick={picking ? pick(sel!, x.id) : undefined}
      draggable={false}
    >
      <div class="icard-top">
        {picking && <PickBox on={sel!.ids.has(x.id)} />}
        <span class="ikey">{x.key}</span>
        <PriorityIcon p={x.priority} />
        {withProject && <span class="iproj ellipsis">{projectName(x.projectId)}</span>}
        <span class="grow" />
        <Avatar uid={x.assignee} size={18} />
      </div>
      <div class="icard-title">{x.title}</div>
      {(x.epic || waits.length > 0 || !!x.labels?.length) && (
        <div class="ichips">
          <EpicChip id={x.epic} />
          {waits.length > 0 && <span class="ichip wait">{t('Waits for {keys}', { keys: waits.map((w) => w.key).join(', ') })}</span>}
          {x.labels?.map((l) => (
            <span key={l} class="ichip label">
              {l}
            </span>
          ))}
        </div>
      )}
      {s && (s.status === 'running' || s.status === 'starting' || s.status === 'waiting') && <SessionLine s={s} />}
      <div class="icard-foot">
        {checkCount(x)}
        {x.proposedBy && x.status === 'triage' && <span class="dim">{t('Proposed by an agent')}</span>}
        <span class="grow" />
        <span class="dim">
          <Ago at={x.updatedAt} />
        </span>
      </div>
    </a>
  )
}

/** One issue in a list. */
export function IssueRow({ x, withProject, noEpic, sel }: { x: Issue; withProject?: boolean; noEpic?: boolean; sel?: Selection }) {
  const waits = waitingFor(x)
  const s = liveSession(x)
  const picking = !!sel?.on
  return (
    <a href={`#/i/${x.id}`} class={cls('irow', !isOpen(x) && 'closed', picking && 'picking', picking && sel!.ids.has(x.id) && 'picked')} onClick={picking ? pick(sel!, x.id) : undefined}>
      {picking && <PickBox on={sel!.ids.has(x.id)} />}
      <span class="irow-prio">
        <PriorityIcon p={x.priority} />
      </span>
      <span class="ikey">{x.key}</span>
      <span class="irow-status">
        <StatusIcon status={x.status} />
      </span>
      <span class="irow-title ellipsis">{x.title}</span>
      <span class="irow-meta">
        {s && (s.status === 'running' || s.status === 'starting' || s.status === 'waiting') && <SessionLine s={s} />}
        {waits.length > 0 && <span class="ichip wait">{t('Waits for {keys}', { keys: waits.map((w) => w.key).join(', ') })}</span>}
        {!noEpic && <EpicChip id={x.epic} />}
        {x.labels?.slice(0, 2).map((l) => (
          <span key={l} class="ichip label sw-hide">
            {l}
          </span>
        ))}
        {withProject && <span class="iproj sw-hide">{projectName(x.projectId)}</span>}
      </span>
      <span class="irow-who">
        <Avatar uid={x.assignee} size={20} />
      </span>
    </a>
  )
}

// ---------------------------------------------------------------- choosing several

/** Issues chosen to change at once (the board's and list's Select). */
export type Selection = { on: boolean; ids: Set<string>; start: () => void; stop: () => void; toggle: (id: string) => void; setIds: (ids: string[]) => void }

function useSelection(): Selection {
  const [on, setOn] = useState(false)
  const [ids, setSet] = useState<Set<string>>(() => new Set())
  return {
    on,
    ids,
    start: () => setOn(true),
    stop: () => {
      setOn(false)
      setSet(new Set())
    },
    toggle: (id) =>
      setSet((cur) => {
        const n = new Set(cur)
        if (n.has(id)) n.delete(id)
        else n.add(id)
        return n
      }),
    setIds: (list) => setSet(new Set(list)),
  }
}

/** While choosing, a tap on a card or row picks it instead of opening it. */
const pick = (sel: Selection, id: string) => (e: MouseEvent) => {
  e.preventDefault()
  sel.toggle(id)
}

function PickBox({ on }: { on: boolean }) {
  return (
    <span class={cls('ipick', on && 'on')} role="checkbox" aria-checked={on}>
      {on && <ICheck size={11} />}
    </span>
  )
}

/** Changes the issues, a few at a time; says in one toast how it went.
 *  body gives each issue's change (null: none for it). Returns the ids of
 *  those that failed. */
async function changeIssues(xs: Issue[], body: (x: Issue) => Record<string, unknown> | null): Promise<string[]> {
  const jobs = xs.flatMap((x) => {
    const b = body(x)
    return b ? [{ x, b }] : []
  })
  let next = 0
  let done = 0
  const failed: string[] = []
  let first = ''
  const worker = async () => {
    while (next < jobs.length) {
      const { x, b } = jobs[next++]
      try {
        putIssue(await api<Issue>('PATCH', `/api/issues/${x.id}`, b))
        done++
      } catch (e) {
        failed.push(x.id)
        if (!first) first = ts(e instanceof Error ? e.message : String(e))
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, jobs.length) }, worker))
  if (failed.length) toast(t('Changed {n}; {m} failed: {error}', { n: done, m: failed.length, error: first }), 'error')
  else toast(t('Changed {n} issues', { n: done }))
  return failed
}

/** What to do with the chosen issues. shown are the issues on screen:
 *  only those chosen among them are changed, and Select all picks their
 *  open ones. */
function SelectBar({ sel, shown, triage }: { sel: Selection; shown: Issue[]; triage?: boolean }) {
  const [busy, setBusy] = useState(false)
  const chosen = shown.filter((x) => sel.ids.has(x.id))
  const proposals = chosen.filter((x) => x.status === 'triage')
  const run = async (body: (x: Issue) => Record<string, unknown> | null) => {
    setBusy(true)
    try {
      const failed = await changeIssues(chosen, body)
      if (failed.length) sel.setIds(failed)
      else sel.stop()
    } finally {
      setBusy(false)
    }
  }
  const open = shown.filter(isOpen).map((x) => x.id)
  const all = open.length > 0 && open.every((id) => sel.ids.has(id))
  return (
    <div class="iselbar">
      <span class="iselbar-n">{t('{n} selected', { n: chosen.length })}</span>
      <button type="button" class="btn ghost small" onClick={() => sel.setIds(all ? [] : open)} disabled={!open.length}>
        {all ? t('Select none') : t('Select all')}
      </button>
      {proposals.length > 0 && (
        <button type="button" class="btn primary small" disabled={busy} onClick={() => run((x) => (x.status === 'triage' ? { status: x.suggested && x.suggested !== 'triage' ? x.suggested : 'todo' } : null))}>
          {t('Accept as suggested')}
        </button>
      )}
      {triage && proposals.length > 0 && (
        <button type="button" class="btn small" disabled={busy} onClick={() => run((x) => (x.status === 'triage' ? { status: 'canceled' } : null))}>
          {t('Decline')}
        </button>
      )}
      <select
        class="select tiny"
        value=""
        aria-label={t('Move to…')}
        disabled={busy || !chosen.length}
        onChange={(e) => {
          const st = (e.target as HTMLSelectElement).value as IssueStatus
          ;(e.target as HTMLSelectElement).value = ''
          if (st) run((x) => (x.status === st ? null : { status: st }))
        }}
      >
        <option value="">{t('Move to…')}</option>
        {STATUSES.filter((s) => s !== 'triage').map((s) => (
          <option key={s} value={s}>
            {statusLabel(s)}
          </option>
        ))}
      </select>
      <select
        class="select tiny"
        value=""
        aria-label={t('Priority…')}
        disabled={busy || !chosen.length}
        onChange={(e) => {
          const v = (e.target as HTMLSelectElement).value
          ;(e.target as HTMLSelectElement).value = ''
          if (v !== '') run((x) => ((x.priority || 0) === Number(v) ? null : { priority: Number(v) }))
        }}
      >
        <option value="">{t('Priority…')}</option>
        {[1, 2, 3, 4, 0].map((p) => (
          <option key={p} value={p}>
            {priorityLabel(p)}
          </option>
        ))}
      </select>
      <span class="grow" />
      <button type="button" class="icon-btn tiny" onClick={sel.stop} aria-label={t('Stop selecting')} title={t('Stop selecting')}>
        <IX size={15} />
      </button>
    </div>
  )
}

// ---------------------------------------------------------------- board

type Filter = { who: string; epic: string; q: string }
const loadFilter = (): Filter => {
  try {
    return { who: '', epic: '', q: '', ...JSON.parse(localStorage.getItem('collie.issues.filter') || '{}') }
  } catch {
    return { who: '', epic: '', q: '' }
  }
}

function matches(x: Issue, f: Filter): boolean {
  if (f.who === 'me' && x.assignee !== me.value?.id) return false
  if (f.who === 'none' && x.assignee) return false
  if (f.who && f.who !== 'me' && f.who !== 'none' && x.assignee !== f.who) return false
  if (f.epic === 'none' && x.epic) return false
  if (f.epic && f.epic !== 'none' && x.epic !== f.epic) return false
  if (f.q) {
    const q = f.q.toLowerCase()
    if (!x.title.toLowerCase().includes(q) && !x.key.toLowerCase().includes(q) && !(x.externalKey || '').toLowerCase().includes(q) && !(x.labels || []).some((l) => l.toLowerCase().includes(q))) return false
  }
  return true
}

const byPriority = (a: Issue, b: Issue) => priorityRank(a.priority) - priorityRank(b.priority) || b.updatedAt - a.updatedAt

/** The issues of one project (or all I see) as a board or a list. */
export function IssueBoard({ projectId }: { projectId?: string }) {
  const [view, setView] = useState<'board' | 'list'>(() => (localStorage.getItem('collie.issues.view') as 'board' | 'list') || (isTouch ? 'list' : 'board'))
  const [f, setF] = useState<Filter>(loadFilter)
  const [showClosed, setShowClosed] = useState(false)
  const [creating, setCreating] = useState<IssueStatus | null>(null)
  const sel = useSelection()
  const setFilter = (nf: Filter) => {
    setF(nf)
    localStorage.setItem('collie.issues.filter', JSON.stringify({ who: nf.who, epic: nf.epic }))
  }
  const pid = projectId || chosenProject()
  const project = pid ? projectById.value.get(pid) : undefined
  const inProject = useMemo(() => issues.value.filter((x) => !pid || x.projectId === pid), [issues.value, pid])
  const list = useMemo(() => inProject.filter((x) => matches(x, f)), [inProject, f])
  const people = useMemo(() => {
    const ids = new Set<string>()
    for (const p of pid ? [project!] : issueProjects.value) for (const u of projectPeople(p)) ids.add(u)
    return [...ids].filter((u) => u !== me.value?.id && userById.value.has(u))
  }, [pid, issueProjects.value, groupById.value])
  // The epics of the project's issues, and those linked to the project
  // (first), whatever the other filters choose.
  const epicOpts = useMemo(() => {
    const linked = pid ? epics.value.filter((e) => !e.closed && e.projects?.includes(pid)) : []
    return [...linked, ...epics.value.filter((e) => !linked.includes(e) && ((!e.closed && inProject.some((x) => x.epic === e.id)) || e.id === f.epic))]
  }, [epics.value, inProject, pid, f.epic])
  const cols = STATUSES.filter((s) => (s === 'triage' ? list.some((x) => x.status === 'triage') : s === 'canceled' ? showClosed : true))
  const setV = (v: 'board' | 'list') => {
    setView(v)
    localStorage.setItem('collie.issues.view', v)
  }
  return (
    <div class="iboard-wrap">
      <div class="ibar">
        <div class="seg iview-seg">
          <button type="button" class={cls('seg-btn', view === 'board' && 'on')} onClick={() => setV('board')}>
            <IIssues size={13} /> {t('Board')}
          </button>
          <button type="button" class={cls('seg-btn', view === 'list' && 'on')} onClick={() => setV('list')}>
            <IList size={13} /> {t('List')}
          </button>
        </div>
        {!projectId && <ProjectFilter />}
        <select class="select tiny" aria-label={t('Assignee')} value={f.who} onChange={(e) => setFilter({ ...f, who: (e.target as HTMLSelectElement).value })}>
          <option value="">{t('Everyone')}</option>
          <option value="me">{t('Assigned to me')}</option>
          <option value="none">{t('Unassigned')}</option>
          {people.map((u) => (
            <option key={u} value={u}>
              {userName(u)}
            </option>
          ))}
        </select>
        {(epicOpts.length > 0 || f.epic) && (
          <select class="select tiny" aria-label={t('Epic')} value={f.epic} onChange={(e) => setFilter({ ...f, epic: (e.target as HTMLSelectElement).value })}>
            <option value="">{t('Any epic')}</option>
            <option value="none">{t('No epic')}</option>
            {epicOpts.map((e) => (
              <option key={e.id} value={e.id}>
                {e.name}
              </option>
            ))}
          </select>
        )}
        <label class="isearch">
          <ISearch size={13} />
          <input type="search" placeholder={t('Search')} value={f.q} onInput={(e) => setF({ ...f, q: (e.target as HTMLInputElement).value })} />
        </label>
        <label class="ishow-closed small">
          <input type="checkbox" checked={showClosed} onChange={(e) => setShowClosed((e.target as HTMLInputElement).checked)} /> {t('Show canceled')}
        </label>
        {list.length > 0 && (
          <button type="button" class={cls('btn small iselect-btn', sel.on ? 'primary' : 'ghost')} onClick={sel.on ? sel.stop : sel.start} aria-pressed={sel.on}>
            <ICheck size={13} /> {t('Select')}
          </button>
        )}
      </div>
      {sel.on && <SelectBar sel={sel} shown={list.filter((x) => x.status !== 'canceled' || showClosed)} />}
      {view === 'board' ? (
        <Board cols={cols} list={list} withProject={!pid} onNew={(s) => setCreating(s)} sel={sel} />
      ) : (
        <ListView list={list} withProject={!pid} showClosed={showClosed} sel={sel} />
      )}
      {list.length === 0 && inProject.length === 0 && (
        <div class="iempty">
          <p>{t('No issues yet. An issue is a piece of work in one project; start sessions from it and follow it to Done here.')}</p>
          <button type="button" class="btn primary small" onClick={() => setCreating('todo')} disabled={!issueProjects.value.length}>
            <IPlus size={14} /> {t('New issue')}
          </button>
        </div>
      )}
      {creating && <NewIssueModal projectId={pid || undefined} status={creating} onClose={() => setCreating(null)} />}
    </div>
  )
}

// Done issues shown before Show all: the latest, as most are old news.
const DONE_SHOWN = 30

function ListView({ list, withProject, showClosed, sel }: { list: Issue[]; withProject: boolean; showClosed: boolean; sel: Selection }) {
  const [allDone, setAllDone] = useState(false)
  const groups = STATUSES.filter((s) => s !== 'canceled' || showClosed)
    .map((s) => [s, list.filter((x) => x.status === s).sort(s === 'done' ? (a, b) => (b.doneAt || 0) - (a.doneAt || 0) : byPriority)] as const)
    .filter(([, xs]) => xs.length > 0)
  return (
    <div class="ilist">
      {groups.map(([s, xs]) => {
        const cut = s === 'done' && !allDone && xs.length > DONE_SHOWN
        return (
          <section key={s} class="ilist-group">
            <h3 class="ilist-h">
              <StatusIcon status={s} /> {statusLabel(s)} <span class="dim">{xs.length}</span>
            </h3>
            {(cut ? xs.slice(0, DONE_SHOWN) : xs).map((x) => (
              <IssueRow key={x.id} x={x} withProject={withProject} sel={sel} />
            ))}
            {cut && (
              <button type="button" class="btn ghost small ilist-more" onClick={() => setAllDone(true)}>
                {t('Show all {n}', { n: xs.length })}
              </button>
            )}
          </section>
        )
      })}
    </div>
  )
}

// Dragging a card to another column. With a mouse it starts once the
// pointer moves; on a touch screen after a long press (a plain swipe
// scrolls the board).
type Drag = { id: string; x0: number; y0: number; active: boolean; touch: boolean; timer?: number; ghost?: HTMLElement; dx: number; dy: number; over?: IssueStatus }

function Board({ cols, list, withProject, onNew, sel }: { cols: IssueStatus[]; list: Issue[]; withProject: boolean; onNew: (s: IssueStatus) => void; sel: Selection }) {
  const [over, setOver] = useState<IssueStatus | null>(null)
  const [dragId, setDragId] = useState<string | null>(null)
  const boardRef = useRef<HTMLDivElement>(null)
  const drag = useRef<Drag | null>(null)
  const swallowClick = useRef(false)

  useEffect(() => () => cleanup(), [])

  const colAt = (x: number, y: number): IssueStatus | undefined => {
    const el = document.elementFromPoint(x, y)?.closest('[data-col]') as HTMLElement | null
    return (el?.dataset.col as IssueStatus) || undefined
  }
  const noScroll = (e: TouchEvent) => drag.current?.active && e.preventDefault()
  function cleanup() {
    const d = drag.current
    if (d?.timer) clearTimeout(d.timer)
    d?.ghost?.remove()
    drag.current = null
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    window.removeEventListener('pointercancel', cancel)
    document.removeEventListener('touchmove', noScroll)
    setOver(null)
    setDragId(null)
  }
  function activate(d: Drag, src: HTMLElement) {
    d.active = true
    const r = src.getBoundingClientRect()
    d.dx = d.x0 - r.left
    d.dy = d.y0 - r.top
    const g = src.cloneNode(true) as HTMLElement
    g.classList.add('icard-ghost')
    g.style.width = r.width + 'px'
    g.style.left = r.left + 'px'
    g.style.top = r.top + 'px'
    document.body.appendChild(g)
    d.ghost = g
    setDragId(d.id)
    if (d.touch) navigator.vibrate?.(10)
  }
  function move(e: PointerEvent) {
    const d = drag.current
    if (!d) return
    if (!d.active) {
      const far = Math.hypot(e.clientX - d.x0, e.clientY - d.y0)
      if (d.touch) {
        if (far > 8) cleanup() // a swipe: the board scrolls
        return
      }
      if (far < 5) return
      const src = boardRef.current?.querySelector(`[data-issue="${d.id}"]`) as HTMLElement | null
      if (!src) return cleanup()
      activate(d, src)
    }
    e.preventDefault()
    if (d.ghost) {
      d.ghost.style.left = e.clientX - d.dx + 'px'
      d.ghost.style.top = e.clientY - d.dy + 'px'
    }
    d.over = colAt(e.clientX, e.clientY)
    setOver(d.over || null)
    // Near an edge of the board: scroll it.
    const b = boardRef.current
    if (b) {
      const r = b.getBoundingClientRect()
      if (e.clientX < r.left + 40) b.scrollLeft -= 12
      else if (e.clientX > r.right - 40) b.scrollLeft += 12
    }
  }
  function up() {
    const d = drag.current
    if (d?.active) {
      swallowClick.current = true
      setTimeout(() => (swallowClick.current = false), 50)
      const x = issueById.value.get(d.id)
      if (x && d.over && d.over !== x.status) moveTo(x, d.over)
    }
    cleanup()
  }
  function cancel() {
    cleanup()
  }
  const down = (id: string) => (e: PointerEvent) => {
    if (e.button !== 0 || drag.current) return
    const touch = e.pointerType === 'touch'
    const d: Drag = { id, x0: e.clientX, y0: e.clientY, active: false, touch, dx: 0, dy: 0 }
    drag.current = d
    const src = e.currentTarget as HTMLElement
    if (touch) {
      document.addEventListener('touchmove', noScroll, { passive: false })
      d.timer = window.setTimeout(() => drag.current === d && activate(d, src), 380)
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', cancel)
  }
  const moveTo = (x: Issue, status: IssueStatus) => {
    // Shown in its new column at once; the server's answer follows.
    issues.value = issues.value.map((o) => (o.id === x.id ? { ...o, status } : o))
    patchIssue(x, { status }).then((ok) => {
      if (!ok) issues.value = issues.value.map((o) => (o.id === x.id ? x : o))
    })
  }
  return (
    <div
      class={cls('iboard', dragId && 'dragging')}
      ref={boardRef}
      onClickCapture={(e) => {
        if (swallowClick.current) {
          e.preventDefault()
          e.stopPropagation()
        }
      }}
      onContextMenu={(e) => drag.current?.touch && e.preventDefault()}
    >
      {cols.map((s) => {
        const xs = list.filter((x) => x.status === s).sort(s === 'done' ? (a, b) => (b.doneAt || 0) - (a.doneAt || 0) : byPriority)
        const shown = s === 'done' ? xs.slice(0, 20) : xs
        return (
          <section key={s} class={cls('icol', over === s && 'over')} data-col={s}>
            <header class="icol-h">
              <StatusIcon status={s} />
              <span class="icol-name">{statusLabel(s)}</span>
              <span class="dim">{xs.length}</span>
              <span class="grow" />
              {s !== 'triage' && s !== 'done' && s !== 'canceled' && (
                <button type="button" class="icon-btn tiny" onClick={() => onNew(s)} aria-label={t('New issue in {status}', { status: statusLabel(s) })} title={t('New issue')}>
                  <IPlus size={14} />
                </button>
              )}
            </header>
            <div class="icol-body">
              {shown.map((x) => (
                <div key={x.id} class={cls('icard-slot', dragId === x.id && 'lifted')}>
                  <IssueCard x={x} withProject={withProject} onPointerDown={down(x.id)} sel={sel} />
                </div>
              ))}
              {xs.length > shown.length && <div class="dim small icol-more">{t('{n} more in the list', { n: xs.length - shown.length })}</div>}
            </div>
          </section>
        )
      })}
    </div>
  )
}

// ---------------------------------------------------------------- pages

/** #/issues: mine, every project's board, epics. */
export function IssuesPage({ tab }: { tab: string }) {
  const [creating, setCreating] = useState<'issue' | 'epic' | null>(null)
  return (
    <div class="session issues-page">
      <header class="sess-head">
        <button type="button" class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <div class="sess-title-wrap">
          <div class="sess-title static">{t('Issues')}</div>
        </div>
        {tab === 'epics' ? (
          <button type="button" class="btn primary small" onClick={() => setCreating('epic')} disabled={!issueProjects.value.length}>
            <IPlus size={15} /> {t('Epic')}
          </button>
        ) : (
          <button type="button" class="btn primary small" onClick={() => setCreating('issue')} disabled={!issueProjects.value.length}>
            <IPlus size={15} /> {t('Issue')}
          </button>
        )}
      </header>
      <nav class="tabs">
        <TabLink href="#/issues" on={tab === 'mine'}>
          {t('My issues')}
        </TabLink>
        <TabLink href="#/issues/board" on={tab === 'board'}>
          {t('All issues')}
        </TabLink>
        <TabLink href="#/issues/epics" on={tab === 'epics'}>
          {t('Epics')}
        </TabLink>
      </nav>
      <div class="tab-body">
        {tab === 'board' ? <IssueBoard /> : tab === 'epics' ? <EpicList /> : <MyIssues />}
      </div>
      {creating === 'issue' && <NewIssueModal onClose={() => setCreating(null)} />}
      {creating === 'epic' && <NewEpicModal onClose={() => setCreating(null)} />}
    </div>
  )
}

function MyIssues() {
  const uid = me.value?.id
  const { triage, mineOpen, done } = useMemo(() => {
    const triage = issues.value.filter((x) => x.status === 'triage').sort((a, b) => b.createdAt - a.createdAt)
    const mineOpen = issues.value.filter((x) => x.assignee === uid && isOpen(x) && x.status !== 'triage')
    const weekAgo = Date.now() - 7 * 86400e3
    const done = issues.value.filter((x) => x.assignee === uid && x.status === 'done' && (x.doneAt || 0) > weekAgo).sort((a, b) => (b.doneAt || 0) - (a.doneAt || 0))
    return { triage, mineOpen, done }
  }, [issues.value, uid])
  const order: IssueStatus[] = ['in_review', 'in_progress', 'todo', 'backlog']
  const sel = useSelection()
  return (
    <div class="ilist page-pad">
      {triage.length > 0 && (
        <section class="ilist-group">
          <h3 class="ilist-h">
            <StatusIcon status="triage" /> {statusLabel('triage')} <span class="dim">{triage.length}</span>
            <span class="grow" />
            <button type="button" class={cls('btn small iselect-btn', sel.on ? 'primary' : 'ghost')} onClick={sel.on ? sel.stop : sel.start} aria-pressed={sel.on}>
              <ICheck size={13} /> {t('Select')}
            </button>
          </h3>
          <p class="dim small ilist-note">{t('Proposed by agents while they worked. Accept one to put it on the board, or cancel it.')}</p>
          {sel.on && <SelectBar sel={sel} shown={triage} triage />}
          {triage.map((x) => (
            <IssueRow key={x.id} x={x} withProject sel={sel} />
          ))}
        </section>
      )}
      {order.map((s) => {
        const xs = mineOpen.filter((x) => x.status === s).sort(byPriority)
        if (!xs.length) return null
        return (
          <section key={s} class="ilist-group">
            <h3 class="ilist-h">
              <StatusIcon status={s} /> {statusLabel(s)} <span class="dim">{xs.length}</span>
            </h3>
            {xs.map((x) => (
              <IssueRow key={x.id} x={x} withProject />
            ))}
          </section>
        )
      })}
      {done.length > 0 && (
        <section class="ilist-group">
          <h3 class="ilist-h">
            <StatusIcon status="done" /> {t('Done this week')} <span class="dim">{done.length}</span>
          </h3>
          {done.map((x) => (
            <IssueRow key={x.id} x={x} withProject />
          ))}
        </section>
      )}
      {!triage.length && !mineOpen.length && !done.length && (
        <div class="iempty">
          <p>{t('Nothing is assigned to you. Issues are on each project’s Issues tab, and all of them under All issues.')}</p>
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------- creating

export function NewIssueModal({ projectId, status = 'todo', epic, onClose }: { projectId?: string; status?: IssueStatus; epic?: string; onClose: () => void }) {
  const r = route.value
  const fromEpic = epic ? epicById.value.get(epic) : undefined
  // Projects an issue can be made in: any I see, or the epic's owner's.
  const choices = issueProjects.value.filter((p) => !p.status && (!fromEpic || ((p.ownerGroup || '') === (fromEpic.ownerGroup || '') && (fromEpic.ownerGroup || !p.ownerGroup))))
  const [pid, setPid] = useState(() => projectId || (r.name === 'project' ? r.id : '') || localStorage.getItem('collie.issues.newproject') || choices[0]?.id || '')
  const project = choices.find((p) => p.id === pid) || choices[0]
  const [title, setTitle] = useState('')
  const [desc, setDesc] = useState('')
  const [st, setSt] = useState<IssueStatus>(status)
  const [prio, setPrio] = useState(0)
  const [who, setWho] = useState(me.value?.id || '')
  const [ep, setEp] = useState(epic || '')
  const [checklist, setChecklist] = useState('')
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const people = projectPeople(project)
  const epicOpts = epicsFor(project)
  const create = async (e: Event) => {
    e.preventDefault()
    if (!project || !title.trim()) return
    setBusy(true)
    try {
      const x = await api<Issue>('POST', '/api/issues', {
        projectId: project.id,
        title,
        description: desc,
        status: st,
        priority: prio,
        assignee: people.includes(who) ? who : '',
        epic: epicOpts.some((x) => x.id === ep) ? ep : '',
        checklist: checklist
          .split('\n')
          .map((l) => l.replace(/^\s*[-*]\s*(\[[ x]\]\s*)?/, '').trim())
          .filter(Boolean)
          .map((text) => ({ text })),
      })
      putIssue(x)
      localStorage.setItem('collie.issues.newproject', project.id)
      onClose()
      if (!epic) go(`#/i/${x.id}`)
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={fromEpic ? t('New issue in {epic}', { epic: fromEpic.name }) : t('New issue')} onClose={onClose} wide>
      <form class="col gap inew" onSubmit={create}>
        <label class="field">
          <span class="field-l">{t('Project')}</span>
          <select class="select" value={project?.id || ''} onChange={(e) => setPid((e.target as HTMLSelectElement).value)}>
            {choices.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
          {!choices.length && <span class="field-h err">{t('No project to put it in.')}</span>}
        </label>
        <label class="field">
          <span class="field-l">{t('Title')}</span>
          <input class="input" value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} autoFocus={!isTouch} maxLength={200} required />
        </label>
        <div class="field">
          <span class="field-l">{t('Description')}</span>
          <AttachTextarea
            class="input"
            rows={5}
            value={desc}
            setValue={setDesc}
            aria-label={t('Description')}
            placeholder={t('What and why. Agents started from the issue read it, images and files too. Markdown works.')}
          />
        </div>
        <div class="irow-fields">
          <label class="field">
            <span class="field-l">{t('Status')}</span>
            <select class="select" value={st} onChange={(e) => setSt((e.target as HTMLSelectElement).value as IssueStatus)}>
              {STATUSES.filter((s) => s !== 'triage' && s !== 'canceled').map((s) => (
                <option key={s} value={s}>
                  {statusLabel(s)}
                </option>
              ))}
            </select>
          </label>
          <label class="field">
            <span class="field-l">{t('Priority')}</span>
            <select class="select" value={prio} onChange={(e) => setPrio(Number((e.target as HTMLSelectElement).value))}>
              {[0, 1, 2, 3, 4].map((p) => (
                <option key={p} value={p}>
                  {priorityLabel(p)}
                </option>
              ))}
            </select>
          </label>
          <label class="field">
            <span class="field-l">{t('Assignee')}</span>
            <select class="select" value={people.includes(who) ? who : ''} onChange={(e) => setWho((e.target as HTMLSelectElement).value)}>
              <option value="">{t('Unassigned')}</option>
              {people.map((u) => (
                <option key={u} value={u}>
                  {userName(u)}
                </option>
              ))}
            </select>
          </label>
        </div>
        {(epicOpts.length > 0 || more) && (
          <label class="field">
            <span class="field-l">{t('Epic')}</span>
            <select class="select" value={ep} onChange={(e) => setEp((e.target as HTMLSelectElement).value)}>
              <option value="">{t('No epic')}</option>
              {epicOpts.map((e) => (
                <option key={e.id} value={e.id}>
                  {e.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {more ? (
          <label class="field">
            <span class="field-l">{t('Checklist')}</span>
            <textarea class="input" rows={3} value={checklist} onInput={(e) => setChecklist((e.target as HTMLTextAreaElement).value)} placeholder={t('One line each: what done means')} />
          </label>
        ) : (
          <button type="button" class="link-btn" onClick={() => setMore(true)}>
            {t('Add a checklist')}
          </button>
        )}
        <div class="row gap inew-actions">
          <button type="button" class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
          <button type="submit" class="btn primary" disabled={busy || !title.trim() || !project || uploadingIn(desc)}>
            {t('Create issue')}
          </button>
        </div>
      </form>
    </Modal>
  )
}

/** A line saying who did something, for activity and notes. */
export function Who({ by, via }: { by?: string; via?: string }): ComponentChildren {
  if (via === 'collie') return <b>Collie</b>
  const name = by ? userName(by) : 'Collie'
  if (via === 'agent') return <b>{t('{name}’s agent', { name })}</b>
  if (via === 'home') return <b>{t('{name}’s Home', { name })}</b>
  return <b>{name}</b>
}

/** The branch chip of a session. */
export function BranchChip({ s }: { s: Session }) {
  if (!s.branch) return null
  return (
    <span class="srow-branch">
      <IBranch size={11} />
      {s.branch.replace(/^collie\//, '')}
    </span>
  )
}

/** How many issues want me: proposals to accept, mine in review. */
export function issuesForMe(): number {
  const uid = me.value?.id
  return issues.value.filter((x) => x.status === 'triage' || (x.assignee === uid && x.status === 'in_review')).length
}
