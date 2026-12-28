import { useEffect, useState } from 'preact/hooks'
import type { BringItem, DroppedPin, Paddock, PaddockBring, PaddockPins, PinView, PluginSet } from '../types'
import { api } from '../api'
import { t, ts } from '../i18n'
import { ago } from '../util'
import { ICheck, Spinner } from './icons'

// What comes into a paddock besides its own (session/paddock_bring.go):
// what its owner lets members bring in, which of its group's plugins its
// projects get, and what each member turns on of their own. The page
// keeps the choices until Save.

/** An item's key in the page's choice. */
export const bringKey = (it: { kind: string; name: string }) => it.kind + ':' + it.name

// ---- pinned plugins (session/paddock_pins.go) ----

/** What the page does with pinned plugins: take an update in, clear what
 *  was dropped, check for updates now. */
export interface PinActions {
  pins: PaddockPins | null
  busy: string
  take: (scope: 'group' | 'own', id: string) => void
  forget: (scope: 'group' | 'own') => void
  check: () => void
}

const at = (version?: string, commit?: string) => [version, (commit || '').slice(0, 7)].filter(Boolean).join(' · ')

/** A pinned plugin's line: what it came in at, an update to take in. */
function PinLine({ p, scope, can, a }: { p?: PinView; scope: 'group' | 'own'; can: boolean; a: PinActions }) {
  if (!p || p.out) return null
  return (
    <span class="col pd-pin">
      {p.pinned ? (
        <span class="dim small">{t('Pinned at {at}', { at: at(p.version, p.commit) })}</span>
      ) : (
        !p.update && <span class="warn small">{t('Not pinned: it stays out until it is (check for updates).')}</span>
      )}
      {p.update && (
        <span class="row gap-s wrap pd-pin-update">
          <span class="warn small">
            {p.pinned ? t('Update available: {at}', { at: at(p.update.version, p.update.commit) }) : t('Not pinned: it can be at {at}', { at: at(p.update.version, p.update.commit) })}
          </span>
          {can && p.update.source && (
            <span class={p.update.moved ? 'warn small' : 'dim small'}>
              {p.update.moved ? t('From another place than now: {source}', { source: p.update.source }) : t('From {source}', { source: p.update.source })}
            </span>
          )}
          {can ? (
            <button type="button" class="btn small" disabled={!!a.busy} onClick={() => a.take(scope, p.id)}>
              {a.busy === 'take:' + scope + ':' + p.id ? <Spinner size={12} /> : t('Take it in')}
            </button>
          ) : (
            <span class="dim small">{t('The paddock’s owners take it in.')}</span>
          )}
        </span>
      )}
      {p.problem && <span class="dim small">{t('Couldn’t check: {why}', { why: ts(p.problem) })}</span>}
    </span>
  )
}

/** What was dropped, as its marketplace no longer lists it. */
function PinsDropped({ list, scope, can, a }: { list: DroppedPin[]; scope: 'group' | 'own'; can: boolean; a: PinActions }) {
  if (!list.length) return null
  return (
    <div class="col gap-s pd-dropped" role="status">
      {list.map((d) => (
        <p key={d.id + d.at} class="warn small">
          {t('{id} was taken out: its marketplace no longer lists it. It was at {at}, {when}.', { id: d.id, at: at(d.version, d.commit), when: ago(d.at) })}
        </p>
      ))}
      {can && (
        <div>
          <button type="button" class="link-btn" disabled={!!a.busy} onClick={() => a.forget(scope)}>
            {t('Dismiss')}
          </button>
        </div>
      )}
    </div>
  )
}

