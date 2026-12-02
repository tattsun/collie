import { lazy, Suspense } from 'preact/compat'
import { useEffect, useState } from 'preact/hooks'
import type { Project, Session } from '../types'
import { api } from '../api'
import { back, go, groupById, homeProject, markSeen, mayStopAll, me, mine, parentOf, projectById, route, scheduleById, sessionById, sessions, subscribe, timeline, toastError, agentCaps, turnFailed, userName } from '../store'
import { Timeline } from './Timeline'
import { Composer } from './Composer'
import { TasksBar } from './Tasks'
import { ChangesView } from './Changes'
import { PortsView } from './Ports'
import { FilesView } from './Files'
import { AgentBadge, Menu, Modal, StatusPill, TabLink, Toggle } from './ui'
import { SessionMeter } from './Usage'
import { PendingBanner } from './Pending'
import { IBack, IBell, IBox, IBranch, IChat, IClock, IDiff, IEye, IFolder, IGlobe, IMore, ITerminal, IUsers, Spinner } from './icons'
import { home, money, shortMode } from '../util'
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

/** In place of the composer, in someone else's session. */
function ViewOnlyBar({ s, onContinue }: { s: Session; onContinue: () => void }) {
  const name = userName(s.owner)
  return (
    <div class="composer">
      <div class="viewonly">
        <IEye size={16} />
        <div class="viewonly-text">
          <b>{t('{name}’s session (view only)', { name })}</b>
          <span class="dim small">{t('Its agent runs with {name}’s accounts and tokens, so only {name} can instruct it or answer its approvals.', { name })}</span>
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

function SettingsModal({ s, onClose }: { s: Session; onClose: () => void }) {
  const [title, setTitle] = useState(s.title)
  const [model, setModel] = useState(s.model || '')
  const caps = timeline(s.id).caps.value
  const models = caps.models?.length ? caps.models : agentCaps.value[s.agent]?.models || []
  const save = async () => {
    try {
      await api('PATCH', `/api/sessions/${s.id}`, { title, model: model === s.model ? undefined : model })
      onClose()
    } catch (e) {
      toastError(e)
    }
  }
  return (
    <Modal title={t('Session settings')} onClose={onClose}>
      <label class="field">
        <span class="field-l">{t('Title')}</span>
        <input class="input" value={title} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
      </label>
      <label class="field">
        <span class="field-l">{t('Model')}</span>
        <input class="input" list="model-list" value={model} placeholder={t('default')} onInput={(e) => setModel((e.target as HTMLInputElement).value)} />
        <datalist id="model-list">
          {models.map((m) => (
            <option key={m.id} value={m.id}>
              {m.label}
            </option>
          ))}
        </datalist>
        <span class="field-h">{t('Takes effect on the next message.')}</span>
      </label>
      <div class="kv">
        <span>{t('Directory')}</span>
        <span class="mono">{home(s.cwd)}</span>
        {s.branch && (
          <>
            <span>{t('Branch')}</span>
            <span class="mono">{s.branch}</span>
          </>
        )}
        {s.agentRef && (
          <>
            <span>{s.agent === 'claude' ? t('Claude session') : t('Codex thread')}</span>
            <span class="mono small">{s.agentRef}</span>
          </>
        )}
        {!!s.costUsd && (
          <>
            <span>{t('Cost')}</span>
            <span>{money(s.costUsd)}</span>
          </>
        )}
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" onClick={save}>
          {t('Save')}
        </button>
      </div>
    </Modal>
  )
}

export function SessionView({ id }: { id: string }) {
  const s = sessionById.value.get(id)
  const r = route.value
  const tab = r.tab || 'chat'
  const visible = useVisible()
  const [settings, setSettings] = useState(false)
  const [cont, setCont] = useState(false)

  useEffect(() => {
    subscribe(id)
    return () => subscribe(null)
  }, [id])

  // Mine: I drive it (other people's are view-only).
  const own = !!s && mine(s)
  useEffect(() => {
    // Read state is each person's own: anyone looking marks it seen for them.
    if (s?.unread && visible) markSeen(id)
  }, [s?.unread, visible, id])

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
  const isHome = s.projectId === homeProject.value?.id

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
  const watchers = sessions.value.filter((h) => h.projectId === homeProject.value?.id && h.watching?.includes(id))
  const del = async () => {
    const wt = s.worktree ? '\n\n' + t('Its worktree checkout will be removed (the branch is kept).') : ''
    if (!confirm(t('Delete “{title}”?', { title: s.title }) + wt)) return
    // Where Back leads, found while the session is still known.
    const parent = parentOf(route.value)
    try {
      await api('DELETE', `/api/sessions/${id}`)
      back(parent)
    } catch (e) {
      toastError(e)
    }
  }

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
          <div class="sess-sub">
            <AgentBadge agent={s.agent} small />
            {s.shared && (
              <span class="sub-item shared" title={sharedTitle(groupById.value.get(project?.ownerGroup || '')?.name)}>
                <IUsers size={11} /> {own ? t('shared') : userName(s.owner)}
              </span>
            )}
            {s.from && (
              <a class="sub-link" href={`#/s/${s.from}`} title={t('Continues another session')}>
                ↪ {sessionById.value.get(s.from)?.title || t('earlier session')}
              </a>
            )}
            {project?.runtime === 'container' && (
              <span class="sub-item iso" title={t("Runs in the project's isolated container")}>
                <IBox size={11} />
              </span>
            )}
            {project && (
              <a class="sub-link" href={`#/p/${project.id}`}>
                {project.name}
              </a>
            )}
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
            {s.branch && (
              <span class="sub-item mono">
                <IBranch size={11} />
                {s.branch.replace(/^collie\//, '')}
              </span>
            )}
            {s.model && <span class="sub-item wide-only">{s.model}</span>}
            {watchers.length > 0 && (
              <span class="sub-item watched" title={t('Your Home agent is told when this session finishes, needs you, or fails')}>
                <IBell size={11} /> {t('Home')}
              </span>
            )}
          </div>
        </div>
        <StatusPill status={s.status} bg={!!s.tasks?.length} failed={turnFailed(s)} />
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
              <IGlobe size={14} /> {t('Ports')}
            </TabLink>
          )}
        </div>
        <span class="grow" />
        {modeLabel && tab !== 'chat' && <span class="dim small tab-note">{modeLabel}</span>}
        {/* the composer shows it in the chat */}
        {tab !== 'chat' && <SessionMeter s={s} />}
      </nav>
      {project?.runtime === 'container' && (own || killAll) && <PendingBanner p={project} user={s.owner} />}
      {tab === 'chat' && (
        <>
          <Timeline session={s} />
          <TasksBar s={s} />
          {own ? <Composer session={s} caps={caps} /> : <ViewOnlyBar s={s} onContinue={() => setCont(true)} />}
        </>
      )}
      {tab === 'changes' && (
        <div class="tab-body">
          <ChangesView url={`/api/sessions/${id}/changes`} refreshKey={s.status === 'idle' ? s.updatedAt : 0} />
        </div>
      )}
      {tab === 'files' && !isHome && (
        <div class="tab-body">
          <FilesView base={`/api/sessions/${id}/files`} hash={`#/s/${id}/files`} refreshKey={s.status === 'idle' ? s.updatedAt : 0} />
        </div>
      )}
      {tab === 'ports' && (
        <div class="tab-body">
          <PortsView s={s} />
        </div>
      )}
      {tab === 'term' && own && (
        <Suspense fallback={<div class="center pad"><Spinner /></div>}>
          <TerminalView owner={id} sessionId={id} />
        </Suspense>
      )}
      {tab === 'term' && !own && <p class="pad dim">{t('Only {name} can open terminals in this session.', { name: userName(s.owner) })}</p>}
      {settings && own && <SettingsModal s={s} onClose={() => setSettings(false)} />}
      {cont && !own && <ContinueModal s={s} project={project} onClose={() => setCont(false)} />}
    </div>
  )
}
