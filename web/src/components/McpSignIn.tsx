import { signal } from '@preact/signals'
import { useEffect, useId, useRef, useState } from 'preact/hooks'
import type { Session } from '../types'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { connectorName, mcpName, plugCount, plugOpens, waitingServers, type Opened, type Waiting } from '../mcpWaiting'
import { authed, go, me, mine, projectById, toast, toastError } from '../store'
import { cls, copyText } from '../util'
import { ICheck, IChevron, IExternal, IPlug, Spinner } from './icons'

// Signing a session's agent in to an MCP server that asks for it (OAuth):
// Claude Code doesn't, run as Collie runs it, so Collie does it with the
// session's owner. The bar above the composer starts it and opens the
// server's page; the browser then comes back to Collie's page (/mcp/callback),
// or to localhost when the server only takes that, whose address the owner
// pastes into the bar. A connector of the owner's claude.ai account is
// signed in to on claude.ai, which sends nothing back: the owner says when
// it is done.
//
// The card can be put aside (Later): it folds into a plug by the composer,
// which opens it again. A user's agents in a project load the same servers,
// so what was put aside is kept by user, project and server, and the
// project's next sessions start folded; a server not put aside yet opens
// the card. Connectors never do (mcpWaiting.ts). A plugin's server can also
// be kept out of the project (the project's plugin level, see
// session/mcpoff.go), by whoever manages it.

// ---- putting the card aside ----

const laterKey = (pid: string) => `collie.mcpLater.${me.value?.id || ''}.${pid}`
/** bumped when what was put aside changes */
const laterRev = signal(0)

/** The servers put aside in a project (read in a render, it re-renders on changes). */
function putAside(pid: string): Set<string> {
  void laterRev.value
  try {
    const v = JSON.parse(localStorage.getItem(laterKey(pid)) || '[]')
    return new Set(Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [])
  } catch {
    return new Set()
  }
}

function changeAside(pid: string, f: (set: Set<string>) => void) {
  const set = putAside(pid)
  f(set)
  if (set.size) localStorage.setItem(laterKey(pid), JSON.stringify([...set]))
  else localStorage.removeItem(laterKey(pid))
  laterRev.value++
}

/** What was opened from the plug, by session, until put aside again. */
const opened = signal<Record<string, Opened>>({})
const setOpened = (sid: string, o: Opened) => (opened.value = { ...opened.value, [sid]: o })

/** Set when the card opens from the plug or folds into it: the focus goes
 *  with it, as what was tapped is gone. */
let moveFocus = false
const takeFocus = (el: HTMLElement | null) => {
  if (moveFocus) el?.focus({ preventScroll: true })
  moveFocus = false
}

/** The servers the session's agent waits for its owner to sign in to. */
const waiting = (s: Session): Waiting => waitingServers(mine(s) ? s : {}, putAside(s.projectId), opened.value[s.id])

interface Started {
  url: string
  /** the browser comes back to localhost: its address is to be pasted here */
  local: boolean
  /** the sign-in ends on the server's page; nothing comes back */
  noCallback: boolean
}

