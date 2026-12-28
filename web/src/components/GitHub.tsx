import { signal } from '@preact/signals'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { authed, go, me, paddockById, toast, toastError } from '../store'
import type { PaddockGitHub } from '../types'
import { copyText } from '../util'
import { ICheck, IExternal, IPlus, ITrash, Spinner } from './icons'
import { Modal, rich } from './ui'

// Connecting GitHub (package github on the server): an admin creates this
// Collie's GitHub App once (Admin → GitHub), then everyone connects their
// own account (Account → Agent accounts). With or without the app, an
// account can also be connected with GitHub CLI's sign-in, which the
// server runs (`gh auth login`), or a pasted token (server/ghcli.go).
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
  /** How it was made: "" through the GitHub App, "gh" with GitHub CLI's
   *  sign-in, "token" with a pasted token. */
  kind?: '' | 'gh' | 'token'
  label: string
  login: string
  name?: string
  connectedAt: number
  broken?: string
  /** A token's: what sort it is, its OAuth scopes, when it expires (Unix seconds). */
  tokenType?: '' | 'oauth' | 'classic' | 'fine-grained'
  scopes?: string[]
  expires?: number
}
export interface MyGitHub {
  app?: { name: string; url: string; installUrl: string }
  /** GitHub CLI's sign-in can run on this server. */
  cli?: boolean
  conns?: Conn[]
  /** The connection of projects without a choice ("" = none). */
  default?: string
  /** Project id → connection id, or "none". */
  projects?: Record<string, string>
  /** Paddock id → the connection its projects without a choice (and my
   *  Home there) use; a paddock not here has none. */
  paddocks?: Record<string, string>
}

export const loadMyGitHub = () => api<MyGitHub>('GET', '/api/me/github')

/** What a token connection is: GitHub CLI's (its sign-in, or what `gh auth token` printed), a personal access token, or another token. */
const kindLabel = (c: Conn) =>
  c.kind === 'gh' || c.tokenType === 'oauth' ? 'GitHub CLI' : c.tokenType === 'classic' || c.tokenType === 'fine-grained' ? t('Personal access token') : t('Token')

/** How a connection is named in a list: its name, the account, and how it is connected if not through the app. */
export const connName = (c: Conn) => {
  const n = c.label && c.label !== c.login ? `${c.label} (@${c.login})` : `@${c.login}`
  return c.kind ? `${n} · ${kindLabel(c)}` : n
}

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

/** Where a token connection reaches, as GitHub says now (it also finds
 *  out whether GitHub still takes the token). */
function TokenReach({ c, onChanged }: { c: Conn; onChanged: () => void }) {
  const [st, setSt] = useState<Conn | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    setSt(null)
    setErr('')
    if (c.broken) return
    api<{ conn: Conn }>('GET', `/api/me/github/conns/${c.id}/check`)
      .then((r) => {
        setSt(r.conn)
        if (r.conn.broken) onChanged()
      })
      .catch((e) => setErr(ts(e.message)))
  }, [c.id, c.connectedAt, c.broken])
  if (c.broken) return <div class="err small">{ts(c.broken)}</div>
  const x = st || c
  const scopes = x.scopes || []
  return (
    <>
      <p class="dim small">
        {x.tokenType === 'fine-grained' ? t('Reaches the repositories chosen for this token on GitHub.') : t('Reaches every repository @{login} can.', { login: x.login })}
        {scopes.length > 0 && (
          <>
            <br />
            {t('Scopes: {scopes}.', { scopes: scopes.join(', ') })}
          </>
        )}
        {!!x.expires && (
          <>
            <br />
            {t('Expires on {date}.', { date: new Date(x.expires * 1000).toLocaleDateString() })}
          </>
        )}
      </p>
      {x.tokenType !== 'fine-grained' && scopes.length > 0 && !scopes.includes('repo') && <div class="warn small">{t('Without the repo scope, it can’t reach private repositories.')}</div>}
      {err && <div class="err small">{err}</div>}
    </>
  )
}

