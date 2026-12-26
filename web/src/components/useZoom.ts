// A picture zoomed by itself, in a box (the stage) that scrolls once it is
// larger: with a pinch, ctrl and the wheel, a trackpad's pinch, or + − 0.
// Shared by diagrams (DiagramView.tsx) and images (Media.tsx).
import { useEffect, useRef } from 'preact/hooks'
import { between, clamp, pixelAt, scrollFor } from '../zoom'

export interface ZoomOf {
  /** How far out and in it goes. */
  limits: () => [number, number]
  /** The scale it is shown at: pixels on screen for each of its own (0
   *  until it is laid out). */
  scale: () => number
  /** Lays it out at another. */
  show: (img: HTMLImageElement, scale: number) => void
  /** In a pinch, what was between the fingers as it began stays there, also
   *  when they move: the picture comes along. Without it each move zooms
   *  around where they are then. */
  follow?: boolean
}

export function useZoom(of: ZoomOf) {
  const stage = useRef<HTMLDivElement>(null)
  const img = useRef<HTMLImageElement>(null)
  const pinch = useRef<{ d: number; scale: number; held?: { x: number; y: number } } | null>(null)
  const now = useRef(of)
  now.current = of

  /** The pixel of the picture at a point of the stage. */
  const pixel = (el: HTMLElement, im: HTMLElement, x: number, y: number) => {
    const at = now.current.scale()
    return { x: pixelAt(x, el.scrollLeft, im.offsetLeft, at), y: pixelAt(y, el.scrollTop, im.offsetTop, at) }
  }

  /** Zooms to z, keeping the point (x, y) of the stage where it is (its
   *  middle without one), or with the pixel held there. */
  const zoom = (z: number, x?: number, y?: number, held?: { x: number; y: number }) => {
    const el = stage.current
    const im = img.current
    if (!el || !im || !now.current.scale()) return
    const [min, max] = now.current.limits()
    z = clamp(z, min, max)
    const r = el.getBoundingClientRect()
    const px = x ?? r.width / 2
    const py = y ?? r.height / 2
    // Where that point is in the picture, before and after.
    const d = held ?? pixel(el, im, px, py)
    now.current.show(im, z)
    el.scrollLeft = scrollFor(d.x, px, im.offsetLeft, z)
    el.scrollTop = scrollFor(d.y, py, im.offsetTop, z)
  }

  // ctrl + wheel (and a trackpad's pinch, which comes as one): not passive,
  // or the page would zoom.
  useEffect(() => {
    const el = stage.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return
      e.preventDefault()
      const r = el.getBoundingClientRect()
      zoom(now.current.scale() * Math.exp(-e.deltaY / 200), e.clientX - r.left, e.clientY - r.top)
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [])

  const fingers = (e: TouchEvent) => {
    const r = stage.current!.getBoundingClientRect()
    const at = (t: Touch) => ({ x: t.clientX - r.left, y: t.clientY - r.top })
    return between(at(e.touches[0]), at(e.touches[1]))
  }

  return {
    stage,
    img,
    scale: of.scale,
    zoom,
    /** Two fingers are on it. */
    pinching: () => !!pinch.current,
    /** + − and 0 (back to fit). */
    key(e: KeyboardEvent, fit: number) {
      if (e.key === '+' || e.key === '=') zoom(of.scale() * 1.25)
      else if (e.key === '-') zoom(of.scale() / 1.25)
      else if (e.key === '0') zoom(fit)
    },
    /** For the stage. */
    touch: {
      onTouchStart(e: TouchEvent) {
        const [el, im] = [stage.current, img.current]
        if (e.touches.length !== 2 || !el || !im) return
        const f = fingers(e)
        pinch.current = { d: f.d, scale: of.scale(), held: of.follow && of.scale() ? pixel(el, im, f.x, f.y) : undefined }
      },
      onTouchMove(e: TouchEvent) {
        const p = pinch.current
        if (!p || e.touches.length !== 2) return
        e.preventDefault()
        const f = fingers(e)
        zoom((p.scale * f.d) / p.d, f.x, f.y, p.held)
      },
      onTouchEnd(e: TouchEvent) {
        if (e.touches.length < 2) pinch.current = null
      },
    },
  }
}
