// Shoots the README screenshots and demo GIF into docs/images/.
//
//   mise run shots   (= mise run web && cd tools/demo && npm ci && node shoot.mjs)
//
// It builds and runs a throwaway Collie whose "claude" is
// fake-claude.mjs, so it needs no agent account and gives the same
// pictures every time. Pass --only=desktop,mobile,gif to shoot a subset.
//
// --only=video films the launch video instead (mise run video): an MP4,
// a WebM, a GIF and stills in tools/demo/out/, or in --out=DIR.
import { execSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { writeGif } from './gif.mjs'
import { encode, recorder } from './screencast.mjs'
import { buildCollie, repoRoot, stage, work } from './stage.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const outDir = path.join(repoRoot, 'docs/images')
const arg = (k) => (process.argv.find((a) => a.startsWith(`--${k}=`)) || '').slice(k.length + 3)
const only = arg('only').split(',').filter(Boolean)
// The video is only made when asked for.
const want = (k) => (only.length === 0 && k !== 'video') || only.includes(k)
const videoOut = path.resolve(arg('out') || path.join(here, 'out'))
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function loadPlaywright() {
  try {
    return await import('playwright')
  } catch {}
  // Fall back to a global install (e.g. the one inside @playwright/mcp),
  // also of the system Node when mise runs its own.
  const roots = [execSync('npm root -g', { encoding: 'utf8' }).trim(), '/usr/local/lib/node_modules', '/usr/lib/node_modules']
  for (const g of roots) {
    for (const p of ['playwright', '@playwright/mcp/node_modules/playwright']) {
      const f = path.join(g, p, 'index.mjs')
      if (fs.existsSync(f)) return import(pathToFileURL(f).href)
    }
  }
  throw new Error('Playwright not found: npm i playwright && npx playwright install chromium')
}

const { chromium } = await loadPlaywright()
const bin = buildCollie()
const browser = await chromium.launch()
fs.mkdirSync(outDir, { recursive: true })

const phone = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }
async function newContext(opts, scheme) {
  const ctx = await browser.newContext({ locale: 'en-US', timezoneId: 'UTC', colorScheme: scheme, deviceScaleFactor: 2, ...opts })
  // The demo runs without passkeys; hide the banner nagging about it.
  await ctx.addInitScript(() => {
    addEventListener('DOMContentLoaded', () => {
      const s = document.createElement('style')
      s.textContent = '.banner.warn { display: none !important }'
      document.head.append(s)
    })
  })
  return ctx
}
const newPage = async (opts, scheme) => (await newContext(opts, scheme)).newPage()

// A dot where the "finger" taps, so viewers can follow along.
function tapDot() {
  window.__tap = (x, y) => {
    const d = document.createElement('div')
    d.style.cssText = `position:fixed;left:${x - 22}px;top:${y - 22}px;width:44px;height:44px;border-radius:50%;
      background:rgb(255 255 255 / 45%);border:2px solid rgb(255 255 255 / 85%);box-shadow:0 0 0 1px rgb(0 0 0 / 25%);
      z-index:99999;pointer-events:none;transition:transform .45s,opacity .45s`
    document.body.append(d)
    requestAnimationFrame(() => requestAnimationFrame(() => { d.style.transform = 'scale(1.5)'; d.style.opacity = '0' }))
    setTimeout(() => d.remove(), 600)
  }
}
// tap(locator) shows the dot, then taps; tap(locator, false) only shows it.
const tapper = (page) => async (loc, click = true) => {
  await loc.scrollIntoViewIfNeeded()
  const b = await loc.boundingBox()
  await page.evaluate(([x, y]) => window.__tap(x, y), [b.x + b.width / 2, b.y + b.height / 2])
  await sleep(180)
  if (click) await loc.click()
}

async function waitStatus(demo, sid, ok) {
  for (let i = 0; i < 600; i++) {
    const st = await demo.api('GET', '/api/state')
    const s = st.sessions.find((x) => x.id === sid)
    if (s && ok(s.status)) return s
    await sleep(100)
  }
  throw new Error(`session ${sid} never got there`)
}

async function open(page, base, hash) {
  await page.goto(base + '/' + hash)
  await page.waitForLoadState('networkidle')
  await sleep(600)
}

// ---- stills: desktop and phone, dark and light ----

