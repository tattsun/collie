// Where settings used to be. Their old addresses are in messages, bookmarks,
// notifications and other people's notes, so they go on working: store.ts
// opens the new address in place of the old one.
//
// scripts/settings-check.mjs has every address a setting ever had
// (testdata/settings-addresses.json) and fails when one leads elsewhere.

/** From a screen and the place on it (?at=) to where that is now. */
const MOVED: Record<string, string> = {
  '#/account?at=theme': '#/settings/look?at=theme',
  '#/account?at=language': '#/settings/look?at=language',
  '#/account?at=display-name': '#/settings/look?at=display-name',
  '#/account?at=room': '#/settings/look?at=room',
  '#/admin/users?at=room-for-all': '#/settings/look?at=room-for-all',
  '#/admin/users?at=server-name': '#/settings/look?at=server-name',
}

/** The address that takes an old one's place, or the same one. */
export function movedTo(hash: string): string {
  const [path, query] = hash.split('?')
  const at = new URLSearchParams(query || '').get('at')
  return (at && MOVED[`${path}?at=${at}`]) || hash
}
