// Screens and messages another build of Collie adds. The `@collie/modules`
// import resolves to modules-none.ts here (vite.config.ts, tsconfig.json),
// which adds nothing; another build points it at its own code. That code is
// loaded only once the user is signed in, so a build can serve it to
// signed-in users only.
import type { ComponentType } from 'preact'
import { signal } from '@preact/signals'

/** A screen at #/<path>/…: a row under Home and Schedules in the list, and
 *  the main pane. */
export interface Screen {
  path: string
  /** The row's title. */
  label: () => string
  /** What the row says after the title (a count, the next run…). */
  note?: () => string | null | undefined
  icon?: ComponentType<{ size?: number }>
  /** The main pane, with the rest of the address: #/<path>/a/b → ['a', 'b']. */
  view: ComponentType<{ rest: string[]; query: URLSearchParams }>
}

/** A tab of its own in Admin, at #/admin/<id> (before Activity). */
export interface AdminTab {
  id: string
  label: () => string
  view: ComponentType
}

/** A card on one of Collie's own screens. */
export interface Section {
  /** Where it goes: 'admin-updates' is Admin → Updates, above the version. */
  where: 'admin-updates'
  /** Tells the build's cards apart (adding one again replaces it). */
  id: string
  view: ComponentType
}

/** What a module's register gets. */
export interface ModuleAPI {
  addScreen(s: Screen): void
  addAdminTab(t: AdminTab): void
  addSection(s: Section): void
  /** WebSocket messages of type t (types Collie handles itself never come here). */
  onMessage(t: string, f: (m: any) => void): void
  /** Each state the server sends, with the fields the build adds; the
   *  latest one right away if there is one. */
  onState(f: (st: any) => void): void
}

export const screens = signal<Screen[]>([])
export const adminTabs = signal<AdminTab[]>([])
export const sections = signal<Section[]>([])

const messageHandlers = new Map<string, (m: any) => void>()
const stateHandlers: ((st: any) => void)[] = []
let lastState: any = null

const moduleAPI: ModuleAPI = {
  addScreen(s) {
    screens.value = [...screens.value.filter((x) => x.path !== s.path), s]
  },
  addAdminTab(a) {
    adminTabs.value = [...adminTabs.value.filter((x) => x.id !== a.id), a]
  },
  addSection(s) {
    sections.value = [...sections.value.filter((x) => x.where !== s.where || x.id !== s.id), s]
  },
  onMessage(t, f) {
    messageHandlers.set(t, f)
  },
  onState(f) {
    stateHandlers.push(f)
    if (lastState) f(lastState)
  },
}

let loading: Promise<void> | null = null

/** Loads the build's modules (once; again after a failure). */
export function loadModules(): Promise<void> {
  loading ??= import('@collie/modules')
    .then((m) => m.register(moduleAPI))
    .catch((e) => {
      loading = null
      console.error('collie modules:', e)
    })
  return loading
}

/** Hands a WebSocket message Collie doesn't handle to the module asking for it. */
export function moduleMessage(m: any) {
  const f = typeof m?.t === 'string' ? messageHandlers.get(m.t) : undefined
  if (typeof f === 'function') f(m)
}

/** Hands each state from the server to the modules. */
export function moduleState(st: any) {
  lastState = st
  for (const f of stateHandlers) f(st)
}
