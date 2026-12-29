// Going to a place on a settings screen, from Settings or a link: the
// address has ?at= and the mark (data-at) of a card or a field there
// (settingsIndex.ts), which store.ts takes out of it. The place is brought
// into view, has the focus and stands out for a moment.
//
// The screens load what they show, each card on its own, so the place may
// come only after a while, and what comes in above it then moves it: it is
// waited for, and kept in view until it is still or one does something.
import { useEffect, useLayoutEffect, useRef } from 'preact/hooks'
import { jumpTo, toast } from './store'
import { t } from './i18n'
import { SETTINGS } from './settingsIndex'

/** How long it is waited for, after how long that is said not to be there,
 *  and how long for a likelier one when only the one it falls back to is. */
const WAIT = 15_000
const SAY = 5000
const LIKELIER = 1200
/** How long it is kept in view, and stands out (as long as the animation in styles.css). */
const KEEP = 3000
const FLASH = 2600

const find = (mark: string) => {
  for (const el of document.querySelectorAll<HTMLElement>(`.main [data-at~="${CSS.escape(mark)}"]`)) if (el.offsetHeight) return el
  return null
}

/** What the setting with these marks on this screen is called, for saying that it isn't there. */
function nameOf(marks: string[]) {
  const here = location.hash.replace(/\?.*/, '').split('/')
  return SETTINGS.find((s) => {
    const [to, at] = s.to.split('?at=')
    const parts = to.split('/')
    return at === marks.join(',') && parts.length === here.length && parts.every((x, i) => x === here[i] || x[0] === '{')
  })?.name
}

/** Whether one is typing on the screen already: then nothing is taken from under their hands. */
const typing = () => !!document.activeElement?.closest('.main :is(input, textarea, select), dialog, [role="dialog"]')

function go(marks: string[]): () => void {
  let el: HTMLElement | null = null
  const timers: number[] = []
  const after = (ms: number, f: () => void) => timers.push(window.setTimeout(f, ms))
  let settled = marks.length < 2 // (only one to look for)
  let steady = true

  const align = () => {
    if (!el || !steady) return
    // A field with what is around it; a card longer than that from its top.
    const room = el.closest('.page, .tab-body')?.clientHeight || innerHeight
    el.scrollIntoView({ block: el.offsetHeight > room * 0.6 ? 'start' : 'center' })
  }
  const show = (found: HTMLElement) => {
    el?.removeAttribute('data-flash')
    el = found
    el.setAttribute('data-flash', '')
    if (typing()) return (steady = false)
    if (el.tabIndex < 0 && !el.hasAttribute('tabindex')) {
      el.tabIndex = -1
      el.addEventListener('blur', () => found.removeAttribute('tabindex'), { once: true })
    }
    el.focus({ preventScroll: true })
    align()
  }
  const missing = () => {
    const name = nameOf(marks)
    if (name) toast(t('“{name}” has nothing to show right now.', { name: t(name) }))
  }
  const look = () => {
    if (el?.isConnected) return
    const first = find(marks[0])
    if (first) settled = true
    const found = first || (settled ? marks.map(find).find((x) => x) : null)
    if (!found) {
      if (!settled && marks.some(find)) after(LIKELIER, () => ((settled = true), look()))
      return
    }
    const again = !!el
    show(found)
    if (again) return
    for (let at: Element | null = found; at && !at.matches('.main'); at = at.parentElement) for (const x of at.parentElement?.children || []) sized.observe(x)
    after(KEEP, () => ((steady = false), sized.disconnect(), seen.disconnect()))
    after(FLASH, () => el?.removeAttribute('data-flash'))
    if (!first) missing()
  }
  // What comes in or grows above it moves it.
  const sized = new ResizeObserver(align)
  const seen = new MutationObserver(() => {
    look()
    align()
  })
  // (Whoever does something decides from there on.)
  const hands = () => (steady = !el)
  const events = ['pointerdown', 'wheel', 'touchmove', 'keydown'] as const
  for (const e of events) addEventListener(e, hands, { passive: true, capture: true })

  seen.observe(document.querySelector('.main') || document.body, { childList: true, subtree: true })
  look()
  after(SAY, () => !el && missing())
  after(WAIT, () => !el && seen.disconnect())
  return () => {
    for (const x of timers) clearTimeout(x)
    for (const e of events) removeEventListener(e, hands, { capture: true })
    seen.disconnect()
    sized.disconnect()
    el?.removeAttribute('data-flash')
  }
}

/** Goes to the place the address asked for, once the screen is drawn. */
export function Jump() {
  const marks = jumpTo.value
  const stop = useRef<(() => void) | null>(null)
  // (Left at once: the next screen may have a place with the same mark, which
  // nobody asked for.)
  useLayoutEffect(() => () => stop.current?.(), [marks])
  useEffect(() => {
    if (marks) stop.current = go(marks)
  }, [marks])
  return null
}
