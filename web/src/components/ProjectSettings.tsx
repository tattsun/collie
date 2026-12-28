import { useEffect, useState } from 'preact/hooks'
import type { ContainerInfo, Project } from '../types'
import { api } from '../api'
import { issues, mayStopAll, me, projectManager, projectSandbox, sessions, toast, toastError } from '../store'
import { useRuntime } from '../runtime'
import { ProjectClaudeAccount } from './ClaudeAccounts'
import { ProjectGitHub } from './GitHub'
import { NetworkSettings } from './NetworkSettings'
import { PaddockCard } from './Paddocks'
import { EnvEditor } from './Editors'
import { EffectivePlugins, PluginsEditor } from './Plugins'
import { ImageLog, ProjectImage, customImageState, projectImage } from './Images'
import { PendingBanner } from './Pending'
import { ProjectCheck } from './Checks'
import { hasIssues } from './Issues'
import { HomeAnswersCard } from './HomeAnswers'
import { cls, copyText } from '../util'
import { IAlert, IBox, Spinner } from './icons'
import { Segmented, Toggle, ToSettings, rich, ContainerUsage } from './ui'
import { t } from '../i18n'

/** What a member's agents get from the project's secrets: the names only. */
function SecretNames({ p }: { p: Project }) {
  const [keys, setKeys] = useState<string[] | null>(null)
  useEffect(() => {
    api<{ keys: string[] }>('GET', `/api/projects/${p.id}/env`)
      .then((r) => setKeys(r.keys || []))
      .catch(() => setKeys(null))
  }, [p.id])
  if (!keys) return null
  return (
    <section class="card" data-at="secrets">
      <h3>{t('Project secrets')}</h3>
      {keys.length ? (
        <p class="small">
          {t('Your agents and terminals here also get these variables from the project’s secrets:')} <span class="mono">{keys.join(', ')}</span>
        </p>
      ) : (
        <p class="dim small">{t('This project has no secrets for your agents.')}</p>
      )}
      <p class="dim small">{t('Only the project’s owner sees and changes their values. They never take the place of your own Claude account.')}</p>
    </section>
  )
}

type OldMemoryFile = { name: string; size: number; text: string; truncated?: boolean }

/** What the members of a group project shared as Claude's memory before
 *  each got their own: for its owners to move what still helps into the
 *  repository's CLAUDE.md, then delete. Nothing there: nothing shown. */
