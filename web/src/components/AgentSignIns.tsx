import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { type AntigravityLogin, type AntigravityStatus, type OpenCodeStatus, antigravityStatusIn, openCodeStatusIn, setSignIn, signInBase, signInsPage, toast, toastError } from '../store'
import { ProviderPicker, providerName, useProviders } from './ProviderPicker'
import { IAlert, Spinner } from './icons'
import { SignInButton } from './SignInSteps'
import { Modal, rich, useSomebodyElse } from './ui'

// Antigravity's and OpenCode's sign-ins: mine for all of my projects and
// Home outside paddocks (Settings → Agent accounts), or with a paddock mine
// for that one (its page): each paddock has its own.

/** A sign-in in a few words: "Google account", "Gemini API key". */
export function antigravityLoginLabel(l: AntigravityLogin): string {
  return l.kind === 'apiKey' ? t('Gemini API key') : t('Google account')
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

/** Makes a Gemini API key my Antigravity sign-in. What is typed is in this
 *  window only: closed, or left with its screen, it is gone. */
export function AntigravityKeyModal({ onClose, paddock }: { onClose: () => void; paddock?: string }) {
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  if (useSomebodyElse(onClose)) return null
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

/** Signs my Antigravity out: of all of my projects, or of a paddock. */
export async function signAntigravityOut(paddock?: string) {
  if (!confirm(paddock ? t('Sign Antigravity out of this paddock?') : t('Sign Antigravity out of all of your projects?'))) return
  try {
    await api('DELETE', `${signInBase(paddock)}/antigravity`)
    setSignIn(paddock, 'antigravity', { login: null, elsewise: antigravityStatusIn(paddock)?.elsewise })
  } catch (e) {
    toastError(e)
  }
}

/** A button that signs Antigravity in with Google right here. */
export const AntigravitySignInButton = ({ label, paddock }: { label?: string; paddock?: string }) => (
  <SignInButton what="antigravity" of={paddock} small primary label={label || t('Sign in to Antigravity')} title={t('Sign in to Antigravity with Google')} />
)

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
          <AntigravitySignInButton paddock={paddock} label={t('Sign in with Google')} />
          <a class="btn small" href={signInsPage('antigravity', paddock)}>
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

/** What keys look like, of the best-known providers. */
const KEY_LOOKS: Record<string, string> = {
  anthropic: 'sk-ant-…',
  openai: 'sk-…',
  google: 'AIza…',
  openrouter: 'sk-or-…',
  deepseek: 'sk-…',
  xai: 'xai-…',
  groq: 'gsk_…',
}

export function providerHow(type: string): string {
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

/** Gives my OpenCode an API key for a provider, with what else the provider
 *  takes. What is typed is in this window only: closed, or left with its
 *  screen, it is gone. */
export function OpenCodeKeyModal({ onClose, paddock, has, first }: { onClose: () => void; paddock?: string; has: string[]; first?: string }) {
  const providers = useProviders(true)
  const [id, setId] = useState(first || 'anthropic')
  const [key, setKey] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const gone = useSomebodyElse(onClose)
  const p = providers.find((x) => x.id === id)
  const name = providerName(id, providers)
  const signIn = !!p && !p.key
  const takes = p?.fields || []
  const ready = !!id && !signIn && !!key.trim() && takes.every((f) => !f.required || !!fields[f.key]?.trim())
  const save = async () => {
    if (!ready || busy) return
    setBusy(true)
    try {
      const given = Object.fromEntries(takes.map((f) => [f.key, (fields[f.key] || '').trim()]).filter(([, v]) => v))
      setSignIn(paddock, 'opencode', await api<OpenCodeStatus>('PUT', `${signInBase(paddock)}/opencode/key`, { provider: id, key, fields: given }))
      toast(t('Saved — your OpenCode agents can use {name} from their next message', { name }))
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  if (gone) return null
  return (
    <Modal title={t('Add an API key to OpenCode')} onClose={onClose}>
      <div class="col gap">
        <div class="field">
          <span class="field-l">{t('Provider')}</span>
          <ProviderPicker
            value={id}
            providers={providers}
            has={has}
            onChange={(v) => {
              setId(v)
              setFields({})
            }}
          />
        </div>
        {signIn ? (
          <p class="small">{rich(t('You sign in to {name} instead of giving a key: open one of your isolated projects here → Terminal and run {cmd}.'), { name, cmd: <code>opencode auth login</code> })}</p>
        ) : (
          <label class="field">
            <span class="field-l">{t('API key')}</span>
            <KeyInput value={key} set={setKey} label={t('API key')} placeholder={KEY_LOOKS[id]} onEnter={save} />
          </label>
        )}
        {!signIn &&
          takes.map((f) => (
            <label key={f.key} class="field">
              <span class="field-l">
                {t(f.title)} {!f.required && <span class="dim">{t('(optional)')}</span>}
              </span>
              <input
                class="input"
                value={fields[f.key] || ''}
                required={f.required}
                spellcheck={false}
                autocomplete="off"
                autocapitalize="off"
                placeholder={f.placeholder}
                onInput={(e) => setFields({ ...fields, [f.key]: (e.target as HTMLInputElement).value })}
              />
              {f.hint && <span class="field-h">{t(f.hint)}</span>}
            </label>
          ))}
        {!signIn && !!p?.vars?.length && (
          <p class="small">
            {paddock
              ? t('{name} also needs these as environment variables of this paddock: {list}.', { name, list: p.vars.join(', ') })
              : t('{name} also needs these under My environment: {list}.', { name, list: p.vars.join(', ') })}
          </p>
        )}
        {!signIn && (
          <p class="dim small">
            {paddock
              ? t('You pay the provider for what your agents use. The key is kept for this paddock only, and replaces one OpenCode had for this provider here.')
              : t('You pay the provider for what your agents use. The key is kept for all of your projects, and replaces one OpenCode had for this provider.')}
          </p>
        )}
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        <button class="btn primary" disabled={!ready || busy} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </Modal>
  )
}

/** What a provider I gave a key still lacks: without it, its models are listed but don't run. */
export function ProviderNeeds({ needs, onGive, paddock }: { needs?: string[]; onGive?: () => void; paddock?: string }) {
  if (!needs?.length) return null
  const list = needs.map((n) => t(n)).join(', ')
  return (
    <span class="need-more small">
      <IAlert size={12} />{' '}
      {onGive
        ? t('Doesn’t work yet: it also needs {list}.', { list })
        : paddock
          ? t('Doesn’t work yet: it also needs {list} as an environment variable of this paddock.', { list })
          : t('Doesn’t work yet: it also needs {list} under My environment.', { list })}{' '}
      {onGive && (
        <button class="link-btn" onClick={onGive}>
          {t('Add it with the key')}
        </button>
      )}
    </span>
  )
}

/** Asks how my OpenCode stands, once: a sign-in made in a terminal since shows up. */
export function useOpenCodeNow(paddock?: string) {
  useEffect(() => {
    if (openCodeStatusIn(paddock)) api<OpenCodeStatus>('GET', `${signInBase(paddock)}/opencode`).then((v) => setSignIn(paddock, 'opencode', v), () => {})
  }, [])
}

/** Takes a provider's key, or sign-in, from my OpenCode: in all of my projects, or in a paddock. */
export async function removeProvider(id: string, name: string, paddock?: string) {
  if (!confirm(paddock ? t('Remove {name} from OpenCode in this paddock?', { name }) : t('Remove {name} from OpenCode in all of your projects?', { name }))) return
  try {
    setSignIn(paddock, 'opencode', await api<OpenCodeStatus>('DELETE', `${signInBase(paddock)}/opencode/provider?id=${encodeURIComponent(id)}`))
  } catch (e) {
    toastError(e)
  }
}
