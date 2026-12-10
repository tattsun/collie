import { signal } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import type { Session } from '../types'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { authed, go, mine, toast, toastError } from '../store'
import { copyText } from '../util'
import { ICheck, IExternal, IPlug, Spinner } from './icons'

// Signing a session's agent in to an MCP server that asks for it (OAuth):
// Claude Code doesn't, run as Collie runs it, so Collie does it with the
// session's owner. The bar above the composer starts it and opens the
// server's page; the browser then comes back to Collie's page (/mcp/callback),
// or to localhost when the server only takes that, whose address the owner
// pastes into the bar.

/** An MCP server's name as shown: a plugin's server by the plugin's name. */
export function mcpName(name: string): string {
  const m = /^plugin:([^:]+):(.+)$/.exec(name)
  return m ? (m[1] === m[2] ? m[1] : `${m[1]} ${m[2]}`) : name
}

interface Started {
  url: string
  /** the browser comes back to localhost: its address is to be pasted here */
  local: boolean
  /** the sign-in ends on the server's page; nothing comes back */
  noCallback: boolean
}

function McpServer({ s, name }: { s: Session; name: string }) {
  const [busy, setBusy] = useState(false)
  const [started, setStarted] = useState<Started | null>(null)
  const [pasting, setPasting] = useState(false)
  const [addr, setAddr] = useState('')
  const shown = mcpName(name)

  const start = async () => {
    setBusy(true)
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

  return (
    <li class="mcp-auth-server">
      <div class="mcp-auth-row">
        <IPlug size={14} />
        <span class="mcp-auth-text" title={name}>
          {started ? t('Sign in to {name}', { name: shown }) : t('{name} needs you to sign in before the agent can use it', { name: shown })}
        </span>
        {!started && (
          <button class="btn small" onClick={start} disabled={busy}>
            {busy ? <Spinner size={12} /> : t('Connect')}
          </button>
        )}
      </div>
      {started && (
        <div class="mcp-auth-steps">
          <div class="row gap wrap">
            <a class="btn primary small" href={started.url} target="_blank" rel="noopener noreferrer">
              {t('Open the sign-in page')} <IExternal size={12} />
            </a>
            <button class="link-btn" onClick={() => (setStarted(null), setPasting(false), setAddr(''))}>
              {t('Cancel')}
            </button>
          </div>
          <p class="dim small">
            {started.noCallback
              ? t('Finish signing in there.')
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

/** The MCP servers the session's agent waits for its owner to sign in to,
 *  above the composer. */
export function McpSignInBar({ s }: { s: Session }) {
  const names = s.mcpAuth || []
  if (!names.length || !mine(s)) return null
  return (
    <div class="mcp-auth">
      <ul class="mcp-auth-card">
        {names.map((n) => (
          <McpServer key={n} s={s} name={n} />
        ))}
      </ul>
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
