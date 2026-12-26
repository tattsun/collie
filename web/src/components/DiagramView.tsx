// A Mermaid diagram full screen (diagram.ts draws them into Markdown), to
// read one too wide for the page: zoomed with a pinch, ctrl and the wheel
// (a trackpad's pinch) or − and +, and moved about by scrolling.
import { signal } from '@preact/signals'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { closeOverlayBack, openOverlay } from '../store'
import { t } from '../i18n'
import { fitScale } from '../zoom'
import { IX } from './icons'
import { useZoom } from './useZoom'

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
  /** The scale that fits the diagram to the screen. */
  const [fit, setFit] = useState(0)
  /** Pixels on screen per pixel of the diagram (0 until laid out). */
  const scale = useRef(0)
  const [shownScale, setShownScale] = useState(0)

  const close = () => closeOverlayBack()

  const show = (im: HTMLImageElement, z: number) => {
    scale.current = z
    im.style.width = `${s.w * z}px`
    im.style.height = `${s.h * z}px`
    setShownScale(z)
  }
  const { stage, img, zoom, key, touch } = useZoom({ limits: () => [Math.min(MIN, fit), Math.max(MAX, fit)], scale: () => scale.current, show })

  useLayoutEffect(() => {
    const el = stage.current
    if (!el) return
    // Small ones grow, but not past three times their size.
    const z = Math.max(0.05, fitScale({ w: el.clientWidth - 24, h: el.clientHeight - 24 }, s.w, s.h, 3))
    setFit(z)
    if (img.current) show(img.current, z)
  }, [s])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
      else key(e, fit)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [fit])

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
      <div class="diagram-stage" ref={stage} {...touch}>
        <div class="diagram-canvas">
          <img ref={img} src={s.src} alt={s.alt} draggable={false} />
        </div>
      </div>
    </div>
  )
}
