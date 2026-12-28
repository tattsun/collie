// Puts two fingers on the built web UI in a real browser, on a phone's
// screen: opened from the Home Screen (an app's window) the page as a whole
// doesn't zoom, in a tab it does, and in both an image zooms by itself, with
// the rest of what fingers do there as it was.
//
// Not part of `mise run test`: it needs Playwright and a browser.
//   mise run web && node scripts/pinch-check.mjs   (run from web/)
//     --browser=webkit    Safari's engine (default: chromium). Playwright has
//                         no fingers there: what the page does with touches
//                         is checked with made-up ones, not the browser's own
//                         zoom, for which it takes an iPhone.
//     --dist=<folder>     another build, to compare with
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import zlib from 'node:zlib'
import { parseArgs } from 'node:util'
import { loadPlaywright, phone, sleep } from '../../tools/demo/common.mjs'

const { values: opt } = parseArgs({
  options: {
    browser: { type: 'string', default: 'chromium' },
    dist: { type: 'string', default: path.resolve(import.meta.dirname, '../dist') },
  },
})
const pw = await loadPlaywright()
const { chromium, webkit } = pw.default || pw

// ---------------------------------------------------------------- the stand-in for the server

const SID = 's0000001'
const SIZES = [
  [1200, 2400],
  [2000, 900],
  [64, 64],
]
const TEXT = 'The handler reads each event once and keeps its id, so a retry finds it already done. '
const ITEMS = [
  ...Array.from({ length: 12 }, (_, i) => ({ id: 't' + i, kind: i % 4 ? 'text' : 'user', ts: i + 1, done: true, text: TEXT.repeat(3) })),
  { id: 'code', kind: 'text', ts: 20, done: true, text: '```ts\nconst wide = await load("' + 'x'.repeat(200) + '")\n```\n\n```mermaid\nflowchart LR\n  A[One] --> B[Two] --> C[Three] --> D[Four]\n```' },
  { id: 'page', kind: 'media', ts: 21, done: true, text: 'A page', media: [{ id: 'page.html', mime: 'text/html; charset=utf-8', name: 'page.html' }] },
  { id: 'shots', kind: 'media', ts: 22, done: true, text: 'Pictures', media: SIZES.map(([width, height], i) => ({ id: `shot-${i}.png`, mime: 'image/png', name: `shot-${i}.png`, width, height })) },
]
const session = (id, title) => ({ id, projectId: 'p1', agent: 'claude', title, mode: 'default', cwd: '/srv/app', status: 'idle', createdAt: 1, updatedAt: 2, owner: 'u1', shared: true })
const STATE = {
  t: 'state',
  me: { id: 'u1', name: 'Demo', admin: true },
  users: [{ id: 'u1', name: 'Demo', admin: true }],
  groups: [{ id: 'g1', name: 'Team', members: [{ user: 'u1', role: 'admin' }] }],
  projects: [{ id: 'p1', name: 'app', path: '/srv/app', createdAt: 1, git: true, runtime: 'host', ownerGroup: 'g1' }],
  sessions: [session(SID, 'Read each event once'), session('s0000002', 'Another one')],
  agents: { claude: true },
}

function png(w, h) {
  const chunk = (type, data) => {
    const b = Buffer.concat([Buffer.from(type), data])
    const out = Buffer.alloc(b.length + 8)
    out.writeUInt32BE(data.length, 0)
    b.copy(out, 4)
    out.writeUInt32BE(zlib.crc32(b), b.length + 4)
    return out
  }
  const head = Buffer.alloc(13)
  head.writeUInt32BE(w, 0)
  head.writeUInt32BE(h, 4)
  head[8] = 8
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', zlib.deflateSync(Buffer.alloc((w + 1) * h, 90))), chunk('IEND', Buffer.alloc(0))])
}

