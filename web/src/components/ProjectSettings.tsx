// A project's Settings: all that is set for it, on one page, each in a row
// of its own that says what it is set to and is saved by itself. The rows are
// those of Settings' topics (SettingRow.tsx), which lead here for a project.
// What one may not change is said, and not offered; the server decides.
import { useEffect, useRef, useState } from 'preact/hooks'
import type { EffectivePlugin, Project } from '../types'
import { api, ApiError } from '../api'
import { projectSessions } from '../archived'
import { accountIn } from '../claudeAccount'
import { t } from '../i18n'
import { draftKey } from '../projectSave'
import { loadRuntime, useRuntime } from '../runtime'
import { draftOver, dropDrafts, hasDraft } from '../settingsDrafts'
import { answerRules, back, claudeMissing, issues, me, paddockById, projectManager, projectSandbox, sandbox, sessions, toast, toastError } from '../store'
import { copyText } from '../util'
import { askMyClaude, myClaude } from '../myClaude'
import { ProjectCheck } from './Checks'
import { claudeText, ProjectClaudeAccount, useClaudeUse } from './ClaudeAccounts'
import { EnvEditor } from './Editors'
import { askMyGitHub, gitHubLevels, gitHubText, isToken, myGitHub, ProjectGitHub, useGitHubUse } from './GitHub'
import { AnswerRules, AnswersLead, askAnswerRules, rulesFor, rulesText, rulesUnsaved } from './HomeAnswers'
import { ProjectImage, projectImageText } from './Images'
import { Spinner } from './icons'
import { hasIssues } from './Issues'
import { NetworkSettings, networkText, openInPaddock } from './NetworkSettings'
import { mayHavePaddock, ProjectPaddock } from './Paddocks'
import { PendingBanner } from './Pending'
import { EffectivePlugins, PluginsEditor } from './Plugins'
import { Containers, Gpu, gpusOf, Limits, limitsText, Nested, nestedText, type ProjectContainer, RunsWhere, runsText } from './ProjectRuns'
import { ChangedElsewhere, Needs, OwnChip, SaveBar, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'
import { rich, ToSettings } from './ui'

/** How long the page waits for what its rows say, before it is drawn without. */
const WAIT = 4000

type OldMemoryFile = { name: string; size: number; text: string; truncated?: boolean }
interface OldMemoryOf {
  files: OldMemoryFile[]
  other: number
}

/** For this one alone, or as elsewhere: why says what that comes to. */
const Whose = ({ own, usual, why }: { own: boolean; usual?: string; why?: string }) => (
  <>
    {own ? <OwnChip>{t('This project only')}</OwnChip> : usual || t('As usual')}
    {why && (
      <>
        <br />
        {why}
      </>
    )}
  </>
)

export function ProjectSettings({ p }: { p: Project }) {
  // A project of another server goes by that server's containers.
  useRuntime(p, 5000)
  const sb = projectSandbox(p)
  const manager = projectManager(p)
  const admin = !!me.value?.admin
  const isolated = p.runtime === 'container'
  const pd = p.elsewhere ? '' : p.paddock || ''
  const active = sessions.value.some((s) => s.projectId === p.id && (s.status === 'running' || s.status === 'waiting' || s.status === 'starting'))

  // (null: it couldn't be read.)
  const [env, setEnv] = useState<string[] | null>()
  const [plugins, setPlugins] = useState<EffectivePlugin[] | null>()
  const [ctrs, setCtrs] = useState<ProjectContainer[] | null>()
  const [key, setKey] = useState<string | null>(null)
  const [memory, setMemory] = useState<OldMemoryOf | null>(null)
  // (The names alone: their values are asked for once the row is opened.)
  const loadEnv = () => read(setEnv, async () => (await api<{ keys: string[] }>('GET', `/api/projects/${p.id}/env?names=1`)).keys || [])
  const loadPlugins = async () => isolated && read(setPlugins, async () => (await api<{ plugins: EffectivePlugin[] }>('GET', `/api/projects/${p.id}/plugins/effective`)).plugins)
  const loadCtrs = async () => isolated && read(setCtrs, () => api<ProjectContainer[]>('GET', `/api/projects/${p.id}/container`))
  const reload = (f: () => Promise<unknown>) => () => void f().catch(() => {})
  // The rows come all at once, when it is known what they say: nothing comes
  // in above what one is looking at.
  const [answered, setAnswered] = useState(false)
  const [ready, setReady] = useState(false)
  // (Every change of my accounts reaches the page as a new claudeMissing.)
  const accounts = useRef<Promise<unknown>>(null)
  useEffect(() => void (accounts.current = askMyClaude().catch(() => {})), [claudeMissing.value])
  useEffect(() => {
    let here = true
    const timer = setTimeout(() => here && setReady(true), WAIT)
    void Promise.allSettled([
      accounts.current,
      askMyGitHub(),
      askAnswerRules(),
      loadRuntime(p),
      loadEnv(),
      loadPlugins(),
      loadCtrs(),
      hasIssues(p) && api<{ key: string }>('GET', `/api/issue-keys/${p.id}`).then((r) => setKey(r.key)),
      manager && p.ownerGroup && api<OldMemoryOf>('GET', `/api/projects/${p.id}/old-memory`).then(setMemory),
    ]).then(() => here && setAnswered(true))
    return () => {
      here = false
      clearTimeout(timer)
    }
  }, [])
  // (Again when it moves to another place or paddock, where other things count.)
  useEffect(() => {
    if (!ready) return
    for (const f of [loadPlugins, loadCtrs, askMyGitHub]) reload(f)()
  }, [isolated, pd])
  // (What the server running it couldn't say while it was offline.)
  const offline = !!p.elsewhere?.offline
  const wasOffline = useRef(offline)
  useEffect(() => {
    if (wasOffline.current && !offline) for (const f of [loadEnv, loadPlugins, loadCtrs]) reload(f)()
    wasOffline.current = offline
  }, [offline])

  const claude = myClaude.value
  const claudeUsed = useClaudeUse('projects', p.id, `${isolated} ${pd}`)
  const gh = myGitHub.value
  const ghUsed = useGitHubUse('projects', p.id, `${isolated} ${pd} ${gh?.projects?.[p.id] || ''}`)
  useEffect(() => {
    if (answered && (!claude || claudeUsed !== undefined) && ghUsed !== undefined) setReady(true)
  }, [answered, !claude || claudeUsed !== undefined, ghUsed !== undefined])

  if (!ready)
    return (
      <div class="page-pad narrow psettings">
        <ToSettings />
        <Spinner />
      </div>
    )

  const unsaved = (...what: string[]) => what.some((x) => hasDraft(draftKey(p, x)))
  const usual = (by: string) => (by === 'paddock' ? t('As in {name}', { name: paddockById.value.get(pd)?.name || t('the paddock') }) : undefined)
  const cl = claude && accountIn(claude, pd, p.id)
  const clText = claude ? claudeText(p, claudeUsed, claude) : {}
  const g = gh && (gh.app || gh.cli || !!gh.conns?.length) ? gitHubLevels(gh, p) : null
  const ghText = gh ? gitHubText(p, ghUsed, gh) : {}
  // What couldn't be read isn't as usual: it isn't known.
  const unread = (x: unknown) => (offline ? t('Can’t be read right now (offline)') : x === null && t('Can’t be read right now'))
  const on = plugins?.filter((x) => x.enabled)
  const ownPlugins = plugins?.filter((x) => x.from === 'project').length || 0
  const running = ctrs?.filter((c) => c.running).length || 0
  const rules = rulesFor(p)
  const ownRules = rules.filter((r) => r.project).length
  const image = projectImageText(p)
  // Whoever may change where it runs is an admin, and manages it.
  const mayRun = admin && manager
  const byWhom = admin ? t('An owner of its group who is an admin changes this') : t('Admins change this')
  const gpus = gpusOf(p)
  const limits = limitsText(p)
  const noLimits = unread(answered ? null : undefined)

  return (
    <div class="page-pad narrow psettings">
      <ToSettings />
      {isolated && <PendingBanner p={p} />}

      <SettingBlock title={t('Agents')}>
        <SettingRow at="claude" name={t('Claude account')} sub={<Whose own={cl?.by === 'project' || (!!cl && !!claude?.projects[p.id])} usual={usual(cl?.by || '')} why={clText.why} />} value={clText.value}>
          {() => (claude ? <ProjectClaudeAccount p={p} data={claude} used={claudeUsed} /> : <Failed />)}
        </SettingRow>
        {g && gh && (
          <SettingRow at="github" name="GitHub" sub={<Whose own={g.own && !isToken(ghUsed)} usual={pd ? usual('paddock') : undefined} why={ghText.why} />} value={ghText.value}>
            {() => <ProjectGitHub p={p} d={gh} used={ghUsed} />}
          </SettingRow>
        )}
        <SettingRow at="secrets" name={t('Environment and secrets')} sub={env ? <Whose own={!!env.length} /> : unread(env)} value={env ? (!env.length ? t('None') : env.length === 1 ? t('1 variable') : t('{n} variables', { n: env.length })) : undefined} unsaved={unsaved('secrets')}>
          {() => (manager ? <Secrets p={p} onSaved={reload(loadEnv)} /> : <SecretNames keys={env ?? null} />)}
        </SettingRow>
        {isolated && (
          <SettingRow
            at="plugins"
            name={t('Plugins')}
            sub={plugins ? <Whose own={ownPlugins > 0} /> : unread(plugins)}
            value={on ? (on.length ? t('{n} on', { n: on.length }) : t('None')) : undefined}
            unsaved={unsaved('plugins')}
          >
            {() => (
              <>
                <p class="dim small">
                  {rich(
                    p.ownerGroup
                      ? t('Claude Code plugins installed for every member’s agents in this project. Plugins enabled in the repository’s {file} are installed too.')
                      : t('Claude Code plugins installed for your agents in this project. Plugins enabled in the repository’s {file} are installed too.'),
                    { file: <code>.claude/settings.json</code> },
                  )}
                </p>
                <PluginsEditor url={`/api/projects/${p.id}/plugins`} draft={draftKey(p, 'plugins')} was readOnlyNote={t('Group owners can change these.')} onSaved={reload(loadPlugins)} />
                <div class="group-h">{t('What your agents get here')}</div>
                {plugins ? <EffectivePlugins projectId={p.id} reload={plugins} /> : <Failed />}
                <p class="dim small">{t('Installed into your container before Claude starts; changes apply to agents started from now on.')}</p>
              </>
            )}
          </SettingRow>
        )}
        {isolated && <SettingLink at="skills" name={t('Skills & MCP')} sub={t('The server’s, yours, and what is in the repository')} href="#/settings/tools?at=my-skills" />}
        <SettingRow at="home-answers" name={t('Questions Home may answer for you')} sub={ownRules ? <OwnChip>{ownRules === rules.length ? t('This project only') : t('{n} for this project only', { n: ownRules })}</OwnChip> : t('As usual')} value={answerRules.value ? rulesText(rules.length) : undefined} unsaved={rulesUnsaved({ project: p })}>
          {() => (
            <>
              <p class="dim small">
                <AnswersLead />
              </p>
              <div class="sb-rows">
                <AnswerRules project={p} />
              </div>
            </>
          )}
        </SettingRow>
      </SettingBlock>

      <SettingBlock title={t('Where agents run')}>
        {mayRun ? (
          <SettingRow at="runtime" name={t('Where')} value={runsText(p)} unsaved={unsaved('runtime')}>
            {() => <RunsWhere p={p} active={active} />}
          </SettingRow>
        ) : (
          <SettingFixed at="runtime" name={t('Where')} sub={byWhom} value={runsText(p)} />
        )}
        {isolated &&
          (manager ? (
            <SettingRow at="network" name={t('Network')} value={openInPaddock(p) ? <Needs>{networkText(p)}</Needs> : networkText(p)} unsaved={unsaved('network', 'hosts')}>
              {(open) => <NetworkSettings p={p} active={active} open={open} />}
            </SettingRow>
          ) : (
            <SettingFixed at="network" name={t('Network')} sub={t('The project’s owner manages this setting.')} value={networkText(p)} />
          ))}
        {isolated && (
          <SettingRow at="containers" name={t('Containers')} sub={!ctrs && unread(ctrs)} value={ctrs ? (running ? t('{n} running', { n: running }) : t('None running')) : undefined}>
            {(open) => (
              <>
                <Every ms={5000} when={open} f={reload(loadCtrs)} />
                <Containers p={p} list={ctrs ?? null} reload={reload(loadCtrs)} />
              </>
            )}
          </SettingRow>
        )}
        {isolated &&
          (mayRun ? (
            <SettingRow at="limits" name={t('Memory, CPUs and processes')} sub={limits ? <Whose own={!!(p.memory || p.cpus || p.pids)} /> : noLimits} value={limits} unsaved={unsaved('memory', 'cpus', 'pids')}>
              {() => <Limits p={p} />}
            </SettingRow>
          ) : (
            <SettingFixed at="limits" name={t('Memory, CPUs and processes')} sub={limits ? byWhom : noLimits} value={limits} />
          ))}
        {isolated &&
          (!!sb.images?.length || !!p.image) &&
          (manager ? (
            <SettingRow at="image" name={t('Agent image')} value={image.state.warn ? <Needs>{image.name}</Needs> : image.name} unsaved={unsaved('image')}>
              {() => <ProjectImage p={p} />}
            </SettingRow>
          ) : (
            <SettingFixed at="image" name={t('Agent image')} sub={t('The project’s owner manages this setting.')} value={image.name} />
          ))}
        {isolated &&
          (mayRun ? (
            <SettingRow at="nested" name={t('Containers inside (Podman)')} value={nestedText(p)} unsaved={unsaved('nested')}>
              {() => <Nested p={p} />}
            </SettingRow>
          ) : (
            p.nested && <SettingFixed at="nested" name={t('Containers inside (Podman)')} sub={byWhom} value={nestedText(p)} />
          ))}
        {isolated &&
          (gpus.length > 0 || !!p.gpu) &&
          (mayRun ? (
            <SettingRow at="gpu" name={t('GPU')} value={p.gpu || t('None')} unsaved={unsaved('gpu')}>
              {() => <Gpu p={p} />}
            </SettingRow>
          ) : (
            p.gpu && <SettingFixed at="gpu" name={t('GPU')} sub={byWhom} value={p.gpu} />
          ))}
        {mayHavePaddock(p) && (
          <SettingRow at="paddock" name={t('Paddock')} value={pd ? paddockById.value.get(pd)?.name || t('a paddock you no longer see') : t('None')}>
            {() => <ProjectPaddock p={p} />}
          </SettingRow>
        )}
      </SettingBlock>

      {((p.git && sandbox.value.available) || hasIssues(p) || memory) && (
        <SettingBlock title={t('Code and issues')}>
          {p.git && sandbox.value.available && (
            <SettingRow at="clean-check" name={t('Clean check')} value={p.checkCommand ? <code>{p.checkCommand}</code> : t('None')} unsaved={unsaved('check')}>
              {() => <ProjectCheck p={p} />}
            </SettingRow>
          )}
          {hasIssues(p) && (
            <SettingRow at="issue-key" name={t('Issue key')} value={key ?? undefined} unsaved={unsaved('issue-key')}>
              {() => (key === null ? <Failed /> : <IssueKey p={p} saved={key} onSaved={setKey} />)}
            </SettingRow>
          )}
          {memory && (memory.files.length > 0 || memory.other > 0) && (
            <SettingRow at="old-memory" name={t('Old shared auto memory')} sub={t('No longer read by agents')} value={memory.files.length === 1 ? t('1 file') : t('{n} files', { n: memory.files.length })}>
              {() => <OldMemory p={p} mem={memory} onDeleted={() => setMemory(null)} />}
            </SettingRow>
          )}
        </SettingBlock>
      )}

      {/* Only its owner (a group's owners) can remove it. */}
      {manager && (
        <div class="sb-rows">
          <SettingLink at="remove-project" danger name={t('Remove project')} sub={t('With its sessions, issues and schedules; its files stay')} onClick={() => void remove(p)} />
        </div>
      )}
    </div>
  )
}

const Failed = () => <p class="dim small">{t('This can’t be read right now.')}</p>

/** Asks for something the page shows. What an earlier time brought stays when it fails. */
async function read<T>(set: (f: (x: T | null | undefined) => T | null) => void, ask: () => Promise<T>) {
  try {
    const now = await ask()
    set(() => now)
  } catch (e) {
    set((x) => x ?? null)
    throw e
  }
}

/** Does f again every so often, while it is on. */
function Every({ ms, when, f }: { ms: number; when: boolean; f: () => void }) {
  useEffect(() => {
    if (!when) return
    f()
    const timer = setInterval(f, ms)
    return () => clearInterval(timer)
  }, [when])
  return null
}

async function remove(p: Project) {
  const { active, archivedCount } = projectSessions(sessions.value, p.id, false)
  const m = issues.value.filter((x) => x.projectId === p.id).length
  if (!confirm(t('Remove project “{name}” from Collie?\n\nIts {n} session(s), its {m} issue(s) and its schedules are deleted, for everyone. Files in {path} are NOT touched.', { name: p.name, n: active.length + archivedCount, m, path: p.path }))) return
  try {
    await api('DELETE', `/api/projects/${p.id}`)
    dropDrafts(`projects/${p.id}`)
    back()
  } catch (e) {
    toastError(e)
  }
}

/** The project's variables, for those who manage it. */
function Secrets({ p, onSaved }: { p: Project; onSaved: () => void }) {
  return (
    <>
      <p class="dim small">
        {rich(
          p.ownerGroup
            ? t('KEY=VALUE lines exported in this project’s containers (for every member) — e.g. {code} scoped to this repository. Other members see their names, not their values.')
            : p.runtime === 'container'
              ? t('KEY=VALUE lines exported in this project’s containers — e.g. {code} scoped to this repository.')
              : t('KEY=VALUE lines exported to this project’s agents, shells and clones on the server — e.g. {code} scoped to this repository.'),
          { code: <code>GH_TOKEN</code> },
        )}
      </p>
      <EnvEditor url={`/api/projects/${p.id}/env`} draft={draftKey(p, 'secrets')} was label={t('Project secrets')} placeholder={'GH_TOKEN=github_pat_…'} note={t('Saved — applies to agents and shells started from now on')} everyone={!!p.ownerGroup} onSaved={onSaved} />
      <p class="dim small">{t('They can’t set what decides an agent’s account or traffic or what it runs (ANTHROPIC_*, CLAUDE_*, OPENAI_*, CODEX_*, proxies, certificates, NODE_OPTIONS, LD_*, PATH, git’s ssh and config…): each member’s own account settings win.')}</p>
    </>
  )
}

/** What a member's agents get from them: the names only. */
function SecretNames({ keys }: { keys: string[] | null }) {
  if (!keys) return <Failed />
  return (
    <>
      {keys.length ? (
        <p class="small">
          {t('Your agents and terminals here also get these variables from the project’s secrets:')} <span class="mono">{keys.join(', ')}</span>
        </p>
      ) : (
        <p class="dim small">{t('This project has no secrets for your agents.')}</p>
      )}
      <p class="dim small">{t('Only the project’s owner sees and changes their values. They never take the place of your own Claude account.')}</p>
    </>
  )
}

/** What the members of a group project shared as Claude's memory before
 *  each got their own: for its owners to move what still helps into the
 *  repository's CLAUDE.md, then delete. */
function OldMemory({ p, mem, onDeleted }: { p: Project; mem: OldMemoryOf; onDeleted: () => void }) {
  const [busy, setBusy] = useState(false)
  const copyAll = () =>
    copyText(mem.files.map((f) => `# ${f.name}\n\n${f.text}`).join('\n\n')).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))
  const del = async () => {
    if (!confirm(t('Delete the old shared auto memory of “{name}”? This can’t be undone.', { name: p.name }))) return
    setBusy(true)
    try {
      await api('DELETE', `/api/projects/${p.id}/old-memory`)
      toast(t('Deleted'))
      onDeleted()
    } catch (e) {
      toastError(e)
      setBusy(false)
    }
  }
  return (
    <>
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
        <button type="button" class="btn small" disabled={mem.files.length === 0} onClick={copyAll}>
          {t('Copy all')}
        </button>
        <button type="button" class="btn small danger" disabled={busy} onClick={del}>
          {busy && <Spinner size={12} />} {t('Delete')}
        </button>
      </div>
    </>
  )
}

