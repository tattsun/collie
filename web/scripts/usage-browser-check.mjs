// Lays out the plan usage at the bottom of the sidebar in a real browser, in
// both languages: the button that makes it a line for each plan adds no
// height to the bars, each line is one, its gauges stand in columns, and as
// wide as the sidebar is, names give way before a figure is cut.
// usage-check.mjs has what the lines say, theme-check.mjs how well they read.
//
// Not part of `mise run test`: it needs Playwright and a browser.
//   mise run usage-check   (or node scripts/usage-browser-check.mjs, run from web/, on what `mise run web` built)
//     --browser=webkit    Safari's engine (default: chromium)
//     --dist=<folder>     another build
//     --shots=<folder>    also take pictures: a laptop with four plans, both ways, light and dark, and one plan
import fs from 'node:fs'
import { createServer } from 'node:http'
import path from 'node:path'
import { parseArgs } from 'node:util'
import { loadPlaywright, phone } from '../../tools/demo/common.mjs'

const { values: opt } = parseArgs({
  options: {
    browser: { type: 'string', default: 'chromium' },
    dist: { type: 'string', default: path.resolve(import.meta.dirname, '../dist') },
    shots: { type: 'string', default: '' },
  },
})
const pw = await loadPlaywright()
const browser = await (pw.default || pw)[opt.browser].launch()

