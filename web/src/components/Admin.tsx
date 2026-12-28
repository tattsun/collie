import { useEffect, useState } from 'preact/hooks'
import { ContainerUsage, Modal, Segmented, TabLink, ToSettings } from './ui'
import { api } from '../api'
import { t } from '../i18n'
import { back, desktop, groups, me, route, security, toast, toastError } from '../store'
import { ago, cls, until } from '../util'
import { LinkBox } from './Account'
import { EnvEditor, ProfileEditor } from './Editors'
import { PluginsEditor } from './Plugins'
import { AgentImages } from './Images'
import { UpdatesPanel } from './Updates'
import { ActivityList } from './Activity'
import { adminTabs } from '../modules'
import { addedMark } from '../settingsIndex'
import { GitHubAdmin } from './GitHub'
import { ContainerDefaults, ContainerLimit, StoragePanel } from './Ops'
import { MetricsView } from './Metrics'
import { IBack, IPlus, IRefresh, ITrash, Spinner } from './icons'
import { type AdminUser, DeleteUserDialog, TransferDialog } from './Offboarding'
import { HeldHomes } from './HeldHomes'

type Role = 'member' | 'owner'

/** A new member's invitation: who it is for, admin or not, and the groups
 *  they join as they accept it. */
function InviteModal({ onDone, onClose }: { onDone: (url: string) => void; onClose: () => void }) {
  const [note, setNote] = useState('')
  const [admin, setAdmin] = useState(false)
  const [picked, setPicked] = useState<Record<string, Role | ''>>({})
  const [busy, setBusy] = useState(false)
  const create = async () => {
    setBusy(true)
    try {
      const gs = Object.fromEntries(Object.entries(picked).filter(([, r]) => r)) as Record<string, Role>
      const r = await api<{ url: string }>('POST', '/api/admin/invites', { admin, note: note.trim(), groups: gs })
      onDone(r.url)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Invite someone')} onClose={onClose}>
      <div class="col gap">
        <label class="field">
          <span class="field-l">{t('Who is it for? (note)')}</span>
          <input class="input" value={note} placeholder={t('e.g. Hanako (design)')} onInput={(e) => setNote((e.target as HTMLInputElement).value)} />
        </label>
        <div class="field">
          <span class="field-l">{t('Role')}</span>
          <Segmented<'member' | 'admin'>
            value={admin ? 'admin' : 'member'}
            onChange={(v) => setAdmin(v === 'admin')}
            options={[
              { value: 'member', label: t('Member') },
              { value: 'admin', label: t('Administrator') },
            ]}
          />
          <span class="field-h">{admin ? t('Admins manage users, containers and settings for everyone.') : t('Members use their own and their groups’ projects.')}</span>
        </div>
        {groups.value.length > 0 && (
          <div class="field">
            <span class="field-l">{t('Groups to join')}</span>
            <div class="invite-groups">
              {groups.value.map((g) => (
                <label key={g.id} class="row gap invite-group">
                  <span class="grow">{g.name}</span>
                  <select class="select tiny" value={picked[g.id] || ''} onChange={(e) => setPicked({ ...picked, [g.id]: (e.target as HTMLSelectElement).value as Role | '' })}>
                    <option value="">{t('Not a member')}</option>
                    <option value="member">{t('Member')}</option>
                    <option value="owner">{t('Owner')}</option>
                  </select>
                </label>
              ))}
            </div>
            <span class="field-h">{t('They join these groups when they accept the invitation, so their team’s projects are there from the start.')}</span>
          </div>
        )}
        <div class="modal-actions">
          <button class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
          <button class="btn primary" disabled={busy} onClick={create}>
            {busy && <Spinner size={12} />} {t('Create invitation link')}
          </button>
        </div>
      </div>
    </Modal>
  )
}

interface Overview {
  users: { id: string; name: string; displayName: string; admin?: boolean; disabled?: boolean; passkeys: number; createdAt: number; lastSeen?: number }[]
  invites: { hash: string; admin?: boolean; userId?: string; note?: string; groups?: Record<string, Role>; expiresAt: number }[]
  containers: { projectId: string; userId: string; project: string; user: string; running: boolean; outdated?: boolean; mem?: string; cpu?: string; pids?: string; limitsEnforced?: boolean }[]
  settings: { adminGroups?: boolean; room?: boolean; name?: string }
}

/** Recovery links waiting for a second admin: approve (you get the link), decline, or withdraw your own. */
function RecoveryRequests({ run, setLink }: { run: (key: string, fn: () => Promise<unknown>) => () => Promise<void>; setLink: (u: string) => void }) {
  const list = security.value.recoveries || []
  if (list.length === 0) return null
  return (
    <section class="card col gap" data-at="recoveries">
      <h3>{t('Recovery links waiting for approval')}</h3>
      <p class="dim small">{t('A recovery link lets whoever opens it sign in as that person. Approve only if they asked for it, for example by phone.')}</p>
      {list.map((x) => {
        const mine = x.requestedBy === me.value?.id
        return (
          <div key={x.id} class="row gap list-row">
            <span class="grow small">
              {t('{who} asks for a link for {user}', { who: x.requestedByName, user: x.userName })}
              <span class="dim">{' · ' + ago(x.createdAt)}</span>
            </span>
            {!mine && x.user !== me.value?.id && (
              <button
                class="btn small primary"
                onClick={run('ap', async () => {
                  const r = await api<{ url: string }>('POST', `/api/admin/recoveries/${x.id}/approve`)
                  setLink(r.url)
                })}
              >
                {t('Approve')}
              </button>
            )}
            <button class="btn small" onClick={run('dc', () => api('DELETE', `/api/admin/recoveries/${x.id}`))}>
              {mine ? t('Withdraw') : t('Decline')}
            </button>
          </div>
        )
      })}
    </section>
  )
}

const builtinTabs = ['users', 'containers', 'profile', 'plugins', 'env', 'github', 'storage', 'metrics', 'updates', 'activity']
// Not in the desktop app, for one person on a Mac: the other people (and
// everyone's activity, which is yours in Account), the containers and what
// only agents in containers get, the environment for everyone, which is
// yours in Account, and the metrics, which Collie reads from Linux (a Mac
// has Activity Monitor).
const notOnDesktop = ['users', 'containers', 'profile', 'plugins', 'env', 'metrics', 'activity']

/** What the server is called in place of Collie, so people with several
 * servers can tell them apart. */
function ServerName({ saved, busy, save }: { saved: string; busy: boolean; save: (name: string) => void }) {
  const [name, setName] = useState(saved)
  useEffect(() => setName(saved), [saved])
  return (
    <section class="card col gap" data-at="server-name">
      <h3>{t('Server name')}</h3>
      <form
        class="row gap"
        onSubmit={(e) => {
          e.preventDefault()
          save(name)
        }}
      >
        <input class="input grow" value={name} maxLength={40} placeholder="Collie" aria-label={t('Server name')} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
        <button type="submit" class="btn primary" disabled={busy || name.trim() === saved}>
          {t('Save')}
        </button>
      </form>
      <p class="dim small">{t('Shown in place of “Collie” in the browser tab, the list’s header and the sign-in page, and as the name of the app when someone adds Collie to their Home Screen. Empty, it is Collie.')}</p>
    </section>
  )
}

export function AdminPage() {
  const shown = (k: string) => !desktop.value || !notOnDesktop.includes(k)
  const asked = route.value.tab
  const tab = asked && shown(asked) ? asked : desktop.value ? 'github' : 'users'
  // Tabs another build adds (modules.ts), never in place of Collie's own.
  const extraTabs = adminTabs.value.filter((m) => !builtinTabs.includes(m.id))
  const extra = extraTabs.find((m) => m.id === tab)
  const [d, setD] = useState<Overview | null>(null)
  const [busy, setBusy] = useState('')
  const [link, setLink] = useState('')
  const [inviting, setInviting] = useState(false)
  // The user being deleted / whose projects are being moved.
  const [leaving, setLeaving] = useState<AdminUser | null>(null)
  const [moving, setMoving] = useState<AdminUser | null>(null)
  const load = () => api<Overview>('GET', '/api/admin/overview').then(setD).catch(toastError)
  useEffect(() => {
    load()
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
        <button class="btn small" onClick={load}>
          <IRefresh size={14} /> {t('Refresh')}
        </button>
      </div>
      <nav class="tabs flat">
        {[
          ['users', t('Users')],
          ['containers', t('Containers')],
          ['profile', t('Global skills & MCP')],
          ['plugins', t('Global plugins')],
          ['env', t('Global environment')],
          ['github', 'GitHub'],
          ['storage', t('Storage')],
          ['metrics', t('Metrics')],
          ['updates', t('Updates')],
          ...extraTabs.map((m) => [m.id, m.label()]),
          ['activity', t('Activity')],
        ]
          .filter(([k]) => shown(k))
          .map(([k, label]) => (
            <TabLink key={k} href={`#/admin/${k}`} on={tab === k}>
              {label}
            </TabLink>
          ))}
      </nav>
      {!d && !extra && tab !== 'profile' && tab !== 'plugins' && tab !== 'env' && tab !== 'github' && tab !== 'updates' && tab !== 'storage' && tab !== 'metrics' && tab !== 'activity' && <Spinner />}

      {d && tab === 'users' && (
        <div class="col gap-l">
          <ServerName saved={d.settings?.name || ''} busy={!!busy} save={(name) => run('name', () => api('PATCH', '/api/admin/settings', { name }))()} />
          <section class="card col gap" data-at="users">
            <div class="row gap wrap">
              <h3 class="grow">{t('Users')}</h3>
              {!desktop.value && (
                <button class="btn primary small" data-at="invite" onClick={() => setInviting(true)} disabled={!!busy}>
                  <IPlus size={14} /> {t('Invite…')}
                </button>
              )}
            </div>
            {inviting && (
              <InviteModal
                onClose={() => setInviting(false)}
                onDone={(url) => {
                  setInviting(false)
                  setLink(url)
                  load()
                }}
              />
            )}
            {link && <LinkBox url={link} onClose={() => setLink('')} />}
            <div class="table">
              {d.users.map((u) => (
                <div key={u.id} class={cls('row gap list-row', u.disabled && 'muted')}>
                  <span class="grow">
                    <b>{u.displayName}</b> <span class="mono dim small">{u.name}</span>
                    {u.admin && <span class="chip">{t('admin')}</span>}
                    {u.disabled && <span class="chip">{t('disabled')}</span>}
                    <span class="dim small">
                      {' '}
                      · {t('{n} passkey(s)', { n: u.passkeys })}
                      {u.lastSeen ? ' · ' + t('seen {time}', { time: ago(u.lastSeen) }) : ''}
                    </span>
                  </span>
                  <select
                    class="select tiny user-actions"
                    value=""
                    disabled={!!busy}
                    onChange={(e) => {
                      const v = (e.target as HTMLSelectElement).value
                      ;(e.target as HTMLSelectElement).value = ''
                      if (v === 'admin') run('u', () => api('PATCH', `/api/admin/users/${u.id}`, { admin: !u.admin }))()
                      if (v === 'disable') run('u', () => api('PATCH', `/api/admin/users/${u.id}`, { disabled: !u.disabled }))()
                      if (v === 'link' && confirm(t('Make a link that adds a passkey to {name}’s account? Whoever opens it can sign in as them. They are told about it.', { name: u.name })))
                        run('u', async () => {
                          const r = await api<{ url?: string; pending?: boolean; approvers?: string[] }>('POST', `/api/admin/users/${u.id}/link`)
                          if (r.url) setLink(r.url)
                          else toast(t('Another admin has to approve it: {names}. The one who approves gets the link.', { names: (r.approvers || []).join(', ') }))
                        })()
                      if (v === 'transfer') setMoving(u)
                      if (v === 'delete') setLeaving(u)
                    }}
                  >
                    <option value="">{t('Actions…')}</option>
                    <option value="admin">{u.admin ? t('Remove admin') : t('Make admin')}</option>
                    {!desktop.value && <option value="link">{t('Passkey recovery link')}</option>}
                    <option value="disable">{u.disabled ? t('Enable') : t('Disable')}</option>
                    {u.id !== me.value?.id && <option value="transfer">{t('Move projects & schedules…')}</option>}
                    {u.id !== me.value?.id && <option value="delete">{t('Delete…')}</option>}
                  </select>
                </div>
              ))}
            </div>
            <p class="dim small">{t('When someone leaves: disable them, replace any token of theirs in project secrets and environments, move their projects and schedules, then delete them.')}</p>
          </section>
          {leaving && (
            <DeleteUserDialog
              user={leaving}
              onClose={() => setLeaving(null)}
              onDone={() => (setLeaving(null), toast(t('Deleted')), load())}
              onDisable={() => {
                const u = leaving
                setLeaving(null)
                run('u', () => api('PATCH', `/api/admin/users/${u.id}`, { disabled: true }))()
              }}
              onTransfer={() => (setMoving(leaving), setLeaving(null))}
            />
          )}
          {moving && <TransferDialog user={moving} users={d.users} onClose={() => setMoving(null)} onDone={load} />}
          <RecoveryRequests run={run} setLink={setLink} />
          <HeldHomes names={Object.fromEntries(d.users.map(u => [u.id, u.displayName || u.name]))} />
          <section class="card col gap" data-at="admin-groups">
            <h3>{t('Groups')}</h3>
            <label class="row gap">
              <input
                type="checkbox"
                checked={!!d.settings?.adminGroups}
                disabled={!!busy}
                onChange={(e) => run('set', () => api('PATCH', '/api/admin/settings', { adminGroups: (e.target as HTMLInputElement).checked }))()}
              />
              <span>{t('Only admins can create groups')}</span>
            </label>
            <p class="dim small">{t('A group’s owners can add anyone to it. Its plugins and its projects’ repository hooks run in every member’s containers with that member’s accounts and tokens, so make only people you trust owners.')}</p>
          </section>
          <section class="card col gap" data-at="room-for-all">
            <h3>{t('Room')}</h3>
            <label class="row gap">
              <input
                type="checkbox"
                checked={!!d.settings?.room}
                disabled={!!busy}
                onChange={(e) => run('set', () => api('PATCH', '/api/admin/settings', { room: (e.target as HTMLInputElement).checked }))()}
              />
              <span>{t('Show the Room to everyone')}</span>
            </label>
            <p class="dim small">{t('On by default: everyone gets the Room, unless they turn it off in Settings → Look and language. Turned off here, it shows only to those who turned it on themselves.')}</p>
          </section>
          {d.invites.length > 0 && (
            <section class="card col gap" data-at="open-invites">
              <h3>{t('Open invitations & links')}</h3>
              {d.invites.map((i) => (
                <div key={i.hash} class="row gap list-row">
                  <span class="grow small">
                    {i.userId ? t('Device / recovery link') : i.admin ? t('Admin invite') : t('Member invite')}
                    {i.note && ` · ${i.note}`}
                    {i.groups && Object.keys(i.groups).length > 0 && (
                      <span class="dim">
                        {' · ' +
                          t('joins {groups}', {
                            groups: Object.entries(i.groups)
                              .map(([g, r]) => (groups.value.find((x) => x.id === g)?.name || '?') + (r === 'owner' ? ` (${t('owner')})` : ''))
                              .join(', '),
                          })}
                      </span>
                    )}{' '}
                    <span class="dim">· {t('expires in {time}', { time: until(i.expiresAt) })}</span>
                  </span>
                  <button class="icon-btn" aria-label={t('Revoke')} onClick={run('rv', () => api('DELETE', `/api/admin/invites/${i.hash}`))}>
                    <ITrash size={14} />
                  </button>
                </div>
              ))}
            </section>
          )}
        </div>
      )}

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

      {tab === 'profile' && (
        <section class="card" data-at="skills">
          <ProfileEditor scope="global" />
        </section>
      )}
      {tab === 'plugins' && (
        <section class="card col gap" data-at="plugins">
          <h3>{t('Global plugins')}</h3>
          <p class="dim small">{t('Claude Code plugins installed for every user’s agents in isolated projects. Groups, users and projects can add more, or turn these off for themselves.')}</p>
          <PluginsEditor url="/api/shared/plugins" />
        </section>
      )}
      {tab === 'env' && (
        <section class="card col gap" data-at="env">
          <h3>{t('Global environment')}</h3>
          <p class="dim small">{t('KEY=VALUE lines exported to every user’s agents and shells, in containers and host-run projects. Personal and project environments override these.')}</p>
          <EnvEditor url="/api/shared/env" note={t('Saved — applies to agents and shells started from now on')} />
        </section>
      )}
      {tab === 'github' && <GitHubAdmin />}
      {tab === 'storage' && <StoragePanel />}
      {tab === 'metrics' && <MetricsView admin />}
      {tab === 'updates' && <UpdatesPanel />}
      {tab === 'activity' && <ActivityList admin />}
      {extra && (
        <div data-at={addedMark(extra.id)}>
          <extra.view />
        </div>
      )}
    </div>
  )
}
