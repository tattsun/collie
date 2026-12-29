// Settings → Containers and storage, the admins': what runs now and how much
// of it there may be, the images it runs in, the disks and what is deleted
// from them by itself, and how busy the server is. What takes the server work
// to say (each container's use, what takes the space) is asked for once its
// row is opened. The desktop app has no containers and no metrics.
import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { type ServerSaving, type ServerSettings, useServerSettings } from '../serverSave'
import { hasDraft } from '../settingsDrafts'
import { type Choice, useChosen } from '../settingsSave'
import { desktop, metricsPublic, opsStatus, projects, sandbox, toast, toastError } from '../store'
import type { DiskUsage } from '../types'
import { cls } from '../util'
import { Spinner } from './icons'
import { AgentImages } from './Images'
import { bytes, DiskBar } from './Ops'
import { limitsIn, LimitsForm, limitsText, Unenforced } from './ProjectRuns'
import { ChoiceSave, Needs, SettingBlock, SettingFailed, SettingLink, SettingRow, SettingWay } from './SettingRow'
import { askStorage, StorageUse } from './StorageUse'
import { ContainerUsage, Toggle } from './ui'

export function ResourcesTopic() {
  const server = useServerSettings()
  const now = useNow()
  return (
    <>
      {!desktop.value && sandbox.value.available && (
        <>
          <ServerContainers server={server} running={now?.containers} />
          <AgentImages />
        </>
      )}
      <ServerDisks />
      <CleanUp server={server} />
      {!desktop.value && <ServerMetrics server={server} now={now} />}
    </>
  )
}

/** What is in a row about the server's settings, once they are read. */
const read = (server: ServerSaving, f: (s: ServerSettings) => ComponentChildren) => () => (server.now ? f(server.now) : server.failed ? <SettingFailed onRetry={server.load}>{server.failed}</SettingFailed> : <Spinner />)

// ---------------------------------------------------------------- how busy the server is

interface Now {
  cpu?: number | null
  /** of all there is, in % */
  mem?: number | null
  containers?: number | null
}

/** The latest of what the server records of itself anyway, twice a minute. */
function useNow(): Now | null {
  const [now, setNow] = useState<Now | null>(null)
  useEffect(() => {
    if (desktop.value) return
    const load = () => {
      if (document.hidden) return
      api<{ now?: Record<string, number | null>; host?: { mem?: number } }>('GET', '/api/metrics?range=now')
        .then(({ now: n, host }) => n && setNow({ cpu: n.cpu, mem: n.mem && host?.mem ? (n.mem / host.mem) * 100 : null, containers: n.containers }))
        .catch(() => {}) // (the rows go without; the metrics' own screen says why)
    }
    load()
    const timer = setInterval(load, 30_000)
    return () => clearInterval(timer)
  }, [])
  return now
}

function ServerMetrics({ server, now }: { server: ServerSaving; now: Now | null }) {
  const pct = (v?: number | null) => (typeof v === 'number' ? `${Math.round(v)}%` : '')
  const said = [now && pct(now.cpu) && t('CPU {pct}', { pct: pct(now.cpu) }), now && pct(now.mem) && t('memory {pct}', { pct: pct(now.mem) })].filter(Boolean).join(' · ')
  return (
    <SettingBlock title={t('Metrics')}>
      <SettingLink at="metrics" name={t('Server metrics')} sub={t('Now and over time')} value={said} href="#/metrics" />
      <SettingRow at="metrics-public" name={t('Let everyone see the server’s metrics')} value={metricsPublic.value ? t('On') : t('Off')} unsaved={hasDraft(PUBLIC)}>
        {read(server, () => (
          <WhoSees server={server} />
        ))}
      </SettingRow>
    </SettingBlock>
  )
}

const PUBLIC = 'resources/metrics-public'

function WhoSees({ server }: { server: ServerSaving }) {
  const c = useChosen(PUBLIC, metricsPublic.value, {
    less: (v) => !v,
    put: async (v, was) => {
      const came = await server.save({ metricsPublic: v }, { metricsPublic: was })
      if (came === 'saved') metricsPublic.value = v
      return came
    },
  })
  return (
    <>
      <Toggle
        checked={c.value}
        disabled={c.busy}
        onChange={c.pick}
        label={t('Let everyone see the server’s metrics')}
        hint={t('They see how loaded the server is and how much Collie is used (Server metrics, in the account menu or under More), but not who is using it, the processes or the disks’ paths.')}
      />
      <ChoiceSave c={c} now={metricsPublic.value ? t('On') : t('Off')} />
    </>
  )
}

