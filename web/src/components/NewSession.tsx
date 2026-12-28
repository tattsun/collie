import { useEffect, useRef, useState } from 'preact/hooks'
import type { Agent, Project, Session } from '../types'
import { api } from '../api'
import { useRuntime } from '../runtime'
import { agentAvail, back, go, groupById, homeProject, issueById, me, modes, needsAntigravityLogin, needsClaudeAccount, needsCodexLogin, paddockHomes, projectById, projectPaddock, projects, route, sessionPrefs, sessions, stateLoaded, toast, toastError } from '../store'
import { AGENTS, agentCommand, agentName, cls, home, isTouch, riskyMode, shortMode } from '../util'
import { IBack, IBranch, IChevron, IClip, IHelp, IHome, ILock, IPlus, ISend, IUsers, IX, Spinner } from './icons'
import { StatusIcon } from './Issues'
import { Segmented, Toggle } from './ui'
import { Thumbs, attachBody, pastedFiles, useAttachments } from './attach'
import { ModelEffortFields, modelOptions, patchSessionPrefs } from './SessionPrefs'
import { useModels } from '../openCodeModels'
import { lang, t, ts } from '../i18n'
import { ClaudeAccountNeeded } from './Checklist'
import { AntigravityLoginNeeded } from './AgentSignIns'
import { CodexLoginNeeded } from './Codex'
import { helpHash, helpTitle, loadIndex } from './Help'
import { ProjectPicker, noteProjectUsed, projectItems } from './ProjectPicker'
import { startChoices, toRemember } from '../startChoices'

const pref = (k: string, d = '') => localStorage.getItem('collie.new.' + k) ?? d
const setPref = (k: string, v: string) => localStorage.setItem('collie.new.' + k, v)

// Once kept on each device: the model and effort (they start from my
// defaults, which the server keeps so the Home agent uses them too), and the
// agent, permission mode and worktree of my last session, whatever its
// project. Those would now be some other project's, so they are dropped, not
// taken over (startChoices.ts).
for (const k of ['model.claude', 'model.codex', 'effort.claude', 'effort.codex', 'agent', 'worktree2', ...AGENTS.map((a) => 'mode2.' + a)])
  localStorage.removeItem('collie.new.' + k)
const defaults = (agent: Agent) => sessionPrefs.value.agents[agent] || {}

/** The agent, permission mode and worktree a form starts from in the project,
 *  and what I pick in it instead (startChoices.ts). writing: something of
 *  mine is in the form. */
export function useStartChoices(projectId: string, writing: boolean) {
  const [choices] = useState(() => startChoices(AGENTS))
  const [, setPicks] = useState(0)
  const project = projectById.value.get(projectId)
  const now = choices.show(
    projectId,
    stateLoaded.value && !!project,
    writing,
    () => ({ sessions: sessions.value, me: me.value?.id, prefs: sessionPrefs.value.projects }),
    (a) => agentAvail(project, a),
  )
  const redraw = () => setPicks((n) => n + 1)
  return {
    ...now,
    setAgent: (a: Agent) => {
      choices.pickAgent(projectId, a)
      redraw()
    },
    setMode: (m: string) => {
      choices.pickMode(projectId, now.agent, m)
      redraw()
    },
    setWorktree: (on: boolean) => {
      choices.pickWorktree(projectId, on)
      redraw()
    },
  }
}

/** What one can ask for, as a start (tapping one fills the box). */
export const examplePrompts = (homeChat: boolean, aboutHelp = false) =>
  aboutHelp
    ? [t('Explain this page simply'), t('What should I do in my case?'), t('Walk me through it step by step')]
    : homeChat
    ? [t('What is everyone working on right now?'), t('Archive the sessions that are finished'), t('Tell me when the sessions I started finish')]
    : [t('Show me a screenshot of the screen'), t('Start the app so I can open it in Preview'), t('Turn the changes into a pull request'), t('Explain what this project does')]

/** Where installing the agents for host-run projects is explained. */
export const hostRunDocs = () =>
  lang.value === 'ja'
    ? 'https://github.com/tattsun/collie/blob/main/docs/setup.ja.md#ホスト実行のプロジェクト任意'
    : 'https://github.com/tattsun/collie/blob/main/docs/setup.md#host-run-projects-optional'

/** Why the agent can't run in the project: containers have their own
 *  agents but need Podman; host-run projects use the server's install. */
