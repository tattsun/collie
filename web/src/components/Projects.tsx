import { signal } from '@preact/signals'
import { lazy, Suspense } from 'preact/compat'
import { useEffect, useMemo, useState } from 'preact/hooks'
import type { Project, Session } from '../types'
import { api } from '../api'
import { projectSessions, toggled } from '../archived'
import { back, backTo, desktop, go, groupById, groups, issues, me, narrow, ownerLabel, whereLabel, paddocks, projectById, projectManager, projects, root, rootBase, route, sandbox, sessions, shownStatus, toastError, turnFailed } from '../store'
import { ago, cls, home } from '../util'
import { ChangesView } from './Changes'
import { FilesView } from './Files'
import { AgentBadge, Segmented, StatusDot, TabLink, Toggle } from './ui'
import { Archivable } from './Archive'
import { HomeMark, WhoMark } from './Marks'
import { IBack, IBox, IClock, IDiff, IFolder, IHome, IIssues, IList, ILock, IPlus, ISettings, ITerminal, ITrash, Spinner } from './icons'
import { IssueBoard, NewIssueModal, hasIssues } from './Issues'
import { ProjectSettings } from './ProjectSettings'
import { ConnSelect, loadMyGitHub, type MyGitHub } from './GitHub'
import { t, ts } from '../i18n'
import { PaddockHomeIntro, PaddockMark, paddockName } from './Paddocks'
import { PaddockHomes } from './HomeRows'
import { HomeClaudeAccount } from './ClaudeAccounts'

const TerminalView = lazy(() => import('./Terminal').then((m) => ({ default: m.TerminalView })))

type Kind = 'empty' | 'clone' | 'existing'

