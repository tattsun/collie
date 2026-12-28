// Archiving many sessions at once: Collie checks which of mine are
// finished (merged into the default branch, nothing uncommitted, agent
// idle or stopped) and ticks them; I can tick others too. And removing
// archived sessions' worktrees to free disk: their branches and
// conversations stay, and a message to the session makes the worktree
// again (see the server's worktrees.go).
import { useEffect, useMemo, useState } from 'preact/hooks'
import type { Session } from '../types'
import { api } from '../api'
import { projectById, sessionById, sessions, toast, toastError } from '../store'
import { t, ts } from '../i18n'
import { cls } from '../util'
import { Modal } from './ui'
import { IBranch, Spinner } from './icons'
import { bytes } from './Ops'

interface SessionState {
  id: string
  state: 'finished' | 'unmerged' | 'uncommitted' | 'empty' | 'folder' | 'working' | 'waiting' | 'failed' | 'unchecked' | 'unknown'
  commits?: number
  ahead?: number
  uncommitted?: number
  error?: string
}

interface ProjectCheck {
  id: string
  default?: string
  fetched?: boolean
  fetchError?: string
  notRunning?: boolean
  error?: string
}

interface FinishedReport {
  sessions: SessionState[]
  projects: ProjectCheck[]
}

interface ArchiveResult {
  done: string[]
  failed?: { id: string; error: string }[]
}

function setLocal(ids: string[], archived: boolean) {
  const set = new Set(ids)
  sessions.value = sessions.value.map((x) => (set.has(x.id) ? { ...x, archived } : x))
}

/** Archives (or brings back) sessions at once; the toast can undo it. */
export async function archiveMany(ids: string[], archived: boolean, undoable = true): Promise<string[]> {
  let res: ArchiveResult
  try {
    res = await api<ArchiveResult>('POST', '/api/sessions/archive', { ids, archived })
  } catch (e) {
    toastError(e)
    return []
  }
  setLocal(res.done, archived)
  const failed = res.failed || []
  if (failed.length) {
    toast(failed.length === 1 ? t('A session couldn’t be changed') : t('{n} sessions couldn’t be changed', { n: failed.length }), 'error', { detail: ts(failed[0].error), ms: 8000 })
  }
  if (undoable && res.done.length) {
    const n = res.done.length
    const text = archived
      ? n === 1 ? t('Archived the session') : t('Archived {n} sessions', { n })
      : n === 1 ? t('Unarchived the session') : t('Unarchived {n} sessions', { n })
    toast(text, 'info', {
      ms: 8000,
      action: { label: t('Undo'), run: () => void archiveMany(res.done, !archived, false) },
    })
  }
  return res.done
}

/** Why a session is (or isn't) finished, in a word or two. */
function reason(st: SessionState, def: string): string {
  switch (st.state) {
    case 'finished':
      return st.commits === 1 ? t('Merged into {branch} · 1 commit', { branch: def }) : t('Merged into {branch} · {n} commits', { branch: def, n: st.commits })
    case 'unmerged':
      return st.ahead === 1 ? t('1 commit not in {branch}', { branch: def }) : t('{n} commits not in {branch}', { n: st.ahead, branch: def })
    case 'uncommitted':
      return st.uncommitted === 1 ? t('1 file with uncommitted changes') : t('{n} files with uncommitted changes', { n: st.uncommitted })
    case 'empty':
      return t('No commits')
    case 'folder':
      return t('Works in the project folder')
    case 'working':
      return t('Its agent is at work')
    case 'waiting':
      return t('Needs your input')
    case 'failed':
      return t('Its agent stopped with an error')
    case 'unchecked':
      return t('Not checked')
    default:
      return st.error ? t('Couldn’t check: {error}', { error: ts(st.error) }) : t('Couldn’t check')
  }
}

