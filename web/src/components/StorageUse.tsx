// What takes the space on the server's disks (Settings → Containers and
// storage): the last scan, a new one, and deleting what nothing uses any more.
// Reading it is asked for once its row is opened, and a scan only by a tap.
import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { opsStatus, toast, toastError } from '../store'
import type { DiskUsage } from '../types'
import { Ago } from './Ago'
import { ITrash, Spinner } from './icons'
import { bytes } from './Ops'
import { SettingFailed, SettingWay } from './SettingRow'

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

interface StorageView {
  running: boolean
  report?: StorageReport | null
  disks?: DiskUsage[]
}

/** Reads how full the disks are, and the last scan. */
export async function askStorage(): Promise<StorageView> {
  const v = await api<StorageView>('GET', '/api/admin/storage')
  opsStatus.value = { ...opsStatus.value, disks: v.disks }
  return v
}

/** open: its row is. */
export function StorageUse({ open }: { open: boolean }) {
  const [v, setV] = useState<StorageView | null>(null)
  const [failed, setFailed] = useState('')
  const [busy, setBusy] = useState('')
  const load = () =>
    askStorage()
      .then((x) => {
        setV(x)
        setFailed('')
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  useEffect(() => void (open && load()), [open])
  const scanning = open && !!v?.running
  useEffect(() => {
    if (!scanning) return
    const id = setInterval(load, 2000)
    return () => clearInterval(id)
  }, [scanning])
  if (failed) return <SettingFailed onRetry={load}>{failed}</SettingFailed>
  if (!v) return <Spinner />
  const run = async (what: string, fn: () => Promise<StorageView>) => {
    setBusy(what)
    try {
      setV(await fn())
      return true
    } catch (e) {
      toastError(e)
      return false
    } finally {
      setBusy('')
    }
  }
  const scan = () => run('scan', () => api<StorageView>('POST', '/api/admin/storage/scan'))
  const del = (l: Leftover) => {
    const name = l.path.split('/').pop() || ''
    const typed = prompt(t('Delete {path} and everything in it from the server? This can’t be undone.\n\nType the folder’s name ({name}) to confirm.', { path: l.path, name }))
    if (typed === null) return
    void run(l.path, () => api<StorageView>('POST', '/api/admin/storage/leftovers/delete', { path: l.path, confirm: typed })).then((done) => done && toast(t('Deleted')))
  }
  const r = v.report
  return (
    <>
      <SettingWay
        primary={!r}
        busy={v.running || busy === 'scan'}
        disabled={v.running || !!busy}
        label={v.running ? t('Scanning…') : r ? t('Scan again') : t('Scan')}
        hint={
          r && !v.running ? (
            <Ago at={r.at} says={(time) => t('Scanned {time}, in {secs} s. Sizes are what the files take on disk.', { time, secs: Math.max(1, Math.round(r.took / 1000)) })} />
          ) : (
            t('Scanning measures every project, worktree and container folder. It can take a few minutes on a big server.')
          )
        }
        onClick={() => void scan()}
      />
      {r && <Report r={r} busy={busy} onDelete={del} />}
    </>
  )
}

/** Sizes under a heading that opens. */
function Sizes({ title, open, children }: { title: string; open?: boolean; children: ComponentChildren }) {
  return (
    <details class="use" open={open}>
      <summary>{title}</summary>
      {children}
    </details>
  )
}

function Report({ r, busy, onDelete }: { r: StorageReport; busy: string; onDelete: (l: Leftover) => void }) {
  return (
    <>
      {!!r.partial?.length && <p class="warn small">{t('Some folders couldn’t be read completely; their sizes are too low: {list}', { list: r.partial.slice(0, 5).join(', ') })}</p>}
      {!!r.archivedCount && (
        <p class="small">
          {t('Worktrees of archived sessions take {size} ({n} sessions). Their owners can remove them, keeping the branches and conversations: Show archived, then Remove worktrees… at the bottom of the session list.', {
            size: bytes(r.archivedWorktrees),
            n: r.archivedCount,
          })}
        </p>
      )}
      <Sizes title={t('By project')} open>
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
      </Sizes>
      <Sizes title={t('By user')}>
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
      </Sizes>
      <Sizes title={t('Largest sessions')}>
        {r.sessions.length === 0 && <p class="dim small">{t('No sessions.')}</p>}
        <div class="table">
          {r.sessions.slice(0, 15).map((s) => (
            <div key={s.id} class="row gap list-row small">
              <span class="grow">
                {s.project} · {s.owner}
                {s.scheduled && <span class="chip">{t('scheduled')}</span>}
                {s.archived && <span class="chip">{t('archived')}</span>}
                {s.worktreeRemoved && <span class="chip">{t('worktree removed')}</span>}
                <span class="dim"> · <Ago at={s.updatedAt} /></span>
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
      </Sizes>
      {r.podman && (
        <Sizes title={t('Podman')}>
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
        </Sizes>
      )}
      <Sizes title={t('Data folder')}>
        <div class="kv small">
          {r.data.flatMap((d) => [
            <span key={'n' + d.name} class="mono">
              {d.name ? d.name + '/' : t('other files')}
            </span>,
            <span key={'s' + d.name}>{bytes(d.size)}</span>,
          ])}
        </div>
      </Sizes>
      <Sizes title={t('Left over')} open={r.leftovers.length > 0}>
        <p class="dim small">
          {t(
            'Folders no project uses: what deleted projects left in people’s project folders (Collie keeps a deleted project’s files), and Collie’s own data of deleted projects and sessions. A Home agent can also make folders next to the projects. Check before you delete.',
          )}
        </p>
        {r.leftovers.length === 0 && <p class="dim small">{t('Nothing left over.')}</p>}
        {r.leftovers.map((l) => (
          <div key={l.path} class="row gap list-row small">
            <span class="grow">
              <span class="mono">{l.path}</span>
              <div class="dim">
                {l.kind === 'project' ? t('not a project (any more)') : t('Collie’s data of something deleted')} · <Ago at={l.modTime} says={(time) => t('changed {time}', { time })} />
              </div>
            </span>
            <span class="mono">{bytes(l.size)}</span>
            <button type="button" class="icon-btn" aria-label={`${t('Delete')}: ${l.path}`} disabled={!!busy} onClick={() => onDelete(l)}>
              {busy === l.path ? <Spinner size={12} /> : <ITrash size={14} />}
            </button>
          </div>
        ))}
      </Sizes>
    </>
  )
}
