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
//
// --only=manual shoots the user manual's phone screenshots instead, into
// docs/manual/images/: each as <name>.webp (English UI) and <name>.ja.webp
// (Japanese UI, with the demo's conversations in Japanese too). Like the
// video it is only made when asked for. It needs ffmpeg with libwebp
// (FFMPEG=path, else the one on PATH) and the font Noto Sans CJK JP
// (installed, or in the folder DEMO_FONTS). `mise run manual-shots` brings
// both from conda.
//
// --shots=sidebar,home re-shoots only those (in both languages; with mise,
// `mise run manual-shots sidebar,home`). To add a screenshot, add it to
// manualShots below.
import { execFileSync, execSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { writeGif } from './gif.mjs'
import { encode, recorder } from './screencast.mjs'
import { buildCollie, repoRoot, stage, work } from './stage.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const outDir = path.join(repoRoot, 'docs/images')
const manualDir = path.join(repoRoot, 'docs/manual/images')
const arg = (k) => (process.argv.find((a) => a.startsWith(`--${k}=`)) || '').slice(k.length + 3)
const only = arg('only').split(',').filter(Boolean)
// The video and the manual's screenshots are only made when asked for.
const want = (k) => (only.length === 0 && k !== 'video' && k !== 'manual') || only.includes(k)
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
async function newContext(opts, scheme, b = browser) {
  const ctx = await b.newContext({ locale: 'en-US', timezoneId: 'UTC', colorScheme: scheme, deviceScaleFactor: 2, ...opts })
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
    // The mode is under Advanced settings; a worktree is the default.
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

// Shows the projects as isolated, as they are on a server with Podman, with
// Claude in their containers: the demo runs them on the host, as it has no
// containers.
function isolated(m) {
  for (const p of [...(m.projects || []), m.project]) if (p && !p.home) p.runtime = 'container'
  if (m.agents?.container) m.agents.container.claude = true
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
// then: the fonts for what Inter lacks (Japanese, in the manual's).
function systemFont({ font, then = 'sans-serif' }) {
  addEventListener('DOMContentLoaded', () => {
    const s = document.createElement('style')
    s.textContent = `@font-face { font-family: DemoInter; src: url(data:font/woff2;base64,${font}) format('woff2'); font-weight: 100 900 }
      :root { --font: DemoInter, ${then} !important }
      body, button, input, textarea, select { font-family: DemoInter, ${then} }`
    document.head.append(s)
  })
}
const inter = () => fs.readFileSync(path.join(here, 'fonts/inter-latin.woff2')).toString('base64')

async function video(out) {
  const demo = await stage(browser, { bin, speed: 1.5 })
  const ctx = await newContext({ ...phone2x, bypassCSP: true }, 'dark')
  await ctx.addInitScript(zoom2x)
  await ctx.addInitScript(systemFont, { font: inter() })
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
    // The mode is under Advanced settings; a worktree is the default.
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

// ---- the user manual's screenshots: a phone, light, in English and Japanese ----

const ffmpeg = process.env.FFMPEG || 'ffmpeg'

// Writes a screenshot as WebP, at the best quality that stays under 100 KB
// (the manual is embedded in the binary).
function webp(png, file) {
  for (const q of [82, 75, 68, 60, 52]) {
    execFileSync(ffmpeg, ['-hide_banner', '-loglevel', 'error', '-y', '-f', 'png_pipe', '-i', '-', '-c:v', 'libwebp', '-quality', String(q), '-compression_level', '6', file], {
      input: png,
    })
    if (fs.statSync(file).size <= 100 * 1024) return
  }
  console.warn(`${path.basename(file)} is over 100 KB`)
}

// The browser's environment with a Japanese font, Noto Sans CJK JP (a
// phone would have Hiragino Sans; without one, Japanese comes out in a
// Chinese font): the system's, or one in the folder DEMO_FONTS.
function japaneseFont() {
  const env = { ...process.env }
  if (process.env.DEMO_FONTS) {
    const conf = path.join(here, '.bin/fonts.conf')
    fs.mkdirSync(path.dirname(conf), { recursive: true })
    fs.writeFileSync(
      conf,
      `<?xml version="1.0"?>\n<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">\n<fontconfig>\n` +
        `  <include ignore_missing="yes">/etc/fonts/fonts.conf</include>\n  <dir>${path.resolve(process.env.DEMO_FONTS)}</dir>\n` +
        `  <cachedir>${path.join(here, '.bin/fontcache')}</cachedir>\n</fontconfig>\n`,
    )
    env.FONTCONFIG_FILE = conf
  }
  let found = ''
  try {
    found = execFileSync('fc-list', ['Noto Sans CJK JP', 'family'], { env, encoding: 'utf8' })
  } catch {}
  if (!found.trim())
    throw new Error(
      'the Japanese screenshots need the font Noto Sans CJK JP: install it (fonts-noto-cjk), or ' +
        'mise install conda:font-ttf-noto-cjk@2.004 and DEMO_FONTS="$(mise where conda:font-ttf-noto-cjk@2.004)/fonts"',
    )
  return env
}

// The demo as it is on a server with Podman: projects in isolated
// containers (the demo has none and runs them on the host), in the server
// user's home, and recipe-box let out only to an allowlist.
const serverPaths = (text) => text.replaceAll(work + '/projects', '/home/collie/projects').replaceAll(work + '/data', '/home/collie/.collie')
function serverLike(o) {
  if (!o || typeof o !== 'object') return o
  for (const p of [...(Array.isArray(o.projects) ? o.projects : []), o.project]) {
    if (!p || typeof p !== 'object' || p.home) continue
    p.runtime = 'container'
    if (p.name === 'recipe-box') Object.assign(p, { network: 'allowlist', netAllow: ['github.com', '*.github.com', '*.githubusercontent.com', 'registry.npmjs.org'] })
  }
  if (o.sandbox && typeof o.sandbox === 'object') Object.assign(o.sandbox, { available: true, ready: true, limits: true })
  if (o.agents?.container) o.agents.container.claude = true
  return o
}
// What recipe-box's agents connected to lately, as its proxy would have it.
const recentConnections = (now) => [
  { host: 'fonts.googleapis.com', port: 443, blocked: 'list', count: 3, last: now - 2 * 60_000 },
  { host: 'registry.npmjs.org', port: 443, count: 38, last: now - 4 * 60_000 },
  { host: 'github.com', port: 443, count: 5, last: now - 9 * 60_000 },
  { host: '192.168.1.20', port: 80, blocked: 'address', count: 1, last: now - 26 * 60_000 },
]

async function manualContext(b, demo, lang) {
  const ja = lang === 'ja'
  // The UI's language comes from the browser's (until one is picked under
  // Account → Language), as on a phone set to Japanese.
  const ctx = await newContext({ ...phone, bypassCSP: true, locale: ja ? 'ja-JP' : 'en-US', timezoneId: manualText[lang].tz }, 'light', b)
  await ctx.addInitScript(systemFont, { font: inter(), then: "'Noto Sans CJK JP', sans-serif" })
  // Notifications are allowed in the browser, not turned on in Collie yet.
  await ctx.grantPermissions(['notifications'], { origin: demo.base })
  // The Getting started checklist, put away (its × button).
  const { me } = await demo.api('GET', '/api/state')
  await ctx.addInitScript((key) => localStorage.setItem(key, 'hidden'), 'collie.start.' + me.id)
  await ctx.route(
    (u) => u.pathname.startsWith('/api/'),
    async (route) => {
      const req = route.request()
      if (req.method() === 'GET' && /^\/api\/projects\/[^/]+\/network$/.test(new URL(req.url()).pathname)) return route.fulfill({ json: { recent: recentConnections(Date.now()) } })
      const res = await route.fetch()
      if (!(res.headers()['content-type'] || '').includes('json')) return route.fulfill({ response: res })
      await route.fulfill({ response: res, json: serverLike(JSON.parse(serverPaths(await res.text()))) })
    },
  )
  await ctx.routeWebSocket(/\/api\/ws$/, (ws) => {
    const server = ws.connectToServer()
    ws.onMessage((m) => server.send(m))
    server.onMessage((m) => {
      let o = null
      try {
        o = typeof m === 'string' && JSON.parse(serverPaths(m))
      } catch {}
      ws.send(o ? JSON.stringify(serverLike(o)) : m)
    })
  })
  return ctx
}

// What the demo's user types into the forms, and the UI labels the script
// looks for, in each language.
const manualText = {
  en: {
    newSession: 'Add a print button to each recipe card that prints only that recipe',
    schedule: 'Check the dependencies for updates. If any can be updated safely, update them, run the tests and open a pull request.',
    scheduleName: 'Weekly dependency check',
    notifications: 'Notifications',
    bedtime: 'Bedtime mode',
    tz: 'UTC', // the browser's (manualContext)
    weekly: 'Weekly',
    // recipe-box's issues; the first is the one the search session works on.
    issues: [
      { title: 'Find recipes by ingredient', status: 'todo', priority: 2, labels: ['search'], mine: true },
      { title: 'Recipe photos load slowly on phones', status: 'todo', priority: 1, labels: ['bug', 'mobile'], mine: true },
      { title: 'Print button on each recipe card', status: 'todo', priority: 3, labels: ['ui'], checklist: ['Prints only that recipe', 'No buttons on paper'] },
      { title: 'Shopping list from a recipe', status: 'backlog', priority: 4, labels: ['feature'] },
      { title: 'Convert grams and ounces', status: 'backlog' },
      { title: 'Dark mode', status: 'in_review', priority: 3, labels: ['ui'], mine: true },
    ],
  },
  ja: {
    newSession: 'レシピのカードごとに印刷ボタンを付けて、そのレシピだけを印刷できるようにしてください',
    schedule: '依存パッケージの更新を確かめてください。安全に更新できるものがあれば更新し、テストを実行してプルリクエストを作ってください。',
    scheduleName: '依存パッケージの週次チェック',
    notifications: '通知',
    bedtime: 'おやすみモード',
    tz: 'Asia/Tokyo',
    weekly: '毎週',
    issues: [
      { title: '材料からレシピを探せるようにする', status: 'todo', priority: 2, labels: ['検索'], mine: true },
      { title: 'スマホでレシピの写真の表示が遅い', status: 'todo', priority: 1, labels: ['バグ', 'スマホ'], mine: true },
      { title: 'レシピのカードに印刷ボタンを付ける', status: 'todo', priority: 3, labels: ['UI'], checklist: ['そのレシピだけを印刷する', '紙にボタンを出さない'] },
      { title: 'レシピから買い物リストを作る', status: 'backlog', priority: 4, labels: ['機能'] },
      { title: 'グラムとオンスを換算する', status: 'backlog' },
      { title: 'ダークモード', status: 'in_review', priority: 3, labels: ['UI'], mine: true },
    ],
  },
}

// Scrolls el's scrolling box so that el starts margin pixels below its top
// (less than the gap between cards, which would show the card above's edge).
async function scrollToTop(loc, margin = 14) {
  await loc.evaluate((el, m) => {
    el.scrollIntoView({ block: 'start' })
    for (let p = el.parentElement; p; p = p.parentElement) {
      if (p.scrollHeight > p.clientHeight && /auto|scroll/.test(getComputedStyle(p).overflowY)) return p.scrollBy(0, -m)
    }
    scrollBy(0, -m)
  }, margin)
}

// The manual's screenshots, in the order they are shot. Those marked after
// are shot once the search session's approval is answered and its work
// committed. ready() opens the screen and gets it ready; the shot is the
// phone's screen, cut off below clip (a locator) when there is one, and
// height makes the screen taller for a section that wouldn't fit.
const manualShots = [
  {
    name: 'sidebar',
    async ready({ page, show }) {
      await show('#/')
      await page.locator('.srow').nth(3).waitFor()
    },
  },
  {
    name: 'approval',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}`)
      await page.locator('.ask-actions').waitFor()
    },
  },
  {
    name: 'session-chat',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.webhook.id}`)
      await page.locator('.timeline').waitFor()
    },
  },
  {
    name: 'home',
    async ready({ page, show, demo }) {
      const home = (await demo.api('GET', '/api/state')).projects.find((p) => p.home)
      const [title, prompt] = demo.ask.home
      const h = await demo.api('POST', '/api/sessions', { projectId: home.id, agent: 'claude', title, prompt })
      await waitStatus(demo, h.id, (s) => s === 'idle')
      await show(`#/s/${h.id}`)
      await page.locator('.timeline').waitFor()
    },
  },
  {
    name: 'new-project',
    clip: (page) => page.locator('.plist'),
    async ready({ page, show }) {
      await show('#/projects?new=1')
      const form = page.locator('form.card')
      await form.locator('[role=radio]').nth(1).click()
      await form.locator('input.mono').fill('https://github.com/example/recipe-box.git')
      await form.locator('input.mono').blur()
    },
  },
  {
    name: 'new-session',
    // Taller than the phone: with four agents, Advanced settings would end
    // under the tab bar.
    height: 960,
    clip: (page) => page.locator('.new-adv'),
    async ready({ page, show, demo, text }) {
      await show(`#/new?project=${demo.projects.recipe.id}`)
      const box = page.locator('.composer-box textarea')
      await box.fill(text.newSession)
      await box.blur()
      await page.locator('.new-adv summary').click()
    },
  },
  {
    name: 'schedule',
    async ready({ page, show, demo, text }) {
      await show('#/schedules/new')
      const form = page.locator('form')
      await form.locator('textarea').first().fill(text.schedule)
      await form.locator('select').first().selectOption(demo.projects.shop.id)
      await form.locator('button', { hasText: text.weekly }).click()
      await form.locator('input:not([type])').first().fill(text.scheduleName)
      await form.locator('input:not([type])').first().blur()
    },
  },
  {
    name: 'project-settings',
    height: 1400,
    clip: (page) => page.locator('.card', { has: page.locator('.net-h') }),
    async ready({ page, show, demo }) {
      await show(`#/p/${demo.projects.recipe.id}/settings`)
      await page.locator('.net-h + * .list-row').first().waitFor()
      await scrollToTop(this.clip(page))
    },
  },
  {
    name: 'agent-accounts',
    async ready({ page, show }) {
      await show('#/account/agents')
      await page.locator('.card').nth(2).waitFor()
    },
  },
  {
    name: 'notifications',
    clip: (page, text) => page.locator('section.card', { has: page.locator('h3', { hasText: text.notifications }) }).first(),
    async ready({ page, show, text }) {
      await show('#/account')
      await scrollToTop(this.clip(page, text))
    },
  },
  {
    // While the search session, started from the first issue, waits.
    name: 'issues',
    async ready({ page, show, demo }) {
      await show(`#/p/${demo.projects.recipe.id}/issues`)
      await page.locator('.ilist-group').nth(2).waitFor()
    },
  },
  {
    name: 'changes',
    after: true,
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/changes`)
      await page.locator('.commit').first().waitFor()
      await page.locator('.cfile .row-btn', { hasText: 'src/app.js' }).click()
    },
  },
  {
    name: 'preview',
    after: true,
    clip: (page) => page.locator('.ports-hint'),
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/ports`)
      await page.locator('.port-row').first().waitFor({ timeout: 15_000 })
    },
  },
  // Last: from here on the page's clock is stopped in the evening.
  {
    name: 'bedtime-settings',
    clip: (page, text) => page.locator('section.card', { has: page.locator('h3', { hasText: text.bedtime }) }).first(),
    async ready({ page, show, demo, text }) {
      await demo.api('PATCH', '/api/me/session-prefs', { bedtime: { on: true, start: '23:00', end: '06:00' } })
      // Before bedtime: the card, without the question over it.
      await page.clock.setFixedTime(nextClockTime(text.tz, 21, 30))
      await show('#/account')
      await scrollToTop(this.clip(page, text))
    },
  },
  {
    // Opening Collie at bedtime (set here too, for `manual-shots bedtime`).
    name: 'bedtime',
    async ready({ page, show, demo, text }) {
      await demo.api('PATCH', '/api/me/session-prefs', { bedtime: { on: true, start: '23:00', end: '06:00' } })
      await page.clock.setFixedTime(nextClockTime(text.tz, 23, 40))
      await show('#/')
      await page.locator('.bedtime-screen').waitFor()
    },
  },
]

