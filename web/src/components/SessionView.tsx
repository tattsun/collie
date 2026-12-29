import { lazy, Suspense } from 'preact/compat'
import { useEffect, useState } from 'preact/hooks'
import type { Project, Session } from '../types'
import { api } from '../api'
import { back, conn, go, groupById, issueById, markCommentsSeen, markSeen, mayStopAll, me, mine, parentOf, projectById, route, scheduleById, sessionById, sessions, shownStatus, subscribe, timeline, toastError, agentCaps, turnFailed, userById, userName, homeChat } from '../store'
import { CommentComposer, CommentsTabLabel, CommentsView, commentsNewSince, commentsOn, ownerCommenting } from './Comments'
import { ReactionLayer } from './Reactions'
import { Timeline } from './Timeline'
import { Composer } from './Composer'
import { TasksBar } from './Tasks'
import { DoneAsksBar } from './DoneAsk'
import { McpSignInBar } from './McpSignIn'
import { ChangesView } from './Changes'
import { CheckPanel } from './Checks'
import { HomeChip, HomeSub, StartedByHomeInfo } from './Marks'
import { StatusIcon } from './Issues'
import { PortsView } from './Ports'
import { FilesView } from './Files'
import { AgentBadge, Menu, Modal, StatusPill, TabLink, Toggle } from './ui'
import { SessionMeter } from './Usage'
import { FollowsButton } from './Follows'
import { EffortHint, ModelSelect, defaultEffortLabel, effortFor, effortOptions } from './SessionPrefs'
import { useModels } from '../openCodeModels'
import { PendingBanner } from './Pending'
import { PullBar } from './PullRequest'
import { BesideChat } from './Media'
import { IBack, IBell, IBox, IBranch, IChat, IClock, IDiff, IEye, IFolder, IGlobe, IMore, ITerminal, IUsers, Spinner } from './icons'
import { recreateWorktree, RemoveWorktreesModal } from './Tidy'
import { agentName, cls, home, money, shortMode } from '../util'
import { PaddockMark } from './Paddocks'
import { t } from '../i18n'

const TerminalView = lazy(() => import('./Terminal').then((m) => ({ default: m.TerminalView })))

function useVisible() {
  const [v, setV] = useState(!document.hidden)
  useEffect(() => {
    const on = () => setV(!document.hidden)
    document.addEventListener('visibilitychange', on)
    return () => document.removeEventListener('visibilitychange', on)
  }, [])
  return v
}

const sharedTitle = (group?: string) => (group ? t('Members of {name} can view it', { name: group }) : t('Members of the group can view it'))
const shareLabel = (group?: string) => (group ? t('Let members of {name} view it', { name: group }) : t('Let members of the group view it'))

/** In place of the composer, in someone else's session where comments are
 *  on: what it is in a line, and a comment box. */
function ViewerBar({ s, onContinue }: { s: Session; onContinue: () => void }) {
  const name = userName(s.owner)
  const there = userById.value.has(s.owner || '')
  return (
    <div class="composer cm-viewer">
      <div class="vo-line">
        <IEye size={13} />
        <span
          class="t"
          title={
            there
              ? t('Its agent runs with {name}’s accounts and tokens, so only {name} can instruct it or answer its approvals.', { name })
              : t('The person who started this session has left or is disabled, so it is read-only: its agent ran on their accounts.')
          }
        >
          {t('{name}’s session (view only)', { name })}
        </span>
        <button class="link-btn small" onClick={onContinue}>
          {t('Continue as my own session')}
        </button>
      </div>
      <CommentComposer s={s} />
    </div>
  )
}

/** In place of the composer, in someone else's session. */
function ViewOnlyBar({ s, onContinue }: { s: Session; onContinue: () => void }) {
  const name = userName(s.owner)
  return (
    <div class="composer">
      <div class="viewonly">
        <IEye size={16} />
        <div class="viewonly-text">
          <b>{t('{name}’s session (view only)', { name })}</b>
          <span class="dim small">
            {userById.value.has(s.owner || '')
              ? t('Its agent runs with {name}’s accounts and tokens, so only {name} can instruct it or answer its approvals.', { name })
              : t('The person who started this session has left or is disabled, so it is read-only: its agent ran on their accounts.')}
          </span>
        </div>
        <button class="btn small" onClick={onContinue}>
          {t('Continue as my own session')}
        </button>
      </div>
    </div>
  )
}