function Row({ s, st, def, project, on, toggle }: { s: Session; st: SessionState; def: string; project?: string; on: boolean; toggle: () => void }) {
  const done = st.state === 'finished'
  return (
    <label class={cls('tidy-row', on && 'on')}>
      <input type="checkbox" checked={on} onChange={toggle} />
      <span class="tidy-main">
        <span class="tidy-title">{s.title}</span>
        <span class="tidy-meta">
          {project && <span class="tidy-proj">{project}</span>}
          {s.worktree && s.branch && (
            <span class="tidy-branch">
              <IBranch size={11} />
              {s.branch.replace(/^collie\//, '')}
            </span>
          )}
          <span class={cls('tidy-why', done ? 'ok' : st.state === 'uncommitted' || st.state === 'unknown' ? 'warn' : '')}>{reason(st, def)}</span>
        </span>
      </span>
    </label>
  )
}

/** The list of my sessions (in one project if projectId is set; only these
 *  if ids are given, of: what they have in common), the finished ones
 *  ticked, to archive at once. */
export function ArchiveSessionsModal({ projectId: inProject, ids, of, onClose }: { projectId?: string; ids?: string[]; of?: string; onClose: () => void }) {
  // Only their project is checked when they are all in one.
  const pids = ids && [...new Set(ids.map((id) => sessionById.value.get(id)?.projectId))]
  const [projectId] = useState(pids?.length === 1 ? pids[0] : inProject)
  const [rep, setRep] = useState<FinishedReport | null>(null)
  const [failed, setFailed] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  const [alsoRemove, setAlsoRemove] = useState(false)
  // Archived sessions whose worktrees are to be removed next.
  const [next, setNext] = useState<string[] | null>(null)

  useEffect(() => {
    let live = true
    api<FinishedReport>('GET', '/api/sessions/finished' + (projectId ? `?project=${encodeURIComponent(projectId)}` : ''))
      .then((r) => {
        if (!live) return
        setRep(r)
        setPicked(new Set(r.sessions.filter((x) => x.state === 'finished').map((x) => x.id)))
      })
      .catch((e) => live && setFailed(ts(e instanceof Error ? e.message : String(e))))
    return () => {
      live = false
    }
  }, [projectId])

  const pmap = projectById.value
  const checks = useMemo(() => new Map((rep?.projects || []).map((p) => [p.id, p])), [rep])
  // Sessions the list still knows (one may have gone meanwhile), the
  // finished first, then the latest.
  const rows = useMemo(() => {
    const out: { s: Session; st: SessionState }[] = []
    for (const st of rep?.sessions || []) {
      const s = sessionById.value.get(st.id)
      if (s && !s.archived && (!ids || ids.includes(s.id))) out.push({ s, st })
    }
    return out.sort((a, b) => Number(b.st.state === 'finished') - Number(a.st.state === 'finished') || b.s.updatedAt - a.s.updatedAt)
  }, [rep, sessionById.value])
  const finished = rows.filter((r) => r.st.state === 'finished')
  const others = rows.filter((r) => r.st.state !== 'finished')
  const chosen = rows.filter((r) => picked.has(r.s.id)).map((r) => r.s.id)
  const toggle = (id: string) => () => {
    const next = new Set(picked)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    setPicked(next)
  }
  const def = (pid: string) => checks.get(pid)?.default || t('the default branch')
  const name = (pid: string) => pmap.get(pid)?.name || pid

  const withWorktree = rows.some((r) => picked.has(r.s.id) && r.s.worktree && !r.s.worktreeRemoved)

  const archive = async () => {
    setBusy(true)
    const done = await archiveMany(chosen, true)
    setBusy(false)
    const ids = alsoRemove
      ? done.filter((id) => {
          const s = sessionById.value.get(id)
          return s?.worktree && !s.worktreeRemoved
        })
      : []
    // What goes with each worktree is shown before it is removed.
    if (ids.length) setNext(ids)
    else if (done.length) onClose()
  }
  if (next) return <RemoveWorktreesModal ids={next} onClose={onClose} />

  const notes = (rep?.projects || []).flatMap((p) => {
    if (pids && !pids.includes(p.id)) return []
    if (p.notRunning) return [t('Your container for {name} isn’t running, so its sessions weren’t checked. Collie doesn’t start it just for this.', { name: name(p.id) })]
    if (p.error) return [t('Couldn’t check the sessions in {name}: {error}', { name: name(p.id), error: ts(p.error) })]
    if (p.fetchError) return [t('Couldn’t fetch {name} from its remote, so merges since the last fetch aren’t seen.', { name: name(p.id) })]
    return []
  })

  return (
    <Modal title={t('Archive sessions')} onClose={onClose} kind="tidy">
      {of && <p class="small">{of}</p>}
      <p class="small dim">
        {alsoRemove && withWorktree
          ? t('Finished sessions are ticked: the agent is idle or stopped, the default branch has every commit of the branch, and nothing is uncommitted. Tick others to archive them too. The conversations and branches stay.')
          : t('Finished sessions are ticked: the agent is idle or stopped, the default branch has every commit of the branch, and nothing is uncommitted. Tick others to archive them too. The conversation, worktree and branch stay.')}
      </p>
      {!rep && !failed && (
        <p class="small dim">
          <Spinner size={12} /> {t('Fetching and checking which sessions are finished…')}
        </p>
      )}
      {failed && <p class="small err">{failed}</p>}
      {notes.map((n) => (
        <p key={n} class="small warn">
          {n}
        </p>
      ))}
      {rep && rows.length === 0 && <p class="small dim">{t('No sessions to archive.')}</p>}
      {rows.length > 0 && (
        <div class="tidy-list">
          {finished.length > 0 && <div class="tidy-h">{t('Finished · {n}', { n: finished.length })}</div>}
          {finished.map(({ s, st }) => (
            <Row key={s.id} s={s} st={st} def={def(s.projectId)} project={projectId ? undefined : name(s.projectId)} on={picked.has(s.id)} toggle={toggle(s.id)} />
          ))}
          {others.length > 0 && <div class="tidy-h">{t('Not finished · {n}', { n: others.length })}</div>}
          {others.map(({ s, st }) => (
            <Row key={s.id} s={s} st={st} def={def(s.projectId)} project={projectId ? undefined : name(s.projectId)} on={picked.has(s.id)} toggle={toggle(s.id)} />
          ))}
        </div>
      )}
      {withWorktree && (
        <label class="tidy-also small">
          <input type="checkbox" checked={alsoRemove} onChange={(e) => setAlsoRemove((e.target as HTMLInputElement).checked)} />
          <span>
            {t('Also remove their worktrees')}
            <span class="dim">
              {' '}
              {t('Next you see what each takes and the files git ignores that go with it (dependencies, build output, .env files), then remove them. Only those with nothing uncommitted. Branches and conversations stay; a message to a session makes its worktree again.')}
            </span>
          </span>
        </label>
      )}
      <div class="modal-actions">
        <button type="button" class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button type="button" class="btn primary" disabled={busy || chosen.length === 0} onClick={archive}>
          {busy && <Spinner size={12} />} {t('Archive {n}', { n: chosen.length })}
        </button>
      </div>
    </Modal>
  )
}

interface ArchivedWorktree {
  id: string
  state: 'removable' | 'uncommitted' | 'working' | 'unchecked' | 'unknown' | 'elsewhere' | 'blocked'
  size: number
  partial?: boolean
  uncommitted?: number
  commits?: number
  unpushed?: number
  ignored?: string[]
  moreIgnored?: number
  /** what else only the worktree has, so it is kept (state blocked) */
  blocked?: Block
  detail?: string
  error?: string
}

type Block = 'detached' | 'other-branch' | 'rebase' | 'merge' | 'cherry-pick' | 'revert' | 'bisect' | 'submodules' | 'locked'

interface ArchivedWorktrees {
  worktrees: ArchivedWorktree[]
  projects: ProjectCheck[]
}

interface RemovedWorktree {
  id: string
  removed: boolean
  uncommitted?: number
  unpushed?: number
  blocked?: Block
  detail?: string
  error?: string
}

/** Why a worktree is kept though nothing in it is uncommitted. */
function blockText(b: Block, detail?: string): string {
  switch (b) {
    case 'detached':
      return t('Not on its branch (detached HEAD), so commits made there would be lost: kept')
    case 'other-branch':
      return t('On another branch, {branch}, not its own: kept', { branch: detail || '' })
    case 'rebase':
      return t('A rebase is in progress: kept')
    case 'merge':
      return t('A merge is in progress: kept')
    case 'cherry-pick':
      return t('A cherry-pick is in progress: kept')
    case 'revert':
      return t('A revert is in progress: kept')
    case 'bisect':
      return t('A bisect is in progress: kept')
    case 'submodules':
      return t('Has submodules, whose repositories would go with it: kept')
    case 'locked':
      return detail ? t('Locked with git worktree lock ({reason}): kept', { reason: detail }) : t('Locked with git worktree lock: kept')
  }
  return t('Git keeps something in it that only the worktree has: kept')
}

/** Removes the worktrees of archived sessions of mine, and says what
 *  happened (size: what they took, if known). */
export async function removeWorktrees(ids: string[], size?: number): Promise<string[]> {
  let res: RemovedWorktree[]
  try {
    res = await api<RemovedWorktree[]>('POST', '/api/sessions/remove-worktrees', { ids })
  } catch (e) {
    toastError(e)
    return []
  }
  const removed = res.filter((r) => r.removed).map((r) => r.id)
  const set = new Set(removed)
  sessions.value = sessions.value.map((x) => (set.has(x.id) ? { ...x, worktreeRemoved: true } : x))
  if (removed.length) {
    const text = removed.length === 1 ? t('Removed the worktree') : t('Removed {n} worktrees', { n: removed.length })
    toast(size && removed.length === ids.length ? `${text} · ${t('{size} freed', { size: bytes(size) })}` : text, 'info')
  }
  const kept = res.filter((r) => !r.removed && (r.uncommitted || 0) > 0)
  const blocked = res.filter((r) => !r.removed && !r.uncommitted && r.blocked)
  const failed = res.filter((r) => !r.removed && !r.uncommitted && !r.blocked)
  if (kept.length) {
    toast(kept.length === 1 ? t('Kept a worktree with uncommitted changes') : t('Kept {n} worktrees with uncommitted changes', { n: kept.length }), 'info', { ms: 8000 })
  }
  if (blocked.length) {
    const b = blocked[0]
    toast(blocked.length === 1 ? t('Kept a worktree') : t('Kept {n} worktrees', { n: blocked.length }), 'info', { detail: blockText(b.blocked!, b.detail), ms: 8000 })
  }
  if (failed.length) {
    toast(failed.length === 1 ? t('Couldn’t remove a worktree') : t('Couldn’t remove {n} worktrees', { n: failed.length }), 'error', { detail: ts(failed[0].error || ''), ms: 8000 })
  }
  return removed
}

/** Why a worktree can (or can't) be removed. */
function wtReason(w: ArchivedWorktree): string {
  switch (w.state) {
    case 'removable':
      return (w.unpushed || 0) > 0
        ? w.unpushed === 1
          ? t('Nothing uncommitted · 1 commit not pushed yet')
          : t('Nothing uncommitted · {n} commits not pushed yet', { n: w.unpushed })
        : t('Nothing uncommitted')
    case 'uncommitted':
      return w.uncommitted === 1 ? t('1 file with uncommitted changes: kept') : t('{n} files with uncommitted changes: kept', { n: w.uncommitted })
    case 'blocked':
      return blockText(w.blocked!, w.detail)
    case 'working':
      return t('Its agent is at work')
    case 'unchecked':
      return t('Not checked yet')
    case 'elsewhere':
      return t('Made by an older Collie outside its worktree folder: left alone')
    default:
      return w.error ? t('Couldn’t check: {error}', { error: ts(w.error) }) : t('Couldn’t check')
  }
}

const removable = (w: ArchivedWorktree) => w.state === 'removable' || w.state === 'unchecked' || w.state === 'unknown'

/** Archived sessions of mine (one, some, or one project's) with their
 *  worktree still there: what each takes and what goes with it, to remove
 *  them and free the disk. */
export function RemoveWorktreesModal({ sessionId, ids, projectId, onClose }: { sessionId?: string; ids?: string[]; projectId?: string; onClose: () => void }) {
  const [rep, setRep] = useState<ArchivedWorktrees | null>(null)
  const [failed, setFailed] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState<'' | 'check' | 'remove'>('')
  const idList = ids?.join(',') || ''

  useEffect(() => {
    let live = true
    const q = sessionId
      ? `?session=${encodeURIComponent(sessionId)}`
      : idList
        ? `?ids=${encodeURIComponent(idList)}`
        : projectId
          ? `?project=${encodeURIComponent(projectId)}`
          : ''
    api<ArchivedWorktrees>('GET', '/api/sessions/archived-worktrees' + q)
      .then((r) => {
        if (!live) return
        setRep(r)
        // Those not checked yet are ticked too: they're checked before
        // anything is removed.
        setPicked(new Set(r.worktrees.filter((w) => w.state === 'removable' || w.state === 'unchecked').map((w) => w.id)))
      })
      .catch((e) => live && setFailed(ts(e instanceof Error ? e.message : String(e))))
    return () => {
      live = false
    }
  }, [sessionId, idList, projectId])

  const pmap = projectById.value
  const name = (pid: string) => pmap.get(pid)?.name || pid
  const rows = useMemo(() => {
    const out: { s: Session; w: ArchivedWorktree }[] = []
    for (const w of rep?.worktrees || []) {
      const s = sessionById.value.get(w.id)
      if (s && s.archived && !s.worktreeRemoved) out.push({ s, w })
    }
    return out.sort((a, b) => Number(removable(b.w)) - Number(removable(a.w)) || b.w.size - a.w.size)
  }, [rep, sessionById.value])
  const chosen = rows.filter((r) => picked.has(r.s.id))
  const total = chosen.reduce((n, r) => n + r.w.size, 0)
  const unpushed = chosen.filter((r) => (r.w.unpushed || 0) > 0)
  // Ticked but not checked: checked (their containers started) before the
  // final Remove, so what goes with them is seen first.
  const unchecked = chosen.filter((r) => r.w.state === 'unchecked')
  const toggle = (id: string) => () => {
    const next = new Set(picked)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    setPicked(next)
  }

  const remove = async () => {
    setBusy('remove')
    const done = await removeWorktrees(
      chosen.map((r) => r.s.id),
      total,
    )
    setBusy('')
    if (done.length) onClose()
  }

  // Checks the unchecked worktrees of the projects of those ticked,
  // starting my containers for them.
  const check = async () => {
    if (!rep) return
    const pids = new Set(unchecked.map((r) => r.s.projectId))
    const which = rows.filter((r) => r.w.state === 'unchecked' && pids.has(r.s.projectId)).map((r) => r.s.id)
    setBusy('check')
    try {
      const got = await api<ArchivedWorktrees>('GET', `/api/sessions/archived-worktrees?ids=${encodeURIComponent(which.join(','))}&check=1`)
      const by = new Map(got.worktrees.map((w) => [w.id, w]))
      const checked = new Set(got.projects.map((p) => p.id))
      setRep({
        worktrees: rep.worktrees.map((w) => by.get(w.id) || w),
        projects: [...rep.projects.filter((p) => !checked.has(p.id)), ...got.projects],
      })
      const next = new Set(picked)
      for (const w of got.worktrees) if (w.state !== 'removable') next.delete(w.id)
      setPicked(next)
    } catch (e) {
      toastError(e)
    }
    setBusy('')
  }

  const notes = (rep?.projects || []).flatMap((p) => {
    if (p.notRunning) return [t('Your container for {name} isn’t running, so its worktrees weren’t checked. Checking them starts it.', { name: name(p.id) })]
    if (p.error) return [t('Couldn’t check the worktrees in {name}: {error}', { name: name(p.id), error: ts(p.error) })]
    return []
  })

  return (
    <Modal title={t('Remove worktrees')} onClose={onClose} kind="tidy">
      <p class="small dim">
        {t('Removes the worktree folders of archived sessions to free disk. Their branches and conversations stay, and a message to the session makes its worktree again from its branch. A worktree is kept if something in it would be lost: uncommitted changes, commits off its branch, a rebase or merge in progress, submodules or a lock.')}
      </p>
      {!rep && !failed && (
        <p class="small dim">
          <Spinner size={12} /> {t('Checking the worktrees…')}
        </p>
      )}
      {failed && <p class="small err">{failed}</p>}
      {notes.map((n) => (
        <p key={n} class="small warn">
          {n}
        </p>
      ))}
      {rep && rows.length === 0 && <p class="small dim">{t('No archived sessions with a worktree.')}</p>}
      {rows.length > 0 && (
        <div class="tidy-list">
          {rows.map(({ s, w }) => {
            const ok = removable(w)
            const on = picked.has(s.id)
            return (
              <label key={s.id} class={cls('tidy-row', on && 'on', !ok && 'off')}>
                <input type="checkbox" checked={on} disabled={!ok} onChange={toggle(s.id)} />
                <span class="tidy-main">
                  <span class="tidy-title">{s.title}</span>
                  <span class="tidy-meta">
                    {!projectId && !sessionId && <span class="tidy-proj">{name(s.projectId)}</span>}
                    {s.branch && (
                      <span class="tidy-branch">
                        <IBranch size={11} />
                        {s.branch.replace(/^collie\//, '')}
                      </span>
                    )}
                    <span class={cls('tidy-why', w.state === 'removable' ? 'ok' : w.state === 'uncommitted' || w.state === 'unknown' || w.state === 'blocked' ? 'warn' : '')}>
                      {wtReason(w)}
                    </span>
                  </span>
                  {!!w.ignored?.length && (
                    <span class="tidy-ignored">
                      {w.moreIgnored
                        ? t('Ignored by git, removed too: {list} and {n} more', { list: w.ignored.join(', '), n: w.moreIgnored })
                        : t('Ignored by git, removed too: {list}', { list: w.ignored.join(', ') })}
                    </span>
                  )}
                </span>
                <span class="tidy-size">
                  {bytes(w.size)}
                  {w.partial ? '+' : ''}
                </span>
              </label>
            )
          })}
        </div>
      )}
      {chosen.length > 0 && (
        <div class="tidy-notes small">
          {unpushed.length === 1 && (
            <p>{t('{n} commits not pushed yet stay only on the branch {branch}, on this server.', { n: unpushed[0].w.unpushed, branch: unpushed[0].s.branch || '' })}</p>
          )}
          {unpushed.length > 1 && <p>{t('Commits not pushed yet stay only on their branches, on this server.')}</p>}
          <p class="warn">{t('Files git ignores (dependencies, build output, .env files) go with the folder and are not made again with the worktree.')}</p>
        </div>
      )}
      <div class="modal-actions">
        <button type="button" class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        {unchecked.length > 0 ? (
          <button type="button" class="btn primary" disabled={!!busy} onClick={check}>
            {busy === 'check' && <Spinner size={12} />} {unchecked.length === 1 ? t('Check 1 worktree first') : t('Check {n} worktrees first', { n: unchecked.length })}
          </button>
        ) : (
          <button type="button" class="btn danger" disabled={!!busy || chosen.length === 0} onClick={remove}>
            {busy === 'remove' && <Spinner size={12} />} {chosen.length === 1 ? t('Remove 1 worktree · {size}', { size: bytes(total) }) : t('Remove {n} worktrees · {size}', { n: chosen.length, size: bytes(total) })}
          </button>
        )}
      </div>
    </Modal>
  )
}

/** Makes a session's removed worktree again (its owner's). */
export async function recreateWorktree(id: string): Promise<void> {
  try {
    const s = await api<Session>('POST', `/api/sessions/${id}/worktree`)
    sessions.value = sessions.value.map((x) => (x.id === id ? { ...x, ...s, worktreeRemoved: s.worktreeRemoved || false } : x))
  } catch (e) {
    toastError(e)
  }
}
