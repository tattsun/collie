// On a project's Settings, what is in the rows of where its agents run
// (ProjectSettings.tsx): in a container or on the server, what the containers
// may take and do, and what runs now. What lets agents do less is saved as
// it is tapped; what lets them do more takes Save, and the questions and the
// passkey check that go with it (projectSave.ts, and the server's own).
import type { ComponentChildren } from 'preact'
import { useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { RESTARTS, useChoice, useProjectSave, WORKING } from '../projectSave'
import { draftOver } from '../settingsDrafts'
import type { Choice, Saved } from '../settingsSave'
import { mayStopAll, me, projectSandbox, runtimeKnown, toast, toastError } from '../store'
import type { ContainerInfo, Project } from '../types'
import { cls } from '../util'
import { IAlert, Spinner } from './icons'
import { customImageState, ImageLog, projectImage } from './Images'
import { ChangedElsewhere, ChoiceSave, SaveBar } from './SettingRow'
import { ContainerUsage, Segmented, Toggle } from './ui'

export const runsText = (p: Project) => (p.runtime === 'container' ? t('Isolated container') : t('Directly on the server'))

export function RunsWhere({ p, active }: { p: Project; active: boolean }) {
  const sb = projectSandbox(p)
  const c = useChoice(p, 'runtime', p.runtime === 'container' ? 'container' : 'host', {
    less: (v) => v === 'container',
    ask: active ? WORKING() : undefined,
    said: t('Saved — agents use the new settings on their next message'),
  })
  return (
    <>
      <Segmented<'host' | 'container'>
        value={c.value}
        onChange={c.pick}
        options={[
          { value: 'container', label: t('Isolated container'), disabled: !sb.available },
          // (The server refuses it for these.)
          { value: 'host', label: t('Directly on the server'), disabled: c.value !== 'host' && (!!p.ownerGroup || !!p.paddock) },
        ]}
      />
      <p class="dim small">
        {c.value === 'container'
          ? t('Each member’s agents and terminals run in their own rootless container for this project: only this folder is visible, with resource limits and no access to your LAN or tailnet.')
          : t('Agents run as the server user with full access to its files and network. Use only for projects you trust.')}
      </p>
      {!sb.available && <p class="dim small">{t('Needs podman on the server.')}</p>}
      {c.value === 'container' && (p.ownerGroup || p.paddock) && <p class="dim small">{p.ownerGroup ? t('A group’s projects always run in containers.') : t('Projects in a paddock always run in containers.')}</p>}
      {sb.available && c.value === 'container' && sb.limits === false && <Unenforced />}
      <ChoiceSave c={c} now={runsText(p)} />
    </>
  )
}

export const Unenforced = () => (
  <p class="warn small">
    <IAlert size={12} /> {t('Resource limits are not enforced on this server: Collie is not running under a systemd user session (see deploy/install.sh).')}
  </p>
)

/** A memory limit ("6144m", "1.5g") as it is read: 6 GB, 1.5 GB. */
function memoryText(limit: string | undefined): string {
  const m = /^(\d+(?:\.\d+)?)([kmg]?)$/i.exec(limit || '')
  if (!m) return limit || ''
  const mb = Number(m[1]) * { g: 1024, m: 1, k: 1 / 1024, '': 1 / 1048576 }[m[2].toLowerCase()]!
  return mb >= 1024 ? `${Math.round((mb / 1024) * 10) / 10} GB` : `${Math.round(mb)} MB`
}

/** Memory, CPUs and processes a container may take ('', 0 or none: as is usual). */
export interface LimitsSet {
  memory?: string
  cpus?: string
  pids?: number
}

/** Limits as a row says them. */
export const limitsIn = (l: LimitsSet) =>
  [memoryText(l.memory), l.cpus && l.cpus !== '0' && t('{n} CPUs', { n: l.cpus }), l.pids && t('{n} procs', { n: l.pids })].filter(Boolean).join(' · ') || t('No limits')

/** What a container of the project may take, with what is as for the others:
 *  nothing, while the server running it hasn't said what that is. */
export function limitsText(p: Project): string | undefined {
  if (!(p.memory || p.cpus || p.pids) && !runtimeKnown(p)) return
  const sb = projectSandbox(p)
  return limitsIn({ memory: p.memory || sb.memory, cpus: p.cpus || sb.cpus, pids: p.pids })
}

export function Limits({ p }: { p: Project }) {
  const sb = projectSandbox(p)
  const { busy, save } = useProjectSave(p)
  return (
    <LimitsForm at={`projects/${p.id}`} saved={p} usual={sb} busy={busy} save={(now, was) => save(now, was, RESTARTS())}>
      <p class="dim small">{t('For each member’s container here. Empty: as for the others.')}</p>
      {sb.limits === false && <Unenforced />}
    </LimitsForm>
  )
}

const FIELDS = ['memory', 'cpus', 'pids'] as const
/** The limits, of which only what was typed is saved. at: the key of their drafts. */
export function LimitsForm({ at, saved, usual, busy, save, children }: { at: string; saved: LimitsSet; usual: LimitsSet; busy: boolean; save: (now: LimitsSet, was: LimitsSet) => Promise<Saved>; children: ComponentChildren }) {
  const now = { memory: saved.memory || '', cpus: saved.cpus || '', pids: saved.pids ? String(saved.pids) : '' }
  const d = { memory: draftOver(`${at}/memory`, now.memory), cpus: draftOver(`${at}/cpus`, now.cpus), pids: draftOver(`${at}/pids`, now.pids) }
  const name = { memory: t('Memory'), cpus: t('CPUs'), pids: t('Processes') }
  const typed = FIELDS.filter((k) => d[k].dirty)
  const changed = FIELDS.filter((k) => d[k].changed)
  const put = async (over: boolean) => {
    const as = (of: (k: (typeof FIELDS)[number]) => string): LimitsSet => Object.fromEntries(typed.map((k) => [k, k === 'pids' ? Number(of(k)) || 0 : of(k).trim()]))
    const v = Object.fromEntries(typed.map((k) => [k, d[k].value]))
    if ((await save(as((k) => d[k].value), as((k) => (over ? now[k] : d[k].was)))) === 'saved') for (const k of typed) d[k].done(v[k], v[k].trim())
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (typed.length) void put(false)
      }}
    >
      <div class="limits">
        {FIELDS.map((k) => (
          <label key={k} class="field">
            <span class="field-l">{name[k]}</span>
            <input
              class="input"
              value={d[k].value}
              placeholder={t('{value} (default)', { value: (usual[k] !== '0' && usual[k]) || t('none') })}
              inputMode={k === 'cpus' ? 'decimal' : k === 'pids' ? 'numeric' : undefined}
              autocomplete="off"
              autocapitalize="off"
              spellcheck={false}
              onInput={(e) => {
                const v = (e.target as HTMLInputElement).value
                d[k].set(k === 'pids' ? v.replace(/\D/g, '') : v)
              }}
            />
          </label>
        ))}
      </div>
      {children}
      {changed.length && !busy ? (
        <ChangedElsewhere now={changed.map((k) => `${name[k]}: ${now[k] || t('Default')}`).join('\n')} busy={busy} onTake={() => changed.forEach((k) => d[k].drop())} onSave={() => void put(true)} />
      ) : (
        <SaveBar dirty={typed.length > 0} busy={busy} onDrop={() => FIELDS.forEach((k) => d[k].drop())} />
      )}
    </form>
  )
}

