// Settings → Users, the admins': the recovery links that wait for my word,
// everyone who has an account here, inviting someone, the invitations that
// aren't used yet, and the Homes kept of those who left a group. The server
// decides, and asks for my passkey for what lets someone in or out.
import { effect } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { draftKeys, draftOf, dropDrafts, hasDraft } from '../settingsDrafts'
import { useChosen } from '../settingsSave'
import { fullName, groups, me, recoveriesForMe, security, stateLoaded, toast, toastError, userById, users } from '../store'
import type { PendingRecovery } from '../types'
import { Ago, Until } from './Ago'
import { HeldHomes } from './HeldHomes'
import { Spinner } from './icons'
import { LinkBox } from './LinkBox'
import { type AdminUser, DeleteUserDialog, TransferDialog } from './Offboarding'
import { ChoiceSave, Needs, SaveBar, SettingAct, SettingBlock, SettingFailed, SettingRow, SettingWay } from './SettingRow'
import { Segmented } from './ui'

type Role = 'member' | 'owner'
interface Person extends AdminUser {
  passkeys: number
  createdAt: number
  lastSeen?: number
}
interface Invite {
  hash: string
  admin?: boolean
  /** Not an invitation: a link that adds a passkey to this one's account. */
  userId?: string
  note?: string
  groups?: Record<string, Role>
  expiresAt: number
}
interface People {
  users: Person[]
  invites: Invite[]
}

const INVITE = 'users/invite'
const roleKey = (u: AdminUser) => `users/${u.id}/role`

// (Not an admin any more: nothing of this is theirs to send.)
effect(() => {
  if (stateLoaded.value && !me.value?.admin && hasDraft('users')) dropDrafts('users')
})

