import { Fragment } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { appOnWindows } from '../desktopapp'
import { t } from '../i18n'
import { type AntigravityLogin, type AntigravityStatus, type OpenCodeStatus, antigravityStatusIn, openCodeStatusIn, setSignIn, signInBase, signInsPage, toast, toastError } from '../store'
import { ago, cls, copyText } from '../util'
import { IAlert, ICheck, Spinner } from './icons'
import { Modal, rich } from './ui'

// Antigravity's and OpenCode's sign-ins (Account → Agent accounts), kept
// for all of my projects and Home outside paddocks; with a paddock, mine
// for that paddock (its page): each paddock has its own.

/** A Google sign-in Collie runs (`agy acp --login` in my Home container). */
interface AgySignIn {
  id: string
  state: 'starting' | 'url' | 'checking' | 'done' | 'error'
  /** Google's page to sign in on. */
  url: string
  reason?: 'setup' | 'expired' | 'refused' | 'failed'
  /** What Antigravity or Collie said. */
  detail?: string
  antigravity?: AntigravityStatus
}

/** A sign-in in a few words: "Google account", "Gemini API key". */
export function antigravityLoginLabel(l: AntigravityLogin): string {
  return l.kind === 'apiKey' ? t('Gemini API key') : t('Google account')
}

function agyError(l: AgySignIn): string {
  switch (l.reason) {
    case 'expired':
      return t('The sign-in expired before you finished. Start again.')
    case 'refused':
      return t('Google didn’t take the code. Start again, and paste the whole code Google shows you.')
    case 'setup':
      return t('Collie couldn’t start Antigravity in your Home container: {detail}', { detail: l.detail || '' })
  }
  return t('The sign-in failed: {detail}', { detail: l.detail || t('unknown error') })
}

/** Signs Antigravity in with Google: Google's page, then the code it shows pasted back here. */
export function AntigravitySignInModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [run, setRun] = useState(0)
  return <AntigravitySignIn key={run} paddock={paddock} onClose={onClose} again={() => setRun(run + 1)} />
}

function AntigravitySignIn({ onClose, again, paddock }: { onClose: () => void; again: () => void; paddock?: string }) {
  const base = signInBase(paddock)
  const [login, setLogin] = useState<AgySignIn | null>(null)
  const [err, setErr] = useState('')
  const [code, setCode] = useState('')
  const [sending, setSending] = useState(false)
  const idRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let alive = true
    let timer: number | undefined
    const poll = async () => {
      if (!alive || !idRef.current) return
      try {
        const l = await api<AgySignIn>('GET', `${base}/antigravity/login/${idRef.current}`)
        if (!alive) return
        setLogin(l)
        if (l.state === 'done') {
          doneRef.current = true
          if (l.antigravity) setSignIn(paddock, 'antigravity', l.antigravity)
          return
        }
        if (l.state === 'error') return
      } catch (e) {
        if (alive) setErr(String((e as Error).message || e))
        return
      }
      timer = window.setTimeout(poll, 1500)
    }
    api<AgySignIn>('POST', `${base}/antigravity/login`)
      .then((l) => {
        if (!alive) {
          api('DELETE', `${base}/antigravity/login/${l.id}`).catch(() => {})
          return
        }
        idRef.current = l.id
        setLogin(l)
        timer = window.setTimeout(poll, 1000)
      })
      .catch((e) => alive && setErr(String(e.message || e)))
    return () => {
      alive = false
      clearTimeout(timer)
      if (idRef.current && !doneRef.current) api('DELETE', `${base}/antigravity/login/${idRef.current}`).catch(() => {})
    }
  }, [])

  const send = async () => {
    if (!code.trim() || sending) return
    setSending(true)
    try {
      setLogin(await api<AgySignIn>('POST', `${base}/antigravity/login/${idRef.current}/code`, { code: code.trim() }))
    } catch (e) {
      toastError(e)
    } finally {
      setSending(false)
    }
  }

  const failed = err || (login?.state === 'error' ? agyError(login) : '')
  const done = login?.state === 'done'
  return (
    <Modal title={t('Sign in to Antigravity with Google')} onClose={onClose}>
      {failed && <div class="error-box">{failed}</div>}
      {failed && login?.reason === 'refused' && login.detail && <p class="dim small">{login.detail}</p>}
      {!failed && (!login || login.state === 'starting') && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Starting Antigravity in your Home… The first time can take a minute.')}
        </p>
      )}
      {!failed && login?.state === 'url' && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open Google’s sign-in page and sign in with your Google account.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open sign-in page')}
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">accounts.google.com</b> })}</p>
          <p>
            <b>2.</b> {t('Google then shows a code. Copy it and paste it here. (If the page it leaves you on doesn’t open, paste that page’s whole address instead.)')}
          </p>
          <input
            class="input mono"
            type="text"
            autocomplete="off"
            spellcheck={false}
            value={code}
            aria-label={t('Code from Google')}
            placeholder={t('Code from Google')}
            onInput={(e) => setCode((e.target as HTMLInputElement).value)}
            onKeyDown={(e) => e.key === 'Enter' && send()}
          />
          <p class="dim small">{t('Paste a code only if you started this sign-in yourself. It works for this sign-in only.')}</p>
        </div>
      )}
      {!failed && login?.state === 'checking' && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Signing in…')}
        </p>
      )}
      {!failed && done && (
        <p class="row gap">
          <ICheck size={16} /> {paddock ? t('Signed in. Your Antigravity agents in this paddock use it from their next message.') : t('Signed in. Your Antigravity agents use it from their next message, in all of your projects.')}
        </p>
      )}
      <div class="modal-actions">
        {failed && (
          <button class="btn" onClick={again}>
            {t('Start again')}
          </button>
        )}
        {done ? (
          <button class="btn primary" onClick={onClose}>
            {t('Close')}
          </button>
        ) : (
          <button class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
        )}
        {!failed && login?.state === 'url' && (
          <button class="btn primary" disabled={!code.trim() || sending} onClick={send}>
            {sending && <Spinner size={12} />} {t('Sign in with this code')}
          </button>
        )}
      </div>
    </Modal>
  )
}