export const nestedText = (p: Project) => (p.nested ? t('On') : t('Off'))

export function Nested({ p }: { p: Project }) {
  const c = useChoice(p, 'nested', !!p.nested, { less: (v) => !v, said: RESTARTS() })
  return (
    <>
      <Toggle
        checked={c.value}
        onChange={c.pick}
        label={t('Allow containers inside (Podman)')}
        hint={t('For projects that run containers, such as a docker compose setup, or that develop container tooling such as Collie itself. The containers keep running as the server user’s ids, but can switch between their own ids and reach more of the kernel (FUSE, tun devices, nested namespaces with their own /proc). Only for projects whose agents and images you trust.')}
      />
      <ChoiceSave c={c} now={nestedText(p)} />
    </>
  )
}

/** The GPUs of the server the project runs on. */
export function gpusOf(p: Project): string[] {
  const sb = projectSandbox(p)
  return (p.elsewhere && !sb.gpus ? p.elsewhere.gpus : sb.gpus) || []
}

export function Gpu({ p }: { p: Project }) {
  const c = useChoice(p, 'gpu', p.gpu || '', { less: (v) => !v, said: RESTARTS() })
  return (
    <GpuChoice c={c} label={t('GPU')} saved={p.gpu} gpus={gpusOf(p)} where={p.elsewhere?.name}>
      <p class="dim small">{t('The containers get this GPU of the server’s, shared with every project that has it. Agents then reach the GPU’s kernel driver, so give it only to projects whose agents and images you trust.')}</p>
    </GpuChoice>
  )
}

