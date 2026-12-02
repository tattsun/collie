import { signal } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { authed, go, me, toast, toastError } from '../store'
import { copyText } from '../util'
import { ICheck, IExternal, Spinner } from './icons'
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
interface Conn {
  login: string
  name?: string
  connectedAt: number
  broken?: string
}
interface MyGitHub {
  app?: { name: string; url: string; installUrl: string }
  conn?: Conn
}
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
        : api<{ login: string }>('POST', '/api/me/github/finish', { code: r.code, state: r.state }).then((x) => t('Connected as @{login}.', { login: x.login }))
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

export function GitHubCard() {
  const [d, setD] = useState<MyGitHub | null>(null)
  const [repos, setRepos] = useState<Installation[] | null>(null)
  const [reposErr, setReposErr] = useState('')
  // A sign-in in progress: its authorize URL, and the connection time it
  // replaces (to tell when it is done).
  const [pending, setPending] = usePending<{ url: string; state: string; prev: number }>('collie.github.connect')
  const [busy, setBusy] = useState(false)

  const loadRepos = () =>
    api<{ installations: Installation[] }>('GET', '/api/me/github/repos')
      .then((r) => {
        setRepos(r.installations)
        setReposErr('')
      })
      .catch((e) => setReposErr(ts(e.message)))
  const load = async () => {
    const g = await api<MyGitHub>('GET', '/api/me/github')
    setD(g)
    if (g.conn && !g.conn.broken) loadRepos()
    else setRepos(null)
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
      if (g?.conn && !g.conn.broken && g.conn.connectedAt !== pending.prev) {
        setPending(null)
        toast(t('Connected as @{login}. Agents and terminals started from now on use it.', { login: g.conn.login }))
      }
    }, 3000)
    return () => clearInterval(id)
  }, [pending])

  const start = async () => {
    setBusy(true)
    try {
      const r = await api<{ url: string }>('POST', '/api/me/github/connect')
      setPending({ url: r.url, state: new URL(r.url).searchParams.get('state') || '', prev: d?.conn?.connectedAt || 0 })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const finish = async (code: string) => {
    const r = await api<{ login: string }>('POST', '/api/me/github/finish', { code, state: pending!.state })
    setPending(null)
    toast(t('Connected as @{login}. Agents and terminals started from now on use it.', { login: r.login }))
    load()
  }
  const disconnect = async () => {
    if (!confirm(t('Disconnect GitHub? Your agents lose access to your repositories through it.'))) return
    try {
      const r = await api<{ revoked: boolean }>('DELETE', '/api/me/github')
      toast(r.revoked ? t('Disconnected') : t('Disconnected here, but GitHub didn’t confirm it: revoke Collie under GitHub → Settings → Applications.'))
      load()
    } catch (e) {
      toastError(e)
    }
  }

  const conn = d?.conn
  const ok = !!conn && !conn.broken
  return (
    <section class="card col gap">
      <h3>
        GitHub{' '}
        {ok ? (
          <span class="chip ok-chip">
            <ICheck size={11} /> @{conn!.login}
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
      {d?.app && !ok && !pending && (
        <>
          {conn?.broken && <div class="err small">{ts(conn.broken)}</div>}
          <p class="dim small">{t('Lets your agents clone, push and open pull requests in the repositories you choose. You sign in on GitHub; there is no token to copy.')}</p>
          <div>
            <button class="btn primary small" onClick={start} disabled={busy}>
              {busy && <Spinner size={12} />} {t('Connect GitHub')}
            </button>
          </div>
        </>
      )}
      {pending && (
        <>
          <div>
            <a class="btn primary small" href={pending.url} target="_blank" rel="noopener">
              {t('Continue on GitHub')} <IExternal size={12} />
            </a>
          </div>
          <Waiting onCode={finish} onCancel={() => setPending(null)} />
        </>
      )}
      {ok && d?.app && (
        <>
          <p class="dim small">{t('Your agents reach these through {app}:', { app: d.app.name })}</p>
          {repos === null && !reposErr && <Spinner size={14} />}
          {reposErr && <div class="err small">{reposErr}</div>}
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
          <div class="row gap wrap">
            <a class="btn small" href={d.app.installUrl} target="_blank" rel="noopener">
              {t('Choose repositories')} <IExternal size={12} />
            </a>
            <button class="btn small" onClick={disconnect}>
              {t('Disconnect')}
            </button>
          </div>
        </>
      )}
      {d?.app && (
        <p class="dim small">
          {rich(t('A {var} in My environment or in a project’s secrets is used instead of this.'), { var: <code>GH_TOKEN</code> })}
        </p>
      )}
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
