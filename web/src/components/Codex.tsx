import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { type CodexLogin, type CodexStatus, codexStatusIn, setSignIn, signInBase, signInsPage, toast, toastError } from '../store'
import { ago, cls, copyText } from '../util'
import { IAlert, ICheck, Spinner } from './icons'
import { Modal, rich } from './ui'

/** A ChatGPT sign-in Collie runs (`codex app-server` in my Home container). */
interface SignIn {
  id: string
  state: 'starting' | 'code' | 'done' | 'error'
  /** OpenAI's page to enter the code on, and its host. */
  url: string
  host?: string
  userCode: string
  expiresAt?: number
  reason?: 'old' | 'expired' | 'refused' | 'setup' | 'failed'
  /** What Codex or Collie said, for refused, setup and failed. */
  detail?: string
  codex?: CodexStatus
}

const PLANS: Record<string, string> = {
  free: 'Free',
  go: 'Go',
  plus: 'Plus',
  pro: 'Pro',
  prolite: 'Pro Lite',
  promax: 'Pro Max',
  team: 'Team',
  business: 'Business',
  enterprise: 'Enterprise',
  edu: 'Edu',
}

/** A login in a few words: "ChatGPT Plus", "OpenAI API key". */
export function codexLoginLabel(l: CodexLogin): string {
  if (l.kind === 'apiKey') return t('OpenAI API key')
  if (l.kind === 'chatgpt') return l.plan && l.plan !== 'unknown' ? 'ChatGPT ' + (PLANS[l.plan] || l.plan) : 'ChatGPT'
  return t('Signed in')
}

function signInError(l: SignIn): string {
  switch (l.reason) {
    case 'old':
      return t('The Codex in the agent image is too old to sign in from here. Ask an admin to rebuild the image (Settings → Containers and storage → Agent images → Collie standard → Details → Rebuild), or sign in from a terminal.')
    case 'expired':
      return t('The code expired before you finished. Start again.')
    case 'refused':
      return t('The sign-in didn’t go through. Start again, and enter the code shown here.')
    case 'setup':
      return t('Collie couldn’t start Codex in your Home container: {detail}', { detail: l.detail || '' })
  }
  return t('The sign-in failed: {detail}', { detail: l.detail || t('unknown error') })
}

// Each card and modal here is about my Codex login outside paddocks (no
// paddock), or about mine for a paddock: each paddock has its own.