const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }
const srv = createServer((req, res) => {
  const u = new URL(req.url, 'http://x')
  const send = (type, v) => res.writeHead(200, { 'content-type': type }).end(v)
  if (u.pathname === '/api/auth/status') return send('application/json', JSON.stringify({ user: STATE.me }))
  if (u.pathname === '/api/state') return send('application/json', JSON.stringify(STATE))
  const shot = /^\/api\/uploads\/shot-(\d)\.png$/.exec(u.pathname)
  if (shot) return send('image/png', png(...SIZES[shot[1]]))
  if (u.pathname === '/api/uploads/page.html') return send(TYPES['.html'], `<!doctype html><meta name="viewport" content="width=device-width"><h1>A page</h1><p>${TEXT.repeat(40)}`)
  if (u.pathname.startsWith('/api/')) return res.writeHead(404, { 'content-type': 'application/json' }).end('{}')
  const f = path.join(opt.dist, u.pathname === '/' ? 'index.html' : path.normalize(u.pathname))
  fs.readFile(f, (err, b) => (err ? res.writeHead(404).end() : send(TYPES[path.extname(f)] || 'application/octet-stream', b)))
})
await new Promise((ok) => srv.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${srv.address().port}`

// ---------------------------------------------------------------- the phone

/** Chromium in a window of its own, as for an app from the Home Screen, or
 *  with a tab: Playwright's own way to start it has no apps. */
async function chrome(app) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'pinch-check-'))
  const child = spawn(chromium.executablePath(), ['--headless=new', '--no-sandbox', '--no-first-run', '--remote-debugging-port=0', `--user-data-dir=${dir}`, app ? `--app=${base}/` : 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] })
  const ended = new Promise((ok) => child.once('exit', ok))
  // (Also when a check fails before it is closed.)
  const stop = () => {
    child.kill()
    fs.rmSync(dir, { recursive: true, force: true })
  }
  process.once('exit', stop)
  const ws = await new Promise((ok, no) => {
    let said = ''
    child.stderr.on('data', (d) => {
      said += d
      const m = /ws:\/\/\S+/.exec(said)
      if (m) ok(m[0])
    })
    child.once('exit', () => no(new Error('Chromium did not start: ' + said)))
  })
  const browser = await chromium.connectOverCDP(ws)
  const page = browser.contexts()[0].pages()[0] || (await browser.contexts()[0].waitForEvent('page'))
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Emulation.setDeviceMetricsOverride', { ...phone.viewport, deviceScaleFactor: 2, mobile: true, screenWidth: phone.viewport.width, screenHeight: phone.viewport.height })
  await cdp.send('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 })
  return {
    page,
    touch: (type, pts) => cdp.send('Input.dispatchTouchEvent', { type: 'touch' + type, touchPoints: pts.map(([x, y], id) => ({ x, y, id })) }),
    close: async () => {
      await browser.close()
      child.kill()
      await ended
      process.off('exit', stop)
      fs.rmSync(dir, { recursive: true, force: true, maxRetries: 5 })
    },
  }
}

/** WebKit, told it is a Home Screen app the way iOS does. */
async function safari(app) {
  const browser = await webkit.launch()
  const ctx = await browser.newContext({ ...phone, deviceScaleFactor: 2, serviceWorkers: 'block' })
  const page = await ctx.newPage()
  if (app) await page.addInitScript(() => Object.defineProperty(navigator, 'standalone', { value: true }))
  await page.addInitScript(() => {
    let on = []
    let target = null
    // A touch goes to what its first finger went down on, until all are up.
    window.madeUpTouch = (type, pts) => {
      const was = on
      on = pts.map(([clientX, clientY], identifier) => ({ clientX, clientY, identifier }))
      if (type === 'Start' && !was.length) target = document.elementFromPoint(on[0].clientX, on[0].clientY)
      const e = new Event('touch' + type.toLowerCase(), { bubbles: true, cancelable: true })
      Object.assign(e, { touches: on, changedTouches: type === 'End' ? was.slice(on.length) : on })
      target.dispatchEvent(e)
      const first = on[0] || was[0]
      const p = { bubbles: true, isPrimary: true, pointerType: 'touch', clientX: first.clientX, clientY: first.clientY }
      if (type === 'Start' && !was.length) target.dispatchEvent(new PointerEvent('pointerdown', p))
      if (type === 'End' && !on.length) target.dispatchEvent(new PointerEvent('pointerup', p))
    }
  })
  return { page, touch: (type, pts) => page.evaluate(([type, pts]) => madeUpTouch(type, pts), [type, pts]), close: () => browser.close() }
}

/** Opens a session on the phone. */
async function open(app) {
  const b = await (opt.browser === 'webkit' ? safari : chrome)(app)
  const { page, touch } = b
  page.setDefaultTimeout(10000)
  const errors = []
  page.on('pageerror', (e) => errors.push(String(e)))
  await page.routeWebSocket('**/api/ws*', (ws) => {
    const tell = (m) => ws.send(JSON.stringify(m))
    tell({ ...STATE, t: 'init' })
    ws.onMessage((m) => {
      const { t, sid } = JSON.parse(m)
      if (t === 'ping') tell({ t: 'pong' })
      if (t === 'sub') tell({ t: 'snap', sid, items: ITEMS, start: 0, caps: {} })
    })
  })
  const p = {
    ...b,
    /** Where something is on screen: its middle, and its size. */
    async at(sel) {
      const r = await page.locator(sel).first().boundingBox()
      return { x: r.x + r.width / 2, y: r.y + r.height / 2, w: r.width, h: r.height, left: r.x, top: r.y }
    },
    /** One finger, or two around the point, from a distance to another. */
    async drag(from, to) {
      await touch('Start', from)
      for (let i = 1; i <= 12; i++) {
        await touch('Move', from.map(([x, y], n) => [x + ((to[n][0] - x) * i) / 12, y + ((to[n][1] - y) * i) / 12]))
        await sleep(16)
      }
      await touch('End', [])
      await sleep(250)
    },
    pinch: (x, y, d1 = 40, d2 = 120) => p.drag([[x - d1, y], [x + d1, y]], [[x - d2, y], [x + d2, y]]),
    async tap(x, y, times = 1) {
      for (let i = 0; i < times; i++) {
        await touch('Start', [[x, y]])
        await sleep(40)
        await touch('End', [])
        await sleep(80)
      }
      await sleep(250)
    },
    scale: () => page.evaluate(() => Math.round(visualViewport.scale * 100) / 100),
    async go(hash, sel) {
      await page.goto(`${base}/?${Math.random()}#${hash}`)
      await page.waitForSelector(sel)
      await sleep(300)
    },
    async end() {
      await b.close()
      if (errors.length) throw new Error('the page failed: ' + errors.join('; '))
    },
  }
  return p
}