function OldMemory({ p }: { p: Project }) {
  const [mem, setMem] = useState<{ files: OldMemoryFile[]; other: number } | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<{ files: OldMemoryFile[]; other: number }>('GET', `/api/projects/${p.id}/old-memory`)
      .then(setMem)
      .catch(() => setMem(null))
  }, [p.id])
  if (!mem || (mem.files.length === 0 && mem.other === 0)) return null

  const copyAll = () =>
    copyText(mem.files.map((f) => `# ${f.name}\n\n${f.text}`).join('\n\n')).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))
  const del = async () => {
    if (!confirm(t('Delete the old shared auto memory of “{name}”? This can’t be undone.', { name: p.name }))) return
    setBusy(true)
    try {
      await api('DELETE', `/api/projects/${p.id}/old-memory`)
      setMem({ files: [], other: 0 })
      toast(t('Deleted'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="card col gap" data-at="old-memory">
      <h3>{t('Old shared auto memory')}</h3>
      <p class="dim small">
        {rich(
          t('Claude’s auto memory in this project used to be shared by all members, so what one member’s agent noted about them (their accounts, how they like to work) reached everyone’s agents. Now each member has their own, and agents no longer read these notes. Move what still helps everyone into the repository’s {file}, then delete them. Only the group’s owners see this.'),
          { file: <code>CLAUDE.md</code> },
        )}
      </p>
      {mem.files.map((f) => (
        <details key={f.name}>
          <summary>
            <span class="mono">{f.name}</span>
          </summary>
          <pre class="out">{f.text}</pre>
          {f.truncated && <p class="dim small">{t('Only the start of this file is shown.')}</p>}
        </details>
      ))}
      {mem.other > 0 && <p class="dim small">{t('Other items (folders, links, or more files than shown): {n}. Deleting removes them too.', { n: mem.other })}</p>}
      <p class="dim small">{t('To have an agent do the moving, copy everything and paste it into a session.')}</p>
      <div class="row gap">
        <button class="btn small" disabled={mem.files.length === 0} onClick={copyAll}>
          {t('Copy all')}
        </button>
        <button class="btn small danger" disabled={busy} onClick={del}>
          {busy && <Spinner size={12} />} {t('Delete')}
        </button>
      </div>
    </section>
  )
}

const KEY_RE = /^[A-Z][A-Z0-9]{0,9}$/

/** The project's issue key (API in API-41): whoever manages the project
 *  changes it, which renames every issue of it at once. The server that
 *  keeps the issues answers, so it isn't under /api/projects/. */
function IssueKey({ p }: { p: Project }) {
  const manager = projectManager(p)
  const [key, setKey] = useState<string | null>(null)
  const [edit, setEdit] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<{ key: string }>('GET', `/api/issue-keys/${p.id}`)
      .then((r) => {
        setKey(r.key)
        setEdit(r.key)
      })
      .catch(() => setKey(null))
  }, [p.id])
  if (key === null) return null
  const valid = KEY_RE.test(edit)
  const save = async (e: Event) => {
    e.preventDefault()
    if (!valid || edit === key) return
    const n = issues.value.filter((x) => x.projectId === p.id).length
    if (n > 0 && !confirm(t('Rename the {n} issues of “{name}” from {old}-… to {key}-…?', { n, name: p.name, old: key, key: edit }))) return
    setBusy(true)
    try {
      const r = await api<{ key: string }>('PUT', `/api/issue-keys/${p.id}`, { key: edit })
      setKey(r.key)
      setEdit(r.key)
      toast(t('Saved'))
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="card col gap" data-at="issue-key">
      <h3>{t('Issues')}</h3>
      {manager ? (
        <form class="row gap ikey-form" onSubmit={save}>
          <label class="field">
            <span class="field-l">{t('Issue key')}</span>
            <input
              class="input mono ikey-in"
              value={edit}
              maxLength={10}
              autoCapitalize="characters"
              spellcheck={false}
              onInput={(e) => setEdit((e.target as HTMLInputElement).value.toUpperCase().replace(/[^A-Z0-9]/g, ''))}
            />
          </label>
          <button type="submit" class="btn primary small" disabled={busy || !valid || edit === key}>
            {busy && <Spinner size={12} />} {t('Save')}
          </button>
        </form>
      ) : (
        <p class="small">
          {t('Issue key')}: <span class="mono">{key}</span>
        </p>
      )}
      {manager && edit && !valid && <p class="warn small">{t('A letter first, then up to 9 letters or digits.')}</p>}
      <p class="dim small">
        {t('Its issues’ keys are this and a number ({example}). Changing it renames every issue of the project at once. Text that names the old keys stays as it was, and the old keys no longer find them.', { example: `${key}-41` })}
      </p>
    </section>
  )
}

export function ProjectSettings({ p }: { p: Project }) {
  // A project of another server goes by that server's containers.
  useRuntime(p, 5000)
  const sb = projectSandbox(p)
  const admin = !!me.value?.admin
  const manager = projectManager(p)
  const isolated = p.runtime === 'container'
  const [runtime, setRuntime] = useState<'host' | 'container'>(isolated ? 'container' : 'host')
  const [memory, setMemory] = useState(p.memory || '')
  const [cpus, setCpus] = useState(p.cpus || '')
  const [pids, setPids] = useState(p.pids ? String(p.pids) : '')
  const [nested, setNested] = useState(!!p.nested)
  const [gpu, setGpu] = useState(p.gpu || '')
  // A project of another server gets that server's GPUs.
  const gpus = (p.elsewhere && !sb.gpus ? p.elsewhere.gpus : sb.gpus) || []
  const [ctrs, setCtrs] = useState<(ContainerInfo & { userName?: string; mine?: boolean })[] | null>(null)
  const [busy, setBusy] = useState('')
  const [showLog, setShowLog] = useState(false)
  const [pluginsSaved, setPluginsSaved] = useState(0)
  const active = sessions.value.some((s) => s.projectId === p.id && (s.status === 'running' || s.status === 'waiting' || s.status === 'starting'))

  const refresh = () => {
    if (isolated) api<any[]>('GET', `/api/projects/${p.id}/container`).then(setCtrs).catch(() => {})
  }
  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, 5000)
    return () => clearInterval(timer)
  }, [p.id, isolated])

  const changed = runtime !== (isolated ? 'container' : 'host') || memory !== (p.memory || '') || cpus !== (p.cpus || '') || pids !== (p.pids ? String(p.pids) : '') || nested !== !!p.nested || gpu !== (p.gpu || '')

  const save = async () => {
    // Moving the project stops its agents now; the other settings wait
    // for each container to be free (see PendingBanner).
    const moving = runtime !== (isolated ? 'container' : 'host')
    if (moving && active && !confirm(t('Agents in this project are working. Saving restarts them in the new environment. Continue?'))) return
    setBusy('save')
    try {
      await api('PATCH', `/api/projects/${p.id}`, { runtime, memory, cpus, pids: pids ? Number(pids) : 0, nested: runtime === 'container' && nested, gpu: runtime === 'container' ? gpu : '' })
      toast(moving ? t('Saved — agents use the new settings on their next message') : t('Saved — each container applies it when it next restarts'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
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
      refresh()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const limitsUnenforced = ctrs?.some((c) => c.running && c.limitsEnforced === false)
  const custom = projectImage(p, sb)

  return (
    <div class="page-pad narrow psettings">
      <ToSettings />
      {isolated && <PendingBanner p={p} />}
      <section class="card" data-at="runtime">
        <h3>
          <IBox size={16} /> {t('Where agents run')}
        </h3>
        {admin ? (
          <>
            <Segmented<'host' | 'container'>
              value={runtime}
              onChange={setRuntime}
              options={[
                { value: 'container', label: t('Isolated container'), disabled: !sb.available },
                { value: 'host', label: t('Directly on the server') },
              ]}
            />
            <p class="dim small">
              {runtime === 'container'
                ? t('Each member’s agents and terminals run in their own rootless container for this project: only this folder is visible, with resource limits and no access to your LAN or tailnet.')
                : t('Agents run as the server user with full access to its files and network. Use only for projects you trust.')}
            </p>
            {sb.available && runtime === 'container' && !sb.limits && (
              <p class="warn small">
                <IAlert size={12} /> {t('Resource limits are not enforced on this server: Collie is not running under a systemd user session (see deploy/install.sh).')}
              </p>
            )}
            {runtime === 'container' && (
              <div class="limits" data-at="limits">
                <label class="field">
                  <span class="field-l">{t('Memory')}</span>
                  <input class="input" value={memory} placeholder={t('{value} (default)', { value: sb.memory || t('none') })} onInput={(e) => setMemory((e.target as HTMLInputElement).value)} />
                </label>
                <label class="field">
                  <span class="field-l">{t('CPUs')}</span>
                  <input class="input" value={cpus} placeholder={t('{value} (default)', { value: sb.cpus || t('none') })} inputMode="decimal" onInput={(e) => setCpus((e.target as HTMLInputElement).value)} />
                </label>
                <label class="field">
                  <span class="field-l">{t('Processes')}</span>
                  <input class="input" value={pids} placeholder={t('{value} (default)', { value: sb.pids || t('none') })} inputMode="numeric" onInput={(e) => setPids((e.target as HTMLInputElement).value)} />
                </label>
              </div>
            )}
            {runtime === 'container' && !p.home && (
              <Toggle
                at="nested"
                checked={nested}
                onChange={setNested}
                label={t('Allow containers inside (Podman)')}
                hint={t('For projects that run containers, such as a docker compose setup, or that develop container tooling such as Collie itself. The containers keep running as the server user’s ids, but can switch between their own ids and reach more of the kernel (FUSE, tun devices, nested namespaces with their own /proc). Only for projects whose agents and images you trust.')}
              />
            )}
            {runtime === 'container' && !p.home && (gpus.length > 0 || p.gpu) && (
              <label class="field" data-at="gpu">
                <span class="field-l">{t('GPU')}</span>
                <select class="select" value={gpu} onChange={(e) => setGpu((e.target as HTMLSelectElement).value)}>
                  <option value="">{t('None')}</option>
                  {[...new Set([...gpus, ...(p.gpu ? [p.gpu] : [])])].map((d) => (
                    <option key={d} value={d}>
                      {d}
                      {gpus.includes(d) ? '' : ' ' + (p.elsewhere ? t('(not on {name})', { name: p.elsewhere.name }) : t('(not on this server)'))}
                    </option>
                  ))}
                </select>
                <span class="dim small">{t('The containers get this GPU of the server’s, shared with every project that has it. Agents then reach the GPU’s kernel driver, so give it only to projects whose agents and images you trust.')}</span>
              </label>
            )}
            <div class="modal-actions">
              <button class="btn primary" disabled={!changed || !!busy} onClick={save}>
                {busy === 'save' && <Spinner size={12} />} {t('Save')}
              </button>
            </div>
          </>
        ) : (
          <p class="dim small" data-at={isolated ? 'limits' : undefined}>
            {isolated
              ? t('Isolated: your agents run in your own container for this project (limits {memory} memory, {cpus} CPUs).', { memory: p.memory || sb.memory || '—', cpus: p.cpus || sb.cpus || '—' })
              : t('Runs directly on the server.')}{' '}
            {isolated && p.nested && t('Podman works inside the containers.') + ' '}
            {isolated && p.gpu && t('The containers get the GPU {gpu}.', { gpu: p.gpu }) + ' '}
            {t('Admins manage this setting.')}
          </p>
        )}
      </section>

      <PaddockCard p={p} />
      {isolated && <NetworkSettings p={p} manager={manager} active={active} />}

      {isolated && !p.home && <ProjectImage p={p} />}

      <ProjectCheck p={p} />

      {isolated && (
        <section class="card" data-at="containers">
          <h3>{t('Containers')}</h3>
          {!ctrs && <Spinner />}
          {ctrs && ctrs.length === 0 && <p class="dim small">{t('None yet — they start with the first agent or terminal.')}</p>}
          {ctrs?.map((c) => (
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
          {limitsUnenforced && <p class="warn small">{t('Limits are configured but not enforced on this host.')}</p>}
          <div class="row gap wrap">
            <span class="dim small grow">
              {t('Image: {status}', {
                status: custom
                  ? `${custom.name} · ${customImageState(custom).label}`
                  : sb.building
                    ? t('building…')
                    : sb.error
                      ? t('build failed')
                      : sb.ready
                        ? t('ready')
                        : t('built on first use'),
              })}
              {admin && custom && (
                <>
                  {' '}
                  <a href="#/admin/containers">{t('details')}</a>
                </>
              )}
              {admin && !custom && (
                <>
                  {' '}
                  <button class="link-btn" onClick={() => setShowLog(true)}>
                    {t('details')}
                  </button>
                </>
              )}
            </span>
          </div>
          <div class="ask-actions">
            <button class="btn" disabled={!!busy} onClick={() => stop(false)}>
              {busy === 'stop' && <Spinner size={12} />} {all ? t('Stop everything') : t('Stop mine')}
            </button>
            <button class="btn danger" disabled={!!busy} onClick={() => stop(true)}>
              {busy === 'kill' && <Spinner size={12} />} {all ? t('Kill now') : t('Kill mine now')}
            </button>
          </div>
          {!all && <p class="dim small">{t('These stop your own agents, shells and container. The project’s owner or an admin can stop everyone’s.')}</p>}
          <p class="dim small">{t('Containers also stop by themselves when nothing has used them for a while.')}</p>
        </section>
      )}

      <ProjectClaudeAccount projectId={p.id} />

      <ProjectGitHub projectId={p.id} isolated={isolated} paddock={p.elsewhere ? '' : p.paddock || ''} />

      {!manager && <SecretNames p={p} />}

      {manager && (
        <section class="card" data-at="secrets">
          <h3>{t('Project secrets')}</h3>
          <p class="dim small">
            {rich(
              p.ownerGroup
                ? t('KEY=VALUE lines exported in this project’s containers (for every member) — e.g. {code} scoped to this repository. Other members see their names, not their values.')
                : isolated
                  ? t('KEY=VALUE lines exported in this project’s containers — e.g. {code} scoped to this repository.')
                  : t('KEY=VALUE lines exported to this project’s agents, shells and clones on the server — e.g. {code} scoped to this repository.'),
              { code: <code>GH_TOKEN</code> },
            )}
          </p>
          <p class="dim small">{t('They can’t set what decides an agent’s account or traffic or what it runs (ANTHROPIC_*, CLAUDE_*, OPENAI_*, CODEX_*, proxies, certificates, NODE_OPTIONS, LD_*, PATH, git’s ssh and config…): each member’s own account settings win.')}</p>
          <EnvEditor url={`/api/projects/${p.id}/env`} placeholder={'GH_TOKEN=github_pat_…'} note={t('Saved — applies to agents and shells started from now on')} everyone={!!p.ownerGroup} />
        </section>
      )}

      {manager && p.ownerGroup && <OldMemory p={p} />}

      {isolated && (
        <section class="card col gap" data-at="plugins">
          <h3>{t('Plugins')}</h3>
          <p class="dim small">
            {rich(
              p.ownerGroup
                ? t('Claude Code plugins installed for every member’s agents in this project. Plugins enabled in the repository’s {file} are installed too.')
                : t('Claude Code plugins installed for your agents in this project. Plugins enabled in the repository’s {file} are installed too.'),
              { file: <code>.claude/settings.json</code> },
            )}
          </p>
          <PluginsEditor url={`/api/projects/${p.id}/plugins`} readOnlyNote={t('Group owners can change these.')} onSaved={() => setPluginsSaved((n) => n + 1)} />
          <div class="group-h">{t('What your agents get here')}</div>
          <EffectivePlugins projectId={p.id} reload={pluginsSaved} />
          <p class="dim small">{t('Installed into your container before Claude starts; changes apply to agents started from now on.')}</p>
        </section>
      )}

      {isolated && (
        <section class="card" data-at="skills">
          <h3>{t('Skills & MCP')}</h3>
          <p class="dim small">
            {rich(
              admin
                ? t('Agents get the global profile (Settings → Skills, MCP and plugins → Global skills & MCP) plus your own ({link}), and whatever the repository itself contains ({dir}, {mcp}, {agents}).')
                : t('Agents get the global profile plus your own ({link}), and whatever the repository itself contains ({dir}, {mcp}, {agents}).'),
              {
                link: <a href="#/account/profile">{t('My skills & MCP')}</a>,
                dir: <code>.claude/</code>,
                mcp: <code>.mcp.json</code>,
                agents: <code>AGENTS.md</code>,
              },
            )}
          </p>
        </section>
      )}
      {hasIssues(p) && <IssueKey p={p} />}
      {!p.home && <HomeAnswersCard project={p} />}
      {showLog && <ImageLog onClose={() => setShowLog(false)} />}
    </div>
  )
}
