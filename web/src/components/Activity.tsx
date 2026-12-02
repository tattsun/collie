import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { me, toastError } from '../store'
import { ago } from '../util'
import type { AuditEntry } from '../types'
import { Spinner } from './icons'

// The audit log as people read it (internal/audit/actions.go lists the
// actions; keep the two in step).

const list = (v: unknown) => (Array.isArray(v) ? v.join(', ') : '')

/** How a passkey came to be, for an entry about adding one. */
function viaText(e: AuditEntry) {
  const d = e.detail || {}
  switch (d.via) {
    case 'recovery':
      return d.approvedBy
        ? t('with a recovery link made by {by} and approved by {approved}', { by: d.by, approved: d.approvedBy })
        : t('with a recovery link made by {by}', { by: d.by })
    case 'server':
      return t('with a link made on the server')
    case 'device':
      return t('with a link to add a device')
    case 'invite':
      return t('with an invitation')
  }
  return ''
}

/** One sentence saying what happened. */
export function describe(e: AuditEntry): string {
  const mine = e.actor && e.actor === me.value?.id
  const who = mine ? t('You') : e.actorName || (e.via === 'cli' ? t('Someone on the server') : t('Someone'))
  const user = e.user && e.user === me.value?.id ? t('you') : e.userName || t('a deleted user')
  const d = e.detail || {}
  switch (e.action) {
    case 'passkey.add': {
      const via = viaText(e)
      return via ? t('{who} added the passkey “{name}” {via}', { who, name: d.name, via }) : t('{who} added the passkey “{name}”', { who, name: d.name })
    }
    case 'passkey.remove':
      return t('{who} removed the passkey “{name}”', { who, name: d.name })
    case 'link.device':
      return t('{who} made a link to add a device', { who })
    case 'recovery.request':
      return t('{who} asked for a passkey recovery link for {user}', { who, user })
    case 'recovery.approve':
      return t('{who} approved a passkey recovery link for {user}', { who, user })
    case 'recovery.decline':
      return t('{who} declined or withdrew a passkey recovery link for {user}', { who, user })
    case 'recovery.link':
      return e.via === 'cli' ? t('A passkey recovery link for {user} was made on the server', { user }) : t('{who} made a passkey recovery link for {user}', { who, user })
    case 'recovery.noticeok':
      return t('{who} confirmed a passkey added with a recovery link', { who })
    case 'env.personal':
      return t('{who} changed My environment ({keys})', { who, keys: list(d.keys) || t('now empty') })
    case 'settings.personal':
      return d.deleted ? t('{who} deleted {path} from My skills & MCP', { who, path: d.path }) : t('{who} changed {path} in My skills & MCP', { who, path: d.path })
    case 'plugins.personal':
      return t('{who} changed My plugins (on: {on})', { who, on: list(d.on) || '-' })
    case 'account.claude':
      return d.new ? t('{who} added a Claude account ({keys})', { who, keys: list(d.keys) }) : t('{who} changed a Claude account ({keys})', { who, keys: list(d.keys) })
    case 'account.claude.delete':
      return t('{who} deleted a Claude account', { who })
    case 'schedule.create':
      return t('{who} created a schedule ({cron}, mode {mode})', { who, cron: d.cron, mode: d.mode || '-' })
    case 'schedule.change':
      return t('{who} changed a schedule ({what})', { who, what: list(d.changed) })
    case 'schedule.delete':
      return t('{who} deleted a schedule', { who })
  }
  return `${who}: ${e.action}`
}

/** Where it came from: the device and address, or Home. */
export function whereFrom(e: AuditEntry) {
  if (e.via === 'home') return t('by Home')
  if (e.via === 'cli') return t('on the server')
  return [e.agent, e.ip].filter(Boolean).join(' · ')
}

export function EntryRow({ e }: { e: AuditEntry }) {
  const from = whereFrom(e)
  return (
    <div class="list-row col">
      <span>{describe(e)}</span>
      <span class="dim small">
        {ago(e.t)}
        {from && <span class="mono">{' · ' + from}</span>}
      </span>
    </div>
  )
}

/** The user's changes of the last 7 days that keep working after a device is signed out. */
export function RecentChangesCard() {
  const [list, setList] = useState<AuditEntry[] | null>(null)
  useEffect(() => {
    api<{ entries: AuditEntry[] }>('GET', '/api/me/audit?recent=1&limit=50')
      .then((r) => setList(r.entries))
      .catch(toastError)
  }, [])
  return (
    <section class="card col gap">
      <h3>{t('Recent changes to your account')}</h3>
      <p class="dim small">{t('Changes from the last 7 days that keep working after a device is signed out. If you see one you didn’t make, undo it, and sign out the device it came from.')}</p>
      {!list && <Spinner />}
      {list && list.length === 0 && <div class="dim small">{t('No changes in the last 7 days.')}</div>}
      {list?.map((e, i) => <EntryRow key={i} e={e} />)}
    </section>
  )
}
