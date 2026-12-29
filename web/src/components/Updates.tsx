import { useState } from 'preact/hooks'
import { api } from '../api'
import { sections } from '../modules'
import { addedMark } from '../settingsIndex'
import { t, ts } from '../i18n'
import { renderMarkdown } from '../markdown'
import { go, toastError, updateStatus } from '../store'
import type { UpdateStatus } from '../types'
import { ago, cls } from '../util'
import { Spinner } from './icons'
import { hasUnreadNotes, NOTES_HASH } from '../relnotes'
import { Needs, SettingBlock, SettingRow, SettingSwitch, SettingWay } from './SettingRow'

/** A release's page on GitHub, built here: only ever a github.com link, whatever the server passes on. */
function releaseURL(repo: string, version: string): string {
  const path = repo.split('/').map(encodeURIComponent).join('/')
  return `https://github.com/${path}/releases/tag/v${encodeURIComponent(version)}`
}

function phaseText(phase?: string): string {
  switch (phase) {
    case 'downloading':
      return t('Downloading and verifying…')
    case 'preparing':
      return t('Building the new version’s agent image (can take several minutes)…')
    case 'waiting':
      return t('Will update once nothing is running')
    case 'scheduled':
      return t('Everyone was told; Collie restarts at the announced time')
    case 'restarting':
      return t('Restarting — this page reloads by itself')
  }
  return ''
}

/** How the update stands, as its row says it: in a word or two. */
export function phaseName(u: UpdateStatus): string {
  switch (u.phase) {
    case 'downloading':
      return t('Downloading…')
    case 'preparing':
      return t('Preparing…')
    case 'waiting':
      return t('Waiting…')
    case 'scheduled':
      return u.restartAt ? t('Restarts at {time}', { time: timeOf(u.restartAt) }) : t('Restarts soon')
    case 'restarting':
      return t('Restarting…')
  }
  return ''
}
const timeOf = (at: number) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

/** Settings → Updates: what another build adds there, the version, a new one,
 *  and whether it is installed by itself. All of it follows what the server
 *  says, also of an update started elsewhere. */