function McpServer({ s, name, shown, canTurnOff }: { s: Session; name: string; shown: string; canTurnOff?: boolean }) {
  const [busy, setBusy] = useState(false)
  const [started, setStarted] = useState<Started | null>(null)
  const [pasting, setPasting] = useState(false)
  const [addr, setAddr] = useState('')
  const row = useRef<HTMLLIElement>(null)
  const page = useRef<HTMLAnchorElement>(null)

  // The steps take the place of Connect: all of them come into the list's
  // view, and the focus goes on to the first.
  useEffect(() => {
    if (!started) return
    row.current?.scrollIntoView({ block: 'nearest' })
    page.current?.focus({ preventScroll: true })
  }, [started])

  const start = async () => {
    setBusy(true)
    // Wanted after all: the next sessions show it again until signed in.
    changeAside(s.projectId, (set) => set.delete(name))
    try {
      const r = await api<Started>('POST', `/api/sessions/${s.id}/mcp/signin`, { server: name })
      if (r.url) {
        setStarted(r)
        setPasting(r.local)
      }
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const finish = async (e: Event) => {
    e.preventDefault()
    if (!addr.trim()) return
    setBusy(true)
    try {
      await api('POST', `/api/sessions/${s.id}/mcp/paste`, { server: name, url: addr.trim() })
      setAddr('')
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const reconnect = async () => {
    setBusy(true)
    try {
      await api('POST', `/api/sessions/${s.id}/mcp/reconnect`, { server: name })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const turnOff = async () => {
    // A group project's plugins are every member's.
    if (projectById.value.get(s.projectId)?.ownerGroup && !confirm(t('Turn {name} off in this project? It applies to every member’s agents here.', { name: shown }))) return
    setBusy(true)
    try {
      await api('POST', `/api/sessions/${s.id}/mcp/off`, { server: name })
      // The project's other sessions whose agents still have it: folded.
      changeAside(s.projectId, (set) => set.add(name))
      toast(t('{name} won’t be used in this project from the next session on.', { name: shown }), 'info', {
        detail: t('To undo it, go to the project’s Settings → Plugins.'),
        action: { label: t('Settings'), run: () => go(`#/p/${s.projectId}/settings`) },
        ms: 8000,
      })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <li class="mcp-auth-server" ref={row}>
      <div class="mcp-auth-row">
        <div class="mcp-auth-text">
          <span title={name}>{started ? t('Sign in to {name}', { name: shown }) : shown}</span>
          {!started && canTurnOff && (
            <button class="link-btn mcp-auth-off" onClick={turnOff} disabled={busy}>
              {t('Don’t use in this project')}
            </button>
          )}
        </div>
        {!started && (
          <button class="btn small" onClick={start} disabled={busy} aria-label={t('Connect {name}', { name: shown })}>
            {busy ? <Spinner size={12} /> : t('Connect')}
          </button>
        )}
      </div>
      {started && (
        <div class="mcp-auth-steps">
          <div class="row gap wrap">
            <a class="btn primary small" href={started.url} target="_blank" rel="noopener noreferrer" ref={page}>
              {t('Open the sign-in page')} <IExternal size={12} />
            </a>
            {started.noCallback && (
              <button class="btn small" onClick={reconnect} disabled={busy}>
                {busy ? <Spinner size={12} /> : t('I’ve connected it')}
              </button>
            )}
            <button class="link-btn" onClick={() => (setStarted(null), setPasting(false), setAddr(''))}>
              {t('Cancel')}
            </button>
          </div>
          <p class="dim small">
            {started.noCallback
              ? t('Connect it there with the Claude account this agent uses. Then come back here and tap “I’ve connected it”.')
              : started.local
                ? t('After you allow it there, your browser goes to a page that doesn’t load (its address starts with http://localhost). That’s expected: copy the whole address from the address bar, and paste it here.')
                : t('After you allow it there, your browser comes back to Collie, and the agent can use the server.')}
          </p>
          {!started.noCallback &&
            (pasting ? (
              <form class="mcp-auth-paste" onSubmit={finish}>
                <input class="input" type="url" inputMode="url" autoComplete="off" spellcheck={false} placeholder="http://localhost:…/callback?code=…" value={addr} onInput={(e) => setAddr((e.target as HTMLInputElement).value)} aria-label={t('Address the browser came back to')} />
                <button class="btn small" type="submit" disabled={busy || !addr.trim()}>
                  {busy ? <Spinner size={12} /> : t('Finish')}
                </button>
              </form>
            ) : (
              <button class="link-btn small" onClick={() => setPasting(true)}>
                {t('Paste the address instead')}
              </button>
            ))}
        </div>
      )}
    </li>
  )
}

const connectorsLabel = (w: Waiting) => t('Unconnected claude.ai connectors ({n})', { n: w.connectors.length })

/** The card folded: a plug by the composer, which opens it. It stands out,
 *  with their number, when servers wait; for connectors alone it is as quiet
 *  as the buttons next to it. */
export function McpSignInButton({ s }: { s: Session }) {
  const w = waiting(s)
  const n = plugCount(w)
  const folded = !w.open && n + w.connectors.length > 0
  const btn = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (folded) takeFocus(btn.current)
  }, [folded])
  if (!folded) return null
  const label = !n ? connectorsLabel(w) : n === 1 ? t('{name} waits for you to sign in', { name: mcpName(w.servers[0]) }) : t('{n} MCP servers wait for you to sign in', { n })
  const open = () => {
    moveFocus = true
    setOpened(s.id, plugOpens(w))
  }
  return (
    <button class={cls('icon-btn mcp-auth-btn', n > 0 && 'waits')} onClick={open} aria-label={label} title={label} ref={btn}>
      <IPlug size={17} />
      {n > 0 && <span class="mcp-auth-n">{n}</span>}
    </button>
  )
}

/** The MCP servers the session's agent waits for its owner to sign in to,
 *  above the composer. Folded, the composer shows a plug instead
 *  (McpSignInButton); with no composer there (comments), it is shown here. */
export function McpSignInBar({ s, plugHere }: { s: Session; plugHere?: boolean }) {
  const w = waiting(s)
  const none = !w.servers.length && !w.connectors.length
  const title = useId()
  const card = useRef<HTMLElement>(null)
  // Whose plugins may be turned off for the project from here.
  const [offable, setOffable] = useState<string[]>([])
  const key = w.open ? w.servers.join('\n') : ''
  useEffect(() => {
    if (!key) return
    let alive = true
    api<{ servers: string[] }>('GET', `/api/sessions/${s.id}/mcp/off`)
      .then((r) => alive && setOffable(r.servers || []))
      .catch(() => alive && setOffable([]))
    return () => {
      alive = false
    }
  }, [s.id, key])
  useEffect(() => {
    if (w.open) takeFocus(card.current)
  }, [w.open])
  // Nothing waits anymore, or the agent has ended: what waits next opens
  // the card on its own account, not because the last ones were looked at.
  useEffect(() => {
    if (none && opened.value[s.id]) setOpened(s.id, {})
  }, [s.id, none])
  if (none) return null
  if (!w.open)
    return plugHere ? (
      <div class="mcp-auth folded">
        <McpSignInButton s={s} />
      </div>
    ) : null
  const later = () => {
    moveFocus = true
    changeAside(s.projectId, (set) => w.servers.forEach((n) => set.add(n)))
    setOpened(s.id, {})
  }
  const connectors = w.listed && w.connectors.map((n) => <McpServer key={n} s={s} name={n} shown={connectorName(n)} />)
  return (
    <div class="mcp-auth">
      <section class={cls('mcp-auth-card', w.servers.length > 0 && 'waits')} aria-labelledby={title} tabIndex={-1} ref={card}>
        <div class="mcp-auth-head">
          <IPlug size={14} />
          <span class="mcp-auth-title" id={title}>
            {w.servers.length ? t('MCP servers that need you to sign in') : connectorsLabel(w)}
          </span>
          <button class="link-btn mcp-auth-later" onClick={later}>
            {t('Later')}
          </button>
        </div>
        {/* (role: Safari drops a list's without bullets) */}
        <ul class="mcp-auth-list" role="list">
          {w.servers.map((n) => (
            <McpServer key={n} s={s} name={n} shown={mcpName(n)} canTurnOff={offable.includes(n)} />
          ))}
          {w.servers.length > 0 && w.connectors.length > 0 ? (
            <li class="mcp-auth-server">
              <button class="mcp-auth-fold" aria-expanded={w.listed} onClick={() => setOpened(s.id, { servers: true, connectors: !w.listed })}>
                <IChevron size={12} class="chev" />
                {connectorsLabel(w)}
              </button>
              {connectors && (
                <ul class="mcp-auth-connectors" role="list">
                  {connectors}
                </ul>
              )}
            </li>
          ) : (
            connectors
          )}
        </ul>
      </section>
    </div>
  )
}

// ---- the page the browser comes back to ----

interface Return {
  /** the query string the sign-in sent back */
  query: string
  /** the address as the browser came back to it, to paste elsewhere */
  addr: string
  error: string
}

function parseReturn(): Return | null {
  if (location.pathname !== '/mcp/callback') return null
  const q = new URLSearchParams(location.search)
  const r = { query: location.search.replace(/^\?/, ''), addr: location.href.split('#')[0], error: q.get('error_description') || q.get('error') || '' }
  // Keep the code out of the history.
  history.replaceState(null, '', '/')
  return r
}

/** Set when this page is where an MCP server's sign-in sent the browser back. */
export const mcpReturn = signal<Return | null>(parseReturn())

export function McpReturnPage() {
  const r = mcpReturn.value!
  const [phase, setPhase] = useState<'working' | 'done' | 'paste' | 'error'>('working')
  const [msg, setMsg] = useState('')
  const [sid, setSid] = useState('')

  const leave = () => {
    mcpReturn.value = null
    go(sid ? `#/s/${sid}` : '#/', { replace: true })
  }

  useEffect(() => {
    if (authed.value === null) return
    if (!authed.value) {
      // Another browser than the one signed in to Collie (an iPhone's
      // Safari next to its Home Screen app): finished there, by pasting.
      setPhase('paste')
      return
    }
    api<{ sid: string; server: string; error?: string }>('POST', '/api/mcp/return', { query: r.query })
      .then((x) => {
        setSid(x.sid)
        if (x.error) {
          setMsg(r.error === 'access_denied' ? t('You didn’t allow it on the sign-in page.') : ts(x.error))
          setPhase('error')
          return
        }
        setMsg(t('Signed in to {name}. The agent can use it now.', { name: mcpName(x.server) }))
        setPhase('done')
        // A window the page was opened in closes; otherwise on to the session.
        setTimeout(() => window.close(), 600)
        setTimeout(() => {
          mcpReturn.value = null
          go(`#/s/${x.sid}`, { replace: true })
        }, 1800)
      })
      .catch((e) => {
        if (e instanceof ApiError && e.status === 401) {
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
        <h1>{t('MCP sign-in')}</h1>
        {phase === 'working' && <Spinner size={22} />}
        {phase === 'done' && (
          <p>
            <ICheck size={14} /> {msg}
          </p>
        )}
        {phase === 'error' && <div class="err small">{msg}</div>}
        {phase === 'paste' && (
          <>
            <p class="small">{t('Go back to the session in Collie where you started signing in, and paste this address there:')}</p>
            <code class="gh-code mcp-auth-addr">{r.addr}</code>
            <button class="btn" onClick={() => copyText(r.addr).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy')}
            </button>
            <p class="dim small">{t('It works only there, for the next few minutes.')}</p>
          </>
        )}
        {phase !== 'working' && (
          <button class={phase === 'paste' ? 'btn ghost' : 'btn'} onClick={leave}>
            {sid ? t('Back to the session') : t('Back to Collie')}
          </button>
        )}
      </div>
    </div>
  )
}