export function NewProjectForm({ onDone }: { onDone?: (p: Project) => void }) {
  const [kind, setKind] = useState<Kind>('empty')
  const admin = !!me.value?.admin
  const myGroups = groups.value.filter((g) => g.myRole)
  const [group, setGroup] = useState(() => route.value.query.get('group') || '')
  const base = group ? `${rootBase.value}/groups/${groupById.value.get(group)?.name || ''}` : root.value
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [path, setPath] = useState('')
  const [git, setGit] = useState(true)
  const [isolated, setIsolated] = useState(sandbox.value.available)
  const [busy, setBusy] = useState(false)
  const [dirs, setDirs] = useState<string[]>([])
  // Which GitHub connection clones (and the project then uses): "" = the default.
  const [gh, setGh] = useState<MyGitHub | null>(null)
  const [ghConn, setGhConn] = useState('')
  // Where a clone runs: in the user's container unless the project runs on the host.
  const inContainer = isolated || !admin
  // The paddock it goes into: one of its owner's ("" the default one).
  const [paddock, setPaddock] = useState(() => route.value.query.get('paddock') || '')
  const paddockChoices = sandbox.value.available ? paddocks.value.filter((pd) => (group ? pd.ownerGroup === group : !pd.ownerGroup && pd.ownerUser === me.value?.id)) : []
  const inPaddock = paddockChoices.some((pd) => pd.id === paddock) ? paddock : ''

  useEffect(() => {
    if (kind === 'existing') api<{ dirs: string[] }>('GET', '/api/dirs').then((d) => setDirs(d.dirs)).catch(() => {})
    if (kind === 'clone' && !gh) loadMyGitHub().then(setGh).catch(() => {})
  }, [kind])

  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    try {
      const p = await api<Project>('POST', '/api/projects', {
        kind,
        name,
        url,
        path,
        git,
        group,
        runtime: isolated || !admin ? 'container' : 'host',
        github: kind === 'clone' ? ghConn : '',
        paddock: inPaddock,
      })
      setName('')
      setUrl('')
      setPath('')
      onDone?.(p)
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form class="card form" onSubmit={submit}>
      <Segmented<Kind>
        value={kind}
        onChange={setKind}
        options={[
          { value: 'empty', label: t('New folder') },
          { value: 'clone', label: t('Clone repo') },
          ...(admin ? [{ value: 'existing' as Kind, label: t('Existing folder') }] : []),
        ]}
      />
      {kind === 'clone' && (
        <label class="field">
          <span class="field-l">{t('Repository URL')}</span>
          <input class="input mono" value={url} placeholder={inContainer ? 'https://github.com/you/repo.git' : 'git@github.com:you/repo.git'} autoCapitalize="off" autoCorrect="off" spellcheck={false} onInput={(e) => setUrl((e.target as HTMLInputElement).value)} />
          <span class="field-h">{inContainer ? t('https:// only. Cloned inside your container for the project, where private GitHub repositories use your GitHub connection (Account → Agent accounts) or a GH_TOKEN.') : t("Cloned on the server with the server user's git setup and your environment, where private GitHub repositories use your GitHub connection (Account → Agent accounts) or a GH_TOKEN.")}</span>
        </label>
      )}
      {kind === 'clone' && gh && !!gh.conns?.length && (
        <label class="field">
          <span class="field-l">{t('GitHub account')}</span>
          <ConnSelect d={gh} value={ghConn} onChange={setGhConn} paddock={inPaddock} />
          <span class="field-h">
            {inPaddock
              ? t('Clones with this account, which your agents then use in the project. In a paddock, the default is the connection you chose for the paddock (none until you do); another one asks for your passkey.')
              : t('Clones with this account, which your agents then use in the project. Change it later in the project’s Settings.')}
          </span>
        </label>
      )}
      {kind === 'existing' ? (
        <label class="field">
          <span class="field-l">{t('Path on the server')}</span>
          <input class="input mono" value={path} list="dir-suggest" placeholder={t('{home}/my-app or /srv/code/app', { home: home(root.value) })} autoCapitalize="off" autoCorrect="off" spellcheck={false} onInput={(e) => setPath((e.target as HTMLInputElement).value)} />
          <datalist id="dir-suggest">
            {dirs.map((d) => (
              <option key={d} value={d} />
            ))}
          </datalist>
          {dirs.length > 0 && (
            <div class="suggest">
              {dirs.slice(0, 12).map((d) => (
                <button type="button" key={d} class="chip" onClick={() => setPath(d)}>
                  {d.split('/').pop()}
                </button>
              ))}
            </div>
          )}
        </label>
      ) : (
        <label class="field">
          <span class="field-l">{t('Name')} {kind === 'clone' && <span class="dim">{t('(optional)')}</span>}</span>
          <input class="input" value={name} placeholder={kind === 'clone' ? t('derived from the URL') : 'my-app'} autoCapitalize="off" autoCorrect="off" spellcheck={false} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
          <span class="field-h mono">
            {home(base)}/{name || (kind === 'clone' ? '<repo>' : '<name>')}
          </span>
        </label>
      )}
      {kind === 'empty' && <Toggle checked={git} onChange={setGit} label={t('Initialize a git repository')} />}
      {myGroups.length > 0 && (
        <label class="field">
          <span class="field-l">{t('Owner')}</span>
          <select class="select" value={group} onChange={(e) => setGroup((e.target as HTMLSelectElement).value)}>
            <option value="">{t('Me (personal)')}</option>
            {myGroups.map((g) => (
              <option key={g.id} value={g.id}>
                {t('Group: {name}', { name: g.name })}
              </option>
            ))}
          </select>
          {group && <span class="field-h">{t('Shared with every member of the group.')}</span>}
        </label>
      )}
      {paddockChoices.length > 0 && (
        <label class="field">
          <span class="field-l">{t('Paddock')}</span>
          <select class="select" value={inPaddock} onChange={(e) => setPaddock((e.target as HTMLSelectElement).value)}>
            <option value="">{t('The default paddock')}</option>
            {paddockChoices.map((pd) => (
              <option key={pd.id} value={pd.id}>
                🔒 {pd.name}
              </option>
            ))}
          </select>
          <span class="field-h">{inPaddock ? t('Only this paddock’s Home sees it, from the start.') : t('The Home of the default paddock sees it.')}</span>
        </label>
      )}
      {admin && <Toggle
        checked={isolated && sandbox.value.available}
        disabled={!sandbox.value.available}
        onChange={setIsolated}
        label={t('Run agents in an isolated container (recommended)')}
        hint={
          sandbox.value.available
            ? t('Its own sandbox with resource limits, only this folder visible, no LAN/tailnet access.')
            : t('Needs podman on the server.')
        }
      />}
      <div class="modal-actions">
        <button class="btn primary" type="submit" disabled={busy}>
          {busy && <Spinner size={12} />}
          {kind === 'clone' ? t('Clone') : kind === 'existing' ? t('Add project') : t('Create project')}
        </button>
      </div>
    </form>
  )
}