export function UsersTopic() {
  const [all, setAll] = useState<People | null>(null)
  const [failed, setFailed] = useState('')
  const load = () =>
    api<People>('GET', '/api/admin/users')
      .then((d) => {
        setAll(d)
        setFailed('')
        // (What was chosen for someone who is gone is nobody's any more.)
        for (const k of draftKeys('users')) if (k !== INVITE && !d.users.some((u) => k.startsWith(`users/${u.id}/`))) dropDrafts(k)
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  // (Again when somebody came, went or was let back in meanwhile.)
  useEffect(() => void load(), [users.value, security.value.recoveries])
  return (
    <>
      <Recoveries />
      {failed && <SettingFailed onRetry={load}>{failed}</SettingFailed>}
      {all ? (
        <>
          <Everyone list={all.users} load={load} />
          <Invitations all={all} load={load} />
          <HeldHomes names={Object.fromEntries(all.users.map((u) => [u.id, u.displayName || u.name]))} />
        </>
      ) : (
        !failed && <Spinner />
      )}
    </>
  )
}

// ---- recovery links another admin asks for

/** Those I approve or decline, first of all, and those for my own account.
 *  What I asked for myself is on the row of the person it is for. */
function Recoveries() {
  // The one I approved: I get the link.
  const [made, setMade] = useState<{ user: string; url: string } | null>(null)
  const list = (security.value.recoveries || []).filter((x) => x.requestedBy !== me.value?.id)
  if (!list.length && !made) return null
  return (
    <SettingBlock at="recoveries" title={t('Recovery links waiting for approval')} lead={t('A recovery link lets whoever opens it sign in as that person. Approve only if they asked for it, for example by phone.')}>
      {made && (
        <SettingRow name={t('The link for {user}', { user: made.user })} value="" open>
          {() => <LinkBox url={made.url} onClose={() => setMade(null)} />}
        </SettingRow>
      )}
      {list.map((x) => (
        <Recovery key={x.id} x={x} onMade={(url) => setMade({ user: fullName(x.user, x.userName), url })} />
      ))}
    </SettingBlock>
  )
}

const called = (id: string, name: string) => userById.value.get(id)?.displayName || name

function Recovery({ x, onMade }: { x: PendingRecovery; onMade: (url: string) => void }) {
  const [busy, setBusy] = useState('')
  const mine = !recoveriesForMe.value.some((y) => y.id === x.id)
  const answer = async (how: 'approve' | 'decline') => {
    setBusy(how)
    try {
      if (how === 'approve') onMade((await api<{ url: string }>('POST', `/api/admin/recoveries/${x.id}/approve`)).url)
      else {
        await api('DELETE', `/api/admin/recoveries/${x.id}`)
        toast(t('Declined'))
      }
      security.value = { ...security.value, recoveries: security.value.recoveries?.filter((y) => y.id !== x.id) }
    } catch (e) {
      toastError(e)
      setBusy('')
    }
  }
  return (
    <SettingRow
      name={called(x.user, x.userName)}
      sub={<Ago at={x.createdAt} says={(time) => [x.userName, t('asked for by {who}', { who: called(x.requestedBy, x.requestedByName) }), time].join(' · ')} />}
      value={<Needs>{mine ? t('for your account') : t('waits for you')}</Needs>}
      open
    >
      {() => (
        <>
          {!mine && <SettingWay primary busy={busy === 'approve'} disabled={!!busy} label={t('Approve')} hint={t('You get the link, to hand to them. It works once, for 30 minutes.')} onClick={() => void answer('approve')} />}
          <SettingWay busy={busy === 'decline'} disabled={!!busy} label={t('Decline')} hint={mine ? t('It lets whoever opens it sign in as you. Only another admin can approve it: decline it if you didn’t ask for it.') : t('No link is made.')} onClick={() => void answer('decline')} />
        </>
      )}
    </SettingRow>
  )
}

// ---- everyone

/** Me first, then by name: nothing that is changed here moves anyone. */
function Everyone({ list, load }: { list: Person[]; load: () => Promise<void> }) {
  const my = me.value?.id
  const [leaving, setLeaving] = useState('')
  const [moving, setMoving] = useState('')
  const one = (id: string) => list.find((u) => u.id === id)
  const gone = one(leaving)
  const mover = one(moving)
  const sorted = [...list].sort((a, b) => Number(b.id === my) - Number(a.id === my) || a.displayName.localeCompare(b.displayName) || a.name.localeCompare(b.name))
  return (
    <SettingBlock at="users" title={t('Users')}>
      {sorted.map((u) => (
        <PersonRow key={u.id} u={u} last={!!u.admin && !u.disabled && !list.some((x) => x.id !== u.id && x.admin && !x.disabled)} load={load} onMove={() => setMoving(u.id)} onDelete={() => setLeaving(u.id)} />
      ))}
      {gone && (
        <DeleteUserDialog
          user={gone}
          onClose={() => setLeaving('')}
          onDone={() => {
            setLeaving('')
            toast(t('Deleted'))
            void load()
          }}
          onDisable={() => {
            setLeaving('')
            void disable(gone, true).then(load)
          }}
          onTransfer={() => {
            setLeaving('')
            setMoving(gone.id)
          }}
        />
      )}
      {mover && <TransferDialog key={mover.id} user={mover} users={list} onClose={() => setMoving('')} onDone={() => void load()} />}
    </SettingBlock>
  )
}

const disable = (u: AdminUser, disabled: boolean) =>
  api('PATCH', `/api/admin/users/${u.id}`, { disabled })
    .then(() => toast(disabled ? t('{user} is disabled', { user: u.displayName }) : t('{user} can sign in again', { user: u.displayName })))
    .catch(toastError)

function PersonRow({ u, last, load, onMove, onDelete }: { u: Person; last: boolean; load: () => Promise<void>; onMove: () => void; onDelete: () => void }) {
  const self = u.id === me.value?.id
  const asked = security.value.recoveries?.find((x) => x.user === u.id && x.requestedBy === me.value?.id)
  const sub = (
    <>
      {[self && t('you'), u.name, u.passkeys === 1 ? t('1 passkey') : t('{n} passkeys', { n: u.passkeys })].filter(Boolean).join(' · ')}
      {!!u.lastSeen && (
        <span class="sr-line">
          <Ago at={u.lastSeen} says={(time) => t('seen {time}', { time })} />
        </span>
      )}
      {asked && <span class="sr-line">{t('The recovery link waits for another admin.')}</span>}
    </>
  )
  return (
    <SettingRow name={u.displayName} sub={sub} value={[u.admin ? t('admin') : t('member'), u.disabled && t('disabled')].filter(Boolean).join(' · ')} unsaved={hasDraft(`users/${u.id}`)}>
      {() => <PersonIn u={u} self={self} last={last} asked={asked} load={load} onMove={onMove} onDelete={onDelete} />}
    </SettingRow>
  )
}

function PersonIn({ u, self, last, asked, load, onMove, onDelete }: { u: Person; self: boolean; last: boolean; asked?: PendingRecovery; load: () => Promise<void>; onMove: () => void; onDelete: () => void }) {
  const user = u.displayName
  const [busy, setBusy] = useState(false)
  const c = useChosen<boolean>(roleKey(u), !!u.admin, {
    less: (v) => !v,
    ask: (v) => (self && !v ? t('Stop being an admin?') + '\n\n' + t('Only another admin can make you one again.') : undefined),
    put: async (admin) => {
      try {
        await api('PATCH', `/api/admin/users/${u.id}`, { admin })
        toast(admin ? t('{user} is an admin now', { user }) : t('{user} is no longer an admin', { user }))
        await load()
        return 'saved'
      } catch (e) {
        toastError(e)
        return 'failed'
      }
    },
  })
  const off = async () => {
    const more = self
      ? t('You are signed out everywhere, your agents and terminals are stopped at once, and your GitHub connections end. Only another admin can enable you again.')
      : t('They are signed out everywhere, their agents and terminals are stopped at once, and their GitHub connections end. Nothing else of theirs is deleted.')
    if (!u.disabled && !confirm((self ? t('Disable your own account?') : t('Disable {user}?', { user })) + '\n\n' + more)) return
    setBusy(true)
    await disable(u, !u.disabled)
    await load()
    setBusy(false)
  }
  const none = busy || c.busy
  return (
    <>
      <select class="select" value={c.value ? 'admin' : 'member'} aria-label={t('Role of {user}', { user })} disabled={last || none} onChange={(e) => c.pick((e.target as HTMLSelectElement).value === 'admin')}>
        <option value="member">{t('member')}</option>
        <option value="admin">{t('admin')}</option>
      </select>
      {c.waits && c.value && <p class="dim small">{t('Admins manage users, containers and settings for everyone.')}</p>}
      <ChoiceSave c={c} now={u.admin ? t('admin') : t('member')} />
      {last && <p class="dim small">{t('The only admin. The server needs one: make someone else an admin first.')}</p>}
      {!self && <RecoveryLink u={u} asked={asked} disabled={none} load={load} />}
      <SettingWay
        busy={busy}
        disabled={last || none}
        label={u.disabled ? t('Enable') : t('Disable')}
        hint={
          u.disabled
            ? t('They can sign in again, with the passkeys they have.')
            : self
              ? t('You are signed out everywhere, until another admin enables you again.')
              : t('They can’t sign in, and their agents stop. What they made is kept.')
        }
        onClick={() => void off()}
      />
      {!self && u.disabled && <p class="dim small">{t('If they left: replace any token of theirs in project secrets and environment variables, move their projects and schedules, then delete them.')}</p>}
      {!self && <SettingWay disabled={none} label={t('Move projects & schedules…')} hint={t('To another user or a group. What isn’t moved is deleted with them.')} onClick={onMove} />}
      {!self && <SettingWay danger disabled={none} label={t('Delete…')} hint={t('You see first what is deleted and what is kept.')} onClick={onDelete} />}
    </>
  )
}

/** For someone who lost their passkeys. It is another admin's to approve,
 *  where there is one: they get the link then. */
function RecoveryLink({ u, asked, disabled, load }: { u: Person; asked?: PendingRecovery; disabled: boolean; load: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const [link, setLink] = useState('')
  const [names, setNames] = useState('')
  // (A few are only made on the server: with what command stays there to be copied.)
  const [refused, setRefused] = useState('')
  const run = async (f: () => Promise<unknown>) => {
    setBusy(true)
    setRefused('')
    try {
      await f()
      await load()
    } catch (e) {
      if (e instanceof ApiError && e.status === 403 && !e.data?.reauth) setRefused(ts(e.message))
      else toastError(e)
    }
    setBusy(false)
  }
  const make = () => {
    if (!confirm(t('Make a link that adds a passkey to {name}’s account? Whoever opens it can sign in as them. They are told about it.', { name: fullName(u.id, u.name) }))) return
    void run(async () => {
      const r = await api<{ url?: string; approvers?: string[] }>('POST', `/api/admin/users/${u.id}/link`)
      if (r.url) return setLink(r.url)
      setNames((r.approvers || []).join(', '))
      toast(t('Another admin has to approve it: {names}. The one who approves gets the link.', { names: (r.approvers || []).join(', ') }))
    })
  }
  if (link) return <LinkBox url={link} onClose={() => setLink('')} />
  if (asked)
    return (
      <SettingWay
        busy={busy}
        disabled={busy || disabled}
        label={t('Withdraw the recovery link')}
        hint={names ? t('Another admin has to approve it: {names}. The one who approves gets the link.', { names }) : t('Another admin has to approve it, and gets the link.')}
        onClick={() => void run(() => api('DELETE', `/api/admin/recoveries/${asked.id}`))}
      />
    )
  return (
    <>
      <SettingWay busy={busy} disabled={busy || disabled} label={t('Make a recovery link')} hint={t('For someone who lost their passkeys: it adds one to their account.')} onClick={make} />
      {refused && (
        <p class="warn small" role="alert">
          {refused}
        </p>
      )}
    </>
  )
}

// ---- letting someone in

function Invitations({ all, load }: { all: People; load: () => Promise<void> }) {
  const [busy, setBusy] = useState('')
  const revoke = async (i: Invite) => {
    setBusy(i.hash)
    try {
      await api('DELETE', `/api/admin/invites/${i.hash}`)
      toast(t('Revoked'))
    } catch (e) {
      toastError(e)
    }
    await load()
    setBusy('')
  }
  const open = (i: Invite) => {
    const whose = i.userId && all.users.find((u) => u.id === i.userId)
    const kind = i.userId ? t('Device / recovery link') : i.admin ? t('Admin invite') : t('Member invite')
    const into = Object.entries(i.groups || {}).map(([g, r]) => (groups.value.find((x) => x.id === g)?.name || '?') + (r === 'owner' ? ` (${t('owner')})` : ''))
    const name = (whose && whose.displayName) || (!i.userId && i.note) || kind
    return (
      <SettingAct
        key={i.hash}
        name={name}
        sub={<Until at={i.expiresAt} says={(time) => [name !== kind && kind, into.length > 0 && t('joins {groups}', { groups: into.join(', ') }), t('expires in {time}', { time })].filter(Boolean).join(' · ')} />}
        label={t('Revoke')}
        of={name}
        busy={busy === i.hash}
        disabled={!!busy}
        onClick={() => void revoke(i)}
      />
    )
  }
  return (
    <SettingBlock title={t('Invitations')}>
      <InviteSomeone load={load} />
      <SettingRow at="open-invites" name={t('Open invitations & links')} sub={t('Not used yet: revoke them here')} value={all.invites.length || t('None')}>
        {() => (all.invites.length ? <div class="sb-rows">{all.invites.map(open)}</div> : <p class="dim small">{t('An invitation that isn’t used yet is here until it expires, after 7 days. A link for a device or for recovery works for 30 minutes.')}</p>)}
      </SettingRow>
    </SettingBlock>
  )
}

interface Asked {
  note: string
  admin: boolean
  groups: Record<string, Role>
}

function InviteSomeone({ load }: { load: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  const [link, setLink] = useState('')
  const d = draftOf<Asked>(INVITE, { note: '', admin: false, groups: {} })
  const { note, admin } = d.value
  // (Not into one that is gone by now.)
  const into = Object.fromEntries(Object.entries(d.value.groups).filter(([id]) => groups.value.some((g) => g.id === id)))
  const pick = (id: string, role: string) => {
    const { [id]: _, ...others } = into
    d.set({ note, admin, groups: role ? { ...others, [id]: role as Role } : others })
  }
  const create = async () => {
    setBusy(true)
    try {
      setLink((await api<{ url: string }>('POST', '/api/admin/invites', { admin, note: note.trim(), groups: into })).url)
      d.drop()
      await load()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <SettingRow at="invite" name={t('Invite someone')} sub={t('A link to join this server, and maybe a group')} value="" unsaved={d.dirty}>
      {() =>
        link ? (
          <LinkBox url={link} onClose={() => setLink('')} />
        ) : (
          <form
            class="col gap"
            onSubmit={(e) => {
              e.preventDefault()
              if (!busy) void create()
            }}
          >
            <label class="field">
              <span class="field-l">{t('Who is it for? (note)')}</span>
              <input class="input" value={note} placeholder={t('e.g. Hanako (design)')} onInput={(e) => d.set({ note: (e.target as HTMLInputElement).value, admin, groups: into })} />
            </label>
            <div class="field">
              <span class="field-l">{t('Role')}</span>
              <Segmented<'member' | 'admin'>
                label={t('Role')}
                value={admin ? 'admin' : 'member'}
                onChange={(v) => d.set({ note, admin: v === 'admin', groups: into })}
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
                  {[...groups.value]
                    .sort((a, b) => a.name.localeCompare(b.name))
                    .map((g) => (
                      <label key={g.id} class="row gap invite-group">
                        <span class="grow">{g.name}</span>
                        <select class="select" value={into[g.id] || ''} onChange={(e) => pick(g.id, (e.target as HTMLSelectElement).value)}>
                          <option value="">{t('Not a member')}</option>
                          <option value="member">{t('member')}</option>
                          <option value="owner">{t('owner')}</option>
                        </select>
                      </label>
                    ))}
                </div>
                <span class="field-h">{t('They join these groups when they accept the invitation, so their team’s projects are there from the start.')}</span>
              </div>
            )}
            <SaveBar dirty={d.dirty} asIs busy={busy} onDrop={d.drop} label={t('Create invitation link')} />
          </form>
        )
      }
    </SettingRow>
  )
}
