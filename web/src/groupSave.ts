// Changing a group: who is in it and what they may do there. The server is
// told what each was on this page: with something else there by now, saved on
// another device or by another owner, it changes nothing.
import { effect } from '@preact/signals'
import { api, ApiError } from './api'
import { draftKeys, dropDrafts } from './settingsDrafts'
import type { Saved } from './settingsSave'
import { canCreateGroups, groups, me, stateLoaded, toastError, users } from './store'
import type { GroupInfo } from './types'

export type Role = 'owner' | 'member'

/** The group is mine to manage: I own it, or I am an admin. */
export const groupMine = (g: GroupInfo) => g.myRole === 'owner' || !!me.value?.admin

/** The key of what is typed or chosen for a group. */
export const groupKey = (g: { id: string }, what: string) => `groups/${g.id}/${what}`

// What has no field any more goes with what was typed there: a group that is
// gone, or that I don't manage any more, the role of someone who isn't in it,
// and making one when only admins may.
effect(() => {
  if (!stateLoaded.value) return
  for (const k of draftKeys('groups')) {
    const [, id, what = ''] = k.split('/')
    if (id === 'new') {
      if (what === 'admins' ? !me.value?.admin : !canCreateGroups.value) dropDrafts(k)
      continue
    }
    const g = groups.value.find((x) => x.id === id)
    if (!g || !groupMine(g) || (what.startsWith('role-') && !(what.slice(5) in g.members))) dropDrafts(k)
  }
})

/** What the server says someone is there now ('': not in it), before its news of it comes. */
export function takeRole(id: string, uid: string, role: Role | '') {
  groups.value = groups.value.map((g) => {
    if (g.id !== id) return g
    const { [uid]: _, ...others } = g.members
    return { ...g, members: role ? { ...g.members, [uid]: role } : others, ...(uid === me.value?.id ? { myRole: role } : {}) }
  })
}

/** Makes someone a member or an owner; was: what they were on the page ('': not in it). */
export async function saveRole(g: GroupInfo, uid: string, role: Role, was: Role | ''): Promise<Saved> {
  try {
    await api('POST', `/api/groups/${g.id}/members`, { user: uid, role, was })
    takeRole(g.id, uid, role)
    return 'saved'
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) {
      takeRole(g.id, uid, e.data?.now || '')
      return 'changed'
    }
    toastError(e)
    return 'failed'
  }
}

/** Those who could be added: everyone on the server who isn't in it. */
export const notIn = (g: GroupInfo) => users.value.filter((u) => !(u.id in g.members)).sort((a, b) => a.displayName.localeCompare(b.displayName) || a.name.localeCompare(b.name))
