// The sidebar, put away: on wide screens its button, or Ctrl+B (⌘B), takes it
// off the screen and the page has the whole width. This browser remembers it.
// Phones have no sidebar next to the page, so nothing of this shows there,
// and a window made narrow and wide again has it as it was.
import { effect, signal } from '@preact/signals'
import { narrow } from './store'
import { isApple } from './util'

const KEY = 'collie.side'

export const sideClosed = signal(localStorage.getItem(KEY) === 'closed')

// What styles.css goes by. It is on the page before the first render (a
// reload doesn't show the sidebar and then take it away), and changes at
// once: what comes back can have the focus right after.
effect(() => {
  document.documentElement.toggleAttribute('data-side-closed', sideClosed.value)
})

/** The ids of the sidebar and of the buttons that put it away and bring it back. */
export const SIDE = 'sidebar'
export const SIDE_CLOSE = 'side-close'
export const SIDE_OPEN = 'side-open'

function setSide(closed: boolean) {
  const at = document.activeElement
  sideClosed.value = closed
  localStorage.setItem(KEY, closed ? 'closed' : 'open')
  // Focus that was on what is gone now goes to the button that undoes it;
  // anywhere else (the message box), it stays.
  if (closed && document.getElementById(SIDE)?.contains(at)) document.getElementById(SIDE_OPEN)?.focus()
  if (!closed && at?.id === SIDE_OPEN) document.getElementById(SIDE_CLOSE)?.focus()
}

export const toggleSide = () => setSide(!sideClosed.value)

/** For what is about to show or use something in the sidebar. */
export function showSide() {
  if (sideClosed.value && !narrow.value) setSide(false)
}

/** Whether a dialog, or a panel like one, is open. */
export const dialogOpen = () => !!document.querySelector('.modal-bg, [role="dialog"]')

/** The shortcut, as the buttons' tooltips say it and as aria-keyshortcuts has it. */
export const SIDE_KEY = isApple ? '⌘B' : 'Ctrl+B'
export const SIDE_ARIA_KEY = isApple ? 'Meta+B' : 'Control+B'

/**
 * The shortcut. It works while typing too: in a text field, neither key does
 * anything (on Apple devices Ctrl+B moves the cursor back, hence ⌘B there).
 * Not in a terminal, where Ctrl+B is tmux's prefix and the shell's own (⌘B
 * means nothing to those), nor with a dialog open: some are in the sidebar
 * and would go with it.
 */
export function sideKey(e: KeyboardEvent) {
  if (e.key.toLowerCase() !== 'b' || e.shiftKey || e.altKey || e.defaultPrevented) return
  if (isApple ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey) return
  if (narrow.value || dialogOpen()) return
  if (!isApple && (e.target as Element | null)?.closest?.('.xterm')) return
  e.preventDefault() // Firefox has its bookmarks on this key
  if (!e.repeat) toggleSide()
}

/** Whether the "/" typed is the shortcut to the filter: not while typing somewhere, nor with a dialog open. */
export function slashForFilter(e: KeyboardEvent): boolean {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return false
  const el = e.target as HTMLElement | null
  if (el?.closest?.('input, textarea, select, [contenteditable]:not([contenteditable="false"]), .xterm')) return false
  return !dialogOpen()
}
