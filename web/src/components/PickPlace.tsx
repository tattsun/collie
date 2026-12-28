// Which project, paddock or group a setting is opened for: the one I come
// from, and choosing another.
import { computed } from '@preact/signals'
import { useMemo, useState } from 'preact/hooks'
import { rank, type Match } from '../fuzzy'
import { t } from '../i18n'
import { issueById, lookedAt, paddockById, projectById, sessionById } from '../store'
import type { Project } from '../types'
import { Finder, type FinderRow } from './Finder'
import { projectGroups } from './NewSession'
import { PaddockMark } from './Paddocks'
import { Highlighted } from './ProjectPicker'

export type Kind = 'project' | 'paddock' | 'group'
export interface Place {
  id: string
  name: string
}

/** The project, paddock and group I come from: a session's and an issue's are its project's. */
export const from = computed<Partial<Record<Kind, string>>>(() => {
  const at = lookedAt.value
  const pid = at.project || (at.session && sessionById.value.get(at.session)?.projectId) || (at.issue && issueById.value.get(at.issue)?.projectId) || ''
  const p = projectById.value.get(pid)
  const paddock = at.paddock || p?.paddock || undefined
  return { project: p && !p.home ? p.id : undefined, paddock, group: at.group || p?.ownerGroup || (paddock && paddockById.value.get(paddock)?.ownerGroup) || undefined }
})

export const PICK: Record<Kind, { ask: () => string; find: () => string; none: () => string; opens: (name: string) => string; other: () => string }> = {
  project: {
    ask: () => t('Which project?'),
    find: () => t('Find a project'),
    none: () => t('No project is called that.'),
    opens: (name) => t('A project’s settings open for {name}.', { name }),
    other: () => t('Another project'),
  },
  paddock: {
    ask: () => t('Which paddock?'),
    find: () => t('Find a paddock'),
    none: () => t('No paddock is called that.'),
    opens: (name) => t('A paddock’s settings open for {name}.', { name }),
    other: () => t('Another paddock'),
  },
  group: {
    ask: () => t('Which group?'),
    find: () => t('Find a group'),
    none: () => t('No group is called that.'),
    opens: (name) => t('A group’s settings open for {name}.', { name }),
    other: () => t('Another group'),
  },
}

/** Choosing the project (paddock, group) to open a setting for. */
export function PickPlace({ kind, places, title, onPick, onClose }: { kind: Kind; places: Place[]; title: string; onPick: (p: Place) => void; onClose: () => void }) {
  const [q, setQ] = useState('')
  const rows = useMemo(() => {
    const row = (p: Place, match?: Match): FinderRow => ({
      key: p.id,
      on: p.id === from.value[kind],
      act: () => onPick(p),
      content: (
        <>
          <span class="grow ellipsis">
            <Highlighted text={p.name} match={match} />
          </span>
          {kind === 'project' && <PaddockMark project={p as Project} />}
        </>
      ),
    })
    if (q.trim())
      return rank(
        places,
        q,
        (p) => p.name,
        (p) => p.id,
      ).map(({ item, match }) => row(item, match))
    if (kind !== 'project') return places.map((p) => row(p))
    const groups = projectGroups(places as Project[])
    return groups.flatMap(([label, list]) => [...(groups.length > 1 ? [{ key: 'h:' + label, head: label }] : []), ...list.map((p) => row(p))])
  }, [q, places, kind])
  return <Finder label={title} placeholder={PICK[kind].find()} q={q} onQ={setQ} rows={rows} start={from.value[kind]} none={PICK[kind].none()} onClose={onClose} />
}
