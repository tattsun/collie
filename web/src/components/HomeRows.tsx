import { signal } from '@preact/signals'
import type { Paddock, Project, Session } from '../types'
import { homeProject, paddockHomes, paddocks, projects, route, sessionById, sessions, waitsForAnswer, type Route } from '../store'
import { cls } from '../util'
import { t } from '../i18n'
import { IChevron, IGlobe, IHome, ILock, Spinner } from './icons'
import { StatusDot } from './ui'
import { openPaddockHome } from './Paddocks'

// Home in the sidebar, one line, with my Homes in paddocks folded under it:
// one per customer can be many. Folded, the list still shows the ones that
// wait for me and the one I am in. On a phone the fold is on the default
// Home's page instead (the sidebar's Home is the tab bar's).

const KEY = 'collie.paddocks'
/** Whether all my paddocks' Homes are listed (each device remembers it). */
export const paddocksOpen = signal(localStorage.getItem(KEY) === '1')

function setOpen(on: boolean) {
  paddocksOpen.value = on
  localStorage.setItem(KEY, on ? '1' : '0')
}

const busy = (s: Session) => s.status === 'running' || s.status === 'starting' || !!s.tasks?.length

/** Whether the screen is in this Home: its page, a conversation in it, or a new one there. */
function inHome(r: Route, id: string): boolean {
  switch (r.name) {
    case 'project':
      return r.id === id
    case 'session':
      return sessionById.value.get(r.id || '')?.projectId === id
    case 'new':
      return r.query.get('project') === id
    default:
      return false
  }
}

/** Paddocks that hold a project I see, or my Home already: their Homes. */
function homesShown(): Paddock[] {
  return paddocks.value
    .filter((pd) => projects.value.some((p) => p.paddock === pd.id) || paddockHomes.value.some((h) => h.paddock === pd.id))
    .sort((a, b) => a.name.localeCompare(b.name))
}

// Home: chats outside any project, whose agent coordinates the projects.
function HomeRow({ h }: { h: Project }) {
  const mine = sessions.value.filter((s) => s.projectId === h.id && !s.archived)
  const waiting = mine.some(waitsForAnswer)
  const working = mine.some(busy)
  return (
    <a href={`#/p/${h.id}`} class={cls('prow home-row', inHome(route.value, h.id) && 'active')} title={t('Talk about anything · coordinate your projects')}>
      <IHome size={16} />
      <span class="srow-title">{t('Home')}</span>
      {waiting ? <StatusDot status="waiting" /> : working ? <Spinner size={12} /> : null}
    </a>
  )
}

/** Opens and folds the list of my Homes in paddocks: a line above it or, at
 *  the end of Home's row, a word. */
function PaddockFold({ list, n, end }: { list: string; n: number; end?: boolean }) {
  const open = paddocksOpen.value
  const chevron = <IChevron size={12} class="chev" />
  return (
    <button type="button" class={cls('pd-fold-head', end && 'end')} aria-expanded={open} aria-controls={list} onClick={() => setOpen(!open)}>
      {!end && chevron}
      <span class="grow">{end ? t('Paddocks {n}', { n }) : t('Paddocks ({n})', { n })}</span>
      {end && chevron}
    </button>
  )
}

/** My Homes in paddocks, one line each: all of them when open; folded,
 *  those waiting for me and the one I am in. */
function PaddockRows({ id, shown }: { id: string; shown: Paddock[] }) {
  const r = route.value
  const rows = shown.map((pd) => {
    const h = paddockHomes.value.find((x) => x.paddock === pd.id)
    const convs = h ? sessions.value.filter((s) => s.projectId === h.id && !s.archived) : []
    return { pd, h, waiting: convs.some(waitsForAnswer), working: convs.some(busy), here: !!h && inHome(r, h.id) }
  })
  const list = paddocksOpen.value ? rows : rows.filter((x) => x.waiting || x.here)
  return (
    <div id={id} class="pd-rows">
      {list.map(({ pd, h, waiting, working, here }) => {
        const wide = pd.homeNet === 'internet'
        const name = t('Home · {name}', { name: pd.name }) + ' · ' + (wide ? t('Whole internet') : t('Allowlist'))
        return (
          <a
            key={pd.id}
            href={h ? `#/p/${h.id}` : undefined}
            role="link"
            tabIndex={0}
            class={cls('pd-row', here && 'active')}
            title={name}
            aria-label={name}
            aria-current={here ? 'page' : undefined}
            onClick={(e) => {
              // My Home there is made the first time I open it.
              if (h) return
              e.preventDefault()
              openPaddockHome(pd.id)
            }}
            onKeyDown={(e) => {
              if (!h && e.key === 'Enter') openPaddockHome(pd.id)
            }}
          >
            {wide ? <IGlobe size={13} /> : <ILock size={13} />}
            <span class="pd-row-name">{pd.name}</span>
            {waiting ? <StatusDot status="waiting" /> : working ? <Spinner size={11} /> : null}
          </a>
        )
      })}
    </div>
  )
}

/** My Homes in paddocks under "Paddocks (n)", on a line of its own. */
export function PaddockHomes({ page }: { page?: boolean }) {
  const shown = homesShown()
  if (!shown.length) return null
  const id = page ? 'pd-homes-page' : 'pd-homes-side'
  return (
    <div class={cls('pd-fold', page && 'page')}>
      <PaddockFold list={id} n={shown.length} />
      <PaddockRows id={id} shown={shown} />
    </div>
  )
}

/** The sidebar's Home: the row, with the fold of my paddocks' Homes at its
 *  end (a button beside the link, not in it), and those under it. */
export function HomeBox() {
  const h = homeProject.value
  const shown = homesShown()
  if (!h && !shown.length) return null
  return (
    <div class="home-box">
      {h ? (
        <>
          <div class="home-line">
            <HomeRow h={h} />
            {shown.length > 0 && <PaddockFold list="pd-homes-side" n={shown.length} end />}
          </div>
          {shown.length > 0 && <PaddockRows id="pd-homes-side" shown={shown} />}
        </>
      ) : (
        <PaddockHomes />
      )}
    </div>
  )
}
