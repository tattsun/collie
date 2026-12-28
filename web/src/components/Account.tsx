import { rich, TabLink, ToSettings } from './ui'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { addPasskey, deviceName, lastVerified, signOut } from '../authflow'
import { back, desktop, me, paddocks, route, sandbox, toast, toastError } from '../store'
import { ago, copyText } from '../util'
import { lang, setLang, t, type Lang } from '../i18n'
import { passkeyError, passkeysSupported } from '../webauthn'
import { AppearanceCard } from './Appearance'
import { ClaudeAccountsCard } from './ClaudeAccounts'
import { AntigravityCard, DesktopSignInsCard, OpenCodeCard } from './AgentSignIns'
import { CodexCard } from './Codex'
import { GitHubCard } from './GitHub'
import { EnvEditor, ProfileEditor } from './Editors'
import { NotificationsCard } from './Notifications'
import { BedtimeCard } from './Bedtime'
import { PluginsEditor } from './Plugins'
import { SessionPrefsCard } from './SessionPrefs'
import { AutoContinueCard } from './AutoContinue'
import { HomeAnswersCard } from './HomeAnswers'
import { PaddocksTab } from './Paddocks'
import { PaddockPage } from './PaddockPage'
import { ActivityList, RecentChangesCard } from './Activity'
import { IBack, IPlus, IShield, ITrash, IX, Spinner } from './icons'

interface MeInfo {
  user: { id: string; name: string; displayName: string; admin?: boolean }
  passkeys: { id: string; name: string; createdAt: number; lastUsed?: number; via?: string; by?: string; approved?: string }[]
  sessions: { id: string; current: boolean; createdAt: number; lastSeen: number; agent: string; ip?: string; lastIp?: string }[]
  codexLoggedIn: boolean
  claudeAccounts: number
}

/** Renders a translated sentence, replacing {key} placeholders with elements. */

