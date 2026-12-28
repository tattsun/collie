import { t } from './i18n'
import { signal } from '@preact/signals'
import { createPasskey, getPasskey } from './webauthn'
import { serverName } from './appname'
import { cliRunning, dropPending } from './githubPending'
import { dropDrafts, hasDraft } from './settingsDrafts'
import { dropSignIns, endOnServer } from './signInsBegun'

export interface AuthStatus {
  passkeys: boolean
  noAuth?: boolean
  rpId?: string
  rpError?: string
  user?: { id: string; name: string; displayName: string; admin?: boolean }
  legacy?: boolean
  /** what the server is called ('' for Collie) */
  name?: string
}

export const authStatus = signal<AuthStatus | null>(null)
export const inviteCode = signal<string | null>(new URLSearchParams(location.search).get('invite'))

async function post(path: string, body?: unknown, raw = false, retried = false): Promise<any> {
  const r = await fetch(path, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : raw ? (body as string) : JSON.stringify(body),
  })
  const data = await r.json().catch(() => ({}))
  if (r.status === 403 && data.reauth && !retried) {
    await confirmIdentity()
    return post(path, body, raw, true)
  }
  if (!r.ok) throw new Error(data.error || r.statusText)
  return data
}

/** A pending “confirm it's you” request, shown by VerifyDialog. */
export const reauthRequest = signal<{ id: number; resolve: () => void; reject: (e: Error) => void } | null>(null)
let pendingReauth: Promise<void> | null = null
let reauthSeq = 0
/** When the last passkey re-check succeeded (ms). */
export let lastVerified = 0

/** The server wants a recent passkey check before a sensitive change: ask
 * for it (once, however many requests are waiting) and resolve when done.
 * Rejects if the user cancels. */
export function confirmIdentity(): Promise<void> {
  pendingReauth ??= new Promise<void>((resolve, reject) => {
    reauthRequest.value = { id: ++reauthSeq, resolve, reject }
  }).finally(() => {
    pendingReauth = null
    reauthRequest.value = null
  })
  return pendingReauth
}

/** Re-checks the signed-in user's passkey. */
export async function verifyWithPasskey() {
  const { id, options } = await post('/api/auth/verify/begin')
  const cred = await getPasskey(options)
  await post(`/api/auth/verify/finish?c=${encodeURIComponent(id)}`, JSON.stringify(cred), true)
  lastVerified = Date.now()
}

export async function fetchAuthStatus(): Promise<AuthStatus> {
  const r = await fetch('/api/auth/status', { credentials: 'same-origin' })
  const st = (await r.json()) as AuthStatus
  authStatus.value = st
  serverName.value = st.name || ''
  return st
}

export async function signInWithPasskey() {
  const { id, options } = await post('/api/auth/login/begin')
  const cred = await getPasskey(options)
  await post(`/api/auth/login/finish?c=${encodeURIComponent(id)}`, JSON.stringify(cred), true)
}

/** Adds a passkey to the signed-in user (first one: leaves token sign-in). */
export async function addPasskey(name: string) {
  const { id, options } = await post('/api/me/passkeys/begin', { name })
  const cred = await createPasskey(options)
  await post(`/api/me/passkeys/finish?c=${encodeURIComponent(id)}`, JSON.stringify(cred), true)
}

export async function acceptInvite(code: string, name: string, displayName: string, passkey: string) {
  const { id, options } = await post('/api/auth/invite/begin', { code, name, displayName, passkey })
  const cred = await createPasskey(options)
  await post(`/api/auth/invite/finish?c=${encodeURIComponent(id)}`, JSON.stringify(cred), true)
}

export async function signOut() {
  if (hasDraft() && !confirm(t('Something you typed in Settings isn’t saved. Sign out without it?'))) return
  dropDrafts()
  // What was begun on GitHub or for an agent ends with the sign-in it was begun in.
  const cli = cliRunning()
  dropPending()
  await endOnServer(dropSignIns())
  if (cli) await fetch(`/api/me/github/cli/${cli}`, { method: 'DELETE', credentials: 'same-origin' }).catch(() => {})
  await post('/api/auth/logout').catch(() => {})
  location.href = '/'
}

export function deviceName(): string {
  const ua = navigator.userAgent
  if (/iPhone/.test(ua)) return 'iPhone'
  if (/iPad/.test(ua)) return 'iPad'
  if (/Android/.test(ua)) return 'Android'
  if (/Macintosh/.test(ua)) return 'Mac'
  if (/Windows/.test(ua)) return t('Windows PC')
  return t('This device')
}