const KEY_RE = /^[A-Z][A-Z0-9]{0,9}$/

/** The project's issue key (API in API-41): whoever manages the project
 *  changes it, which renames every issue of it at once. The server that
 *  keeps the issues answers, so it isn't under /api/projects/. */
function IssueKey({ p, saved, onSaved }: { p: Project; saved: string; onSaved: (key: string) => void }) {
  const [busy, setBusy] = useState(false)
  const d = draftOver(draftKey(p, 'issue-key'), saved)
  const valid = KEY_RE.test(d.value)
  const save = async (was: string) => {
    const key = d.value
    const n = issues.value.filter((x) => x.projectId === p.id).length
    if (n > 0 && !confirm(t('Rename the {n} issues of “{name}” from {old}-… to {key}-…?', { n, name: p.name, old: was, key }))) return
    setBusy(true)
    try {
      const r = await api<{ key: string }>('PUT', `/api/issue-keys/${p.id}`, { key, was })
      onSaved(r.key)
      d.done(key, r.key)
      toast(t('Saved'))
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.data?.now) onSaved(e.data.now.key)
      else toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const about = <p class="dim small">{t('Its issues’ keys are this and a number ({example}). Changing it renames every issue of the project at once. Text that names the old keys stays as it was, and the old keys no longer find them.', { example: `${saved}-41` })}</p>
  if (!projectManager(p)) return about
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (d.dirty && valid) void save(d.was)
      }}
    >
      <label class="field">
        <span class="field-l">{t('Issue key')}</span>
        <input class="input mono ikey-in" value={d.value} maxLength={10} autoCapitalize="characters" autocomplete="off" autocorrect="off" spellcheck={false} onInput={(e) => d.set((e.target as HTMLInputElement).value.toUpperCase().replace(/[^A-Z0-9]/g, ''))} />
      </label>
      {d.value && !valid && <p class="warn small">{t('A letter first, then up to 9 letters or digits.')}</p>}
      {d.changed && !busy ? <ChangedElsewhere now={saved} busy={busy} onTake={d.drop} onSave={() => void save(saved)} /> : <SaveBar dirty={d.dirty} ready={valid} busy={busy} onDrop={d.drop} />}
      {about}
    </form>
  )
}
