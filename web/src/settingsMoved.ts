// Where settings used to be. Their old addresses are in messages, bookmarks,
// notifications and other people's notes, so they go on working: store.ts
// opens the new address in place of the old one.
//
// scripts/settings-check.mjs has every address a setting ever had
// (testdata/settings-addresses.json) and fails when one leads elsewhere.

/** From a screen and the place on it (?at=) to where that is now; from a
 *  screen alone when all of it has moved, whatever place on it is asked for.
 *  {project}: any one's. */
const MOVED: Record<string, string> = {
  '#/account?at=theme': '#/settings/look?at=theme',
  '#/account?at=language': '#/settings/look?at=language',
  '#/account?at=display-name': '#/settings/look?at=display-name',
  '#/account?at=room': '#/settings/look?at=room',
  '#/account?at=passkeys': '#/settings/devices?at=passkeys',
  '#/account?at=devices': '#/settings/devices?at=devices',
  '#/account?at=add-device': '#/settings/devices?at=add-device',
  '#/account?at=recent-changes': '#/settings/devices?at=recent-changes',
  '#/account?at=sign-out': '#/settings/devices?at=sign-out',
  '#/account?at=notifications': '#/settings/notifications?at=notifications',
  '#/account?at=comment-notifications': '#/settings/notifications?at=comment-notifications',
  '#/account?at=bedtime': '#/settings/notifications?at=bedtime',
  '#/account': '#/settings',
  '#/account/activity': '#/settings/log?at=my-activity',
  '#/admin/activity': '#/settings/log?at=activity',
  '#/admin/users?at=room-for-all': '#/settings/look?at=room-for-all',
  '#/admin/users?at=server-name': '#/settings/look?at=server-name',
  '#/admin/users?at=admin-groups': '#/settings/groups?at=admin-groups',
  '#/account/profile': '#/settings/tools?at=my-skills',
  '#/account/plugins': '#/settings/tools?at=my-plugins',
  '#/admin/profile': '#/settings/tools?at=global-skills',
  '#/admin/plugins': '#/settings/tools?at=global-plugins',
  '#/account/agents?at=env': '#/settings/env?at=my-env',
  '#/admin/env': '#/settings/env?at=global-env',
  '#/account/agents?at=github': '#/settings/github?at=github',
  '#/account/agents?at=new-sessions': '#/settings/behavior?at=new-sessions',
  '#/account/agents?at=instructions': '#/settings/behavior?at=instructions',
  '#/account/agents?at=home-answers': '#/settings/behavior?at=home-answers',
  '#/account/agents?at=claude': '#/settings/accounts?at=claude',
  '#/account/agents?at=codex': '#/settings/accounts?at=codex',
  '#/account/agents?at=antigravity': '#/settings/accounts?at=antigravity',
  '#/account/agents?at=opencode': '#/settings/accounts?at=opencode',
  '#/account/agents?at=desktop-sign-ins': '#/settings/accounts?at=desktop-sign-ins',
  '#/account/agents?at=auto-continue': '#/settings/accounts?at=auto-continue',
  '#/account/agents': '#/settings/accounts',
  '#/admin/github': '#/settings/github?at=github-app',
  '#/p/{project}?at=remove-project': '#/p/{project}/settings?at=remove-project',
}

/** Admin's tabs, each to the topic it is, and the place on it to begin with. */
const ADMIN = new Map<string, [string, string?]>([
  ['users', ['users']],
  ['containers', ['resources', 'containers']],
  ['storage', ['resources', 'disks']],
  ['metrics', ['resources', 'metrics']],
  ['updates', ['updates']],
])

function ofAdmin(tab: string, at: string | null, query: string): string {
  if (!tab) return '#/settings'
  const own = (at && MOVED[`#/admin/${tab}?at=${at}`]) || MOVED[`#/admin/${tab}`]
  if (own) return own
  // (One of another build's: modules.ts. Its topic, if it has one, is found from there.)
  const [topic, first] = ADMIN.get(tab) || [tab, 'added-' + tab]
  return `#/settings/${topic}` + (at ? query : first ? `?at=${first}` : '')
}

/** The address that takes an old one's place, or the same one. */
export function movedTo(hash: string): string {
  const [here, query] = hash.split('?')
  const at = new URLSearchParams(query || '').get('at')
  // (A project's own: the same for each of them.)
  const project = /^#\/p\/([^/]+)$/.exec(here)?.[1]
  const path = project ? '#/p/{project}' : here
  // (All of the paddocks' and the groups' screens, whatever place on them is asked for.)
  const list = /^#(?:\/account(\/paddocks(?:\/[^/]+)?)|(\/groups(?:\/[^/]+)?))\/?$/.exec(here)
  if (list) return '#/settings' + (list[1] || list[2]) + hash.slice(here.length)
  const tab = /^#\/admin(?:\/([\w-]*))?\/?$/.exec(here)
  if (tab) return ofAdmin(tab[1] || '', at, hash.slice(here.length))
  // (Nothing is left of that screen, whatever was on it.)
  const to = (at && MOVED[`${path}?at=${at}`]) || MOVED[path] || (here.startsWith('#/account/') ? '#/settings' : '')
  return to ? to.replace('{project}', project || '') : hash
}
