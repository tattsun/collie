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
  '#/admin/users?at=room-for-all': '#/settings/look?at=room-for-all',
  '#/admin/users?at=server-name': '#/settings/look?at=server-name',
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

/** The address that takes an old one's place, or the same one. */
export function movedTo(hash: string): string {
  const [here, query] = hash.split('?')
  const at = new URLSearchParams(query || '').get('at')
  // (A project's own: the same for each of them.)
  const project = /^#\/p\/([^/]+)$/.exec(here)?.[1]
  const path = project ? '#/p/{project}' : here
  const paddocks = /^#\/account(\/paddocks(?:\/[^/]+)?)$/.exec(here)?.[1]
  if (paddocks) return '#/settings' + paddocks + hash.slice(here.length) // (whatever place on it is asked for)
  const to = (at && MOVED[`${path}?at=${at}`]) || MOVED[path]
  return to ? to.replace('{project}', project || '') : hash
}
