// Settings → Groups: mine, each leading to its own page, making another one,
// and for admins all the others and who may make them. A group's page has who
// is in it, its projects, its plugins, leaving it and deleting it. Its owners
// (and admins) change these; the server decides, and asks for my passkey for
// what lets someone in or out.
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { groupKey, groupMine, notIn, type Role, saveRole, takeRole } from '../groupSave'
import { t, ts } from '../i18n'
import { draftOf, dropDrafts, hasDraft } from '../settingsDrafts'
import { meanwhile, useChosen } from '../settingsSave'
import { canCreateGroups, go, groupById, groups, me, paddocks, projects, sandbox, stateLoaded, toast, toastError, userName, users } from '../store'
import type { GroupInfo, PluginSet } from '../types'
import { IBack, Spinner } from './icons'
import { PluginsEditor } from './Plugins'
import { ChoiceSave, Needs, SaveBar, SettingBlock, SettingFailed, SettingFixed, SettingLink, SettingRow } from './SettingRow'
import { onOffText } from './SettingsTools'
import { Toggle } from './ui'

const roleText = (role: string) => (role === 'owner' ? t('owner') : t('member'))
const membersText = (g: GroupInfo) => {
  const n = Object.keys(g.members).length
  return n === 1 ? t('1 member') : t('{n} members', { n })
}
const projectsOf = (g: GroupInfo) => projects.value.filter((p) => p.ownerGroup === g.id).sort((a, b) => a.name.localeCompare(b.name))
const paddocksOf = (g: GroupInfo) => paddocks.value.filter((pd) => pd.ownerGroup === g.id)
/** A question, and what comes of a yes. */
const ask = (...lines: (string | false)[]) => confirm(lines.filter(Boolean).join('\n\n'))

export function GroupsTopic() {
  const sorted = [...groups.value].sort((a, b) => a.name.localeCompare(b.name))
  const mine = sorted.filter((g) => g.myRole)
  const others = sorted.filter((g) => !g.myRole)
  return (
    <>
      <SettingBlock at="groups" title={t('Your groups')} lead={t('Members of a group share its projects and the sessions started in them (unless made private). Each member’s agents still run with their own accounts.')}>
        {mine.map((g) => (
          <GroupLink key={g.id} g={g} />
        ))}
        {!mine.length && <SettingFixed name={t('You are not in any group yet.')} value="" />}
      </SettingBlock>
      <NewGroup />
      {others.length > 0 && (
        <SettingBlock title={t('Other groups')} lead={t('You aren’t in these, and manage them as an admin. Only their members see their projects.')}>
          {others.map((g) => (
            <GroupLink key={g.id} g={g} />
          ))}
        </SettingBlock>
      )}
      {me.value?.admin && <WhoMakesThem />}
    </>
  )
}

function GroupLink({ g }: { g: GroupInfo }) {
  const n = projectsOf(g).length
  return <SettingLink name={g.name} sub={[membersText(g), g.myRole && (n === 1 ? t('1 project') : t('{n} projects', { n }))].filter(Boolean).join(' · ')} value={g.myRole ? roleText(g.myRole) : undefined} unsaved={hasDraft(`groups/${g.id}`)} href={`#/settings/groups/${g.id}`} />
}

const NEW = 'groups/new/name'

