import { signal } from '@preact/signals'
import { useEffect } from 'preact/hooks'
import type { JSX } from 'preact'
import { attention, epicById, homeChat, homeProject, issueById, paddockHomes, parentOf, parseHash, projectById, route, sessionById, sessions, switchTo, updateStatus, type Route } from '../store'
import { t } from '../i18n'
import { cls, isTouch } from '../util'
import { IClock, IHome, IIssues, IList, IMore } from './icons'
import { issuesForMe } from './Issues'
import { hasUnreadNotes } from '../relnotes'

// The phone's tab bar (narrow screens only; wide ones have the sidebar). It
// stays on every screen, under a session's message box too, and steps aside
// only while the on-screen keyboard is up.

export type Tab = 'sessions' | 'home' | 'issues' | 'schedules' | 'more'

/** The tab a screen belongs to: by what the screen is, not where it was opened from. */
export function tabOf(r: Route): Tab {
  const h = homeProject.value
  switch (r.name) {
    case 'project':
      return (h && r.id === h.id) || paddockHomes.value.some((x) => x.id === r.id) ? 'home' : 'sessions'
    case 'session': {
      const s = sessionById.value.get(r.id || '')
      return s && homeChat(s) ? 'home' : 'sessions'
    }
    case 'new': {
      const pid = r.query.get('project')
      return (h && pid === h.id) || paddockHomes.value.some((x) => x.id === pid) ? 'home' : 'sessions'
    }
    case 'issues':
    case 'issue':
    case 'epic':
      return 'issues'
    case 'schedules':
      return 'schedules'
    case 'more':
    case 'room':
    case 'account':
    case 'groups':
    case 'admin':
    case 'help':
    case 'module':
      return 'more'
    default:
      return 'sessions'
  }
}

/** A tab's first screen. */
function rootOf(tab: Tab): string {
  switch (tab) {
    case 'home':
      return homeProject.value ? `#/p/${homeProject.value.id}` : '#/'
    case 'issues':
      return '#/issues'
    case 'schedules':
      return '#/schedules'
    case 'more':
      return '#/more'
    default:
      return '#/'
  }
}

// The screen each tab was last on, for going back to it (this tab of the browser only).
const KEY = 'collie.tabs'
const last: Partial<Record<Tab, string>> = (() => {
  try {
    return JSON.parse(sessionStorage.getItem(KEY) || '{}')
  } catch {
    return {}
  }
})()

/** Whether a remembered screen still has something to show. */
function alive(hash: string): boolean {
  const r = parseHash(hash)
  switch (r.name) {
    case 'session':
      return sessionById.value.has(r.id || '')
    case 'project':
      return projectById.value.has(r.id || '')
    case 'issue':
      return issueById.value.has(r.id || '')
    case 'epic':
      return epicById.value.has(r.id || '')
    default:
      return true
  }
}

function open(tab: Tab) {
  const r = route.value
  if (tab === tabOf(r)) {
    // The open tab again: to its first screen, and there to the top.
    if (parentOf(r) === '') {
      for (const el of document.querySelectorAll<HTMLElement>('.app .side-scroll, .app .main .page')) el.scrollTo({ top: 0, behavior: 'smooth' })
    } else switchTo(rootOf(tab))
    return
  }
  const saved = last[tab]
  switchTo(saved && alive(saved) ? saved : rootOf(tab))
}

// ---------------------------------------------------------------- keyboard

/** The on-screen keyboard is (probably) up: a text field has the focus on a
 *  touch screen. The tab bar steps aside so the field sits on the keyboard. */
export const typing = signal(false)

function isText(el: Element | null): boolean {
  if (el instanceof HTMLTextAreaElement) return !el.readOnly && !el.disabled
  if (el instanceof HTMLInputElement)
    return !el.readOnly && !el.disabled && !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file', 'image', 'hidden'].includes(el.type)
  return el instanceof HTMLElement && el.isContentEditable
}

if (isTouch) {
  const height = () => window.visualViewport?.height ?? window.innerHeight
  // The view's height without the keyboard: measured whenever no field has the focus.
  let full = height()
  const check = (focused: boolean) => {
    const h = height()
    if (!isText(document.activeElement)) {
      full = h
      typing.value = false
      return
    }
    // A field just got the focus: the keyboard is on its way. Later, the
    // view's height tells: Android's back button hides the keyboard and
    // leaves the field focused.
    typing.value = focused || h < full - 120
  }
  document.addEventListener('focusin', () => check(true))
  // Focus moving between two fields passes through the body: look once it has landed.
  document.addEventListener('focusout', () => setTimeout(() => check(false), 0))
  ;(window.visualViewport ?? window).addEventListener('resize', () => check(false))
}

// ---------------------------------------------------------------- the bar

function TabButton({ tab, label, icon, badge, dot, on }: { tab: Tab; label: string; icon: JSX.Element; badge?: number; dot?: boolean; on: boolean }) {
  return (
    <button type="button" class={cls('tabbar-btn', on && 'on')} aria-current={on ? 'page' : undefined} onClick={() => open(tab)}>
      <span class="tabbar-icon">
        {icon}
        {!!badge && <span class="badge">{badge}</span>}
        {!badge && dot && <span class="tabbar-dot" />}
      </span>
      <span class="tabbar-label">{label}</span>
    </button>
  )
}

export function TabBar() {
  const r = route.value
  const tab = tabOf(r)
  // Remember where each tab is, for coming back to it.
  useEffect(() => {
    last[tab] = location.hash || '#/'
    try {
      sessionStorage.setItem(KEY, JSON.stringify(last))
    } catch {
      /* private mode: in memory only */
    }
  }, [r, tab])
  const h = homeProject.value
  const waiting = attention.value.filter((s) => s.status === 'waiting').length
  const homeWaiting = h ? sessions.value.filter((s) => homeChat(s) && !s.archived && s.status === 'waiting').length : 0
  const u = updateStatus.value
  return (
    <nav class={cls('tabbar', !h && 'four')} aria-label={t('Sections')}>
      <TabButton tab="sessions" label={t('Sessions')} icon={<IList size={22} />} badge={waiting} on={tab === 'sessions'} />
      {h && <TabButton tab="home" label={t('Home')} icon={<IHome size={22} />} badge={homeWaiting} on={tab === 'home'} />}
      <TabButton tab="issues" label={t('Issues')} icon={<IIssues size={22} />} badge={issuesForMe()} on={tab === 'issues'} />
      <TabButton tab="schedules" label={t('Schedules')} icon={<IClock size={22} />} on={tab === 'schedules'} />
      <TabButton tab="more" label={t('More')} icon={<IMore size={22} />} dot={(!!u && (u.available || !!u.phase)) || hasUnreadNotes.value} on={tab === 'more'} />
    </nav>
  )
}
