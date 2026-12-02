import { signal } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { authed, go, me, toast, toastError } from '../store'
import { copyText } from '../util'
import { ICheck, IExternal, IPlus, ITrash, Spinner } from './icons'
import { rich } from './ui'

// Connecting GitHub (package github on the server): an admin creates this
// Collie's GitHub App once (Admin → GitHub), then everyone connects their
// own account (Account → Agent accounts).
//
// GitHub sends the browser back to /github/… on Collie. That page may not
// be the one that started: an iPhone Home Screen app hands GitHub to
// Safari, which has cookies of its own. So GitHub always opens in a window
// of its own, the page that started waits (and polls), and the page GitHub
// comes back to finishes the sign-in if it is signed in to Collie as the
// same person, or else shows the code to paste where it started.

interface AppView {
  name: string
  slug: string
  owner: string
  ownerType: string
  url: string
  installUrl: string
  settingsUrl: string
  createdAt: number
}
interface AdminGitHub {
  app?: AppView
  connected?: number
  permissions: Record<string, string>
}
export interface Conn {
  id: string
  label: string
  login: string
  name?: string
  connectedAt: number
  broken?: string
}
export interface MyGitHub {
  app?: { name: string; url: string; installUrl: string }
  conns?: Conn[]
  /** The connection of projects without a choice ("" = none). */
  default?: string
  /** Project id → connection id, or "none". */
  projects?: Record<string, string>
}

export const loadMyGitHub = () => api<MyGitHub>('GET', '/api/me/github')

/** How a connection is named in a list: its name, and the account. */
export const connName = (c: Conn) => (c.label && c.label !== c.login ? `${c.label} (@${c.login})` : `@${c.login}`)

/** What GitHub said it connected. updated: that account was connected
 *  already (its connection is renewed, not added). */
const connectedText = (login: string, updated: boolean) =>
  updated
    ? t('@{login} was already connected, so its connection was renewed. To add another account, switch to it on GitHub first.', { login })
    : t('Connected @{login}.', { login })
interface Installation {
  account: string
  type: string
  all: boolean
  repos?: string[]
  more?: number
  manage?: string
}

// ---- the page GitHub comes back to ----

interface Return {
  kind: 'callback' | 'app' | 'installed'
  code: string
  state: string
  error: string
}

const RETURN_PATHS: Record<string, Return['kind']> = {
  '/github/callback': 'callback',
  '/github/app': 'app',
  '/github/installed': 'installed',
}

function parseReturn(): Return | null {
  const kind = RETURN_PATHS[location.pathname]
  if (!kind) return null
  const q = new URLSearchParams(location.search)
  // Keep the code out of the history.
  history.replaceState(null, '', '/')
  return { kind, code: q.get('code') || '', state: q.get('state') || '', error: q.get('error_description') || q.get('error') || '' }
}

/** Set when this page is where GitHub sent the browser back. */
export const gitHubReturn = signal<Return | null>(parseReturn())

/** Tells Collie's other pages in this browser that something changed. */
function announce() {
  try {
    const bc = new BroadcastChannel('collie-github')
    bc.postMessage('changed')
    bc.close()
  } catch {
    /* old browser: the waiting page polls anyway */
  }
}

/** Calls fn whenever GitHub may have changed something: another page said
 *  so, or this one comes back into view. */
function useGitHubChanges(fn: () => void) {
  useEffect(() => {
    let bc: BroadcastChannel | null = null
    try {
      bc = new BroadcastChannel('collie-github')
      bc.onmessage = fn
    } catch {
      /* polling and visibility cover it */
    }
    const vis = () => document.visibilityState === 'visible' && fn()
    document.addEventListener('visibilitychange', vis)
    return () => {
      bc?.close()
      document.removeEventListener('visibilitychange', vis)
    }
  }, [])
}

