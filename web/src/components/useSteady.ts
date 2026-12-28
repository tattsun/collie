// A list whose rows move as news comes in, held still while someone is at
// it: the row under a finger or the pointer must not be swapped for another
// just before it is pressed.
import type { RefObject } from 'preact'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'

const FINGER = 10_000 // ms a finger on the list holds it, at most
const LIFTED = 800 // ms it is held after the finger left (it scrolled, and may tap next)
const POINTER = 4000 // ms a pointer that rests on the list holds it: left there, news still gets in
const KEYS = 2000 // ms a key pressed in the list holds it
/** After it moved all the same, ms in which pressing a row that came from
 *  elsewhere does nothing: whoever presses it saw another one there. */
const SWAPPED = 350

/** rows: what in the box (the list) moves and is pressed. */
export function useSteady(box: RefObject<HTMLElement | null>, rows: string) {
  const h = useRef({ until: 0, timer: 0, behind: false, news: false, order: [] as Element[], swapped: 0, from: 0 }).current
  const [, render] = useState(0)

  useEffect(() => {
    const el = box.current!
    const check = () => {
      clearTimeout(h.timer)
      const left = h.until - Date.now()
      h.timer = left > 0 ? window.setTimeout(check, left) : 0
      if (left > 0 || !h.behind) return
      h.behind = false
      render((n) => n + 1)
    }
    const hold = (ms: number) => {
      h.until = Date.now() + ms
      if (!h.timer) h.timer = window.setTimeout(check, ms)
    }
    const free = (ms: number) => {
      h.until = Date.now() + ms
      check()
    }
    // (Fingers have their touches: their pointer events end when the list starts to scroll.)
    const pointer = (e: PointerEvent) => e.pointerType !== 'touch' && hold(POINTER)
    const press = (e: MouseEvent) => {
      // (detail is 0 from the keyboard: its focus moves with its row.)
      if (!e.detail || Date.now() > h.swapped) return
      const row = (e.target as Element).closest(rows)
      if (!row || h.order.indexOf(row) < h.from) return
      e.preventDefault()
      e.stopPropagation()
    }
    const on: [string, (e: any) => void][] = [
      ['pointermove', pointer],
      ['pointerdown', pointer],
      ['wheel', () => hold(POINTER)],
      ['pointerleave', (e: PointerEvent) => e.pointerType !== 'touch' && free(0)],
      ['touchstart', () => hold(FINGER)],
      ['touchend', () => free(LIFTED)],
      ['touchcancel', () => free(LIFTED)],
      ['keydown', () => hold(KEYS)],
    ]
    for (const [k, f] of on) el.addEventListener(k, f, { passive: true })
    el.addEventListener('click', press, true)
    return () => {
      clearTimeout(h.timer)
      for (const [k, f] of on) el.removeEventListener(k, f)
      el.removeEventListener('click', press, true)
    }
  }, [])

  // A row that moves loses the focus (the browser takes it as removed and
  // put back): it gets it again.
  const at = document.activeElement
  const focused = at && box.current?.contains(at) ? (at as HTMLElement) : null
  useLayoutEffect(() => {
    const now = [...box.current!.querySelectorAll(rows)]
    if (h.news) {
      const from = now.findIndex((el, i) => el !== h.order[i])
      if (from >= 0) {
        h.from = from
        h.swapped = Date.now() + SWAPPED
      }
    }
    h.news = false
    h.order = now
    if (focused?.isConnected && document.activeElement === document.body) focused.focus({ preventScroll: true })
  })

  return {
    /** Whether the rows are to stay where they are; asked on each render. The list renders again once they may move. */
    held: () => (h.behind = Date.now() < h.until),
    /** This render may move rows without anyone here having asked for it. */
    news: () => {
      h.news = true
    },
  }
}