/** When they were last checked, and a check now. */
function PinsCheck({ checked, a }: { checked?: number; a: PinActions }) {
  return (
    <p class="dim small">
      {checked ? t('Checked for updates {ago}.', { ago: ago(checked) }) : t('Not checked for updates yet.')}{' '}
      <button type="button" class="link-btn" disabled={!!a.busy} onClick={a.check}>
        {a.busy === 'check' ? <Spinner size={12} /> : t('Check now')}
      </button>
    </p>
  )
}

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
  pinned,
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
  pinned: PinActions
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
  const pinOf = (id: string) => pinned.pins?.group.find((p) => p.id === id)
  const toggle = (id: string, on: boolean) => setGroupPlugins(on ? [...groupPlugins.filter((x) => x !== id), id].sort() : groupPlugins.filter((x) => x !== id))
  const ro = (on: boolean, label: string) => (
    <p class="small">
      {on ? <ICheck size={12} /> : <span class="dim">✕</span>} {label}
    </p>
  )
  return (
    <section class={mine ? 'card col gap' : 'card col gap pd-ro'} data-at="allow">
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
          <p class="dim small">{t('Each comes in as it was when chosen: pinned to that version. An update from its marketplace comes in only once the paddock’s owners take it in.')}</p>
          {!mine ? (
            chosen.length ? (
              <div class="col gap-s">
                {chosen.map((id) => (
                  <span key={id} class="col">
                    <code class="ellipsis small">{id}</code>
                    <PinLine p={pinOf(id)} scope="group" can={false} a={pinned} />
                  </span>
                ))}
              </div>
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
                    {chosen.includes(id) && <PinLine p={pinOf(id)} scope="group" can={!!pinned.pins?.canTake} a={pinned} />}
                  </span>
                </label>
              ))}
            </div>
          )}
          {pinned.pins && <PinsDropped list={pinned.pins.groupDropped} scope="group" can={mine} a={pinned} />}
          {chosen.length > 0 && pinned.pins && <PinsCheck checked={pinned.pins.groupChecked} a={pinned} />}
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
export function PaddockBringCard({
  view,
  on,
  setOn,
  others,
  pinned,
}: {
  view: PaddockBring | null
  on: Set<string>
  setOn: (v: Set<string>) => void
  others: boolean
  pinned: PinActions
}) {
  const allowed = !!view?.allowOwn
  const pinOf = (name: string) => pinned.pins?.own.find((p) => p.id === name)
  const ownPlugins = !!view?.items.some((it) => it.kind === 'plugin' && it.on)
  const flip = (k: string, v: boolean) => {
    const next = new Set(on)
    if (v) next.add(k)
    else next.delete(k)
    setOn(next)
  }
  return (
    <section class="card col gap" data-at="bring">
      <h3>{t('MCP servers and plugins')}</h3>
      <p class="dim small">{t('Of your own, only those you turn on come into this paddock’s Home and sessions, as they are when you turn them on. Those an admin set for everyone, and a project’s own, come in too.')}</p>
      {!view ? (
        <Spinner />
      ) : view.items.length === 0 ? (
        <p class="dim small">{t('You have none of your own (Settings → Skills, MCP and plugins → My skills & MCP, My plugins).')}</p>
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
                  {it.kind === 'plugin' && it.on && <PinLine p={pinOf(it.name)} scope="own" can a={pinned} />}
                </span>
                {!allowed && <span class="dim small">{t('Can’t come in')}</span>}
              </label>
            )
          })}
        </div>
      )}
      {view && !allowed && <p class="dim small">{others ? t('The paddock’s owners don’t let members bring their own in.') : t('To bring yours in, allow it above.')}</p>}
      {view && allowed && view.items.some((it) => it.kind === 'plugin') && (
        <p class="dim small">{t('A plugin comes in pinned to its version when you turn it on: an update from its marketplace comes in once you take it in.')}</p>
      )}
      {pinned.pins && <PinsDropped list={pinned.pins.ownDropped} scope="own" can a={pinned} />}
      {ownPlugins && pinned.pins && <PinsCheck checked={pinned.pins.ownChecked} a={pinned} />}
    </section>
  )
}

/** My claude.ai connectors and Codex apps here. */
export function PaddockConnectorsCard({ view, on, setOn, others }: { view: PaddockBring | null; on: boolean; setOn: (v: boolean) => void; others: boolean }) {
  return (
    <section class="card col gap" data-at="connectors">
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
