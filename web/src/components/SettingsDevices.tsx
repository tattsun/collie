// Settings → Devices and sign-in: the passkeys I sign in with, where I am
// signed in, what changed in my account lately, and signing out here. The
// desktop app signs its one person in by itself: there only the changes are.
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { addPasskey, deviceName, lastVerified, signOut } from '../authflow'
import { boot } from '../boot'
import { t, ts } from '../i18n'
import { draftKeys, draftOf, dropDrafts } from '../settingsDrafts'
import { desktop, legacyLogin, passkeyCount, toast, toastError } from '../store'
import type { AuditEntry } from '../types'
import { passkeyError, passkeysSupported } from '../webauthn'
import { Ago } from './Ago'
import { askRecentChanges, RecentChanges } from './Activity'
import { Spinner } from './icons'
import { LinkBox } from './LinkBox'
import { NameForm } from './NameForm'
import { Needs, SettingAct, SettingBlock, SettingFailed, SettingFixed, SettingLink, SettingRow, SettingWay } from './SettingRow'

interface Passkey {
  id: string
  name: string
  createdAt: number
  lastUsed?: number
  /** How it came to be, if I didn't add it myself, and who made and approved that. */
  via?: string
  by?: string
  approved?: string
}
interface SignedIn {
  id: string
  current: boolean
  createdAt: number
  lastSeen: number
  agent: string
  ip?: string
  lastIp?: string
}
interface Mine {
  passkeys: Passkey[]
  sessions: SignedIn[]
}

const NAMES = 'devices/passkey'

