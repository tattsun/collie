import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import type { BringItem, DroppedPin, Paddock, PaddockBring, PaddockPins, PinView, PluginSet } from '../types'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { atWorkIn, paddockKey, usePaddockSave } from '../paddockSave'
import { hasDraft } from '../settingsDrafts'
import { type Saved, useChosen, useSwitches } from '../settingsSave'
import { toast, toastError } from '../store'
import { ago } from '../util'
import { Ago } from './Ago'
import { Spinner } from './icons'
import { ChoiceSave, Needs, SettingFixed, SettingLink, SettingRow, SwitchesSave } from './SettingRow'
import { Toggle } from './ui'

// On a paddock's page, the MCP servers, plugins and connectors that come in
// (session/paddock_bring.go): which of its group's plugins its projects get,
// and what each member turns on of their own.

const stopsAll = (pd: Paddock) => (atWorkIn(pd, 'all') ? t('Agents are at work in this paddock. Saving stops those it changes what comes in for, to start again with what comes in then. Continue?') : undefined)
const stopsProjects = (pd: Paddock) => (atWorkIn(pd, 'projects') ? t('Agents are at work in this paddock. Saving stops those it changes what comes in for, to start again with what comes in then. Continue?') : undefined)
const COMES_IN = () => t('Saved — agents at work here start again with what comes in now')

// ---- pinned plugins (session/paddock_pins.go) ----

/** The pinned plugins there, and what is done with them: an update taken in,
 *  what was dropped cleared, updates looked for. */
export interface Pins {
  all: PaddockPins | null
  busy: string
  load: () => Promise<void>
  take: (scope: 'group' | 'own', p: PinView) => void
  forget: (scope: 'group' | 'own') => void
  check: () => void
}