/** One of the GPUs to choose from, the one that is saved, or none. there:
 *  those the server has, when not all of them can be chosen; where: another
 *  server's name; children: what there is to say of it. */
export function GpuChoice({ c, label, saved, gpus, there = gpus, where, children }: { c: Choice<string>; label: string; saved?: string; gpus: string[]; there?: string[]; where?: string; children: ComponentChildren }) {
  return (
    <>
      <select class="select" value={c.value} aria-label={label} onChange={(e) => c.pick((e.target as HTMLSelectElement).value)}>
        <option value="">{t('None')}</option>
        {[...new Set([...gpus, ...(saved ? [saved] : [])])].map((d) => (
          <option key={d} value={d}>
            {d}
            {there.includes(d) ? '' : ' ' + (where ? t('(not on {name})', { name: where }) : t('(not on this server)'))}
          </option>
        ))}
      </select>
      {children}
      <ChoiceSave c={c} now={saved || t('None')} />
    </>
  )
}

export type ProjectContainer = ContainerInfo & { userName?: string; mine?: boolean }

/** What runs for the project now, and stopping it. reload: asks again. */
export function Containers({ p, list, reload }: { p: Project; list: ProjectContainer[] | null; reload: () => void }) {
  const [busy, setBusy] = useState('')
  const [showLog, setShowLog] = useState(false)
  const sb = projectSandbox(p)
  const admin = !!me.value?.admin
  const custom = projectImage(p, sb)
  // A member stops only their own container; whoever manages the project
  // (or an admin), everyone's.
  const all = mayStopAll(p)
  const stop = async (kill: boolean) => {
    const q = all
      ? t('Kill everything running in “{name}” right now (all members)?\n\nAgents and shells are terminated immediately. Conversations can be resumed afterwards.', { name: p.name })
      : t('Kill everything running in your container for “{name}” right now?\n\nYour agents and shells are terminated immediately. Conversations can be resumed afterwards.', { name: p.name })
    if (kill && !confirm(q)) return
    setBusy(kill ? 'kill' : 'stop')
    try {
      await api('POST', `/api/projects/${p.id}/stop`, all ? { kill } : { kill, user: me.value?.id })
      toast(kill ? t('Killed') : t('Stopped'))
      reload()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return (
    <>
      {!list && <Spinner />}
      {list?.length === 0 && <p class="dim small">{t('None yet — they start with the first agent or terminal.')}</p>}
      {!!list?.length && (
        <div>
          {list.map((c) => (
            <div key={c.userId} class="row gap list-row">
              <span class={cls('dot', c.running ? 'running' : 'stopped')} />
              <span class="grow small">
                {c.mine ? t('You') : c.userName}
                {c.running ? (
                  <>
                    {' · '}
                    <ContainerUsage mem={c.mem} cpu={c.cpu} pids={c.pids} limited={c.limitsEnforced} />
                    {c.outdated && <span class="warn">{' · ' + t('waiting to restart')}</span>}
                  </>
                ) : (
                  <span class="dim"> · {t('stopped')}</span>
                )}
              </span>
            </div>
          ))}
        </div>
      )}
      {list?.some((c) => c.running && c.limitsEnforced === false) && <p class="warn small">{t('Limits are configured but not enforced on this host.')}</p>}
      <p class="dim small">
        {t('Image: {status}', {
          status: custom ? `${custom.name} · ${customImageState(custom).label}` : sb.building ? t('building…') : sb.error ? t('build failed') : sb.ready ? t('ready') : t('built on first use'),
        })}{' '}
        {admin &&
          (custom ? (
            <a href="#/settings/resources?at=agent-images">{t('details')}</a>
          ) : (
            <button type="button" class="link-btn" onClick={() => setShowLog(true)}>
              {t('details')}
            </button>
          ))}
      </p>
      <div class="ask-actions">
        <button type="button" class="btn" disabled={!!busy} onClick={() => stop(false)}>
          {busy === 'stop' && <Spinner size={12} />} {all ? t('Stop everything') : t('Stop mine')}
        </button>
        <button type="button" class="btn danger" disabled={!!busy} onClick={() => stop(true)}>
          {busy === 'kill' && <Spinner size={12} />} {all ? t('Kill now') : t('Kill mine now')}
        </button>
      </div>
      {!all && <p class="dim small">{t('These stop your own agents, shells and container. The project’s owner or an admin can stop everyone’s.')}</p>}
      <p class="dim small">{t('Containers also stop by themselves when nothing has used them for a while.')}</p>
      {showLog && <ImageLog onClose={() => setShowLog(false)} />}
    </>
  )
}
