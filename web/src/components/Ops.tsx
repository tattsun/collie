import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { clock, go, me, opsStatus, sandbox, toast, toastError } from '../store'
import type { DiskUsage, OpsEvent } from '../types'
import { ago, cls } from '../util'
import { IAlert, IRefresh, ITrash, IX, Spinner } from './icons'

/** 1.5 GB, as the server's ops.FormatBytes writes it. */
export function bytes(n?: number): string {
  if (!n || n < 0) return '0 B'
  if (n < 1000) return `${n} B`
  const units = 'kMGTPE'
  let v = n
  let i = -1
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}B`
}

const attr = (e: OpsEvent, k: string) => (e.attrs?.[k] ?? '') as string | number

/** What an alert says, in the page's language (the server's English text otherwise). */
export function alertText(e: OpsEvent): string {
  switch (e.kind) {
    case 'disk.warn':
      return t('The disk with {path} is {pct}% full ({free} free).', { path: attr(e, 'path'), pct: Math.round(Number(attr(e, 'pct'))), free: bytes(Number(attr(e, 'free'))) })
    case 'disk.full':
      return t('The disk with {path} is {pct}% full: new sessions and containers are refused until space is freed.', {
        path: attr(e, 'path'),
        pct: Math.round(Number(attr(e, 'pct'))),
      })
    case 'state.save_failed':
      return t('Collie can’t save its data ({error}). Changes are kept in memory until saving works again; if Collie stops before that, they are lost.', { error: attr(e, 'error') })
    case 'state.restored':
      return t('state.json could not be read, so Collie started from its previous version. Check that recent changes are there.')
    case 'auth.restored':
      return t('auth.json could not be read, so Collie started from its previous version. Check users and passkeys.')
    case 'collie.crashed':
      return t('Collie stopped unexpectedly (it crashed or was killed) and has started again. Agents that were working stopped; `journalctl --user -u collie` shows why.')
    case 'collie.unclean_reboot':
      return t('The server restarted without stopping Collie first (a crash, a power cut or a forced reboot). Agents that were working stopped.')
    case 'image.build_failed':
      return t('Building the agent image {name} failed. Projects keep the image they run; Settings → Containers and storage → Agent images shows the log.', { name: attr(e, 'name') || attr(e, 'image') })
    case 'update.failed':
      if (attr(e, 'retry')) {
        return t('The update to v{to} could not be downloaded: {error}. Automatic updates try again at the next check.', { to: attr(e, 'to'), error: ts(String(attr(e, 'error'))) })
      }
      return t('The update to v{to} failed before Collie restarted: {error}', { to: attr(e, 'to'), error: ts(String(attr(e, 'error'))) })
    case 'update.rolled_back':
      return t('The update to v{to} failed and Collie went back to v{from}: {error}', { to: attr(e, 'to'), from: attr(e, 'from'), error: ts(String(attr(e, 'error'))) })
    case 'container.oom':
      return t('A process in {user}’s container for {project} ran out of memory and was killed. If it keeps happening, raise the project’s memory limit or run fewer memory-hungry jobs at once.', {
        user: attr(e, 'user'),
        project: attr(e, 'projectName'),
      })
    case 'home.hold_incomplete':
      return t('Collie couldn’t move the files of {user}’s Home in {paddock} away from their folder after they left the group. Settings → Users → Homes kept after leaving a group shows it; the server’s log says why.', {
        user: attr(e, 'user'),
        paddock: attr(e, 'paddockName'),
      })
    case 'paddock.sign_ins_left':
      return t('Collie couldn’t remove {n} sign-in file(s) of {user} from their containers in {paddock} after they left the group. The server’s log says which.', {
        n: attr(e, 'files'),
        user: attr(e, 'user'),
        paddock: attr(e, 'paddockName'),
      })
    case 'health.failed':
      return t('Health check “{check}” fails: {error}', { check: attr(e, 'check'), error: ts(String(attr(e, 'error'))) })
  }
  return ts(e.text)
}

/** "in 4 min" for a time a few minutes ahead. */
function minutesLeft(at: number): number {
  return Math.max(1, Math.round((at - Date.now()) / 60000))
}

/** Across the top: the server's alerts (admins) and a too-full disk (everyone). */
export function OpsBanner() {
  const st = opsStatus.value
  const admin = !!me.value?.admin
  const alerts = admin ? st.alerts || [] : []
  const [busy, setBusy] = useState('')
  const dismiss = async (id: string) => {
    setBusy(id)
    try {
      await api('POST', `/api/admin/alerts/${encodeURIComponent(id)}/dismiss`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const fullDisk = st.diskFull && !alerts.some((a) => a.kind === 'disk.full')
  const restart = st.restart
  void clock.value // the countdown
  if (!alerts.length && !fullDisk && !restart) return null
  return (
    <div class="ops-banners">
      {restart && (
        <div class="banner warn">
          <IAlert size={15} />
          <span class="grow">
            {restart.phase === 'scheduled' && restart.at
              ? t('Collie restarts for an update in {n} min. Running agents and terminals stop then; conversations resume with your next message.', {
                  n: minutesLeft(restart.at),
                })
              : t('Collie is restarting for an update. This page reloads by itself.')}
          </span>
        </div>
      )}
      {fullDisk && (
        <div class="banner warn">
          <IAlert size={15} />
          <span class="grow">
            {admin
              ? t('The server’s disk is almost full: new sessions and containers don’t start until space is freed.')
              : t('The server’s disk is almost full: new sessions and containers don’t start until an admin frees space.')}
          </span>
          {admin && (
            <button class="btn small" onClick={() => go('#/admin/storage')}>
              {t('Storage')}
            </button>
          )}
        </div>
      )}
      {alerts
        .slice()
        .reverse()
        .slice(0, 3)
        .map((a) => (
          <div key={a.id} class={cls('banner', a.level === 'error' ? 'err' : 'warn')}>
            <IAlert size={15} />
            <span class="grow">
              {alertText(a)} <span class="dim small">· {ago(a.at)}</span>
            </span>
            {a.kind.startsWith('disk.') && (
              <button class="btn small" onClick={() => go('#/admin/storage')}>
                {t('Storage')}
              </button>
            )}
            <button class="icon-btn" aria-label={t('Dismiss')} disabled={busy === a.id} onClick={() => dismiss(a.id)}>
              <IX size={14} />
            </button>
          </div>
        ))}
      {alerts.length > 3 && (
        <div class="banner warn small">
          <span class="grow">{t('{n} more alerts', { n: alerts.length - 3 })}</span>
          <button class="btn small" onClick={() => dismiss('all')}>
            {t('Dismiss all')}
          </button>
        </div>
      )}
    </div>
  )
}

interface ProjectStorage {
  id: string
  name: string
  owner: string
  group?: boolean
  home?: boolean
  sessions: number
  files: number
  worktrees: number
  homes: number
  containers: number
  nested: number
  logs: number
  total: number
}
interface UserStorage {
  id: string
  name: string
  homes: number
  containers: number
  nested: number
  sessions: number
  profile: number
  total: number
  /** what the worktrees of their archived sessions take (part of sessions) */
  archived?: number
}
interface SessionStorage {
  id: string
  project: string
  owner: string
  archived?: boolean
  scheduled?: boolean
  worktreeRemoved?: boolean
  updatedAt: number
  worktree: number
  log: number
  attachments: number
  total: number
}
interface Leftover {
  path: string
  kind: 'project' | 'data'
  owner?: string
  size: number
  modTime: number
}
interface StorageReport {
  at: number
  took: number
  projects: ProjectStorage[]
  users: UserStorage[]
  sessions: SessionStorage[]
  data: { name: string; size: number }[]
  podman?: { images: number; imagesReclaimable: number; imageCount: number; containers: number; volumes: number }
  leftovers: Leftover[]
  partial?: string[]
  /** what archived sessions' worktrees take, in archivedCount sessions */
  archivedWorktrees?: number
  archivedCount?: number
}
interface Settings {
  keepScheduleRuns: number
  archiveDays: number
  defaultKeepScheduleRuns: number
}
interface StorageView {
  running: boolean
  report?: StorageReport | null
  disks?: DiskUsage[]
  settings: Settings
}

export function DiskBar({ d }: { d: DiskUsage }) {
  if (d.error) return <div class="dim small">{d.paths.join(', ') + ': ' + ts(d.error)}</div>
  return (
    <div class="col gap-s">
      <div class="row gap wrap small">
        <span class="grow mono disk-paths">{d.paths.join(' · ')}</span>
        <span class={cls(d.level === 'full' ? 'err' : d.level === 'warn' && 'warn')}>
          {t('{pct}% used · {free} free of {total}', { pct: Math.round(d.pct), free: bytes(d.free), total: bytes(d.total) })}
        </span>
      </div>
      <span class={cls('ubar', d.level === 'full' ? 'hi' : d.level === 'warn' && 'mid')}>
        <i style={{ width: `${Math.min(100, d.pct)}%` }} />
      </span>
    </div>
  )
}

const parts = (p: ProjectStorage) =>
  [
    [t('folder'), p.files],
    [t('worktrees'), p.worktrees],
    [t('agent homes'), p.homes],
    [t('containers'), p.containers],
    [t('containers inside'), p.nested],
    [t('timelines & attachments'), p.logs],
  ]
    .filter(([, n]) => (n as number) > 0)
    .map(([l, n]) => `${l} ${bytes(n as number)}`)
    .join(' · ')

/** Admin → Storage. */
export function StoragePanel() {
  const [v, setV] = useState<StorageView | null>(null)
  const [busy, setBusy] = useState('')
  const load = () => api<StorageView>('GET', '/api/admin/storage').then(setV).catch(toastError)
  useEffect(() => {
    load()
  }, [])
  useEffect(() => {
    if (!v?.running) return
    const id = setInterval(load, 2000)
    return () => clearInterval(id)
  }, [v?.running])
  if (!v) return <Spinner />
  const r = v.report
  const run = (key: string, fn: () => Promise<StorageView>) => async () => {
    setBusy(key)
    try {
      setV(await fn())
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const scan = run('scan', () => api<StorageView>('POST', '/api/admin/storage/scan'))
  const del = (l: Leftover) => {
    const name = l.path.split('/').pop() || ''
    const typed = prompt(
      t('Delete {path} and everything in it from the server? This can’t be undone.\n\nType the folder’s name ({name}) to confirm.', { path: l.path, name }),
    )
    if (typed === null) return
    run('del:' + l.path, () => api<StorageView>('POST', '/api/admin/storage/leftovers/delete', { path: l.path, confirm: typed }))()
  }
  const save = (patch: Partial<Settings>) => run('settings', async () => ({ ...v, settings: await api<Settings>('PATCH', '/api/admin/settings', patch) }))()

  return (
    <div class="col gap-l">
      <section class="card col gap" data-at="disks">
        <div class="row gap wrap">
          <h3 class="grow">{t('Disks')}</h3>
          <button class="btn small" onClick={load} disabled={!!busy}>
            <IRefresh size={14} /> {t('Refresh')}
          </button>
        </div>
        {(v.disks || []).map((d) => (
          <DiskBar key={d.paths[0]} d={d} />
        ))}
        <p class="dim small">{t('Admins are warned at 85% full. At 95%, new sessions and containers don’t start until space is freed.')}</p>
      </section>

      <section class="card col gap" data-at="clean-up">
        <h3>{t('Clean-up')}</h3>
        <label class="row gap wrap small">
          <span class="grow">{t('Sessions kept per schedule (the latest runs)')}</span>
          <select
            class="select tiny"
            value={String(v.settings.keepScheduleRuns)}
            disabled={!!busy}
            onChange={(e) => save({ keepScheduleRuns: Number((e.target as HTMLSelectElement).value) })}
          >
            {[...new Set([3, 5, 10, 20, 50, 100, v.settings.keepScheduleRuns])]
              .filter((n) => n > 0)
              .sort((a, b) => a - b)
              .map((n) => (
                <option key={n} value={String(n)}>
                  {n}
                </option>
              ))}
            <option value="0">{t('All')}</option>
          </select>
        </label>
        <p class="dim small">{t('Older runs’ sessions are deleted with their worktrees, except sessions someone continued, sessions still at work and worktrees with uncommitted changes.')}</p>
        <label class="row gap wrap small">
          <span class="grow">{t('Delete archived sessions')}</span>
          <select
            class="select tiny"
            value={String(v.settings.archiveDays)}
            disabled={!!busy}
            onChange={(e) => save({ archiveDays: Number((e.target as HTMLSelectElement).value) })}
          >
            <option value="0">{t('Never')}</option>
            {[...new Set([7, 30, 90, 180, 365, v.settings.archiveDays])]
              .filter((n) => n > 0)
              .sort((a, b) => a - b)
              .map((n) => (
                <option key={n} value={String(n)}>
                  {t('after {n} days', { n })}
                </option>
              ))}
          </select>
        </label>
        <p class="dim small">{t('Counted from a session’s last activity. Worktrees with uncommitted changes are kept. A branch is deleted only when the default branch has all its commits.')}</p>
      </section>

      <section class="card col gap" data-at="disk-usage">
        <div class="row gap wrap">
          <h3 class="grow">{t('Usage')}</h3>
          <button class="btn small primary" onClick={scan} disabled={!!busy || v.running}>
            {v.running ? <Spinner size={12} /> : <IRefresh size={14} />} {v.running ? t('Scanning…') : r ? t('Scan again') : t('Scan')}
          </button>
        </div>
        {!r && !v.running && <p class="dim small">{t('Scanning measures every project, worktree and container folder. It can take a few minutes on a big server.')}</p>}
        {r && (
          <>
            <p class="dim small">{t('Scanned {time}, in {secs} s. Sizes are what the files take on disk.', { time: ago(r.at), secs: Math.max(1, Math.round(r.took / 1000)) })}</p>
            {r.partial && r.partial.length > 0 && <p class="warn small">{t('Some folders couldn’t be read completely; their sizes are too low: {list}', { list: r.partial.slice(0, 5).join(', ') })}</p>}
            {!!r.archivedCount && (
              <p class="small">
                {t('Worktrees of archived sessions take {size} ({n} sessions). Their owners can remove them, keeping the branches and conversations: Show archived, then Remove worktrees… at the bottom of the session list.', {
                  size: bytes(r.archivedWorktrees),
                  n: r.archivedCount,
                })}
              </p>
            )}

            <h4>{t('By project')}</h4>
            <div class="table">
              {r.projects.map((p) => (
                <div key={p.id} class="row gap list-row small">
                  <span class="grow">
                    <b>{p.home ? t('Home') : p.name}</b> <span class="dim">· {p.group ? t('group {name}', { name: p.owner }) : p.owner}</span>
                    <div class="dim">{parts(p) || '—'}</div>
                  </span>
                  <span class="mono">{bytes(p.total)}</span>
                </div>
              ))}
            </div>

            <h4>{t('By user')}</h4>
            <p class="dim small">{t('Their containers’ home folders and storage, and the sessions they started (worktrees, timelines, attachments). Personal projects’ folders are counted under projects.')}</p>
            <div class="table">
              {r.users.map((u) => (
                <div key={u.id} class="row gap list-row small">
                  <span class="grow">
                    <b>{u.name}</b>
                    <div class="dim">
                      {[
                        [t('agent homes'), u.homes],
                        [t('containers'), u.containers],
                        [t('containers inside'), u.nested],
                        [t('sessions'), u.sessions],
                        [t('settings & Home'), u.profile],
                      ]
                        .filter(([, n]) => (n as number) > 0)
                        .map(([l, n]) => `${l} ${bytes(n as number)}` + (l === t('sessions') && u.archived ? ` (${t('archived worktrees {size}', { size: bytes(u.archived) })})` : ''))
                        .join(' · ') || '—'}
                    </div>
                  </span>
                  <span class="mono">{bytes(u.total)}</span>
                </div>
              ))}
            </div>

            <h4>{t('Largest sessions')}</h4>
            {r.sessions.length === 0 && <div class="dim small">{t('No sessions.')}</div>}
            <div class="table">
              {r.sessions.slice(0, 15).map((s) => (
                <div key={s.id} class="row gap list-row small">
                  <span class="grow">
                    {s.project} · {s.owner}
                    {s.scheduled && <span class="chip">{t('scheduled')}</span>}
                    {s.archived && <span class="chip">{t('archived')}</span>}
                    {s.worktreeRemoved && <span class="chip">{t('worktree removed')}</span>}
                    <span class="dim"> · {ago(s.updatedAt)}</span>
                    <div class="dim">
                      {[
                        [t('worktree'), s.worktree],
                        [t('timeline'), s.log],
                        [t('attachments'), s.attachments],
                      ]
                        .filter(([, n]) => (n as number) > 0)
                        .map(([l, n]) => `${l} ${bytes(n as number)}`)
                        .join(' · ')}
                    </div>
                  </span>
                  <span class="mono">{bytes(s.total)}</span>
                </div>
              ))}
            </div>

            {r.podman && (
              <>
                <h4>{t('Podman')}</h4>
                <div class="kv small">
                  <span>{t('Images')}</span>
                  <span>
                    {bytes(r.podman.images)} · {t('{n} images', { n: r.podman.imageCount })}
                    {r.podman.imagesReclaimable > 0 && ' · ' + t('{size} unused', { size: bytes(r.podman.imagesReclaimable) })}
                  </span>
                  <span>{t('Containers')}</span>
                  <span>{bytes(r.podman.containers)}</span>
                  {r.podman.volumes > 0 && (
                    <>
                      <span>{t('Volumes')}</span>
                      <span>{bytes(r.podman.volumes)}</span>
                    </>
                  )}
                </div>
              </>
            )}

            <h4>{t('Data folder')}</h4>
            <div class="kv small">
              {r.data.flatMap((d) => [
                <span key={'n' + d.name} class="mono">
                  {d.name ? d.name + '/' : t('other files')}
                </span>,
                <span key={'s' + d.name}>{bytes(d.size)}</span>,
              ])}
            </div>

            <h4>{t('Left over')}</h4>
            <p class="dim small">
              {t(
                'Folders no project uses: what deleted projects left in people’s project folders (Collie keeps a deleted project’s files), and Collie’s own data of deleted projects and sessions. A Home agent can also make folders next to the projects. Check before you delete.',
              )}
            </p>
            {r.leftovers.length === 0 && <div class="dim small">{t('Nothing left over.')}</div>}
            {r.leftovers.map((l) => (
              <div key={l.path} class="row gap list-row small">
                <span class="grow">
                  <span class="mono">{l.path}</span>
                  <div class="dim">
                    {l.kind === 'project' ? t('not a project (any more)') : t('Collie’s data of something deleted')} · {t('changed {time}', { time: ago(l.modTime) })}
                  </div>
                </span>
                <span class="mono">{bytes(l.size)}</span>
                <button class="icon-btn" aria-label={t('Delete')} disabled={!!busy} onClick={() => del(l)}>
                  {busy === 'del:' + l.path ? <Spinner size={12} /> : <ITrash size={14} />}
                </button>
              </div>
            ))}
          </>
        )}
      </section>
    </div>
  )
}

/** Admin → Containers: how many project containers one person may run at once. */
export function ContainerLimit() {
  const [n, setN] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<Settings & { maxContainers: number }>('GET', '/api/admin/settings')
      .then((s) => setN(s.maxContainers || 0))
      .catch(toastError)
  }, [])
  if (n === null) return null
  const save = async (v: number) => {
    setBusy(true)
    try {
      const s = await api<Settings & { maxContainers: number }>('PATCH', '/api/admin/settings', { maxContainers: v })
      setN(s.maxContainers || 0)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="card col gap" data-at="container-limit">
      <label class="row gap wrap small">
        <span class="grow">{t('Running containers per person')}</span>
        <select class="select tiny" value={String(n)} disabled={busy} onChange={(e) => save(Number((e.target as HTMLSelectElement).value))}>
          <option value="0">{t('No limit')}</option>
          {[...new Set([1, 2, 3, 4, 5, 8, n])]
            .filter((x) => x > 0)
            .sort((a, b) => a - b)
            .map((x) => (
              <option key={x} value={String(x)}>
                {x}
              </option>
            ))}
        </select>
      </label>
      <p class="dim small">{t('Each project someone works in runs a container of theirs. Over the limit, starting another one asks them to stop one first; their Home doesn’t count. Idle containers stop by themselves after 30 minutes.')}</p>
    </section>
  )
}

/** The default limits of containers, as Admin → Settings serves them. */
interface LimitsView {
  containerMemory?: string
  containerCpus?: string
  containerPids?: number
  /** the server's own (its flags, or what suits the machine): what an empty field means */
  serverLimits?: { memory?: string; cpus?: string; pids?: number }
  machine?: { memory: number; cpus: number }
}

/** 15.6 GB: bytes in GiB, as limits such as 8g count them. */
const gib = (n: number) => `${(n / 2 ** 30).toFixed(1)} GB`

/** A limit as a placeholder says it ("0" and none: no limit). */
const limitText = (v?: string | number) => (v && v !== '0' ? String(v) : t('none'))

/** Admin → Containers: the limits of the containers of projects that have
 *  none of their own, in place of the server's flags. Not in the desktop
 *  app, which has no containers (the server serves no serverLimits there). */
export function ContainerDefaults() {
  const [v, setV] = useState<LimitsView | null>(null)
  const [memory, setMemory] = useState('')
  const [cpus, setCpus] = useState('')
  const [pids, setPids] = useState('')
  const [busy, setBusy] = useState(false)
  const load = (x: LimitsView) => {
    setV(x)
    setMemory(x.containerMemory || '')
    setCpus(x.containerCpus || '')
    setPids(x.containerPids ? String(x.containerPids) : '')
  }
  useEffect(() => {
    api<LimitsView>('GET', '/api/admin/settings').then(load).catch(toastError)
  }, [])
  if (!v?.serverLimits) return null
  const server = v.serverLimits
  const pidsN = pids.trim() === '' ? 0 : Number(pids.trim())
  const changed = memory.trim() !== (v.containerMemory || '') || cpus.trim() !== (v.containerCpus || '') || pidsN !== (v.containerPids || 0)
  const save = async () => {
    if (!Number.isInteger(pidsN) || pidsN < 0) {
      toastError(t('Give the processes as a whole number'))
      return
    }
    setBusy(true)
    try {
      load(await api<LimitsView>('PATCH', '/api/admin/settings', { containerMemory: memory.trim(), containerCpus: cpus.trim(), containerPids: pidsN }))
      toast(t('Saved — each container applies it when it next restarts'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="card col gap" data-at="default-limits">
      <h3>{t('Default limits per container')}</h3>
      <div class="limits">
        <label class="field">
          <span class="field-l">{t('Memory')}</span>
          <input class="input" value={memory} placeholder={t('{value} (default)', { value: limitText(server.memory) })} onInput={(e) => setMemory((e.target as HTMLInputElement).value)} />
        </label>
        <label class="field">
          <span class="field-l">{t('CPUs')}</span>
          <input class="input" value={cpus} placeholder={t('{value} (default)', { value: limitText(server.cpus) })} inputMode="decimal" onInput={(e) => setCpus((e.target as HTMLInputElement).value)} />
        </label>
        <label class="field">
          <span class="field-l">{t('Processes')}</span>
          <input class="input" value={pids} placeholder={t('{value} (default)', { value: limitText(server.pids) })} inputMode="numeric" onInput={(e) => setPids((e.target as HTMLInputElement).value)} />
        </label>
      </div>
      {sandbox.value.available && !sandbox.value.limits && (
        <p class="warn small">
          <IAlert size={12} /> {t('Resource limits are not enforced on this server: Collie is not running under a systemd user session (see deploy/install.sh).')}
        </p>
      )}
      <p class="dim small">
        {t('For projects without limits of their own in their Settings, everyone’s Home included. An empty field uses the server’s default, shown in grey.')}{' '}
        {v.machine && (v.machine.memory > 0 ? t('This server has {memory} of memory and {cpus} CPUs.', { memory: gib(v.machine.memory), cpus: v.machine.cpus }) : t('This server has {cpus} CPUs.', { cpus: v.machine.cpus })) + ' '}
        {t('Each container applies a change at its next restart: once nothing is at work in it, or when someone presses Restart now in the project.')}
      </p>
      <div class="modal-actions">
        <button class="btn primary" disabled={!changed || busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </section>
  )
}