/** Asks for an API key: for Antigravity's Gemini, or for one of OpenCode's providers. */
function KeyInput({ value, set, label, placeholder, onEnter }: { value: string; set: (v: string) => void; label: string; placeholder?: string; onEnter: () => void }) {
  return (
    <input
      class="input mono"
      type="password"
      autocomplete="off"
      spellcheck={false}
      value={value}
      aria-label={label}
      placeholder={placeholder}
      onInput={(e) => set((e.target as HTMLInputElement).value)}
      onKeyDown={(e) => e.key === 'Enter' && onEnter()}
    />
  )
}

/** Makes a Gemini API key my Antigravity sign-in. */
export function AntigravityKeyModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const save = async () => {
    if (!key.trim() || busy) return
    setBusy(true)
    try {
      setSignIn(paddock, 'antigravity', await api<AntigravityStatus>('PUT', `${signInBase(paddock)}/antigravity/key`, { key }))
      toast(t('Saved — your Antigravity agents use the key from their next message'))
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Use a Gemini API key for Antigravity')} onClose={onClose}>
      <div class="col gap">
        <p class="dim small">
          {paddock
            ? t('You pay Google for what your agents use, through the key’s project. The key replaces your Antigravity sign-in in this paddock only, and only Antigravity gets it.')
            : t('You pay Google for what your agents use, through the key’s project. The key replaces your Antigravity sign-in in all of your projects, and only Antigravity gets it.')}
        </p>
        <KeyInput value={key} set={setKey} label={t('Gemini API key')} placeholder="AIza…" onEnter={save} />
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={!key.trim() || busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </Modal>
  )
}

/** My Antigravity sign-in (Account → Agent accounts), or mine for a paddock (its page). */
export function AntigravityCard({ paddock }: { paddock?: string }) {
  const st = antigravityStatusIn(paddock)
  const login = st?.login
  const [modal, setModal] = useState<'google' | 'key' | null>(null)
  const [busy, setBusy] = useState(false)
  const signOut = async () => {
    if (!confirm(paddock ? t('Sign Antigravity out of this paddock?') : t('Sign Antigravity out of all of your projects?'))) return
    setBusy(true)
    try {
      await api('DELETE', `${signInBase(paddock)}/antigravity`)
      setSignIn(paddock, 'antigravity', { login: null, elsewise: st?.elsewise })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  if (!st) {
    return (
      <section class="card col gap">
        <h3>Antigravity</h3>
        <p class="dim small">{rich(t('Antigravity runs on this server with the server user’s own sign-in: run {cmd} there.'), { cmd: <code>agy acp --login</code> })}</p>
      </section>
    )
  }
  return (
    <section class="card col gap">
      <h3>
        Antigravity{' '}
        {login ? (
          <span class="chip ok-chip">
            <ICheck size={11} /> {t('signed in')}
          </span>
        ) : (
          <span class="chip">{t('not signed in')}</span>
        )}
      </h3>
      {login && (
        <div class="row gap list-row">
          <span class="grow">
            <b>{antigravityLoginLabel(login)}</b>
            {login.at > 0 && <span class="dim small"> · {t('updated {ago}', { ago: ago(login.at) })}</span>}
          </span>
          <button class="btn small" disabled={busy} onClick={signOut}>
            {t('Sign out')}
          </button>
        </div>
      )}
      {!login && st.elsewise && <p class="dim small">{rich(t('Not signed in, but your environment gives Gemini an API key ({var}): your Antigravity agents use that.'), { var: <code>GEMINI_API_KEY</code> })}</p>}
      <div class="row gap wrap">
        <button class={cls('btn', !login && 'primary')} onClick={() => setModal('google')}>
          {login ? t('Sign in again with Google') : t('Sign in with Google')}
        </button>
        <button class="btn" onClick={() => setModal('key')}>
          {t('Use an API key')}
        </button>
      </div>
      <p class="dim small">
        {paddock ? t('For this paddock’s projects and its Home only: your Google account, or a Gemini API key.') : t('One sign-in for all of your projects and Home: your Google account, or a Gemini API key.')}
      </p>
      <details class="small">
        <summary class="dim">{t('Sign in from a terminal instead')}</summary>
        <p class="dim">
          {paddock
            ? rich(t('Open one of this paddock’s projects → Terminal, run {cmd} and follow the link. While you have no sign-in for this paddock, Collie takes that one for it.'), {
                cmd: <code>agy acp --login</code>,
              })
            : rich(t('Open any of your isolated projects → Terminal, run {cmd} and follow the link. While you have no sign-in here, Collie takes that one for all of your projects.'), {
                cmd: <code>agy acp --login</code>,
              })}
        </p>
      </details>
      {modal === 'google' && <AntigravitySignInModal paddock={paddock} onClose={() => setModal(null)} />}
      {modal === 'key' && <AntigravityKeyModal paddock={paddock} onClose={() => setModal(null)} />}
    </section>
  )
}

/** A button that signs Antigravity in with Google right here. */
export function AntigravitySignInButton({ label, primary, paddock }: { label?: string; primary?: boolean; paddock?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button class={cls('btn small', primary && 'primary')} onClick={() => setOpen(true)}>
        {label || t('Sign in to Antigravity')}
      </button>
      {open && <AntigravitySignInModal paddock={paddock} onClose={() => setOpen(false)} />}
    </>
  )
}

/** In place of sending, where my Antigravity agents would have no sign-in
 *  (see needsAntigravityLogin): the project's paddock's. sendAnyway is for
 *  ways Collie can't see. */
export function AntigravityLoginNeeded({ sendAnyway, paddock }: { sendAnyway?: () => void; paddock?: string }) {
  return (
    <div class="need-account" role="alert">
      <IAlert size={16} />
      <div class="na-main">
        <b>{t('Sign in to Antigravity first')}</b>
        <span>
          {paddock
            ? t('Antigravity runs on your own Google account or Gemini API key, signed in for each paddock. You haven’t signed in for this one yet, so a message would only fail.')
            : t('Antigravity runs on your own Google account or Gemini API key. You haven’t signed in yet, so a message would only fail.')}
        </span>
        <div class="row gap wrap">
          <AntigravitySignInButton primary paddock={paddock} label={t('Sign in with Google')} />
          <a class="btn small" href={signInsPage(paddock)}>
            {t('Other ways')}
          </a>
          {sendAnyway && (
            <button class="link-btn small" onClick={sendAnyway}>
              {t('Set up some other way? Send anyway')}
            </button>
          )}
        </div>
      </div>
    </div>
  )
}

/** OpenCode's best-known providers (models.dev's IDs), for adding a key. */
const PROVIDERS: { id: string; name: string; placeholder?: string }[] = [
  { id: 'anthropic', name: 'Anthropic', placeholder: 'sk-ant-…' },
  { id: 'openai', name: 'OpenAI', placeholder: 'sk-…' },
  { id: 'google', name: 'Google (Gemini)', placeholder: 'AIza…' },
  { id: 'openrouter', name: 'OpenRouter', placeholder: 'sk-or-…' },
  { id: 'opencode', name: 'OpenCode Zen' },
  { id: 'deepseek', name: 'DeepSeek', placeholder: 'sk-…' },
  { id: 'xai', name: 'xAI', placeholder: 'xai-…' },
  { id: 'groq', name: 'Groq', placeholder: 'gsk_…' },
  { id: 'mistral', name: 'Mistral' },
]

const providerName = (id: string) => PROVIDERS.find((p) => p.id === id)?.name || id

function providerHow(type: string): string {
  switch (type) {
    case 'api':
      return t('API key')
    case 'oauth':
      return t('signed in')
    case 'wellknown':
      return t('organization')
  }
  return type
}

/** Gives my OpenCode an API key for a provider. */
function OpenCodeKeyModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [provider, setProvider] = useState(PROVIDERS[0].id)
  const [other, setOther] = useState('')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const id = provider === '' ? other.trim().toLowerCase() : provider
  const save = async () => {
    if (!id || !key.trim() || busy) return
    setBusy(true)
    try {
      setSignIn(paddock, 'opencode', await api<OpenCodeStatus>('PUT', `${signInBase(paddock)}/opencode/key`, { provider: id, key }))
      toast(t('Saved — your OpenCode agents can use {name} from their next message', { name: providerName(id) }))
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Add an API key to OpenCode')} onClose={onClose}>
      <div class="col gap">
        <label class="field">
          <span class="field-l">{t('Provider')}</span>
          <select class="select" value={provider} onChange={(e) => setProvider((e.target as HTMLSelectElement).value)}>
            {PROVIDERS.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
            <option value="">{t('Another provider…')}</option>
          </select>
        </label>
        {provider === '' && (
          <label class="field">
            <span class="field-l">{t('Provider ID')}</span>
            <input class="input mono" value={other} spellcheck={false} autocomplete="off" placeholder="fireworks-ai" onInput={(e) => setOther((e.target as HTMLInputElement).value)} />
            <span class="field-h">{rich(t('As OpenCode names it: one {cmd} offers, say.'), { cmd: <code>opencode auth login</code> })}</span>
          </label>
        )}
        <label class="field">
          <span class="field-l">{t('API key')}</span>
          <KeyInput value={key} set={setKey} label={t('API key')} placeholder={PROVIDERS.find((p) => p.id === provider)?.placeholder} onEnter={save} />
        </label>
        <p class="dim small">
          {paddock
            ? t('You pay the provider for what your agents use. The key is kept for this paddock only, and replaces one OpenCode had for this provider here.')
            : t('You pay the provider for what your agents use. The key is kept for all of your projects, and replaces one OpenCode had for this provider.')}
        </p>
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={!id || !key.trim() || busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </Modal>
  )
}

/** My OpenCode providers (Account → Agent accounts), or mine for a paddock (its page). */
export function OpenCodeCard({ paddock }: { paddock?: string }) {
  const st = openCodeStatusIn(paddock)
  const [adding, setAdding] = useState(false)
  const [busy, setBusy] = useState('')
  useEffect(() => {
    // A sign-in made in a terminal since shows up.
    if (st) api<OpenCodeStatus>('GET', `${signInBase(paddock)}/opencode`).then((v) => setSignIn(paddock, 'opencode', v), () => {})
  }, [])
  const remove = async (id: string) => {
    if (!confirm(paddock ? t('Remove {name} from OpenCode in this paddock?', { name: providerName(id) }) : t('Remove {name} from OpenCode in all of your projects?', { name: providerName(id) }))) return
    setBusy(id)
    try {
      setSignIn(paddock, 'opencode', await api<OpenCodeStatus>('DELETE', `${signInBase(paddock)}/opencode/provider?id=${encodeURIComponent(id)}`))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  if (!st) {
    return (
      <section class="card col gap">
        <h3>OpenCode</h3>
        <p class="dim small">{rich(t('OpenCode runs on this server with the server user’s own providers: run {cmd} there.'), { cmd: <code>opencode auth login</code> })}</p>
      </section>
    )
  }
  const n = st.providers.length
  return (
    <section class="card col gap">
      <h3>
        OpenCode{' '}
        {n > 0 ? (
          <span class="chip ok-chip">
            <ICheck size={11} /> {n === 1 ? t('1 provider') : t('{n} providers', { n })}
          </span>
        ) : (
          <span class="chip">{t('no provider')}</span>
        )}
      </h3>
      {st.providers.map((p) => (
        <div key={p.id} class="row gap list-row">
          <span class="grow">
            <b>{providerName(p.id)}</b>
            <span class="dim small"> · {providerHow(p.type)}</span>
          </span>
          <button class="btn small" disabled={busy === p.id} onClick={() => remove(p.id)}>
            {t('Remove')}
          </button>
        </div>
      ))}
      {st.env.length > 0 && <p class="dim small">{t('Your environment also gives keys for: {list}.', { list: st.env.map(providerName).join(', ') })}</p>}
      <div class="row gap wrap">
        <button class={cls('btn', n === 0 && st.env.length === 0 && 'primary')} onClick={() => setAdding(true)}>
          {t('Add an API key')}
        </button>
      </div>
      <p class="dim small">
        {paddock
          ? t('OpenCode works with many model providers. Keys added here, and providers you sign in to from a terminal in this paddock, are kept for this paddock’s projects and its Home only.')
          : t('OpenCode works with many model providers. Keys added here, and providers you sign in to from a terminal, are kept for all of your projects and Home.')}
      </p>
      <details class="small">
        <summary class="dim">{t('Sign in to a provider from a terminal')}</summary>
        <p class="dim">
          {paddock
            ? rich(t('For providers you sign in to instead of giving a key (GitHub Copilot, a ChatGPT plan…): open one of this paddock’s projects → Terminal and run {cmd}.'), {
                cmd: <code>opencode auth login</code>,
              })
            : rich(t('For providers you sign in to instead of giving a key (GitHub Copilot, a ChatGPT plan…): open any of your isolated projects → Terminal and run {cmd}.'), {
                cmd: <code>opencode auth login</code>,
              })}
        </p>
      </details>
      {adding && <OpenCodeKeyModal paddock={paddock} onClose={() => setAdding(false)} />}
    </section>
  )
}

/** Account → Agent accounts in the desktop app, in the place of the cards
 *  for Claude Code, Codex, Antigravity and OpenCode: there the agents use
 *  their own sign-ins on the computer (on Windows, in the WSL distribution
 *  Collie runs in), as in a terminal, so this says what to run there. */
export function DesktopSignInsCard() {
  const cmds = [
    ['Claude Code', 'claude'],
    ['Codex', 'codex login'],
    ['Antigravity', 'agy acp --login'],
    ['OpenCode', 'opencode auth login'],
  ]
  return (
    <section class="card col gap">
      <h3>{t('Agents’ sign-ins')}</h3>
      <p class="dim small">
        {appOnWindows
          ? rich(t('In the desktop app, agents use their own sign-ins in the WSL distribution Collie runs in, as in a terminal there. To sign one in, open that distribution ({cmd} and its name, in PowerShell or Command Prompt) and run:'), { cmd: <code>wsl -d</code> })
          : t('In the desktop app, agents use their own sign-ins on this Mac, as in a terminal. To sign one in, run in Terminal:')}
      </p>
      <div class="kv">
        {cmds.map(([name, cmd]) => (
          <Fragment key={cmd}>
            <span>{name}</span>
            <code>{cmd}</code>
          </Fragment>
        ))}
      </div>
      <p class="dim small">{t('Claude Code signs in when it starts; then leave it with /exit. If you installed an agent just now, choose Restart Collie in the menu of Collie’s icon, so that Collie finds it.')}</p>
    </section>
  )
}
