import { t } from './i18n'
import { api, ApiError } from './api'
import { applyState, authed, connect, reroute, seedHistory, sessionPrefs, stateLoaded, toast } from './store'
import { loadModules } from './modules'
import { fetchAuthStatus, inviteCode } from './authflow'
import { syncPush } from './notify'
import { browserTZ } from './schedule'
import type { SessionPrefs } from './types'

/** Legacy token sign-in (only before the first passkey exists). */
export async function login(token: string): Promise<boolean> {
  const r = await fetch('/api/login', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  }).catch(() => null)
  if (!r || !r.ok) return false
  await boot()
  return authed.value === true
}

export async function boot() {
  // A sign-in: what was loaded before it (another account's) doesn't count.
  stateLoaded.value = false
  try {
    const st = await fetchAuthStatus()
    if (!st.user) {
      authed.value = false
      return
    }
    // Only a whole state: a reply cut short (a phone put away while it
    // loads) reads as {}, and would leave the page with nothing, usage and
    // sessions gone, until a socket brought the state again.
    const state = await api('GET', '/api/state')
    if (state?.t !== 'state') throw new Error('incomplete state')
    applyState(state)
    seedHistory()
    authed.value = true
    void loadModules().then(reroute)
    connect()
    syncPush()
    syncTimeZone()
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) {
      authed.value = false
      return
    }
    toast(t('Cannot reach the server — retrying…'), 'error')
    setTimeout(boot, 3000)
  }
}

/** Tells the server this browser's time zone, which schedules made without
 * one (by Home, say) are read in. Only when it changed: a phone that
 * travels, or another computer, updates it. */
function syncTimeZone() {
  const tz = browserTZ()
  if (!tz || tz === sessionPrefs.value.timezone) return
  api<SessionPrefs>('PATCH', '/api/me/session-prefs', { timezone: tz })
    .then((p) => (sessionPrefs.value = p))
    .catch(() => {})
}

export async function start() {
  const params = new URLSearchParams(location.search)
  // Opening the URL printed by the server (…/?token=…) signs the owner in
  // during setup (before passkeys exist).
  const token = params.get('token')
  if (token) {
    history.replaceState(null, '', location.pathname + location.hash)
    if (await login(token)) return
  }
  if (inviteCode.value) {
    await fetchAuthStatus().catch(() => {})
    authed.value = false
    return
  }
  await boot()
}
