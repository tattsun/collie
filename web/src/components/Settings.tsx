// Settings: the one way in to every setting, by topic or by typing what one
// calls it. The settings themselves are on the screens they have always been
// on (Account, Admin, a project's, a group's and a paddock's page): this
// only leads there, and each has the way back up (ToSettings in ui.tsx).
// What there is, and where, is in settingsIndex.ts.
import { computed, signal } from '@preact/signals'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks'
import { back, canCreateGroups, desktop, go, groups, issueById, keepHere, keptHere, lookedAt, me, narrow, paddockById, paddocks, projectById, projectManager, projects, projectSandbox, sandbox, sessionById, stateLoaded } from '../store'
import { lang, t } from '../i18n'
import { ja } from '../i18n-ja'
import { adminTabs, screens, sections } from '../modules'
import { addedSettings, GROUPS, SCOPES, SCREENS, SCREENS_GROUP, SETTINGS, type Can, type ProjectCan, type Setting } from '../settingsIndex'
import { hitsIn, searchSettings, type Findable } from '../settingsSearch'
import { highlightParts, rank, type Match } from '../fuzzy'
import { slashForFilter } from '../side'
import { isTouch } from '../util'
import type { Project } from '../types'
import { Finder, type FinderRow } from './Finder'
import { loadMyGitHub } from './GitHub'
import { IBack, IChevron, ISearch, IX, Spinner } from './icons'
import { hasIssues } from './Issues'
import { projectGroups } from './NewSession'
import { paddockMine } from './PaddockPage'
import { mayHavePaddock, PaddockMark } from './Paddocks'
import { Highlighted } from './ProjectPicker'
import { ToSettings } from './ui'

// ---------------------------------------------------------------- what is there for me

/** Whether there is a way to connect to GitHub here: a project shows its connection only then. */
const github = signal(false)
const askGitHub = () =>
  loadMyGitHub()
    .then((g) => (github.value = !!(g.app || g.cli || g.conns?.length)))
    .catch(() => {})

const can = computed<Can>(() => ({
  admin: !!me.value?.admin,
  desktop: desktop.value,
  isolation: sandbox.value.available,
  createGroups: canCreateGroups.value,
  paddocks: paddocks.value.length > 0,
  github: github.value,
}))

function projectCan(p: Project): ProjectCan {
  const sb = projectSandbox(p)
  return {
    isolated: p.runtime === 'container',
    manager: projectManager(p),
    group: !!p.ownerGroup,
    git: !!p.git,
    issues: hasIssues(p),
    images: !!sb.images?.length || !!p.image,
    gpu: !!(p.elsewhere && !sb.gpus ? p.elsewhere.gpus : sb.gpus)?.length || !!p.gpu,
    paddock: mayHavePaddock(p),
  }
}

type Kind = 'project' | 'paddock' | 'group'
interface Place {
  id: string
  name: string
}
const kindOf = (s: Setting): Kind | null => (s.project ? 'project' : s.paddock ? 'paddock' : s.group ? 'group' : null)

/** The projects (paddocks, groups) of mine that have the setting. */
function placesOf(s: Setting): Place[] {
  const c = can.value
  if (s.project) return projects.value.filter((p) => s.project!(projectCan(p), c))
  if (s.paddock) return paddocks.value.filter((p) => s.paddock!({ mine: paddockMine(p), group: !!p.ownerGroup }, c))
  if (s.group) return groups.value.filter((g) => s.group!({ manage: g.myRole === 'owner' || c.admin }, c))
  return []
}

/** The project, paddock and group I come from: a session's and an issue's are its project's. */
const from = computed<Partial<Record<Kind, string>>>(() => {
  const at = lookedAt.value
  const pid = at.project || (at.session && sessionById.value.get(at.session)?.projectId) || (at.issue && issueById.value.get(at.issue)?.projectId) || ''
  const p = projectById.value.get(pid)
  const paddock = at.paddock || p?.paddock || undefined
  return { project: p && !p.home ? p.id : undefined, paddock, group: at.group || p?.ownerGroup || (paddock && paddockById.value.get(paddock)?.ownerGroup) || undefined }
})