/** Starts a session of mine that continues someone else's (see the server's ContinueSession). */
function ContinueModal({ s, project, onClose }: { s: Session; project?: Project; onClose: () => void }) {
  const [prompt, setPrompt] = useState('')
  const [title, setTitle] = useState(s.title)
  const [shared, setShared] = useState(true)
  const [busy, setBusy] = useState(false)
  const name = userName(s.owner)
  const group = groupById.value.get(project?.ownerGroup || '')?.name
  const git = !!project?.git
  const submit = async () => {
    setBusy(true)
    try {
      const n = await api<Session>('POST', `/api/sessions/${s.id}/continue`, { prompt, title, shared: project?.ownerGroup ? shared : undefined })
      onClose()
      go(`#/s/${n.id}`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Continue as my own session')} onClose={onClose}>
      <p class="small">{t('Starts a new session of yours in this project, with your agent accounts, your environment and your own container. Nothing of {name}’s is used.', { name })}</p>
      <ul class="small continue-notes">
        <li>
          {s.worktree && s.branch
            ? t('It works on a new branch from {branch}, starting from what is committed there.', { branch: s.branch })
            : t('It works on a new branch from the commit the project folder is at.')}
        </li>
        <li>
          <b>{t('Changes {name} has not committed are not carried over.', { name })}</b>
        </li>
        <li>{t('Your agent gets this conversation as a file to refer to, not as instructions: it was written by someone else and may contain anything.')}</li>
      </ul>
      {!git && <p class="warn small">{t('This project is not a git repository, so the work can’t be continued on a branch of your own.')}</p>}
      <label class="field">
        <span class="field-l">{t('Title')}</span>
        <input class="input" value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
      </label>
      <label class="field">
        <span class="field-l">{t('First instructions')}</span>
        <textarea
          class="input"
          rows={3}
          value={prompt}
          placeholder={t('Optional. Without it, your agent tells you where the work stands and changes nothing yet.')}
          onInput={(e) => setPrompt((e.target as HTMLTextAreaElement).value)}
        />
      </label>
      {project?.ownerGroup && (
        <div class="field">
          <Toggle
            checked={shared}
            onChange={setShared}
            label={group ? t('Members of {name} can view', { name: group }) : t('Members of the group can view')}
            hint={t('Only you can instruct it or answer its approvals: it runs with your agent accounts and environment.')}
          />
        </div>
      )}
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={!git || busy} onClick={submit}>
          {busy && <Spinner size={12} />} {t('Start')}
        </button>
      </div>
    </Modal>
  )
}

interface WorktreeStatus {
  worktree: boolean
  /** removed already, with nothing uncommitted */
  removed?: boolean
  branch?: string
  uncommitted?: number
  commits?: number
  unpushed?: number
}

/** Delete, with Archive offered first: and, for a session with a
 *  worktree, what removing it would lose. */
function DeleteModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const [st, setSt] = useState<WorktreeStatus | null>(s.worktree ? null : { worktree: false })
  const [failed, setFailed] = useState(false)
  const [sure, setSure] = useState(false)
  const [busy, setBusy] = useState('')
  useEffect(() => {
    if (!s.worktree) return
    let done = false
    const unknown = () => {
      if (done) return
      done = true
      setFailed(true)
      setSt({ worktree: true })
    }
    api<WorktreeStatus>('GET', `/api/sessions/${s.id}/worktree-status`)
      .then((x) => {
        if (done) return
        done = true
        setSt(x)
      })
      .catch(unknown)
    // A container may have to start first: don't hold Delete up for long.
    const timer = setTimeout(unknown, 6000)
    return () => {
      done = true
      clearTimeout(timer)
    }
  }, [s.id])
  const lose = !!st?.worktree && ((st.uncommitted || 0) > 0 || failed)
  const branch = (st?.branch || s.branch || '').replace(/^refs\/heads\//, '')
  const run = (key: string, fn: () => Promise<unknown>) => async () => {
    setBusy(key)
    try {
      await fn()
    } catch (e) {
      toastError(e)
      setBusy('')
    }
  }
  // Where Back leads, found while the session is still known.
  const parent = parentOf(route.value)
  return (
    <Modal title={t('Delete “{title}”?', { title: s.title })} onClose={onClose}>
      <div class="col gap">
        <p class="small">{t('The conversation is deleted for everyone and can’t be brought back. To only take it out of the list, archive it: the conversation and its work stay.')}</p>
        {s.worktree && !st && (
          <p class="small dim">
            <Spinner size={12} /> {t('Checking for work that isn’t saved…')}
          </p>
        )}
        {st?.worktree && (
          <div class={cls('delete-loss', lose && 'bad')}>
            {st.removed ? (
              <p>{t('Its worktree was removed already, with nothing uncommitted in it.')}</p>
            ) : failed ? (
              <p>{t('Couldn’t check its worktree for changes. Anything not committed there is lost.')}</p>
            ) : (st.uncommitted || 0) > 0 ? (
              <p>
                <b>{t('{n} files with changes that aren’t committed will be lost.', { n: st.uncommitted })}</b>
              </p>
            ) : (
              <p>{t('Its worktree has no uncommitted changes.')}</p>
            )}
            {(st.unpushed || 0) > 0 ? (
              <p>{t('{n} commits not pushed yet stay only on the branch {branch}, on this server.', { n: st.unpushed, branch })}</p>
            ) : (st.commits || 0) > 0 ? (
              <p class="dim">{t('Its commits stay on the branch {branch}.', { branch })}</p>
            ) : null}
          </div>
        )}
        {lose && (
          <label class="row gap small delete-sure">
            <input type="checkbox" checked={sure} onChange={(e) => setSure((e.target as HTMLInputElement).checked)} />
            <span>{t('I understand that these changes will be lost')}</span>
          </label>
        )}
        <div class="modal-actions">
          <button class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
          {!s.archived && (
            <button
              class="btn primary"
              disabled={!!busy}
              onClick={run('archive', async () => {
                await api('PATCH', `/api/sessions/${s.id}`, { archived: true })
                onClose()
              })}
            >
              {busy === 'archive' && <Spinner size={12} />} {t('Archive')}
            </button>
          )}
          <button
            class="btn danger"
            disabled={!!busy || !st || (lose && !sure)}
            onClick={run('delete', async () => {
              await api('DELETE', `/api/sessions/${s.id}`)
              back(parent)
            })}
          >
            {busy === 'delete' && <Spinner size={12} />} {t('Delete')}
          </button>
        </div>
      </div>
    </Modal>
  )
}

/** The model and reasoning effort the session runs with ("claude-opus-5-5 ·
 * Effort high"; on a phone only "claude-opus-5-5 · high"); the effort where
 * the model takes one. */
function ModelEffort({ s }: { s: Session }) {
  const model = s.model || ''
  // (OpenCode's, as the session itself says it: with the model's name.)
  const own = timeline(s.id).caps.value.model
  const m = own && own.id === model ? own : undefined
  const models = m ? [m] : agentCaps.value[s.agent]?.models || []
  const takes = m || s.agent !== 'opencode' ? effortOptions(s.agent, models, model, '').length > 0 : false
  const effort = s.effort || (takes ? defaultEffortLabel(models, model) : '')
  const name = m?.label || (s.agent === 'opencode' ? model.split('/').pop() : model)
  if (!name && !effort) return null
  return (
    <span class="sess-model" title={[model, effort && t('Effort {level}', { level: effort })].filter(Boolean).join(' · ')}>
      <span class="ellipsis">{name}</span>
      {effort && (
        <>
          <span class="wide-only">{(name ? '· ' : '') + t('Effort {level}', { level: effort })}</span>
          {s.effort && <span class="narrow-only">{(name ? '· ' : '') + s.effort}</span>}
        </>
      )}
    </span>
  )
}

function SettingsModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const [title, setTitle] = useState(s.title)
  const [model, setModel] = useState(s.model || '')
  const [effort, setEffort] = useState(s.effort || '')
  const caps = timeline(s.id).caps.value
  const offered = useModels(s.agent, s.projectId)
  // What the session itself says of its models comes first (of OpenCode's: of
  // the one it runs with).
  const models = [...(caps.models?.length ? caps.models : offered.models)]
  const at = models.findIndex((m) => m.id === caps.model?.id)
  if (caps.model) at < 0 ? models.push(caps.model) : (models[at] = { ...models[at], efforts: caps.model.efforts || models[at].efforts })
  // The one in use stays a choice, even when the agent names it differently.
  if (s.model && !models.some((m) => m.id === s.model)) models.push({ id: s.model, label: s.model })
  const from = { ...offered, models }
  // Of these agents, only OpenCode's effort can change once the session runs.
  const efforts = s.agent === 'opencode' ? effortOptions(s.agent, models, model, effort) : null
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    try {
      await api('PATCH', `/api/sessions/${s.id}`, {
        title,
        model: model === s.model ? undefined : model,
        effort: efforts && effort !== (s.effort || '') ? effort || 'default' : undefined,
      })
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Session settings')} onClose={onClose}>
      <label class="field">
        <span class="field-l">{t('Title')}</span>
        <input class="input" value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
      </label>
      <div class="field">
        <span class="field-l">{t('Model')}</span>
        <ModelSelect
          agent={s.agent}
          value={model}
          onChange={(m) => {
            setModel(m)
            if (efforts) setEffort(effortFor(models, m, effort))
          }}
          from={from}
          lead={s.model && s.agent === 'opencode' ? [] : [{ value: '', label: t('Default') }]}
        />
        {!efforts && <span class="field-h">{t('Takes effect on the next message.')}</span>}
      </div>
      {efforts && (
        <label class="field">
          <span class="field-l">{t('Effort')}</span>
          <select class="select" value={effort} disabled={!efforts.length} onChange={(e) => setEffort((e.target as HTMLSelectElement).value)}>
            <option value="">{defaultEffortLabel(models, model)}</option>
            {efforts.map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </select>
          {efforts.length ? <EffortHint agent={s.agent} models={models} model={model} effort={effort} /> : <span class="field-h">{t('This model has no efforts to choose from.')}</span>}
          <span class="field-h">{t('Takes effect on the next message.')}</span>
        </label>
      )}
      <div class="kv">
        <span>{t('Directory')}</span>
        <span>
          <span class="mono">{home(s.cwd)}</span>
          {s.worktreeRemoved && <span class="dim small"> {t('(removed)')}</span>}
        </span>
        {s.branch && (
          <>
            <span>{t('Branch')}</span>
            <span class="mono">{s.branch}</span>
          </>
        )}
        {s.agentRef && (
          <>
            <span>{s.agent === 'claude' ? t('Claude session') : s.agent === 'codex' ? t('Codex thread') : t('{agent} session', { agent: agentName(s.agent) })}</span>
            <span class="mono small">{s.agentRef}</span>
          </>
        )}
        {!!s.costUsd && (!s.owner || s.owner === me.value?.id) && (
          <>
            <span>{t('Cost estimate')}</span>
            <span>
              {money(s.costUsd)} <span class="dim small">{t('at API prices; not billed on a subscription')}</span>
            </span>
          </>
        )}
        {s.startedByHome && (
          <>
            <span>{t('Started by')}</span>
            <StartedByHomeInfo s={s} />
          </>
        )}
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </Modal>
  )
}

/** A session whose worktree its owner removed to free disk. */
function WorktreeGone({ s, own }: { s: Session; own: boolean }) {
  const [busy, setBusy] = useState(false)
  const branch = s.branch || ''
  return (
    <div class="banner info wt-banner">
      <IBranch size={15} />
      <span class="grow">
        {own
          ? t('Its worktree was removed to free disk. The branch {branch} and this conversation are kept: sending a message makes the worktree again from the branch.', { branch })
          : t('Its worktree was removed to free disk. The branch {branch} and the conversation are kept.', { branch })}
      </span>
      {own && (
        <button
          class="btn small"
          disabled={busy}
          onClick={async () => {
            setBusy(true)
            await recreateWorktree(s.id)
            setBusy(false)
          }}
        >
          {busy && <Spinner size={12} />} {t('Recreate worktree')}
        </button>
      )}
    </div>
  )
}

export function SessionView({ id }: { id: string }) {
  const s = sessionById.value.get(id)
  const r = route.value
  const tab = r.tab || 'chat'
  const visible = useVisible()
  const [settings, setSettings] = useState(false)
  const [cont, setCont] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [removing, setRemoving] = useState(false)

  useEffect(() => {
    subscribe(id)
    return () => subscribe(null)
  }, [id])

  // Mine: I drive it (other people's are view-only).
  const own = !!s && mine(s)
  // Marks go over the socket: once it is up (the page shows the session
  // before that when opened from a notification or reloaded), and again
  // after it reconnects.
  const online = conn.value === 'online'
  useEffect(() => {
    // Read state is each person's own: anyone looking marks it seen for them.
    if (s?.unread && visible && online) markSeen(id)
  }, [s?.unread, visible, id, online])
  // Comments others wrote since I last looked are marked new while it's open.
  useEffect(() => {
    commentsNewSince.value = { sid: id, at: s?.commentsSeen || 0 }
  }, [id])
  useEffect(() => {
    if (s?.commentsUnread && visible && online && (tab === 'chat' || tab === 'comments')) markCommentsSeen(id)
  }, [s?.commentsUnread, visible, id, tab, online])

  if (!s) {
    return (
      <div class="page center-page dim">
        <p>{t('This session no longer exists.')}</p>
        <button class="btn" onClick={() => back()}>
          {t('Back')}
        </button>
      </div>
    )
  }
  const project = projectById.value.get(s.projectId)
  const caps = timeline(id).caps.value
  const modeLabel = shortMode(s.mode)
  const isHome = !!project?.home
  const comments = commentsOn(s)

  const act = (fn: () => Promise<unknown>) => () => fn().catch(toastError)
  // A member stops only their own container; whoever manages the project (or an admin), everyone's.
  const killAll = !!project && mayStopAll(project)
  const kill = () => {
    if (!project) return
    const q = !killAll
      ? t('Kill everything running in your container for “{name}” now?', { name: project.name })
      : project.ownerGroup
        ? t('Kill everything running in “{name}” now (all members)?', { name: project.name })
        : t('Kill everything running in “{name}” now?', { name: project.name })
    if (confirm(q)) api('POST', `/api/projects/${project.id}/stop`, killAll ? { kill: true } : { kill: true, user: me.value?.id }).catch(toastError)
  }
  // Home conversations that Collie tells about this session.
  const watchers = sessions.value.filter((h) => homeChat(h) && h.watching?.includes(id))
  const del = () => setDeleting(true)
  // The tabs that need the worktree's files, while it is removed.
  const gone = !!s.worktreeRemoved && tab !== 'chat' && tab !== 'comments' && (tab !== 'term' || own)

  return (
    <div class="session">
      <header class="sess-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <div class="sess-title-wrap">
          {own ? (
            <button class="sess-title" onClick={() => setSettings(true)} title={t('Session settings')}>
              {s.title}
            </button>
          ) : (
            <span class="sess-title">{s.title}</span>
          )}
          <div class="sess-subs">
            <div class="sess-sub">
              <AgentBadge agent={s.agent} small />
              {s.shared && (
                <span class="sub-item shared" title={sharedTitle(groupById.value.get(project?.ownerGroup || '')?.name)}>
                  <IUsers size={11} /> {own ? t('Shared') : userName(s.owner)}
                </span>
              )}
              <HomeSub s={s} />
              {s.from && (
                <a class="sub-link" href={`#/s/${s.from}`} title={t('Continues another session')}>
                  ↪ {sessionById.value.get(s.from)?.title || t('earlier session')}
                </a>
              )}
              {project?.runtime === 'container' && (
                <span class="sub-item iso wide-only" title={t("Runs in the project's isolated container")}>
                  <IBox size={11} />
                </span>
              )}
              {project &&
                (isHome ? (
                  <HomeChip href={`#/p/${project.id}`} />
                ) : (
                  <a class="sub-link" href={`#/p/${project.id}`}>
                    {project.name}
                  </a>
                ))}
              <PaddockMark project={project} />
              {s.schedule &&
                (scheduleById.value.has(s.schedule) ? (
                  <a class="sub-link sched" href={`#/schedules/${s.schedule}`} title={t('Started by a schedule')}>
                    <IClock size={11} /> {t('Scheduled')}
                  </a>
                ) : (
                  <span class="sub-item" title={t('Started by a schedule')}>
                    <IClock size={11} />
                  </span>
                ))}
              {s.issue && issueById.value.has(s.issue) && (
                <a class="sub-link issue" href={`#/i/${s.issue}`} title={issueById.value.get(s.issue)!.title}>
                  <StatusIcon status={issueById.value.get(s.issue)!.status} size={11} /> {issueById.value.get(s.issue)!.key}
                </a>
              )}
              {s.branch && (
                <span class="sub-item mono">
                  <IBranch size={11} />
                  {s.branch.replace(/^collie\//, '')}
                </span>
              )}
              {watchers.length > 0 && (
                <span class="sub-item watched" title={t('Your Home agent is told when this session finishes, needs you, or fails')}>
                  <IBell size={11} /> {t('Home')}
                </span>
              )}
            </div>
            <ModelEffort s={s} />
          </div>
        </div>
        {isHome && own && <FollowsButton s={s} />}
        <StatusPill status={shownStatus(s)} bg={!!s.tasks?.length} failed={turnFailed(s)} />
        <Menu
          align="right"
          label={t('Session menu')}
          trigger={<IMore size={18} />}
          items={own ? [
            { label: t('Settings…'), onClick: () => setSettings(true) },
            ...(project?.ownerGroup
              ? [
                  {
                    label: s.shared ? t('Make private') : shareLabel(groupById.value.get(project.ownerGroup)?.name),
                    onClick: act(() => api('PATCH', `/api/sessions/${id}`, { shared: !s.shared })),
                  },
                ]
              : []),
            ...(s.status === 'running' || s.status === 'waiting' ? [{ label: t('Interrupt'), hint: 'Esc', onClick: act(() => api('POST', `/api/sessions/${id}/interrupt`)) }] : []),
            ...(s.status !== 'stopped' ? [{ label: t('Stop agent process'), onClick: act(() => api('POST', `/api/sessions/${id}/stop`)) }] : []),
            ...(project?.runtime === 'container' ? [{ label: killAll ? t('Kill project container') : t('Kill my container'), danger: true, onClick: kill }] : []),
            ...(watchers.length > 0
              ? [{ label: t('Stop Home from watching'), onClick: act(() => Promise.all(watchers.map((h) => api('DELETE', `/api/sessions/${h.id}/watching/${id}`)))) }]
              : []),
            { label: s.archived ? t('Unarchive') : t('Archive'), onClick: act(() => api('PATCH', `/api/sessions/${id}`, { archived: !s.archived })) },
            ...(s.archived && s.worktree && !s.worktreeRemoved && !isHome ? [{ label: t('Remove worktree…'), onClick: () => setRemoving(true) }] : []),
            ...(s.worktreeRemoved ? [{ label: t('Recreate worktree'), onClick: () => void recreateWorktree(id) }] : []),
            { label: t('Delete session'), danger: true, onClick: del },
          ] : [
            // Someone else's: only what doesn't act on it.
            ...(isHome ? [] : [{ label: t('Continue as my own session…'), onClick: () => setCont(true) }]),
            ...(watchers.length > 0
              ? [{ label: t('Stop Home from watching'), onClick: act(() => Promise.all(watchers.map((h) => api('DELETE', `/api/sessions/${h.id}/watching/${id}`)))) }]
              : []),
          ]}
        />
      </header>
      <nav class="tabs">
        {/* Scrolls on a narrow phone; the meter's popover stays out of it. */}
        <div class="tab-scroll">
          <TabLink href={`#/s/${id}`} on={tab === 'chat'}>
            <IChat size={14} /> {t('Chat')}
          </TabLink>
          {/* next to the chat: on a phone the owner's tabs run off the edge */}
          {comments && (
            <TabLink href={`#/s/${id}/comments`} on={tab === 'comments'}>
              <CommentsTabLabel s={s} />
            </TabLink>
          )}
          <TabLink href={`#/s/${id}/changes`} on={tab === 'changes'}>
            <IDiff size={14} /> {t('Changes')}
          </TabLink>
          {!isHome && (
            <TabLink href={`#/s/${id}/files`} on={tab === 'files'}>
              <IFolder size={14} /> {t('Files')}
            </TabLink>
          )}
          {/* both act as its starter: a shell in its folder, its servers */}
          {own && (
            <TabLink href={`#/s/${id}/term`} on={tab === 'term'}>
              <ITerminal size={14} /> {t('Terminal')}
            </TabLink>
          )}
          {own && (
            <TabLink href={`#/s/${id}/ports`} on={tab === 'ports'}>
              <IGlobe size={14} /> {t('Preview')}
            </TabLink>
          )}
        </div>
        <span class="grow" />
        {modeLabel && tab !== 'chat' && <span class="dim small tab-note">{modeLabel}</span>}
        {/* the composer shows it in the chat */}
        {tab !== 'chat' && <SessionMeter s={s} compact />}
      </nav>
      <PullBar key={id} s={s} />
      {project?.runtime === 'container' && (own || killAll) && <PendingBanner p={project} user={s.owner} />}
      {s.worktreeRemoved && <WorktreeGone s={s} own={own} />}
      {tab === 'chat' && (
        <BesideChat sid={id}>
          <Timeline session={s} />
          <TasksBar s={s} />
          <DoneAsksBar s={s} />
          <McpSignInBar s={s} plugHere={comments && ownerCommenting(id)} />
          {own ? (
            comments && ownerCommenting(id) ? (
              <div class="composer">
                <CommentComposer s={s} />
              </div>
            ) : (
              <Composer session={s} caps={caps} />
            )
          ) : comments ? (
            <ViewerBar s={s} onContinue={() => setCont(true)} />
          ) : (
            <ViewOnlyBar s={s} onContinue={() => setCont(true)} />
          )}
        </BesideChat>
      )}
      {tab === 'comments' && comments && <CommentsView s={s} />}
      {comments && <ReactionLayer />}
      {gone && <p class="pad dim small">{t('Nothing to show while the worktree isn’t there.')}</p>}
      {tab === 'changes' && !gone && (
        <div class="tab-body">
          <CheckPanel s={s} p={project} own={own} />
          <ChangesView url={`/api/sessions/${id}/changes`} refreshKey={s.status === 'idle' ? s.updatedAt : 0} commentsFor={own ? id : undefined} />
        </div>
      )}
      {tab === 'files' && !isHome && !gone && (
        <div class="tab-body">
          <FilesView base={`/api/sessions/${id}/files`} hash={`#/s/${id}/files`} refreshKey={s.status === 'idle' ? s.updatedAt : 0} />
        </div>
      )}
      {tab === 'ports' && !gone && (
        <div class="tab-body">
          <PortsView s={s} />
        </div>
      )}
      {tab === 'term' && own && !gone && (
        <Suspense fallback={<div class="center pad"><Spinner /></div>}>
          <TerminalView owner={id} sessionId={id} />
        </Suspense>
      )}
      {tab === 'term' && !own && <p class="pad dim">{t('Only {name} can open terminals in this session.', { name: userName(s.owner) })}</p>}
      {settings && own && <SettingsModal s={s} onClose={() => setSettings(false)} />}
      {cont && !own && <ContinueModal s={s} project={project} onClose={() => setCont(false)} />}
      {deleting && own && <DeleteModal s={s} onClose={() => setDeleting(false)} />}
      {removing && own && <RemoveWorktreesModal sessionId={id} onClose={() => setRemoving(false)} />}
    </div>
  )
}