// ---------------------------------------------------------------- containers

const LIMITS = 'resources/limits'
const MOST = 'resources/most'

function ServerContainers({ server, running }: { server: ServerSaving; running?: number | null }) {
  const s = server.now
  const usual = s && { memory: s.containerMemory || s.serverLimits?.memory, cpus: s.containerCpus || s.serverLimits?.cpus, pids: s.containerPids || s.serverLimits?.pids }
  return (
    <SettingBlock title={t('Containers')}>
      <SettingRow at="containers" name={t('Everyone’s containers')} sub={t('What runs now, and stopping it')} value={typeof running === 'number' ? t('{n} running', { n: running }) : ''}>
        {(open) => <RunningContainers open={open} />}
      </SettingRow>
      <SettingRow at="container-limit" name={t('Running containers per person')} value={s && mostName(s.maxContainers)} unsaved={hasDraft(MOST)}>
        {read(server, (x) => (
          <Most server={server} most={x.maxContainers} />
        ))}
      </SettingRow>
      {/* (All three under the name, where there is room for them on a phone.) */}
      <SettingRow at="default-limits" name={t('Default limits per container')} sub={usual ? limitsIn(usual) : t('Memory, CPUs and processes')} value={!sandbox.value.limits && <Needs>{t('not enforced')}</Needs>} unsaved={hasDraft(LIMITS)}>
        {read(server, (x) => (
          <Usual server={server} s={x} />
        ))}
      </SettingRow>
    </SettingBlock>
  )
}

interface Container {
  projectId: string
  userId: string
  project: string
  user: string
  running: boolean
  outdated?: boolean
  mem?: string
  cpu?: string
  pids?: string
  limitsEnforced?: boolean
}

/** Asked for each time its row is opened: the server looks into every one that runs. */
function RunningContainers({ open }: { open: boolean }) {
  const [list, setList] = useState<Container[] | null>(null)
  const [failed, setFailed] = useState('')
  const [busy, setBusy] = useState('')
  const load = async (what = 'load') => {
    setBusy(what)
    try {
      const { containers } = await api<{ containers: Container[] }>('GET', '/api/admin/containers')
      setList(containers.sort((a, b) => a.project.localeCompare(b.project) || a.user.localeCompare(b.user)))
      setFailed('')
    } catch (e) {
      setFailed(ts(String((e as Error).message || e)))
    }
    setBusy('')
  }
  useEffect(() => void (open && load()), [open])
  const kill = async (c: Container) => {
    if (!confirm(t("Kill {user}'s container for {project}?", { user: c.user, project: c.project }))) return
    setBusy(c.projectId + c.userId)
    try {
      await api('POST', '/api/admin/containers/kill', { projectId: c.projectId, userId: c.userId })
      toast(t('Killed'))
    } catch (e) {
      toastError(e)
    }
    await load(c.projectId + c.userId)
  }
  if (failed) return <SettingFailed onRetry={() => void load()}>{failed}</SettingFailed>
  if (!list) return <Spinner />
  return (
    <>
      {list.length === 0 && <p class="dim small">{t('No containers.')}</p>}
      {list.length > 0 && (
        <div>
          {list.map((c) => (
            <div key={c.projectId + c.userId} class="row gap list-row">
              <span class={cls('dot', c.running ? 'running' : 'stopped')} />
              <span class="grow small">
                <b>{c.project || c.projectId}</b> · {c.user}
                {c.running ? (
                  <span>
                    {' · '}
                    <ContainerUsage mem={c.mem} cpu={c.cpu} pids={c.pids} limited={c.limitsEnforced} />
                    {c.limitsEnforced === false && <span class="warn">{' · ' + t('limits NOT enforced')}</span>}
                    {c.outdated && <span class="dim">{' · ' + t('waiting to restart')}</span>}
                  </span>
                ) : (
                  <span class="dim"> · {t('stopped')}</span>
                )}
              </span>
              {c.running && (
                <button type="button" class="btn small danger" aria-label={`${t('Kill')}: ${c.project} · ${c.user}`} disabled={!!busy} onClick={() => void kill(c)}>
                  {busy === c.projectId + c.userId && <Spinner size={12} />} {t('Kill')}
                </button>
              )}
            </div>
          ))}
        </div>
      )}
      <SettingWay busy={busy === 'load'} disabled={!!busy} label={t('Refresh')} hint={t('Every (project, user) pair has its own container. Admins see usage, not content.')} onClick={() => void load()} />
    </>
  )
}

