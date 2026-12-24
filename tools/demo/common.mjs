// What shoot.mjs (README, manual, launch video) and lp.mjs (the landing
// page's media) share: the browser, the phone, fonts, taps, and the demo
// made to look as it does on a server with Podman.
import { execFileSync, execSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { work } from './stage.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

export async function loadPlaywright() {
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

export const phone = { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true }

// Chromium's screencast sends frames in CSS pixels, so a phone with
// deviceScaleFactor 2 would be filmed at 390x844. Instead the video's
// phone is a 780x1688 screen whose pages are told to lay out 390 CSS
// pixels wide, zoomed in twice: the same layout, filmed at full size.
export const phone2x = { viewport: { width: 780, height: 1688 }, deviceScaleFactor: 1, isMobile: true, hasTouch: true }
export function zoom2x() {
  const obs = new MutationObserver(() => {
    const m = document.querySelector('meta[name=viewport]')
    if (!m) return
    obs.disconnect()
    const rest = m.content.split(',').map((x) => x.trim()).filter((x) => !/^(width|initial-scale|minimum-scale|maximum-scale)=/.test(x))
    m.content = ['width=390', 'initial-scale=2', 'minimum-scale=2', 'maximum-scale=2', ...rest].join(', ')
  })
  obs.observe(document, { childList: true, subtree: true })
}

// A dot where the "finger" taps, so viewers can follow along.
export function tapDot() {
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
export const tapper = (page, { pause = 180 } = {}) => async (loc, click = true) => {
  await loc.scrollIntoViewIfNeeded()
  const b = await loc.boundingBox()
  await page.evaluate(([x, y]) => window.__tap(x, y), [b.x + b.width / 2, b.y + b.height / 2])
  await sleep(pause)
  if (click) await loc.click()
}

export async function waitStatus(demo, sid, ok) {
  for (let i = 0; i < 600; i++) {
    const st = await demo.api('GET', '/api/state')
    const s = st.sessions.find((x) => x.id === sid)
    if (s && ok(s.status)) return s
    await sleep(100)
  }
  throw new Error(`session ${sid} never got there`)
}

// The phone's system font is SF Pro; here the UI's font stack would end
// on a CJK font (centered "…" and all). Inter is the nearest stand-in.
// then: the fonts for what Inter lacks (Japanese, in the manual's).
export function systemFont({ font, then = 'sans-serif' }) {
  addEventListener('DOMContentLoaded', () => {
    const s = document.createElement('style')
    s.textContent = `@font-face { font-family: DemoInter; src: url(data:font/woff2;base64,${font}) format('woff2'); font-weight: 100 900 }
      :root { --font: DemoInter, ${then} !important }
      body, button, input, textarea, select { font-family: DemoInter, ${then} }`
    document.head.append(s)
  })
}
export const inter = () => fs.readFileSync(path.join(here, 'fonts/inter-latin.woff2')).toString('base64')

// The browser's environment with a Japanese font, Noto Sans CJK JP (a
// phone would have Hiragino Sans; without one, Japanese comes out in a
// Chinese font): the system's, or one in the folder DEMO_FONTS.
export function japaneseFont(base = process.env) {
  const env = { ...base }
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
export const serverPaths = (text, home = '/home/collie') => text.replaceAll(work + '/projects', home + '/projects').replaceAll(work + '/data', home + '/.collie')
export function serverLike(o) {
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
// serverLike, with the standard image's four agents in the containers.
export function serverLike4(o) {
  serverLike(o)
  if (o?.agents?.container) Object.assign(o.agents.container, { claude: true, codex: true, antigravity: true, opencode: true })
  return o
}
// What recipe-box's agents connected to lately, as its proxy would have it.
export const recentConnections = (now) => [
  { host: 'fonts.googleapis.com', port: 443, blocked: 'list', count: 3, last: now - 2 * 60_000 },
  { host: 'registry.npmjs.org', port: 443, count: 38, last: now - 4 * 60_000 },
  { host: 'github.com', port: 443, count: 5, last: now - 9 * 60_000 },
  { host: '192.168.1.20', port: 80, blocked: 'address', count: 1, last: now - 26 * 60_000 },
]

// Scrolls el's scrolling box so that el starts margin pixels below its top
// (less than the gap between cards, which would show the card above's edge).
export async function scrollToTop(loc, margin = 14) {
  await loc.evaluate((el, m) => {
    el.scrollIntoView({ block: 'start' })
    for (let p = el.parentElement; p; p = p.parentElement) {
      if (p.scrollHeight > p.clientHeight && /auto|scroll/.test(getComputedStyle(p).overflowY)) return p.scrollBy(0, -m)
    }
    scrollBy(0, -m)
  }, margin)
}