function NewGroup() {
  const [busy, setBusy] = useState(false)
  const d = draftOf(NEW, '')
  if (!canCreateGroups.value)
    return (
      <div class="sb-rows">
        <SettingFixed at="new-group" name={t('New group')} sub={t('On this server, only admins create groups.')} value="" />
      </div>
    )
  const name = d.value.trim().toLowerCase()
  const fits = /^[a-z0-9_-]{1,32}$/.test(name)
  const create = async () => {
    setBusy(true)
    try {
      const g = await api<GroupInfo>('POST', '/api/groups', { name })
      if (!groups.value.some((x) => x.id === g.id)) groups.value = [...groups.value, g]
      dropDrafts(NEW)
      go(`#/settings/groups/${g.id}`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const hint = t('a-z, 0-9, - and _, up to 32. It can’t be changed later.')
  return (
    <div class="sb-rows">
      <SettingRow at="new-group" name={t('New group')} value="" unsaved={d.dirty} open={!groups.value.length}>
        {() => (
          <form
            class="col gap"
            onSubmit={(e) => {
              e.preventDefault()
              if (fits && !busy) void create()
            }}
          >
            <label class="field">
              <span class="field-l">{t('Name')}</span>
              <input class="input mono" value={d.value} placeholder={t('e.g. acme')} autocapitalize="off" autocorrect="off" spellcheck={false} onInput={(e) => d.set((e.target as HTMLInputElement).value)} />
              <span class="field-h">{name && !fits ? <Needs>{hint}</Needs> : hint}</span>
            </label>
            <SaveBar dirty={d.dirty} ready={fits} busy={busy} onDrop={d.drop} label={t('Create')} />
          </form>
        )}
      </SettingRow>
    </div>
  )
}

/** Admins can keep making groups to themselves. */
function WhoMakesThem() {
  const [only, setOnly] = useState<boolean | null>(null)
  const [failed, setFailed] = useState('')
  const load = () =>
    void api<{ adminGroups: boolean }>('GET', '/api/admin/settings')
      .then((v) => {
        setOnly(v.adminGroups)
        setFailed('')
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  useEffect(load, [])
  return (
    <SettingBlock title={t('The whole server')}>
      <SettingRow at="admin-groups" name={t('Only admins can create groups')} value={only === null ? undefined : only ? t('On') : t('Off')} unsaved={hasDraft(ONLY)}>
        {() => (failed ? <SettingFailed onRetry={load}>{failed}</SettingFailed> : only === null ? <Spinner /> : <OnlyAdmins only={only} onSaved={setOnly} />)}
      </SettingRow>
    </SettingBlock>
  )
}

const ONLY = 'groups/new/admins'

function OnlyAdmins({ only, onSaved }: { only: boolean; onSaved: (v: boolean) => void }) {
  const c = useChosen(ONLY, only, {
    less: (v) => v,
    put: async (v) => {
      try {
        await api('PATCH', '/api/admin/settings', { adminGroups: v })
        onSaved(v)
        toast(t('Saved'))
        return 'saved'
      } catch (e) {
        toastError(e)
        return 'failed'
      }
    },
  })
  return (
    <>
      <Toggle checked={c.value} disabled={c.busy} onChange={c.pick} label={t('Only admins can create groups')} />
      <ChoiceSave c={c} now={only ? t('On') : t('Off')} />
      <p class="dim small">{t('A group’s owners can add anyone to it. Its plugins and its projects’ repository hooks run in every member’s containers with that member’s accounts and tokens, so make only people you trust owners.')}</p>
    </>
  )
}

// ---------------------------------------------------------------- a group's page

/** A group's page beside the topics, or on a phone in their place. */
export function GroupIn({ id, onBack }: { id: string; onBack: () => void }) {
  const g = groupById.value.get(id)
  return (
    <>
      <div class="page-head">
        <button class="icon-btn back" onClick={onBack} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{g?.name || t('Group')}</h1>
      </div>
      <p class="dim set-lead">{g ? [membersText(g), g.myRole === 'owner' ? t('you are an owner') : g.myRole ? t('you are a member') : t('you manage it as an admin')].join(' · ') : stateLoaded.value ? t('No such group (any more).') : ''}</p>
      {g && (
        <div class="sb-page">
          <GroupPageOf key={g.id} g={g} />
        </div>
      )}
    </>
  )
}

export function GroupPageOf({ g }: { g: GroupInfo }) {
  const mine = groupMine(g)
  const list = projectsOf(g)
  return (
    <>
      <Members g={g} mine={mine} />

      <SettingBlock at="projects" title={t('Projects')}>
        {!g.myRole && <SettingFixed name={t('Only its members see them.')} value="" />}
        {g.myRole && !list.length && <SettingFixed name={t('No group projects yet.')} value="" />}
        {list.map((p) => (
          <SettingLink key={p.id} name={p.name} href={`#/p/${p.id}`} />
        ))}
        {g.myRole && <SettingLink name={t('New group project')} href={`#/projects?new=1&group=${g.id}`} />}
      </SettingBlock>

      {sandbox.value.available && <Plugins g={g} />}

      <div class="sb-rows">
        {g.myRole && <Leave g={g} />}
        {mine && <Delete g={g} projects={list.length} />}
      </div>
    </>
  )
}

/** Me first, then by name: a role that is changed moves nobody. */
function Members({ g, mine }: { g: GroupInfo; mine: boolean }) {
  const my = me.value?.id
  const name = (uid: string) => userName(uid)
  const all = (Object.entries(g.members) as [string, Role][]).sort(([a], [b]) => Number(b === my) - Number(a === my) || name(a).localeCompare(name(b)) || a.localeCompare(b))
  const owners = all.filter(([, role]) => role === 'owner').length
  return (
    <SettingBlock at="members" title={t('Members')} lead={t('Owners manage the group: its members, plugins, projects and paddocks.')}>
      {all.map(([uid, role]) => {
        const sub = [uid === my && t('you'), users.value.find((u) => u.id === uid)?.name].filter(Boolean).join(' · ')
        return mine ? (
          <SettingRow key={uid} name={name(uid)} sub={sub} value={roleText(role)} unsaved={hasDraft(groupKey(g, 'role-' + uid))}>
            {() => <Member g={g} uid={uid} role={role} last={role === 'owner' && owners === 1} />}
          </SettingRow>
        ) : (
          <SettingFixed key={uid} name={name(uid)} sub={sub} value={roleText(role)} />
        )
      })}
      {mine && <AddMember g={g} />}
    </SettingBlock>
  )
}

function Member({ g, uid, role, last }: { g: GroupInfo; uid: string; role: Role; last: boolean }) {
  const self = uid === me.value?.id
  const user = userName(uid)
  const [busy, setBusy] = useState(false)
  const c = useChosen<Role>(groupKey(g, 'role-' + uid), role, {
    less: (v) => v === 'member',
    // (An admin can take it back.)
    ask: (v) => (self && v === 'member' && !me.value?.admin ? t('Stop being an owner of {group}?\n\nOnly another owner, or an admin, can make you one again.', { group: g.name }) : undefined),
    put: async (v, was) => {
      const came = await saveRole(g, uid, v, was)
      if (came === 'saved') toast(v === 'owner' ? t('{user} is an owner of {group} now', { user, group: g.name }) : t('{user} is a member of {group} now', { user, group: g.name }))
      return came
    },
  })
  const remove = async () => {
    // (An admin who isn't in it doesn't see whether it has paddocks.)
    const homes = (!g.myRole || paddocksOf(g).length > 0) && t('The Homes they have in its paddocks are kept for the admins.')
    if (!ask(t('Remove {user} from {group}?', { user, group: g.name }), t('Their agents in its projects are stopped at once.'), homes)) return
    setBusy(true)
    try {
      await api('DELETE', `/api/groups/${g.id}/members/${uid}`)
      toast(t('{user} is out of {group}', { user, group: g.name }))
      takeRole(g.id, uid, '')
    } catch (e) {
      toastError(e)
      setBusy(false)
    }
  }
  return (
    <>
      <select class="select" value={c.value} aria-label={t('Role of {user}', { user })} disabled={last || c.busy || busy} onChange={(e) => c.pick((e.target as HTMLSelectElement).value as Role)}>
        <option value="member">{t('member')}</option>
        <option value="owner">{t('owner')}</option>
      </select>
      {c.waits && c.value === 'owner' && <p class="dim small">{t('An owner decides what runs in every member’s containers, with that member’s accounts and tokens: make only people you trust owners.')}</p>}
      <ChoiceSave c={c} now={roleText(role)} />
      {last && <p class="dim small">{t('The only owner. A group needs one: make someone else an owner first.')}</p>}
      {!self && (
        <div class="sr-way">
          <button type="button" class="btn small danger" disabled={last || busy || c.busy} onClick={() => void remove()}>
            {busy && <Spinner size={12} />} {t('Remove from the group')}
          </button>
        </div>
      )}
    </>
  )
}

function AddMember({ g }: { g: GroupInfo }) {
  const [busy, setBusy] = useState(false)
  const there = notIn(g)
  const d = draftOf(groupKey(g, 'add'), '')
  // (In it by now, or gone from the server: there is nobody left to add.)
  const uid = there.some((u) => u.id === d.value) ? d.value : ''
  useEffect(() => void (d.dirty && !uid && d.drop()), [uid])
  const add = async () => {
    setBusy(true)
    const came = await saveRole(g, uid, 'member', '')
    setBusy(false)
    if (came === 'changed') meanwhile()
    if (came === 'saved') toast(t('{user} is a member of {group} now', { user: userName(uid), group: g.name }))
    if (came !== 'failed') d.drop()
  }
  return (
    <SettingRow name={t('Add a member')} value="" unsaved={!!uid}>
      {() => (
        <form
          class="col gap"
          onSubmit={(e) => {
            e.preventDefault()
            if (uid && !busy) void add()
          }}
        >
          {there.length > 0 ? (
            <select class="select" value={uid} aria-label={t('Add a member')} disabled={busy} onChange={(e) => d.set((e.target as HTMLSelectElement).value)}>
              <option value="">{t('Choose someone…')}</option>
              {there.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.displayName} ({u.name})
                </option>
              ))}
            </select>
          ) : (
            <p>{t('Everyone on this server is in it.')}</p>
          )}
          <p class="dim small">
            {me.value?.admin ? (
              <>
                {t('Someone who isn’t on this server yet joins with an invitation, which can put them into the group.')} <a href="#/settings/users?at=invite">{t('Invite someone')}</a>
              </>
            ) : (
              t('Someone who isn’t on this server yet joins with an invitation from an admin, which can put them into the group.')
            )}
          </p>
          {there.length > 0 && <SaveBar dirty={!!uid} busy={busy} onDrop={d.drop} label={t('Add')} />}
        </form>
      )}
    </SettingRow>
  )
}

/** Which there are is asked for once, for what the row says; its editor asks again as it is opened. */
function Plugins({ g }: { g: GroupInfo }) {
  const [set, setSet] = useState<PluginSet | null>(null)
  const url = `/api/groups/${g.id}/plugins`
  const load = () => void api<{ plugins: PluginSet }>('GET', url).then((r) => setSet(r.plugins)).catch(() => {})
  useEffect(load, [])
  const on = Object.values(set?.enabledPlugins || {})
  return (
    <div class="sb-rows">
      <SettingRow at="plugins" name={t('Plugins')} sub={t('For every member’s Claude Code in the group’s projects')} value={set ? onOffText(on.filter(Boolean).length, on.filter((x) => !x).length) : undefined} unsaved={hasDraft(groupKey(g, 'plugins'))}>
        {() => <PluginsEditor url={url} draft={groupKey(g, 'plugins')} was readOnlyNote={t('Group owners can change these.')} onSaved={load} />}
      </SettingRow>
    </div>
  )
}

function Leave({ g }: { g: GroupInfo }) {
  const name = t('Leave the group')
  const all = Object.values(g.members)
  if (g.myRole === 'owner' && all.filter((r) => r === 'owner').length === 1)
    return <SettingFixed at="leave" name={name} sub={all.length === 1 ? t('You are the only one in it: delete it instead') : t('You are its only owner: make someone else an owner first')} value="" />
  const leave = async () => {
    const homes = paddocksOf(g).length > 0 && t('The Homes you have in its paddocks are kept for the admins. You don’t get them back by joining again.')
    if (!ask(t('Leave {group}?', { group: g.name }), t('Your agents in its projects are stopped at once.'), homes)) return
    try {
      await api('DELETE', `/api/groups/${g.id}/members/${me.value?.id}`)
      toast(t('You left {group}', { group: g.name }))
      go('#/settings/groups', { replace: true })
      if (me.value?.admin) takeRole(g.id, me.value.id, '')
      else groups.value = groups.value.filter((x) => x.id !== g.id)
    } catch (e) {
      toastError(e)
    }
  }
  return <SettingLink at="leave" danger name={name} sub={t('You no longer see its projects and sessions')} onClick={() => void leave()} />
}

function Delete({ g, projects: n }: { g: GroupInfo; projects: number }) {
  const name = t('Delete the group')
  if (n > 0) return <SettingFixed at="delete" name={name} sub={t('Delete or move its projects first')} value="" />
  const its = paddocksOf(g).map((pd) => pd.name)
  // (An admin who isn't in it doesn't see whether it has any.)
  const more = its.length ? t('Its paddocks are deleted with it ({names}), and every member’s Home in them: conversations, workspace and memory.', { names: its.join(', ') }) : g.myRole ? '' : t('The paddocks it has are deleted with it, and every member’s Home in them: conversations, workspace and memory.')
  const remove = async () => {
    if (!ask(t('Delete the group {name}?', { name: g.name }), more)) return
    try {
      await api('DELETE', `/api/groups/${g.id}`)
      toast(t('Group {name} deleted', { name: g.name }))
      go('#/settings/groups', { replace: true })
      groups.value = groups.value.filter((x) => x.id !== g.id)
    } catch (e) {
      toastError(e)
    }
  }
  return <SettingLink at="delete" danger name={name} sub={its.length ? t('With its paddocks, and every member’s Home in them') : g.myRole ? undefined : t('With any paddocks it has, and every member’s Home in them')} onClick={() => void remove()} />
}
