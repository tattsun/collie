// Archiving many sessions at once: Collie checks which of mine are
// finished (merged into the default branch, nothing uncommitted, agent
// idle or stopped) and ticks them; I can tick others too.
import { useEffect, useMemo, useState } from 'preact/hooks'
import type { Session } from '../types'
import { api } from '../api'
import { projectById, sessionById, sessions, toast, toastError } from '../store'
import { t, ts } from '../i18n'
import { cls } from '../util'
import { Modal } from './ui'
import { IBranch, Spinner } from './icons'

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

/** The list of my sessions (in one project if projectId is set), the
 *  finished ones ticked, to archive at once. */
export function ArchiveSessionsModal({ projectId, onClose }: { projectId?: string; onClose: () => void }) {
  const [rep, setRep] = useState<FinishedReport | null>(null)
  const [failed, setFailed] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)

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
      if (s && !s.archived) out.push({ s, st })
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

  const archive = async () => {
    setBusy(true)
    const done = await archiveMany(chosen, true)
    setBusy(false)
    if (done.length) onClose()
  }

  const notes = (rep?.projects || []).flatMap((p) => {
    if (p.notRunning) return [t('Your container for {name} isn’t running, so its sessions weren’t checked. Collie doesn’t start it just for this.', { name: name(p.id) })]
    if (p.error) return [t('Couldn’t check the sessions in {name}: {error}', { name: name(p.id), error: ts(p.error) })]
    if (p.fetchError) return [t('Couldn’t fetch {name} from its remote, so merges since the last fetch aren’t seen.', { name: name(p.id) })]
    return []
  })

  return (
    <Modal title={t('Archive sessions')} onClose={onClose} kind="tidy">
      <p class="small dim">
        {t('Finished sessions are ticked: the agent is idle or stopped, the default branch has every commit of the branch, and nothing is uncommitted. Tick others to archive them too. The conversation, worktree and branch stay.')}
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
