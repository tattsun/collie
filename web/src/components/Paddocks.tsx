import { useEffect, useState } from 'preact/hooks'
import type { Paddock, PaddockGitHub, PaddockMove, Project } from '../types'
import { api } from '../api'
import { go, groupById, groups, homeProject, paddockById, paddockHomes, paddocks, projectManager, projects, sandbox, toast, toastError } from '../store'
import { ago, cls } from '../util'
import { t, ts } from '../i18n'
import { HomeClaudeAccount, MoveClaudeAccount } from './ClaudeAccounts'
import { connName, GitHubFit, loadMyGitHub, type MyGitHub } from './GitHub'
import { IChevron, IGlobe, IHome, ILock, Spinner } from './icons'
import { Modal } from './ui'

// Paddocks (session/paddocks.go): walls between my Homes. A project is in
// exactly one; the Home of a paddock sees only its projects, has no
// internet of its own and no GitHub. People still see everything: lists
// only mark what is in a paddock, with a lock and its name.

/** A paddock's name ('' the default paddock). */
export function paddockName(id?: string): string {
  if (!id) return t('the default paddock')
  return paddockById.value.get(id)?.name || t('a paddock you no longer see')
}

/** The paddock a project (or a Home) is in, unless it is the default one. */
export const paddockOf = (p?: Project): string => p?.paddock || ''

/** Opens my Home in the paddock ('' the default one), made on first use. */
export async function openPaddockHome(id: string) {
  if (!id) {
    if (homeProject.value) go(`#/p/${homeProject.value.id}`)
    return
  }
  const h = paddockHomes.value.find((x) => x.paddock === id)
  if (h) {
    go(`#/p/${h.id}`)
    return
  }
  try {
    const p = await api<Project>('POST', `/api/paddocks/${id}/home`)
    if (!paddockHomes.value.some((x) => x.id === p.id)) paddockHomes.value = [...paddockHomes.value, p]
    go(`#/p/${p.id}`)
  } catch (e) {
    toastError(e)
  }
}

/** The lock and the paddock's name, for a project (or session) in a
 *  paddock other than the default one; with link, it opens that
 *  paddock's Home. */
export function PaddockMark({ project, link, size = 11 }: { project?: Project; link?: boolean; size?: number }) {
  const id = paddockOf(project)
  if (!id) return null
  const name = paddockName(id)
  if (link)
    return (
      <button type="button" class="pd-mark link" title={t('Open the Home of {name}', { name })} onClick={() => openPaddockHome(id)}>
        <ILock size={size} />
        {name}
      </button>
    )
  return (
    <span class="pd-mark" title={t('In the paddock {name}: only its Home sees it', { name })}>
      <ILock size={size} />
      {name}
    </span>
  )
}

/** A paddock's Home, on its page: what it sees and reaches. */
export function PaddockHomeIntro({ p }: { p: Project }) {
  const name = paddockName(p.paddock)
  const pd = paddockById.value.get(p.paddock || '')
  const n = projects.value.filter((x) => x.paddock === p.paddock).length
  return (
    <div class="card home-intro pd-intro">
      <p>
        <ILock size={14} /> {t('This Home is behind the wall of {name}.', { name })}
      </p>
      <ul>
        <li>{t('It sees only the {n} project(s) in {name}, their sessions, issues, epics and schedules. Your other Homes can’t see in here, nor this one out.', { n, name })}</li>
        {pd?.homeNet === 'internet' ? (
          <li>
            <IGlobe size={12} /> {t('It reaches the whole internet (not your LAN, tailnet or this server), with web search and fetch: {name}’s owner chose so. Claude.ai connectors stay off.', { name })}
          </li>
        ) : (
          <>
            <li>{t('It has no internet of its own: only your agents’ services and the hosts allowed for {name} ({n}).', { name, n: pd?.netAllow?.length || 0 })}</li>
            <li>{t('Web search and fetch are off.')}</li>
          </>
        )}
        <HomeClaudeAccount p={p} />
        <li>
          {t('It uses the GitHub connection you chose for {name}, none until you do.', { name })} <a href={`#/account/paddocks/${p.paddock}`}>{t('Paddock settings')}</a>
        </li>
      </ul>
      <p class="dim small">
        <a href="#/account/paddocks">{t('Paddocks')}</a> ·{' '}
        <button type="button" class="link-btn" onClick={() => openPaddockHome('')}>
          <IHome size={11} /> {t('Your Home in the default paddock')}
        </button>
      </p>
    </div>
  )
}

