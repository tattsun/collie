// Screens and messages another build of Collie adds. The `@collie/modules`
// import resolves to modules-none.ts here (vite.config.ts, tsconfig.json),
// which adds nothing; another build points it at its own code. That code is
// loaded only once the user is signed in, so a build can serve it to
// signed-in users only.
import type { ComponentType } from 'preact'
import { signal } from '@preact/signals'

/** What Settings (components/Settings.tsx) says of what a build adds, and
 *  finds it by. All of it is optional: with none, it is there and found by
 *  its name. */
export interface Described {
  /** What else people call it and what is on it, in any language, with
   *  spaces between: 'license contract ライセンス 契約'. Searched whatever the
   *  UI's language is, and never shown. */
  words?: string
  /** One line about it, shown under its name. */
  hint?: () => string
}

/** A screen at #/<path>/…: a row under Schedules in the sidebar (on a phone,
 *  under More), and the main pane. With more than two of them, the Room
 *  included, the sidebar folds them under "Tools (n)". */
export interface Screen extends Described {
  path: string
  /** The row's title. */
  label: () => string
  /** What the row says after the title (a count, the next run…). */
  note?: () => string | null | undefined
  icon?: ComponentType<{ size?: number }>
  /** The main pane, with the rest of the address: #/<path>/a/b → ['a', 'b']. */
  view: ComponentType<{ rest: string[]; query: URLSearchParams }>
}

/** Settings of the build's own, which only admins see, under Collie's of the
 *  topic they go with, or on a page of their own. What is typed there and not
 *  saved yet, kept as a draft (settingsDrafts.ts) under added/<id>/…, marks
 *  the topic in the list as not saved. */
export interface AdminTab extends Described {
  /** Without a topic, the page is at #/settings/<id>. (#/admin/<id>, where
   *  it used to be, leads there or to its topic.) */
  id: string
  label: () => string
  view: ComponentType
  /** The topic of Settings it goes with: 'github', 'env', 'users',
   *  'resources'… (GROUPS in settingsIndex.ts). Without one it is a topic
   *  of its own, under the server's. */
  topic?: string
}

/** A card on one of Collie's own screens. */
export interface Section extends Described {
  /** Where it goes: 'admin-updates' is Settings → Updates, above the version. */
  where: 'admin-updates'
  /** Tells the build's cards apart (adding one again replaces it). */
  id: string
  /** What Settings calls it: its id, without one. */
  label?: () => string
  view: ComponentType
}

/** A piece of music to pick from in the Room's sound menu (room/sound.ts). */
export interface MusicTrack {
  /** Tells the build's pieces apart (adding one again replaces it). */
  id: string
  label: () => string
  /** The file, fetched once someone picks it; it is played in a loop. */
  url: string
}

/** What a module's register gets. */
export interface ModuleAPI {
  addScreen(s: Screen): void
  addAdminTab(t: AdminTab): void
  addSection(s: Section): void
  addMusic(m: MusicTrack): void
  /** WebSocket messages of type t (types Collie handles itself never come here). */
  onMessage(t: string, f: (m: any) => void): void
  /** Each state the server sends, with the fields the build adds; the
   *  latest one right away if there is one. */
  onState(f: (st: any) => void): void
}

export const screens = signal<Screen[]>([])
export const adminTabs = signal<AdminTab[]>([])
export const sections = signal<Section[]>([])
export const music = signal<MusicTrack[]>([])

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
  addMusic(m) {
    music.value = [...music.value.filter((x) => x.id !== m.id), m]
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
