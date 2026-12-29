import { useState } from 'preact/hooks'
import { api } from '../api'
import { lang, t } from '../i18n'
import { fullName, go, recoveriesForMe, route, security, toastError } from '../store'
import type { Notice } from '../types'
import { Ago, Until } from './Ago'
import { IAlert, IRefresh, IShield, Spinner } from './icons'
import { WhatsNewCard } from './ReleaseNotes'

/** Where the firewall check is explained. */
export function firewallDocs() {
  return `https://github.com/tattsun/collie/blob/main/docs/${lang.value === 'ja' ? 'security.ja.md' : 'security.md'}${lang.value === 'ja' ? '#ファイアウォールの確認' : '#firewall-check'}`
}

/** What a recovery passkey or link notice says. time: how long a link still
 *  works, or how long ago a passkey was added. */
function noticeText(n: Notice, time: string) {
  if (n.kind === 'recovery-link') {
    if (n.via === 'server') return t('A link that adds a passkey to your account was made on the server. It works for {time}.', { time })
    return n.approved
      ? t('{by} made a link that adds a passkey to your account ({approved} approved it). It works for {time}.', { by: n.by, approved: n.approved, time })
      : t('{by} made a link that adds a passkey to your account. It works for {time}.', { by: n.by, time })
  }
  if (n.via === 'server') return t('The passkey “{name}” was added to your account {time} ago with a link made on the server.', { name: n.name, time })
  return n.approved
    ? t('The passkey “{name}” was added to your account {time} ago with a recovery link made by {by} and approved by {approved}.', { name: n.name, time, by: n.by, approved: n.approved })
    : t('The passkey “{name}” was added to your account {time} ago with a recovery link made by {by}.', { name: n.name, time, by: n.by })
}

function NoticeBanner({ n }: { n: Notice }) {
  const [busy, setBusy] = useState(false)
  const says = (time: string) => noticeText(n, time)
  const ack = async () => {
    setBusy(true)
    try {
      await api('POST', `/api/me/passkeys/${encodeURIComponent(n.passkey || '')}/seen`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div class="banner warn wrap">
      <IShield size={15} />
      <span class="grow">
        {n.kind === 'recovery-link' ? <Until at={n.expires || 0} says={says} /> : <Ago at={n.at} says={says} />}{' '}
        {n.kind === 'recovery-used'
          ? t('If you didn’t do this, delete that passkey and tell another admin.')
          : t('If you didn’t ask for it, tell another admin.')}
      </span>
      {n.kind === 'recovery-used' && (
        <div class="banner-actions">
          <button class="btn small" onClick={() => go('#/settings/devices?at=passkeys')}>
            {t('Passkeys')}
          </button>
          <button class="btn small primary" onClick={ack} disabled={busy}>
            {busy && <Spinner size={12} />} {t('It was me')}
          </button>
        </div>
      )}
    </div>
  )
}

/** The firewall check's warning: in full with the containers (Settings),
 *  one line elsewhere. */
function FirewallBanner({ full }: { full: boolean }) {
  const fw = security.value.firewall
  const [busy, setBusy] = useState(false)
  if (!fw || !fw.checked || (fw.state === 'ok' && !fw.error)) return null
  const again = async () => {
    setBusy(true)
    try {
      await api('POST', '/api/admin/firewall/check')
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  let text: string
  switch (fw.state === 'ok' ? 'error' : fw.state) {
    case 'exposed':
      text = fw.blocking ? t('Agents can reach places they must never reach, so isolated projects don’t start.') : t('Agents can reach places they must never reach.')
      break
    case 'unverified':
      text = t('Collie couldn’t confirm the firewall that keeps agents off your network.')
      break
    default:
      text = t('Collie couldn’t check the firewall that keeps agents off your network.')
  }
  const fix = fw.state === 'error' || fw.state === 'ok' ? '' : t('Run setup-host.sh on the server again with the options you used before (on a server set up with the quick install, run its command with --setup-host), then check again.')
  if (!full)
    return (
      <div class="banner warn">
        <IAlert size={15} />
        <b class="grow">{text}</b>
        <button class="btn small" onClick={() => go('#/settings/resources?at=containers')}>
          {t('Details')}
        </button>
      </div>
    )
  return (
    <div class="banner warn wrap">
      <IAlert size={15} />
      <div class="grow col">
        <span>
          <b>{text}</b> {fix}{' '}
          <a href={firewallDocs()} target="_blank" rel="noreferrer">
            {t('What this means')}
          </a>
        </span>
        <ul class="banner-list dim small">
          {[...(fw.state === 'ok' ? [] : fw.problems || []), ...(fw.error ? [fw.error] : [])].map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      </div>
      <div class="banner-actions">
        <span class="dim small">
          <Ago at={fw.at} says={(time) => t('checked {time}', { time })} />
        </span>
        <button class="btn small" onClick={again} disabled={busy || fw.running}>
          {busy || fw.running ? <Spinner size={12} /> : <IRefresh size={13} />} {t('Check again')}
        </button>
      </div>
    </div>
  )
}

/** Banners about the user's account (and, for admins, the server) above
 *  every page, and what's new in Collie after an update. */
export function AlertBanners() {
  const a = security.value
  const waiting = recoveriesForMe.value
  return (
    <>
      {a.notices.map((n) => (
        <NoticeBanner key={n.kind + (n.passkey || n.at)} n={n} />
      ))}
      {waiting.length > 0 && (
        <div class="banner warn">
          <IShield size={15} />
          <span class="grow">
            {t('{who} asks for a passkey recovery link for {user}, which needs another admin’s approval.', { who: fullName(waiting[0].requestedBy, waiting[0].requestedByName), user: fullName(waiting[0].user, waiting[0].userName) })}
          </span>
          <button class="btn small" onClick={() => go('#/settings/users?at=recoveries')}>
            {t('Review')}
          </button>
        </div>
      )}
      <FirewallBanner full={route.value.name === 'settings' && route.value.tab === 'resources'} />
      <WhatsNewCard />
    </>
  )
}