// ---- a project's paddock (its settings) ----

/** Where I may put a project: the paddocks of its owner (mine, or its
 *  group's), and the default one. */
function choicesFor(p: Project): Paddock[] {
  return paddocks.value.filter((pd) => (p.ownerGroup ? pd.ownerGroup === p.ownerGroup : !pd.ownerGroup && pd.ownerUser === p.ownerUser))
}

/** Whether the project is in a paddock, or could be put into one. */
export const mayHavePaddock = (p: Project) => !p.home && !p.elsewhere && (!!p.paddock || (sandbox.value.available && (projectManager(p) || choicesFor(p).length > 0)))

/** Project → Settings: its paddock, moved by those who manage it. */
export function PaddockCard({ p }: { p: Project }) {
  const [to, setTo] = useState<string | null>(null)
  if (p.home || p.elsewhere) return null
  const manager = projectManager(p)
  const choices = choicesFor(p)
  const cur = p.paddock || ''
  if (!cur && !choices.length && !manager) return null
  return (
    <section class="card col gap" data-at="paddock">
      <h3>
        <ILock size={16} /> {t('Paddock')}
      </h3>
      <p class="dim small">{t('Which of your Homes sees this project. The Home of a paddock sees only its projects and, unless its owner put it on the whole internet, reaches only your agents’ services and the hosts allowed for it; the default paddock’s Home sees all the rest. In a paddock, agents get the GitHub connection each member chose for it, none until they do. People see everything as before.')}</p>
      {manager ? (
        <div class="row gap wrap">
          <select class="select grow" value={cur} aria-label={t('Paddock')} onChange={(e) => setTo((e.target as HTMLSelectElement).value)} disabled={!sandbox.value.available && !cur}>
            <option value="">{t('The default paddock')}</option>
            {choices.map((pd) => (
              <option key={pd.id} value={pd.id}>
                🔒 {pd.name}
              </option>
            ))}
            {cur && !choices.some((pd) => pd.id === cur) && <option value={cur}>{paddockName(cur)}</option>}
          </select>
          <a class="btn small" href="#/account/paddocks">
            {t('Manage paddocks')}
          </a>
        </div>
      ) : (
        <p class="small">
          {cur ? <PaddockMark project={p} /> : t('The default paddock')} <span class="dim">· {p.ownerGroup ? t('The group’s owners choose it.') : t('Its owner chooses it.')}</span>
        </p>
      )}
      {cur && (
        <div>
          <button type="button" class="btn small" onClick={() => openPaddockHome(cur)}>
            <ILock size={12} /> {t('Open Home · {name}', { name: paddockName(cur) })}
          </button>
        </div>
      )}
      {cur && p.runtime === 'container' && p.network !== 'allowlist' && (
        <div class="warn small">{t('Sessions in this project can still reach the whole internet: the paddock walls off Home, not them. For a customer’s work, put the project on an allowlist (Network, below).')}</div>
      )}
      {to !== null && to !== cur && <MoveDialog p={p} to={to} onClose={() => setTo(null)} />}
    </section>
  )
}

/** Moving a project to another paddock: what it takes along, what may
 *  have read it on the side it leaves (to archive), and why it can't, if
 *  it can't. The move itself asks for my passkey. */