// ---------------------------------------------------------------- the checks

let failed = 0
const say = (ok, what, got) => {
  if (!ok) failed++
  console.log(`${ok ? '✓' : '✗'} ${what}: ${typeof got === 'object' ? JSON.stringify(got) : got}`)
}
const about = (a, b, by = 2) => Math.abs(a - b) <= by

/** Pinches and double taps where people touch the page: how far it is zoomed then. */
async function pageZoom(p, app) {
  const where = app ? 'app' : 'tab'
  const chat = `/s/${SID}`
  const places = [
    ['the chat', chat, '.timeline .it', async () => (await p.page.evaluate(() => (document.querySelector('.timeline').scrollTop = 0)), await sleep(200), [195, 300])],
    ['the message box', chat, '.composer textarea', () => p.at('.composer textarea').then((r) => [r.x, r.y])],
    // (Below the rows: they took no pinch before, being swiped.)
    ['the list of sessions', '/', '.sw .sw-top', () => [195, 600]],
    ['a page of HTML, full screen', chat, '.media-page-open', async () => (await p.page.locator('.media-page-open').first().click(), await p.page.waitForSelector('.viewer-page'), [195, 420])],
    ['the bar over a picture', chat, '.media-img', async () => (await p.page.locator('.media-img').first().click(), await p.page.waitForSelector('.viewer'), [130, 25])],
  ]
  const loose = () =>
    p.page.evaluate(() => [...document.body.querySelectorAll('*')].filter((e) => e.getClientRects().length && /auto|manipulation|pinch-zoom/.test(getComputedStyle(e).touchAction)).length)
  for (const [what, hash, sel, find] of places) {
    await p.go(hash, sel)
    const [x, y] = await find()
    if (opt.browser === 'webkit') {
      const n = await loose()
      say(app ? n === 0 : n > 0, `${where}, ${what}: elements that let a pinch zoom the page`, n)
      continue
    }
    if (app) say((await loose()) === 0, `${where}, ${what}: elements that let a pinch zoom the page`, 0)
    await p.tap(x, y, 2)
    const tapped = await p.scale()
    await p.pinch(x, y)
    const pinched = await p.scale()
    say(app ? tapped === 1 && pinched === 1 : pinched > 1.5, `${where}, ${what}: zoomed by a double tap, by a pinch`, [tapped, pinched])
  }
  const seen = await p.page.evaluate(() => ({ app: matchMedia('(display-mode: standalone)').matches || navigator.standalone === true, off: document.documentElement.classList.contains('app-zoom-off'), viewport: document.querySelector('meta[name=viewport]').content }))
  say(seen.app === app && seen.off === app && seen.viewport.includes('maximum-scale=1') === app, `${where}: what the page makes of it`, seen)
}