/** A setting as listed: what it is called here, and where it leads. */
interface Entry extends Findable {
  s: Setting
  name: string
  hint: string
  kind: Kind | null
  /** Those that have it, when it is each one's own. */
  places: Place[]
  /** The one it opens for: where I come from, or the only one. */
  place?: Place
  /** Its address, once that is clear. */
  to?: string
}

/** A text in the other language: ours has it as the key, what another build
 *  adds may come translated already. */
const english = computed(() => new Map(Object.entries(ja).map(([en, jp]) => [jp, en])))
const inBoth = (s: string) => (s ? [...new Set(lang.value === 'ja' ? [ja[s] ?? s, english.value.get(s) ?? s] : [s, ja[s] ?? s])] : [])

const entries = computed<Entry[]>(() => {
  const c = can.value
  const out: Entry[] = []
  for (const s of [...SETTINGS, ...addedSettings({ tabs: adminTabs.value, sections: sections.value, screens: screens.value })]) {
    if (s.when && !s.when(c)) continue
    const kind = kindOf(s)
    const places = kind ? placesOf(s) : []
    if (kind && !places.length) continue
    const place = kind ? (places.find((p) => p.id === from.value[kind]) ?? (places.length === 1 ? places[0] : undefined)) : undefined
    out.push({
      s,
      name: t(s.name),
      hint: t(s.hint),
      names: inBoth(s.name),
      words: s.words,
      hints: inBoth(s.hint),
      kind,
      places,
      place,
      to: !kind ? s.to : place && addressOf(s, place),
    })
  }
  return out
})

const addressOf = (s: Setting, p: Place) => s.to.replace(/\{\w+\}/, p.id)
const pathOf = (to: string) => to.replace(/\?.*/, '')

interface TopicShown {
  id: string
  name: string
  lead: string
  entries: Entry[]
  /** The one screen it is all of, when that has nothing else: opened at once. */
  to?: string
}

/** The topics there is something for me in, by group. */
const shown = computed(() => {
  const by = groupBy(entries.value, (e) => e.s.topic)
  // How many topics each screen is part of.
  const topicsAt = groupBy(entries.value, (e) => pathOf(e.s.to))
  const topic = (id: string, name: string, lead = ''): TopicShown | null => {
    const list = by.get(id)
    if (!list) return null
    const at = pathOf(list[0].s.to)
    const alone = !list[0].kind && list.every((e) => pathOf(e.s.to) === at) && topicsAt.get(at)!.every((e) => e.s.topic === id)
    return { id, name, lead, entries: list, to: alone ? at : list.length === 1 ? list[0].to : undefined }
  }
  const added = (prefix: string) => entries.value.filter((e) => e.s.topic.startsWith(prefix)).map((e) => topic(e.s.topic, e.name))
  return [
    ...GROUPS.map((g) => ({ id: g.id, name: t(g.name), topics: [...g.topics.map((x) => topic(x.id, t(x.name), t(x.lead))), ...(g.id === 'server' ? added('tab:') : [])] })),
    { id: SCREENS_GROUP.id, name: t(SCREENS_GROUP.name), topics: added('screen:') },
  ]
    .map((g) => ({ ...g, topics: g.topics.filter((x): x is TopicShown => !!x) }))
    .filter((g) => g.topics.length)
})

function groupBy<T>(list: T[], key: (x: T) => string): Map<string, T[]> {
  const m = new Map<string, T[]>()
  for (const x of list) m.set(key(x), [...(m.get(key(x)) || []), x])
  return m
}

// ---------------------------------------------------------------- a setting's row

/** Where a setting is: "Account › Agent accounts", "shop › Settings" ("A
 *  project › Settings" while it isn't clear whose). */