export function AgentMissing({ project, agent }: { project: Project; agent: Agent }) {
  if (project.runtime === 'container') return <span class="field-h err">{t('Needs podman on the server.')}</span>
  return (
    <span class="field-h err">
      <span>
        {t("`{agent}` was not found on the server's PATH.", { agent: agentCommand(agent) })}{' '}
        <a href={hostRunDocs()} target="_blank" rel="noopener">
          {t('How to install it for host-run projects')}
        </a>
      </span>
    </span>
  )
}

/** The agents to choose from, those that can't run in the project shown off. */
export function agentOptions(project: Project | undefined) {
  return AGENTS.map((a) => ({ value: a, label: <span class={cls('agent-opt', a)}>{agentName(a)}</span>, disabled: !agentAvail(project, a) }))
}

/** Who can read a session started in a group project: the group's members,
 *  or me alone. Both choices are in sight above the message box, not folded
 *  away with the other settings: once members have read a session, making it
 *  private later can't take that back. */
function ShareChoice({ shared, onChange, group }: { shared: boolean; onChange: (v: boolean) => void; group?: string }) {
  const sharedLabel = group ? t('Shared with {name}', { name: group }) : t('Shared with the group')
  return (
    <div class="new-share">
      <Segmented<'group' | 'me'>
        class="share-seg"
        value={shared ? 'group' : 'me'}
        onChange={(v) => onChange(v === 'group')}
        options={[
          {
            value: 'group',
            label: (
              <>
                <IUsers size={14} />
                {/* (a long group name is cut short: the whole of it on hover) */}
                <span class="ellipsis" title={sharedLabel}>
                  {sharedLabel}
                </span>
              </>
            ),
          },
          {
            value: 'me',
            label: (
              <>
                <ILock size={14} />
                <span>{t('Private')}</span>
              </>
            ),
          },
        ]}
      />
      <span class="field-h">{shared ? t('Members can read it; only you can instruct it.') : t('No one else can see it, not even admins.')}</span>
    </div>
  )
}

