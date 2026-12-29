import { useEffect, useState } from 'preact/hooks'
import { ContainerUsage, TabLink, ToSettings } from './ui'
import { api } from '../api'
import { t } from '../i18n'
import { back, desktop, me, route, toast, toastError } from '../store'
import { cls } from '../util'
import { AgentImages } from './Images'
import { UpdatesPanel } from './Updates'
import { adminTabs } from '../modules'
import { addedMark } from '../settingsIndex'
import { ContainerDefaults, ContainerLimit, StoragePanel } from './Ops'
import { MetricsView } from './Metrics'
import { IBack, IRefresh, Spinner } from './icons'

interface Containers {
  containers: { projectId: string; userId: string; project: string; user: string; running: boolean; outdated?: boolean; mem?: string; cpu?: string; pids?: string; limitsEnforced?: boolean }[]
}

// (users, profile, plugins, env and github are in Settings now, and their addresses lead there.)
const builtinTabs = ['users', 'containers', 'profile', 'plugins', 'env', 'github', 'storage', 'metrics', 'updates', 'activity']
// Not in the desktop app, for one person on a Mac: the containers, and the
// metrics, which Collie reads from Linux (a Mac has Activity Monitor).
const notOnDesktop = ['containers', 'metrics']

export function AdminPage() {
  const shown = (k: string) => !desktop.value || !notOnDesktop.includes(k)
  const asked = route.value.tab
  const tab = asked && shown(asked) ? asked : desktop.value ? 'storage' : 'containers'
  // Tabs another build adds (modules.ts), never in place of Collie's own.
  const extraTabs = adminTabs.value.filter((m) => !builtinTabs.includes(m.id))
  const extra = extraTabs.find((m) => m.id === tab)
  const [d, setD] = useState<Containers | null>(null)
  const [busy, setBusy] = useState('')
  const load = () => api<Containers>('GET', '/api/admin/containers').then(setD).catch(toastError)
  useEffect(() => {
    if (tab === 'containers') void load()
  }, [tab])
  if (!me.value?.admin) return <div class="page center-page dim">{t('Admins only.')}</div>
  const run = (key: string, fn: () => Promise<unknown>) => async () => {
    setBusy(key)
    try {
      await fn()
      await load()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }

  return (
    <div class="page page-pad admin">
      <ToSettings />
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Admin')}</h1>
        <span class="grow" />
        {tab === 'containers' && (
          <button class="btn small" onClick={load}>
            <IRefresh size={14} /> {t('Refresh')}
          </button>
        )}
      </div>
      <nav class="tabs flat">
        {[
          ['containers', t('Containers')],
          ['storage', t('Storage')],
          ['metrics', t('Metrics')],
          ['updates', t('Updates')],
          ...extraTabs.map((m) => [m.id, m.label()]),
        ]
          .filter(([k]) => shown(k))
          .map(([k, label]) => (
            <TabLink key={k} href={`#/admin/${k}`} on={tab === k}>
              {label}
            </TabLink>
          ))}
      </nav>
      {!d && tab === 'containers' && <Spinner />}

      {d && tab === 'containers' && (
        <div class="col gap-l">
          <AgentImages />
          <ContainerLimit />
          <ContainerDefaults />
          <section class="card col gap" data-at="containers">
            <h3>{t('Containers')}</h3>
            <p class="dim small">{t('Every (project, user) pair has its own container. Admins see usage, not content.')}</p>
            {d.containers.length === 0 && <div class="dim small">{t('No containers.')}</div>}
            {d.containers.map((c) => (
              <div key={c.projectId + c.userId} class="row gap list-row">
                <span class={cls('dot', c.running ? 'running' : 'stopped')} />
                <span class="grow small">
                  <b>{c.project || c.projectId}</b> · {c.user}
                  {c.running && (
                    <span>
                      {' · '}
                      <ContainerUsage mem={c.mem} cpu={c.cpu} pids={c.pids} limited={c.limitsEnforced} />
                      {c.limitsEnforced === false && <span class="warn">{' · ' + t('limits NOT enforced')}</span>}
                      {c.outdated && <span class="warn">{' · ' + t('waiting to restart')}</span>}
                    </span>
                  )}
                </span>
                {c.running && (
                  <button
                    class="btn small danger"
                    disabled={!!busy}
                    onClick={() =>
                      confirm(t("Kill {user}'s container for {project}?", { user: c.user, project: c.project })) &&
                      run('k', async () => (await api('POST', '/api/admin/containers/kill', { projectId: c.projectId, userId: c.userId }), toast(t('Killed'))))()
                    }
                  >
                    {t('Kill')}
                  </button>
                )}
              </div>
            ))}
          </section>
        </div>
      )}

      {tab === 'storage' && <StoragePanel />}
      {tab === 'metrics' && <MetricsView admin />}
      {tab === 'updates' && <UpdatesPanel />}
      {extra && (
        <div data-at={addedMark(extra.id)}>
          <extra.view />
        </div>
      )}
    </div>
  )
}
