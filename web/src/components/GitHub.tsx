import { computed, signal } from '@preact/signals'
import type { ComponentChildren } from 'preact'
import { useEffect, useId, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { connecting, creating, TTL, type Connecting, type Ended } from '../githubPending'
import { t, ts } from '../i18n'
import { draftOf, dropDrafts, hasDraft, same } from '../settingsDrafts'
import { authed, desktop, go, me, onlyChosen, paddockById, paddocks, projects, sandbox, toast, toastError, varsSaved } from '../store'
import type { PaddockGitHub, Project } from '../types'
import { copyText } from '../util'
import { IAlert, ICheck, IExternal, Spinner } from './icons'
import { Levels, Needs, SaveBar, SettingBlock, SettingFailed, SettingField, SettingFixed, SettingLink, SettingRow, SettingSaid, SettingWay } from './SettingRow'
import { PlaceRows } from './SettingsTools'
import { Modal, rich, useSomebodyElse } from './ui'

// Settings → GitHub, and choosing a connection elsewhere (package github on
// the server): an admin creates this Collie's GitHub App once, then everyone
// connects their own account. With or without the app, an account can also be
// connected with GitHub CLI's sign-in, which the server runs (`gh auth
// login`), or a pasted token (server/ghcli.go).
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
  githubId?: number
  name?: string
  /** Who commits are by where it is used ("" = as my profile says). */
  authorName?: string
  authorEmail?: string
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
  /** Who my profile says commits in containers are by. */
  author?: { name: string; email: string }
}

export const loadMyGitHub = () => api<MyGitHub>('GET', '/api/me/github')

const asked = signal<{ uid: string; g: MyGitHub } | null>(null)
/** My connections, for Settings, as it last asked for them: mine only,
 *  whoever was signed in here before. */
export const myGitHub = computed(() => (asked.value && asked.value.uid === me.value?.id ? asked.value.g : null))
let asking: { uid: string; g: Promise<MyGitHub> } | null = null
export function askMyGitHub(): Promise<MyGitHub> {
  const uid = me.value?.id || ''
  // (Settings and its GitHub page ask at the same time.)
  if (asking?.uid === uid) return asking.g
  const now = {
    uid,
    g: loadMyGitHub()
      .then((g) => (asked.value = { uid, g }).g)
      .finally(() => asking === now && (asking = null)),
  }
  asking = now
  return now.g
}

/** What my agents use on GitHub somewhere (session/github_used.go). */
export interface GitHubUse {
  /** The connection, or where the variable is that has the token instead ("" for neither). */
  from: '' | 'connection' | 'server' | 'mine' | 'account' | 'project' | 'paddock' | 'my-variables'
  /** The connection chosen, whether or not it is used. */
  conn?: string
  /** Why it can't be used. */
  off?: 'broken' | 'fit'
}
interface GitHubUsed {
  default: GitHubUse
  projects: Record<string, GitHubUse>
  paddocks: Record<string, GitHubUse>
}
/** (Asks GitHub nothing.) */
export const loadGitHubUsed = () => api<GitHubUsed>('GET', '/api/me/github/used')

