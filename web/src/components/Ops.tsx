import { useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { clock, go, me, opsStatus, toastError } from '../store'
import type { DiskUsage, OpsEvent } from '../types'
import { cls } from '../util'
import { Ago } from './Ago'
import { IAlert, IX } from './icons'

/** 1.5 GB, as the server's ops.FormatBytes writes it. */
export function bytes(n?: number): string {
  if (!n || n < 0) return '0 B'
  if (n < 1000) return `${n} B`
  const units = 'kMGTPE'
  let v = n
  let i = -1
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}B`
}

const attr = (e: OpsEvent, k: string) => (e.attrs?.[k] ?? '') as string | number

/** What an alert says, in the page's language (the server's English text otherwise). */
export function alertText(e: OpsEvent): string {
  switch (e.kind) {
    case 'disk.warn':
      return t('The disk with {path} is {pct}% full ({free} free).', { path: attr(e, 'path'), pct: Math.round(Number(attr(e, 'pct'))), free: bytes(Number(attr(e, 'free'))) })
    case 'disk.full':
      return t('The disk with {path} is {pct}% full: new sessions and containers are refused until space is freed.', {
        path: attr(e, 'path'),
        pct: Math.round(Number(attr(e, 'pct'))),
      })
    case 'state.save_failed':
      return t('Collie can’t save its data ({error}). Changes are kept in memory until saving works again; if Collie stops before that, they are lost.', { error: attr(e, 'error') })
    case 'state.restored':
      return t('state.json could not be read, so Collie started from its previous version. Check that recent changes are there.')
    case 'auth.restored':
      return t('auth.json could not be read, so Collie started from its previous version. Check users and passkeys.')
    case 'collie.crashed':
      return t('Collie stopped unexpectedly (it crashed or was killed) and has started again. Agents that were working stopped; `journalctl --user -u collie` shows why.')
    case 'collie.unclean_reboot':
      return t('The server restarted without stopping Collie first (a crash, a power cut or a forced reboot). Agents that were working stopped.')
    case 'image.build_failed':
      return t('Building the agent image {name} failed. Projects keep the image they run; Settings → Containers and storage → Agent images shows the log.', { name: attr(e, 'name') || attr(e, 'image') })
    case 'update.failed':
      if (attr(e, 'retry')) {
        return t('The update to v{to} could not be downloaded: {error}. Automatic updates try again at the next check.', { to: attr(e, 'to'), error: ts(String(attr(e, 'error'))) })
      }
      return t('The update to v{to} failed before Collie restarted: {error}', { to: attr(e, 'to'), error: ts(String(attr(e, 'error'))) })
    case 'update.rolled_back':
      return t('The update to v{to} failed and Collie went back to v{from}: {error}', { to: attr(e, 'to'), from: attr(e, 'from'), error: ts(String(attr(e, 'error'))) })
    case 'container.oom':
      return t('A process in {user}’s container for {project} ran out of memory and was killed. If it keeps happening, raise the project’s memory limit or run fewer memory-hungry jobs at once.', {
        user: attr(e, 'user'),
        project: attr(e, 'projectName'),
      })
    case 'home.hold_incomplete':
      return t('Collie couldn’t move the files of {user}’s Home in {paddock} away from their folder after they left the group. Settings → Users → Homes kept after leaving a group shows it; the server’s log says why.', {
        user: attr(e, 'user'),
        paddock: attr(e, 'paddockName'),
      })
    case 'paddock.sign_ins_left':
      return t('Collie couldn’t remove {n} sign-in file(s) of {user} from their containers in {paddock} after they left the group. The server’s log says which.', {
        n: attr(e, 'files'),
        user: attr(e, 'user'),
        paddock: attr(e, 'paddockName'),
      })
    case 'health.failed':
      return t('Health check “{check}” fails: {error}', { check: attr(e, 'check'), error: ts(String(attr(e, 'error'))) })
  }
  return ts(e.text)
}

/** "in 4 min" for a time a few minutes ahead. */
function minutesLeft(at: number): number {
  return Math.max(1, Math.round((at - Date.now()) / 60000))
}

/** Across the top: the server's alerts (admins) and a too-full disk (everyone). */
export function OpsBanner() {
  const st = opsStatus.value
  const admin = !!me.value?.admin
  const alerts = admin ? st.alerts || [] : []
  const [busy, setBusy] = useState('')
  const dismiss = async (id: string) => {
    setBusy(id)
    try {
      await api('POST', `/api/admin/alerts/${encodeURIComponent(id)}/dismiss`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const fullDisk = st.diskFull && !alerts.some((a) => a.kind === 'disk.full')
  const restart = st.restart
  void clock.value // the countdown
  if (!alerts.length && !fullDisk && !restart) return null
  return (
    <div class="ops-banners">
      {restart && (
        <div class="banner warn">
          <IAlert size={15} />
          <span class="grow">
            {restart.phase === 'scheduled' && restart.at
              ? t('Collie restarts for an update in {n} min. Running agents and terminals stop then; conversations resume with your next message.', {
                  n: minutesLeft(restart.at),
                })
              : t('Collie is restarting for an update. This page reloads by itself.')}
          </span>
        </div>
      )}
      {fullDisk && (
        <div class="banner warn">
          <IAlert size={15} />
          <span class="grow">
            {admin
              ? t('The server’s disk is almost full: new sessions and containers don’t start until space is freed.')
              : t('The server’s disk is almost full: new sessions and containers don’t start until an admin frees space.')}
          </span>
          {admin && (
            <button class="btn small" onClick={() => go('#/settings/resources?at=disks')}>
              {t('Storage')}
            </button>
          )}
        </div>
      )}
      {alerts
        .slice()
        .reverse()
        .slice(0, 3)
        .map((a) => (
          <div key={a.id} class={cls('banner', a.level === 'error' ? 'err' : 'warn')}>
            <IAlert size={15} />
            <span class="grow">
              {alertText(a)} <span class="dim small">· <Ago at={a.at} /></span>
            </span>
            {a.kind.startsWith('disk.') && (
              <button class="btn small" onClick={() => go('#/settings/resources?at=disks')}>
                {t('Storage')}
              </button>
            )}
            <button class="icon-btn" aria-label={t('Dismiss')} disabled={busy === a.id} onClick={() => dismiss(a.id)}>
              <IX size={14} />
            </button>
          </div>
        ))}
      {alerts.length > 3 && (
        <div class="banner warn small">
          <span class="grow">{t('{n} more alerts', { n: alerts.length - 3 })}</span>
          <button class="btn small" onClick={() => dismiss('all')}>
            {t('Dismiss all')}
          </button>
        </div>
      )}
    </div>
  )
}

export function DiskBar({ d }: { d: DiskUsage }) {
  if (d.error) return <div class="dim small">{d.paths.join(', ') + ': ' + ts(d.error)}</div>
  return (
    <div class="col gap-s">
      <div class="row gap wrap small">
        <span class="grow mono disk-paths">{d.paths.join(' · ')}</span>
        <span class={cls(d.level === 'full' ? 'err' : d.level === 'warn' && 'warn')}>
          {t('{pct}% used · {free} free of {total}', { pct: Math.round(d.pct), free: bytes(d.free), total: bytes(d.total) })}
        </span>
      </div>
      <span class={cls('ubar', d.level === 'full' ? 'hi' : d.level === 'warn' && 'mid')}>
        <i style={{ width: `${Math.min(100, d.pct)}%` }} />
      </span>
    </div>
  )
}