export function GitHubReturnPage() {
  const r = gitHubReturn.value!
  const [phase, setPhase] = useState<'working' | 'done' | 'paste' | 'error'>('working')
  const [msg, setMsg] = useState('')
  const target = r.kind === 'app' ? '#/admin/github' : '#/account/agents'

  const leave = () => {
    gitHubReturn.value = null
    go(target, { replace: true })
  }
  const done = (text: string) => {
    announce()
    setMsg(text)
    setPhase('done')
    // A window GitHub was opened in closes; otherwise on to Collie.
    setTimeout(() => window.close(), 600)
    setTimeout(leave, 1800)
  }

  useEffect(() => {
    if (authed.value === null) return
    if (r.error) {
      setMsg(r.error === 'access_denied' ? t('You cancelled on GitHub.') : r.error)
      setPhase('error')
      return
    }
    if (r.kind === 'installed') {
      done(t('Saved on GitHub.'))
      return
    }
    if (!r.code) {
      setMsg(t('GitHub sent no code back.'))
      setPhase('error')
      return
    }
    if (!authed.value) {
      setPhase('paste')
      return
    }
    const call =
      r.kind === 'app'
        ? api<{ app: AppView }>('POST', '/api/admin/github/app', { code: r.code, state: r.state }).then((x) => t('Created {name}.', { name: x.app.name }))
        : api<{ login: string; updated: boolean }>('POST', '/api/me/github/finish', { code: r.code, state: r.state }).then((x) => connectedText(x.login, x.updated))
    call.then(done).catch((e) => {
      // Not signed in here, or with another sign-in of the same person (an
      // iPhone's Safari next to its Home Screen app): it can only be
      // finished where it started, with the code. Signed in as someone
      // else, it can't at all: the server has just ended it, as such a
      // link may be a lure.
      if (e instanceof ApiError && (e.status === 401 || e.status === 409)) {
        setPhase('paste')
        return
      }
      setMsg(e instanceof ApiError ? ts(e.message) : String(e))
      setPhase('error')
    })
  }, [authed.value])

  return (
    <div class="login">
      <div class="card login-card">
        <img src="/icon.svg" width={48} height={48} alt="" />
        <h1>GitHub</h1>
        {phase === 'working' && <Spinner size={22} />}
        {phase === 'done' && (
          <p>
            <ICheck size={14} /> {msg}
          </p>
        )}
        {phase === 'error' && <div class="err small">{msg}</div>}
        {phase === 'paste' && (
          <>
            <p class="small">{t('Go back to Collie where you started, and paste this code there:')}</p>
            <code class="gh-code">{r.code}</code>
            <button class="btn" onClick={() => copyText(r.code).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy')}
            </button>
            <p class="dim small">{t('It works only there, for the next few minutes.')}</p>
          </>
        )}
        {phase !== 'working' && (
          <button class={phase === 'paste' ? 'btn ghost' : 'btn'} onClick={leave}>
            {t('Back to Collie')}
          </button>
        )}
      </div>
    </div>
  )
}

// A sign-in in progress outlives a reload (an iPhone may reload Collie
// while GitHub is open in Safari): its state works only in this sign-in,
// and the server forgets it after 15 minutes anyway.
function usePending<T extends object>(key: string): [T | null, (v: T | null) => void] {
  const [v, setV] = useState<T | null>(() => {
    try {
      const s = JSON.parse(localStorage.getItem(key) || 'null')
      return s && Date.now() - s.at < 15 * 60_000 ? (s.v as T) : null
    } catch {
      return null
    }
  })
  const set = (x: T | null) => {
    if (x) localStorage.setItem(key, JSON.stringify({ v: x, at: Date.now() }))
    else localStorage.removeItem(key)
    setV(x)
  }
  return [v, set]
}

// ---- waiting for GitHub ----

/** What a page shows while GitHub is open in another window: a code from
 *  GitHub's return page can be pasted here. */
function Waiting({ onCode, onCancel }: { onCode: (code: string) => Promise<void>; onCancel: () => void }) {
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (e: Event) => {
    e.preventDefault()
    setBusy(true)
    try {
      await onCode(code.trim())
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form class="col gap" onSubmit={submit}>
      <p class="small row gap">
        <Spinner size={12} /> {t('Waiting for GitHub…')}
      </p>
      <label class="field">
        <span class="field-h">{t('If the page GitHub sends you back to shows a code, paste it here.')}</span>
        <div class="row gap">
          <input class="input mono grow" value={code} placeholder={t('Code')} autocomplete="off" onInput={(e) => setCode((e.target as HTMLInputElement).value)} />
          <button class="btn small" type="submit" disabled={!code.trim() || busy}>
            {t('Finish')}
          </button>
        </div>
      </label>
      <div>
        <button type="button" class="btn ghost small" onClick={onCancel}>
          {t('Cancel')}
        </button>
      </div>
    </form>
  )
}

// ---- Account → Agent accounts ----

/** Where one connection reaches (the installations its account sees). */
function ConnRepos({ c, installUrl }: { c: Conn; installUrl: string }) {
  const [repos, setRepos] = useState<Installation[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setRepos(null)
    setErr('')
    if (c.broken) return
    api<{ installations: Installation[] }>('GET', `/api/me/github/conns/${c.id}/repos`)
      .then((r) => setRepos(r.installations))
      .catch((e) => setErr(ts(e.message)))
  }, [c.id, c.connectedAt, c.broken])
  if (c.broken) return <div class="err small">{ts(c.broken)}</div>
  return (
    <>
      {repos === null && !err && <Spinner size={14} />}
      {err && <div class="err small">{err}</div>}
      {repos && repos.length === 0 && <div class="warn small">{t('No repositories yet: choose the ones your agents may use.')}</div>}
      {repos && repos.length > 0 && (
        <ul class="gh-repos small">
          {repos.map((i) => (
            <li key={i.account}>
              <b>{i.account}</b>
              {': '}
              {i.all ? t('all repositories') : (i.repos || []).map((r) => r.replace(i.account + '/', '')).join(', ')}
              {!!i.more && ' ' + t('and {n} more', { n: i.more })}
            </li>
          ))}
        </ul>
      )}
      <div>
        <a class="btn small" href={installUrl} target="_blank" rel="noopener">
          {t('Choose repositories')} <IExternal size={12} />
        </a>
      </div>
    </>
  )
}

/** One connection: its name (editable), account, default mark, and where
 *  it reaches. */
function ConnRow({ c, isDefault, installUrl, onChanged }: { c: Conn; isDefault: boolean; installUrl: string; onChanged: () => void }) {
  const [editing, setEditing] = useState(false)
  const [label, setLabel] = useState(c.label)
  const rename = async (e: Event) => {
    e.preventDefault()
    try {
      await api('PATCH', `/api/me/github/conns/${c.id}`, { label })
      setEditing(false)
      onChanged()
    } catch (err) {
      toastError(err)
    }
  }
  const disconnect = async () => {
    if (!confirm(t('Disconnect @{login}? Projects that use it get no GitHub connection until you choose another.', { login: c.login }))) return
    try {
      const r = await api<{ revoked: boolean }>('DELETE', `/api/me/github/conns/${c.id}`)
      toast(r.revoked ? t('Disconnected') : t('Disconnected here, but GitHub didn’t confirm it: revoke Collie under GitHub → Settings → Applications.'))
      onChanged()
    } catch (err) {
      toastError(err)
    }
  }
  return (
    <div class="list-row col gap gh-conn">
      {editing ? (
        <form class="row gap" onSubmit={rename}>
          <input class="input grow" value={label} maxLength={60} autoFocus placeholder={c.login} aria-label={t('Name')} onInput={(e) => setLabel((e.target as HTMLInputElement).value)} />
          <button class="btn small primary" type="submit">
            {t('Save')}
          </button>
          <button class="btn small ghost" type="button" onClick={() => (setEditing(false), setLabel(c.label))}>
            {t('Cancel')}
          </button>
        </form>
      ) : (
        <div class="row gap">
          <span class="grow gh-conn-name">
            {c.label !== c.login ? (
              <>
                <b>{c.label}</b> <span class="dim">@{c.login}</span>
              </>
            ) : (
              <b>@{c.login}</b>
            )}
            {isDefault && (
              <span class="chip ok-chip">
                <ICheck size={11} /> {t('default')}
              </span>
            )}
            {c.broken && <span class="chip">{t('needs connecting again')}</span>}
          </span>
          <button class="icon-btn" aria-label={t('Rename')} title={t('Rename')} onClick={() => setEditing(true)}>
            ✎
          </button>
          <button class="icon-btn" aria-label={t('Disconnect')} title={t('Disconnect')} onClick={disconnect}>
            <ITrash size={14} />
          </button>
        </div>
      )}
      <ConnRepos c={c} installUrl={installUrl} />
    </div>
  )
}

export function GitHubCard() {
  const [d, setD] = useState<MyGitHub | null>(null)
  // A sign-in in progress: its authorize URL, and when each connection was
  // made before it (to tell when it is done, and which one it was).
  const [pending, setPending] = usePending<{ url: string; state: string; prev: Record<string, number>; another: boolean }>('collie.github.connect2')
  // What the last sign-in connected: GitHub picks the account signed in
  // there, which may not be the one meant.
  const [result, setResult] = useState('')
  const [busy, setBusy] = useState(false)

  const load = async () => {
    const g = await loadMyGitHub()
    setD(g)
    return g
  }
  useEffect(() => {
    load().catch(toastError)
  }, [])
  useGitHubChanges(() => load().catch(() => {}))
  useEffect(() => {
    if (!pending) return
    const id = setInterval(async () => {
      const g = await load().catch(() => null)
      const c = g?.conns?.find((x) => !x.broken && x.connectedAt !== pending.prev[x.id])
      if (c) {
        setPending(null)
        setResult(connectedText(c.login, c.id in pending.prev))
      }
    }, 3000)
    return () => clearInterval(id)
  }, [pending])

  const conns = d?.conns || []
  const start = async () => {
    setBusy(true)
    setResult('')
    try {
      const r = await api<{ url: string }>('POST', '/api/me/github/connect')
      setPending({
        url: r.url,
        state: new URL(r.url).searchParams.get('state') || '',
        prev: Object.fromEntries(conns.map((c) => [c.id, c.connectedAt])),
        another: conns.length > 0,
      })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const finish = async (code: string) => {
    const r = await api<{ login: string; updated: boolean }>('POST', '/api/me/github/finish', { code, state: pending!.state })
    setPending(null)
    setResult(connectedText(r.login, r.updated))
    load()
  }
  const setDefault = async (id: string) => {
    try {
      await api('PUT', '/api/me/github/default', { id })
      toast(t('Saved — applies to agents and shells started from now on'))
      load()
    } catch (e) {
      toastError(e)
    }
  }

  const working = conns.filter((c) => !c.broken)
  return (
    <section class="card col gap">
      <h3>
        GitHub{' '}
        {working.length > 0 ? (
          <span class="chip ok-chip">
            <ICheck size={11} /> {working.length === 1 ? '@' + working[0].login : t('{n} accounts', { n: working.length })}
          </span>
        ) : (
          d && <span class="chip">{t('not connected')}</span>
        )}
      </h3>
      {!d && <Spinner />}
      {d && !d.app && (
        <p class="dim small">
          {me.value?.admin
            ? rich(t('Set up GitHub in {where}, so that everyone here can connect their account.'), { where: <a href="#/admin/github">{t('Admin → GitHub')}</a> })
            : rich(t('GitHub isn’t set up on this Collie yet. Ask an admin, or put a {var} in My environment below.'), { var: <code>GH_TOKEN</code> })}
        </p>
      )}
      {d?.app && (
        <>
          <p class="dim small">
            {conns.length === 0
              ? t('Lets your agents clone, push and open pull requests in the repositories you choose. You sign in on GitHub; there is no token to copy.')
              : t('Each project’s agents get one of these: the default, unless you choose another one, or none, in the project’s Settings. Connect a personal and a work account to keep them apart.')}
          </p>
          {conns.map((c) => (
            <ConnRow key={c.id} c={c} isDefault={c.id === d.default} installUrl={d.app!.installUrl} onChanged={() => load().catch(toastError)} />
          ))}
          {conns.length > 1 && <p class="dim small">{t('Choose repositories, too, applies to the account signed in on github.com: switch to the matching one there first.')}</p>}
          {conns.length > 0 && (
            <label class="field">
              <span class="field-l">{t('Default')}</span>
              <select class="select" value={d.default || 'none'} onChange={(e) => setDefault((e.target as HTMLSelectElement).value)}>
                {conns.map((c) => (
                  <option key={c.id} value={c.id}>
                    {connName(c)}
                  </option>
                ))}
                <option value="none">{t('Don’t use GitHub')}</option>
              </select>
              <span class="field-h">{t('For projects without a choice of their own, and Home.')}</span>
            </label>
          )}
          {result && (
            <div class="gh-note small row gap">
              <span class="grow">{result}</span>
              <button class="link-btn" onClick={() => setResult('')}>
                {t('Close')}
              </button>
            </div>
          )}
          {!pending && (
            <div>
              <button class={conns.length === 0 ? 'btn primary small' : 'btn small'} onClick={start} disabled={busy}>
                {busy ? <Spinner size={12} /> : conns.length > 0 && <IPlus size={12} />} {conns.length === 0 ? t('Connect GitHub') : t('Connect another account')}
              </button>
            </div>
          )}
          {pending && (
            <>
              {pending.another && (
                <p class="gh-note small">
                  {t('GitHub connects the account you are signed in to on github.com in this browser. To connect another account, switch to it there first (your profile picture → Switch account, or sign out and in again), then continue.')}
                </p>
              )}
              <div>
                <a class="btn primary small" href={pending.url} target="_blank" rel="noopener">
                  {t('Continue on GitHub')} <IExternal size={12} />
                </a>
              </div>
              <Waiting onCode={finish} onCancel={() => setPending(null)} />
            </>
          )}
          <p class="dim small">
            {rich(conns.length > 1 ? t('A {var} in My environment or in a project’s secrets is used instead of these.') : t('A {var} in My environment or in a project’s secrets is used instead of this.'), { var: <code>GH_TOKEN</code> })}
          </p>
        </>
      )}
    </section>
  )
}

/** The choice of a GitHub connection for a project: "" = the default. */
export function ConnSelect({ d, value, onChange, id }: { d: MyGitHub; value: string; onChange: (v: string) => void; id?: string }) {
  const conns = d.conns || []
  const def = conns.find((c) => c.id === d.default)
  // A connection the project chose that is gone: shown as none, as it is.
  const v = value && value !== 'none' && !conns.some((c) => c.id === value) ? 'none' : value
  return (
    <select class="select" id={id} value={v} onChange={(e) => onChange((e.target as HTMLSelectElement).value)}>
      <option value="">{t('Default: {name}', { name: def ? connName(def) : t('none') })}</option>
      {conns.map((c) => (
        <option key={c.id} value={c.id}>
          {connName(c)}
        </option>
      ))}
      <option value="none">{t('Don’t use GitHub')}</option>
    </select>
  )
}

/** Per-project connection choice (Project → Settings). */
export function ProjectGitHub({ projectId, isolated }: { projectId: string; isolated: boolean }) {
  const [d, setD] = useState<MyGitHub | null>(null)
  useEffect(() => {
    loadMyGitHub().then(setD).catch(() => {})
  }, [projectId])
  if (!d?.app) return null
  const conns = d.conns || []
  const chosen = d.projects?.[projectId] || ''
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/github/projects/${projectId}`, { id })
      setD({ ...d, projects: { ...(d.projects || {}), [projectId]: id } })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
  }
  const effective = chosen === '' ? d.default || 'none' : chosen
  return (
    <section class="card col gap">
      <h3>GitHub</h3>
      <p class="dim small">
        {t('Which of your GitHub connections agents use in this project. Other members of a group project choose their own.')}
        {isolated && ' ' + t('Your container here has only this connection’s token.')}
      </p>
      {conns.length === 0 ? (
        <p class="warn small">
          {t('Not connected to GitHub.')} <a href="#/account/agents">{t('Connect')}</a>
        </p>
      ) : (
        <>
          <ConnSelect d={d} value={chosen} onChange={pick} />
          {(effective === 'none' || !conns.some((c) => c.id === effective)) && <p class="dim small">{t('Agents here get no GitHub token from Collie.')}</p>}
        </>
      )}
      <p class="dim small">
        {rich(t('A {var} in My environment or in this project’s secrets is used instead.'), { var: <code>GH_TOKEN</code> })}
      </p>
    </section>
  )
}

// ---- Admin → GitHub ----

const PERMISSION_LABELS: Record<string, string> = {
  contents: 'Contents',
  pull_requests: 'Pull requests',
  issues: 'Issues',
  checks: 'Checks',
  statuses: 'Commit statuses',
  actions: 'Actions',
  metadata: 'Metadata',
}

export function GitHubAdmin() {
  const [d, setD] = useState<AdminGitHub | null>(null)
  const [org, setOrg] = useState('')
  const [form, setForm] = usePending<{ action: string; manifest: string; state: string; waiting?: boolean }>('collie.github.app')
  const waiting = !!form?.waiting
  const setWaiting = (w: boolean) => form && setForm({ ...form, waiting: w })
  const [busy, setBusy] = useState(false)

  const load = () =>
    api<AdminGitHub>('GET', '/api/admin/github').then((g) => {
      setD(g)
      if (g.app) setForm(null)
      return g
    })
  useEffect(() => {
    load().catch(toastError)
  }, [])
  useGitHubChanges(() => load().catch(() => {}))
  useEffect(() => {
    if (!waiting) return
    const id = setInterval(() => load().catch(() => {}), 3000)
    return () => clearInterval(id)
  }, [waiting])

  const prepare = async () => {
    setBusy(true)
    try {
      const r = await api<{ action: string; manifest: string }>('POST', '/api/admin/github/manifest', { org })
      setForm({ ...r, state: new URL(r.action).searchParams.get('state') || '' })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const finish = async (code: string) => {
    const r = await api<{ app: AppView }>('POST', '/api/admin/github/app', { code, state: form!.state })
    toast(t('Created {name}.', { name: r.app.name }))
    load()
  }
  const remove = async () => {
    if (!confirm(t('Remove the GitHub App from Collie? Everyone’s GitHub connection ends here. Delete the app on GitHub too, from its settings.'))) return
    try {
      await api('DELETE', '/api/admin/github/app')
      load()
    } catch (e) {
      toastError(e)
    }
  }

  if (!d) return <Spinner />
  const perms = Object.entries(d.permissions)
    .filter(([k]) => k !== 'metadata')
    .map(([k, v]) => `${PERMISSION_LABELS[k] || k} (${v === 'write' ? t('read and write') : t('read')})`)
    .join(', ')
  const a = d.app
  return (
    <section class="card col gap">
      <h3>{t('GitHub App')}</h3>
      {a ? (
        <>
          <div class="kv">
            <span>{t('Name')}</span>
            <a href={a.url} target="_blank" rel="noopener">
              {a.name}
            </a>
            <span>{t('Owner')}</span>
            <span>{a.owner}</span>
            <span>{t('Connected users')}</span>
            <span>{d.connected ?? 0}</span>
          </div>
          <p class="dim small">{t('Everyone connects their GitHub account in Account → Agent accounts, and chooses there which repositories it reaches. An organization’s owner can install the app for all of its repositories at once.')}</p>
          <div class="row gap wrap">
            <a class="btn small" href={a.installUrl} target="_blank" rel="noopener">
              {t('Install on GitHub')} <IExternal size={12} />
            </a>
            <a class="btn small" href={a.settingsUrl} target="_blank" rel="noopener">
              {t('Settings on GitHub')} <IExternal size={12} />
            </a>
            <button class="btn small danger" onClick={remove}>
              {t('Remove')}
            </button>
          </div>
        </>
      ) : (
        <>
          <p class="dim small">{t('Create a GitHub App for this Collie, so that everyone here can connect their GitHub account instead of pasting a token. Collie fills in the form on GitHub; you only confirm it there.')}</p>
          <p class="dim small">{t('It asks for: {perms}. Nothing that runs or changes workflows.', { perms })}</p>
          {!form && (
            <>
              <label class="field">
                <span class="field-l">{t('Organization (optional)')}</span>
                <input class="input" value={org} placeholder={t('Your own account')} onInput={(e) => setOrg((e.target as HTMLInputElement).value)} />
                <span class="field-h">{t('A GitHub organization you own, to own the app. Empty: your own account.')}</span>
              </label>
              <div>
                <button class="btn primary small" onClick={prepare} disabled={busy}>
                  {busy && <Spinner size={12} />} {t('Create GitHub App')}
                </button>
              </div>
            </>
          )}
          {form && (
            <>
              <form method="post" action={form.action} target="_blank" rel="noopener" onSubmit={() => setWaiting(true)}>
                <input type="hidden" name="manifest" value={form.manifest} />
                <button class="btn primary small" type="submit">
                  {t('Continue on GitHub')} <IExternal size={12} />
                </button>
              </form>
              <p class="dim small">{t('On GitHub, check the name (it must be unique on GitHub) and press Create.')}</p>
              {waiting && (
                <Waiting
                  onCode={finish}
                  onCancel={() => setForm(null)}
                />
              )}
            </>
          )}
        </>
      )}
    </section>
  )
}
