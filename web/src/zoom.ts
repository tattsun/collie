// The sums behind zooming a picture in a box that scrolls (useZoom.ts), and
// what a finger on it means: a double tap, or a swipe to the next picture.

type Point = { x: number; y: number }

/** The scale at which w × h fits into the room there is, up to most. */
export const fitScale = (room: { w: number; h: number }, w: number, h: number, most: number) => Math.min(most, room.w / w, room.h / h)

export const clamp = (z: number, min: number, max: number) => Math.min(Math.max(z, min), max)

/** Along one axis: which pixel of the picture is at the point at of the
 *  box, with the box scrolled by scroll, the picture offset from the start
 *  of what scrolls, and shown at scale. */
export const pixelAt = (at: number, scroll: number, offset: number, scale: number) => (scroll + at - offset) / scale

/** How far to scroll for that pixel to be at that point (the reverse). */
export const scrollFor = (pixel: number, at: number, offset: number, scale: number) => pixel * scale + offset - at

/** Two fingers: how far apart they are, and the point between them. */
export const between = (a: Point, b: Point) => ({ d: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 })

/** How far an image zooms, from the scale it fits the screen at: to five
 *  times that, as far as browsers zoom a page, or until each of its pixels
 *  takes two of the page's. */
export const imageMax = (fit: number) => Math.max(5 * fit, 2)
/** What a double tap zooms an image to. */
export const imageTap = (fit: number) => 2.5 * fit
/** So near to fitting that it is taken to fit. */
export const fits = (z: number, fit: number) => z < fit * 1.02

const TAP_MS = 300 // from down to up, and from one tap to the next
const TAP_MOVE = 10 // px a finger may move in a tap
const TAP_APART = 40 // px between the two taps

/** Tells double taps (and double clicks) from the pointer's ups and downs. */
export function doubleTaps() {
  let down: (Point & { t: number }) | null = null
  let last: (Point & { t: number }) | null = null
  const near = (a: Point, b: Point, px: number) => Math.hypot(a.x - b.x, a.y - b.y) <= px
  return {
    down(x: number, y: number, t: number) {
      down = { x, y, t }
    },
    /** The finger went up: whether that ends a double tap. */
    up(x: number, y: number, t: number): boolean {
      const d = down
      down = null
      const at = { x, y, t }
      if (!d || t - d.t > TAP_MS || !near(d, at, TAP_MOVE)) {
        last = null
        return false
      }
      const twice = !!last && d.t - last.t <= TAP_MS && near(last, at, TAP_APART)
      last = twice ? null : at
      return twice
    },
    /** It was no tap: a scroll, a second finger. */
    drop() {
      down = last = null
    },
  }
}

/** A finger's way across the screen: 1 for the next picture, -1 for the
 *  one before, 0 when it was no swipe. */
export const swipe = (dx: number, dy: number) => (Math.abs(dx) > 60 && Math.abs(dx) > 2 * Math.abs(dy) ? (dx < 0 ? 1 : -1) : 0)