/** Where to revoke a token on GitHub, which Collie can't do. */
const revokeHint = (c: Conn) =>
  c.kind === 'gh' || c.tokenType === 'oauth'
    ? t('Collie no longer has the token. To revoke it on GitHub too: Settings → Applications → Authorized OAuth Apps → GitHub CLI (that signs GitHub CLI out of the account everywhere).')
    : c.tokenType === 'classic' || c.tokenType === 'fine-grained'
      ? t('Collie no longer has the token. To revoke it on GitHub too: Settings → Developer settings → Personal access tokens.')
      : t('Collie no longer has the token. Revoke it on GitHub where you made it.')

/** One connection: its name (editable), account, default mark, and where
 *  it reaches. */
function ConnRow({ c, isDefault, installUrl, onChanged, onNote }: { c: Conn; isDefault: boolean; installUrl?: string; onChanged: () => void; onNote: (text: string) => void }) {
  const [editing, setEditing] = useState(false)
  const [renew, setRenew] = useState(false)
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
      if (c.kind) onNote(t('Disconnected @{login}.', { login: c.login }) + ' ' + revokeHint(c))
      else toast(r.revoked ? t('Disconnected') : t('Disconnected here, but GitHub didn’t confirm it: revoke Collie under GitHub → Settings → Applications.'))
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
            {c.kind && <span class="chip">{kindLabel(c)}</span>}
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
      {c.kind ? <TokenReach c={c} onChanged={onChanged} /> : installUrl && <ConnRepos c={c} installUrl={installUrl} />}
      {c.kind === 'token' && (
        <div>
          <button class="btn small" type="button" onClick={() => setRenew(true)}>
            {t('Paste a new token')}
          </button>
        </div>
      )}
      {renew && <GitHubTokenModal replace={c} onClose={() => setRenew(false)} onDone={(text) => (onNote(text), onChanged())} />}
    </div>
  )
}

// ---- GitHub CLI's sign-in, and pasted tokens ----

/** GitHub CLI's sign-in that the server runs (`gh auth login`). */
interface CLISignIn {
  id: string
  state: 'starting' | 'code' | 'done' | 'error'
  /** GitHub's page to enter the code on. */
  url: string
  userCode: string
  expiresAt?: number
  reason?: 'setup' | 'expired' | 'refused' | 'failed'
  /** What gh or Collie said. */
  detail?: string
  login?: string
  updated?: boolean
}

function cliError(l: CLISignIn): string {
  switch (l.reason) {
    case 'expired':
      return t('The code expired before you finished. Start again.')
    case 'refused':
      return t('GitHub CLI didn’t get a sign-in: the code expired, or it was cancelled on GitHub. Start again.')
    case 'setup':
      return t('Collie couldn’t start GitHub CLI: {detail}', { detail: l.detail || '' })
  }
  return t('The sign-in failed: {detail}', { detail: l.detail || t('unknown error') })
}