export function ProjectsPage() {
  const r = route.value
  const [showNew, setShowNew] = useState(r.query.get('new') === '1' || projects.value.length === 0)
  useEffect(() => {
    if (r.query.get('new') === '1') setShowNew(true)
  }, [r.query.get('new')])
  return (
    <div class="page page-pad narrow">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Projects')}</h1>
        <span class="grow" />
        {!showNew && (
          <button class="btn primary small" onClick={() => setShowNew(true)}>
            <IPlus size={15} /> {t('New project')}
          </button>
        )}
      </div>
      {showNew && (
        <NewProjectForm
          onDone={(p) =>
            // Opened from the new-session screen: back to it, with the project
            // selected. Otherwise the form makes way for a new session in it.
            r.query.get('from') === 'new' ? backTo(`#/new?project=${p.id}`) : go(`#/new?project=${p.id}`, { replace: true })
          }
        />
      )}
      <div class="plist">
        {projects.value.map((p) => (
          <a key={p.id} class="card prow-card" href={`#/p/${p.id}`}>
            <IFolder size={18} />
            <div class="grow">
              <div class="b">{p.name}</div>
              <div class="dim small mono">{(p.elsewhere ? whereLabel(p) + ' · ' : '') + home(p.path)}</div>
              {p.status === 'error' && <div class="err small">{ts(p.error || '')}</div>}
            </div>
            {p.runtime === 'container' && (
              <span class="chip" title={t('Isolated container')}>
                <IBox size={12} />
              </span>
            )}
            {p.status === 'cloning' ? <Spinner /> : p.git ? <span class="chip">git</span> : null}
          </a>
        ))}
      </div>
    </div>
  )
}

/** The projects (and Homes) whose page also shows the archived sessions.
 *  Each page's button is for its own list: not for the other projects', nor
 *  for the sidebar's, which can be on the screen as well. Kept here, not in
 *  the page: opening an archived session and coming back finds it still shown. */
const archivedShown = signal<ReadonlySet<string>>(new Set())

/** A session's row on its project's page. */
function ProjectSession({ s }: { s: Session }) {
  return (
    <Archivable s={s} card>
      <a href={`#/s/${s.id}`} class={cls('card prow-card', s.archived && 'archived')}>
        <StatusDot status={shownStatus(s)} unread={s.unread} failed={turnFailed(s)} />
        <div class="grow minw0">
          <div class="b ellipsis">{s.title}</div>
          <div class="dim small ellipsis">
            <WhoMark s={s} />
            {s.preview || s.branch}
          </div>
        </div>
        <HomeMark s={s} size={13} />
        {s.schedule && (
          <span class="dim" title={t('Started by a schedule')}>
            <IClock size={13} />
          </span>
        )}
        <AgentBadge agent={s.agent} small />
        <span class="dim small sw-hide">{ago(s.updatedAt)}</span>
      </a>
    </Archivable>
  )
}