export function NewSession() {
  const r = route.value
  const plist = projects.value
  // Started from an issue (?issue=): in its project, on a branch named after it.
  const [issueId, setIssueId] = useState(() => r.query.get('issue') || '')
  const issue = issueId ? issueById.value.get(issueId) : undefined
  // Asked from a page of Help (?help=, with ?s= and ?st= for a section):
  // Home is told which page, and reads it before it answers.
  const [about, setAbout] = useState<HelpRef | null>(() => helpRef(r.query))
  const [projectId, setProjectId] = useState(() => {
    const fromIssue = issueById.value.get(r.query.get('issue') || '')
    if (fromIssue && projectById.value.has(fromIssue.projectId)) return fromIssue.projectId
    const q = r.query.get('project')
    if (q && projectById.value.has(q)) return q
    const last = pref('project')
    return projectById.value.has(last) ? last : plist[0]?.id || ''
  })
  const [shared, setShared] = useState(true)
  const [prompt, setPrompt] = useState(() => {
    const fromIssue = issueById.value.get(r.query.get('issue') || '')
    if (fromIssue) return t('Work on {key}: {title}', { key: fromIssue.key, title: fromIssue.title })
    return sessionStorage.getItem('collie.newprompt') || ''
  })
  const [busy, setBusy] = useState(false)
  const { atts, add, remove, uploading } = useAttachments()
  const { agent, mode, worktree, setAgent, setMode, setWorktree } = useStartChoices(projectId, !!prompt.trim() || !!atts.length)
  const [model, setModel] = useState(() => defaults(agent).model || '')
  const [effort, setEffort] = useState(() => defaults(agent).effort || '')
  const ta = useRef<HTMLTextAreaElement>(null)
  const file = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const q = r.query.get('project')
    if (q && projectById.value.has(q)) setProjectId(q)
  }, [r.query.get('project')])

  useEffect(() => {
    if (!projectId && plist.length) setProjectId(plist[0].id)
  }, [plist.length])

  useEffect(() => {
    setModel(defaults(agent).model || '')
    setEffort(defaults(agent).effort || '')
  }, [agent])

  // Another project: not that issue's work any more.
  useEffect(() => {
    if (issue && issue.projectId !== projectId) setIssueId('')
  }, [projectId])

  // Another page of Help (Ask Home from it while this screen is open).
  useEffect(() => {
    const a = helpRef(r.query)
    if (a) setAbout(a)
  }, [r.query.get('help'), r.query.get('s')])
  useEffect(() => {
    if (about) loadIndex()
  }, [!!about])

  useEffect(() => {
    if (!issueId) sessionStorage.setItem('collie.newprompt', prompt)
    const el = ta.current
    if (el) {
      el.style.height = 'auto'
      el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.45) + 'px'
    }
  }, [prompt])

  useEffect(() => {
    if (!isTouch) ta.current?.focus()
  }, [])

  const project = projectById.value.get(projectId)
  useRuntime(project) // (which agents run there)
  // Only Home reads Help.
  const aboutHelp = project?.home ? about : null
  const ownerGroupName = project?.ownerGroup ? groupById.value.get(project.ownerGroup)?.name : ''
  const modeList = modes.value[agent] || []
  const effMode = modeList.some((m) => m.id === mode) ? mode : modeList[0]?.id || ''
  const def = defaults(agent)
  const notDefault = model !== (def.model || '') || effort !== (def.effort || '')
  const [anyway, setAnyway] = useState(false)
  const [advOpen, setAdvOpen] = useState(false)
  // (Asked anew once the settings show: that may start the project's container.)
  const from = useModels(agent, projectId, advOpen && agentAvail(project, agent))
  const noAccount = !anyway && needsClaudeAccount(projectId, agent)
  const noCodex = !anyway && needsCodexLogin(projectId, agent)
  const noAgy = !anyway && needsAntigravityLogin(projectId, agent)
  const modelName = model ? modelOptions(from.models, model).find((m) => m.id === model)?.label || model : t('Default model')
  const summary = [
    agentName(agent),
    shortMode(effMode),
    modelName,
    effort && t('Effort {level}', { level: effort }),
    project?.git && (worktree ? t('Worktree') : t('In the project’s folder')),
  ]
    .filter(Boolean)
    .join(' · ')
  const canStart = !!project && !project.status && (prompt.trim() || atts.length) && !uploading && !busy && agentAvail(project, agent) && !noAccount && !noCodex && !noAgy

  const start = async () => {
    if (!canStart) return
    setBusy(true)
    try {
      const s = await api<Session>('POST', '/api/sessions', {
        projectId,
        agent,
        mode: effMode,
        model,
        effort,
        prompt: aboutHelp ? withHelpPage(prompt, aboutHelp) : prompt,
        ...attachBody(atts),
        worktree: worktree && !!project?.git,
        shared: project?.ownerGroup ? shared : undefined,
        issue: issue ? issue.id : undefined,
      })
      setPref('project', projectId)
      noteProjectUsed(projectId)
      // The default isn't kept, so that a changed one reaches those who never
      // chose otherwise. (Not kept at all if this fails: the session runs.)
      const keep = toRemember(sessionPrefs.value.projects?.[projectId], {
        agent,
        mode: effMode === modeList[0]?.id ? '' : effMode,
        worktree: project?.git ? worktree : undefined,
      })
      if (keep) patchSessionPrefs({ projects: { [projectId]: keep } }).catch(() => {})
      if (!issue) sessionStorage.removeItem('collie.newprompt')
      setPrompt('')
      // The session takes this screen's place: Back from it skips the sent form.
      go(`#/s/${s.id}`, { replace: true })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  const homeId = homeProject.value?.id
  if (!plist.length && !(homeId && projectId === homeId) && !project?.home) {
    return (
      <div class="page center-page">
        <div class="hero">
          <img src="/icon.svg" width={56} height={56} alt="" />
          <h1>{t('Welcome to Collie')}</h1>
          <p class="dim">{t('Create a project, then start Claude Code or Codex sessions on it from any device.')}</p>
          <button class="btn primary big" onClick={() => go('#/projects?new=1&from=new')}>
            <IPlus size={16} /> {t('Create a project')}
          </button>
          {homeId && (
            <button class="btn big" onClick={() => go(`#/new?project=${homeId}`, { replace: true })}>
              <IHome size={16} /> {t('Talk to your Home agent')}
            </button>
          )}
        </div>
      </div>
    )
  }

  return (
    <div class="page new-session">
      <button class="icon-btn back new-back" onClick={() => back()} aria-label={t('Back')}>
        <IBack size={20} />
      </button>
      <div class="new-inner">
        <h1 class="new-title">{t('What should we work on?')}</h1>
        {noAccount && <ClaudeAccountNeeded projectId={projectId} sendAnyway={() => setAnyway(true)} />}
        {noCodex && <CodexLoginNeeded paddock={projectPaddock(projectId)} sendAnyway={() => setAnyway(true)} />}
        {noAgy && <AntigravityLoginNeeded paddock={projectPaddock(projectId)} sendAnyway={() => setAnyway(true)} />}
        {/* Above the text box, so a phone's keyboard doesn't cover it. */}
        <div class="new-project">
          <ProjectPicker
            chip
            items={projectItems({ home: homeProject.value, paddockHomes: paddockHomes.value, groups: projectGroups(plist), busyOff: true })}
            value={projectId}
            onChange={setProjectId}
            title={project && !project.home ? home(project.path) : undefined}
          />
          <button class="icon-btn" onClick={() => go('#/projects?new=1&from=new')} title={t('New project')} aria-label={t('New project')}>
            <IPlus size={16} />
          </button>
        </div>
        {project?.ownerGroup && <ShareChoice shared={shared} onChange={setShared} group={ownerGroupName} />}
        {issue && (
          <div class="new-issue">
            <StatusIcon status={issue.status} size={13} />
            <span class="ikey">{issue.key}</span>
            <span class="ellipsis grow">{issue.title}</span>
            <button type="button" class="icon-btn tiny" onClick={() => setIssueId('')} aria-label={t('Not for this issue')} title={t('Not for this issue')}>
              <IX size={12} />
            </button>
          </div>
        )}
        {issue && <p class="field-h new-issue-h">{t('The agent reads the issue and its epic’s contract itself, and reports its progress on it. Say here what to do first.')}</p>}
        {aboutHelp && (
          <div class="new-issue new-help">
            <IHelp size={14} />
            <a class="ellipsis grow" href={helpHash(aboutHelp.page, aboutHelp.section)}>
              {helpRefTitle(aboutHelp)}
            </a>
            <button type="button" class="icon-btn tiny" onClick={() => setAbout(null)} aria-label={t('Not about this page')} title={t('Not about this page')}>
              <IX size={12} />
            </button>
          </div>
        )}
        {aboutHelp && <p class="field-h new-issue-h">{t('Home reads this page of Help before it answers. Ask what you want to know.')}</p>}
        <div class="composer-box big" onDragOver={(e) => e.preventDefault()} onDrop={(e) => {
          e.preventDefault()
          if (e.dataTransfer?.files) add(e.dataTransfer.files)
        }}>
          <Thumbs atts={atts} remove={remove} />
          <textarea
            ref={ta}
            rows={4}
            value={prompt}
            placeholder={aboutHelp ? t('What would you like to know about this page?') : t('Describe a task for {agent}…', { agent: agentName(agent) })}
            onInput={(e) => setPrompt((e.target as HTMLTextAreaElement).value)}
            onPaste={(e) => {
              const f = pastedFiles(e)
              if (f.length) {
                e.preventDefault()
                add(f)
              }
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                e.preventDefault()
                start()
              }
            }}
          />
          <div class="composer-bar">
            <button class="icon-btn" onClick={() => file.current?.click()} aria-label={t('Attach files')} title={t('Attach files')}>
              <IClip size={18} />
            </button>
            <input ref={file} type="file" multiple hidden onChange={(e) => {
              const input = e.target as HTMLInputElement
              if (input.files) add(input.files)
              input.value = ''
            }} />
            <span class="grow" />
            <span class="dim small kbd-hint">{isTouch ? '' : 'Ctrl+Enter'}</span>
            <button class="send" disabled={!canStart} onClick={start} aria-label={t('Start session')}>
              {busy ? <Spinner size={14} /> : <ISend size={17} />}
            </button>
          </div>
        </div>
        {project?.home && <p class="field-h new-home-h">{t('Talk about anything · coordinate your projects')}</p>}
        {!prompt.trim() && (
          <div class="examples" aria-label={t('Examples')}>
            {examplePrompts(!!project?.home, !!aboutHelp).map((x) => (
              <button
                key={x}
                class="example"
                onClick={() => {
                  setPrompt(x)
                  ta.current?.focus()
                }}
              >
                {x}
              </button>
            ))}
          </div>
        )}

        <details class="new-adv" open={advOpen} onToggle={(e) => setAdvOpen((e.target as HTMLDetailsElement).open)}>
          <summary>
            <IChevron size={12} class="chev" />
            <span class="adv-title">{t('Advanced settings')}</span>
            <span class="adv-sum">{summary}</span>
          </summary>
          <div class="new-opts">
            <div class="field">
              <span class="field-l">{t('Agent')}</span>
              <Segmented<Agent> class="agents" value={agent} onChange={setAgent} options={agentOptions(project)} />
              {!agentAvail(project, agent) && <AgentMissing project={project!} agent={agent} />}
            </div>

            <label class="field">
              <span class="field-l">{t('Permissions')}</span>
              <select class="select" value={effMode} onChange={(e) => setMode((e.target as HTMLSelectElement).value)}>
                {modeList.map((m) => (
                  <option key={m.id} value={m.id}>
                    {ts(m.label)}
                  </option>
                ))}
              </select>
              {riskyMode(effMode) && <span class="field-h warn">{t('Runs commands and changes files without asking you, including ones that delete or send things.')}</span>}
            </label>

            <div class="col gap">
              <ModelEffortFields
                agent={agent}
                from={from}
                model={model}
                effort={effort}
                onChange={(m, e) => {
                  setModel(m)
                  setEffort(e)
                }}
              />
              <span class="field-h">
                {notDefault ? (
                  <button
                    class="link-btn"
                    onClick={() => patchSessionPrefs({ agents: { [agent]: { model, effort } } }).then(() => toast(t('Saved as your default')), toastError)}
                  >
                    {t('Make these my defaults')}
                  </button>
                ) : (
                  <a href="#/settings/behavior?at=new-sessions">{t('Change defaults')}</a>
                )}
              </span>
            </div>

            <div class={cls('field', !project?.git && 'muted')}>
              <Toggle
                checked={worktree && !!project?.git}
                disabled={!project?.git}
                onChange={setWorktree}
                label={t('Worktree')}
                hint={project?.git ? t('Work on a new branch in its own checkout, so parallel sessions never collide.') : t('Requires a git repository.')}
              />
              {worktree && project?.git && (
                <span class="field-h">
                  <IBranch size={12} /> {issue ? t('collie/{key}-<id> from {base}', { key: issue.key.toLowerCase(), base: 'HEAD' }) : t('collie/<id> from {base}', { base: project ? 'HEAD' : '' })}
                </span>
              )}
            </div>
          </div>
        </details>
      </div>
    </div>
  )
}