/** Signs an account in with GitHub CLI: GitHub's page for devices, and the one-time code to enter there. */
function GitHubCLIModal({ another, onClose, onDone }: { another: boolean; onClose: () => void; onDone: (text: string) => void }) {
  const [login, setLogin] = useState<CLISignIn | null>(null)
  const [err, setErr] = useState('')
  const idRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let alive = true
    let timer: number | undefined
    const poll = async () => {
      if (!alive || !idRef.current) return
      try {
        const l = await api<CLISignIn>('GET', `/api/me/github/cli/${idRef.current}`)
        if (!alive) return
        setLogin(l)
        if (l.state === 'done') {
          doneRef.current = true
          announce()
          onDone(connectedText(l.login || '', !!l.updated))
          return
        }
        if (l.state === 'error') return
      } catch (e) {
        if (alive) setErr(ts(String((e as Error).message || e)))
        return
      }
      timer = window.setTimeout(poll, 1500)
    }
    api<CLISignIn>('POST', '/api/me/github/cli')
      .then((l) => {
        if (!alive) {
          api('DELETE', `/api/me/github/cli/${l.id}`).catch(() => {})
          return
        }
        idRef.current = l.id
        setLogin(l)
        timer = window.setTimeout(poll, 1000)
      })
      .catch((e) => alive && setErr(ts(String(e.message || e))))
    return () => {
      alive = false
      clearTimeout(timer)
      if (idRef.current && !doneRef.current) api('DELETE', `/api/me/github/cli/${idRef.current}`).catch(() => {})
    }
  }, [])

  const failed = err || (login?.state === 'error' ? cliError(login) : '')
  const done = login?.state === 'done'
  return (
    <Modal title={t('Sign in with GitHub CLI')} onClose={onClose}>
      {failed && <div class="error-box">{failed}</div>}
      {failed && login?.reason === 'refused' && login.detail && <p class="dim small mono">{login.detail}</p>}
      {!failed && (!login || login.state === 'starting') && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Starting GitHub CLI… The first time can take a minute.')}
        </p>
      )}
      {!failed && login?.state === 'code' && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open GitHub’s page for signing in devices.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open GitHub')} <IExternal size={12} />
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          <p class={another ? 'gh-note small' : 'dim small'}>{t('GitHub connects the account you are signed in to on github.com there. To connect another account, switch to it first (your profile picture → Switch account).')}</p>
          <p>
            <b>2.</b> {t('Enter this one-time code there, and authorize GitHub CLI.')}
          </p>
          <div class="row gap wrap">
            <div class="aws-code mono">{login.userCode}</div>
            <button class="btn small" onClick={() => copyText(login.userCode).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy code')}
            </button>
          </div>
          <p class="dim small">{t('The code works for 15 minutes. Enter it only if you started this sign-in yourself.')}</p>
          <p class="dim small row gap">
            <Spinner size={12} /> {t('Waiting for you to finish signing in…')}
          </p>
        </div>
      )}
      {!failed && done && (
        <p class="row gap">
          <ICheck size={16} /> {connectedText(login.login || '', !!login.updated)}
        </p>
      )}
      <div class="modal-actions">
        {done ? (
          <button class="btn primary" onClick={onClose}>
            {t('Close')}
          </button>
        ) : (
          <button class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
        )}
      </div>
    </Modal>
  )
}

/** Makes a pasted token one of my connections: with a name, one of its
 *  own (another token for the same account sits beside it); with
 *  replace, a new token for that connection. */
