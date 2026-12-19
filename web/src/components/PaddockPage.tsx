import { useEffect, useState } from 'preact/hooks'
import type { Paddock, PaddockEnv, PaddockGitHub, Project, Session } from '../types'
import { api } from '../api'
import { back, desktop, go, groupById, loadPaddockSignIns, me, paddockById, paddockSignIns, paddocks, projects, sandbox, sessions, toast, toastError } from '../store'
import { ago, cls } from '../util'
import { t } from '../i18n'
import { IBack, IGlobe, IHome, ILock, IPlus, Spinner } from './icons'
import { Segmented } from './ui'
import { connName, GitHubFit, GitHubTokenModal, loadMyGitHub, type MyGitHub } from './GitHub'
import { HomeAnswersCard } from './HomeAnswers'
import { AntigravityCard, OpenCodeCard } from './AgentSignIns'
import { CodexCard } from './Codex'
import { openPaddockHome } from './Paddocks'
import { PaddockGitHubRule, PaddockSecretsCard } from './PaddockShared'

// One paddock's page (Account → Paddocks → a paddock): what holds for
// the whole paddock, which its owner decides (a group's owners), and
// what each member chooses for themselves there. Changes that let more
// out of the paddock ask for a passkey on the server (the page sends the
// request again once it is given).

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)

const atWork = (s: Session) => s.status === 'running' || s.status === 'starting' || !!s.tasks?.length

/** The paddock is mine to manage: my own, or a group's I own. */
export const paddockMine = (pd: Paddock) => (pd.ownerGroup ? groupById.value.get(pd.ownerGroup)?.myRole === 'owner' : pd.ownerUser === me.value?.id)

/** A project's network, as a badge: its sessions' way out. */
function NetBadge({ p }: { p: Project }) {
  if (p.runtime !== 'container') return <span class="pd-badge warn-badge">⚠ {t('Runs on the server')}</span>
  if (p.network === 'allowlist') return <span class="pd-badge ok-badge">{t('Allowlist')}</span>
  return <span class="pd-badge warn-badge">⚠ {t('Whole internet')}</span>
}

export function PaddockPage({ id }: { id: string }) {
  const pd = paddockById.value.get(id)
  if (!pd)
    return (
      <div class="page page-pad narrow">
        <div class="page-head">
          <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
            <IBack size={20} />
          </button>
          <h1>{t('Paddock')}</h1>
        </div>
        {paddocks.value.length ? <p class="dim">{t('No such paddock (any more).')}</p> : <Spinner />}
      </div>
    )
  return <PaddockPageOf key={pd.id} pd={pd} />
}

