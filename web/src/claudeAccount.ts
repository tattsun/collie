// Which of my Claude accounts my agents use where, as the server works it
// out (sandbox/accounts.go, accountsFile.pick), for the pages to say so.

export interface Choices<A extends { id: string }> {
  accounts: A[]
  default: string
  /** By project id. An id that is none of the accounts' is of one deleted since. */
  projects: Record<string, string>
  /** By paddock id, as projects. */
  paddocks: Record<string, string>
}

/** The account, and whose choice it is; none (lost) when the one chosen was deleted. */
export interface Used<A> {
  account?: A
  by: 'project' | 'paddock' | 'default' | 'lost'
}

/** The account used in a paddock ('' the default one), or in one of its projects. */
export function accountIn<A extends { id: string }>(d: Choices<A>, paddock: string, projectId = ''): Used<A> {
  const own = d.projects[projectId] || ''
  const its = (paddock && d.paddocks[paddock]) || ''
  const find = (id: string) => d.accounts.find((a) => a.id === id)
  if (find(own)) return { account: find(own), by: 'project' }
  if (find(its)) return { account: find(its), by: 'paddock' }
  if (own || its) return { by: 'lost' }
  return { account: find(d.default), by: 'default' }
}

/** What deleting an account changes: where Claude Code then waits for me to
 *  choose another (paddocks, and projects in paddocks without a choice),
 *  which projects go back to my default, and which account becomes it. */
export function deleting<A extends { id: string }>(d: Choices<A>, id: string, paddockOf: (projectId: string) => string | undefined) {
  const accounts = d.accounts.filter((a) => a.id !== id)
  const left = { ...d, accounts }
  const mine = Object.keys(d.projects).filter((p) => d.projects[p] === id && paddockOf(p) !== undefined)
  return {
    paddocks: Object.keys(d.paddocks).filter((pd) => d.paddocks[pd] === id),
    waiting: mine.filter((p) => paddockOf(p) && accountIn(left, paddockOf(p)!, p).by === 'lost'),
    back: mine.filter((p) => !paddockOf(p)),
    next: d.default === id ? accounts[0] : undefined,
  }
}
