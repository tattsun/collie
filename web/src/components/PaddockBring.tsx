import { useEffect, useState } from 'preact/hooks'
import type { BringItem, Paddock, PaddockBring, PluginSet } from '../types'
import { api } from '../api'
import { t } from '../i18n'
import { ICheck, Spinner } from './icons'

// What comes into a paddock besides its own (session/paddock_bring.go):
// what its owner lets members bring in, which of its group's plugins its
// projects get, and what each member turns on of their own. The page
// keeps the choices until Save.

/** An item's key in the page's choice. */
export const bringKey = (it: { kind: string; name: string }) => it.kind + ':' + it.name

/** What its owner lets members bring in (members read it). */
export function PaddockAllowCard({
  pd,
  mine,
  group,
  allowOwn,
  setAllowOwn,
  allowConn,
  setAllowConn,
  groupPlugins,
  setGroupPlugins,
}: {
  pd: Paddock
  mine: boolean
  group: boolean
  allowOwn: boolean
  setAllowOwn: (v: boolean) => void
  allowConn: boolean
  setAllowConn: (v: boolean) => void
  groupPlugins: string[]
  setGroupPlugins: (v: string[]) => void
}) {
  // The group's plugins that are on, for its owners to choose from.
  const [offered, setOffered] = useState<string[] | null>(null)
  useEffect(() => {
    if (!pd.ownerGroup || !mine) return
    api<{ plugins: PluginSet }>('GET', `/api/groups/${pd.ownerGroup}/plugins`)
      .then((r) =>
        setOffered(
          Object.entries(r.plugins?.enabledPlugins || {})
            .filter(([, on]) => on)
            .map(([id]) => id)
            .sort(),
        ),
      )
      .catch(() => setOffered([]))
  }, [pd.ownerGroup, mine])
  const chosen = (pd.groupPlugins || []).slice().sort()
  const list = Array.from(new Set([...(offered || []), ...chosen])).sort()
  const toggle = (id: string, on: boolean) => setGroupPlugins(on ? [...groupPlugins.filter((x) => x !== id), id].sort() : groupPlugins.filter((x) => x !== id))
  const ro = (on: boolean, label: string) => (
    <p class="small">
      {on ? <ICheck size={12} /> : <span class="dim">✕</span>} {label}
    </p>
  )
  return (
    <section class={mine ? 'card col gap' : 'card col gap pd-ro'}>
      <h3>{group ? t('What members may bring in') : t('What may come in here')}</h3>
      {mine ? (
        <>
          <label class="row gap-s pd-check">
            <input type="checkbox" checked={allowOwn} onChange={(e) => setAllowOwn((e.target as HTMLInputElement).checked)} />
            <span class="col">
              <span>{group ? t('Bring their own MCP servers and plugins') : t('Bring your own MCP servers and plugins')}</span>
              <span class="dim small">{group ? t('Each member then turns on those of theirs that come in here.') : t('You then turn on those of yours that come in here.')}</span>
            </span>
          </label>
          <label class="row gap-s pd-check">
            <input type="checkbox" checked={allowConn} onChange={(e) => setAllowConn((e.target as HTMLInputElement).checked)} />
            <span class="col">
              <span>{t('claude.ai connectors and Codex apps')}</span>
              <span class="dim small">{t('They reach the data of the whole account they belong to (Gmail, Drive, Linear…), through Anthropic’s and OpenAI’s servers.')}</span>
            </span>
          </label>
          <p class="dim small">
            {group
              ? t('Turned off, what each member had turned on goes off too: allowed again, nothing comes in until they turn it on again.')
              : t('Turned off, what you had turned on goes off too: allowed again, nothing comes in until you turn it on again.')}
          </p>
        </>
      ) : (
        <>
          {ro(!!pd.allowOwn, t('Bring their own MCP servers and plugins'))}
          {ro(!!pd.allowConnectors, t('claude.ai connectors and Codex apps'))}
        </>
      )}
      {group && (
        <>
          <h3>{t('The group’s plugins')}</h3>
          <p class="dim small">{t('Those of the group’s plugins that this paddock’s projects get. Members’ Homes here get none of them.')}</p>
          {!mine ? (
            chosen.length ? (
              <p class="small">{chosen.join(', ')}</p>
            ) : (
              <p class="dim small">{t('None')}</p>
            )
          ) : offered === null ? (
            <Spinner />
          ) : list.length === 0 ? (
            <p class="dim small">{t('The group has no plugins turned on.')}</p>
          ) : (
            <div class="col gap-s">
              {list.map((id) => (
                <label key={id} class="row gap-s pd-check">
                  <input type="checkbox" checked={groupPlugins.includes(id)} onChange={(e) => toggle(id, (e.target as HTMLInputElement).checked)} />
                  <span class="col">
                    <code class="ellipsis">{id}</code>
                    {!offered.includes(id) && <span class="dim small">{t('The group has it off now')}</span>}
                  </span>
                </label>
              ))}
            </div>
          )}
        </>
      )}
    </section>
  )
}