/** What a connection is: through the app, or a token, which is GitHub CLI's (its sign-in, or what `gh auth token` printed), a personal access token, or another one. */
const kindLabel = (c: Conn) =>
  !c.kind ? t('GitHub App') : c.kind === 'gh' || c.tokenType === 'oauth' ? 'GitHub CLI' : c.tokenType === 'classic' || c.tokenType === 'fine-grained' ? t('Personal access token') : t('Token')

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
  /** GitHub's own words for it. */
  said: string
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
  return { kind, code: q.get('code') || '', state: q.get('state') || '', error: q.get('error') || '', said: q.get('error_description') || '' }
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
export function useGitHubChanges(fn: () => void) {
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
  const target = `#/settings/github?at=${r.kind === 'app' ? 'github-app' : 'github'}`
  // The page it was begun in, if that is in this browser, says so too.
  const ended = (why: Ended) => {
    const begun = r.kind === 'app' ? creating : connecting
    const v = begun.now()?.v
    if (r.state && v && 'state' in v && v.state === r.state) begun.end(why)
  }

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
      ended(r.error === 'access_denied' ? 'cancelled' : 'failed')
      setMsg(r.error === 'access_denied' ? t('You cancelled on GitHub.') : r.said || r.error)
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
      ended('failed')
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

// ---- one connection ----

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

/** One connection. Where it reaches is asked of GitHub once it is opened. */
/** first: the one Settings leads to for the name and email of commits. */
function ConnRow({ first, c, isDefault, profile, installUrl, onChanged, onNote }: { first: boolean; c: Conn; isDefault: boolean; profile: MyGitHub['author']; installUrl?: string; onChanged: () => void; onNote: (text: string) => void }) {
  const named = c.label !== c.login
  const key = `github/name-${c.id}`
  const commits = `github/commits-${c.id}`
  return (
    <SettingRow
      at={first ? 'github-commits' : undefined}
      name={named ? c.label : '@' + c.login}
      sub={named ? `@${c.login} · ${kindLabel(c)}` : kindLabel(c)}
      value={c.broken ? <Needs>{t('Connect again')}</Needs> : isDefault && t('Used by default')}
      unsaved={hasDraft(key) || hasDraft(commits)}
    >
      {() => <ConnBody c={c} draft={key} commits={commits} profile={profile} installUrl={installUrl} onChanged={onChanged} onNote={onNote} />}
    </SettingRow>
  )
}

function ConnBody({ c, draft: key, commits, profile, installUrl, onChanged, onNote }: { c: Conn; draft: string; commits: string; profile: MyGitHub['author']; installUrl?: string; onChanged: () => void; onNote: (text: string) => void }) {
  const [renew, setRenew] = useState(false)
  const [busy, setBusy] = useState(false)
  const name = draftOf(key, c.label)
  const rename = async (e: Event) => {
    e.preventDefault()
    const label = name.value
    setBusy(true)
    try {
      await api('PATCH', `/api/me/github/conns/${c.id}`, { label })
      name.done(label)
      toast(t('Saved'))
      onChanged()
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  const disconnect = async () => {
    if (!confirm(t('Disconnect @{login}? Projects that use it get no GitHub connection until you choose another.', { login: c.login }))) return
    try {
      const r = await api<{ revoked: boolean }>('DELETE', `/api/me/github/conns/${c.id}`)
      dropDrafts(key)
      dropDrafts(commits)
      if (c.kind) onNote(t('Disconnected @{login}.', { login: c.login }) + ' ' + revokeHint(c))
      else toast(r.revoked ? t('Disconnected') : t('Disconnected here, but GitHub didn’t confirm it: revoke Collie under GitHub → Settings → Applications.'))
      onChanged()
    } catch (err) {
      toastError(err)
    }
  }
  return (
    <>
      {c.kind ? <TokenReach c={c} onChanged={onChanged} /> : installUrl && <ConnRepos c={c} installUrl={installUrl} />}
      <form class="col gap" onSubmit={rename}>
        <label class="field">
          <span class="field-l">{t('Name')}</span>
          <input class="input" value={name.value} maxLength={60} placeholder={c.login} onInput={(e) => name.set((e.target as HTMLInputElement).value)} />
        </label>
        {name.dirty && <SaveBar dirty busy={busy} onDrop={name.drop} />}
      </form>
      {/* (On the server itself, git has the server's own settings.) */}
      {sandbox.value.available && <ConnCommits c={c} draft={commits} profile={profile} onChanged={onChanged} />}
      <div class="row gap wrap">
        {c.kind === 'token' && (
          <button class="btn small" type="button" onClick={() => setRenew(true)}>
            {t('Paste a new token')}
          </button>
        )}
        <button class="btn small danger" type="button" onClick={disconnect}>
          {t('Disconnect')}
        </button>
      </div>
      {renew && <GitHubTokenModal replace={c} onClose={() => setRenew(false)} onDone={(text) => (onNote(text), onChanged())} />}
    </>
  )
}

/** Who commits are by, as my account on GitHub says: its name, as git takes
 *  one (else its login), and the address GitHub gives it for commits, which
 *  is nobody's mailbox. */
function gitHubAuthor(c: Conn) {
  const name = (c.name || '').replace(/[<>\p{Cc}\u2028\u2029]/gu, ' ').replace(/\s+/g, ' ').trim()
  return { name: /[\p{L}\p{N}]/u.test(name) ? name : c.login, email: `${c.githubId}+${c.login}@users.noreply.github.com` }
}

/** The name and email of commits where a connection is used. */
function ConnCommits({ c, draft, profile, onChanged }: { c: Conn; draft: string; profile: MyGitHub['author']; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const title = useId()
  const d = draftOf(draft, { name: c.authorName || '', email: c.authorEmail || '' })
  const github = gitHubAuthor(c)
  const save = async (e: Event) => {
    e.preventDefault()
    const typed = d.value
    setBusy(true)
    try {
      await api('PATCH', `/api/me/github/conns/${c.id}`, { authorName: typed.name, authorEmail: typed.email })
      d.done(typed)
      toast(t('Saved'))
      onChanged()
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form class="col gap gh-commits" aria-labelledby={title} onSubmit={save}>
      <h3 id={title}>{t('Name and email of commits')}</h3>
      <p class="dim small">{rich(t('For the commits your agents and terminals make in containers where this connection is used. A field left empty is as your profile’s gitconfig says ({where}).'), { where: <a href="#/settings/tools?at=my-skills">{t('My skills & MCP')}</a> })}</p>
      <label class="field">
        <span class="field-l">{t('Commit name')}</span>
        <input class="input" value={d.value.name} maxLength={255} placeholder={profile?.name} autocomplete="off" onInput={(e) => d.set({ ...d.value, name: (e.target as HTMLInputElement).value })} />
      </label>
      <label class="field">
        <span class="field-l">{t('Commit email')}</span>
        <input class="input" inputMode="email" value={d.value.email} maxLength={254} placeholder={profile?.email} autocomplete="off" autoCapitalize="off" autoCorrect="off" spellcheck={false} onInput={(e) => d.set({ ...d.value, email: (e.target as HTMLInputElement).value })} />
      </label>
      {!!c.githubId && (
        <SettingWay
          label={t('Fill in from the GitHub account')}
          hint={
            <>
              {by(github)}
              <br />
              {t('GitHub’s no-reply address: the commits count as this account’s there, without your own address in them.')}
            </>
          }
          disabled={busy || same(d.value, github)}
          onClick={() => d.set(github)}
        />
      )}
      {d.dirty && <SaveBar dirty busy={busy} onDrop={d.drop} />}
    </form>
  )
}

/** A name and email as git writes them. */
const by = (a: { name: string; email: string }) => `${a.name} <${a.email}>`.trim()

/** Who commits are by where a connection is chosen ("" for none, or a token
 *  is used instead): as the connection says, else my profile. '' where it
 *  isn't known. */
export function commitsBy(d: MyGitHub, conn: string | undefined, used?: GitHubUse | null): string {
  if (!sandbox.value.available || !d.author) return ''
  // (The server's token is only for want of a connection that works.)
  const c = used && isToken(used) && used.from !== 'server' ? undefined : d.conns?.find((x) => x.id === conn)
  const name = c?.authorName || d.author.name
  const email = c?.authorEmail || d.author.email
  return name && email ? by({ name, email }) : ''
}

/** Says so, in one line. */
export function CommitsBy({ d, conn, used }: { d: MyGitHub; conn: string | undefined; used: GitHubUse | null | undefined }) {
  const who = used === undefined ? '' : commitsBy(d, conn, used)
  return who ? <p class="dim small gh-by">{t('Commits here are by {who}.', { who })}</p> : null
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

/** What the server says of the sign-in that is going on. */
const cliNow = signal<CLISignIn | null>(null)

/** Why connecting an account ended. */
function endedText(why: Ended): string {
  const detail = cliNow.value?.detail || t('unknown error')
  switch (why) {
    case 'cancelled':
      return t('You cancelled on GitHub.')
    case 'expired':
      return t('This sign-in has ended: GitHub’s page and the code work for 15 minutes. Start again.')
    case 'refused':
      return t('GitHub CLI didn’t get a sign-in: the code expired, or it was cancelled on GitHub. Start again.')
    case 'setup':
      return t('Collie couldn’t start GitHub CLI: {detail}', { detail })
  }
  return cliNow.value ? t('The sign-in failed: {detail}', { detail }) : t('The sign-in failed. Start again.')
}

/** One connected or renewed since that began: GitHub sent me back to another page. */
const connectedSince = (v: Connecting, conns: Conn[] | undefined) => conns?.find((x) => !x.broken && x.connectedAt !== v.prev[x.id])

/** For Settings' list: an account of mine is being connected. */
export function waitingForGitHub(): boolean {
  const p = connecting.of(me.value?.id)
  return !!p && !p.ended && Date.now() < p.until && !connectedSince(p.v, myGitHub.value?.conns)
}

/** How long GitHub CLI's sign-in may take: the server starts gh first. */
const CLI_TTL = TTL + 2 * 60_000

/** Looks after an account being connected until it is, whether its row is
 *  open or not; onDone gets what GitHub connected. */
function useConnecting(onDone: (text: string) => void) {
  const p = connecting.of(me.value?.id)
  const v = p && !p.ended ? p.v : null
  useEffect(() => {
    if (!v) return
    let alive = true
    let timer = 0
    const done = (login: string, updated: boolean) => {
      connecting.drop()
      onDone(connectedText(login, updated))
    }
    const found = async () => {
      const c = connectedSince(v, (await askMyGitHub()).conns)
      if (c && alive) done(c.login, c.id in v.prev)
      return !!c
    }
    const look = async () => {
      connecting.tick()
      if (!alive) return
      try {
        if (v.how === 'app') await found()
        else {
          const l = await api<CLISignIn>('GET', `/api/me/github/cli/${v.id}`)
          if (!alive) return
          cliNow.value = l
          if (l.state === 'error') connecting.end(l.reason || 'failed')
          else if (l.state === 'done') {
            announce()
            done(l.login || '', !!l.updated)
          }
        }
      } catch (e) {
        // The server no longer has it: it is done for a while, or Collie
        // restarted. (Without an answer it is asked again.)
        if (alive && v.how === 'cli' && e instanceof ApiError && e.status === 404 && !(await found().catch(() => false))) connecting.end('expired')
      }
      if (alive) timer = window.setTimeout(look, v.how === 'cli' ? 1500 : 3000)
    }
    look()
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [v && (v.how === 'cli' ? v.id : v.state)])
}

/** GitHub CLI's sign-in, going on: GitHub's page for devices, and the one-time code to enter there. */
function CLISteps({ another }: { another: boolean }) {
  const login = cliNow.value
  if (login?.state !== 'code')
    return (
      <p class="dim row gap">
        <Spinner size={14} /> {t('Starting GitHub CLI… The first time can take a minute.')}
      </p>
    )
  return (
    <div class="col gap">
      <p>
        <b>1.</b> {t('Open GitHub’s page for signing in devices.')}
      </p>
      <div class="row gap wrap">
        <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
          {t('Open GitHub')} <IExternal size={12} />
        </a>
        <button type="button" class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
          {t('Copy link')}
        </button>
      </div>
      <p class={another ? 'gh-note small' : 'dim small'}>{t('GitHub connects the account you are signed in to on github.com there. To connect another account, switch to it first (your profile picture → Switch account).')}</p>
      <p>
        <b>2.</b> {t('Enter this one-time code there, and authorize GitHub CLI.')}
      </p>
      <div class="row gap wrap">
        <div class="aws-code mono">{login.userCode}</div>
        <button type="button" class="btn small" onClick={() => copyText(login.userCode).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
          {t('Copy code')}
        </button>
      </div>
      <p class="dim small">{t('The code works for 15 minutes. Enter it only if you started this sign-in yourself.')}</p>
      <p class="dim small row gap">
        <Spinner size={12} /> {t('Waiting for you to finish signing in…')}
      </p>
    </div>
  )
}

/** Makes a pasted token one of my connections: with a name, one of its
 *  own (another token for the same account sits beside it); with
 *  replace, a new token for that connection. What is typed is in this
 *  dialog only: closed, or left with its screen, it is gone. */
export function GitHubTokenModal({ onClose, onDone, label: initial = '', replace, named }: { onClose: () => void; onDone: (text: string, conn: Conn) => void; label?: string; replace?: Conn; named?: boolean }) {
  const [token, setToken] = useState('')
  const [label, setLabel] = useState(initial)
  const [busy, setBusy] = useState(false)
  if (useSomebodyElse(onClose)) return null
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

// ---- Settings → GitHub ----

/** Its rows, once it is known what there is: none comes in between those one
 *  is looking at. Nothing here asks GitHub before a row is opened. */
export function GitHubTopic() {
  const d = myGitHub.value
  const [used, setUsed] = useState<GitHubUsed | null>(null)
  const [failed, setFailed] = useState('')
  const load = () =>
    Promise.all([askMyGitHub(), loadGitHubUsed()])
      .then(([, u]) => {
        setUsed(u)
        setFailed('')
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  useEffect(() => void load(), [])
  useGitHubChanges(load)
  if (d && used) return <GitHubRows d={d} used={used} load={load} />
  if (!failed) return <Spinner />
  return <SettingFailed onRetry={load}>{failed}</SettingFailed>
}

/** A connection's name where there is little room. */
export const shortName = (c: Conn) => (c.label !== c.login ? c.label : '@' + c.login)

/** What is used somewhere, for a row: in a word or two, and where a token is
 *  used instead of a connection, or the one chosen can't be, why. */
export function useText(u: GitHubUse | undefined, conns: Conn[]): { value?: ComponentChildren; why?: string } {
  if (!u) return {}
  const c = conns.find((x) => x.id === u.conn)
  const off = c && (u.off === 'broken' ? t('{name} has to be connected again', { name: shortName(c) }) : u.off === 'fit' ? t('{name} isn’t used here: it reaches other repositories too, or Collie hasn’t checked', { name: shortName(c) }) : '')
  const token = t('A variable’s token')
  switch (u.from) {
    case 'connection':
      return { value: c && shortName(c) }
    case '':
      return off ? { value: <Needs>{t('None')}</Needs>, why: off } : { value: t('None') }
    case 'server':
      return { value: token, why: off || t('The whole server’s variables have one, for want of a connection') }
    case 'mine':
      return { value: token, why: t('Your variables have one, which is used instead of a connection') }
    case 'account':
      return { value: token, why: t('Your Claude account has one, which is used instead of a connection') }
    case 'project':
      return { value: token, why: t('Its secrets have one, which is used instead of a connection') }
    case 'paddock':
      return { value: token, why: t('The paddock’s secrets have one, which is used instead of a connection') }
    case 'my-variables':
      return { value: token, why: t('Your variables for the paddock have one, which is used instead of a connection') }
  }
}

/** What a project's row says of it, as for Claude accounts (claudeText). */
export function gitHubText(p: Project, used: GitHubUse | null | undefined, d: MyGitHub): { value?: ComponentChildren; why?: string } {
  const conns = d.conns || []
  if (used || !p.elsewhere) return useText(used || undefined, conns)
  const c = conns.find((x) => x.id === (d.projects?.[p.id] || d.default))
  const { value, why } = useText({ from: c && !c.broken ? 'connection' : '', conn: c?.id, off: c?.broken ? 'broken' : undefined }, conns)
  return { value, why: why || onlyChosen(p.elsewhere.name) }
}

function GitHubRows({ d, used, load }: { d: MyGitHub; used: GitHubUsed; load: () => void }) {
  // What was connected last: GitHub picks the account signed in there,
  // which may not be the one meant.
  const [result, setResult] = useState('')
  const [round, setRound] = useState(0)
  const connected = (text: string) => {
    setResult(text)
    setRound((n) => n + 1)
    load()
  }
  useConnecting(connected)
  const conns = d.conns || []
  const setDefault = async (id: string) => {
    try {
      await api('PUT', '/api/me/github/default', { id })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
    load()
  }
  const byDefault = useText(used.default, conns)
  const commits = commitsBy(d, d.default, used.default)
  const defaultFor = (
    <>
      {t('For projects without a choice of their own, and Home.')}
      {byDefault.why && (
        <>
          <br />
          {t('Now: {what}', { what: byDefault.why })}
        </>
      )}
      {commits && (
        <>
          <br />
          {t('Commits in containers are by {who}.', { who: commits })}
        </>
      )}
    </>
  )
  const admin = !!me.value?.admin
  const making = creating.of(me.value?.id)
  return (
    <>
      <SettingBlock at="github" title={t('Connected accounts')}>
        {conns.map((c, i) => (
          <ConnRow key={c.id} first={d.default ? c.id === d.default : !i} c={c} isDefault={c.id === d.default} profile={d.author} installUrl={d.app?.installUrl} onChanged={load} onNote={setResult} />
        ))}
        {result && <SettingSaid onClose={() => setResult('')}>{result}</SettingSaid>}
        {/* (Closed again once one is connected.) */}
        <ConnectRow key={round} d={d} onStart={() => setResult('')} onDone={connected} />
      </SettingBlock>

      <SettingBlock
        title={t('Which one is used')}
        lead={rich(t('A project without a choice of its own uses the default one, in a paddock the paddock’s. A {var} or {other} variable may be used instead: the row says so then.'), { var: <code>GH_TOKEN</code>, other: <code>GITHUB_TOKEN</code> })}
      >
        {conns.length > 0 ? (
          <SettingField at="github-default" name={t('By default')} sub={defaultFor}>
            <select class="select" value={d.default || 'none'} onChange={(e) => setDefault((e.target as HTMLSelectElement).value)}>
              {conns.map((c) => (
                <option key={c.id} value={c.id}>
                  {connName(c)}
                </option>
              ))}
              <option value="none">{t('Don’t use GitHub')}</option>
            </select>
          </SettingField>
        ) : (
          <SettingFixed at="github-default" name={t('By default')} sub={defaultFor} value={byDefault.value} />
        )}
        {paddocks.value.map((pd) => {
          const u = useText(used.paddocks[pd.id], conns)
          return <SettingLink key={pd.id} name={pd.name} sub={u.why || t('The paddock’s projects, and your Home there')} value={u.value} href={`#/settings/paddocks/${pd.id}?at=github`} />
        })}
        {(d.app || d.cli || conns.length > 0) && (
          <PlaceRows
            kind="project"
            places={projects.value.filter((p) => !p.home)}
            mine={() => conns.length > 0}
            own={(p) => !!d.projects?.[p.id] || (!!used.projects[p.id] && !same(used.projects[p.id], (p.paddock && used.paddocks[p.paddock]) || used.default))}
            value={(p) => gitHubText(p, used.projects[p.id], d).value}
            why={(p) => gitHubText(p, used.projects[p.id], d).why}
            href={(p) => `#/p/${p.id}/settings?at=github`}
            chip={t('This project only')}
          />
        )}
      </SettingBlock>

      <SettingBlock title={desktop.value ? t('This Collie') : t('The whole server')}>
        {admin ? (
          <SettingRow
            at="github-app"
            name={t('GitHub App')}
            sub={t('With it, everyone connects by signing in, and chooses which repositories agents reach')}
            value={d.app ? t('Available') : making?.ended ? <Needs>{t('Not finished')}</Needs> : making?.v.waiting ? t('Waiting for GitHub…') : t('Not set up')}
            open={!!making && !d.app}
          >
            {() => <GitHubAdmin onChanged={load} />}
          </SettingRow>
        ) : (
          <SettingFixed at="github-app" name={t('GitHub App')} sub={t('With it, you connect by signing in, and choose which repositories agents reach')} value={d.app ? t('Available') : t('Not set up')} />
        )}
      </SettingBlock>
    </>
  )
}

/** Connecting an account: the ways to, or the one going on. */
function ConnectRow({ d, onStart, onDone }: { d: MyGitHub; onStart: () => void; onDone: (text: string) => void }) {
  const [busy, setBusy] = useState('')
  const [pasting, setPasting] = useState(false)
  const p = connecting.of(me.value?.id)
  const v = p && !p.ended ? p.v : null
  const conns = d.conns || []
  const start = async (how: 'app' | 'cli') => {
    setBusy(how)
    onStart()
    const uid = me.value?.id || ''
    const prev = Object.fromEntries(conns.map((c) => [c.id, c.connectedAt]))
    try {
      if (how === 'app') {
        const { url } = await api<{ url: string }>('POST', '/api/me/github/connect')
        connecting.begin(uid, { how, url, state: new URL(url).searchParams.get('state') || '', prev })
      } else {
        const l = await api<CLISignIn>('POST', '/api/me/github/cli')
        cliNow.value = l
        connecting.begin(uid, { how, id: l.id, prev }, CLI_TTL)
      }
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const finish = async (code: string) => {
    if (v?.how !== 'app') return
    const r = await api<{ login: string; updated: boolean }>('POST', '/api/me/github/finish', { code, state: v.state })
    connecting.drop()
    onDone(connectedText(r.login, r.updated))
  }
  const cancel = () => {
    if (v?.how === 'cli') api('DELETE', `/api/me/github/cli/${v.id}`).catch(() => {})
    connecting.drop()
  }
  const ways = [
    d.app && { how: 'app' as const, label: t('Connect on GitHub'), hint: t('You sign in on GitHub, and choose there which repositories agents reach.') },
    d.cli && { how: 'cli' as const, label: t('Sign in with GitHub CLI'), hint: t('As gh auth login does. Agents reach every repository your account can.') },
    { how: 'token' as const, label: t('Paste a token'), hint: t('Agents reach what the token can. When it expires, you paste a new one.') },
  ].filter((x) => !!x)
  return (
    <SettingRow
      name={conns.length ? t('Connect another account') : t('Connect GitHub')}
      value={v ? t('Waiting for GitHub…') : p?.ended && <Needs>{t('Not finished')}</Needs>}
      open={!!p || !conns.length}
    >
      {() =>
        v ? (
          <>
            {v.how === 'cli' ? (
              <>
                <CLISteps another={conns.length > 0} />
                <div>
                  <button type="button" class="btn ghost small" onClick={cancel}>
                    {t('Cancel')}
                  </button>
                </div>
              </>
            ) : (
              <>
                {conns.length > 0 && (
                  <p class="gh-note small">
                    {t('GitHub connects the account you are signed in to on github.com in this browser. To connect another account, switch to it there first (your profile picture → Switch account, or sign out and in again), then continue.')}
                  </p>
                )}
                <div>
                  <a class="btn primary small" href={v.url} target="_blank" rel="noopener">
                    {t('Continue on GitHub')} <IExternal size={12} />
                  </a>
                </div>
                <Waiting onCode={finish} onCancel={cancel} />
              </>
            )}
          </>
        ) : (
          <>
            {p?.ended && (
              <p class="warn small" role="alert">
                <IAlert size={12} /> {endedText(p.ended)}
              </p>
            )}
            {ways.map((w, i) => (
              <SettingWay
                key={w.how}
                label={w.label}
                hint={w.hint}
                primary={!i && !conns.length}
                busy={busy === w.how}
                disabled={!!busy}
                onClick={() => (w.how === 'token' ? (onStart(), setPasting(true)) : start(w.how))}
              />
            ))}
            {!d.app && me.value?.admin && (
              <p class="dim small">{rich(t('To have agents reach only the repositories each person chooses, set up a GitHub App in {where}.'), { where: <a href="#/settings/github?at=github-app">{t('Settings → GitHub → GitHub App')}</a> })}</p>
            )}
            {pasting && (
              <GitHubTokenModal
                onClose={() => setPasting(false)}
                onDone={(text) => {
                  connecting.drop()
                  onDone(text)
                }}
              />
            )}
          </>
        )
      }
    </SettingRow>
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

/** What my agents use on GitHub in a project or a paddock, for its page;
 *  asked for again when set, what is chosen there, changes, or variables
 *  are saved, which may be on the same page. null: none, or it can't be read;
 *  undefined: not known yet. */
export function useGitHubUse(of: 'projects' | 'paddocks', id: string, set: string): GitHubUse | null | undefined {
  const [u, setU] = useState<GitHubUse | null>()
  useEffect(() => {
    let alive = true
    loadGitHubUsed()
      .then((x) => alive && setU(x[of][id] || null))
      .catch(() => alive && setU(null))
    return () => void (alive = false)
  }, [of, id, set, varsSaved.value])
  return u
}

/** Whether that is a token in a variable, whatever connection is chosen. */
export const isToken = (u: GitHubUse | null | undefined) => !!u && u.from !== '' && u.from !== 'connection'

/** Says where that token is. */
export const TokenInstead = ({ u }: { u: GitHubUse | null | undefined }) => (u && isToken(u) ? <p class="gh-note small">{t('Now: {what}', { what: useText(u, []).why || '' })}</p> : null)

/** The choices of a connection that count in a project, for its page: its
 *  own, its paddock's or the default, and which of them is used. */
export function gitHubLevels(d: MyGitHub, p: Project) {
  const pd = p.elsewhere ? '' : p.paddock || ''
  const own = d.projects?.[p.id] || ''
  const name = (id: string | undefined) => {
    const c = d.conns?.find((x) => x.id === id)
    return c && connName(c)
  }
  // (A connection it chose that is gone is none, as there.)
  const mine = own === 'none' ? t('Don’t use GitHub') : own && (name(own) ?? t('Don’t use GitHub'))
  const up = name(defaultConn(d, pd))
  return {
    own: !!own,
    list: [
      { name: t('This project only'), value: mine || undefined, used: !!own },
      { name: pd ? t('For the paddock {name}', { name: paddockById.value.get(pd)?.name || t('the paddock') }) : t('By default'), value: up, used: !own && !!up },
    ],
  }
}

/** On a project's Settings: which of my connections my agents use there. In
 *  a paddock, the default is the paddock's connection, and Collie says
 *  whether the one used reaches beyond the paddock's repositories. used:
 *  what they get. */
export function ProjectGitHub({ p, d, used }: { p: Project; d: MyGitHub; used: GitHubUse | null | undefined }) {
  const paddock = p.elsewhere ? '' : p.paddock || ''
  const [f, setF] = useState<PaddockGitHub | null>(null)
  const [, drawn] = useState(0)
  const chosen = d.projects?.[p.id] || ''
  const effective = chosen === '' ? defaultConn(d, paddock) || 'none' : chosen
  const conns = d.conns || []
  const known = conns.some((c) => c.id === effective)
  useEffect(() => {
    setF(null)
    if (!paddock || !known) return
    let alive = true
    api<PaddockGitHub>('GET', `/api/paddocks/${paddock}/github?conn=${encodeURIComponent(effective)}`)
      .then((x) => alive && setF(x))
      .catch(() => {})
    return () => void (alive = false)
  }, [paddock, effective, known])
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/github/projects/${p.id}`, { id })
      toast(t('Saved — applies to agents and shells started from now on'))
      await askMyGitHub()
    } catch (e) {
      toastError(e)
      drawn((n) => n + 1) // (the field shows what is saved)
    }
  }
  return (
    <>
      <p class="dim small">
        {t('Which of your GitHub connections agents use in this project. Other members of a group project choose their own.')}
        {p.runtime === 'container' && ' ' + t('Your container here has only this connection’s token.')}
        {paddock && ' ' + t('In a paddock, the default is the connection you chose for the paddock. Choosing another one here asks for your passkey.')}
      </p>
      {conns.length === 0 ? (
        <p class="warn small">
          {t('Not connected to GitHub.')} <a href="#/settings/github?at=github">{t('Connect')}</a>
        </p>
      ) : (
        <>
          <ConnSelect d={d} value={chosen} onChange={pick} paddock={paddock} />
          <Levels list={gitHubLevels(d, p).list.map((l) => ({ ...l, used: l.used && !isToken(used) }))} />
          {f && <GitHubFit f={f} />}
          {p.runtime === 'container' && !p.elsewhere && <CommitsBy d={d} conn={effective} used={used} />}
          {paddock && (
            <p class="dim small">
              <a href={`#/settings/paddocks/${paddock}?at=github`}>{t('The paddock’s GitHub connection')}</a>
            </p>
          )}
        </>
      )}
      {used?.from === '' && <p class="dim small">{t('Agents here get no GitHub token from Collie.')}</p>}
      <TokenInstead u={used} />
      <p class="dim small">
        {!paddock
          ? rich(t('A {var} in My environment, your Claude account or this project’s secrets is used instead.'), { var: <code>GH_TOKEN</code> })
          : paddockById.value.get(paddock)?.githubFitOnly
            ? rich(t('A {var} in the paddock’s secrets is used instead. This paddock takes only connections that reach just its repositories, so one in your variables for it, your Claude account or this project’s secrets isn’t used.'), { var: <code>GH_TOKEN</code> })
            : rich(t('A {var} in the paddock’s secrets, your variables for it or this project’s secrets is used instead.'), { var: <code>GH_TOKEN</code> })}
      </p>
    </>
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

// ---- the GitHub App ----

const PERMISSION_LABELS: Record<string, string> = {
  contents: 'Contents',
  pull_requests: 'Pull requests',
  issues: 'Issues',
  checks: 'Checks',
  statuses: 'Commit statuses',
  actions: 'Actions',
  metadata: 'Metadata',
}

function GitHubAdmin({ onChanged }: { onChanged: () => void }) {
  const [d, setD] = useState<AdminGitHub | null>(null)
  const [org, setOrg] = useState('')
  const p = creating.of(me.value?.id)
  const form = p && !p.ended ? p.v : null
  const waiting = !!form?.waiting
  const [busy, setBusy] = useState(false)

  const had = useRef<boolean | undefined>(undefined)
  const load = () =>
    api<AdminGitHub>('GET', '/api/admin/github').then((g) => {
      setD(g)
      if (g.app) creating.drop()
      if (had.current !== undefined && had.current !== !!g.app) onChanged()
      had.current = !!g.app
      return g
    })
  useEffect(() => {
    load().catch(toastError)
  }, [])
  useGitHubChanges(() => load().catch(() => {}))
  useEffect(() => {
    if (!waiting) return
    const id = setInterval(() => {
      creating.tick()
      load().catch(() => {})
    }, 3000)
    return () => clearInterval(id)
  }, [waiting])

  const prepare = async () => {
    setBusy(true)
    try {
      const r = await api<{ action: string; manifest: string }>('POST', '/api/admin/github/manifest', { org })
      creating.begin(me.value?.id || '', { ...r, state: new URL(r.action).searchParams.get('state') || '' })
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

  if (!d) return <Spinner size={14} />
  const perms = Object.entries(d.permissions)
    .filter(([k]) => k !== 'metadata')
    .map(([k, v]) => `${PERMISSION_LABELS[k] || k} (${v === 'write' ? t('read and write') : t('read')})`)
    .join(', ')
  const a = d.app
  return (
    <>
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
          {p?.ended && (
            <p class="warn small" role="alert">
              <IAlert size={12} /> {p.ended === 'expired' ? t('GitHub’s form works for 15 minutes, which are over. Start again.') : t('The app wasn’t created. Start again.')}
            </p>
          )}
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
              <form method="post" action={form.action} target="_blank" rel="noopener" onSubmit={() => creating.change({ ...form, waiting: true })}>
                <input type="hidden" name="manifest" value={form.manifest} />
                <button class="btn primary small" type="submit">
                  {t('Continue on GitHub')} <IExternal size={12} />
                </button>
              </form>
              <p class="dim small">{t('On GitHub, check the name (it must be unique on GitHub) and press Create.')}</p>
              {waiting && (
                <Waiting onCode={finish} onCancel={creating.drop} />
              )}
            </>
          )}
        </>
      )}
    </>
  )
}