export function GitHubTokenModal({ onClose, onDone, label: initial = '', replace, named }: { onClose: () => void; onDone: (text: string, conn: Conn) => void; label?: string; replace?: Conn; named?: boolean }) {
  const [token, setToken] = useState('')
  const [label, setLabel] = useState(initial)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    try {
      const r = await api<{ login: string; updated: boolean; conn: Conn }>('POST', '/api/me/github/token', { token, label: replace ? '' : label.trim(), replace: replace?.id || '' })
      announce()
      onDone(connectedText(r.login, r.updated), r.conn)
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={replace ? t('A new token for {name}', { name: connName(replace) }) : t('Paste a GitHub token')} onClose={onClose}>
      <div class="col gap">
        {!replace && (
          <label class="field">
            <span class="field-l">{t('Name')}</span>
            <input class="input" maxLength={60} value={label} placeholder={t('e.g. Acme')} onInput={(e) => setLabel((e.target as HTMLInputElement).value)} />
            <span class="field-h">
              {named || label.trim()
                ? t('A token with a name of its own is a connection of its own, next to your other tokens for the same account: say, one fine-grained token per customer’s organization.')
                : t('Without a name, a token for an account you connected with a token before renews that connection.')}
            </span>
          </label>
        )}
        <p class="dim small">{rich(t('What {cmd} prints on a computer where GitHub CLI is signed in, or a personal access token.'), { cmd: <code>gh auth token</code> })}</p>
        <p class="dim small">{t('A personal access token needs, if classic, the repo and read:org scopes; if fine-grained, the repositories your agents may use, with Contents, Pull requests and Issues: Read and write.')}</p>
        <input
          class="input mono"
          type="password"
          autocomplete="off"
          spellcheck={false}
          value={token}
          autofocus
          aria-label={t('Token')}
          placeholder="ghp_… / github_pat_… / gho_…"
          onInput={(e) => setToken((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => e.key === 'Enter' && token.trim() && !busy && save()}
        />
        <p class="dim small">{t('Collie keeps it, and gives it only to the projects that use this connection. It can’t renew it: when the token expires or is revoked, paste a new one.')}</p>
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={!token.trim() || busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </Modal>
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
  const [modal, setModal] = useState<'cli' | 'token' | null>(null)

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
  const reload = () => load().catch(toastError)
  const connected = (text: string) => {
    setResult(text)
    reload()
  }
  return (
    <section class="card col gap" data-at="github">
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
      {d && (
        <>
          <p class="dim small">
            {conns.length > 0
              ? t('Each project’s agents get one of these: the default, unless you choose another one, or none, in the project’s Settings. Connect a personal and a work account to keep them apart.')
              : d.app
                ? t('Lets your agents clone, push and open pull requests in the repositories you choose. You sign in on GitHub; there is no token to copy.')
                : t('Lets your agents clone, push and open pull requests as you: sign in with GitHub CLI, as gh auth login does, or paste a token.')}
          </p>
          {conns.map((c) => (
            <ConnRow key={c.id} c={c} isDefault={c.id === d.default} installUrl={d.app?.installUrl} onChanged={reload} onNote={setResult} />
          ))}
          {conns.filter((c) => !c.kind).length > 1 && <p class="dim small">{t('Choose repositories, too, applies to the account signed in on github.com: switch to the matching one there first.')}</p>}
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
            <div class="row gap wrap">
              {d.app && (
                <button class={conns.length === 0 ? 'btn primary small' : 'btn small'} onClick={start} disabled={busy}>
                  {busy ? <Spinner size={12} /> : conns.length > 0 && <IPlus size={12} />} {conns.length === 0 ? t('Connect GitHub') : t('Connect another account')}
                </button>
              )}
              {d.cli && (
                <button class={!d.app && conns.length === 0 ? 'btn primary small' : 'btn small'} onClick={() => (setResult(''), setModal('cli'))}>
                  {t('Sign in with GitHub CLI')}
                </button>
              )}
              <button class={!d.app && !d.cli && conns.length === 0 ? 'btn primary small' : 'btn small'} onClick={() => (setResult(''), setModal('token'))}>
                {t('Paste a token')}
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
          {/* One block, so that the notes' margins collapse. */}
          <div>
            {d.app ? (
              <p class="dim small">{t('Connect GitHub reaches only the repositories you choose, with the app’s permissions. GitHub CLI’s sign-in and a token reach what your account (or the token) can.')}</p>
            ) : (
              me.value?.admin && <p class="dim small">{rich(t('To have agents reach only the repositories each person chooses, set up a GitHub App in {where}.'), { where: <a href="#/admin/github">{t('Settings → GitHub → GitHub App')}</a> })}</p>
            )}
            <p class="dim small">
              {rich(conns.length > 1 ? t('A {var} in My environment or in a project’s secrets is used instead of these.') : t('A {var} in My environment or in a project’s secrets is used instead of this.'), { var: <code>GH_TOKEN</code> })}
            </p>
          </div>
        </>
      )}
      {modal === 'cli' && <GitHubCLIModal another={conns.length > 0} onClose={() => setModal(null)} onDone={connected} />}
      {modal === 'token' && <GitHubTokenModal onClose={() => setModal(null)} onDone={connected} />}
    </section>
  )
}

/** The connection projects without a choice use: in a paddock, the one
 *  chosen for it (none until one is), else the default. */
export const defaultConn = (d: MyGitHub, paddock?: string): string => (paddock ? d.paddocks?.[paddock] || '' : d.default || '')

/** The choice of a GitHub connection for a project: "" = the default (in
 *  a paddock, the paddock's). */
export function ConnSelect({ d, value, onChange, id, paddock }: { d: MyGitHub; value: string; onChange: (v: string) => void; id?: string; paddock?: string }) {
  const conns = d.conns || []
  const def = conns.find((c) => c.id === defaultConn(d, paddock))
  const name = def ? connName(def) : t('none')
  // A connection the project chose that is gone: shown as none, as it is.
  const v = value && value !== 'none' && !conns.some((c) => c.id === value) ? 'none' : value
  return (
    <select class="select" id={id} value={v} onChange={(e) => onChange((e.target as HTMLSelectElement).value)}>
      <option value="">{paddock ? t('The paddock’s: {name}', { name }) : t('Default: {name}', { name })}</option>
      {conns.map((c) => (
        <option key={c.id} value={c.id}>
          {connName(c)}
        </option>
      ))}
      <option value="none">{t('Don’t use GitHub')}</option>
    </select>
  )
}

/** Per-project connection choice (Project → Settings). In a paddock, the
 *  default is the paddock's connection, and Collie says whether the one
 *  used reaches beyond the paddock's repositories. */
export function ProjectGitHub({ projectId, isolated, paddock }: { projectId: string; isolated: boolean; paddock?: string }) {
  const [d, setD] = useState<MyGitHub | null>(null)
  const [f, setF] = useState<PaddockGitHub | null>(null)
  // Again when it moves to another paddock: the move drops the choices
  // made for it.
  useEffect(() => {
    loadMyGitHub().then(setD).catch(() => {})
  }, [projectId, paddock || ''])
  const chosen = d?.projects?.[projectId] || ''
  const effective = !d ? '' : chosen === '' ? defaultConn(d, paddock) || 'none' : chosen
  useEffect(() => {
    setF(null)
    if (!paddock || !d || effective === 'none' || !d.conns?.some((c) => c.id === effective)) return
    api<PaddockGitHub>('GET', `/api/paddocks/${paddock}/github?conn=${encodeURIComponent(effective)}`)
      .then(setF)
      .catch(() => {})
  }, [paddock, effective, !!d])
  if (!d || (!d.app && !d.cli && !d.conns?.length)) return null
  const conns = d.conns || []
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/github/projects/${projectId}`, { id })
      setD({ ...d, projects: { ...(d.projects || {}), [projectId]: id } })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
  }
  return (
    <section class="card col gap" data-at="github">
      <h3>GitHub</h3>
      <p class="dim small">
        {t('Which of your GitHub connections agents use in this project. Other members of a group project choose their own.')}
        {isolated && ' ' + t('Your container here has only this connection’s token.')}
        {paddock && ' ' + t('In a paddock, the default is the connection you chose for the paddock. Choosing another one here asks for your passkey.')}
      </p>
      {conns.length === 0 ? (
        <p class="warn small">
          {t('Not connected to GitHub.')} <a href="#/account/agents">{t('Connect')}</a>
        </p>
      ) : (
        <>
          <ConnSelect d={d} value={chosen} onChange={pick} paddock={paddock} />
          {(effective === 'none' || !conns.some((c) => c.id === effective)) && <p class="dim small">{t('Agents here get no GitHub token from Collie.')}</p>}
          {f && <GitHubFit f={f} />}
          {paddock && (
            <p class="dim small">
              <a href={`#/account/paddocks/${paddock}`}>{t('The paddock’s GitHub connection')}</a>
            </p>
          )}
        </>
      )}
      <p class="dim small">
        {!paddock
          ? rich(t('A {var} in My environment or in this project’s secrets is used instead.'), { var: <code>GH_TOKEN</code> })
          : paddockById.value.get(paddock)?.githubFitOnly
            ? rich(t('A {var} in the paddock’s secrets is used instead. This paddock takes only connections that reach just its repositories, so one in your variables for it, your Claude account or this project’s secrets isn’t used.'), { var: <code>GH_TOKEN</code> })
            : rich(t('A {var} in the paddock’s secrets, your variables for it or this project’s secrets is used instead.'), { var: <code>GH_TOKEN</code> })}
      </p>
    </section>
  )
}

