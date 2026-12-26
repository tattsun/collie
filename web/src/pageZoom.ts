// Opened from its icon on a phone's Home Screen, Collie is an app: the page
// as a whole stays put there, instead of being zoomed by fingers that only
// meant to scroll or tap. In a browser's tab it zooms as any page does, and
// must: that is how people read small text (WCAG 1.4.4), and the way to do
// so stays a tab away. What one wants to see closer zooms by itself: images
// (Media.tsx), diagrams (DiagramView.tsx) and PDFs (PdfView.tsx).
//
// No single way is promised to work everywhere, so there are three:
//
//  1. touch-action, on every element (.app-zoom-off in styles.css): the one
//     that counts, on Android and on iOS 13 and later.
//  2. The viewport's limits. Safari has ignored them in its tabs since iOS
//     10. Web views obey them unless their app says otherwise, and what the
//     Home Screen's says isn't documented. Where they are obeyed, iOS
//     doesn't zoom in on a field with small text either.
//  3. iOS's gesture events, prevented, only where the others didn't do it:
//     WebKit counts a listener for them as one for every touch on the page,
//     which scrolling may then have to wait for.
//
// A page that got zoomed all the same (from within a frame, which none of
// this reaches on iOS) must not stay so: touch-action would also stop the
// pinch that brings it back, so it is off until then.

export interface PageZoomEnv {
  /** Opened from the Home Screen (installed() in util.ts), and used with a finger. */
  app: boolean
  touch: boolean
  root: Pick<Element, 'classList'>
  /** The page's <meta name="viewport">. */
  viewport: { content: string } | null
  /** What tells how far the page is zoomed (iOS 13 and later). */
  view: Pick<VisualViewport, 'scale' | 'addEventListener'> | null
  /** Whether the browser knows touch-action: pan-x pan-y (iOS 13 and later). */
  touchAction: boolean
  /** Listens to iOS's gesture events. */
  onGesture: (type: 'gesturestart', f: (e: Event) => void) => void
}

export function stopPageZoom(env: PageZoomEnv) {
  if (!env.app || !env.touch) return
  const zoomed = () => !!env.view && env.view.scale > 1.01

  let guarded = false
  const guard = () => {
    if (guarded) return
    guarded = true
    env.onGesture('gesturestart', (e) => {
      if (!zoomed()) e.preventDefault()
    })
  }

  const update = () => {
    env.root.classList.toggle('app-zoom-off', !zoomed())
    if (zoomed()) guard()
  }
  if (env.viewport) env.viewport.content += ', maximum-scale=1, user-scalable=no'
  if (!env.touchAction) guard()
  env.view?.addEventListener('resize', update)
  update()
}