const mostName = (n: number) => (n ? String(n) : t('No limit'))

/** A few numbers, with the one that is set among them. */
const numbers = (usual: number[], set: number) => [...new Set([...usual, set])].filter((n) => n > 0).sort((a, b) => a - b)

function Most({ server, most }: { server: ServerSaving; most: number }) {
  const c = useChosen(MOST, most, {
    less: (v) => v > 0 && (!most || v < most),
    put: (v, was) => server.save({ maxContainers: v }, { maxContainers: was }),
  })
  return (
    <>
      <Pick label={t('Running containers per person')} c={c} name={mostName} list={[0, ...numbers([1, 2, 3, 4, 5, 8], c.value)]} />
      <p class="dim small">{t('Each project someone works in runs a container of theirs. Over the limit, starting another one asks them to stop one first; their Home doesn’t count. Idle containers stop by themselves after 30 minutes.')}</p>
      <ChoiceSave c={c} now={mostName(most)} />
    </>
  )
}

function Pick({ label, c, list, name }: { label: string; c: Choice<number>; list: number[]; name: (n: number) => string }) {
  return (
    <select class="select" aria-label={label} value={String(c.value)} disabled={c.busy} onChange={(e) => c.pick(Number((e.target as HTMLSelectElement).value))}>
      {list.map((n) => (
        <option key={n} value={String(n)}>
          {name(n)}
        </option>
      ))}
    </select>
  )
}

/** 15.6 GB: bytes in GiB, as limits such as 8g count them. */
const gib = (n: number) => `${(n / 2 ** 30).toFixed(1)} GB`

/** The limits of the containers of projects that have none of their own, in
 *  place of the server's flags, and which of mine to see have their own. */
function Usual({ server, s }: { server: ServerSaving; s: ServerSettings }) {
  const [busy, setBusy] = useState(false)
  const own = projects.value.filter((p) => p.runtime === 'container' && (p.memory || p.cpus || p.pids)).sort((a, b) => a.name.localeCompare(b.name))
  return (
    <>
      <LimitsForm
        at={LIMITS}
        saved={{ memory: s.containerMemory, cpus: s.containerCpus, pids: s.containerPids }}
        usual={s.serverLimits || {}}
        busy={busy}
        save={async (now, was) => {
          // (Under the names the server has for them.)
          const named = (l: typeof now): Partial<ServerSettings> => ({ ...('memory' in l && { containerMemory: l.memory }), ...('cpus' in l && { containerCpus: l.cpus }), ...('pids' in l && { containerPids: l.pids }) })
          setBusy(true)
          const came = await server.save(named(now), named(was), t('Saved — each container applies it when it next restarts'))
          setBusy(false)
          return came
        }}
      >
        <p class="dim small">
          {t('For projects without limits of their own in their Settings, everyone’s Home included. An empty field uses the server’s default, shown in grey.')}{' '}
          {s.machine && (s.machine.memory > 0 ? t('This server has {memory} of memory and {cpus} CPUs.', { memory: gib(s.machine.memory), cpus: s.machine.cpus }) : t('This server has {cpus} CPUs.', { cpus: s.machine.cpus })) + ' '}
          {t('Each container applies a change at its next restart: once nothing is at work in it, or when someone presses Restart now in the project.')}
        </p>
        {!sandbox.value.limits && <Unenforced />}
      </LimitsForm>
      {own.length > 0 && (
        <>
          <p class="small">{t('Of the projects you see, these have limits of their own:')}</p>
          <div class="sb-rows">
            {own.map((p) => (
              <SettingLink key={p.id} name={p.name} value={limitsText(p)} href={`#/p/${p.id}/settings?at=limits`} />
            ))}
          </div>
        </>
      )}
    </>
  )
}