// The next time a clock in tz shows hh:mm (tz without daylight saving, as
// the manual's are).
function nextClockTime(tz, hh, mm) {
  const now = Math.floor(Date.now() / 60_000) * 60_000
  const c = Object.fromEntries(
    new Intl.DateTimeFormat('en-GB', { timeZone: tz, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
      .formatToParts(now)
      .map((p) => [p.type, p.value]),
  )
  // The clock's time read as UTC, less the real time: the zone's offset.
  const offset = Date.UTC(+c.year, +c.month - 1, +c.day, +c.hour, +c.minute) - now
  let t = Date.UTC(+c.year, +c.month - 1, +c.day, hh, mm) - offset
  if (t <= now) t += 24 * 3600_000
  return new Date(t)
}

async function manual() {
  try {
    if (!execFileSync(ffmpeg, ['-hide_banner', '-encoders'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).includes('libwebp')) throw new Error()
  } catch {
    throw new Error(`the manual's screenshots need ffmpeg with libwebp (FFMPEG=path): mise x conda:ffmpeg@8.1.2 -- node shoot.mjs --only=manual`)
  }
  const names = arg('shots').split(',').filter(Boolean)
  for (const n of names) if (!manualShots.some((s) => s.name === n)) throw new Error(`no manual screenshot named ${n}`)
  const shots = manualShots.filter((s) => !names.length || names.includes(s.name))
  const env = japaneseFont()
  fs.mkdirSync(manualDir, { recursive: true })
  for (const lang of ['en', 'ja']) {
    // A browser of its own for each language, with the Japanese font: its
    // own controls (a time field) follow the browser's language, not the
    // page's. Not the headless shell, whose notifications are always
    // blocked (Account → Notifications says so).
    const ja = lang === 'ja'
    const b = await chromium.launch({ channel: 'chromium', args: [`--lang=${ja ? 'ja' : 'en-US'}`], env: { ...env, LANG: ja ? 'ja_JP.UTF-8' : 'en_US.UTF-8' } })
    try {
      await manualIn(b, lang, shots)
    } finally {
      await b.close()
    }
  }
}

async function manualIn(b, lang, shots) {
  const demo = await stage(b, { bin, lang })
  try {
    // Two Claude accounts (made-up tokens: the fake claude never uses them).
    await demo.api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-demo', name: lang === 'ja' ? '個人' : 'Personal' })
    await demo.api('POST', '/api/me/claude/accounts', {
      name: lang === 'ja' ? '仕事用 API キー' : 'Work API key',
      kind: 'apikey',
      values: { ANTHROPIC_API_KEY: 'sk-ant-api03-demo' },
      clear: [],
    })
    // A schedule, for the sidebar's next run.
    const text = manualText[lang]
    await demo.api('POST', '/api/schedules', {
      projectId: demo.projects.shop.id,
      title: text.scheduleName,
      prompt: text.schedule,
      agent: 'claude',
      mode: 'acceptEdits',
      worktree: true,
      cron: '0 9 * * 1',
      tz: lang === 'ja' ? 'Asia/Tokyo' : 'UTC',
    })
    // recipe-box's issues, and the search session started from the first.
    const { me } = await demo.api('GET', '/api/state')
    const made = []
    for (const { mine, checklist, ...x } of text.issues) {
      made.push(
        await demo.api('POST', '/api/issues', {
          projectId: demo.projects.recipe.id,
          ...x,
          ...(mine && { assignee: me.id }),
          ...(checklist && { checklist: checklist.map((line, i) => ({ text: line, done: i === 0 })) }),
        }),
      )
    }
    demo.search = await demo.startSearch({ issue: made[0].id })
    await waitStatus(demo, demo.search.id, (s) => s === 'waiting')
    await waitStatus(demo, demo.sessions.dark.id, (s) => s === 'waiting')
    await sleep(500)

    const ctx = await manualContext(b, demo, lang)
    const page = await ctx.newPage()
    // Each screen is loaded afresh, as when opened from a link.
    const show = async (hash) => {
      await page.goto('about:blank')
      await page.goto(demo.base + '/' + hash)
      await page.waitForLoadState('networkidle')
      await page.evaluate(async () => {
        await document.fonts.ready
      })
    }
    let answered = false
    for (const s of shots) {
      if (s.after && !answered) {
        // Allow its npm test, then have it commit what it made.
        await show(`#/s/${demo.search.id}`)
        await page.locator('.ask-actions .btn.primary').click()
        await waitStatus(demo, demo.search.id, (st) => st === 'idle')
        await demo.api('POST', `/api/sessions/${demo.search.id}/messages`, { text: demo.ask.commit })
        for (let i = 0; !(await demo.api('GET', `/api/sessions/${demo.search.id}/changes`)).commits?.length; i++) {
          if (i > 300) throw new Error('the search session did not commit')
          await sleep(100)
        }
        await waitStatus(demo, demo.search.id, (st) => st === 'idle')
        answered = true
      }
      await page.setViewportSize({ width: phone.viewport.width, height: s.height || phone.viewport.height })
      await s.ready({ page, show, demo, text })
      await sleep(900)
      const view = page.viewportSize()
      let clip = { x: 0, y: 0, ...view }
      if (s.clip) {
        const box = await s.clip(page, text).boundingBox()
        clip.height = Math.min(view.height, Math.ceil(box.y + box.height + 12))
      }
      webp(await page.screenshot({ clip }), path.join(manualDir, `${s.name}${lang === 'ja' ? '.ja' : ''}.webp`))
    }
    await ctx.close()
  } finally {
    demo.stop()
  }
}

try {
  if (want('desktop') || want('mobile')) await stills()
  if (want('gif')) await film('dark')
  if (want('video')) await video(videoOut)
  if (want('manual')) await manual()
} finally {
  await browser.close()
}
if (want('desktop') || want('mobile') || want('gif')) {
  for (const f of fs.readdirSync(outDir).sort()) console.log(`${(fs.statSync(path.join(outDir, f)).size / 1024).toFixed(0).padStart(6)} KB  docs/images/${f}`)
}
if (want('video')) {
  for (const f of fs.readdirSync(videoOut).sort()) console.log(`${(fs.statSync(path.join(videoOut, f)).size / 1024).toFixed(0).padStart(6)} KB  ${path.join(videoOut, f)}`)
}
if (want('manual')) {
  for (const f of fs.readdirSync(manualDir).sort()) console.log(`${(fs.statSync(path.join(manualDir, f)).size / 1024).toFixed(0).padStart(6)} KB  docs/manual/images/${f}`)
}