/** An image full screen, by itself. */
async function image(p, app) {
  const where = app ? 'app' : 'tab'
  const { page } = p
  const count = () => page.locator('.viewer-count').textContent()
  const show = async () => {
    await p.go(`/s/${SID}`, '.media-img')
    await page.locator('.media-img').first().click()
    await page.waitForFunction(() => document.querySelector('.viewer-stage img')?.naturalWidth)
    await sleep(150)
  }
  const img = () => p.at('.viewer-stage img')
  await show()
  const stage = await p.at('.viewer-stage')
  const fit = await img()
  say(about(fit.w, 390) && about(fit.w * 2, fit.h) && about(fit.y, stage.y, 6) && fit.top >= stage.top, `${where}, image: fits the screen`, fit)

  // Around a point away from its middle, which must stay under the fingers.
  const [x, y] = [fit.x + 60, stage.y - 140]
  await p.pinch(x, y, 40, 100)
  let r = await img()
  const under = (r, x, y) => [(x - r.left) / r.w, (y - r.top) / r.h].map((v) => Math.round(v * 1000) / 1000)
  const [was, now] = [under(fit, x, y), under(r, x, y)]
  say(about(r.w / fit.w, 2.5, 0.05) && about(was[0], now[0], 0.004) && about(was[1], now[1], 0.004), `${where}, image: a pinch zooms it around the fingers`, { times: r.w / fit.w, was, now })
  say((await p.scale()) === 1, `${where}, image: … and not the page`, await p.scale())

  // Two fingers that move while they pinch take it along.
  await p.pinch(195, 420, 120, 20)
  await p.drag([[x - 40, y], [x + 40, y]], [[x - 160, y - 60], [x + 40, y - 60]])
  r = await img()
  const along = under(r, x - 60, y - 60)
  say(about(r.w / fit.w, 2.5, 0.05) && about(was[0], along[0], 0.004) && about(was[1], along[1], 0.004), `${where}, image: … also when the fingers move`, { was, now: along })

  // Made-up touches don't scroll.
  if (opt.browser === 'chromium') {
    // (One way, then the other: Chromium keeps to the one a finger set out in.)
    await p.drag([[260, 500]], [[120, 500]])
    await p.drag([[200, 500]], [[200, 420]])
    const to = await img()
    say(to.left < r.left - 100 && to.top < r.top - 50 && (await count()) === '1 / 3', `${where}, image: zoomed, a swipe moves about in it`, { x: to.left - r.left, y: to.top - r.top, at: await count() })
  } else {
    await p.drag([[260, 500]], [[120, 490]])
    say((await count()) === '1 / 3', `${where}, image: zoomed, a swipe doesn’t leave it`, await count())
  }
  await p.pinch(195, 420, 120, 20)
  r = await img()
  say(about(r.w, fit.w) && about(r.x, fit.x) && about(r.y, fit.y) && (await count()) === '1 / 3', `${where}, image: pinched back, it fits again`, r)

  await p.tap(x, y, 2)
  r = await img()
  const tapped = under(r, x, y)
  say(about(r.w / fit.w, 2.5, 0.05) && about(was[0], tapped[0], 0.004) && about(was[1], tapped[1], 0.004), `${where}, image: a double tap zooms in on that point`, { times: r.w / fit.w, was, now: tapped })
  await p.tap(x, y, 2)
  r = await img()
  say(about(r.w, fit.w) && about(r.x, fit.x), `${where}, image: … and another goes back`, r)
  await p.tap(x, y)
  await sleep(400)
  await p.tap(x, y)
  say(about((await img()).w, fit.w), `${where}, image: two taps with time between them don’t`, (await img()).w)

  // Zoomed, then to the next with its button: that one fits.
  await p.tap(x, y, 2)
  await page.locator('.viewer-nav.next').click()
  await page.waitForFunction(() => document.querySelector('.viewer-stage img')?.naturalWidth === 2000)
  r = await img()
  say(about(r.w, 390) && (await count()) === '2 / 3', `${where}, image: the next one fits, whatever this one was at`, r)
  await p.drag([[300, 420]], [[120, 430]])
  await page.waitForFunction(() => document.querySelector('.viewer-stage img')?.naturalWidth === 64)
  say((await count()) === '3 / 3' && about((await img()).w, 64), `${where}, image: a swipe goes on, and a small one keeps its size`, [await count(), (await img()).w])
  await p.drag([[120, 420]], [[300, 430]])
  await p.drag([[120, 420]], [[300, 430]])
  say((await count()) === '1 / 3', `${where}, image: … and back`, await count())
  await p.pinch(195, 420, 40, 90)
  await p.drag([[195, 420]], [[195, 420]])

  // A tap next to it closes the viewer, but not while it is zoomed.
  await show()
  await page.locator('.viewer-nav.next').click()
  await sleep(200)
  await page.mouse.click(195, 700)
  await sleep(200)
  say((await page.locator('.viewer').count()) === 0, `${where}, image: a tap next to it closes it`, await page.locator('.viewer').count())
}

