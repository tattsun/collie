// The row of the session on screen goes up its list as things happen in it:
// out of sight, where the list is scrolled down. The list then follows, just
// as far as it takes to show the row.
import type { RefObject } from 'preact'
import { useEffect, useLayoutEffect, useRef } from 'preact/hooks'

/** box: the list, in what scrolls it. id: the session on screen, if one is.
 *  asked: what the list is to show, and order: its rows as they are about
 *  to be drawn. A row that was out of sight already stays there, and so does
 *  one that goes because someone asked for another list. */
export function useInSight(box: RefObject<HTMLElement | null>, id: string | undefined, asked: string, order: string) {
  const h = useRef({ id: undefined as string | undefined, asked, order, seen: false, at: '', owed: false, pressed: '' }).current
  // (There may be two: under Needs you, and in its place.)
  const rows = () => [...(box.current?.querySelectorAll<HTMLElement>(`a[href="#/s/${h.id}"]`) || [])]
  /** Where its rows are, and whether one is in sight, in part or whole; undefined while the list isn't shown (a phone showing the session). */
  const look = () => {
    const b = box.current?.parentElement?.getBoundingClientRect()
    if (!b?.height) return undefined
    const all = rows().map((el) => el.getBoundingClientRect())
    return {
      at: all.map((r) => Math.round(r.top)).join(),
      part: all.some((r) => r.bottom > b.top && r.top < b.bottom),
      whole: all.some((r) => r.top >= b.top && r.bottom <= b.bottom),
    }
  }

  useEffect(() => {
    const press = (e: MouseEvent) => (h.pressed = (e.target as Element).closest('a')?.getAttribute('href') || '')
    const el = box.current!
    el.addEventListener('click', press)
    return () => el.removeEventListener('click', press)
  }, [])

  // On a phone, the session just left counts until the list is back.
  const now = id || (h.owed ? h.id : undefined)
  const moves = now !== h.id || order !== h.order
  if (moves && now) {
    // Where it is before the rows move, so in the render: only when they are
    // about to, as it reads the layout.
    const other = now !== h.id
    h.id = now
    const was = look()
    // (The list that isn't shown any more had the row that was pressed in it.)
    h.seen = asked === h.asked && (was ? was.part : other ? h.pressed === `#/s/${now}` : h.seen)
    h.at = was?.at || ''
    if (other) h.pressed = ''
  }
  h.id = now
  h.asked = asked
  h.order = order

  useLayoutEffect(() => {
    if (!h.id || !h.seen || !(moves || h.owed)) return
    const is = look()
    h.owed = !is
    if (is && !is.whole && is.at !== h.at) rows().at(-1)?.scrollIntoView({ block: 'nearest' })
  })
}
