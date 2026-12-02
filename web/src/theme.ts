// The color theme. Each user picks one; it is saved with their preferences
// on the server, so it follows them to every device, and cached on this
// device so that public/theme-init.js puts it on the page before the first
// paint. The colors themselves are CSS (styles.css, themes.css), selected by
// <html data-theme>.
import { signal } from '@preact/signals'
import { t } from './i18n'

/** What the picker offers, in order ('system' follows the device's light or dark mode). */
export const THEMES = [
  { id: 'system' },
  { id: 'light' },
  { id: 'dark' },
  { id: 'hearth' },
  { id: 'harbor' },
  { id: 'moss' },
  { id: 'linen' },
  { id: 'petal' },
  { id: 'glacier' },
  { id: 'contrast' },
] as const

export type ThemeId = (typeof THEMES)[number]['id']

export function themeName(id: ThemeId): string {
  switch (id) {
    case 'system':
      return t('System')
    case 'light':
      return t('Light')
    case 'dark':
      return t('Dark')
    case 'hearth':
      return t('Hearth')
    case 'harbor':
      return t('Harbor')
    case 'moss':
      return t('Moss')
    case 'linen':
      return t('Linen')
    case 'petal':
      return t('Petal')
    case 'glacier':
      return t('Glacier')
    case 'contrast':
      return t('High contrast')
  }
}

const KEY = 'collie.theme'
const lightMode = matchMedia('(prefers-color-scheme: light)')
const known = (id: unknown): id is ThemeId => THEMES.some((x) => x.id === id)

function stored(): ThemeId {
  try {
    const v = localStorage.getItem(KEY)
    if (known(v)) return v
  } catch {
    /* storage blocked */
  }
  return 'system'
}

/** The theme I chose. */
export const theme = signal<ThemeId>(stored())
/** The theme on the page: the chosen one, with System as light or dark. */
export const shownTheme = signal<Exclude<ThemeId, 'system'>>('dark')

function paint() {
  const id = theme.value === 'system' ? (lightMode.matches ? 'light' : 'dark') : theme.value
  const root = document.documentElement
  root.dataset.theme = id
  // The phone's status bar and the browser's toolbar take the page's color.
  const bg = getComputedStyle(root).getPropertyValue('--bg').trim()
  if (bg) for (const m of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) m.content = bg
  shownTheme.value = id
}
paint()
lightMode.addEventListener('change', () => theme.value === 'system' && paint())

function show(id: ThemeId) {
  try {
    localStorage.setItem(KEY, id)
  } catch {
    /* storage blocked: this page still shows it */
  }
  if (id === theme.value) return
  theme.value = id
  paint()
}

let saving = false
let next: ThemeId | null = null

/** The theme saved for me on the server (from the state and my other devices' changes). */
export function themeFromServer(id: string | undefined) {
  // While my own choice is on its way, an earlier one coming back must not
  // flip the page.
  if (!saving) show(known(id) ? id : 'system')
}

/**
 * Shows a theme at once, remembers it on this device and saves it with
 * save, one request at a time: quick taps save only the last.
 */
export async function chooseTheme(id: ThemeId, save: (id: ThemeId) => Promise<unknown>) {
  show(id)
  next = id
  if (saving) return
  saving = true
  try {
    while (next) {
      const v = next
      next = null
      await save(v)
    }
  } finally {
    saving = false
    next = null
  }
}
