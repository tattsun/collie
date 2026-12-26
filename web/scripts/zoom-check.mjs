// Checks what zooms, and what doesn't, under a finger: the page as a whole
// stays put as an app on the Home Screen, and only there (src/pageZoom.ts);
// a picture zooms around the fingers, and a double tap and a swipe are told
// from each other (src/zoom.ts). scripts/pinch-check.mjs does the same with
// a real browser. (Vite strips their types, as not every Node can.)
//   node scripts/zoom-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

async function load(name) {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { stopPageZoom } = await load('pageZoom.ts')
const { between, clamp, doubleTaps, fits, fitScale, imageMax, imageTap, pixelAt, scrollFor, swipe } = await load('zoom.ts')

let n = 0
const check = (what, f) => {
  try {
    f()
    n++
  } catch (e) {
    console.error(`✗ ${what}`)
    throw e
  }
}

// ---------------------------------------------------------------- the page

const CONTENT = 'width=device-width, initial-scale=1'

/** A phone's page: its classes, viewport and zoom, and a pinch's gesturestart. */
function phone(more = {}) {
  const p = { classes: new Set(), viewport: { content: CONTENT }, view: Object.assign(new EventTarget(), { scale: 1 }), gestures: [] }
  stopPageZoom({
    app: true,
    touch: true,
    root: { classList: { toggle: (c, on) => (on ? p.classes.add(c) : p.classes.delete(c)) } },
    viewport: p.viewport,
    view: p.view,
    touchAction: true,
    onGesture: (type, f) => p.gestures.push([type, f]),
    ...more,
  })
  p.off = () => p.classes.has('app-zoom-off')
  p.zoom = (scale) => {
    p.view.scale = scale
    p.view.dispatchEvent(new Event('resize'))
  }
  /** Whether iOS would go on to zoom. */
  p.pinch = () => {
    const e = new Event('gesturestart', { cancelable: true })
    for (const [type, f] of p.gestures) if (type === e.type) f(e)
    return !e.defaultPrevented
  }
  return p
}

check('an app on the Home Screen: the page doesn’t zoom', () => {
  const p = phone()
  assert.equal(p.off(), true)
  assert.match(p.viewport.content, /^width=device-width, initial-scale=1, .*maximum-scale=1/)
  assert.match(p.viewport.content, /user-scalable=no/)
})

check('a browser’s tab: nothing changes', () => {
  const p = phone({ app: false })
  assert.equal(p.off(), false)
  assert.equal(p.viewport.content, CONTENT)
  assert.equal(p.gestures.length, 0)
  p.zoom(2)
  assert.equal(p.off(), false)
  assert.equal(p.pinch(), true)
})

check('an app on a computer, with a mouse: nothing changes', () => {
  const p = phone({ touch: false })
  assert.equal(p.off(), false)
  assert.equal(p.viewport.content, CONTENT)
})

check('no listener for iOS’s gestures while the rest does it: touches would wait for it', () => {
  const p = phone()
  p.zoom(1) // the keyboard came up
  p.zoom(1.004)
  assert.equal(p.gestures.length, 0)
  assert.equal(p.off(), true)
})

check('zoomed all the same: a pinch brings it back, and then it stays', () => {
  const p = phone()
  p.zoom(1.6)
  assert.equal(p.off(), false, 'touch-action would stop the pinch back')
  assert.equal(p.pinch(), true)
  p.zoom(1)
  assert.equal(p.off(), true)
  assert.equal(p.pinch(), false)
  p.zoom(1.6)
  p.zoom(1)
  assert.equal(p.gestures.length, 1)
})

check('iOS before 13, without touch-action and visualViewport: its gestures, prevented', () => {
  const p = phone({ touchAction: false, view: null })
  assert.equal(p.pinch(), false)
})

check('nothing in the CSS lets a pinch through, or makes a field’s text smaller', () => {
  const css = fs.readFileSync(path.resolve(import.meta.dirname, '../src/styles.css'), 'utf8').replace(/\/\*.*?\*\//gs, '')
  // (WebKit takes what an element that scrolls says, whatever is around it.)
  assert.deepEqual(css.match(/touch-action:[^;]*\b(auto|manipulation|pinch-zoom)\b/g), null)
  // iOS zooms in on a field with text under 16px; one !important sees to them all.
  assert.deepEqual(css.match(/\bfont(-size)?:[^;]*!important/g), ['font-size: 16px !important'])
  assert.match(css, /@media \(pointer: coarse\) \{\s*textarea,\s*input,\s*select \{\s*font-size: 16px !important/)
})

// ---------------------------------------------------------------- a picture

check('fits a picture to the screen, and doesn’t blow up a small one', () => {
  assert.equal(fitScale({ w: 390, h: 700 }, 3900, 1000, 1), 0.1)
  assert.equal(fitScale({ w: 390, h: 700 }, 1000, 7000, 1), 0.1)
  assert.equal(fitScale({ w: 390, h: 700 }, 64, 64, 1), 1)
  assert.equal(fitScale({ w: 390, h: 700 }, 100, 50, 3), 3)
})

check('the point between the fingers stays where it is', () => {
  // A box scrolled by 120, the picture 30 from the start of it: at any scale
  // the pixel that was under the fingers is under them again.
  for (const [scroll, offset, was, now, after] of [
    [120, 30, 0.5, 1.7, 0],
    [0, 80, 0.3, 0.9, 0],
    [900, 0, 2, 0.6, 12],
  ]) {
    const at = 200
    const px = pixelAt(at, scroll, offset, was)
    const to = scrollFor(px, at, after, now)
    assert.ok(Math.abs(pixelAt(at, to, after, now) - px) < 1e-9)
  }
  assert.equal(scrollFor(pixelAt(200, 120, 30, 0.5), 200, 30, 0.5), 120)
  assert.deepEqual(between({ x: 100, y: 200 }, { x: 160, y: 280 }), { d: 100, x: 130, y: 240 })
})

check('how far an image zooms', () => {
  assert.equal(imageMax(0.1), 2) // a large photo: until its pixels show
  assert.equal(imageMax(1), 5) // a small icon
  for (const fit of [0.05, 0.3, 1]) assert.ok(imageTap(fit) > fit && imageTap(fit) <= imageMax(fit))
  assert.equal(clamp(9, 0.3, 2), 2)
  assert.equal(clamp(0.1, 0.3, 2), 0.3)
  assert.equal(fits(0.3, 0.3), true)
  assert.equal(fits(0.31, 0.3), false)
})

check('a swipe across goes to the next picture or the one before', () => {
  assert.equal(swipe(-120, 10), 1)
  assert.equal(swipe(120, -10), -1)
  assert.equal(swipe(-40, 0), 0) // too short
  assert.equal(swipe(-120, 80), 0) // askew
})

check('a double tap', () => {
  const tap = (d, x, y, t, held = 80) => (d.down(x, y, t), d.up(x, y, t + held))
  let d = doubleTaps()
  assert.equal(tap(d, 100, 100, 0), false)
  assert.equal(tap(d, 112, 95, 200), true)
  assert.equal(tap(d, 112, 95, 400), false, 'a third tap begins anew')
  d = doubleTaps()
  tap(d, 100, 100, 0)
  assert.equal(tap(d, 100, 100, 700), false, 'two taps with time between them')
  d = doubleTaps()
  tap(d, 100, 100, 0)
  assert.equal(tap(d, 300, 400, 200), false, 'two taps apart')
  d = doubleTaps()
  tap(d, 100, 100, 0)
  assert.equal(tap(d, 100, 100, 200, 600), false, 'a long press')
  assert.equal(tap(d, 100, 100, 900), false, '… is no first tap')
})

check('scrolls, swipes and pinches are no taps', () => {
  const d = doubleTaps()
  for (const t of [0, 200, 400]) {
    d.down(100, 100, t)
    assert.equal(d.up(160, 100, t + 90), false)
  }
  d.down(100, 100, 600)
  d.up(100, 100, 650)
  d.down(100, 100, 700)
  d.drop() // a second finger
  assert.equal(d.up(100, 100, 750), false)
  d.down(100, 100, 800)
  assert.equal(d.up(100, 100, 850), false)
})

console.log(`zoom: ${n} checks passed`)