function itemKind(it: BringItem) {
  if (it.kind === 'plugin') return t('Plugin')
  const only = it.agents?.length === 1 ? (it.agents[0] === 'codex' ? ' · ' + t('Codex only') : ' · ' + t('Claude Code only')) : ''
  return (it.remote ? t('MCP server (remote · {host})', { host: it.remote }) : t('MCP server (local)')) + only
}

/** My own MCP servers and plugins, and which come in here. */
/** others: its owners are others, who decide what may come in. */
export function PaddockBringCard({ view, on, setOn, others }: { view: PaddockBring | null; on: Set<string>; setOn: (v: Set<string>) => void; others: boolean }) {
  const allowed = !!view?.allowOwn
  const flip = (k: string, v: boolean) => {
    const next = new Set(on)
    if (v) next.add(k)
    else next.delete(k)
    setOn(next)
  }
  return (
    <section class="card col gap">
      <h3>{t('MCP servers and plugins')}</h3>
      <p class="dim small">{t('Of your own, only those you turn on come into this paddock’s Home and sessions, as they are when you turn them on. Those an admin set for everyone, and a project’s own, come in too.')}</p>
      {!view ? (
        <Spinner />
      ) : view.items.length === 0 ? (
        <p class="dim small">{t('You have none of your own (Account → My skills & MCP, My plugins).')}</p>
      ) : (
        <div class="pd-secrets">
          {view.items.map((it) => {
            const k = bringKey(it)
            return (
              <label key={k} class={allowed ? 'pd-secret pd-bring' : 'pd-secret pd-bring dim'}>
                <input type="checkbox" disabled={!allowed} checked={allowed && on.has(k)} onChange={(e) => flip(k, (e.target as HTMLInputElement).checked)} />
                <span class="grow col pd-secret-name">
                  <span class="ellipsis">{it.name}</span>
                  <span class="dim small">{itemKind(it)}</span>
                  {it.changed && !on.has(k) && <span class="warn small">{t('Changed in your profile since you turned it on: it stays out until you turn it on again.')}</span>}
                </span>
                {!allowed && <span class="dim small">{t('Can’t come in')}</span>}
              </label>
            )
          })}
        </div>
      )}
      {view && !allowed && <p class="dim small">{others ? t('The paddock’s owners don’t let members bring their own in.') : t('To bring yours in, allow it above.')}</p>}
    </section>
  )
}

/** My claude.ai connectors and Codex apps here. */
export function PaddockConnectorsCard({ view, on, setOn, others }: { view: PaddockBring | null; on: boolean; setOn: (v: boolean) => void; others: boolean }) {
  return (
    <section class="card col gap">
      <h3>{t('claude.ai connectors')}</h3>
      {!view ? (
        <Spinner />
      ) : view.allowConnectors ? (
        <>
          <label class="row gap-s pd-check">
            <input type="checkbox" checked={on} onChange={(e) => setOn((e.target as HTMLInputElement).checked)} />
            <span>{t('Use my connectors and Codex apps in this paddock')}</span>
          </label>
          <p class="dim small">{t('In its Home and its projects’ sessions. A connector reaches the data of the whole account it belongs to, other customers’ included.')}</p>
        </>
      ) : (
        <p class="dim small">
          {others
            ? t('Not allowed in this paddock (its owners decide): off in its Home and its projects’ sessions.')
            : t('Off in this paddock, in its Home and its projects’ sessions. To use yours, allow them above.')}
        </p>
      )}
    </section>
  )
}