async function stills() {
  const demo = await stage(browser, { bin })
  try {
    const search = await demo.startSearch()
    await waitStatus(demo, search.id, (s) => s === 'waiting')
    await waitStatus(demo, demo.sessions.dark.id, (s) => s === 'waiting')
    await sleep(500)
    for (const scheme of ['dark', 'light']) {
      if (want('desktop')) {
        const page = await newPage({ viewport: { width: 1280, height: 800 } }, scheme)
        await open(page, demo.base, `#/s/${search.id}`)
        await page.screenshot({ path: path.join(outDir, `desktop-${scheme}.png`) })
        await page.context().close()
      }
      if (want('mobile')) {
        const page = await newPage(phone, scheme)
        const shot = (name) => page.screenshot({ path: path.join(outDir, `.phone-${name}-${scheme}.png`) })
        await open(page, demo.base, '#/')
        await shot('list')
        await open(page, demo.base, `#/s/${search.id}`)
        await shot('approval')
        await open(page, demo.base, `#/s/${demo.sessions.dark.id}`)
        await shot('question')
        await open(page, demo.base, `#/s/${search.id}/changes`)
        await page.locator('.cfile .row-btn', { hasText: 'src/app.js' }).click()
        await sleep(400)
        await shot('changes')
        await page.context().close()
        await phones(['list', 'approval', 'changes'], scheme)
      }
    }
  } finally {
    demo.stop()
  }
}

// Lays phone screenshots side by side on a transparent background.
async function phones(names, scheme) {
  const src = (n) => path.join(outDir, `.phone-${n}-${scheme}.png`)
  const imgs = names.map((n) => `<img src="data:image/png;base64,${fs.readFileSync(src(n)).toString('base64')}">`).join('')
  const border = scheme === 'dark' ? '#3a3a3e' : '#d9d6d0'
  const page = await browser.newPage({ viewport: { width: 3 * 390 + 2 * 48 + 2 * 24, height: 844 + 2 * 24 }, deviceScaleFactor: 2 })
  await page.setContent(`<style>
    body { margin: 0; padding: 24px; display: flex; gap: 48px; background: transparent }
    img { width: 390px; height: 844px; border-radius: 36px; border: 1px solid ${border}; box-shadow: 0 6px 24px rgb(0 0 0 / 18%) }
  </style>${imgs}`)
  await page.screenshot({ path: path.join(outDir, `mobile-${scheme}.png`), omitBackground: true })
  await page.close()
  for (const n of ['list', 'approval', 'question', 'changes']) fs.rmSync(src(n), { force: true })
}

// ---- the demo GIF: a phone starts a task, approves, reviews ----

async function film(scheme) {
  // The agent plays faster than in real life, to keep the clip short.
  const demo = await stage(browser, { bin, speed: 2 })
  const page = await newPage({ ...phone, deviceScaleFactor: 1.5 }, scheme)
  await page.addInitScript(tapDot)
  const tap = tapper(page)

  await open(page, demo.base, '#/')
  const frames = []
  let recording = true
  const recorder = (async () => {
    let last = Date.now()
    while (recording) {
      const png = await page.screenshot()
      const now = Date.now()
      if (frames.length) frames[frames.length - 1].ms = now - last
      frames.push({ png, ms: 100 })
      last = now
    }
  })()

  try {
    await sleep(1200)
    await tap(page.locator('.side-head .btn.primary'))
    await page.locator('.composer-box textarea').waitFor()
    await sleep(500)
    await page.locator('.proj-chip select').selectOption({ label: 'recipe-box' })
    // The mode is under Advanced settings; a copy of its own is the default.
    await tap(page.locator('.new-adv summary'))
    await page.locator('.new-opts select').first().selectOption('acceptEdits')
    await tap(page.locator('.composer-box textarea'))
    await page.keyboard.type('Add a search box to the recipe list. It should match ingredients too', { delay: 28 })
    await sleep(700)
    await tap(page.locator('.new-session .send'))

    const allow = page.locator('.ask-actions .btn.primary')
    await allow.waitFor({ timeout: 60_000 })
    await sleep(1300)
    await tap(allow)
    const sid = decodeURIComponent(page.url().split('#/s/')[1] || '')
    await waitStatus(demo, sid, (s) => s === 'idle')
    await sleep(1800)

    await tap(page.locator('.media-img').first())
    await sleep(1200)
    await tap(page.locator('.viewer-nav.next'))
    await sleep(1400)
    await tap(page.locator('.viewer-bar .icon-btn').last())
    await sleep(700)

    await tap(page.locator('nav.tabs a.tab').nth(1))
    await sleep(900)
    await tap(page.locator('.cfile .row-btn', { hasText: 'src/app.js' }))
    await sleep(1000)
    await page.mouse.move(195, 500)
    for (let i = 0; i < 8; i++) {
      await page.mouse.wheel(0, 90)
      await sleep(60)
    }
    await sleep(2200)
  } finally {
    recording = false
    await recorder
    await page.context().close()
    demo.stop()
  }
  frames[frames.length - 1].ms = 1500
  writeGif(path.join(outDir, `demo-${scheme}.gif`), frames)
}

// ---- the launch video: the same task, then the preview, the diff and
// what the sandbox does when the agent reaches for the LAN ----

