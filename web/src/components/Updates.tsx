import { useState } from 'preact/hooks'
import { api } from '../api'
import { sections } from '../modules'
import { addedMark } from '../settingsIndex'
import { t, ts } from '../i18n'
import { renderMarkdown } from '../markdown'
import { go, toastError, updateStatus } from '../store'
import type { UpdateStatus } from '../types'
import { ago, cls } from '../util'
import { IRefresh, Spinner } from './icons'
import { hasUnreadNotes, NOTES_HASH } from '../relnotes'
import { Toggle } from './ui'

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

/** Admin → Updates. */
export function UpdatesPanel() {
  const u = updateStatus.value
  const [busy, setBusy] = useState('')
  const [choosing, setChoosing] = useState(false)
  if (!u) return <div class="dim small">{t('Updates are not available on this server.')}</div>

  const run = (key: string, fn: () => Promise<UpdateStatus | void>) => async () => {
    setBusy(key)
    try {
      const st = await fn()
      if (st) updateStatus.value = st
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const check = run('check', () => api<UpdateStatus>('POST', '/api/admin/update/check'))
  const cancel = run('cancel', async () => void (await api('POST', '/api/admin/update/cancel')))
  const install = (when: 'now' | 'later' | 'quiet') => {
    setChoosing(false)
    run('apply', () => api<UpdateStatus>('POST', '/api/admin/update/apply', { when }))()
  }
  const restartNow = () => {
    const msg =
      u.busy > 0
        ? t('{n} running session(s), terminal(s) or preview(s) will be interrupted (conversations resume with the next message). Restart now?', { n: u.busy })
        : t('Collie restarts for a moment. Restart now?')
    if (confirm(msg)) install('now')
  }
  const setAuto = (on: boolean) => run('auto', () => api<UpdateStatus>('PATCH', '/api/admin/update/settings', { auto: on }))()
  const inFlight = u.phase === 'downloading' || u.phase === 'preparing'

  return (
    <div class="col gap-l">
      {sections.value
        .filter((s) => s.where === 'admin-updates')
        .map((s) => (
          <div key={s.id} class="col gap-l added" data-at={addedMark(s.id)}>
            <s.view />
          </div>
        ))}
      <section class="card col gap" data-at="version">
        <div class="row gap wrap">
          <h3 class="grow">{t('Version')}</h3>
          <button class="btn small" onClick={check} disabled={!!busy || !u.enabled}>
            {busy === 'check' ? <Spinner size={12} /> : <IRefresh size={14} />} {t('Check now')}
          </button>
        </div>
        <div class="kv">
          <span>{t('This server')}</span>
          <span>
            <span class="mono">v{u.current}</span>
            {u.devBuild && <span class="dim"> · {t('development build')}</span>}
          </span>
          <span>{t('Latest release')}</span>
          <span>
            {u.latest ? (
              <>
                <a class="mono" href={releaseURL(u.repo || '', u.latest)} target="_blank" rel="noopener noreferrer">
                  v{u.latest}
                </a>
                {u.published ? <span class="dim"> · {ago(u.published)}</span> : null}
                {!u.available && <span class="ok"> · {t('up to date')}</span>}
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
        {!u.enabled && <p class="dim small">{t('Update checks are turned off (--update-repo off).')}</p>}
        {u.checkError && <div class="error-box">{ts(u.checkError)}</div>}
        {u.last && (
          <p class={cls('small', u.last.ok ? 'ok' : 'err')}>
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
      </section>

      {u.available && (
        <section class="card col gap" data-at="update-now">
          <div class="row gap wrap">
            <h3 class="grow">{t('v{version} is available', { version: u.latest })}</h3>
            {(inFlight || u.phase === 'waiting' || u.phase === 'scheduled') && (
              <button class="btn small" onClick={cancel} disabled={!!busy}>
                {t('Cancel')}
              </button>
            )}
            {u.canApply && (u.phase === 'waiting' || u.phase === 'scheduled') && (
              <button class="btn primary small" onClick={restartNow} disabled={!!busy}>
                {t('Update now')}
              </button>
            )}
            {u.canApply && !u.phase && !choosing && (
              <button class="btn primary small" onClick={() => setChoosing(true)} disabled={!!busy}>
                {t('Update to v{version}', { version: u.latest })}
              </button>
            )}
          </div>
          {choosing && !u.phase && (
            <div class="col gap update-when">
              <p class="small">
                {u.busy > 0
                  ? t('Collie restarts to update. {n} session(s), terminal(s) or preview(s) in use now would be interrupted (conversations resume with the next message). When?', { n: u.busy })
                  : t('Collie restarts to update. Nothing is in use right now. When?')}
              </p>
              <div class="row gap wrap">
                <button class="btn small" onClick={() => install('later')} disabled={!!busy}>
                  {t('In 5 minutes, telling everyone')}
                </button>
                <button class="btn small" onClick={() => install('quiet')} disabled={!!busy}>
                  {t('When nothing is in use')}
                </button>
                <button class="btn small danger" onClick={() => install('now')} disabled={!!busy}>
                  {t('Now')}
                </button>
                <button class="btn small ghost" onClick={() => setChoosing(false)}>
                  {t('Cancel')}
                </button>
              </div>
              <p class="dim small">
                {t('The new version is downloaded and prepared first. “In 5 minutes” then shows everyone a banner and sends a notification; “when nothing is in use” waits until no agent, terminal or preview has been in use for 10 minutes.')}
              </p>
            </div>
          )}
          {u.phase && (
            <div class="row gap small">
              {u.phase !== 'waiting' && <Spinner size={12} />}
              <span>{phaseText(u.phase)}</span>
            </div>
          )}
          {u.phase === 'waiting' && (
            <p class="dim small">
              {u.busy > 0 ? t('{n} session(s), terminal(s) or preview(s) in use right now.', { n: u.busy }) : t('Nothing is running; the update starts within about 10 minutes.')}
            </p>
          )}
          {u.phase === 'scheduled' && u.restartAt && (
            <p class="dim small">{t('Restarts at {time}.', { time: new Date(u.restartAt).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) })}</p>
          )}
          {u.error && <div class="error-box">{ts(u.error)}</div>}
          {u.error && !u.phase && u.auto && u.latest && (
            <p class="dim small">
              {u.retry
                ? t('Only the download failed: automatic updates try again at the next check.')
                : t('Automatic updates don’t try this release again until Collie restarts. To try again, press “Update to v{version}”.', { version: u.latest })}
            </p>
          )}
          {!u.canApply && (
            <div class="col gap small">
              <p class="warn">{t('This server cannot update itself: {why}', { why: ts(u.why || '') })}</p>
              <p class="dim">{t('To update by hand, see “Update” in docs/setup.md.')}</p>
            </div>
          )}
          {u.notes && <div class="md small" dangerouslySetInnerHTML={{ __html: renderMarkdown(u.notes) }} />}
        </section>
      )}

      <section class="card col gap" data-at="auto-update">
        <h3>{t('Settings')}</h3>
        <Toggle
          checked={u.auto}
          disabled={!!busy || !u.canApply}
          onChange={setAuto}
          label={t('Install updates automatically')}
          hint={t('Off: admins are told about new releases and choose when to update. On: a new release installs itself once no agent, terminal, preview or background task has been in use for 10 minutes.')}
        />
        {u.auto && u.devBuild && <p class="warn small">{t('This server runs a development build, so releases are not installed automatically.')}</p>}
      </section>
    </div>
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
    <button class="foot-btn on" onClick={() => go('#/admin/updates')} title={t('A new version is available')}>
      {u.phase && <Spinner size={12} />}
      {u.phase ? t('Updating…') : `v${version} → v${u.latest}`}
    </button>
  )
}