function MoveDialog({ p, to, onClose }: { p: Project; to: string; onClose: () => void }) {
  const [mv, setMv] = useState<PaddockMove | null>(null)
  // The conversations ticked, and what becomes of them: archived, Home
  // still reads them, so deleting is what takes them away from it.
  const [chosen, setChosen] = useState<Set<string>>(new Set())
  const [del, setDel] = useState(true)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<PaddockMove>('GET', `/api/projects/${p.id}/paddock?to=${encodeURIComponent(to)}`)
      .then((m) => {
        setMv(m)
        setChosen(new Set(m.conversations.map((c) => c.id)))
      })
      .catch((e) => {
        toastError(e)
        onClose()
      })
  }, [p.id, to])
  const from = paddockName(p.paddock)
  const target = paddockName(to)
  const move = async () => {
    setBusy(true)
    try {
      const ids = [...chosen]
      // The owners the preview showed: the paddock notes only those.
      const body: Record<string, unknown> = { to, githubOwners: mv?.githubOwners || [] }
      body[del ? 'delete' : 'archive'] = ids
      const done = await api<PaddockMove>('POST', `/api/projects/${p.id}/paddock`, body)
      toast(
        done.deleted
          ? t('Moved to {name}; {n} Home conversation(s) deleted', { name: target, n: done.deleted })
          : done.archived
            ? t('Moved to {name}; {n} Home conversation(s) archived', { name: target, n: done.archived })
            : t('Moved to {name}', { name: target }),
      )
      if (done.ownersLeftOut?.length)
        toast(t('Not noted for {name}: {list}. A remote with them came after you looked. If they are its, look at the remotes again on its page.', { name: target, list: done.ownersLeftOut.join(', ') }))
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Move {project} to {name}', { project: p.name, name: target })} onClose={onClose}>
      {!mv ? (
        <Spinner />
      ) : (
        <div class="col gap pd-move">
          {!!mv.blocked?.length && (
            <div class="warn small">
              <p>{t('It can’t move yet:')}</p>
              <ul>
                {mv.blocked.map((b) => (
                  <li key={b}>{ts(b)}</li>
                ))}
              </ul>
            </div>
          )}
          <p class="small">{t('From now on only the Home of {name} sees it. The Home of {from} can’t any more, but what it already read stays with it.', { name: target, from })}</p>
          <h4>{t('Home conversations in {from} that may have read it', { from })}</h4>
          {mv.conversations.length === 0 ? (
            <p class="dim small">{t('None of yours.')}</p>
          ) : (
            <>
              <p class="small">{t('They still hold what they read. Archiving alone keeps them readable to that Home: delete the ones it must not keep.')}</p>
              <div class="tidy-list card">
              {mv.conversations.map((c) => (
                <label key={c.id} class={cls('tidy-row', chosen.has(c.id) && 'on')}>
                  <input
                    type="checkbox"
                    checked={chosen.has(c.id)}
                    onChange={(e) => {
                      const next = new Set(chosen)
                      if ((e.target as HTMLInputElement).checked) next.add(c.id)
                      else next.delete(c.id)
                      setChosen(next)
                    }}
                  />
                  <span class="tidy-main">
                    <span class="tidy-title">{c.title || t('(untitled)')}</span>
                    {!!c.updatedAt && <span class="dim small">{ago(c.updatedAt)}</span>}
                    {c.archived && <span class="dim small">{t('Archived · that Home still reads it')}</span>}
                  </span>
                </label>
              ))}
              </div>
              <div class="seg" role="group" aria-label={t('What becomes of the ones you tick')}>
                <button type="button" class={cls('seg-btn', del && 'on')} aria-pressed={del} onClick={() => setDel(true)}>
                  {t('Delete them')}
                </button>
                <button type="button" class={cls('seg-btn', !del && 'on')} aria-pressed={!del} onClick={() => setDel(false)}>
                  {t('Archive them')}
                </button>
              </div>
              <p class="dim small">
                {del
                  ? t('Deleted, they are gone for good, for that Home too.')
                  : t('Archived, they leave your list, but that Home can still read them and what they read.')}
              </p>
            </>
          )}
          {mv.memory && <p class="small">{t('That Home’s workspace and memory may hold notes about it too: look through them in its Terminal (CLAUDE.md and AGENTS.md are Collie’s; NOTES.md and the agents’ memory are its own).')}</p>}
          {!!mv.others && <p class="small">{t('{n} other member(s) have a Home in {from} that may have read it: tell them.', { n: mv.others, from })}</p>}
          {!!mv.schedules?.length && <p class="small">{t('These schedules your Home made in it pause, as their instructions were written in {from}: {list}', { from, list: mv.schedules.join(', ') })}</p>}
          {!!mv.rules && <p class="small">{t('{n} of your answer rules for it are deleted: they were for the Home of {from}.', { n: mv.rules, from })}</p>}
          {!!mv.epics?.length && <p class="small">{t('These epics move along with it, with their description, contract and notes: {list}', { list: mv.epics.join(', ') })}</p>}
          {!!mv.githubOwners?.length && (
            <p class="small">{t('Its GitHub remotes are repositories of {list}. {name} notes them as its own: GitHub connections there should reach those, and no more.', { list: mv.githubOwners.join(', '), name: target })}</p>
          )}
          {to ? <MoveInside p={p} mv={mv} to={to} name={target} from={from} /> : <p class="small">{t('Back in the default paddock, its agents get My environment, your own MCP servers, plugins and connectors, and your default GitHub connection again.')}</p>}
          <MoveClaudeAccount p={p} to={to} name={target} />
          {mv.network && (
            <p class="small">
              {mv.network.fromInternet
                ? t('Its sessions reach the internet now. In {name} they reach only an allowlist, which starts as {name}’s hosts: {hosts}. You can change it in its Settings.', { name: target, hosts: mv.network.hosts.join(', ') || t('only the agents’ services') })
                : t('Its allowlist becomes {name}’s hosts: {hosts}. You can change it in its Settings.', { name: target, hosts: mv.network.hosts.join(', ') || t('only the agents’ services') })}
            </p>
          )}
          {!!mv.running && (
            <p class="small">{t('Its agents and terminals at work stop with the move ({n} container(s)), and start again with only what {name} lets in.', { n: mv.running, name: target })}</p>
          )}
          {!!mv.homes && (
            <div class="small col gap-s">
              <p>{t('Its container home folders, one for each person who used it ({n}), are made anew. Only the agents’ conversations with Claude Code and Codex come along, so that you can go on with them.', { n: mv.homes })}</p>
              <p class="dim">{t('Everything else there is deleted: tools installed there, sign-ins, settings and MCP servers added there, Claude Code’s memory there, and the Antigravity and OpenCode conversations (their messages stay in Collie, but those agents start anew). Keep what matters in the project: CLAUDE.md, AGENTS.md or its files.')}</p>
            </div>
          )}
          {!!mv.githubChoices && (
            <p class="small">
              {to
                ? t('The GitHub connections chosen for this project alone are dropped: {n} in all. In {name} it uses the one each person chose for {name}, or none.', { n: mv.githubChoices, name: target })
                : t('The GitHub connections chosen for this project alone are dropped: {n} in all. It uses each person’s default connection.', { n: mv.githubChoices })}
            </p>
          )}
          <p class="dim small">{t('Moving asks for your passkey, unless you confirmed it in the last 2 minutes, and is recorded in the activity log.')}</p>
          <div class="modal-actions">
            <button type="button" class="btn" onClick={onClose}>
              {t('Cancel')}
            </button>
            <button type="button" class={cls('btn', del && chosen.size ? 'danger' : 'primary')} disabled={busy || !!mv.blocked?.length} onClick={move}>
              {busy && <Spinner size={12} />}{' '}
              {!chosen.size
                ? t('Move it')
                : del
                  ? t('Move it and delete {n}', { n: chosen.size })
                  : t('Move it and archive {n}', { n: chosen.size })}
            </button>
          </div>
        </div>
      )}
    </Modal>
  )
}

