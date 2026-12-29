// Settings → Skills, MCP and plugins, and Settings → Environment and
// secrets: what the agents are given, from what is for the most to what is
// for one project. The whole server's and mine are changed here. A group's,
// a paddock's and a project's are on its own page with what else it has, and
// the rows here say what they are set to and lead there, to that row.
import { type ComponentChildren, Fragment } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { groupKey, groupMine } from '../groupSave'
import { t } from '../i18n'
import { paddockKey } from '../paddockSave'
import { draftKey } from '../projectSave'
import { hasDraft } from '../settingsDrafts'
import { desktop, go, groups, keepHere, me, paddocks, projectManager, projects, sandbox } from '../store'
import type { Names, PluginNames, ProfileLevel, ToolLevels } from '../types'
import { EnvEditor, ProfileEditor } from './Editors'
import { IAlert, Spinner } from './icons'
import { secretsUnsaved } from './PaddockShared'
import { from, PICK, PickPlace, type Place } from './PickPlace'
import { PluginsEditor } from './Plugins'
import { OwnChip, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'
import { rich } from './ui'

/** The rows, once it is known what each level has: which projects have a row
 *  depends on it, and none may come in between those one is looking at. It
 *  is by name and number, and never what is in it. */
function Levels({ children }: { children: (levels: ToolLevels | null, reload: () => void) => ComponentChildren }) {
  const [levels, setLevels] = useState<ToolLevels | null>(null)
  const [failed, setFailed] = useState(false)
  const load = () => {
    api<ToolLevels>('GET', '/api/settings/tools')
      .then((v) => {
        setLevels(v)
        setFailed(false)
      })
      .catch(() => setFailed(true))
  }
  useEffect(load, [])
  if (!levels && !failed) return <Spinner />
  return (
    <>
      {failed && (
        <p class="warn small" role="alert">
          <IAlert size={12} /> {t('What is set can’t be read right now.')}{' '}
          <button type="button" class="link-btn" onClick={load}>
            {t('Try again')}
          </button>
        </p>
      )}
      {children(levels, load)}
    </>
  )
}

const count = (n: Names) => n.names.length + n.others
/** null, when it can't be read: nothing is said. */
const pluginsText = (p: PluginNames | null | undefined) => (p ? onOffText(count(p.on), count(p.off)) : undefined)
/** So many plugins of a level: installed, and turned off. */
export const onOffText = (on: number, off: number) => (!on && !off ? t('None') : off ? t('{n} on, {m} off', { n: on, m: off }) : t('{n} on', { n: on }))
const hasPlugins = (p: PluginNames | null | undefined) => !!p && count(p.on) + count(p.off) > 0
const envText = (n: number | undefined) => (n === undefined ? undefined : !n ? t('None') : n === 1 ? t('1 variable') : t('{n} variables', { n }))
const skillsText = (l: ProfileLevel | undefined) => (!l ? undefined : !count(l.skills) && !count(l.mcp) ? t('None') : t('Skills {n} · MCP {m}', { n: count(l.skills), m: count(l.mcp) }))

/** The rows of the projects (groups) that have something of their own, the
 *  one I come from first, and the choice of another one that I may set it
 *  for: each leads to where it is set, and Back leads here again. why: how
 *  what a row says it is set to comes about; unsaved: something is typed
 *  there. */
export function PlaceRows<P extends Place>({ kind, places, mine, own, value, why, href, chip, unsaved }: { kind: 'project' | 'group'; places: P[]; mine: (p: P) => boolean; own: (p: P) => boolean; value: (p: P) => ComponentChildren; why?: (p: P) => string | undefined; href: (p: Place) => string; chip: string; unsaved?: (p: P) => boolean }) {
  const [asking, setAsking] = useState(false)
  const here = from.value[kind]
  const shown = places.filter((p) => own(p) || p.id === here || unsaved?.(p)).sort((a, b) => Number(b.id === here) - Number(a.id === here) || a.name.localeCompare(b.name))
  const others = places.filter((p) => mine(p) && !shown.includes(p))
  return (
    <>
      {shown.map((p) => (
        <SettingLink key={p.id} name={p.name} sub={own(p) ? <><OwnChip>{chip}</OwnChip>{why?.(p) && <><br />{why(p)}</>}</> : value(p) === undefined ? undefined : t('Nothing of its own')} value={value(p)} unsaved={unsaved?.(p)} href={href(p)} />
      ))}
      {others.length > 0 && <SettingLink name={kind === 'group' ? t('Set for one group') : t('Set for one project')} sub={t('You choose which')} onClick={() => setAsking(true)} />}
      {asking && (
        <PickPlace
          kind={kind}
          places={others}
          title={PICK[kind].ask()}
          onClose={() => setAsking(false)}
          onPick={(p) => {
            setAsking(false)
            // (Back here, it is on its row, if it has one then.)
            keepHere({ link: href(p) })
            go(href(p))
          }}
        />
      )}
    </>
  )
}

/** The servers whose projects aren't among the rows. */
const unreadText = (l: ToolLevels | null) => !!l?.unread?.length && t('{names} couldn’t be read: what is set for projects there isn’t listed.', { names: l.unread.join(', ') })

/** What an admin gives everyone, to those who can't change it: by name. */
function Named({ list }: { list: [string, Names | undefined][] }) {
  const some = list.flatMap(([what, x]) => (x && count(x) ? [[what, x] as const] : []))
  return (
    <>
      {some.length > 0 && (
        <dl class="sr-names">
          {some.map(([what, x]) => (
            <div key={what}>
              <dt>{what}</dt>
              <dd>
                {x.names.map((n) => (
                  <code key={n}>{n}</code>
                ))}
                {/* (What is no name but, say, an address.) */}
                {x.others > 0 && <span class="dim small">{x.names.length ? t('and {n} not named here', { n: x.others }) : t('{n} not named here', { n: x.others })}</span>}
              </dd>
            </div>
          ))}
        </dl>
      )}
      <p class="dim small">{t('Admins set these.')}</p>
    </>
  )
}

const isolatedProjects = () => projects.value.filter((p) => p.runtime === 'container' && !p.home)

export const ToolsTopic = () => <Levels>{(levels, reload) => <Tools levels={levels} load={reload} />}</Levels>
export const EnvTopic = () => <Levels>{(levels, reload) => <Env levels={levels} load={reload} />}</Levels>

interface Shown {
  levels: ToolLevels | null
  load: () => void
}

function Tools({ levels, load }: Shown) {
  const admin = !!me.value?.admin
  const server = levels?.server
  return (
    <>
      <SettingBlock title={t('Skills & MCP')} lead={t('Yours are added to the server’s, and take the place of those with the same name. What is in the repository comes on top.')}>
        {!desktop.value && (
          <SettingRow at="global-skills" name={t('The whole server')} sub={t('For everyone’s agents in isolated projects')} value={skillsText(server)} unsaved={hasDraft('tools/skills-global')}>
            {() =>
              admin ? (
                <ProfileEditor scope="global" draft="tools/skills-global" onSaved={load} />
              ) : (
                <Named
                  list={[
                    [t('Skills'), server?.skills],
                    ['MCP', server?.mcp],
                  ]}
                />
              )
            }
          </SettingRow>
        )}
        <SettingRow at="my-skills" name={t('You')} sub={t('For your agents in all of your isolated projects')} value={skillsText(levels?.me)} unsaved={hasDraft('tools/skills-me')}>
          {() => (
            <>
              {paddocks.value.length > 0 && (
                <p class="dim small">{t('Inside paddocks, your agents get your instructions and skills. Of your settings, Codex config and gitconfig only a few come in, such as the model, permissions, and your name and email: no MCP servers, hooks, commands or credentials.')}</p>
              )}
              <ProfileEditor scope="me" draft="tools/skills-me" onSaved={load} />
            </>
          )}
        </SettingRow>
        <SettingFixed name={t('Repository')} sub={<span class="mono">.claude/ · .mcp.json · AGENTS.md</span>} value={t('In its files')} />
      </SettingBlock>

      {!desktop.value && (
        <SettingBlock title={t('Plugins')} lead={t('For Claude Code. Agents get those of all rows; a row further down can turn off one from above.')} note={unreadText(levels)}>
          <SettingRow at="global-plugins" name={t('The whole server')} sub={t('For everyone’s Claude Code in isolated projects')} value={pluginsText(server?.plugins)} unsaved={hasDraft('tools/plugins-global')}>
            {() =>
              admin ? (
                <PluginsEditor url="/api/shared/plugins" draft="tools/plugins-global" onSaved={load} />
              ) : (
                <Named
                  list={[
                    [t('Installed'), server?.plugins?.on],
                    [t('Turned off'), server?.plugins?.off],
                  ]}
                />
              )
            }
          </SettingRow>
          <PlaceRows
            kind="group"
            places={groups.value}
            mine={groupMine}
            own={(g) => hasPlugins(levels?.groups[g.id])}
            value={(g) => pluginsText(levels?.groups[g.id])}
            href={(g) => `#/settings/groups/${g.id}?at=plugins`}
            unsaved={(g) => hasDraft(groupKey(g, 'plugins'))}
            chip={t('This group only')}
          />
          <SettingRow at="my-plugins" name={t('You')} sub={t('For your Claude Code in all of your isolated projects')} value={pluginsText(levels?.me.plugins)} unsaved={hasDraft('tools/plugins-me')}>
            {() => (
              <>
                {paddocks.value.length > 0 && <p class="dim small">{t('They don’t reach inside paddocks.')}</p>}
                <PluginsEditor url="/api/me/plugins" draft="tools/plugins-me" onSaved={load} />
              </>
            )}
          </SettingRow>
          <PlaceRows
            kind="project"
            places={isolatedProjects()}
            mine={projectManager}
            own={(p) => hasPlugins(levels?.projects[p.id]?.plugins)}
            value={(p) => pluginsText(levels?.projects[p.id]?.plugins)}
            href={(p) => `#/p/${p.id}/settings?at=plugins`}
            unsaved={(p) => hasDraft(draftKey(p, 'plugins'))}
            chip={t('This project only')}
          />
        </SettingBlock>
      )}

      {sandbox.value.available && paddocks.value.length > 0 && (
        <SettingBlock title={t('Inside a paddock')} lead={t('Of your own MCP servers and plugins, only those you turn on for a paddock come in, where its owners allow it.')}>
          {paddocks.value.map((pd) => {
            const n = levels?.paddocks[pd.id]?.own
            return (
              <SettingLink
                key={pd.id}
                name={pd.name}
                sub={t('Those of yours that come in')}
                value={!pd.allowOwn ? t('Not allowed') : n === undefined ? undefined : n ? t('{n} on', { n }) : t('None')}
                unsaved={hasDraft(paddockKey(pd, 'bring'))}
                href={`#/settings/paddocks/${pd.id}?at=bring`}
              />
            )
          })}
        </SettingBlock>
      )}
    </>
  )
}

function Env({ levels, load }: Shown) {
  const admin = !!me.value?.admin
  const saved = t('Saved — applies to agents and shells started from now on')
  return (
    <>
      <SettingBlock title={t('Environment variables')} lead={t('For agents and shells, in containers and on the server. Of the same name, the row further down is used.')} note={unreadText(levels)}>
        {!desktop.value &&
          (admin ? (
            <SettingRow at="global-env" name={t('The whole server')} sub={t('For everyone’s agents and shells')} value={envText(levels?.server.env)} unsaved={hasDraft('env/global')}>
              {() => (
                <>
                  <p class="dim small">{t('One KEY=VALUE to a line.')}</p>
                  <EnvEditor url="/api/shared/env" draft="env/global" label={t('Global environment')} note={saved} onSaved={load} />
                </>
              )}
            </SettingRow>
          ) : (
            <SettingFixed at="global-env" name={t('The whole server')} sub={t('Admins set these.')} value={envText(levels?.server.env)} />
          ))}
        <SettingRow at="my-env" name={t('You')} sub={t('For all of your agents and shells')} value={envText(levels?.me.env)} unsaved={hasDraft('env/me')}>
          {() => (
            <>
              <p class="dim small">{rich(t('One KEY=VALUE to a line, such as {var} for pushing, which also lets you clone private GitHub repositories.'), { var: <code>GH_TOKEN</code> })}</p>
              <EnvEditor url="/api/me/env" draft="env/me" label={t('My environment')} placeholder={'GH_TOKEN=github_pat_…'} note={saved} onSaved={load} />
            </>
          )}
        </SettingRow>
        <PlaceRows
          kind="project"
          places={projects.value.filter((p) => !p.home)}
          mine={projectManager}
          own={(p) => !!levels?.projects[p.id]?.env}
          value={(p) => envText(levels?.projects[p.id]?.env)}
          href={(p) => `#/p/${p.id}/settings?at=secrets`}
          unsaved={(p) => hasDraft(draftKey(p, 'secrets'))}
          chip={t('This project only')}
        />
      </SettingBlock>

      {paddocks.value.length > 0 && (
        <SettingBlock title={t('Inside a paddock')} lead={t('Of yours, only your agents’ own sign-in and model settings come in: the rest is set on the paddock’s page.')}>
          {paddocks.value.map((pd) => {
            const l = levels?.paddocks[pd.id]
            const [secrets, env] = [`#/settings/paddocks/${pd.id}?at=secrets`, `#/settings/paddocks/${pd.id}?at=env`]
            return (
              <Fragment key={pd.id}>
                {sandbox.value.available && <SettingLink name={pd.name} sub={t('For everyone in it')} value={envText(l?.secrets)} unsaved={secretsUnsaved(pd)} href={secrets} />}
                <SettingLink name={pd.name} sub={t('Just for you')} value={envText(l?.env)} unsaved={hasDraft(paddockKey(pd, 'env'))} href={env} />
              </Fragment>
            )
          })}
        </SettingBlock>
      )}
    </>
  )
}