// ---------------------------------------------------------------- the disks

/** The one with the least room, as its row says it. */
function room(disks: DiskUsage[]): ComponentChildren {
  const d = disks.filter((x) => !x.error).sort((a, b) => b.pct - a.pct)[0]
  if (!d) return ''
  if (d.level !== 'ok') return <Needs>{t('{pct}% full', { pct: Math.round(d.pct) })}</Needs>
  return bytes(d.free)
}

function ServerDisks() {
  const disks = opsStatus.value.disks || []
  return (
    <SettingBlock title={t('Disks')}>
      <SettingRow at="disks" name={t('Free space')} value={room(disks)}>
        {(open) => <Space open={open} disks={disks} />}
      </SettingRow>
      <SettingRow at="disk-usage" name={t('What takes the space')} sub={t('By project, person and session, and what is left over')}>
        {(open) => <StorageUse open={open} />}
      </SettingRow>
    </SettingBlock>
  )
}

function Space({ open, disks }: { open: boolean; disks: DiskUsage[] }) {
  // (What the row says may be some minutes old.)
  useEffect(() => void (open && askStorage().catch(toastError)), [open])
  return (
    <>
      {disks.map((d) => (
        <DiskBar key={d.paths[0]} d={d} />
      ))}
      <p class="dim small">{t('Admins are warned at 85% full. At 95%, new sessions and containers don’t start until space is freed.')}</p>
    </>
  )
}

// ---------------------------------------------------------------- what is deleted by itself

const RUNS = 'resources/keep-runs'
const ARCHIVED = 'resources/archive-days'
const runsName = (n: number) => (n ? String(n) : t('All'))
const daysName = (n: number) => (n ? t('after {n} days', { n }) : t('Never'))
/** Of two numbers, of which 0 is without end: b keeps more than a. */
const keepsMore = (a: number, b: number) => a !== 0 && (b === 0 || b > a)

function CleanUp({ server }: { server: ServerSaving }) {
  const s = server.now
  return (
    <SettingBlock at="clean-up" title={t('Clean-up')}>
      <SettingRow name={t('Sessions kept per schedule')} sub={t('Of its latest runs')} value={s && runsName(s.keepScheduleRuns)} unsaved={hasDraft(RUNS)}>
        {read(server, (x) => (
          <KeepRuns server={server} runs={x.keepScheduleRuns} />
        ))}
      </SettingRow>
      <SettingRow name={t('Delete archived sessions')} value={s && daysName(s.archiveDays)} unsaved={hasDraft(ARCHIVED)}>
        {read(server, (x) => (
          <ArchiveDays server={server} days={x.archiveDays} />
        ))}
      </SettingRow>
    </SettingBlock>
  )
}

// (What keeps more is saved as it is chosen; what deletes more takes Save.)
function KeepRuns({ server, runs }: { server: ServerSaving; runs: number }) {
  const c = useChosen(RUNS, runs, {
    less: (v) => keepsMore(runs, v),
    put: (v, was) => server.save({ keepScheduleRuns: v }, { keepScheduleRuns: was }),
  })
  return (
    <>
      <Pick label={t('Sessions kept per schedule')} c={c} name={runsName} list={[...numbers([3, 5, 10, 20, 50, 100], c.value), 0]} />
      <p class="dim small">{t('Older runs’ sessions are deleted with their worktrees, except sessions someone continued, sessions still at work and worktrees with uncommitted changes.')}</p>
      <ChoiceSave c={c} now={runsName(runs)} />
    </>
  )
}

function ArchiveDays({ server, days }: { server: ServerSaving; days: number }) {
  const c = useChosen(ARCHIVED, days, {
    less: (v) => keepsMore(days, v),
    put: (v, was) => server.save({ archiveDays: v }, { archiveDays: was }),
  })
  return (
    <>
      <Pick label={t('Delete archived sessions')} c={c} name={daysName} list={[0, ...numbers([7, 30, 90, 180, 365], c.value)]} />
      <p class="dim small">{t('Counted from a session’s last activity. Worktrees with uncommitted changes are kept. A branch is deleted only when the default branch has all its commits.')}</p>
      <ChoiceSave c={c} now={daysName(days)} />
    </>
  )
}
