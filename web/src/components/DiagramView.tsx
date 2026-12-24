// A Mermaid diagram full screen (diagram.ts draws them into Markdown), to
// read one too wide for the page: zoomed with a pinch, ctrl and the wheel
// (a trackpad's pinch) or − and +, and moved about by scrolling.
import { signal } from '@preact/signals'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { closeOverlayBack, openOverlay } from '../store'
import { t } from '../i18n'
import { IX } from './icons'

type Shown = { src: string; alt: string; w: number; h: number }

const shown = signal<Shown | null>(null)

function open(s: Shown) {
  shown.value = s
  // A history entry of its own: a back swipe closes it, not the screen under it.
  openOverlay(() => (shown.value = null))
}

/** The buttons of a diagram's block (diagramBlock), wherever its Markdown
 *  is: show it full screen, or its code instead. */
function onClick(e: MouseEvent) {
  const b = (e.target as Element).closest?.('[data-diagram]') as HTMLElement | null
  const box = b?.closest('.md-diagram')
  if (!b || !box) return
  e.preventDefault()
  if (b.dataset.diagram === 'code') {
    const on = box.classList.toggle('show-code')
    b.textContent = on ? t('Diagram') : t('Code')
    return
  }
  const img = box.querySelector<HTMLImageElement>('.md-diagram-img img')
  if (img?.naturalWidth) open({ src: img.src, alt: img.alt, w: img.naturalWidth, h: img.naturalHeight })
}

const MIN = 0.25
const MAX = 8

/** Full-screen diagram; mounted once at the app's root. */
export function DiagramView() {
  useEffect(() => {
    document.addEventListener('click', onClick)
    return () => document.removeEventListener('click', onClick)
  }, [])
  const s = shown.value
  return s ? <Viewer key={s.src} s={s} /> : null
}

function Viewer({ s }: { s: Shown }) {
  const stage = useRef<HTMLDivElement>(null)
  const img = useRef<HTMLImageElement>(null)
  /** The scale that fits the diagram to the screen. */
  const [fit, setFit] = useState(0)
  /** Pixels on screen per pixel of the diagram (0 until laid out). */
  const scale = useRef(0)
  const [shownScale, setShownScale] = useState(0)
  const pinch = useRef<{ d: number; scale: number } | null>(null)

  const close = () => closeOverlayBack()

  /** Zooms to z, keeping the point (x, y) of the stage where it is (its
   *  middle without one). */
  const zoom = (z: number, x?: number, y?: number) => {
    const el = stage.current
    const im = img.current
    if (!el || !im || !scale.current) return
    z = Math.min(Math.max(z, Math.min(MIN, fit)), Math.max(MAX, fit))
    const r = el.getBoundingClientRect()
    const px = x ?? r.width / 2
    const py = y ?? r.height / 2
    // Where that point is in the diagram, before and after.
    const dx = (el.scrollLeft + px - im.offsetLeft) / scale.current
    const dy = (el.scrollTop + py - im.offsetTop) / scale.current
    scale.current = z
    im.style.width = `${s.w * z}px`
    im.style.height = `${s.h * z}px`
    el.scrollLeft = dx * z + im.offsetLeft - px
    el.scrollTop = dy * z + im.offsetTop - py
    setShownScale(z)
  }

  useLayoutEffect(() => {
    const el = stage.current
    if (!el) return
    // Small ones grow, but not past three times their size.
    const z = Math.max(0.05, Math.min(3, (el.clientWidth - 24) / s.w, (el.clientHeight - 24) / s.h))
    setFit(z)
    scale.current = z
    if (img.current) {
      img.current.style.width = `${s.w * z}px`
      img.current.style.height = `${s.h * z}px`
    }
    setShownScale(z)
  }, [s])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
      else if (e.key === '+' || e.key === '=') zoom(scale.current * 1.25)
      else if (e.key === '-') zoom(scale.current / 1.25)
      else if (e.key === '0') zoom(fit)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [fit])

  // ctrl + wheel (and a trackpad's pinch, which comes as one): not passive,
  // or the page would zoom.
  useEffect(() => {
    const el = stage.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return
      e.preventDefault()
      const r = el.getBoundingClientRect()
      zoom(scale.current * Math.exp(-e.deltaY / 200), e.clientX - r.left, e.clientY - r.top)
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [fit])

  const between = (e: TouchEvent) => {
    const [a, b] = [e.touches[0], e.touches[1]]
    const r = stage.current!.getBoundingClientRect()
    return { d: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY), x: (a.clientX + b.clientX) / 2 - r.left, y: (a.clientY + b.clientY) / 2 - r.top }
  }

  return (
    <div class="viewer diagram-viewer" role="dialog" aria-modal="true" aria-label={s.alt}>
      <div class="viewer-bar">
        <span class="viewer-name">
          <span>{s.alt}</span>
        </span>
        <button class="icon-btn" onClick={() => zoom(scale.current / 1.25)} aria-label={t('Zoom out')} title={t('Zoom out')}>
          −
        </button>
        <button class="btn small ghost" onClick={() => zoom(fit)} title={t('Fit to the screen')}>
          {Math.round((shownScale / (fit || 1)) * 100)}%
        </button>
        <button class="icon-btn" onClick={() => zoom(scale.current * 1.25)} aria-label={t('Zoom in')} title={t('Zoom in')}>
          +
        </button>
        <button class="icon-btn" onClick={close} title={t('Close')} aria-label={t('Close')}>
          <IX size={18} />
        </button>
      </div>
      <div
        class="diagram-stage"
        ref={stage}
        onTouchStart={(e) => {
          if (e.touches.length === 2) pinch.current = { d: between(e).d, scale: scale.current }
        }}
        onTouchMove={(e) => {
          const p = pinch.current
          if (!p || e.touches.length !== 2) return
          e.preventDefault()
          const b = between(e)
          zoom((p.scale * b.d) / p.d, b.x, b.y)
        }}
        onTouchEnd={(e) => {
          if (e.touches.length < 2) pinch.current = null
        }}
      >
        <div class="diagram-canvas">
          <img ref={img} src={s.src} alt={s.alt} draggable={false} />
        </div>
      </div>
    </div>
  )
}