export function ProjectPage({ id }: { id: string }) {
  const p = projectById.value.get(id)
  const r = route.value
  const tab = r.tab || 'sessions'
  const [newIssue, setNewIssue] = useState(false)
  const showArchived = archivedShown.value.has(id)
  const { active, archived, archivedCount } = useMemo(() => projectSessions(sessions.value, id, showArchived), [sessions.value, id, showArchived])
  const count = active.length + archivedCount
  if (!p) {
    return (
      <div class="page center-page dim">
        <p>{t('Project not found.')}</p>
        <button class="btn" onClick={() => back()}>
          {t('Back')}
        </button>
      </div>
    )
  }
  const remove = async () => {
    const m = issues.value.filter((x) => x.projectId === id).length
    if (!confirm(t('Remove project “{name}” from Collie?\n\nIts {n} session(s), its {m} issue(s) and its schedules are deleted, for everyone. Files in {path} are NOT touched.', { name: p.name, n: count, m, path: p.path }))) return
    try {
      await api('DELETE', `/api/projects/${id}`)
      back()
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
        {p.home ? (
          <div class="sess-title-wrap">
            <div class="sess-title static">
              {p.paddock ? (
                <>
                  <ILock size={16} /> {t('Home · {name}', { name: paddockName(p.paddock) })}
                </>
              ) : (
                <>
                  <IHome size={16} /> {t('Home')}
                </>
              )}
            </div>
            <div class="sess-sub">
              <span class="sub-item">{p.paddock ? t('Sees only the projects in {name}', { name: paddockName(p.paddock) }) : t('Talk about anything · coordinate your projects')}</span>
            </div>
          </div>
        ) : (
        <div class="sess-title-wrap">
          <div class="sess-title static">{p.name}</div>
          <div class="sess-sub">
            <span class={cls('sub-item', p.runtime === 'container' && 'iso')}>
              {p.runtime === 'container' ? (
                <>
                  <IBox size={11} /> {t('isolated')}
                </>
              ) : (
                t('host')
              )}
            </span>
            {ownerLabel(p) && <span class="sub-item">{ownerLabel(p)}</span>}
            {p.paddock && (
              <span class="sub-item">
                <PaddockMark project={p} link />
              </span>
            )}
            {p.elsewhere && (
              <span class={cls('sub-item where', p.elsewhere.offline && 'warn')} title={t('Runs on another server')}>
                {whereLabel(p)}
              </span>
            )}
            <span class="sub-item mono">{home(p.path)}</span>
            {p.status === 'cloning' && (
              <span class="sub-item">
                <Spinner size={10} /> {t('cloning')}
              </span>
            )}
            {p.status === 'error' && <span class="sub-item err">{t('clone failed')}</span>}
          </div>
        </div>
        )}
        {/* On the Issues tab its button makes an issue, as on the Issues
            page: the list, where phones start, has no column + for it. */}
        {tab === 'issues' && hasIssues(p) ? (
          <button type="button" class="btn primary small" onClick={() => setNewIssue(true)}>
            <IPlus size={15} /> {t('Issue')}
          </button>
        ) : (
          <button class="btn primary small" onClick={() => go(`#/new?project=${id}`)} disabled={p.status === 'cloning' || p.status === 'error'}>
            <IPlus size={15} /> {p.home ? t('New chat') : t('Session')}
          </button>
        )}
      </header>
      {newIssue && <NewIssueModal projectId={id} onClose={() => setNewIssue(false)} />}
      <nav class="tabs">
        <TabLink href={`#/p/${id}`} on={tab === 'sessions'}>
          <IList size={14} /> {t('Sessions')}
        </TabLink>
        {hasIssues(p) && (
          <TabLink href={`#/p/${id}/issues`} on={tab === 'issues'}>
            <IIssues size={14} /> {t('Issues')}
          </TabLink>
        )}
        {!p.home && (
          <TabLink href={`#/p/${id}/changes`} on={tab === 'changes'}>
            <IDiff size={14} /> {t('Changes')}
          </TabLink>
        )}
        {!p.home && (
          <TabLink href={`#/p/${id}/files`} on={tab === 'files'}>
            <IFolder size={14} /> {t('Files')}
          </TabLink>
        )}
        <TabLink href={`#/p/${id}/term`} on={tab === 'term'}>
          <ITerminal size={14} /> {t('Terminal')}
        </TabLink>
        {!p.home && (
          <TabLink href={`#/p/${id}/settings`} on={tab === 'settings'}>
            <ISettings size={14} /> {t('Settings')}
          </TabLink>
        )}
      </nav>
      {tab === 'sessions' && (
        <div class="tab-body page-pad">
          {p.status === 'error' && <CloneFailed key={p.id} p={p} />}
          {/* On a phone, the way to my other Homes (the sidebar has them on a computer). */}
          {p.home && !p.paddock && narrow.value && <PaddockHomes page />}
          {p.home && p.paddock && <PaddockHomeIntro p={p} />}
          {p.home && !p.paddock && !desktop.value && <HomeClaudeAccount p={p} />}
          {p.home && !p.paddock && count === 0 && (
            <div class="card home-intro">
              <p>{t('Your Home agent is for anything that is not tied to one project:')}</p>
              <ul>
                <li>{t('everyday questions and consultations')}</li>
                <li>{t('“What happened in my projects this week?” — it reads your sessions and code')}</li>
                <li>{t('“Have sample2 fix its tests” — it starts or instructs sessions in your projects')}</li>
              </ul>
              <p class="dim small">{t('It reads your projects but does not edit them; the sessions it starts do, and their approvals still come to you.')}</p>
            </div>
          )}
          {!p.home && count === 0 && <div class="dim pad">{t('No sessions in this project yet.')}</div>}
          {active.length === 0 && archivedCount > 0 && <div class="dim pad">{t('Everything here is archived.')}</div>}
          <div class="plist">
            {active.map((s) => (
              <ProjectSession key={s.id} s={s} />
            ))}
          </div>
          {archivedCount > 0 && (
            <div class="list-foot">
              <button type="button" class="btn ghost small" onClick={() => (archivedShown.value = toggled(archivedShown.value, id))}>
                {showArchived ? t('Hide archived ({n})', { n: archivedCount }) : t('Show archived ({n})', { n: archivedCount })}
              </button>
            </div>
          )}
          {/* Under the button: it stays where it was pressed, and parts the two. */}
          {archived.length > 0 && (
            <div class="plist">
              {archived.map((s) => (
                <ProjectSession key={s.id} s={s} />
              ))}
            </div>
          )}
          {/* Only its owner (a group's owners) can remove it. */}
          {!p.home && projectManager(p) && (
            <div class="danger-zone" data-at="remove-project">
              <button class="btn ghost danger small" onClick={remove}>
                <ITrash size={14} /> {t('Remove project')}
              </button>
            </div>
          )}
        </div>
      )}
      {tab === 'issues' && hasIssues(p) && (
        <div class="tab-body">
          <IssueBoard projectId={id} />
        </div>
      )}
      {tab === 'changes' && !p.home && (
        <div class="tab-body">
          <ChangesView url={`/api/projects/${id}/changes`} />
        </div>
      )}
      {tab === 'files' && !p.home && (
        <div class="tab-body">
          <FilesView base={`/api/projects/${id}/files`} hash={`#/p/${id}/files`} />
        </div>
      )}
      {tab === 'term' && (
        <Suspense fallback={<div class="center pad"><Spinner /></div>}>
          <TerminalView owner={id} projectId={id} />
        </Suspense>
      )}
      {tab === 'settings' && !p.home && (
        <div class="tab-body">
          <ProjectSettings p={p} />
        </div>
      )}
    </div>
  )
}

/** A project whose clone failed: why, and cloning it again (from the same URL or a corrected one). */
function CloneFailed({ p }: { p: Project }) {
  const isolated = p.runtime === 'container'
  const canRetry = projectManager(p) && (isolated || !!me.value?.admin)
  const [url, setUrl] = useState(p.cloneUrl || '')
  const [busy, setBusy] = useState(false)
  // The GitHub connection to clone with: the project's choice.
  const [gh, setGh] = useState<MyGitHub | null>(null)
  const [ghConn, setGhConn] = useState('')
  useEffect(() => {
    loadMyGitHub()
      .then((g) => {
        setGh(g)
        setGhConn(g.projects?.[p.id] || '')
      })
      .catch(() => {})
  }, [p.id])
  const retry = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    try {
      if (gh?.conns?.length && ghConn !== (gh.projects?.[p.id] || '')) await api('PUT', `/api/me/github/projects/${p.id}`, { id: ghConn })
      await api('POST', `/api/projects/${p.id}/clone`, { url })
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form class="card form clone-failed" onSubmit={retry}>
      <h3>{t('The clone failed')}</h3>
      <div class="error-box">{ts(p.error || '')}</div>
      <p class="dim small">
        {isolated
          ? t('The clone runs inside the container of whoever clones it, with their environment: a private GitHub repository needs their GitHub connection to reach it (Account → Agent accounts), or a GH_TOKEN that can read it in Account → My environment or in this project’s secrets (Settings).')
          : t("The clone runs on the server with the server user's git setup and the environment of whoever clones it: a private GitHub repository needs their GitHub connection to reach it (Account → Agent accounts), or a GH_TOKEN that can read it in Account → My environment or in this project’s secrets (Settings).")}
      </p>
      {canRetry ? (
        <>
          <label class="field">
            <span class="field-l">{t('Repository URL')}</span>
            <input class="input mono" value={url} autoCapitalize="off" autoCorrect="off" spellcheck={false} onInput={(e) => setUrl((e.target as HTMLInputElement).value)} />
          </label>
          {gh && !!gh.conns?.length && (
            <label class="field">
              <span class="field-l">{t('GitHub account')}</span>
              <ConnSelect d={gh} value={ghConn} onChange={setGhConn} />
            </label>
          )}
          <div class="modal-actions">
            <button class="btn primary" type="submit" disabled={busy || !url.trim()}>
              {busy && <Spinner size={12} />}
              {t('Clone again')}
            </button>
          </div>
        </>
      ) : (
        <p class="dim small">{t('Its owner can clone it again.')}</p>
      )}
    </form>
  )
}