function where(e: Entry): string {
  const at = pathOf(e.s.to)
  const screen = SCREENS.find(([to]) => at === to || at.startsWith(to + '/'))
  if (!screen) return ''
  const names = screen[1].flatMap((x) => {
    if (x[0] !== '{') return [t(x)]
    if (e.place) return [e.place.name]
    return e.kind === 'project' ? [t('A project')] : [] // (one of the list before it)
  })
  // (A tab another build adds: SCREENS has only what it is in.)
  if (e.s.id.startsWith('tab:')) names.push(e.name)
  return names.join(' › ')
}

/** Text with what is typed highlighted. */
function Hit({ text, words }: { text: string; words: string[] }) {
  const at = hitsIn(text, words)
  if (!at.length) return <>{text}</>
  return <>{highlightParts(text, at).map((p, i) => (p.hit ? <mark key={i} class="fz-hit">{p.text}</mark> : p.text))}</>
}

/** One setting: a link to it, or first the question for which project it is. */
function Row({ e, words, topic, onOpen, onPick }: { e: Entry; words: string[]; topic?: string; onOpen: (e: Entry) => void; onPick: (e: Entry) => void }) {
  const at = where(e)
  const inside = (
    <>
      <span class="set-name">
        <b>
          <Hit text={e.name} words={words} />
        </b>
        <span class="set-scope">{t(SCOPES[e.s.scope])}</span>
      </span>
      {e.hint && (
        <span class="set-hint">
          <Hit text={e.hint} words={words} />
        </span>
      )}
      {/* (The topic is left out where the screen is called the same.) */}
      <span class="set-where">{[topic, at].filter((x, i) => x && (i > 0 || !(' › ' + at).endsWith(' › ' + topic))).join(' · ')}</span>
    </>
  )
  return (
    <li>
      {e.to ? (
        <a class="set-row" data-id={e.s.id} href={e.to} onClick={() => onOpen(e)}>
          {inside}
        </a>
      ) : (
        <button type="button" class="set-row" data-id={e.s.id} aria-haspopup="dialog" onClick={() => onPick(e)}>
          {inside}
        </button>
      )}
    </li>
  )
}

// ---------------------------------------------------------------- for which project