export function usePins(pd: Paddock): Pins {
  const [all, setAll] = useState<PaddockPins | null>(null)
  const [busy, setBusy] = useState('')
  const url = `/api/paddocks/${pd.id}/plugins`
  const load = () => api<PaddockPins>('GET', url).then(setAll)
  const run = async (what: string, f: () => Promise<PaddockPins>, done?: string) => {
    setBusy(what)
    try {
      setAll(await f())
      if (done) toast(done)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return {
    all,
    busy,
    load,
    take: (scope, p) => {
      if (atWorkIn(pd, scope === 'own' ? 'all' : 'projects') && !confirm(t('Agents are at work in this paddock. Taking it in stops those it comes in for, to start again with it. Continue?'))) return
      // Just the update the page shows: another found since takes nothing in.
      const want = { [p.id]: p.update?.hash || '' }
      void run(`take:${scope}:${p.id}`, () => api<PaddockPins>('POST', url, scope === 'group' ? { group: want } : { own: want }), t('Taken in')).then(() => load().catch(() => {}))
    },
    forget: (scope) => void run('forget', () => api<PaddockPins>('POST', url, { forget: scope })),
    check: () => void run('check', () => api<PaddockPins>('POST', url + '/check'), t('Checked')),
  }
}

/** One stays out until something is done, or was taken out: Collie shows it until I say I have seen it. */
const wantsMe = (pins: PinView[] | undefined, dropped: DroppedPin[] | undefined) => !!dropped?.length || !!pins?.some((p) => !p.pinned && !p.out)

const at = (version?: string, commit?: string) => [version, (commit || '').slice(0, 7)].filter(Boolean).join(' · ')

/** Under a pinned plugin: what it came in at, an update to take in. */
function PinLine({ p, scope, can, a }: { p?: PinView; scope: 'group' | 'own'; can: boolean; a: Pins }) {
  if (!p || p.out) return null
  const u = p.update
  return (
    <div class="pd-pin small">
      {p.pinned ? <p class="dim">{t('Pinned at {at}', { at: at(p.version, p.commit) })}</p> : !u && <p><Needs>{t('Not pinned: it stays out until it is (check for updates).')}</Needs></p>}
      {u && (
        <>
          <p>{p.pinned ? t('Update available: {at}', { at: at(u.version, u.commit) }) : <Needs>{t('Not pinned: it can be at {at}', { at: at(u.version, u.commit) })}</Needs>}</p>
          {can && u.source && <p class={u.moved ? undefined : 'dim'}>{u.moved ? <Needs>{t('From another place than now: {source}', { source: u.source })}</Needs> : t('From {source}', { source: u.source })}</p>}
          {can ? (
            <button type="button" class="btn small" disabled={!!a.busy} onClick={() => a.take(scope, p)}>
              {a.busy === `take:${scope}:${p.id}` && <Spinner size={12} />} {t('Take it in')}
            </button>
          ) : (
            <p class="dim">{t('The paddock’s owners take it in.')}</p>
          )}
        </>
      )}
      {p.problem && <p class="dim">{t('Couldn’t check: {why}', { why: ts(p.problem) })}</p>}
    </div>
  )
}

/** What was dropped, as its marketplace no longer lists it, and when they
 *  were last checked. */
function PinsEnd({ dropped, checked, scope, can, some, a }: { dropped: DroppedPin[]; checked?: number; scope: 'group' | 'own'; can: boolean; some: boolean; a: Pins }) {
  return (
    <>
      {dropped.length > 0 && (
        // (Read out as it changes: the time in it stays as it was, not to be read out each minute.)
        <div role="status" class="small">
          {dropped.map((d) => (
            <p key={d.id + d.at}>
              <Needs>{t('{id} was taken out: its marketplace no longer lists it. It was at {at}, {when}.', { id: d.id, at: at(d.version, d.commit), when: ago(d.at) })}</Needs>
            </p>
          ))}
          {can && (
            <button type="button" class="link-btn" disabled={!!a.busy} onClick={() => a.forget(scope)}>
              {t('Dismiss')}
            </button>
          )}
        </div>
      )}
      {some && (
        <p class="dim small">
          {checked ? <Ago at={checked} says={(ago) => t('Checked for updates {ago}.', { ago })} /> : t('Not checked for updates yet.')}{' '}
          <button type="button" class="link-btn" disabled={!!a.busy} onClick={a.check}>
            {a.busy === 'check' ? <Spinner size={12} /> : t('Check now')}
          </button>
        </p>
      )}
    </>
  )
}

const onText = (n: number) => (n ? t('{n} on', { n }) : t('None'))

// ---- the group's plugins, for the paddock's projects ----

export function GroupPluginsRow({ pd, mine, pins }: { pd: Paddock; mine: boolean; pins: Pins }) {
  const n = pd.groupPlugins?.length || 0
  const look = mine && !!pins.all?.canTake && wantsMe(pins.all?.group, pins.all?.groupDropped)
  return (
    <SettingRow
      at="group-plugins"
      name={t('The group’s plugins')}
      sub={t('For its projects, not for the Homes here')}
      value={look ? <Needs>{t('Needs a look')}</Needs> : onText(n)}
      unsaved={hasDraft(paddockKey(pd, 'groupPlugins'))}
    >
      {() => <GroupPlugins pd={pd} mine={mine} pins={pins} />}
    </SettingRow>
  )
}

function GroupPlugins({ pd, mine, pins }: { pd: Paddock; mine: boolean; pins: Pins }) {
  // The group's plugins that are on, for its owners to choose from.
  const [offered, setOffered] = useState<string[] | null>(null)
  const { save } = usePaddockSave(pd)
  useEffect(() => {
    if (!mine) return
    api<{ plugins: PluginSet }>('GET', `/api/groups/${pd.ownerGroup}/plugins`)
      .then((r) => setOffered(Object.entries(r.plugins?.enabledPlugins || {}).flatMap(([id, on]) => (on ? [id] : []))))
      .catch(() => setOffered([]))
  }, [pd.ownerGroup, mine])
  const saved = (pd.groupPlugins || []).slice().sort()
  const list = mine ? [...new Set([...(offered || []), ...saved])].sort() : saved
  const s = useSwitches(paddockKey(pd, 'groupPlugins'), saved, offered && list, {
    ask: () => stopsProjects(pd),
    put: async (now, was) => {
      const came = await save({ groupPlugins: now.slice().sort() }, { groupPlugins: was }, COMES_IN())
      if (came === 'saved') void pins.load().catch(() => {})
      return came
    },
  })
  return (
    <>
      <p class="dim small">{t('Those turned on here come in pinned to the version of now. An update from the marketplace comes in only once the paddock’s owners take it in.')}</p>
      {mine && !offered ? (
        <Spinner />
      ) : !list.length ? (
        <p class="dim small">{mine ? t('The group has no plugins turned on.') : t('None')}</p>
      ) : (
        <div class="pd-list">
          {list.map((id) => (
            <div key={id}>
              {mine ? <Toggle checked={s.on(id)} disabled={s.busy} onChange={(v) => s.flip(id, v)} label={id} hint={offered && !offered.includes(id) ? t('The group has it off now') : undefined} /> : <span class="ellipsis">{id}</span>}
              {saved.includes(id) && s.on(id) && <PinLine p={pins.all?.group.find((p) => p.id === id)} scope="group" can={!!pins.all?.canTake} a={pins} />}
            </div>
          ))}
        </div>
      )}
      <SwitchesSave s={s} />
      {pins.all && <PinsEnd dropped={pins.all.groupDropped} checked={pins.all.groupChecked} scope="group" can={mine} some={saved.length > 0} a={pins} />}
    </>
  )
}

// ---- my own ----

/** An item's key in the choice. */
const keyOf = (it: { kind: string; name: string }) => it.kind + ':' + it.name

function itemKind(it: BringItem) {
  if (it.kind === 'plugin') return t('Plugin')
  const only = it.agents?.length === 1 ? (it.agents[0] === 'codex' ? ' · ' + t('Codex only') : ' · ' + t('Claude Code only')) : ''
  return (it.remote ? t('MCP server (remote · {host})', { host: it.remote }) : t('MCP server (local)')) + only
}

interface MineProps {
  pd: Paddock
  /** Its owners are me too: what isn't allowed, I may allow. */
  mine: boolean
  view: PaddockBring | null
  onView: (v: PaddockBring) => void
}

/** Saves some of what I bring in, and nothing of the rest. */
const putBring = (pd: Paddock, onView: (v: PaddockBring) => void) => async (body: unknown): Promise<Saved> => {
  try {
    onView(await api<PaddockBring>('PUT', `/api/paddocks/${pd.id}/bring`, body))
    toast(COMES_IN())
    return 'saved'
  } catch (e) {
    if (e instanceof ApiError && e.status === 409 && e.data?.now) {
      onView(e.data.now)
      return 'changed'
    }
    toastError(e)
    return 'failed'
  }
}

/** Not allowed: who decides, or the way to where I do. */
const NotAllowed = ({ at: mark, name, pd, mine, row }: { at: string; name: string; pd: Paddock; mine: boolean; row: string }) =>
  mine ? (
    <SettingLink at={mark} name={name} sub={t('Allow it for the paddock first')} value={t('Not allowed')} href={`#/settings/paddocks/${pd.id}?at=${row}`} />
  ) : (
    <SettingFixed at={mark} name={name} sub={t('The paddock’s owners don’t allow it')} value={t('Not allowed')} />
  )

export function BringRow({ pd, mine, view, onView, pins }: MineProps & { pins: Pins }) {
  const name = t('MCP servers and plugins')
  if (!pd.allowOwn) return <NotAllowed at="bring" name={name} pd={pd} mine={mine} row="allow" />
  const items = view?.items
  const look = !!items?.some((it) => it.changed && !it.on) || wantsMe(pins.all?.own, pins.all?.ownDropped)
  return (
    <SettingRow at="bring" name={name} sub={t('Of your own, only those you turn on come in')} value={items && (look ? <Needs>{t('Needs a look')}</Needs> : onText(items.filter((it) => it.on).length))} unsaved={hasDraft(paddockKey(pd, 'bring'))}>
      {() => (view ? <Bring pd={pd} view={view} onView={onView} pins={pins} /> : <Failed />)}
    </SettingRow>
  )
}

function Bring({ pd, view, onView, pins }: { pd: Paddock; view: PaddockBring; onView: (v: PaddockBring) => void; pins: Pins }) {
  const saved = view.items.filter((it) => it.on).map(keyOf)
  const put = putBring(pd, onView)
  const s = useSwitches(paddockKey(pd, 'bring'), saved, view.items.map(keyOf), {
    ask: () => stopsAll(pd),
    put: async (now, was) => {
      // (Of the two kinds, what isn't changed isn't sent.)
      const of = (list: string[], kind: string) => list.filter((k) => k.startsWith(kind + ':')).map((k) => k.slice(kind.length + 1)).sort()
      const parts = ([['mcp', 'mcp'], ['plugin', 'plugins']] as const).filter(([kind]) => of(now, kind).join('\n') !== of(was, kind).join('\n'))
      const as = (list: string[]) => Object.fromEntries(parts.map(([kind, field]) => [field, of(list, kind)]))
      const came = await put({ ...as(now), was: as(was) })
      if (came === 'saved') void pins.load().catch(() => {})
      return came
    },
  })
  if (!view.items.length) return <p class="dim small">{t('You have none of your own (Settings → Skills, MCP and plugins).')}</p>
  return (
    <>
      <p class="dim small">{t('They come into this paddock’s Home and sessions as they are when you turn them on. Those an admin set for everyone, and a project’s own, come in too.')}</p>
      <div class="pd-list">
        {view.items.map((it) => {
          const k = keyOf(it)
          return (
            <div key={k}>
              <Toggle checked={s.on(k)} disabled={s.busy} onChange={(v) => s.flip(k, v)} label={it.name} hint={itemKind(it)} />
              {it.changed && !s.on(k) && (
                <p class="pd-pin small">
                  <Needs>{t('Changed in your profile since you turned it on: it stays out until you turn it on again.')}</Needs>
                </p>
              )}
              {it.kind === 'plugin' && it.on && s.on(k) && <PinLine p={pins.all?.own.find((p) => p.id === it.name)} scope="own" can a={pins} />}
            </div>
          )
        })}
      </div>
      <SwitchesSave s={s} />
      {pins.all && <PinsEnd dropped={pins.all.ownDropped} checked={pins.all.ownChecked} scope="own" can some={view.items.some((it) => it.kind === 'plugin' && it.on)} a={pins} />}
    </>
  )
}

export function ConnectorsRow({ pd, mine, view, onView }: MineProps) {
  const name = t('claude.ai connectors and Codex apps')
  if (!pd.allowConnectors) return <NotAllowed at="connectors" name={name} pd={pd} mine={mine} row="allow-connectors" />
  return (
    <SettingRow at="connectors" name={name} value={view && onOff(view.connectors)} unsaved={hasDraft(paddockKey(pd, 'connectors'))}>
      {() => (view ? <Connectors pd={pd} view={view} onView={onView} /> : <Failed />)}
    </SettingRow>
  )
}
const onOff = (on: boolean) => (on ? t('On') : t('Off'))

function Connectors({ pd, view, onView }: { pd: Paddock; view: PaddockBring; onView: (v: PaddockBring) => void }) {
  const put = putBring(pd, onView)
  const c = useChosen(paddockKey(pd, 'connectors'), view.connectors, { less: (v) => !v, ask: () => stopsAll(pd), put: (connectors, was) => put({ connectors, was: { connectors: was } }) })
  return (
    <>
      <Toggle
        checked={c.value}
        disabled={c.busy}
        onChange={c.pick}
        label={t('Use my connectors and Codex apps in this paddock')}
        hint={t('In its Home and its projects’ sessions. A connector reaches the data of the whole account it belongs to, other customers’ included.')}
      />
      <ChoiceSave c={c} now={onOff(view.connectors)} />
    </>
  )
}

export const Failed = ({ children }: { children?: ComponentChildren }) => <p class="dim small">{children || t('This can’t be read right now.')}</p>