// Shows the projects as isolated, as they are on a server with Podman:
// the demo runs them on the host, as it has no containers.
function isolated(m) {
  for (const p of [...(m.projects || []), m.project]) if (p && !p.home) p.runtime = 'container'
  return m
}

// Chromium's screencast sends frames in CSS pixels, so a phone with
// deviceScaleFactor 2 would be filmed at 390x844. Instead the video's
// phone is a 780x1688 screen whose pages are told to lay out 390 CSS
// pixels wide, zoomed in twice: the same layout, filmed at full size.
const phone2x = { viewport: { width: 780, height: 1688 }, deviceScaleFactor: 1, isMobile: true, hasTouch: true }
function zoom2x() {
  const obs = new MutationObserver(() => {
    const m = document.querySelector('meta[name=viewport]')
    if (!m) return
    obs.disconnect()
    const rest = m.content.split(',').map((x) => x.trim()).filter((x) => !/^(width|initial-scale|minimum-scale|maximum-scale)=/.test(x))
    m.content = ['width=390', 'initial-scale=2', 'minimum-scale=2', 'maximum-scale=2', ...rest].join(', ')
  })
  obs.observe(document, { childList: true, subtree: true })
}

// The phone's system font is SF Pro; here the UI's font stack would end
// on a CJK font (centered "…" and all). Inter is the nearest stand-in.
function systemFont(font) {
  addEventListener('DOMContentLoaded', () => {
    const s = document.createElement('style')
    s.textContent = `@font-face { font-family: DemoInter; src: url(data:font/woff2;base64,${font}) format('woff2'); font-weight: 100 900 }
      :root { --font: DemoInter, sans-serif !important }
      body, button, input, textarea, select { font-family: DemoInter, sans-serif }`
    document.head.append(s)
  })
}

async function video(out) {
  const demo = await stage(browser, { bin, speed: 1.5 })
  const ctx = await newContext({ ...phone2x, bypassCSP: true }, 'dark')
  await ctx.addInitScript(zoom2x)
  await ctx.addInitScript(systemFont, fs.readFileSync(path.join(here, 'fonts/inter-latin.woff2')).toString('base64'))
  await ctx.addInitScript(tapDot)
  await ctx.route(
    (u) => u.pathname === '/api/state',
    async (route) => {
      const res = await route.fetch()
      await route.fulfill({ response: res, json: isolated(await res.json()) })
    },
  )
  await ctx.routeWebSocket(/\/api\/ws$/, (ws) => {
    const server = ws.connectToServer()
    ws.onMessage((m) => server.send(m))
    server.onMessage((m) => {
      let o = null
      try {
        o = typeof m === 'string' && JSON.parse(m)
      } catch {}
      ws.send(o && (o.projects || o.project) ? JSON.stringify(isolated(o)) : m)
    })
  })
  const page = await ctx.newPage()
  const tap = tapper(page)
  // The chat stops following its end when images in it load: catch up.
  const toEnd = async () => {
    const jump = page.locator('.timeline .jump')
    if (await jump.isVisible()) {
      await tap(jump)
      await sleep(700)
    }
  }
  const frames = path.join(work, 'frames')
  const rec = recorder(frames, { width: 780, height: 1688 })
  await open(page, demo.base, '#/')
  await rec.show(page)
  await sleep(300)
  rec.start()

  try {
    // 1. A new session in recipe-box.
    await sleep(1500)
    await tap(page.locator('.side-head .btn.primary'))
    await page.locator('.composer-box textarea').waitFor()
    await sleep(600)
    const project = page.locator('.proj-chip select')
    await tap(project, false)
    await project.selectOption({ label: 'recipe-box' })
    await sleep(450)
    // The mode is under Advanced settings; a copy of its own is the default.
    await tap(page.locator('.new-adv summary'))
    const mode = page.locator('.new-opts select').first()
    await tap(mode, false)
    await mode.selectOption('acceptEdits')
    await sleep(450)
    await tap(page.locator('.composer-box textarea'))
    await page.keyboard.type('Add a search box to the recipe list', { delay: 45 })
    await sleep(600)
    await tap(page.locator('.new-session .send'))

    // 2. It works, then asks to run the tests.
    const allow = page.locator('.ask-actions .btn.primary')
    await allow.waitFor({ timeout: 60_000 })
    await sleep(900)
    rec.mark('approval')
    await sleep(500)
    await tap(allow)
    const sid = decodeURIComponent(page.url().split('#/s/')[1] || '')

    // 3. It shows a screenshot of the result.
    await waitStatus(demo, sid, (s) => s === 'idle')
    await sleep(900)
    await tap(page.locator('.media-img').nth(1))
    await sleep(1200)
    rec.mark('media')
    await sleep(500)
    await tap(page.locator('.viewer-bar .icon-btn').last())
    await sleep(500)
    await toEnd()
    await sleep(1300)

    // 4. The dev server it started, from the Preview tab.
    await tap(page.locator('nav.tabs a.tab', { hasText: 'Preview' }))
    const row = page.locator('.port-row').first()
    await row.waitFor({ timeout: 15_000 })
    await sleep(900)
    rec.mark('ports')
    await sleep(300)
    const opened = ctx.waitForEvent('page')
    await tap(row)
    const preview = await opened
    await preview.waitForURL((u) => !u.pathname.startsWith('/__collie'), { timeout: 15_000 }).catch(() => {})
    await preview.locator('#q').waitFor()
    await sleep(200)
    await rec.show(preview)
    await sleep(900)
    await tapper(preview)(preview.locator('#q'))
    await preview.keyboard.type('tomato', { delay: 140 })
    await sleep(1400)
    rec.mark('preview')
    await sleep(300)
    await page.bringToFront()
    await rec.show(page)
    await preview.close()
    await sleep(500)

    // 5. The diff.
    await tap(page.locator('nav.tabs a.tab', { hasText: 'Changes' }))
    await tap(page.locator('.cfile .row-btn', { hasText: 'src/app.js' }))
    await sleep(900)
    await page.mouse.move(195, 500)
    for (let i = 0; i < 5; i++) {
      await page.mouse.wheel(0, 70)
      await sleep(60)
    }
    await sleep(1000)
    rec.mark('changes')
    await sleep(600)

    // 6. A follow-up that needs the LAN: the sandbox says no.
    await tap(page.locator('nav.tabs a.tab', { hasText: 'Chat' }))
    const box = page.locator('.composer-box textarea')
    await box.waitFor()
    await sleep(700)
    await toEnd()
    await tap(box)
    await page.keyboard.type('Grab the recipe photos from my NAS at 192.168.1.20', { delay: 40 })
    await sleep(400)
    await tap(page.locator('.composer .send'))
    await sleep(300)
    await toEnd()
    await allow.waitFor({ timeout: 60_000 })
    await toEnd()
    await sleep(1100)
    await tap(allow)
    await waitStatus(demo, sid, (s) => s === 'idle')
    await sleep(800)
    await toEnd()
    // Open the failed call: curl's own error.
    await tap(page.locator('.tool.error .row-btn').last())
    await sleep(1800)
    rec.mark('lan')
    await sleep(1000)

    // 7. Where to find it.
    await endCard(page)
    await sleep(3000)
  } finally {
    await rec.stop()
    await ctx.close()
    demo.stop()
  }
  fs.mkdirSync(out, { recursive: true })
  encode(rec, path.join(out, 'collie-demo'), { ffmpeg: process.env.FFMPEG || 'ffmpeg', gifWidth: 360 })
  fs.rmSync(frames, { recursive: true, force: true })
  console.log(`video: ${rec.duration().toFixed(1)} s`)
}