/** What changes inside the paddock a project moves into, for my own
 *  agents (each member chooses theirs for a paddock): the GitHub
 *  connection, chosen here; my variables that don't reach in, to copy;
 *  what of mine and of the group's doesn't come in. */
function MoveInside({ p, mv, to, name, from }: { p: Project; mv: PaddockMove; to: string; name: string; from: string }) {
  const mine = mv.mine
  // None is ticked to begin with: My environment and my variables for
  // another paddock may hold other customers' keys; only what this one
  // needs goes in.
  const [pick, setPick] = useState<Set<string>>(() => new Set())
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      const r = await api<{ copied: string[] }>('POST', `/api/paddocks/${to}/env/copy`, { from: mine?.envFrom || '', keys: [...pick] })
      setCopied(true)
      toast(r.copied.length ? t('Copied {n} to your variables for {name}', { n: r.copied.length, name }) : t('Nothing to copy: your variables for {name} have them already', { name }))
    } catch (e) {
      toastError(e)
    }
  }
  const left = mine?.left || []
  return (
    <>
      <h4>{t('Inside {name}, for your agents', { name })}</h4>
      <MoveGitHub to={to} name={name} owners={mv.githubOwners || []} />
      {!!mine?.envLeft?.length && (
        <div class="small col gap-s">
          <p>
            {mine.envFrom
              ? t('Your variables for {from} don’t reach its agents in {name}. Tick only those {name} needs: they are of the paddock it leaves.', { from, name })
              : t('My environment doesn’t reach its agents in {name}, but for the agents’ own keys. These of yours won’t. Tick only those {name} needs:', { name })}
          </p>
          <div class="row gap wrap">
            {mine.envLeft.map((k) => (
              <label key={k} class="row gap-s">
                <input
                  type="checkbox"
                  checked={pick.has(k)}
                  disabled={copied}
                  onChange={(e) => {
                    const next = new Set(pick)
                    if ((e.target as HTMLInputElement).checked) next.add(k)
                    else next.delete(k)
                    setPick(next)
                  }}
                />
                <code>{k}</code>
              </label>
            ))}
          </div>
          <div>
            <button type="button" class="btn small" disabled={copied || !pick.size} onClick={copy}>
              {copied ? t('Copied') : t('Copy the ticked ones to your variables for {name}', { name })}
            </button>
          </div>
        </div>
      )}
      {!!left.length && (
        <p class="small">
          {t('Of your own MCP servers and plugins, these don’t come in: {list}. Turn on what it needs on {name}’s page, if its owner allows it.', {
            list: left.map((it) => it.name).join(', '),
            name,
          })}
        </p>
      )}
      {mine && !mine.connectors && <p class="small">{t('Claude.ai connectors and Codex apps stay off for your agents there.')}</p>}
      {!!mv.groupPluginsLeft?.length && (
        <p class="small">{t('Of the group’s plugins, these don’t come in: {list}. The paddock’s owner chooses them on its page.', { list: mv.groupPluginsLeft.join(', ') })}</p>
      )}
      {!!p.ownerGroup && <p class="dim small">{t('Each other member’s agents get what they chose for {name}: their own GitHub connection, variables and plugins.', { name })}</p>}
    </>
  )
}