export function DevicesTopic() {
  const people = !desktop.value
  const [mine, setMine] = useState<Mine | null>(null)
  const [changes, setChanges] = useState<AuditEntry[] | null>(null)
  const [failed, setFailed] = useState('')
  const load = () =>
    Promise.all([people ? api<Mine>('GET', '/api/me') : null, askRecentChanges()])
      .then(([m, list]) => {
        setMine(m)
        setChanges(list)
        setFailed('')
        if (!m) return
        passkeyCount.value = m.passkeys.length
        // (What was typed for one that is gone is nobody's any more.)
        for (const k of draftKeys(NAMES)) if (!m.passkeys.some((p) => `${NAMES}/${p.id}` === k)) dropDrafts(k)
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  useEffect(() => void load(), [])
  if (!changes && !failed) return <Spinner />
  return (
    <>
      {failed && <SettingFailed onRetry={load}>{failed}</SettingFailed>}
      {mine && <Passkeys list={mine.passkeys} load={load} />}
      {mine && <Devices list={mine.sessions} load={load} />}
      {changes && <RecentChanges list={changes} />}
      {people && (
        <div class="sb-rows">
          <SettingLink at="sign-out" name={t('Sign out')} sub={t('On this device')} danger now onClick={() => void signOut()} />
        </div>
      )}
    </>
  )
}

// ---- passkeys

function Passkeys({ list, load }: { list: Passkey[]; load: () => Promise<void> }) {
  return (
    <SettingBlock at="passkeys" title={t('Passkeys')}>
      {list.map((p) => (
        <PasskeyRow key={p.id} p={p} only={list.length === 1} load={load} />
      ))}
      <AddPasskey key={list.length ? 'more' : 'first'} first={!list.length} load={load} />
    </SettingBlock>
  )
}

/** One somebody else had a hand in: how it came to be. */
function viaText(p: Passkey) {
  if (p.via === 'server') return t('added with a link made on the server')
  return p.approved ? t('added with a recovery link made by {by} and approved by {approved}', { by: p.by, approved: p.approved }) : t('added with a recovery link made by {by}', { by: p.by })
}

function PasskeyRow({ p, only, load }: { p: Passkey; only: boolean; load: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const name = draftOf(`${NAMES}/${p.id}`, p.name)
  const url = `/api/me/passkeys/${encodeURIComponent(p.id)}`
  const remove = async () => {
    if (!confirm(t('Delete passkey “{name}”?', { name: p.name }))) return
    setBusy(true)
    try {
      await api('DELETE', url)
      toast(t('Deleted'))
    } catch (e) {
      toastError(e)
    }
    await load()
    setBusy(false)
  }
  return (
    <SettingRow
      name={p.name}
      sub={
        <>
          <Ago at={p.createdAt} says={(time) => t('added {time} ago', { time })} />
          {!!p.lastUsed && <Ago at={p.lastUsed} says={(time) => ' · ' + t('used {time} ago', { time })} />}
          {p.via && (
            <>
              <br />
              <Needs>{viaText(p)}</Needs>
            </>
          )}
        </>
      }
      unsaved={name.dirty}
    >
      {() => (
        <>
          <NameForm label={t('Name')} draft={name} required save={(v) => api('PATCH', url, { name: v }).then(load)} />
          <div class="sr-way">
            <button type="button" class="btn small danger" disabled={busy || only} onClick={remove}>
              {busy && <Spinner size={12} />} {t('Delete')}
            </button>
            {only && <p class="dim small">{t('Your last passkey can’t be deleted. Add another one first.')}</p>}
          </div>
        </>
      )}
    </SettingRow>
  )
}

function AddPasskey({ first, load }: { first: boolean; load: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const can = passkeysSupported()
  const add = async () => {
    setBusy(true)
    try {
      await addPasskey(deviceName())
      toast(t('Passkey added'))
      // (The first one ends the sign-in with the setup token.)
      if (legacyLogin.peek()) {
        legacyLogin.value = false
        await boot()
      } else await load()
    } catch (e) {
      // Some browsers allow one passkey prompt per tap: right after the
      // re-check, creating the new passkey needs another tap.
      if (e instanceof DOMException && e.name === 'NotAllowedError' && Date.now() - lastVerified < 60_000) toast(t('Confirmed. Tap “Add a passkey on this device” again.'))
      else toastError(passkeyError(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <SettingRow name={first ? t('Add a passkey') : t('Add another passkey')} sub={first && <Needs>{t('No passkey yet — create one to protect your account.')}</Needs>} open={first}>
      {() => (
        <SettingWay
          primary={first}
          busy={busy}
          disabled={busy || !can}
          label={t('Add a passkey on this device')}
          hint={can ? t('Your fingerprint, your face, the device’s PIN or a security key. For a device that isn’t signed in yet, use “Add another device” below.') : t('This browser cannot use passkeys here (HTTPS is required).')}
          onClick={add}
        />
      )}
    </SettingRow>
  )
}

// ---- where I am signed in

function Devices({ list, load }: { list: SignedIn[]; load: () => Promise<void> }) {
  const [busy, setBusy] = useState('')
  // This one first, then the newest sign-in: using one moves nothing.
  const sorted = [...list].sort((a, b) => +b.current - +a.current || b.createdAt - a.createdAt)
  const out = async (key: string, ask: string, fn: () => Promise<unknown>) => {
    if (!confirm(ask)) return
    setBusy(key)
    try {
      await fn()
      toast(t('Signed out there'))
    } catch (e) {
      toastError(e)
    }
    await load()
    setBusy('')
  }
  return (
    <SettingBlock at="devices" title={t('Signed-in devices')} lead={t('Don’t recognize a device or address? Sign it out, then check your passkeys above, the recent changes below and your schedules.')}>
      {sorted.map((s) => {
        const sub = (
          <>
            <Ago at={s.createdAt} says={(time) => t('since {time}', { time })} /> · <Ago at={s.lastSeen} says={(time) => t('active {time}', { time })} />
            {(s.lastIp || s.ip) && <span class="sr-line mono">{s.lastIp || s.ip}</span>}
          </>
        )
        return s.current ? (
          <SettingFixed key={s.id} name={s.agent} sub={sub} value={t('this device')} />
        ) : (
          <SettingAct
            key={s.id}
            name={s.agent}
            sub={sub}
            label={t('Sign out')}
            of={s.agent}
            busy={busy === s.id}
            disabled={!!busy}
            onClick={() => void out(s.id, t('Sign out “{device}”?', { device: s.agent }), () => api('DELETE', `/api/me/sessions/${encodeURIComponent(s.id)}`))}
          />
        )
      })}
      {list.length > 1 && (
        <SettingAct
          name={t('All other devices')}
          label={t('Sign out')}
          of={t('All other devices')}
          busy={busy === 'all'}
          disabled={!!busy}
          onClick={() => void out('all', t('Sign out all other devices?'), () => api('POST', '/api/me/signout-others'))}
        />
      )}
      <AddDevice />
    </SettingBlock>
  )
}

function AddDevice() {
  const [busy, setBusy] = useState(false)
  const [link, setLink] = useState('')
  const make = async () => {
    setBusy(true)
    try {
      setLink((await api<{ url: string }>('POST', '/api/me/link')).url)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <SettingRow at="add-device" name={t('Add another device')} open={!!link}>
      {() =>
        link ? (
          <LinkBox url={link} onClose={() => setLink('')} />
        ) : (
          <SettingWay busy={busy} disabled={busy} label={t('Make a link')} hint={t('Open it on your phone or another computer: it adds a passkey there and signs you in. It works once, for 30 minutes.')} onClick={make} />
        )
      }
    </SettingRow>
  )
}