// The last card: the name and where to get it, faded in over the app.
async function endCard(page) {
  const icon = fs.readFileSync(path.join(repoRoot, 'web/public/icon.svg')).toString('base64')
  await page.evaluate(
    async (icon) => {
      await document.fonts.load('700 44px DemoInter')
      const d = document.createElement('div')
      d.style.cssText = `position:fixed;inset:0;z-index:100000;background:#111214;display:flex;flex-direction:column;
        align-items:center;justify-content:center;font-family:DemoInter;-webkit-font-smoothing:antialiased;opacity:0;transition:opacity .6s`
      d.innerHTML = `<img src="data:image/svg+xml;base64,${icon}" width="84" height="84" alt="">
        <div style="margin-top:20px;font-size:44px;font-weight:700;letter-spacing:-1px;color:#f5efe6">Collie</div>
        <div style="margin-top:10px;font-size:19px;font-weight:500;color:#e3a857">github.com/tattsun/collie</div>`
      document.body.append(d)
      requestAnimationFrame(() => requestAnimationFrame(() => (d.style.opacity = '1')))
    },
    icon,
  )
}

try {
  if (want('desktop') || want('mobile')) await stills()
  if (want('gif')) await film('dark')
  if (want('video')) await video(videoOut)
} finally {
  await browser.close()
}
if (want('desktop') || want('mobile') || want('gif')) {
  for (const f of fs.readdirSync(outDir).sort()) console.log(`${(fs.statSync(path.join(outDir, f)).size / 1024).toFixed(0).padStart(6)} KB  docs/images/${f}`)
}
if (want('video')) {
  for (const f of fs.readdirSync(videoOut).sort()) console.log(`${(fs.statSync(path.join(videoOut, f)).size / 1024).toFixed(0).padStart(6)} KB  ${path.join(videoOut, f)}`)
}