/** My GitHub connection for the paddock a project moves into, chosen on
 *  the spot (as on the paddock's page). */
function MoveGitHub({ to, name, owners }: { to: string; name: string; owners: string[] }) {
  const [gh, setGh] = useState<MyGitHub | null>(null)
  const [conn, setConn] = useState('')
  const [fit, setFit] = useState<PaddockGitHub | null>(null)
  const [busy, setBusy] = useState(false)
  const load = () =>
    loadMyGitHub()
      .then((g) => {
        setGh(g)
        setConn(g.paddocks?.[to] || '')
      })
      .catch(() => setGh(null))
  useEffect(() => {
    load()
  }, [to])
  useEffect(() => {
    setFit(null)
    if (conn)
      api<PaddockGitHub>('GET', `/api/paddocks/${to}/github?conn=${encodeURIComponent(conn)}`)
        .then(setFit)
        .catch(() => setFit(null))
  }, [conn, to])
  if (!gh) return null
  const saved = gh.paddocks?.[to] || ''
  const conns = gh.conns || []
  const savedConn = conns.find((c) => c.id === saved)
  const use = async () => {
    setBusy(true)
    try {
      await api('PUT', `/api/paddocks/${to}/github`, { id: conn || 'none' })
      toast(conn ? t('Your agents in {name} use it from now on', { name }) : t('Your agents in {name} get no GitHub connection', { name }))
      await load()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const pd = paddockById.value.get(to)
  const more = owners.some((o) => !(pd?.githubOwners || []).some((x) => x.toLowerCase() === o.toLowerCase()))
  return (
    <div class="small col gap-s">
      <p>
        {savedConn
          ? t('GitHub: your agents there use your connection {conn}.', { conn: connName(savedConn) })
          : t('GitHub: you have no connection for {name}, so your agents there get no GitHub token. Choose one here or later on its page.', { name })}
      </p>
      <div class="row gap wrap">
        <select class="select grow" value={conn} aria-label={t('GitHub connection for {name}', { name })} onChange={(e) => setConn((e.target as HTMLSelectElement).value)}>
          <option value="">{t('None')}</option>
          {conns.map((c) => (
            <option key={c.id} value={c.id} disabled={!!c.broken}>
              {connName(c)}
            </option>
          ))}
        </select>
        {conn !== saved && (
          <button type="button" class="btn small" disabled={busy} onClick={use}>
            {busy && <Spinner size={12} />} {t('Use it for {name}', { name })}
          </button>
        )}
      </div>
      {fit && <GitHubFit f={fit} />}
      {fit && more && <p class="dim">{t('Compared with the repositories {name} has now. After the move, with this project’s too.', { name })}</p>}
    </div>
  )
}

// ---- managing paddocks (Account → Paddocks) ----

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)

/** My paddocks and my groups': made, renamed, given hosts and deleted by
 *  their owner (me, or the group's owners). */
export function PaddocksTab() {
  const owned = groups.value.filter((g) => g.myRole === 'owner')
  const [name, setName] = useState('')
  const [owner, setOwner] = useState('')
  const [hosts, setHosts] = useState('')
  const [busy, setBusy] = useState(false)
  const create = async () => {
    setBusy(true)
    try {
      const pd = await api<Paddock>('POST', '/api/paddocks', { name, group: owner, netAllow: lines(hosts) })
      if (!paddocks.value.some((x) => x.id === pd.id)) paddocks.value = [...paddocks.value, pd]
      setName('')
      setHosts('')
      toast(t('Paddock {name} made', { name: pd.name }))
      go(`#/account/paddocks/${pd.id}`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const sorted = [...paddocks.value].sort((a, b) => (a.ownerGroup || '').localeCompare(b.ownerGroup || '') || a.name.localeCompare(b.name))
  return (
    <div class="col gap-l">
      <section class="card col gap" data-at="paddocks">
        <h3>
          <ILock size={16} /> {t('Paddocks')}
        </h3>
        <p class="dim small">{t('A paddock keeps a customer’s projects apart from the rest. You get a Home of its own there, which sees only its projects and has no internet of its own (only your agents’ services and the hosts you allow). Your other Homes don’t see its projects. In it, your agents get only the GitHub connection you choose for that paddock. You still see everything in Collie.')}</p>
        <p class="dim small">{t('Put a project in a paddock in its Settings. A group’s projects go in the group’s paddocks, which its owners make.')}</p>
        {!sandbox.value.available && <div class="warn small">{t('Paddocks need containers (Podman) on the server.')}</div>}
      </section>
      {sorted.map((pd) => (
        <PaddockRow key={pd.id} pd={pd} />
      ))}
      {sandbox.value.available && (
        <section class="card col gap" data-at="new-paddock">
          <h3>{t('New paddock')}</h3>
          <input class="input" maxLength={60} placeholder={t('e.g. Acme')} aria-label={t('Name')} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
          {owned.length > 0 && (
            <select class="select" value={owner} aria-label={t('Whose')} onChange={(e) => setOwner((e.target as HTMLSelectElement).value)}>
              <option value="">{t('Mine')}</option>
              {owned.map((g) => (
                <option key={g.id} value={g.id}>
                  {t('Group {name}', { name: g.name })}
                </option>
              ))}
            </select>
          )}
          <label class="col gap-s">
            <span class="small">{t('Hosts its Home may reach, besides your agents’ services (one per line, *.example.com for subdomains)')}</span>
            <textarea class="input mono" rows={3} value={hosts} placeholder={'api.acme.example'} onInput={(e) => setHosts((e.target as HTMLTextAreaElement).value)} />
          </label>
          <div class="modal-actions">
            <button type="button" class="btn primary" disabled={busy || !name.trim()} onClick={create}>
              {busy && <Spinner size={12} />} {t('Make the paddock')}
            </button>
          </div>
        </section>
      )}
    </div>
  )
}

/** A paddock in the list: its page has the rest. */
function PaddockRow({ pd }: { pd: Paddock }) {
  const n = projects.value.filter((p) => p.paddock === pd.id && !p.home).length
  return (
    <a class="card row gap pd-row" href={`#/account/paddocks/${pd.id}`}>
      <ILock size={15} />
      <b class="grow ellipsis">{pd.name}</b>
      <span class="dim small">
        {pd.ownerGroup ? t('Group {name}', { name: groupById.value.get(pd.ownerGroup)?.name || '' }) : t('Mine')} · {t('{n} project(s)', { n })}
      </span>
      <IChevron size={14} />
    </a>
  )
}
