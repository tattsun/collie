// Settings → Projects: the projects, each leading to its own Settings, where
// all that is set for it is (ProjectSettings.tsx).
import { useState } from 'preact/hooks'
import { rank } from '../fuzzy'
import { t } from '../i18n'
import { hasDraft } from '../settingsDrafts'
import { paddockById, projects, whereLabel } from '../store'
import type { Project } from '../types'
import { ISearch } from './icons'
import { networkText, openInPaddock } from './NetworkSettings'
import { projectGroups } from './NewSession'
import { runsText } from './ProjectRuns'
import { Needs, SettingBlock, SettingFixed, SettingLink } from './SettingRow'

/** With more than this many, they can be looked for by name. */
const MANY = 8

export function ProjectsTopic() {
  const [q, setQ] = useState('')
  const all = projects.value.filter((p) => !p.home)
  const found = q.trim()
    ? rank(
        all,
        q,
        (p) => p.name,
        (p) => p.id,
      ).map((x) => x.item)
    : all
  const groups = projectGroups(found)
  return (
    <>
      <div class="sb-rows">
        <SettingLink name={t('New project')} sub={t('A new folder, a repository to clone, or a folder on the server')} href="#/projects?new=1" />
      </div>
      {all.length > MANY && (
        <div class="set-search" role="search">
          <ISearch size={17} />
          <input class="set-input" type="text" inputMode="search" enterkeyhint="search" value={q} placeholder={t('Find a project')} aria-label={t('Find a project')} autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck={false} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
        </div>
      )}
      {!found.length && (
        <div class="sb-rows">
          <SettingFixed name={q.trim() ? t('No project is called that.') : t('No projects yet')} value="" />
        </div>
      )}
      {groups.map(([name, list]) => (
        <SettingBlock key={name} at="projects" title={groups.length > 1 || list[0].ownerGroup ? name : t('Your projects')}>
          {list.map((p) => (
            <SettingLink key={p.id} name={p.name} sub={about(p)} value={p.status === 'error' ? <Needs>{t('clone failed')}</Needs> : openInPaddock(p) ? <Needs>{networkText(p)}</Needs> : undefined} unsaved={hasDraft(`projects/${p.id}`)} href={`#/p/${p.id}/settings`} />
          ))}
        </SettingBlock>
      ))}
    </>
  )
}

/** Where it runs, and what it reaches from there. */
const about = (p: Project) =>
  [runsText(p), p.runtime === 'container' && networkText(p), !p.elsewhere && p.paddock && paddockById.value.get(p.paddock)?.name, p.elsewhere && whereLabel(p)].filter(Boolean).join(' · ')
