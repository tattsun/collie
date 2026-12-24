import { useEffect, useRef, useState } from 'preact/hooks'
import { XHR } from '../frontdoor'
import { t } from '../i18n'
import type { PDFDocumentLoadingTask, PDFDocumentProxy, RenderTask } from '../pdf'
import { Spinner } from './icons'

/** A PDF in the Files tab: its pages one under the other, as wide as the
 *  pane (up to a page's width on paper at 150%), zoomed with − and +.
 *  Pages are drawn as they come near the screen, and let go of far from
 *  it, so that a long PDF doesn't fill a phone's memory. */

const ZOOMS = [0.5, 0.75, 1, 1.25, 1.5, 2, 3]
/** The most pixels one page is drawn with. */
const MAX_PIXELS = 16e6

export function PdfView({ url, onFail }: { url: string; onFail: (why: string) => void }) {
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null)
  const [first, setFirst] = useState<{ w: number; h: number } | null>(null)
  const [loaded, setLoaded] = useState(0)
  const [zoom, setZoom] = useState(2)
  const [width, setWidth] = useState(0)
  const pages = useRef<HTMLDivElement>(null)

  useEffect(() => {
    let task: PDFDocumentLoadingTask | null = null
    let stop = false
    import('../pdf')
      .then(async (m) => {
        if (stop) return
        task = m.openPdf(url, { [XHR]: 'XMLHttpRequest' })
        task.onProgress = ({ loaded, total }: { loaded: number; total: number }) => !stop && total && setLoaded(Math.min(1, loaded / total))
        try {
          const d = await task.promise
          const v = (await d.getPage(1)).getViewport({ scale: 1 })
          if (stop) return
          setFirst({ w: v.width, h: v.height })
          setDoc(d)
        } catch (e) {
          if (stop) return
          const why = m.pdfProblem(e)
          onFail(
            why === 'password'
              ? t('This PDF is locked with a password. Download it to open it.')
              : why === 'invalid'
                ? t('This file isn’t a PDF Collie can read. Download it to open it.')
                : e instanceof Error
                  ? e.message
                  : String(e),
          )
        }
      })
      .catch(() => !stop && onFail(t('The PDF viewer didn’t load. Reload the page and try again.')))
    return () => {
      stop = true
      task?.destroy()
    }
  }, [url])

  // The pages follow the pane's width (once it settles while being dragged).
  useEffect(() => {
    const el = pages.current
    if (!el) return
    let timer = 0
    const measure = () => setWidth(el.clientWidth)
    const ro = new ResizeObserver(() => {
      clearTimeout(timer)
      timer = window.setTimeout(measure, 120)
    })
    ro.observe(el)
    measure()
    return () => {
      ro.disconnect()
      clearTimeout(timer)
    }
  }, [!!doc])

  if (!doc || !first) {
    return (
      <div class="center pad pdf-loading">
        <Spinner />
        {loaded > 0 && loaded < 1 && <span class="dim small">{Math.floor(loaded * 100)}%</span>}
      </div>
    )
  }
  const z = ZOOMS[zoom]
  // 100%: the pane's width, but no wider than the page printed at 150%.
  const pageWidth = Math.max(120, Math.floor(Math.min(width, first.w * 1.5) * z))
  return (
    <div class="pdf">
      <div class="pdf-bar">
        <span class="dim small grow">{doc.numPages === 1 ? t('1 page') : t('{n} pages', { n: doc.numPages })}</span>
        <button class="icon-btn" onClick={() => setZoom(zoom - 1)} disabled={zoom === 0} aria-label={t('Zoom out')} title={t('Zoom out')}>
          −
        </button>
        <button class="btn small ghost pdf-zoom" onClick={() => setZoom(2)} title={t('Fit to the width')}>
          {Math.round(z * 100)}%
        </button>
        <button class="icon-btn" onClick={() => setZoom(zoom + 1)} disabled={zoom === ZOOMS.length - 1} aria-label={t('Zoom in')} title={t('Zoom in')}>
          +
        </button>
      </div>
      <div class="pdf-pages" ref={pages}>
        {width > 0 && Array.from({ length: doc.numPages }, (_, i) => <PdfPage key={i} doc={doc} n={i + 1} width={pageWidth} ratio={first.h / first.w} />)}
      </div>
    </div>
  )
}

function PdfPage({ doc, n, width, ratio: guess }: { doc: PDFDocumentProxy; n: number; width: number; ratio: number }) {
  const box = useRef<HTMLDivElement>(null)
  const [near, setNear] = useState(false)
  // Its own shape, once read (the first page's until then).
  const [ratio, setRatio] = useState(guess)

  useEffect(() => {
    const el = box.current
    if (!el) return
    // Near the part of the pane (or tab) that scrolls, which would cut it off.
    const root = el.closest('.files-pane, .tab-body')
    const io = new IntersectionObserver((es) => setNear(es[es.length - 1].isIntersecting), { root, rootMargin: '1200px 0px' })
    io.observe(el)
    return () => io.disconnect()
  }, [])

  useEffect(() => {
    const el = box.current
    if (!el) return
    if (!near) {
      el.replaceChildren()
      return
    }
    let task: RenderTask | null = null
    let stop = false
    ;(async () => {
      try {
        const page = await doc.getPage(n)
        const v1 = page.getViewport({ scale: 1 })
        if (stop) return
        setRatio(v1.height / v1.width)
        let scale = (width / v1.width) * Math.min(devicePixelRatio || 1, 2)
        scale = Math.min(scale, Math.sqrt(MAX_PIXELS / (v1.width * v1.height)))
        const viewport = page.getViewport({ scale })
        const canvas = document.createElement('canvas')
        canvas.width = Math.floor(viewport.width)
        canvas.height = Math.floor(viewport.height)
        task = page.render({ canvas, viewport })
        await task.promise
        // Drawn aside, then put in place: no blank page while it redraws.
        if (!stop) el.replaceChildren(canvas)
      } catch {
        /* cancelled, or a page that can't be drawn: it stays blank */
      }
    })()
    return () => {
      stop = true
      task?.cancel()
    }
  }, [near, width])

  return <div ref={box} class="pdf-page" style={{ width: `${width}px`, height: `${Math.round(width * ratio)}px` }} role="img" aria-label={t('Page {n}', { n })} />
}