export function LinkBox({ url, onClose }: { url: string; onClose: () => void }) {
  return (
    <div class="card link-box">
      <div class="row gap">
        <input class="input mono small grow" readOnly value={url} onFocus={(e) => (e.target as HTMLInputElement).select()} />
        <button class="btn small" onClick={() => copyText(url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
          {t('Copy')}
        </button>
        <button class="icon-btn" onClick={onClose} aria-label={t('Close')}>
          <IX size={14} />
        </button>
      </div>
      <p class="dim small">{t('One-time link. Open it on the other device; anyone with it can use it until it expires.')}</p>
    </div>
  )
}

export function AccountPage() {
  // One paddock's own page (Account → Paddocks → a paddock).
  if (route.value.tab === 'paddocks' && route.value.id) return <PaddockPage id={route.value.id} />
  return <AccountTabs />
}

function AccountTabs() {
  // (Plugins, skills and MCP are for agents in containers, which the
  // desktop app on a Mac has none of.)
  const noProfile = desktop.value && !sandbox.value.available
  const asked = route.value.tab || 'account'
  const tab = (desktop.value && asked === 'plugins') || (noProfile && asked === 'profile') ? 'account' : asked
  const [info, setInfo] = useState<MeInfo | null>(null)
  const [busy, setBusy] = useState('')
  const [link, setLink] = useState('')
  const [display, setDisplay] = useState('')

  const load = () =>
    api<MeInfo>('GET', '/api/me')
      .then((d) => {
        setInfo(d)
        setDisplay(d.user.displayName)
      })
      .catch(toastError)
  useEffect(() => {
    load()
  }, [])

  const add = async () => {
    setBusy('add')
    try {
      await addPasskey(deviceName())
      toast(t('Passkey added'))
      load()
    } catch (e) {
      // Some browsers allow one passkey prompt per tap: right after the
      // re-check, creating the new passkey needs another tap.
      if (e instanceof DOMException && e.name === 'NotAllowedError' && Date.now() - lastVerified < 60_000) toast(t('Confirmed. Tap “Add a passkey on this device” again.'))
      else toastError(passkeyError(e))
    } finally {
      setBusy('')
    }
  }
  const act = (key: string, fn: () => Promise<unknown>) => async () => {
    setBusy(key)
    try {
      await fn()
      load()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return (
    <div class="page page-pad narrow account">
      <ToSettings />
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{me.value?.displayName || t('Account')}</h1>
        <span class="grow" />
        {!desktop.value && (
          <button class="btn small" data-at="sign-out" onClick={signOut}>
            {t('Sign out')}
          </button>
        )}
      </div>
      <nav class="tabs flat">
        <TabLink href="#/account" on={tab === 'account'}>
          {t('Account')}
        </TabLink>
        <TabLink href="#/account/agents" on={tab === 'agents'}>
          {t('Agent accounts')}
        </TabLink>
        {!noProfile && (
          <TabLink href="#/account/profile" on={tab === 'profile'}>
            {t('My skills & MCP')}
          </TabLink>
        )}
        {sandbox.value.available || paddocks.value.length > 0 ? (
          <TabLink href="#/account/paddocks" on={tab === 'paddocks'}>
            {t('Paddocks')}
          </TabLink>
        ) : null}
        <TabLink href="#/account/activity" on={tab === 'activity'}>
          {t('Activity')}
        </TabLink>
        {!desktop.value && (
          <TabLink href="#/account/plugins" on={tab === 'plugins'}>
            {t('My plugins')}
          </TabLink>
        )}
      </nav>

      {!info && <Spinner />}

      {info && tab === 'account' && (
        <div class="col gap-l">
          <section class="card col gap">
            <h3>{t('Profile')}</h3>
            <div class="kv">
              <span>{t('User name')}</span>
              <span class="mono">{info.user.name}</span>
              <span>{t('Role')}</span>
              <span>{info.user.admin ? t('Administrator') : t('Member')}</span>
            </div>
            <label class="field" data-at="display-name">
              <span class="field-l">{t('Display name')}</span>
              <div class="row gap">
                <input class="input" value={display} onInput={(e) => setDisplay((e.target as HTMLInputElement).value)} />
                <button class="btn" disabled={display === info.user.displayName || !!busy} onClick={act('name', () => api('PATCH', '/api/me', { displayName: display }))}>
                  {t('Save')}
                </button>
              </div>
            </label>
            <label class="field" data-at="language">
              <span class="field-l">{t('Language')}</span>
              <select class="select" value={lang.value} onChange={(e) => setLang((e.target as HTMLSelectElement).value as Lang)}>
                <option value="en">English</option>
                <option value="ja">日本語</option>
              </select>
            </label>
          </section>

          <AppearanceCard />

          <NotificationsCard />

          <BedtimeCard />

          {!desktop.value && (
            <>
              <section class="card col gap" data-at="passkeys">
                <h3>
                  <IShield size={15} /> {t('Passkeys')}
                </h3>
                {info.passkeys.length === 0 && <p class="warn small">{t('No passkey yet — create one to protect your account.')}</p>}
                {info.passkeys.map((p) => (
                  <div key={p.id} class="row gap list-row">
                    <span class="grow">
                      <b>{p.name}</b>
                      <span class="dim small">
                        {' · '}
                        {t('added {time} ago', { time: ago(p.createdAt) })}
                        {p.lastUsed ? ' · ' + t('used {time} ago', { time: ago(p.lastUsed) }) : ''}
                      </span>
                      {p.via && (
                        <span class="warn small">
                          {' · '}
                          {p.via === 'server'
                            ? t('added with a link made on the server')
                            : p.approved
                              ? t('added with a recovery link made by {by} and approved by {approved}', { by: p.by, approved: p.approved })
                              : t('added with a recovery link made by {by}', { by: p.by })}
                        </span>
                      )}
                    </span>
                    <button
                      class="icon-btn"
                      aria-label={t('Rename')}
                      onClick={() => {
                        const n = prompt(t('Name'), p.name)
                        if (n) act('rn', () => api('PATCH', `/api/me/passkeys/${encodeURIComponent(p.id)}`, { name: n }))()
                      }}
                    >
                      ✎
                    </button>
                    <button
                      class="icon-btn"
                      aria-label={t('Delete')}
                      onClick={() => confirm(t('Delete passkey “{name}”?', { name: p.name })) && act('del', () => api('DELETE', `/api/me/passkeys/${encodeURIComponent(p.id)}`))()}
                    >
                      <ITrash size={14} />
                    </button>
                  </div>
                ))}
                <div class="row gap wrap">
                  <button class="btn primary" onClick={add} disabled={!!busy || !passkeysSupported()}>
                    {busy === 'add' ? <Spinner size={12} /> : <IPlus size={14} />} {t('Add a passkey on this device')}
                  </button>
                  <button
                    class="btn"
                    data-at="add-device"
                    disabled={!!busy}
                    onClick={act('link', async () => {
                      const r = await api<{ url: string }>('POST', '/api/me/link')
                      setLink(r.url)
                    })}
                  >
                    {t('Add another device…')}
                  </button>
                </div>
                {link && <LinkBox url={link} onClose={() => setLink('')} />}
              </section>

              <section class="card col gap" data-at="devices">
                <h3>{t('Signed-in devices')}</h3>
                {info.sessions.map((s) => (
                  <div key={s.id} class="row gap list-row">
                    <span class="grow">
                      {s.agent}
                      {s.current && <span class="chip">{t('this device')}</span>}
                      <span class="dim small">
                        {' · '}
                        {t('since {time}', { time: ago(s.createdAt) })}
                        {' · '}
                        {t('active {time}', { time: ago(s.lastSeen) })}
                        {(s.lastIp || s.ip) && <span class="mono">{' · ' + (s.lastIp || s.ip)}</span>}
                      </span>
                    </span>
                    {!s.current && (
                      <button
                        class="btn small"
                        disabled={!!busy}
                        onClick={() => confirm(t('Sign out “{device}”?', { device: s.agent })) && act('out1', () => api('DELETE', `/api/me/sessions/${encodeURIComponent(s.id)}`))()}
                      >
                        {t('Sign out')}
                      </button>
                    )}
                  </div>
                ))}
                <p class="dim small">{t('Don’t recognize a device or address? Sign it out, then check your passkeys above, the recent changes below and your schedules.')}</p>
                {info.sessions.length > 1 && (
                  <button class="btn small" onClick={act('out', () => api('POST', '/api/me/signout-others'))}>
                    {t('Sign out all other devices')}
                  </button>
                )}
              </section>
            </>
          )}

          <RecentChangesCard />
        </div>
      )}

      {info && tab === 'agents' && (
        <div class="col gap-l">
          {desktop.value ? (
            <DesktopSignInsCard />
          ) : (
            <>
              <ClaudeAccountsCard />
              {sandbox.value.available && paddocks.value.length > 0 && (
                <p class="dim small">{rich(t('The sign-ins for Codex, Antigravity and OpenCode below are for your projects outside paddocks and your Home. Each paddock has its own, on its page under {where}.'), { where: <a href="#/account/paddocks">{t('Paddocks')}</a> })}</p>
              )}
              <CodexCard />
              <AntigravityCard />
              <OpenCodeCard />
            </>
          )}
          <GitHubCard />
          <SessionPrefsCard />
          <AutoContinueCard />
          <HomeAnswersCard />
          <section class="card col gap" data-at="env">
            <h3>{t('My environment')}</h3>
            <p class="dim small">
              {rich(t('KEY=VALUE lines exported to all of your agents and shells, in containers and host-run projects (e.g. {var} for pushing, which also lets you clone private GitHub repositories). Applies to agents and shells started from now on.'), { var: <code>GH_TOKEN</code> })}
            </p>
            {paddocks.value.length > 0 && <p class="dim small">{t('Inside paddocks, only your agents’ own sign-in and model settings from it come in: set the rest on each paddock’s page.')}</p>}
            <EnvEditor url="/api/me/env" placeholder={'GH_TOKEN=github_pat_…'} />
          </section>
        </div>
      )}

      {tab === 'activity' && <ActivityList />}
      {tab === 'paddocks' && <PaddocksTab />}

      {tab === 'plugins' && (
        <section class="card col gap" data-at="plugins">
          <h3>{t('My plugins')}</h3>
          {sandbox.value.available ? (
            <>
              <p class="dim small">{t('Claude Code plugins for your agents in all of your isolated projects, added to the global ones (and a group project’s). Turning one off here keeps a global or group plugin out of your containers.')}</p>
              {paddocks.value.length > 0 && <p class="dim small">{t('They don’t reach inside paddocks.')}</p>}
              <PluginsEditor url="/api/me/plugins" />
            </>
          ) : (
            <p class="dim">{t('Isolation is not available on this server.')}</p>
          )}
        </section>
      )}

      {tab === 'profile' && (
        <section class="card col gap" data-at="skills">
          {sandbox.value.available && paddocks.value.length > 0 && (
            <p class="dim small">{t('Inside paddocks, your agents get your instructions and skills. Of your settings, Codex config and gitconfig only a few come in, such as the model, permissions, and your name and email: no MCP servers, hooks, commands or credentials.')}</p>
          )}
          {sandbox.value.available ? <ProfileEditor scope="me" /> : <p class="dim">{t('Isolation is not available on this server.')}</p>}
        </section>
      )}
    </div>
  )
}