export function projectGroups(list: Project[]): [string, Project[]][] {
  const mine = list.filter((p) => !p.ownerGroup)
  const out: [string, Project[]][] = []
  if (mine.length) out.push([t('Personal'), mine])
  const byGroup = new Map<string, Project[]>()
  for (const p of list) if (p.ownerGroup) byGroup.set(p.ownerGroup, [...(byGroup.get(p.ownerGroup) || []), p])
  for (const [gid, items] of byGroup) out.push([groupById.value.get(gid)?.name || t('Group'), items])
  return out
}

/** A page of Help a Home conversation is about. */
interface HelpRef {
  page: string
  /** A section of it: its anchor and heading. */
  section?: string
  sectionTitle?: string
}

function helpRef(q: URLSearchParams): HelpRef | null {
  const page = (q.get('help') || '').replace(/^\/+|\/+$/g, '')
  if (!page || page.includes('..')) return null
  const section = q.get('s') || undefined
  return { page, section, sectionTitle: section ? q.get('st') || section : undefined }
}

/** "Sessions and chat › Permission modes" */
const helpRefTitle = (a: HelpRef) => [helpTitle(a.page) || a.page, a.sectionTitle].filter(Boolean).join(' › ')

/** The message to Home: what was asked, then a note with the page it was
 *  asked from, linked as Home links pages of Help (its collie-help skill
 *  reads the page from the link; the conversation shows the note as a
 *  link, see helpNote in Timeline). The question comes first: it is the
 *  session's title. The anchor stays readable: it has no spaces or
 *  brackets (docmd.ts githubSlug). */
function withHelpPage(prompt: string, a: HelpRef): string {
  const link = `#/help/${a.page}${a.section ? `?s=${a.section.replace(/[\s)）]/g, '')}` : ''}`
  return `${prompt.trimEnd()}\n\n${t('(Asked while reading “{title}” in Help {link})', { title: helpRefTitle(a), link })}`
}