/** Signs Codex in with ChatGPT: OpenAI's page, and the one-time code to enter there. */
export function CodexSignInModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const base = signInBase(paddock)
  const [login, setLogin] = useState<SignIn | null>(null)
  const [err, setErr] = useState('')
  const idRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let alive = true
    let timer: number | undefined
    const poll = async () => {
      if (!alive || !idRef.current) return
      try {
        const l = await api<SignIn>('GET', `${base}/codex/login/${idRef.current}`)
        if (!alive) return
        setLogin(l)
        if (l.state === 'done') {
          doneRef.current = true
          if (l.codex) setSignIn(paddock, 'codex', l.codex)
          return
        }
        if (l.state === 'error') return
      } catch (e) {
        if (alive) setErr(String((e as Error).message || e))
        return
      }
      timer = window.setTimeout(poll, 1500)
    }
    api<SignIn>('POST', `${base}/codex/login`)
      .then((l) => {
        if (!alive) {
          api('DELETE', `${base}/codex/login/${l.id}`).catch(() => {})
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
      if (idRef.current && !doneRef.current) api('DELETE', `${base}/codex/login/${idRef.current}`).catch(() => {})
    }
  }, [])

  const failed = err || (login?.state === 'error' ? signInError(login) : '')
  const done = login?.state === 'done'
  const who = login?.codex?.login
  return (
    <Modal title={t('Sign in to Codex with ChatGPT')} onClose={onClose}>
      {failed && <div class="error-box">{failed}</div>}
      {failed && login?.reason === 'refused' && login.detail && <p class="dim small">{login.detail}</p>}
      {!failed && (!login || login.state === 'starting') && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Starting Codex in your Home… The first time can take a minute.')}
        </p>
      )}
      {!failed && login?.state === 'code' && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open OpenAI’s sign-in page and sign in with your ChatGPT account.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open sign-in page')}
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          {login.host && <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">{login.host}</b> })}</p>}
          <p>
            <b>2.</b> {t('Enter this one-time code there.')}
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
          <ICheck size={16} />{' '}
          {paddock
            ? who?.email
              ? t('Signed in as {email} ({plan}). Your Codex agents in this paddock use it from their next message.', { email: who.email, plan: codexLoginLabel(who) })
              : t('Signed in. Your Codex agents in this paddock use it from their next message.')
            : who?.email
              ? t('Signed in as {email} ({plan}). Your Codex agents use it from their next message, in all of your projects.', { email: who.email, plan: codexLoginLabel(who) })
              : t('Signed in. Your Codex agents use it from their next message, in all of your projects.')}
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

/** Makes an OpenAI API key my Codex login. */
export function CodexKeyModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    try {
      setSignIn(paddock, 'codex', await api<CodexStatus>('PUT', `${signInBase(paddock)}/codex/key`, { key }))
      toast(t('Saved — your Codex agents use the key from their next message'))
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Use an OpenAI API key for Codex')} onClose={onClose}>
      <div class="col gap">
        <p class="dim small">
          {paddock
            ? t('You pay OpenAI for what your agents use, instead of using a ChatGPT plan. The key replaces your Codex sign-in in this paddock only.')
            : t('You pay OpenAI for what your agents use, instead of using a ChatGPT plan. The key replaces your Codex sign-in in all of your projects.')}
        </p>
        <input
          class="input mono"
          type="password"
          autocomplete="off"
          spellcheck={false}
          value={key}
          autofocus
          aria-label={t('OpenAI API key')}
          placeholder="sk-…"
          onInput={(e) => setKey((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => e.key === 'Enter' && key.trim() && !busy && save()}
        />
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

/** My Codex login (Account → Agent accounts), or mine for a paddock (its page). */
export function CodexCard({ paddock }: { paddock?: string }) {
  const st = codexStatusIn(paddock)
  const login = st?.login
  const [modal, setModal] = useState<'chatgpt' | 'key' | null>(null)
  const [busy, setBusy] = useState(false)
  const signOut = async () => {
    if (!confirm(paddock ? t('Sign Codex out of this paddock?') : t('Sign Codex out of all of your projects?'))) return
    setBusy(true)
    try {
      await api('DELETE', `${signInBase(paddock)}/codex`)
      setSignIn(paddock, 'codex', { login: null, elsewise: st?.elsewise })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  if (!st) {
    return (
      <section class="card col gap" data-at="codex">
        <h3>Codex</h3>
        <p class="dim small">{rich(t('Codex runs on this server with the server user’s own login: run {cmd} there.'), { cmd: <code>codex login --device-auth</code> })}</p>
      </section>
    )
  }
  return (
    <section class="card col gap" data-at="codex">
      <h3>
        Codex{' '}
        {login && !login.refused && (
          <span class="chip ok-chip">
            <ICheck size={11} /> {t('signed in')}
          </span>
        )}
        {login?.refused && <span class="chip warn-chip">{t('Sign-in needed')}</span>}
        {!login && <span class="chip">{t('not signed in')}</span>}
      </h3>
      {login && (
        <div class="row gap list-row">
          <span class="grow">
            <b>{codexLoginLabel(login)}</b>
            {login.email && <span class="dim small"> · {login.email}</span>}
            {login.at > 0 && <span class="dim small"> · {t('updated {ago}', { ago: ago(login.at) })}</span>}
          </span>
          <button class="btn small" disabled={busy} onClick={signOut}>
            {t('Sign out')}
          </button>
        </div>
      )}
      {login?.refused && (
        <p class="warn small row gap">
          <IAlert size={14} /> {t('OpenAI refused this sign-in to one of your agents: it may have ended or been signed out, or the key may be wrong. Sign in again.')}
        </p>
      )}
      {!login && st.elsewise && <p class="dim small">{t('Not signed in, but your environment or Codex config may give Codex a key of its own.')}</p>}
      <div class="row gap wrap">
        <button class={cls('btn', (!login || login.refused) && 'primary')} onClick={() => setModal('chatgpt')}>
          {login ? t('Sign in again with ChatGPT') : t('Sign in with ChatGPT')}
        </button>
        <button class="btn" onClick={() => setModal('key')}>
          {t('Use an API key')}
        </button>
      </div>
      <p class="dim small">
        {paddock
          ? t('For this paddock’s projects and its Home only: a ChatGPT plan (Plus, Pro, Business…) or an OpenAI API key.')
          : t('One sign-in for all of your projects and Home: a ChatGPT plan (Plus, Pro, Business…) or an OpenAI API key.')}
      </p>
      <details class="small">
        <summary class="dim">{t('Sign in from a terminal instead')}</summary>
        <p class="dim">
          {paddock
            ? rich(t('Open one of this paddock’s projects → Terminal, run {cmd} and follow the link. The login is kept for this paddock.'), { cmd: <code>codex login --device-auth</code> })
            : rich(t('Open any of your isolated projects → Terminal, run {cmd} and follow the link. The login is kept for all of your projects.'), { cmd: <code>codex login --device-auth</code> })}
        </p>
      </details>
      {modal === 'chatgpt' && <CodexSignInModal paddock={paddock} onClose={() => setModal(null)} />}
      {modal === 'key' && <CodexKeyModal paddock={paddock} onClose={() => setModal(null)} />}
    </section>
  )
}

/** A button that signs Codex in with ChatGPT right here. */
export function CodexSignInButton({ label, primary, paddock }: { label?: string; primary?: boolean; paddock?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button class={cls('btn small', primary && 'primary')} onClick={() => setOpen(true)}>
        {label || t('Sign in to Codex')}
      </button>
      {open && <CodexSignInModal paddock={paddock} onClose={() => setOpen(false)} />}
    </>
  )
}

/** In place of sending, where my Codex agents would have no login (see
 *  needsCodexLogin): the project's paddock's. sendAnyway is for keys
 *  Collie can't see. */
export function CodexLoginNeeded({ sendAnyway, paddock }: { sendAnyway?: () => void; paddock?: string }) {
  const refused = !!codexStatusIn(paddock)?.login?.refused
  return (
    <div class="need-account" role="alert">
      <IAlert size={16} />
      <div class="na-main">
        <b>{refused ? t('Sign in to Codex again') : t('Sign in to Codex first')}</b>
        <span>
          {refused
            ? t('OpenAI refused your Codex sign-in to an agent: it may have ended or been signed out. A message would only fail.')
            : paddock
              ? t('Codex runs on your own ChatGPT plan or OpenAI API key, signed in for each paddock. You haven’t signed in for this one yet, so a message would only fail.')
              : t('Codex runs on your own ChatGPT plan or OpenAI API key. You haven’t signed in yet, so a message would only fail.')}
        </span>
        <div class="row gap wrap">
          <CodexSignInButton primary paddock={paddock} label={t('Sign in with ChatGPT')} />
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