const PICK: Record<Kind, { ask: () => string; find: () => string; none: () => string; opens: (name: string) => string; other: () => string }> = {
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
function PickPlace({ kind, places, title, onPick, onClose }: { kind: Kind; places: Place[]; title: string; onPick: (p: Place) => void; onClose: () => void }) {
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

const NONE: string[] = []
/** The rows of some settings, with the project they open for and the
 *  question for one where that isn't clear. */
function Rows({ list, words = NONE, topicOf, onOpen }: { list: Entry[]; words?: string[]; topicOf?: (e: Entry) => string; onOpen: (id: string) => void }) {
  const [ask, setAsk] = useState<{ kind: Kind; places: Place[]; title: string; e?: Entry } | null>(null)
  // The project (paddock, group) they open for, where there is another one to choose.
  const forOne = (['project', 'paddock', 'group'] as const).flatMap((kind) => {
    const own = list.filter((e) => e.kind === kind)
    const place = own.find((e) => e.place)?.place
    const places = [...new Map(own.flatMap((e) => e.places.map((p) => [p.id, p]))).values()]
    return place && places.length > 1 ? [{ kind, place, places }] : []
  })
  return (
    <>
      {forOne.map((x) => (
        <p key={x.kind} class="set-for dim small">
          {PICK[x.kind].opens(x.place.name)}{' '}
          <button type="button" class="link-btn" onClick={() => setAsk({ ...x, title: PICK[x.kind].ask() })}>
            {PICK[x.kind].other()}
          </button>
        </p>
      ))}
      <ul class="set-list">
        {list.map((e) => (
          <Row key={e.s.id} e={e} words={words} topic={topicOf?.(e)} onOpen={() => onOpen(e.s.id)} onPick={() => setAsk({ kind: e.kind!, places: e.places, title: `${e.name} · ${PICK[e.kind!].ask()}`, e })} />
        ))}
      </ul>
      {ask && (
        <PickPlace
          kind={ask.kind}
          places={ask.places}
          title={ask.title}
          onClose={() => setAsk(null)}
          onPick={(p) => {
            setAsk(null)
            if (ask.e) {
              onOpen(ask.e.s.id)
              go(addressOf(ask.e.s, p))
            } else lookedAt.value = { ...lookedAt.value, ...(ask.kind === 'project' ? { session: undefined, issue: undefined } : {}), [ask.kind]: p.id }
          }}
        />
      )}
    </>
  )
}

// ---------------------------------------------------------------- the screens

/** What is kept with the history entry, for coming back to it. */
interface Kept {
  q?: string
  /** The row last opened. */
  row?: string
}

/** The arrow keys go from row to row, and up from the first to the search box. */
function moveInRows(e: KeyboardEvent, box?: HTMLElement | null) {
  const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
  const at = (e.target as HTMLElement).closest?.<HTMLElement>('.set-row')
  if (!step || !at || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
  const rows = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('.set-row')]
  const to = rows[rows.indexOf(at) + step] || (step < 0 ? box : null)
  if (!to) return
  e.preventDefault()
  to.focus()
}

/** Back where one was, once the rows are there: on the row opened from here. */
function useKeptRow(ref: { current: HTMLElement | null }) {
  const [row] = useState(() => (keptHere() as Kept | undefined)?.row)
  useLayoutEffect(() => {
    if (row) ref.current?.querySelector<HTMLElement>(`.set-row[data-id="${CSS.escape(row)}"]`)?.focus()
  }, [])
  return row
}

export function SettingsPage({ topic }: { topic?: string }) {
  useEffect(() => void askGitHub(), [])
  if (!stateLoaded.value)
    return (
      <div class="page page-pad narrow set-page">
        <Head title={t('Settings')} />
        <Spinner />
      </div>
    )
  const x = topic && shown.value.flatMap((g) => g.topics).find((y) => y.id === topic)
  return x ? <TopicPage key={x.id} x={x} /> : <SettingsHome />
}

function Head({ title }: { title: string }) {
  return (
    <div class="page-head">
      <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
        <IBack size={20} />
      </button>
      <h1>{title}</h1>
    </div>
  )
}

/** One topic: its settings, each with whom it is for, to choose from. */
function TopicPage({ x }: { x: TopicShown }) {
  const rows = useRef<HTMLDivElement>(null)
  useKeptRow(rows)
  // "/" goes to the search, which is on Settings.
  useEffect(() => onSlash(() => go('#/settings')), [])
  return (
    <div class="page page-pad narrow set-page">
      <ToSettings />
      <Head title={x.name} />
      <p class="dim set-lead">{x.lead}</p>
      <div ref={rows} onKeyDown={(e) => moveInRows(e)}>
        <Rows list={x.entries} onOpen={(row) => keepHere({ row } satisfies Kept)} />
      </div>
    </div>
  )
}

/** Runs f when "/" is typed outside of a text field. It comes before the
 *  sidebar, where "/" goes to the projects' filter. */
function onSlash(f: () => void) {
  const key = (e: KeyboardEvent) => {
    if (!slashForFilter(e)) return
    e.preventDefault()
    f()
  }
  document.addEventListener('keydown', key, true)
  return () => document.removeEventListener('keydown', key, true)
}

function SettingsHome() {
  const [q, setQ] = useState(() => (keptHere() as Kept | undefined)?.q || '')
  const composing = useRef(false)
  const box = useRef<HTMLInputElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const kept = useKeptRow(body)
  const query = q.trim()

  // While a word is still being converted (か → 紙), it may find nothing yet:
  // what was found last stays.
  const search = useMemo(() => searchSettings(entries.value, query), [entries.value, query])
  const last = useRef(search)
  const results = search.found.length || !composing.current ? search : last.current
  last.current = results

  const type = (v: string) => {
    setQ(v)
    if (keeping.current) clearTimeout(keeping.current)
    // (Browsers take only so many changes of the history in a while.)
    keeping.current = window.setTimeout(() => keepHere({ q: v } satisfies Kept), 400)
  }
  const keeping = useRef(0)
  useEffect(() => () => clearTimeout(keeping.current), [])
  const opened = (row: string) => {
    clearTimeout(keeping.current)
    keepHere({ q, row } satisfies Kept)
  }

  useEffect(() => {
    // (Not on a phone, whose keyboard would cover the topics.)
    if (!kept && !isTouch) box.current?.focus()
    return onSlash(() => {
      box.current?.focus()
      box.current?.select()
    })
  }, [])

  const rows = () => body.current?.querySelector<HTMLElement>('.set-row')
  const onKey = (e: KeyboardEvent) => {
    if (e.isComposing || e.keyCode === 229) return // (Enter takes the word converted)
    if (e.key === 'ArrowDown') rows()?.focus()
    else if (e.key === 'Enter' && query) {
      if (isTouch) box.current?.blur() // away with the keyboard, over what was found
      else if (results.found.length) rows()?.click()
    } else if (e.key === 'Escape' && q) type('')
    else return
    e.preventDefault()
  }
  const topicOf = useMemo(() => {
    const names = new Map(shown.value.flatMap((g) => g.topics.map((x) => [x.id, x.name] as const)))
    return (e: Entry) => names.get(e.s.topic) || ''
  }, [shown.value])

  return (
    <div class="page page-pad narrow set-page">
      <Head title={t('Settings')} />
      <div class="set-search" role="search">
        <ISearch size={17} />
        <input
          ref={box}
          class="set-input"
          type="text"
          inputMode="search"
          enterkeyhint="search"
          value={q}
          placeholder={t('Find a setting')}
          aria-label={t('Find a setting')}
          aria-keyshortcuts="/"
          autocomplete="off"
          autocapitalize="off"
          autocorrect="off"
          spellcheck={false}
          onCompositionStart={() => (composing.current = true)}
          onCompositionEnd={(e) => {
            composing.current = false
            type((e.target as HTMLInputElement).value)
          }}
          onInput={(e) => type((e.target as HTMLInputElement).value)}
          onKeyDown={onKey}
        />
        {q ? (
          <button
            type="button"
            class="icon-btn"
            aria-label={t('Clear the search')}
            onClick={() => {
              type('')
              box.current?.focus()
            }}
          >
            <IX size={16} />
          </button>
        ) : (
          !narrow.value && !isTouch && <kbd class="side-filter-kbd">/</kbd>
        )}
      </div>
      <div ref={body} onKeyDown={(e) => moveInRows(e, box.current)}>
        {query ? <Results list={results.found} words={results.words} q={query} topicOf={topicOf} onOpen={opened} /> : <Topics onOpen={opened} />}
      </div>
    </div>
  )
}

function Results({ list, words, q, topicOf, onOpen }: { list: Entry[]; words: string[]; q: string; topicOf: (e: Entry) => string; onOpen: (id: string) => void }) {
  return (
    <>
      <p class="set-count dim small" role="status">
        {!list.length ? t('No setting for “{q}”.', { q }) : list.length === 1 ? t('1 setting') : t('{n} settings', { n: list.length })}
      </p>
      {list.length > 0 && <Rows list={list} words={words} topicOf={topicOf} onOpen={onOpen} />}
      <p class={list.length ? 'set-else dim small' : 'set-none'}>
        {list.length > 0 ? t('Not what you are looking for?') : t('Try another word, or look in the manual, which has what isn’t a setting too.')}{' '}
        <a href="#/help">{t('Look in the manual')}</a>
      </p>
    </>
  )
}

function Topics({ onOpen }: { onOpen: (id: string) => void }) {
  return (
    <div class="set-groups">
      {shown.value.map((g) => (
        <section key={g.id} class="set-group" aria-labelledby={'set-' + g.id}>
          <h2 id={'set-' + g.id}>{g.name}</h2>
          <ul class="set-list">
            {g.topics.map((x) => (
              <li key={x.id}>
                <a class="set-row set-topic" data-id={x.id} href={x.to || `#/settings/${x.id}`} onClick={() => onOpen(x.id)}>
                  <span class="grow">{x.name}</span>
                  <IChevron size={15} />
                </a>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