export function UpdatesTopic() {
  const u = updateStatus.value
  const [busy, setBusy] = useState('')
  if (!u) return <p class="dim small">{t('Updates are not available on this server.')}</p>

  const run = async (what: string, fn: () => Promise<UpdateStatus | void>) => {
    setBusy(what)
    try {
      const st = await fn()
      if (st) updateStatus.value = st
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const setAuto = (auto: boolean) => run('auto', () => api<UpdateStatus>('PATCH', '/api/admin/update/settings', { auto }))
  return (
    <>
      {sections.value
        .filter((s) => s.where === 'admin-updates')
        .map((s) => (
          <div key={s.id} class="added" data-at={addedMark(s.id)}>
            <s.view />
          </div>
        ))}
      <SettingBlock title={t('Version')}>
        <Version u={u} busy={busy} onCheck={() => void run('check', () => api<UpdateStatus>('POST', '/api/admin/update/check'))} />
        {u.available && <NewVersion u={u} busy={busy} run={run} />}
        <SettingSwitch
          at="auto-update"
          name={t('Install updates automatically')}
          sub={
            u.auto && u.devBuild ? (
              <Needs>{t('This server runs a development build, so releases are not installed automatically.')}</Needs>
            ) : u.auto ? (
              t('A new release installs itself once no agent, terminal, preview or background task has been in use for 10 minutes.')
            ) : (
              t('Admins are told about new releases, and choose when to update.')
            )
          }
          checked={u.auto}
          disabled={!!busy || !u.canApply}
          onChange={(v) => void setAuto(v)}
        />
      </SettingBlock>
    </>
  )
}

/** What runs here, whether it is the latest, and how the last update went. */
function Version({ u, busy, onCheck }: { u: UpdateStatus; busy: string; onCheck: () => void }) {
  const wentWrong = !!u.last && !u.last.ok && !u.last.rollback
  // (Not later on: a row that opens by itself moves those below it.)
  const [open] = useState(wentWrong || !!u.checkError)
  const value = wentWrong ? (
    <Needs>{t('The last update failed')}</Needs>
  ) : u.checkError ? (
    <Needs>{t('Couldn’t check')}</Needs>
  ) : u.latest ? (
    u.available ? '' : t('up to date')
  ) : (
    t('not checked yet')
  )
  return (
    <SettingRow at="version" name={`Collie v${u.current}`} sub={u.devBuild ? t('development build') : undefined} value={value} open={open}>
      {() => (
        <>
          {u.last && (
            <p class={cls('small', !u.last.ok && 'err')}>
              {u.last.rollback
                ? t('Rolled back by hand from v{from} to v{to} · {time}', { from: u.last.from, to: u.last.to, time: ago(u.last.at) })
                : u.last.ok
                  ? t('Updated from v{from} to v{to} · {time}', { from: u.last.from, to: u.last.to, time: ago(u.last.at) })
                  : t('The update to v{to} failed and Collie went back to v{from} · {time}: {error}', {
                      to: u.last.to,
                      from: u.last.from,
                      time: ago(u.last.at),
                      error: ts(u.last.error || ''),
                    })}
            </p>
          )}
          {u.checkError && <div class="error-box">{ts(u.checkError)}</div>}
          <div class="kv">
            <span>{t('Latest release')}</span>
            <span>
              {u.latest ? (
                <>
                  <a class="mono" href={releaseURL(u.repo || '', u.latest)} target="_blank" rel="noopener noreferrer">
                    v{u.latest}
                  </a>
                  {u.published ? <span class="dim"> · {ago(u.published)}</span> : null}
                </>
              ) : (
                <span class="dim">{t('not checked yet')}</span>
              )}
            </span>
            {u.checkedAt ? (
              <>
                <span>{t('Last checked')}</span>
                <span>{ago(u.checkedAt)}</span>
              </>
            ) : null}
          </div>
          <SettingWay busy={busy === 'check'} disabled={!!busy || !u.enabled} label={t('Check now')} hint={u.enabled ? t('Collie also looks by itself every few hours.') : t('Update checks are turned off (--update-repo off).')} onClick={onCheck} />
          <p class="small">
            <a href={NOTES_HASH}>{t('Release notes')}</a>
          </p>
        </>
      )}
    </SettingRow>
  )
}

/** A release that is out: installing it, now or later, and how that goes. */
function NewVersion({ u, busy, run }: { u: UpdateStatus; busy: string; run: (what: string, fn: () => Promise<UpdateStatus | void>) => Promise<void> }) {
  const install = (when: 'now' | 'later' | 'quiet') => run(when, () => api<UpdateStatus>('POST', '/api/admin/update/apply', { when }))
  const now = () => {
    const ask =
      u.busy > 0
        ? t('{n} running session(s), terminal(s) or preview(s) will be interrupted (conversations resume with the next message). Restart now?', { n: u.busy })
        : t('Collie restarts for a moment. Restart now?')
    if (confirm(ask)) void install('now')
  }
  const waits = u.phase === 'waiting' || u.phase === 'scheduled'
  const [open] = useState(!!u.phase || !!u.error)
  return (
    <SettingRow
      at="update-now"
      name={t('v{version} is available', { version: u.latest || '' })}
      value={u.phase ? phaseName(u) : u.error ? <Needs>{t('It failed')}</Needs> : u.canApply ? '' : t('by hand')}
      open={open}
    >
      {() => (
        <>
          {u.phase && (
            <div class="row gap small" role="status">
              {u.phase !== 'waiting' && <Spinner size={12} />}
              <span>{phaseText(u.phase)}</span>
            </div>
          )}
          {u.phase === 'waiting' && (
            <p class="dim small">{u.busy > 0 ? t('{n} session(s), terminal(s) or preview(s) in use right now.', { n: u.busy }) : t('Nothing is running; the update starts within about 10 minutes.')}</p>
          )}
          {u.phase === 'scheduled' && u.restartAt && <p class="dim small">{t('Restarts at {time}.', { time: timeOf(u.restartAt) })}</p>}
          {u.error && <div class="error-box">{ts(u.error)}</div>}
          {u.error && !u.phase && u.auto && u.latest && (
            <p class="dim small">{u.retry ? t('Only the download failed: automatic updates try again at the next check.') : t('Automatic updates don’t try this release again until Collie restarts. To try again, choose when below.')}</p>
          )}
          {u.canApply && !u.phase && (
            <>
              <p class="small">
                {t('The new version is downloaded and prepared first. Then Collie restarts.')}{' '}
                {u.busy > 0 ? t('{n} session(s), terminal(s) or preview(s) are in use now; what is still at work then is interrupted, and conversations resume with the next message.', { n: u.busy }) : t('Nothing is in use right now.')}
              </p>
              <SettingWay busy={busy === 'later'} disabled={!!busy} label={t('In 5 minutes, telling everyone')} hint={t('Everyone sees a banner and gets a notification first.')} onClick={() => void install('later')} />
              <SettingWay busy={busy === 'quiet'} disabled={!!busy} label={t('When nothing is in use')} hint={t('Once no agent, terminal or preview has been in use for 10 minutes.')} onClick={() => void install('quiet')} />
              <SettingWay danger busy={busy === 'now'} disabled={!!busy} label={t('Now')} hint={t('As soon as it is ready.')} onClick={now} />
            </>
          )}
          {u.canApply && waits && <SettingWay danger busy={busy === 'now'} disabled={!!busy} label={t('Update now')} hint={t('Without waiting any longer.')} onClick={now} />}
          {(waits || u.phase === 'downloading' || u.phase === 'preparing') && (
            <SettingWay busy={busy === 'cancel'} disabled={!!busy} label={t('Cancel the update')} hint={t('This server stays on v{version}.', { version: u.current })} onClick={() => void run('cancel', async () => void (await api('POST', '/api/admin/update/cancel')))} />
          )}
          {!u.canApply && (
            <>
              <p class="warn small">{t('This server cannot update itself: {why}', { why: ts(u.why || '') })}</p>
              <p class="dim small">{t('To update by hand, see “Update” in docs/setup.md.')}</p>
            </>
          )}
          {u.notes && (
            <>
              <h3>{t('Release notes')}</h3>
              <div class="md small" dangerouslySetInnerHTML={{ __html: renderMarkdown(u.notes) }} />
            </>
          )}
        </>
      )}
    </SettingRow>
  )
}

/** Sidebar footer: the version, or for admins a link when a release is out. */
export function VersionBadge({ version }: { version: string }) {
  const u = updateStatus.value
  if (!u || (!u.available && !u.phase))
    // To the release notes, with a dot while some are new to me.
    return (
      <a class="foot-btn ver-btn" href={NOTES_HASH} title={t('Release notes')}>
        v{version}
        {hasUnreadNotes.value && <span class="ver-dot" aria-label={t('Unread')} />}
      </a>
    )
  return (
    <button class="foot-btn on" onClick={() => go('#/settings/updates?at=update-now,version')} title={t('A new version is available')}>
      {u.phase && <Spinner size={12} />}
      {u.phase ? t('Updating…') : `v${version} → v${u.latest}`}
    </button>
  )
}
