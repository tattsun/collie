// Settings → Users: deleting someone (with what it removes and keeps) and
// handing their projects and schedules to someone else.
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { draftOf } from '../settingsDrafts'
import { groups, toastError } from '../store'
import type { UserInfo } from '../types'
import { Modal, Toggle, rich } from './ui'
import { Spinner } from './icons'

export interface AdminUser {
  id: string
  name: string
  displayName: string
  admin?: boolean
  disabled?: boolean
}

interface Worktree {
  project: string
  branch?: string
}

interface Preview {
  disabled?: boolean
  soleOwnerOf: string[]
  preview: {
    projects: { id: string; name: string; host?: boolean; sessions: number }[]
    schedules: { id: string; title: string; project: string; paused?: boolean }[]
    groupShared: number
    groupPrivate: number
    uncommitted: Worktree[]
    unchecked: Worktree[]
    heldHomes?: number
  }
}

const listStyle = { margin: '4px 0 0', paddingLeft: '20px' }

function worktreeList(list: Worktree[]) {
  return (
    <ul class="small" style={listStyle}>
      {list.map((w, i) => (
        <li key={i}>
          {w.project} {w.branch && <span class="mono dim">{w.branch}</span>}
        </li>
      ))}
    </ul>
  )
}

/** What deleting the user removes and keeps, and the deletion itself. */
export function DeleteUserDialog({ user, onClose, onDone, onDisable, onTransfer }: { user: AdminUser; onClose: () => void; onDone: () => void; onDisable: () => void; onTransfer: () => void }) {
  const [d, setD] = useState<Preview | null>(null)
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<Preview>('GET', `/api/admin/users/${user.id}/offboarding`)
      .then(setD)
      .catch((e) => {
        toastError(e)
        onClose()
      })
  }, [user.id])
  const del = async () => {
    setBusy(true)
    try {
      await api('DELETE', `/api/admin/users/${user.id}`)
      onDone()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const p = d?.preview
  const blocked = (d?.soleOwnerOf.length ?? 0) > 0
  return (
    <Modal title={t('Delete {name}?', { name: user.name })} onClose={onClose} wide>
      {!d || !p ? (
        <div class="row gap small dim">
          <Spinner size={12} /> {t('Checking their worktrees for uncommitted work…')}
        </div>
      ) : (
        <div class="col gap">
          {!user.disabled && (
            <div class="small">
              {t('Disable them first: that signs them out and stops their agents and terminals, and keeps everything. Delete once their work has been handed over.')}{' '}
              <button class="btn small" onClick={onDisable}>
                {t('Disable instead')}
              </button>
            </div>
          )}
          {blocked && (
            <div class="err small">
              {t('They are the only owner of {groups}. Make someone else an owner there (Groups), or delete those groups, first.', { groups: d.soleOwnerOf.join(', ') })}
            </div>
          )}
          <div class="col gap">
            <b>{t('Deleted with them')}</b>
            {p.projects.length === 0 && p.schedules.length === 0 && p.groupPrivate === 0 && !p.heldHomes && <div class="dim small">{t('Nothing but their account.')}</div>}
            {!!p.heldHomes && (
              <div class="warn small">{t('{n} Home(s) Collie kept when they left a group (see Homes kept after leaving a group): download them first if you may need them.', { n: p.heldHomes })}</div>
            )}
            {p.projects.length > 0 && (
              <>
                <div class="small">{t('Their personal projects, with their sessions and containers. The project folders stay on the server’s disk.')}</div>
                <ul class="small" style={listStyle}>
                  {p.projects.map((x) => (
                    <li key={x.id}>
                      <b>{x.name}</b> <span class="dim">· {t('{n} session(s)', { n: x.sessions })}</span>
                      {x.host && <span class="dim"> · {t('runs on the server')}</span>}
                    </li>
                  ))}
                </ul>
              </>
            )}
            {p.schedules.length > 0 && <div class="small">{t('Their {n} schedule(s).', { n: p.schedules.length })}</div>}
            {p.groupPrivate > 0 && <div class="small">{t('{n} private session(s) of theirs in group projects or other people’s projects (no one else can see them).', { n: p.groupPrivate })}</div>}
            {p.uncommitted.length > 0 && (
              <div class="warn small">
                {t('These worktrees have uncommitted changes, which are deleted with them (commits stay on their branches):')}
                {worktreeList(p.uncommitted)}
              </div>
            )}
            {p.unchecked.length > 0 && (
              <div class="dim small">
                {t('Couldn’t check these worktrees for uncommitted changes:')}
                {worktreeList(p.unchecked)}
              </div>
            )}
          </div>
          <div class="col gap">
            <b>{t('Kept')}</b>
            <div class="small">
              {p.groupShared > 0
                ? t('{n} shared session(s) in group projects stay for the group as read-only history.', { n: p.groupShared })
                : t('No shared sessions in group projects.')}
            </div>
          </div>
          {(p.projects.length > 0 || p.schedules.length > 0) && (
            <div class="small">
              {t('To keep their projects or schedules, move them to someone else first.')}{' '}
              <button class="btn small" onClick={onTransfer}>
                {t('Move projects & schedules…')}
              </button>
            </div>
          )}
          <label class="field">
            <span class="small">{rich(t('Type {name} to confirm'), { name: <b class="mono">{user.name}</b> })}</span>
            <input class="input mono" value={typed} autocomplete="off" onInput={(e) => setTyped((e.target as HTMLInputElement).value)} />
          </label>
          <div class="modal-actions">
            <button class="btn" onClick={onClose}>
              {t('Cancel')}
            </button>
            <button class="btn danger" disabled={busy || blocked || typed.trim() !== user.name} onClick={del}>
              {busy && <Spinner size={12} />} {t('Delete {name}', { name: user.name })}
            </button>
          </div>
        </div>
      )}
    </Modal>
  )
}

interface TransferResult {
  projects: string[]
  schedules: number
  shared: number
  skipped: { kind: 'project' | 'schedule'; name: string; project: string; why: string }[]
}

/** The key of what is chosen in TransferDialog, until they are moved. */
const moveKey = (u: AdminUser) => `users/${u.id}/move`

/** Hand the user's personal projects and schedules to another user or a group. */
export function TransferDialog({ user, users, onClose, onDone }: { user: AdminUser; users: AdminUser[]; onClose: () => void; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const [res, setRes] = useState<TransferResult | null>(null)
  const others = users.filter((u) => u.id !== user.id && !u.disabled)
  // What is chosen is there again if this was closed by mistake.
  const d = draftOf(moveKey(user), { to: '', schedOwner: '', share: false })
  const group = d.value.to.startsWith('group:') ? groups.value.find((g) => g.id === d.value.to.slice(6)) : undefined
  const members: UserInfo[] = group ? others.filter((u) => group.members[u.id]) : []
  // (Nobody who is gone or disabled by now.)
  const to = group || others.some((u) => `user:${u.id}` === d.value.to) ? d.value.to : ''
  const schedOwner = members.some((u) => u.id === d.value.schedOwner) ? d.value.schedOwner : ''
  const share = !!group && d.value.share
  const go = async () => {
    setBusy(true)
    try {
      setRes(await api<TransferResult>('POST', `/api/admin/users/${user.id}/transfer`, { to, scheduleOwner: schedOwner, shareSessions: share }))
      d.drop()
      onDone()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Move {name}’s projects & schedules', { name: user.name })} onClose={onClose} wide>
      {res ? (
        <div class="col gap">
          <div class="small">
            {t('Moved {projects} project(s) and {schedules} schedule(s).', { projects: res.projects.length, schedules: res.schedules })}
            {res.shared > 0 && ' ' + t('{n} session(s) are now shared with the group.', { n: res.shared })}
          </div>
          {res.skipped.length > 0 && (
            <div class="warn small">
              {t('Not moved:')}
              <ul style={listStyle}>
                {res.skipped.map((x, i) => (
                  <li key={i}>
                    {x.kind === 'project' ? x.name : x.name ? `${x.name} (${x.project})` : t('a schedule in {project}', { project: x.project })} — {ts(x.why)}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <div class="modal-actions">
            <button class="btn primary" onClick={onClose}>
              {t('Done')}
            </button>
          </div>
        </div>
      ) : (
        <div class="col gap">
          <label class="field">
            <span class="field-l">{t('Move to')}</span>
            <select class="select" value={to} onChange={(e) => d.set({ to: (e.target as HTMLSelectElement).value, schedOwner: '', share: false })}>
              <option value="">{t('Choose…')}</option>
              <optgroup label={t('Users')}>
                {others.map((u) => (
                  <option key={u.id} value={`user:${u.id}`}>
                    {u.displayName} ({u.name})
                  </option>
                ))}
              </optgroup>
              {groups.value.length > 0 && (
                <optgroup label={t('Groups')}>
                  {groups.value.map((g) => (
                    <option key={g.id} value={`group:${g.id}`}>
                      {g.name}
                    </option>
                  ))}
                </optgroup>
              )}
            </select>
          </label>
          {group && (
            <>
              <label class="field">
                <span class="field-l">{t('Who gets the schedules')}</span>
                <select class="select" value={schedOwner} onChange={(e) => d.set({ to, schedOwner: (e.target as HTMLSelectElement).value, share })}>
                  <option value="">{t('Choose a member…')}</option>
                  {members.map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.displayName} ({u.name})
                    </option>
                  ))}
                </select>
              </label>
              <Toggle
                checked={share}
                onChange={(v) => d.set({ to, schedOwner, share: v })}
                label={t('Share their sessions in these projects with the group')}
                hint={t('Off: their conversations stay private to them, and are deleted with their account. On: the group can read them; nobody can continue them once they are disabled or deleted.')}
              />
            </>
          )}
          <ul class="small dim" style={listStyle}>
            <li>{t('Projects keep their folders and settings, project secrets included: the new owner can read those. Replace any token of theirs in them.')}</li>
            <li>{t('Projects that run directly on the server can’t go to a group (group projects always run isolated).')}</li>
            <li>{t('Schedules arrive paused, because they would run on the new owner’s agent accounts: the new owner checks them and turns them on.')}</li>
            {!group && <li>{t('Their sessions in these projects stay private to them, and are deleted with their account.')}</li>}
          </ul>
          <div class="modal-actions">
            <button
              class="btn"
              onClick={() => {
                d.drop()
                onClose()
              }}
            >
              {t('Cancel')}
            </button>
            <button class="btn primary" disabled={busy || !to} onClick={go}>
              {busy && <Spinner size={12} />} {t('Move')}
            </button>
          </div>
        </div>
      )}
    </Modal>
  )
}