/** How a connection fits a paddock: whether it reaches only the
 *  repositories of the paddock's owners. */
export function GitHubFit({ f, onCheck }: { f: PaddockGitHub; onCheck?: () => void }) {
  return (
    <>
      <FitLine f={f} onCheck={onCheck} />
      {f.unused && f.state !== 'none' && (
        <p class="warn small">{t('Not used here: this paddock takes only connections that reach just its repositories. Its agents get no GitHub token from this one.')}</p>
      )}
    </>
  )
}

function FitLine({ f, onCheck }: { f: PaddockGitHub; onCheck?: () => void }) {
  const owners = f.owners.join(', ')
  const repos = (f.insideRepos || []).join(', ')
  const outside = (f.outside || []).join(', ')
  const n = (x: number) => (f.more ? t('{n}+', { n: x }) : String(x))
  const again = onCheck && (
    <>
      {' '}
      <button type="button" class="link-btn" onClick={onCheck}>
        {t('Check again')}
      </button>
    </>
  )
  switch (f.state) {
    case 'ok':
      return (
        <div class="pd-fit ok-fit small">
          <ICheck size={13} />
          <span>
            {f.inside === 0
              ? t('Reaches no repository on GitHub yet.')
              : repos
                ? t('Reaches only {n} repositories of {owners} ({repos}). That matches the remotes of this paddock’s projects.', { n: n(f.inside), owners, repos })
                : t('Reaches only {n} repositories of {owners}. That matches the remotes of this paddock’s projects.', { n: n(f.inside), owners })}
            {again}
          </span>
        </div>
      )
    case 'warn':
      return (
        <div class="pd-fit warn-fit small">
          <span aria-hidden="true">⚠</span>
          <span>
            {f.owners.length
              ? t('This connection also reaches beyond {owners} ({outside}: {n} repositories). Agents here could clone and push other customers’ repositories.', { owners, outside, n: n(f.outsideRepos || 0) })
              : t('This connection reaches {n} repositories ({outside}), and no project here has a GitHub remote to compare them with. Agents here could clone and push other customers’ repositories.', { outside, n: n(f.outsideRepos || 0) })}
            {again}
          </span>
        </div>
      )
    case 'unknown':
      return (
        <div class="pd-fit small">
          <span>
            {f.error
              ? t('Collie couldn’t ask GitHub where it reaches: {error}', { error: ts(f.error) })
              : f.more
                ? t('This connection reaches more than {n} repositories. Those Collie counted are all {owners}’s, but it can’t tell whether the rest are other customers’.', { n: f.inside, owners })
                : t('Collie hasn’t asked GitHub where it reaches yet.')}
            {again}
          </span>
        </div>
      )
  }
  return null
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
    <section class="card col gap" data-at="github-app">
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
          <p class="dim small">{t('Everyone connects their GitHub account in Settings → GitHub, and chooses there which repositories it reaches. An organization’s owner can install the app for all of its repositories at once.')}</p>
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
          <p class="dim small">{t('Without an app, everyone can still connect their account with GitHub CLI’s sign-in or a token, in Settings → GitHub. Those reach every repository the account can, not only the ones chosen for the app.')}</p>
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