function PaddockPageOf({ pd }: { pd: Paddock }) {
  const mine = paddockMine(pd)
  const group = pd.ownerGroup ? groupById.value.get(pd.ownerGroup) : undefined
  const inIt = projects.value.filter((p) => p.paddock === pd.id && !p.home)
  const hostsOf = (x: Paddock) => (x.netAllow || []).join('\n')

  // What the page edits, until Save.
  const [name, setName] = useState(pd.name)
  const [hosts, setHosts] = useState(hostsOf(pd))
  const [homeNet, setHomeNet] = useState(pd.homeNet || '')
  const [fitOnly, setFitOnly] = useState(!!pd.githubFitOnly)
  useEffect(() => setName(pd.name), [pd.name])
  useEffect(() => setFitOnly(!!pd.githubFitOnly), [pd.githubFitOnly])
  useEffect(() => setHosts(hostsOf(pd)), [hostsOf(pd)])
  useEffect(() => setHomeNet(pd.homeNet || ''), [pd.homeNet])

  // My GitHub connection here, and how the one picked fits.
  const [gh, setGh] = useState<MyGitHub | null>(null)
  const [conn, setConn] = useState('')
  const [fit, setFit] = useState<PaddockGitHub | null>(null)
  const [checking, setChecking] = useState(false)
  const [adding, setAdding] = useState(false)
  const saved = gh?.paddocks?.[pd.id] || ''
  const loadGh = () =>
    loadMyGitHub()
      .then((g) => {
        setGh(g)
        return g
      })
      .catch(() => null)
  useEffect(() => {
    loadGh().then((g) => g && setConn(g.paddocks?.[pd.id] || ''))
  }, [pd.id])
  const checkFit = (c: string, again = false) => {
    setFit(null)
    if (!c) return
    setChecking(true)
    api<PaddockGitHub>('GET', `/api/paddocks/${pd.id}/github?conn=${encodeURIComponent(c)}${again ? '&check=1' : ''}`)
      .then(setFit)
      .catch(toastError)
      .finally(() => setChecking(false))
  }
  useEffect(() => checkFit(conn), [conn, (pd.githubOwners || []).join(','), !!pd.githubFitOnly])

  // My variables here, instead of My environment.
  const [envSaved, setEnvSaved] = useState<PaddockEnv | null>(null)
  const [env, setEnv] = useState('')
  useEffect(() => {
    api<PaddockEnv>('GET', `/api/paddocks/${pd.id}/env`)
      .then((v) => {
        setEnvSaved(v)
        setEnv(v.env)
      })
      .catch(() => setEnvSaved(null))
  }, [pd.id])

  // My agents' sign-ins here (sandbox/signins.go): the page fetches them
  // for a paddock shared with me since Collie's page loaded.
  const signIns = paddockSignIns.value[pd.id]
  const withSignIns = sandbox.value.available && !desktop.value
  useEffect(() => {
    if (withSignIns && !signIns) loadPaddockSignIns(pd.id)
  }, [pd.id, withSignIns])

  const [busy, setBusy] = useState('')
  const nameChanged = mine && name.trim() !== pd.name
  const hostsChanged = mine && lines(hosts).join('\n') !== hostsOf(pd)
  const homeNetChanged = mine && homeNet !== (pd.homeNet || '')
  const fitOnlyChanged = mine && fitOnly !== !!pd.githubFitOnly
  const ghChanged = !!gh && conn !== saved
  const envChanged = !!envSaved && env !== envSaved.env
  const changed = nameChanged || hostsChanged || homeNetChanged || fitOnlyChanged || ghChanged || envChanged
  const homesAtWork = homeNetChanged && sessions.value.some((s) => !s.archived && atWork(s) && projects.value.some((p) => p.id === s.projectId && p.home && p.paddock === pd.id))
  const save = async () => {
    if (homesAtWork && !confirm(t('A Home of this paddock is at work. Saving stops it, to start again on the new network. Continue?'))) return
    setBusy('save')
    try {
      if (nameChanged || hostsChanged || homeNetChanged || fitOnlyChanged) {
        const body: Record<string, unknown> = {}
        if (nameChanged) body.name = name
        if (hostsChanged) body.netAllow = lines(hosts)
        if (homeNetChanged) body.homeNet = homeNet
        if (fitOnlyChanged) body.githubFitOnly = fitOnly
        await api('PATCH', `/api/paddocks/${pd.id}`, body)
      }
      if (ghChanged) {
        const f = await api<PaddockGitHub>('PUT', `/api/paddocks/${pd.id}/github`, { id: conn || 'none' })
        setFit(f.conn ? f : null)
        await loadGh()
      }
      if (envChanged && envSaved) {
        await api('PUT', `/api/paddocks/${pd.id}/env`, { env })
        setEnvSaved({ ...envSaved, env })
      }
      toast(
        homeNetChanged
          ? t('Saved — its Homes start again on the new network')
          : envChanged
            ? t('Saved — applies to agents and shells started from now on')
            : t('Saved'),
      )
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const noteOwners = async () => {
    setBusy('owners')
    try {
      await api('POST', `/api/paddocks/${pd.id}/owners`)
      toast(t('Noted again'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const remove = async () => {
    if (!confirm(t('Delete the paddock {name}?\n\nIts Homes are deleted with it: every member’s conversations there, its workspace and its memory. Its epics stay, for people.', { name: pd.name }))) return
    setBusy('delete')
    try {
      await api('DELETE', `/api/paddocks/${pd.id}`)
      toast(t('Paddock {name} deleted', { name: pd.name }))
      go('#/account/paddocks', { replace: true })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }

  const conns = gh?.conns || []
  const owners = pd.githubOwners || []
  const members = group ? Object.keys(group.members || {}).length : 0
  return (
    <div class="page page-pad narrow pd-page">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <div class="grow">
          <h1 class="pd-title">
            <ILock size={18} /> {pd.name}
          </h1>
          <div class="dim small">
            {group ? t('The paddock of the group {name}', { name: group.name }) : t('Your paddock')} · {t('{n} project(s)', { n: inIt.length })}
            {members > 0 && ' · ' + t('{n} member(s)', { n: members })}
            {group && !mine && ' · ' + t('The group’s owners manage it')}
          </div>
        </div>
      </div>

      <button type="button" class="btn pd-open-home" onClick={() => openPaddockHome(pd.id)}>
        <IHome size={15} /> {t('Open Home · {name}', { name: pd.name })}
      </button>

      {mine && (
        <section class="card col gap">
          <h3>{t('Name')}</h3>
          <input class="input" maxLength={60} aria-label={t('Name')} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
        </section>
      )}

      <section class="card col gap">
        <h3>{t('Projects')}</h3>
        <p class="dim small">{t('Move one in or out from its Settings → Paddock.')}</p>
        {inIt.length === 0 ? (
          <p class="dim small">{t('None yet.')}</p>
        ) : (
          <div class="pd-projects">
            {inIt.map((p) => (
              <a key={p.id} class="pd-proj" href={`#/p/${p.id}/settings`}>
                <span class="grow ellipsis">{p.name}</span>
                <NetBadge p={p} />
              </a>
            ))}
          </div>
        )}
      </section>

      <div class="pd-sec">
        <h2>{t('The whole paddock')}</h2>
        <span class="dim small">{mine ? (group ? t('The group’s owners decide') : t('Its owner decides')) : t('View only')}</span>
      </div>

      <section class={cls('card col gap', !mine && 'pd-ro')}>
        <h3>{t('Home’s network')}</h3>
        {mine ? (
          <>
            <Segmented<string>
              value={homeNet}
              onChange={setHomeNet}
              options={[
                { value: '', label: <><ILock size={12} /> {t('Allowlist (recommended)')}</> },
                { value: 'internet', label: <><IGlobe size={12} /> {t('Whole internet')}</> },
              ]}
            />
            <p class="dim small">
              {homeNet === 'internet'
                ? t('The same way out as your Home in the default paddock: any host on the internet (not your LAN, tailnet or this server), web search and fetch, and Antigravity. It still sees only this paddock’s projects and gets only the GitHub connection and sign-ins chosen for it, with no connectors, but what it reads and the keys it gets can go to any host.')
                : t('Only your agents’ services and the hosts below. Web search and fetch are off, and Antigravity doesn’t run there.')}
            </p>
            <label class="col gap-s">
              <span class="small">
                {homeNet === 'internet'
                  ? t('Hosts for the allowlists of new projects here (one per line, *.example.com for subdomains)')
                  : t('Hosts its Home may reach, besides your agents’ services (one per line, *.example.com for subdomains)')}
              </span>
              <textarea class="input mono" rows={3} value={hosts} placeholder={'api.acme.example'} onInput={(e) => setHosts((e.target as HTMLTextAreaElement).value)} />
            </label>
          </>
        ) : pd.homeNet === 'internet' ? (
          <p class="small">
            <IGlobe size={12} /> {t('Whole internet, with web search and fetch. Hosts for new projects: {hosts}', { hosts: (pd.netAllow || []).join(', ') || t('none') })}
          </p>
        ) : (
          <>
            <p class="small">
              <ILock size={12} /> {t('Its Home may reach: {hosts}', { hosts: (pd.netAllow || []).join(', ') || t('only your agents’ services') })}
            </p>
            <p class="dim small">{t('Web search and fetch are off there.')}</p>
          </>
        )}
        <h3>{t('New projects’ network')}</h3>
        <p class="dim small">{t('Projects made in this paddock or moved into it start on an allowlist with the hosts above (and a cloned one with the host it is cloned from). Each project’s can be changed later, in its Settings.')}</p>
      </section>

      <PaddockGitHubRule pd={pd} mine={mine} group={!!group} fitOnly={fitOnly} setFitOnly={setFitOnly} />

      {sandbox.value.available && <PaddockSecretsCard pd={pd} mine={mine} group={!!group} />}

      <div class="pd-sec">
        <h2>{t('Your settings')}</h2>
        <span class="dim small">{group ? t('Yours only') : t('Each member’s own')}</span>
      </div>

      <section class="card col gap">
        <h3>{t('GitHub connection')}</h3>
        <p class="dim small">{t('This paddock’s Home and its projects whose connection is “The paddock’s” use it. A project here can have one of its own instead; one chosen for it before it moved in was dropped with the move.')}</p>
        {!gh ? (
          <Spinner />
        ) : (
          <>
            <select class="select" value={conn} aria-label={t('GitHub connection')} onChange={(e) => setConn((e.target as HTMLSelectElement).value)}>
              <option value="">{t('None')}</option>
              {conns.map((c) => (
                <option key={c.id} value={c.id} disabled={!!c.broken}>
                  {connName(c)}
                </option>
              ))}
            </select>
            {checking && <Spinner size={13} />}
            {!conn && <p class="dim small">{t('Agents here get no GitHub token from Collie: they can’t clone or push private repositories.')}</p>}
            {fit && <GitHubFit f={fit} onCheck={() => checkFit(conn, true)} />}
            <p class="dim small">
              {owners.length ? t('The repositories of this paddock’s projects belong to: {owners}.', { owners: owners.join(', ') }) : t('No project here has a GitHub remote yet.')}{' '}
              {mine && (
                <button type="button" class="link-btn" disabled={!!busy} onClick={noteOwners}>
                  {t('Look at their remotes again')}
                </button>
              )}
            </p>
            <div>
              <button type="button" class="link-btn pd-add" onClick={() => setAdding(true)}>
                <IPlus size={12} /> {t('Add a token connection (fine-grained: it can be limited to one organization)')}
              </button>
            </div>
          </>
        )}
      </section>

      <section class="card col gap">
        <h3>{t('Environment variables (this paddock)')}</h3>
        <p class="dim small">{t('My environment doesn’t reach this paddock’s Home and sessions. Set what they need here, as KEY=VALUE lines.')}</p>
        {!envSaved ? (
          <Spinner />
        ) : (
          <>
            <textarea class="input mono env-edit" rows={4} spellcheck={false} aria-label={t('Environment variables (this paddock)')} value={env} placeholder={'ACME_API_KEY=…'} onInput={(e) => setEnv((e.target as HTMLTextAreaElement).value)} />
            {envSaved.fromMine.length > 0 && (
              <p class="dim small">{t('From My environment, only your agents’ own sign-in and model settings come in: {keys}.', { keys: envSaved.fromMine.join(', ') })}</p>
            )}
          </>
        )}
      </section>

      <section class="card col gap">
        <h3>{t('MCP servers and plugins')}</h3>
        <p class="dim small">{t('Your own MCP servers and plugins, and your groups’ plugins, don’t come into this paddock. Those an admin set for everyone, and a project’s own, do.')}</p>
      </section>

      <section class="card col gap">
        <h3>{t('claude.ai connectors')}</h3>
        <p class="dim small">{t('Off in this paddock, in its Home and in its projects’ sessions: they reach your accounts through Anthropic’s servers.')}</p>
      </section>

      <button type="button" class="btn primary pd-save" disabled={!!busy || !changed || (mine && !name.trim())} onClick={save}>
        {busy === 'save' && <Spinner size={12} />} {t('Save')}
      </button>
      <p class="dim small pd-note">{t('Changes that let more out of the paddock ask for your passkey, and apply at once.')}</p>

      {withSignIns && (
        <>
          <div class="pd-sec">
            <h2>{t('Agent sign-ins')}</h2>
            <span class="dim small">{t('Yours only')}</span>
          </div>
          <p class="dim small">{t('Codex, Antigravity and OpenCode have sign-ins of their own in each paddock. Those on your Agent accounts page and those for your other paddocks don’t come in, and one made here isn’t used in any other paddock. Claude Code runs on your Claude accounts, as everywhere.')}</p>
          {signIns ? (
            <>
              <CodexCard paddock={pd.id} />
              <AntigravityCard paddock={pd.id} />
              <OpenCodeCard paddock={pd.id} />
            </>
          ) : (
            <Spinner />
          )}
        </>
      )}

      <HomeAnswersCard paddock={pd.id} />

      {mine && (
        <button type="button" class="btn ghost danger pd-delete" disabled={!!busy || inIt.length > 0} title={inIt.length ? t('Move its projects out first') : undefined} onClick={remove}>
          {busy === 'delete' && <Spinner size={12} />} {t('Delete the paddock (only when empty)')}
        </button>
      )}
      {pd.updatedAt > 0 && <p class="dim small pd-note">{t('updated {ago}', { ago: ago(pd.updatedAt) })}</p>}

      {adding && (
        <GitHubTokenModal
          named
          label={pd.name}
          onClose={() => setAdding(false)}
          onDone={(text, c) => {
            toast(text)
            loadGh().then(() => setConn(c.id))
          }}
        />
      )}
    </div>
  )
}