/** With a mouse and a keyboard (a tab, on a computer). */
async function mouse(p) {
  const { page } = p
  await p.go(`/s/${SID}`, '.media-img')
  await page.locator('.media-img').first().click()
  await page.waitForFunction(() => document.querySelector('.viewer-stage img')?.naturalWidth)
  await sleep(150)
  const w = async () => (await p.at('.viewer-stage img')).w
  const fit = await w()
  const wheel = (deltaY, ctrlKey) => page.evaluate(([deltaY, ctrlKey]) => document.querySelector('.viewer-stage img').dispatchEvent(new WheelEvent('wheel', { deltaY, ctrlKey, clientX: 150, clientY: 300, bubbles: true, cancelable: true })), [deltaY, ctrlKey])
  await wheel(-120, false)
  say(about(await w(), fit), 'mouse, image: the wheel alone doesn’t zoom', await w())
  const prevented = !(await wheel(-120, true))
  say(prevented && (await w()) > fit * 1.5, 'mouse, image: ctrl and the wheel do, and the page is left alone', (await w()) / fit)
  await page.keyboard.press('0')
  say(about(await w(), fit), 'mouse, image: 0 goes back', await w())
  await page.keyboard.press('+')
  say(about((await w()) / fit, 1.25, 0.02), 'mouse, image: + zooms', (await w()) / fit)
  await page.keyboard.press('0')
  // Safari on a Mac: a trackpad's pinch.
  await page.evaluate(() => {
    for (const [type, scale] of [['gesturestart', 1], ['gesturechange', 1.4], ['gesturechange', 2]]) document.querySelector('.viewer-stage img').dispatchEvent(Object.assign(new Event(type, { bubbles: true, cancelable: true }), { scale, clientX: 150, clientY: 300 }))
  })
  say(about((await w()) / fit, 2, 0.02), 'mouse, image: Safari’s pinch on a trackpad does', (await w()) / fit)
}

/** What else fingers do. */
async function rest(p, app) {
  const where = app ? 'app' : 'tab'
  const { page } = p
  await p.go(`/s/${SID}`, '.md-diagram-img img')
  await page.locator('.md-diagram-img').first().click()
  await page.waitForSelector('.diagram-canvas img')
  await sleep(200)
  const fit = await p.at('.diagram-canvas img')
  await p.pinch(195, 420, 40, 100)
  const r = await p.at('.diagram-canvas img')
  say(about(r.w / fit.w, 2.5, 0.05) && (await p.scale()) === 1, `${where}, diagram: a pinch zooms it, and not the page`, { times: r.w / fit.w, page: await p.scale() })
  await p.tap(195, 420, 2)
  say(about((await p.at('.diagram-canvas img')).w, r.w), `${where}, diagram: a double tap does nothing`, (await p.at('.diagram-canvas img')).w)
  if (opt.browser !== 'chromium') return

  await p.go(`/s/${SID}`, '.code pre')
  const left = () => page.evaluate(() => document.querySelector('.code pre').scrollLeft)
  await page.evaluate(() => document.querySelector('.code pre').scrollIntoView({ block: 'center' }))
  await sleep(200)
  const code = await p.at('.code pre')
  await p.drag([[300, code.y]], [[120, code.y]])
  say((await left()) > 100, `${where}, code: scrolls sideways`, await left())
  const top = () => page.evaluate(() => Math.round(document.querySelector('.timeline').scrollTop))
  const y = await top()
  await p.drag([[200, 300]], [[200, 500]])
  say(y - (await top()) > 150, `${where}, chat: scrolls with the finger`, y - (await top()))
  await p.drag([[180, 300], [220, 300]], [[180, 450], [220, 450]])
  say((await p.scale()) === 1, `${where}, chat: two fingers moving side by side don’t zoom`, await p.scale())

  await p.go('/', '.sw .sw-top')
  const row = await p.at('.sw .sw-top')
  await p.drag([[300, row.y]], [[180, row.y + 4]])
  say((await page.locator('.sw.swiped').count()) === 1, `${where}, list: a swipe uncovers Archive`, await page.locator('.sw.swiped').count())
}

const run = async (app, checks) => {
  let p
  try {
    p = await open(app)
    for (const f of checks) await f(p, app)
  } catch (e) {
    say(false, `${app ? 'app' : 'tab'}: ${checks.map((f) => f.name)}`, String(e.message || e).split('\n')[0])
  } finally {
    await p?.end().catch((e) => say(false, 'errors', e.message))
  }
}
await Promise.all([run(true, [pageZoom]), run(false, [pageZoom]), run(true, [image]), run(false, [image, mouse]), run(true, [rest]), run(false, [rest])])
srv.close()
if (failed) {
  console.error(`${failed} of the checks failed`)
  process.exit(1)
}