const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }
const srv = createServer((req, res) => {
  const { pathname } = new URL(req.url, 'http://x')
  if (pathname === '/api/auth/status') return res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify({ user: ME }))
  if (pathname.startsWith('/api/')) return res.writeHead(404, { 'content-type': 'application/json' }).end('{}')
  const f = path.join(opt.dist, pathname === '/' ? 'index.html' : path.normalize(pathname))
  fs.readFile(f, (err, b) => (err ? res.writeHead(404).end() : res.writeHead(200, { 'content-type': TYPES[path.extname(f)] || 'application/octet-stream' }).end(b)))
})
await new Promise((ok) => srv.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${srv.address().port}/`

// ---------------------------------------------------------------- the plans

const ME = { id: 'u1', name: 'alice', displayName: 'Alice', admin: true }
const MIN = 60_000
const H = 60 * MIN
const D = 24 * H
const now = Date.now()
const five = (pct, left = 2 * H) => ({ id: 'five_hour', pct, resetsAt: now + left })
const week = (pct, left = 3 * D) => ({ id: 'seven_day', pct, resetsAt: now + left })
const opus = (pct, left = 3 * D) => ({ id: 'seven_day_opus', pct, resetsAt: now + left })
const sonnet = (pct, left = 3 * D) => ({ id: 'seven_day_sonnet', pct, resetsAt: now + left })
const claude = (account, name, windows, age = 0) => ({ [`claude:${account}`]: { agent: 'claude', account, name, windows, updatedAt: now - age } })
const codex = (windows, age = 0) => ({ codex: { agent: 'codex', windows, updatedAt: now - age } })
const primary = (pct, left = 3 * H) => ({ id: 'primary', pct, mins: 300, resetsAt: now + left })
const secondary = (pct, left = 4 * D) => ({ id: 'secondary', pct, mins: 10080, resetsAt: now + left })

const NAMES = { en: ['Personal', 'Work', 'Research'], ja: ['個人', '仕事', '研究'] }
const LONG = { en: 'The research team at Acme, second account', ja: '株式会社アクメ研究開発部の二つめのアカウント' }
const four = (lang, last = NAMES[lang][2]) => ({
  ...claude('1', NAMES[lang][0], [five(12, 4 * H), week(31)], 3 * H),
  ...claude('2', NAMES[lang][1], [five(64, 2.5 * H), week(93, 1 * D), opus(78, 1 * D)]),
  ...claude('3', last, [five(8, 3 * H), week(72, 3 * D), opus(35)]),
  ...codex([primary(24), secondary(41)], 40 * MIN),
})
const full = (lang) => ({
  ...claude('1', LONG[lang], [five(100), week(100), opus(100), sonnet(100)]),
  ...claude('2', LONG[lang], [five(88, 3 * H), week(89, 3 * D), opus(91, 3 * D), sonnet(87, 3 * D)]),
  ...codex([primary(100), secondary(100), { id: 'other:primary', label: 'Another-Model-With-A-Long-Name', pct: 100, mins: 300, resetsAt: now + H }]),
})
/** All that a line holds at most: three windows, a mark in each. */
const three = (lang) => ({
  ...claude('1', NAMES[lang][0], [five(88, 3 * H), week(89, 3 * D), opus(91, 3 * D)]),
  ...claude('2', NAMES[lang][1], [five(71, 3 * H), week(99, 1 * D), { ...opus(94, 3 * D), id: 'seven_day_overage_included' }]),
})
const SETS = {
  four,
  three,
  'from nothing to all': (lang) => ({ ...claude('1', NAMES[lang][0], [five(0), week(100)]), ...claude('2', NAMES[lang][1], [five(1), week(9)]), ...codex([primary(0), secondary(130)], 3 * H) }),
  'a long name': (lang) => four(lang, LONG[lang]),
  'every limit close': full,
  'one plan': (lang) => claude('1', '', [five(47, 2 * H), week(62, 4 * D), opus(20)]),
  'one plan, only a model’s week': () => claude('1', '', [opus(20)]),
}
const TITLES = {
  en: ['Fix the date in the CSV export', 'Speed up the search page', 'Write the release notes', 'Try the new login form', 'Tidy the test fixtures', 'Look into the slow query', 'Dark mode for the charts', 'Update the dependencies', 'Explain the billing code', 'Rename the settings page'],
  ja: ['CSV の書き出しの日付を直す', '検索ページを速くする', 'リリースノートを書く', '新しいログイン画面を試す', 'テストのデータを整理する', '遅いクエリを調べる', 'グラフのダークモード', '依存パッケージを更新する', '請求のコードを説明してもらう', '設定ページの名前を変える'],
}
const state = (lang, usage) => ({
  me: ME,
  users: [ME],
  version: '1.2.3',
  roomDefault: true,
  projects: [{ id: 'home', name: 'Home', home: true, path: '/srv/home' }, { id: 'p1', name: 'app', path: '/srv/app' }, { id: 'p2', name: 'website', path: '/srv/website' }].map((p) => ({ ...p, runtime: 'container', createdAt: 1, ownerUser: 'u1' })),
  sessions: TITLES[lang].map((title, i) => ({ id: 's' + i, projectId: i % 3 ? 'p1' : 'p2', agent: i % 4 ? 'claude' : 'codex', title, mode: 'default', cwd: '/srv/app', status: i ? 'idle' : 'running', createdAt: 1, updatedAt: now - (i + 1) * 23 * MIN, owner: 'u1' })),
  agents: { container: { claude: true, codex: true } },
  usage,
})

/** The sidebar as this state has it, on a laptop's screen. */
async function open(lang, usage, { size = { viewport: { width: 1280, height: 800 } }, at = '', scheme = 'light', zoom = 1 } = {}) {
  const ctx = await browser.newContext({ ...size, deviceScaleFactor: zoom, locale: lang === 'ja' ? 'ja-JP' : 'en-US', colorScheme: scheme, serviceWorkers: 'block' })
  const page = await ctx.newPage()
  page.setDefaultTimeout(10000)
  page.on('pageerror', (e) => say(false, `${lang}: an error on the page`, String(e)))
  await page.route('**/api/state*', (r) => r.fulfill({ json: { t: 'state', ...state(lang, usage) } }))
  await page.routeWebSocket('**/api/ws*', (ws) => ws.send(JSON.stringify({ ...state(lang, usage), t: 'init' })))
  await page.goto(base + at)
  await page.locator('.usage-panel:visible, .usage-lines:visible').first().waitFor()
  return page
}

// ---------------------------------------------------------------- the checks

let failed = 0
const say = (ok, what, got = '') => {
  if (!ok) failed++
  console.log(`${ok ? '✓' : '✗'} ${what}${got === '' ? '' : ': ' + (typeof got === 'object' ? JSON.stringify(got) : got)}`)
}
const height = (page) => page.locator('.side-usage').evaluate((el) => el.getBoundingClientRect().height)
/** The bars without the button, as they were before it. */
const without = async (page) => {
  const style = await page.addStyleTag({ content: '.u-toggle { display: none !important } .side-usage .u-acct, .side-usage .u-reset { padding: 0 !important }' })
  const h = await height(page)
  await style.evaluate((el) => el.remove())
  return h
}
/** What is wrong with how the lines are laid out, and how high they are. */
const lines = (page) =>
  page.evaluate(() => {
    const box = (el) => el.getBoundingClientRect()
    const wrong = []
    const icon = box(document.querySelector('.u-toggle svg'))
    const panel = document.querySelector('.usage-lines')
    const edge = box(panel)
    const over = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom
    if (panel.scrollWidth > panel.clientWidth) wrong.push('wider than the sidebar')
    const right = Math.max(...[...panel.querySelectorAll('.ul-fig')].map((el) => box(el).right))
    const rows = [...panel.querySelectorAll('.ul-row')].map((row) => {
      const who = [...row.querySelector('.ul-who').children]
      for (const el of row.querySelectorAll('.ul-fig')) {
        const r = box(el)
        const text = el.textContent
        if (r.left < edge.left || r.right > edge.right) wrong.push(`${text} is cut`)
        if (over(r, icon)) wrong.push(`${text} is under the button`)
        if (who.some((x) => over(r, box(x)))) wrong.push(`${text} is over the name`)
        // The columns: every gauge as wide, from the same end.
        const at = (right - r.right) / 71
        if (Math.abs(r.width - 66) > 0.1 || Math.abs(at - Math.round(at)) > 0.01) wrong.push(`${text} is out of its column`)
        // In it: the name, the mark, the figure, side by side. Only the name of a model may be cut.
        const pct = el.querySelector('.ul-pct')
        const labels = [...el.querySelectorAll('.ul-label')]
        const parts = [...labels, el.querySelector('.ul-warn'), pct].filter(Boolean)
        const whole = (x) => x.scrollWidth <= x.clientWidth && box(x).left >= r.left + 3 && box(x).right <= r.right - 3
        if (!whole(pct)) wrong.push(`the figure of ${text} is cut`)
        if (!whole(labels.at(-1)) && !/^Sonnet/.test(text)) wrong.push(`the name of ${text} is cut`)
        if (parts.some((x, i) => i && box(x).left < box(parts[i - 1]).right - 0.1)) wrong.push(`${text} has one thing over another`)
        const fill = box(el.querySelector('i')).width / 66
        if (Math.abs(fill - Math.min(1, parseInt(pct.textContent) / 100)) > 0.01) wrong.push(`${text} is filled to ${fill}`)
      }
      return Math.round(box(row).height)
    })
    return { wrong, rows, names: [...panel.querySelectorAll('.u-acct-name')].map((el) => Math.round(box(el).width)) }
  })

for (const lang of ['en', 'ja']) {
  for (const [name, usage] of Object.entries(SETS)) {
    const where = `${lang}, ${name}`
    const page = await open(lang, usage(lang))
    const h = await height(page)
    say(h === (await without(page)), `${where}: the button adds nothing to the bars’ height`, h)
    // By keyboard, and the focus stays on the button.
    await page.locator('.u-toggle').focus()
    await page.keyboard.press('Enter')
    await page.locator('.usage-lines').waitFor()
    say(await page.locator('.u-toggle').evaluate((el) => el === document.activeElement && el.getAttribute('aria-expanded') === 'false'), `${where}: folded with Enter, the focus is still on the button`)
    const got = await lines(page)
    // (All of four windows close to their limits don't fit on one.)
    const most = usage === full ? 2 : 1
    say(!got.wrong.length && got.rows.every((r) => r < 25 * most), `${where}: every plan on ${most === 1 ? 'one line' : 'two lines at most'}, no figure cut, ${Math.round(h - (await height(page)))}px less`, got)
    await page.reload()
    await page.locator('.usage-lines').waitFor()
    say((await page.locator('.usage-panel').count()) === 0, `${where}: still folded after a reload`)
    // Even narrower than the sidebar is, or with larger text: more lines, but every figure.
    await page.addStyleTag({ content: ':root { --sidebar: 230px }' })
    const narrow = await lines(page)
    say(!narrow.wrong.length, `${where}: at 230px, no figure cut`, narrow)
    await page.locator('.ul-row').last().click()
    await page.locator('.usage-panel').waitFor()
    say((await page.locator('.usage-lines').count()) === 0, `${where}: a click on a line brings the bars back`)
    await page.context().close()
  }
  const page = await open(lang, SETS.four(lang), { size: phone, at: '#/more' })
  say((await page.locator('.more-usage .usage-panel').count()) === 1 && !(await page.locator('.u-toggle').isVisible()), `${lang}, a phone: More has the bars, and no button`)
  await page.context().close()
}

if (opt.shots) {
  fs.mkdirSync(opt.shots, { recursive: true })
  for (const lang of ['ja', 'en']) {
    for (const scheme of ['light', 'dark']) {
      for (const set of ['four', 'one plan']) {
        const page = await open(lang, SETS[set](lang), { scheme, zoom: 2 })
        const name = `${set.replace(' ', '-')}-${lang}-${scheme}`
        const shot = (as) => page.screenshot({ path: path.join(opt.shots, `${name}-${as}.png`) })
        await shot('full')
        const h = await height(page)
        await page.locator('.u-toggle').click()
        await page.mouse.move(800, 300)
        await shot('short')
        await page.locator('.side-usage').screenshot({ path: path.join(opt.shots, `${name}-close.png`) })
        console.log(`${name}: ${h}px, in short ${await height(page)}px`)
        await page.context().close()
      }
    }
  }
}

await browser.close()
srv.close()
if (failed) {
  console.error(`usage-browser-check: ${failed} failed`)
  process.exit(1)
}
