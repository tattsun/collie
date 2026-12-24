// The sessions on a project's page (Home's conversations, on a Home's):
// the archived ones are out of the list, and come below it when asked for.
// No imports but types: scripts/archived-check.mjs loads it on its own.
import type { Session } from './types'

export interface ProjectSessions {
  /** those not archived, latest first */
  active: Session[]
  /** the archived ones, latest first; empty while they are hidden */
  archived: Session[]
  /** how many are archived, shown or not */
  archivedCount: number
}

/** The project's sessions among all, as its page lists them. */
export function projectSessions(all: Session[], projectId: string, showArchived: boolean): ProjectSessions {
  const own = all.filter((s) => s.projectId === projectId).sort((a, b) => b.updatedAt - a.updatedAt)
  const archived = own.filter((s) => s.archived)
  return { active: own.filter((s) => !s.archived), archived: showArchived ? archived : [], archivedCount: archived.length }
}

/** The set with id in it if it wasn't, and without it if it was. */
export function toggled(ids: ReadonlySet<string>, id: string): ReadonlySet<string> {
  const next = new Set(ids)
  if (!next.delete(id)) next.add(id)
  return next
}
