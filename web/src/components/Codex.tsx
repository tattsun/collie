import { useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { type CodexStatus, codexStatusIn, setSignIn, signInBase, signInsPage, toast, toastError } from '../store'
import { IAlert, Spinner } from './icons'
import { SignInButton } from './SignInSteps'
import { Modal, useSomebodyElse } from './ui'

// Each window here is about my Codex login outside paddocks (no
// paddock), or about mine for a paddock: each paddock has its own.

/** Makes an OpenAI API key my Codex login. What is typed is in this window
 *  only: closed, or left with its screen, it is gone. */
export function CodexKeyModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  if (useSomebodyElse(onClose)) return null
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

/** Signs my Codex out: of all of my projects, or of a paddock. */
export async function signCodexOut(paddock?: string) {
  if (!confirm(paddock ? t('Sign Codex out of this paddock?') : t('Sign Codex out of all of your projects?'))) return
  try {
    await api('DELETE', `${signInBase(paddock)}/codex`)
    setSignIn(paddock, 'codex', { login: null, elsewise: codexStatusIn(paddock)?.elsewise })
  } catch (e) {
    toastError(e)
  }
}

/** A button that signs Codex in with ChatGPT right here. */
export const CodexSignInButton = ({ label, paddock }: { label?: string; paddock?: string }) => (
  <SignInButton what="codex" of={paddock} small primary label={label || t('Sign in to Codex')} title={t('Sign in to Codex with ChatGPT')} />
)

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
          <CodexSignInButton paddock={paddock} label={t('Sign in with ChatGPT')} />
          <a class="btn small" href={signInsPage('codex', paddock)}>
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
