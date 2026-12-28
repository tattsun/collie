// Measures how far the chat moves by itself while it is scrolled: in each
// frame, where a message on screen is against where the scrolling should
// have taken it. On a phone's screen, in a real browser, with a made-up
// conversation of 900 items (replies of all lengths, code, tables, pictures,
// formulas, tool calls) that a stand-in for the server hands to the built
// web UI.
//
// Not part of `mise run test`: it needs Playwright and a browser.
//   mise run web && node scripts/scroll-check.mjs   (run from web/)
//     --browser=webkit    Safari's engine (default: chromium)
//     --anchoring=off     as in browsers that don't keep the scroll position
//                         when something above the screen changes its height
//                         (Safari before 27): the default, being the harder case
//     --app               as opened from the Home Screen, where fingers don't
//                         zoom the page (pageZoom.ts)
//     --only=up,older     only these checks
//     --dist=<folder>     another build, to compare with
//     --cpu=4             slow the CPU down (Chromium), for --only=speed
//     --json              the numbers as JSON
import { createServer } from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import zlib from 'node:zlib'
import { parseArgs } from 'node:util'
import { loadPlaywright, phone } from '../../tools/demo/common.mjs'

const { values: opt } = parseArgs({
  options: {
    browser: { type: 'string', default: 'chromium' },
    anchoring: { type: 'string', default: 'off' },
    app: { type: 'boolean', default: false },
    only: { type: 'string', default: '' },
    dist: { type: 'string', default: path.resolve(import.meta.dirname, '../dist') },
    cpu: { type: 'string', default: '1' },
    json: { type: 'boolean', default: false },
  },
})

// ---------------------------------------------------------------- the conversation

const SID = 's0000001'
/** What the server sends when a session is opened, and for "Load earlier messages". */
const PAGE = 300

function random(seed) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

const WORDS = 'the handler reads each event once and keeps its id so a retry finds it already done while the queue goes on with what is left of the batch before the next deploy'.split(' ')
const JA = ['設定を読み直してから、', '残りの処理を順番に進めます。', 'テストはすべて通りました。', '次に、画面の表示を確かめます。', '変更は 3 つのファイルにあります。', '元の動きは変わりません。']

// Code in the languages that could change its size as it gets its colors
// (bold, italics, a background), and with characters of other fonts.
const CODE = [
  '```diff\n--- a/main.go\n+++ b/main.go\n@@ -1,3 +1,3 @@\n func main() {\n-\trun("a")\n+\trun("b") // 設定を読む\n }\n```',
  '```markdown\n# A **bold** heading\n\nSome *words* and `code` 🐕\n\n- [a link](https://example.com)\n```',
  '```go title="main.go"\n// 設定を読み直す\nfunc main() {\n\tfmt.Println("<b>", 1, true)\n}\n```',
  '```html\n<img src="x" onerror="alert(1)"></code></pre>\n```',
  '```console\n$ go test ./...\nok  \tapp\t0.1s\n```',
  '```nosuch\nfunc main() {}\n```',
].join('\n\n')

function conversation(n, { math = false } = {}) {
  const r = random(7)
  const int = (a, b) => a + Math.floor(r() * (b - a + 1))
  const words = (k) => Array.from({ length: k }, () => WORDS[int(0, WORDS.length - 1)]).join(' ')
  const para = () => (r() < 0.4 ? Array.from({ length: int(1, 6) }, () => JA[int(0, JA.length - 1)]).join('') : words(int(8, 70)) + '.')
  const code = () => '```ts\n' + Array.from({ length: int(3, 40) }, (_, i) => `  const v${i} = await load(${int(1, 999)}) // ${words(int(1, 9))}`).join('\n') + '\n```'
  const table = () => '| File | Lines | Note |\n|---|---|---|\n' + Array.from({ length: int(2, 12) }, () => `| \`src/${words(1)}.ts\` | ${int(1, 900)} | ${words(int(1, 6))} |`).join('\n')
  const list = () => Array.from({ length: int(2, 9) }, (_, i) => `${i + 1}. **${words(2)}**: ${words(int(4, 24))}`).join('\n')
  const tex = () => ['$$\\sum_{i=1}^{n} \\frac{x_i^2}{\\sigma_i} + \\int_0^1 f(t)\\,dt$$', '$$\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}$$'][int(0, 1)]
  const reply = () => {
    const parts = [para()]
    for (let i = int(0, 7); i > 0; i--) {
      const k = r()
      parts.push(k < 0.45 ? para() : k < 0.6 ? code() : k < 0.7 ? table() : k < 0.88 ? list() : math ? tex() : `## ${words(4)}`)
    }
    return parts.join('\n\n')
  }
  const items = []
  for (let i = 0; items.length < n; i++) {
    const id = 'i' + String(i).padStart(5, '0')
    const at = { id, ts: 1700000000000 + i * 20000, done: true }
    const k = i % 24 === 0 ? 0 : r()
    if (k === 0) items.push({ ...at, kind: 'user', text: para(), ...(r() < 0.3 ? { images: [upload(300, 300)] } : {}) })
    else if (k < 0.24) items.push({ ...at, kind: 'text', text: reply() })
    else if (k < 0.32) items.push({ ...at, kind: 'thinking', text: para() })
    else if (k < 0.36) items.push({ ...at, kind: 'media', text: words(4), media: Array.from({ length: int(1, 2) }, () => ({ ...picture(int(3, 12) * 100, int(3, 16) * 100), mime: 'image/png', name: 'shot.png', caption: words(3) })) })
    else if (k < 0.39) items.push({ ...at, kind: 'tool', tool: { name: 'TodoWrite', status: 'ok', input: { todos: Array.from({ length: int(3, 9) }, () => ({ content: words(int(3, 14)), status: 'completed' })) } } })
    else if (k < 0.42) items.push({ ...at, kind: 'tool', tool: { name: 'Read', status: 'ok', input: { file_path: '/srv/app/shot.png' }, output: '' }, images: [upload(900, 600)] })
    else if (k < 0.46) items.push({ ...at, kind: 'result', result: { durationMs: int(3, 400) * 1000, turns: int(1, 40), status: 'success' } })
    else items.push({ ...at, kind: 'tool', tool: { name: 'Bash', status: 'ok', input: { command: 'npm test -- ' + words(3) }, output: words(80) } })
  }
  return items
}

// Pictures: their address says their size, so the server can make them.
let uploads = 0
const upload = (w, h) => `${String(++uploads).padStart(8, '0')}${String(w).padStart(4, '0')}${String(h).padStart(4, '0')}.png`
const picture = (width, height) => ({ id: upload(width, height), width, height })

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

// ---------------------------------------------------------------- the stand-in for the server

const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }

/** delays: how long (ms) the server takes for a picture (image), for
 *  earlier messages (older); katex, hljs: a promise it waits for before it
 *  hands out what typesets formulas, or colors code; again: called for a
 *  conversation it was asked for before, it waits for the promise. */
function serve(items, delays = {}) {
  const state = {
    t: 'state',
    me: { id: 'u1', name: 'Demo', admin: true },
    users: [{ id: 'u1', name: 'Demo', admin: true }],
    groups: [{ id: 'g1', name: 'Team', members: [{ user: 'u1', role: 'admin' }] }],
    projects: [{ id: 'p1', name: 'app', path: '/srv/app', createdAt: 1, git: true, runtime: 'host', ownerGroup: 'g1' }],
    sessions: [session()],
    agents: { claude: true },
  }
  const srv = createServer((req, res) => {
    const u = new URL(req.url, 'http://x')
    const json = (v) => res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(v))
    if (u.pathname === '/api/auth/status') return json({ user: state.me })
    if (u.pathname === '/api/state') return json(state)
    if (u.pathname === `/api/sessions/${SID}/items`) {
      const before = Number(u.searchParams.get('before'))
      const start = Math.max(0, before - Number(u.searchParams.get('limit')))
      return setTimeout(() => json({ items: items.slice(start, before), start }), delays.older || 0)
    }
    const up = /^\/api\/uploads\/\d{8}(\d{4})(\d{4})\.png$/.exec(u.pathname)
    if (up) return setTimeout(() => res.writeHead(200, { 'content-type': 'image/png', 'cache-control': 'max-age=3600' }).end(png(Number(up[1]), Number(up[2]))), delays.image || 0)
    if (u.pathname.startsWith('/api/')) return res.writeHead(404, { 'content-type': 'application/json' }).end('{}')
    const f = path.join(opt.dist, u.pathname === '/' ? 'index.html' : path.normalize(u.pathname))
    const send = () => fs.readFile(f, (err, b) => (err ? res.writeHead(404).end() : res.writeHead(200, { 'content-type': TYPES[path.extname(f)] || 'application/octet-stream' }).end(b)))
    const late = /\/(katex|hljs)-[^/]*\.js$/.exec(f)?.[1]
    if (late) Promise.resolve(delays[late]).then(send)
    else send()
  })
  return new Promise((ok) => srv.listen(0, '127.0.0.1', () => ok({ base: `http://127.0.0.1:${srv.address().port}`, state, close: () => (srv.closeAllConnections(), srv.close()) })))
}

const session = (more) => ({ id: SID, projectId: 'p1', agent: 'claude', title: 'A long conversation', mode: 'default', cwd: '/srv/app', status: 'idle', createdAt: 1, updatedAt: 2, owner: 'u1', shared: true, ...more })

/** Opens the conversation on a phone. others: more of them, by session id;
 *  soon: not only once all of it is drawn. */
async function open(browser, { items, others = {}, delays, status = 'idle', soon }) {
  const srv = await serve(items, delays)
  srv.state.sessions = [session({ status }), ...Object.keys(others).map((id) => session({ id, title: id }))]
  const ctx = await browser.newContext({ ...phone, deviceScaleFactor: 2, serviceWorkers: 'block' })
  const page = await ctx.newPage()
  page.setDefaultTimeout(15000)
  const errors = []
  page.on('pageerror', (e) => errors.push(String(e)))
  if (opt.app) await page.addInitScript(() => Object.defineProperty(navigator, 'standalone', { value: true }))
  await page.addInitScript(inPage, { anchoring: opt.anchoring !== 'off' })
  const cdp = opt.browser === 'chromium' ? await ctx.newCDPSession(page) : null
  // (The CPU's time, not the clock's: other work on the computer doesn't count.)
  await cdp?.send('Performance.enable', { timeDomain: 'threadTicks' })
  await cdp?.send('Emulation.setCPUThrottlingRate', { rate: Number(opt.cpu) })
  const asked = new Set()
  const p = {
    page,
    cdp,
    /** What the server tells the page as it happens. */
    tell: (m) => p.sock.send(JSON.stringify(m)),
    /** What the page has cost so far, in ms (Chromium). */
    work: async () => (cdp ? Object.fromEntries((await cdp.send('Performance.getMetrics')).metrics.map((m) => [m.name, m.value * 1000])) : {}),
    /** The connection drops; the page makes a new one and gets the conversation again. */
    reconnect: async () => {
      p.sent = 0
      await p.sock.close({ code: 1001 })
      for (let i = 0; !p.sent; i++) {
        if (i > 100) throw new Error('it did not connect again')
        await page.waitForTimeout(100)
      }
    },
    close: async () => {
      await ctx.close()
      srv.close()
      if (errors.length) throw new Error('the page failed: ' + errors.join('; '))
    },
  }
  await page.routeWebSocket('**/api/ws*', (ws) => {
    p.sock = ws
    p.tell({ ...srv.state, t: 'init' })
    ws.onMessage(async (m) => {
      const { t, sid } = JSON.parse(m)
      if (t === 'ping') p.tell({ t: 'pong' })
      if (t !== 'sub') return
      p.before = await p.work()
      await page.evaluate(() => (T.asked = performance.now()))
      if (delays?.again && asked.has(sid)) await delays.again()
      asked.add(sid)
      const all = others[sid] || items
      const start = Math.max(0, all.length - PAGE)
      const early = all.slice(0, start).filter((it) => it.doneAsk?.state === 'pending')
      p.tell({ t: 'snap', sid, items: [...early, ...all.slice(start)], start, early: early.length, caps: {} })
      p.sent = 1
    })
  })
  await page.goto(`${srv.base}/#/s/${SID}`)
  await page.waitForSelector('.timeline .it', { timeout: 15000 }).catch(() => {
    throw new Error(`it did not open: ${errors.join('; ')}`)
  })
  if (!soon) await page.waitForFunction(() => !T.drawing())
  return p
}

// What the checks use in the page.
function inPage({ anchoring }) {
  if (!anchoring) {
    const supports = CSS.supports.bind(CSS)
    CSS.supports = (...a) => !/overflow-anchor/.test(a.join()) && supports(...a)
    addEventListener('DOMContentLoaded', () => document.head.insertAdjacentHTML('beforeend', '<style>.timeline, .timeline * { overflow-anchor: none !important }</style>'))
  }
  const frame = () => new Promise((ok) => requestAnimationFrame(ok))
  const el = () => document.querySelector('.timeline')
  const top = (it) => it.getBoundingClientRect().top - el().getBoundingClientRect().top
  /** The item in the middle of the screen; of those whose places are known, if given. */
  const middle = (at) => {
    const y = el().getBoundingClientRect().height / 2
    let last = null
    for (const it of at ? [...at.keys()].filter((it) => it.isConnected && it !== el()) : el().querySelectorAll('.it')) {
      if (!it.getBoundingClientRect().height) continue
      const from = at ? at.get(it) : top(it)
      if (from > y) return from - y > 100 ? last || it : it
      last = it
    }
    return last
  }
  /** The agent's messages on screen. */
  const said = () => {
    const box = el().getBoundingClientRect()
    return [...el().querySelectorAll('.it-text.can-act')].filter((it) => top(it) < box.height - 60 && it.getBoundingClientRect().bottom > box.top + 60)
  }
  const summary = (moves) => {
    const m = moves.map(Math.abs)
    return { total: Math.round(m.reduce((a, b) => a + b, 0)), worst: Math.round(Math.max(0, ...m)), jumps: m.filter((x) => x > 4).length }
  }
  /** Where these are in the timeline as the next frame shows them. (Read by
   *  oneself between two frames, they may be where the page hasn't put them
   *  yet: it draws what the server sends at once, and what that moved goes
   *  back in the frame, before it shows.) */
  const shows = (its) =>
    new Promise((ok) => {
      const see = new IntersectionObserver((l) => {
        see.disconnect()
        const box = l.find((e) => e.target === el())?.boundingClientRect.top ?? 0
        ok(new Map(l.map((e) => [e.target, e.boundingClientRect.top - box]).sort((a, b) => a[1] - b[1])))
      })
      for (const it of [el(), ...its]) see.observe(it)
    })
  /** The items on screen or almost. */
  const near = () => {
    const box = el().getBoundingClientRect()
    return [...el().querySelectorAll('.it')].filter((it) => it.getBoundingClientRect().bottom > box.top - 300 && it.getBoundingClientRect().top < box.bottom + 300)
  }
  /** Scrolls by step(i) pixels a frame until done(i), and tells how far what
   *  was on screen moved besides. Between frames, as the browser does for a
   *  finger: the page hears of it at the start of the next one. */
  const scroll = async (step, done) => {
    const moves = []
    let was = await shows(near())
    for (let i = 0; !done(i); i++) {
      const it = middle(was)
      const y = el().scrollTop
      const want = Math.max(0, Math.min(el().scrollHeight - el().clientHeight, y + step(i))) - y
      el().scrollTop = y + want
      const now = await shows(new Set([it, ...near()].filter(Boolean)))
      if (it?.isConnected) moves.push(now.get(it) - was.get(it) + want)
      was = now
    }
    return summary(moves)
  }
  const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms))
  /** Does something, and tells how far it (or something in it) moves on
   *  screen from then on. */
  const watch = async (it, act, ms = 500) => {
    const was = top(it)
    const moves = []
    await act()
    for (const t = performance.now(); performance.now() - t < ms; ) {
      await frame()
      await sleep(0)
      moves.push(top(it) - was)
    }
    return summary(moves)
  }
  /** Earlier messages are being loaded, or aren't all drawn yet. */
  const drawing = () => !!el().querySelector('.older:disabled')
  const toEnd = () => Math.round(el().scrollHeight - el().clientHeight - el().scrollTop)
  /** How long the conversation took to show since it was asked for (until
   *  its first frame is drawn, before anything the page put off until then). */
  let shown = 0
  const drawn = () => (shown = performance.now())
  const seen = new MutationObserver(() => {
    if (!document.querySelector('.timeline .it')) return
    seen.disconnect()
    requestAnimationFrame(() => (window.scheduler?.postTask ? scheduler.postTask(drawn, { priority: 'user-blocking' }) : setTimeout(drawn)))
  })
  addEventListener('DOMContentLoaded', () => seen.observe(document.body, { childList: true, subtree: true }))
  const whenShown = async () => {
    while (!shown) await sleep(20)
    return shown - T.asked
  }
  window.T = { frame, sleep, el, top, middle, said, summary, scroll, watch, drawing, toEnd, shown: whenShown }
}

// ---------------------------------------------------------------- the checks

/** A question taller than the screen. */
const question = { id: 'ask', kind: 'question', ts: 1, ask: { state: 'pending', questions: [{ id: 'q', question: 'Which one?', options: Array.from({ length: 24 }, (_, i) => ({ label: `Option ${i}`, description: 'What it means' })) }] } }

/** A Home agent's request to mark n issues Done. */
const doneAsk = (id, n) => ({ id, kind: 'done_ask', ts: 1, done: true, doneAsk: { state: 'pending', reason: 'Their work is merged.', issues: Array.from({ length: n }, (_, i) => ({ id: `${id}-${i}`, key: `API-${i + 1}`, title: `What ${id} is about, part ${i + 1}`, project: 'app', status: 'in_review' })) } })

const checks = {
  /** Opens at the end, then all the way up and down again. */
  async up(browser) {
    const p = await open(browser, { items: conversation(900) })
    await p.page.waitForTimeout(300)
    const r = await p.page.evaluate(async () => {
      const start = T.toEnd()
      const up = await T.scroll(() => -100, () => T.el().scrollTop <= 0)
      const down = await T.scroll(() => 200, () => T.toEnd() <= 1)
      return { start, up, down }
    })
    await p.close()
    return { 'opens at the end (px from it)': [r.start, 1], 'up: worst jump': [r.up.worst, 4, r.up], 'down: worst jump': [r.down.worst, 4, r.down] }
  },

  /** The same at once after opening, faster, with pictures that come late. */
  async pictures(browser) {
    const p = await open(browser, { items: conversation(900), delays: { image: 250 }, soon: true })
    const r = await p.page.evaluate(() => T.scroll(() => -120, () => T.el().scrollTop <= 0 && !T.drawing()))
    await p.close()
    return { 'late pictures: worst jump': [r.worst, 4, r] }
  },

  /** Formulas show as TeX until KaTeX has loaded: here once one reads further up. */
  async math(browser) {
    let load
    const p = await open(browser, { items: conversation(900, { math: true }), delays: { katex: new Promise((ok) => (load = ok)) } })
    await p.page.evaluate(() => T.scroll(() => -400, (i) => i > 25))
    await p.page.waitForTimeout(300)
    const height = await p.page.evaluate(() => T.el().scrollHeight)
    const waits = p.page.evaluate(() => T.scroll(() => 0, (i) => i > 1500 || (T.el().querySelector('.katex') && (T.after = (T.after || 0) + 1) > 5)))
    load()
    const r = await waits
    const grew = (await p.page.evaluate(() => T.el().scrollHeight)) - height
    await p.close()
    return { 'formulas typeset as one reads (or the rest means nothing)': [grew ? 0 : 1, 0, { grew }], '… move that by': [r.worst, 2] }
  },

  /** Code is in one color until highlight.js has loaded: here once one reads further up. */
  async colors(browser) {
    let load
    const items = conversation(900)
    for (const it of items.filter((it) => it.kind === 'text').slice(-20)) it.text += '\n\n' + CODE + '\n\n<details><summary>More</summary>\n\n```go\nfunc folded() {}\n```\n\n</details>'
    const p = await open(browser, { items, delays: { hljs: new Promise((ok) => (load = ok)) } })
    await p.page.evaluate(() => T.scroll(() => -400, (i) => i > 12))
    await p.page.waitForTimeout(300)
    const look = () =>
      p.page.evaluate(() => ({
        height: T.el().scrollHeight,
        colored: T.el().querySelectorAll('code:has([class^="hljs-"])').length,
        blocks: [...T.el().querySelectorAll('.code')].map((c) => [c.getBoundingClientRect().height, c.querySelector('code').textContent]),
      }))
    const was = await look()
    // (Marked as where a quote is from, scrolled sideways, unfolded.)
    const set = () => {
      const pre = [...T.el().querySelectorAll('.code pre')].filter((e) => e.scrollWidth > e.clientWidth + 20)
      T.pre = pre.at(-1)
      T.pre.scrollLeft = 20
      T.pre.classList.add('marked')
      T.fold = T.el().querySelector('details')
      T.fold.open = true
    }
    await p.page.evaluate(set)
    was.height = (await look()).height
    was.blocks = (await look()).blocks
    const waits = p.page.evaluate(async () => {
      const at = [...T.el().querySelectorAll('.it, .code')].map((e) => [e, T.top(e)])
      let worst = 0
      let after = 0
      // (Until no more of them get colors for a while.)
      for (let i = 0, n = 0; after < 40 && i < 1500; i++) {
        await T.frame()
        const now = T.el().querySelectorAll('code:has([class^="hljs-"])').length
        after = now && now === n ? after + 1 : 0
        n = now
        for (const [e, y] of after % 10 ? [] : at) if (e.isConnected) worst = Math.max(worst, Math.abs(T.top(e) - y))
      }
      return worst
    })
    load()
    const worst = await waits
    const now = await look()
    const stays = await p.page.evaluate(() => T.pre.isConnected && T.pre.scrollLeft === 20 && T.pre.matches('.marked:has([class^="hljs-"])') && T.fold.isConnected && T.fold.open && !!T.fold.querySelector('[class^="hljs-"]'))
    await p.close()
    const other = now.blocks.filter(([h, text], i) => h !== was.blocks[i][0] || text !== was.blocks[i][1]).length
    const plain = now.blocks.filter(([, text]) => text === 'func main() {}').length
    return {
      'code gets its colors as one reads (or the rest means nothing)': [was.colored === 0 && now.colored > 50 && now.colored === now.blocks.length - plain ? 0 : 1, 0, { was: was.colored, now: now.colored, of: now.blocks.length, plain }],
      '… moves anything by (px)': [worst, 0],
      '… changes the height of all by (px)': [Math.abs(now.height - was.height), 0],
      '… blocks of another height, or another text': [other, 0],
      '… code scrolled sideways, marked or unfolded stays so': [stays ? 0 : 1, 0],
    }
  },

  /** The agent writes code: the chat follows it, it gets its colors once it
   *  is all there, and what was written before stays as it is, selected too. */
  async code(browser) {
    const p = await open(browser, { items: conversation(100), status: 'running' })
    p.tell({ t: 'item', sid: SID, item: { id: 'live', kind: 'text', ts: 1, text: 'What to run first.\n\n' } })
    const write = async (parts) => {
      for (const d of parts) {
        p.tell({ t: 'delta', sid: SID, id: 'live', f: 'text', d })
        await p.page.waitForTimeout(16)
      }
      await p.page.waitForTimeout(200)
    }
    const code = (n) => Array.from({ length: n }, (_, i) => `const v${i} = await load(${i}) // ${WORDS[i % WORDS.length]}\n`)
    await p.page.evaluate(() => {
      window.C = { behind: 0, on: true }
      const each = async () => {
        while (C.on) {
          await T.frame()
          C.behind = Math.max(C.behind, T.toEnd())
        }
      }
      each()
    })
    const live = (fn) => p.page.evaluate(`(${fn})(document.querySelector('[data-item="live"] .md'))`)
    const colored = () => live((md) => md.querySelectorAll('code [class^="hljs-"]').length)
    await write(['```ts\n', ...code(20)])
    const open1 = await colored()
    await write(['```\n\n'])
    // (Its turn comes after a frame; a busy computer takes its time for one.)
    const all = () => p.page.waitForFunction(() => [...document.querySelectorAll('[data-item="live"] code')].every((c) => c.querySelector('[class^="hljs-"]')), null, { timeout: 10000 }).catch(() => {})
    await all()
    const closed1 = await colored()
    await live((md) => {
      C.first = md.querySelector('.code')
      C.height = C.first.getBoundingClientRect().height
      getSelection().selectAllChildren(md.querySelector('p'))
    })
    await write(['Then ', 'this:\n\n', '```ts\n', ...code(10), '```\n', '\nThat is all.'])
    await all()
    const r = await live((md) => ({ kept: C.first.isConnected, height: C.first.getBoundingClientRect().height - C.height, selected: String(getSelection()).trim(), blocks: md.querySelectorAll('.code').length, colored: [...md.querySelectorAll('code')].every((c) => c.querySelector('[class^="hljs-"]')) }))
    const behind = await p.page.evaluate(() => ((C.on = false), C.behind))
    // Whatever a reply said before, it shows as if it had always said this.
    const say = (id, text) => p.tell({ t: 'item', sid: SID, item: { id, kind: 'text', ts: 1, text } })
    const fold = 'A.\n\n<details><summary>More</summary>\n\nInside.\n\n</details>\n\n'
    let other = 0
    for (const [i, text] of ['One.\n\nTwo.\n\n' + CODE, 'One.\n\n2.\n\n' + CODE + '\n\nLast.', 'One.', '', '- a\n- b\n\n<b>not a tag</b>\n\n' + CODE, fold + 'B.', fold + 'B.\n\n' + CODE, 'Two.\n\nOne.'].entries()) {
      say('live', text)
      await p.page.waitForTimeout(50)
      say('fresh' + i, text)
      await p.page.waitForTimeout(100)
      const same = ([live, fresh]) => {
        const html = (id) => document.querySelector(`[data-item="${id}"] .md`)?.innerHTML.replaceAll('<!---->', '')
        return html(live) === html(fresh)
      }
      await p.page.waitForFunction(same, ['live', 'fresh' + i], { timeout: 5000 }).catch(() => other++)
    }
    say('live', fold + 'B.')
    await p.page.waitForSelector('[data-item="live"] details')
    await live((md) => (md.querySelector('details').open = true))
    await write(['More of it.\n\n', 'And more.'])
    await p.page.waitForFunction(() => document.querySelector('[data-item="live"] .md').textContent.includes('And more.'))
    const unfolded = await live((md) => md.querySelector('details').open)
    await p.close()
    return {
      'as the agent writes code: falls behind the end by': [behind, 1],
      'code still being written: colored parts': [open1, 0],
      'its colors, once it is all there (or the rest means nothing)': [closed1 > 20 && r.blocks === 2 && r.colored ? 0 : 1, 0, { closed1, ...r }],
      'the first block stays as the next is written': [r.kept && !r.height ? 0 : 1, 0],
      'replies that change: shown otherwise than new ones': [other, 0],
      'a part unfolded stays so as the agent goes on': [unfolded ? 0 : 1, 0],
      'what is selected in it stays selected': [r.selected === 'What to run first.' ? 0 : 1, 0],
    }
  },

  /** "Load earlier messages": what is on screen stays, also when it is scrolled meanwhile. */
  async older(browser) {
    const p = await open(browser, { items: conversation(900), delays: { older: 400 } })
    const r = await p.page.evaluate(async () => {
      const out = {}
      await T.scroll(() => -4000, () => T.el().scrollTop <= 0)
      await T.sleep(300)
      const load = async (scrolling) => {
        const n = T.el().querySelectorAll('.it').length
        T.el().querySelector('.older').click()
        const moves = await T.scroll((i) => (scrolling && i < 40 ? 12 : 0), (i) => i > 600 || (T.el().querySelectorAll('.it').length > n && !T.drawing() && i > 60))
        return { ...moves, more: T.el().querySelectorAll('.it').length - n }
      }
      out.still = await load(false)
      out.after = await T.scroll(() => -100, () => T.el().scrollTop <= 0)
      out.moving = await load(true)
      return out
    })
    await p.close()
    return {
      'earlier messages: moves by': [r.still.worst, 2, r.still],
      'on up through them: worst jump': [r.after.worst, 4, r.after],
      'earlier messages while scrolling: moves by': [r.moving.worst, 4, r.moving],
      'earlier messages come (none missing)': [r.still.more > 0 && r.moving.more > 0 ? 0 : 1, 0],
    }
  },

  /** A conversation is drawn from its end up, some rows at a time: what is
   *  on screen stays meanwhile, at the end and a bit further up, and the
   *  page's search and a link find what is far up once it is all there. The
   *  first rows have their real heights before they show: with guessed ones,
   *  another part of the conversation was there for a moment. */
  async pieces(browser) {
    const items = conversation(900)
    items[620] = { ...items[620], kind: 'text', text: 'A needle in the hay.' }
    const out = {}
    for (const [name, by] of [['at its end', 0], ['further up', -60]]) {
      const p = await open(browser, { items, soon: true })
      const r = await p.page.evaluate(async (by) => {
        const out = { first: T.el().querySelectorAll('.it').length }
        out.moves = await T.scroll((i) => (i < 10 ? by : 0), (i) => i > 600 || (i > 20 && !T.drawing()))
        out.end = T.toEnd()
        const ids = [...T.el().querySelectorAll('.it')].map((it) => it.dataset.item)
        out.rows = ids.length
        out.sorted = ids.every((id, i) => !i || ids[i - 1] < id)
        out.found = window.find('A needle in the hay')
        return out
      }, by)
      await p.close()
      out[`${name}: moves by`] = [r.moves.worst, 2, r]
      if (!by) out[`${name}: px from it`] = [r.end, 1]
      out[`${name}: all of it is there, in order, and can be found`] = [r.rows > r.first && r.rows === 300 && r.sorted && r.found ? 0 : 1, 0]
    }
    const p = await open(browser, { items: conversation(10), others: { long: items } })
    const r = await p.page.evaluate(async () => {
      const heights = () => new Map([...T.el().querySelectorAll('.it')].map((it) => [it.dataset.item, it.getBoundingClientRect().height]))
      const drawn = new Promise((ok) => {
        const see = new MutationObserver(() => {
          if (T.el().querySelectorAll('.it').length <= 10) return
          see.disconnect()
          ok({ end: T.toEnd(), heights: heights() })
        })
        see.observe(document.body, { childList: true, subtree: true })
      })
      location.hash = '#/s/long'
      const first = await drawn
      await T.sleep(100)
      while (T.drawing()) await T.sleep(20)
      const now = heights()
      return { rows: first.heights.size, end: first.end, off: Math.max(...[...first.heights].map(([id, h]) => Math.abs(h - now.get(id)))) }
    })
    await p.close()
    out['the first rows, before they show: px from the end'] = [r.end, 1, r]
    out['… and off their heights'] = [r.rows < 300 ? r.off : 999, 1]
    return out
  },

  /** The agent writes: the chat follows at its end, and lets go as soon as one scrolls up. */
  async follow(browser) {
    const items = conversation(400)
    const p = await open(browser, { items, status: 'running' })
    // A reply as it is written, then a tool call, the next reply…
    let n = 0
    const say = (id, item) => p.tell({ t: 'item', sid: SID, item: { id, ts: 1, ...item } })
    const live = setInterval(() => {
      const id = 'live' + Math.floor(n / 40)
      if (n % 40 === 0) say(id, { kind: 'text', text: 'Writing. ' })
      else if (n % 40 === 39) say('tool' + n, { kind: 'tool', done: true, tool: { name: 'Bash', status: 'ok', input: { command: 'ls' } } })
      else p.tell({ t: 'delta', sid: SID, id, f: 'text', d: n % 6 ? 'some more words of it, ' : '\n\nA new paragraph. ' })
      n++
    }, 30)
    await p.page.waitForTimeout(300)
    const r = await p.page.evaluate(async () => {
      const out = {}
      out.behind = 0
      const h = T.el().scrollHeight
      for (let i = 0; i < 90; i++) {
        await T.frame()
        out.behind = Math.max(out.behind, T.toEnd())
      }
      out.grew = T.el().scrollHeight - h
      // A slow drag up, a finger resting after 40 pixels.
      out.drag = await T.scroll((i) => (i < 20 ? -2 : 0), (i) => i > 60)
      out.jump = !!document.querySelector('.jump')
      // Back down to the end: it follows again.
      await T.scroll(() => 200, (i) => T.toEnd() <= 1 || i > 100)
      await T.sleep(600)
      out.again = T.toEnd()
      // Away, and back with the button.
      await T.scroll(() => -70, (i) => i > 30)
      await T.sleep(100)
      document.querySelector('.jump')?.click()
      await T.sleep(1500)
      out.button = T.toEnd()
      return out
    })
    clearInterval(live)
    await p.close()
    return {
      'the agent writes (or the rest means nothing)': [r.grew > 100 ? 0 : 1, 0],
      'at the end: falls behind by': [r.behind, 1],
      'scrolling up as it writes: worst jump': [r.drag.worst, 4, r.drag],
      'the button to the end shows': [r.jump ? 0 : 1, 0],
      'follows again at the end (px from it)': [r.again, 1],
      'after the button (px from the end)': [r.button, 1],
    }
  },

  /** A question taller than the screen: opens at its top, and stays there as the agent goes on. */
  async ask(browser) {
    const items = conversation(400)
    items.push(question)
    const p = await open(browser, { items, status: 'waiting' })
    await p.page.waitForTimeout(600)
    const at = () => Math.round(T.top(document.querySelector('.open-ask')))
    const top = await p.page.evaluate(`(${at})()`)
    const read = await p.page.evaluate(() => T.scroll((i) => (i < 20 ? 2 : 0), (i) => i > 22))
    await p.page.waitForTimeout(300)
    p.tell({ t: 'item', sid: SID, item: { id: 'more', kind: 'text', ts: 1, done: true, text: 'A sub-agent writes on.' } })
    await p.page.waitForTimeout(300)
    const later = await p.page.evaluate(`(${at})()`)
    await p.close()
    return { 'opens at the question (px off its top)': [Math.abs(top - 12), 2], 'reading on in it: worst jump': [read.worst, 2, read], '… keeps its place (not back at the top)': [later > top - 20 ? 1 : 0, 0, { top, later }] }
  },

  /** The bar with the requests to mark issues Done, above the composer: what
   *  one reads stays as it comes, opens, closes and goes, and so does the
   *  end. One of them is from before the messages the page has. */
  async done(browser) {
    const items = conversation(900)
    items.splice(200, 0, doneAsk('old', 40))
    items.splice(880, 0, doneAsk('new', 2))
    const p = await open(browser, { items })
    const answers = []
    let news
    await p.page.exposeFunction('news', () => news())
    await p.page.route('**/done-asks/*', async (r) => {
      const at = items.findIndex((it) => it.id === r.request().url().split('/').pop())
      const { decline, confirm } = r.request().postDataJSON()
      answers.push([items[at].id, decline ? 'declined' : confirm.length])
      items[at] = { ...items[at], by: 'u1', doneAsk: { ...items[at].doneAsk, state: decline ? 'declined' : 'confirmed', done: confirm || [], at: 1 } }
      p.tell({ t: 'item', sid: SID, item: items[at] })
      await r.fulfill({ json: items[at].doneAsk })
    })
    await p.page.waitForTimeout(400)
    await p.page.evaluate(() => {
      const bar = () => document.querySelector('.done-bar')
      window.D = {
        bar,
        head: () => bar().querySelector('.done-bar-head').click(),
        // The buttons of its nth card: to confirm, to decline.
        answer: (n, i) => bar().querySelectorAll('li.done-ask')[n].querySelectorAll('.ask-actions button')[i].click(),
        cards: () => bar()?.querySelectorAll('li.done-ask').length || 0,
        // The message box, all of it on screen.
        composer: () => {
          const r = document.querySelector('.composer').getBoundingClientRect()
          return r.bottom <= innerHeight && r.height > 60
        },
      }
    })
    const out = {}
    for (const at of ['at the end', 'further up']) {
      const px = at === 'at the end' ? 'px from it' : 'moves by'
      const live = doneAsk(at === 'at the end' ? 'live-end' : 'live-up', 3)
      await p.page.evaluate((up) => T.scroll(() => (up ? -150 : 4000), (i) => (up ? i > 15 : T.toEnd() <= 1)), at === 'further up')
      await p.page.waitForTimeout(300)
      news = () => (items.push(live), p.tell({ t: 'item', sid: SID, item: live }))
      const r = await p.page.evaluate(async (end) => {
        const out = {}
        const moved = async (act) => {
          const it = end ? T.el().querySelector('.timeline-inner').lastElementChild : T.middle()
          const m = await T.watch(it, act, 600)
          return end ? T.toEnd() : m.worst
        }
        out.open = await moved(D.head)
        out.shown = D.cards()
        out.composer = D.composer()
        out.comes = await moved(() => news())
        out.more = D.cards()
        out.answer = await moved(() => D.answer(D.cards() - 1, 0))
        out.close = await moved(D.head)
        return out
      }, at === 'at the end')
      out[`${at}, the bar opens: ${px}`] = [r.open, 1]
      out[`${at}, one more comes: ${px}`] = [r.comes, 1]
      out[`${at}, one is answered in it: ${px}`] = [r.answer, 1]
      out[`${at}, the bar closes: ${px}`] = [r.close, 1]
      out[`${at}, what it has (or the rest means nothing)`] = [r.shown === 2 && r.more === 3 && r.composer ? 0 : 1, 0, r]
    }
    // Ticks and answers are the same in the bar and where Home asked.
    const same = await p.page.evaluate(async () => {
      const card = () => T.el().querySelector('[data-item="new"]')
      const ticks = (el) => [...el.querySelectorAll('input')].map((x) => x.checked).join()
      D.head()
      await T.sleep(500)
      const inBar = () => D.bar().querySelectorAll('li.done-ask')[1]
      inBar().querySelector('input').click()
      await T.frame()
      const one = [ticks(card()), ticks(inBar())]
      card().querySelectorAll('input')[1].click()
      await T.frame()
      const two = [ticks(card()), ticks(inBar())]
      card().querySelectorAll('input')[1].click()
      await T.frame()
      // A double tap answers one, not the next one too, which is there by then.
      D.answer(1, 0)
      await T.sleep(150)
      D.answer(0, 0)
      await T.sleep(500)
      return { one, two, left: D.cards(), line: !!card().querySelector('.ask-done'), old: !!T.el().querySelector('[data-item="old"]') }
    })
    out['ticks are the same in the bar and the chat'] = [String(same.one) === 'false,true,false,true' && String(same.two) === 'false,false,false,false' ? 0 : 1, 0, same]
    out['answered in the bar, it is in the chat, and a double tap answers one'] = [same.line && same.left === 1 && answers.at(-1)[0] === 'new' && answers.at(-1)[1] === 1 ? 0 : 1, 0, { answers }]
    // The other: not in the chat until the messages around it come, once then.
    const older = await p.page.evaluate(async () => {
      let n = 0
      while (T.el().querySelector('.older')) {
        const was = T.el().querySelectorAll('.it').length
        T.el().querySelector('.older').click()
        while (T.el().querySelectorAll('.it').length === was) await T.sleep(50)
        n++
      }
      const all = [...T.el().querySelectorAll('.it')].map((x) => x.dataset.item)
      const at = all.indexOf('old')
      return { n, once: all.filter((x) => x === 'old').length, before: all[at - 1], after: all[at + 1], twice: all.length - new Set(all).size }
    })
    out['one from further back: in its place once that is loaded'] = [!same.old && older.once === 1 && !older.twice && older.before === items[199].id && older.after === items[201].id ? 0 : 1, 0, older]
    const last = await p.page.evaluate(async () => {
      await T.scroll(() => -150, (i) => i > 15)
      await T.sleep(300)
      const m = await T.watch(T.middle(), () => D.answer(0, 1), 600)
      return { moves: m.worst, bar: !!D.bar() }
    })
    out['the last one answered, the bar goes: moves by'] = [last.moves, 1]
    out['… and it is gone'] = [last.bar || String(answers.at(-1)) !== 'old,declined' ? 1 : 0, 0]
    await p.close()
    return out
  },

  /** From one session to another and back: each opens at its end, or at its question. */
  async sessions(browser) {
    const p = await open(browser, { items: conversation(900), others: { short: conversation(60), asks: [...conversation(400), question] } })
    const out = {}
    const go = async (id, name) => {
      await p.page.evaluate((id) => (location.hash = '#/s/' + id), id)
      await p.page.waitForTimeout(700)
      out[name] = [await p.page.evaluate(async () => {
        await T.frame()
        await T.sleep(0)
        const ask = document.querySelector('.open-ask')
        return ask ? Math.round(Math.abs(T.top(ask) - 12)) : T.toEnd()
      }), 1]
    }
    await p.page.evaluate(async () => {
      await T.scroll(() => -4000, () => T.el().scrollTop <= 0)
      T.el().querySelector('.older').click()
      while (T.el().querySelectorAll('.it').length < 400) await T.sleep(20)
    })
    await go('short', 'a shorter one: px from its end')
    await go('asks', 'one with a question: px off its top')
    await go(SID, 'back to the long one: px from its end')
    await go('asks', 'the question again: px off its top')
    await go('short', 'the shorter one again: px from its end')
    await p.close()
    return out
  },

  /** Back to a conversation: it is there at once, from the page's memory, as
   *  one left it, and stays where it is as the server's comes: at its end, or
   *  where one has scrolled to meanwhile. Whenever that is: while the rows
   *  above are being drawn, or after. (Not right after one has scrolled: then
   *  the page leaves things to the finger for REST.) And whatever changes
   *  more, what comes at the end or what goes above: that is another each
   *  time. */
  async back(browser) {
    const waits = [150, 200, 250, 300, 400]
    const steps = waits.flatMap((ms) => [[`scrolled up, ${ms} ms`, -60, ms], [`at its end, ${ms} ms`, 0, ms]])
    const all = conversation(900 + 30 * steps.length)
    const items = all.slice(0, 900)
    let answer
    const p = await open(browser, { items, others: { short: conversation(60) }, delays: { again: () => new Promise((ok) => (answer = ok)) } })
    const out = {}
    for (const [name, up, wait] of steps) {
      await p.page.evaluate(() => (location.hash = '#/s/short'))
      await p.page.waitForTimeout(400)
      // Meanwhile the agent went on, and an earlier reply is another one.
      items.push(...all.slice(items.length, items.length + 30))
      const i = items.length - 60 - items.slice(0, -60).reverse().findIndex((it) => it.kind === 'text') - 1
      items[i] = { ...items[i], text: items[i].text + '\n\nOne more thing.' }
      const r = await p.page.evaluate(
        async ({ sid, up }) => {
          location.hash = '#/s/' + sid
          await T.frame()
          await T.frame()
          await T.sleep(0)
          const r = { rows: T.el().querySelectorAll('.it').length, end: T.toEnd() }
          await T.scroll((i) => (i < 12 ? up : 0), (i) => i > 14)
          return r
        },
        { sid: SID, up },
      )
      const comes = p.page.evaluate(async (id) => {
        const came = () => T.el().querySelector(`[data-item="${id}"]`)
        const early = !came()
        let after = 0
        const moves = await T.scroll(() => 0, (i) => i > 600 || (came() && !T.drawing() && ++after > 20))
        return { early, came: !!came(), moves, after: T.toEnd() }
      }, items.at(-1).id)
      await p.page.waitForTimeout(wait)
      answer()
      Object.assign(r, await comes)
      out[`${name}: rows there at once (or the rest means nothing)`] = [r.rows > 20 && r.early && r.came ? 0 : 1, 0, r]
      if (up) out[`${name}: the server's moves it by`] = [r.moves.worst, 2, r]
      else (out[`${name}: px from it at first`] = [r.end, 1]), (out[`${name}: px from it when all is there`] = [r.after, 1])
    }
    await p.close()
    return out
  },

  /** "Show in chat" from a comment, on a message far up and one not loaded yet. */
  async show(browser) {
    const items = conversation(900)
    const far = items.slice(620, 660).find((it) => it.kind === 'text').id
    const older = items.slice(100, 140).find((it) => it.kind === 'text').id
    const p = await open(browser, { items, delays: { older: 100 } })
    const thread = (id, item) => ({ id, anchor: { item, kind: 'text', label: 'A reply' }, comments: [{ id: 'c' + id, by: 'u1', text: 'Is this so?', at: 1, ts: 1 }], createdAt: 1, updatedAt: 1 })
    const threads = { t: 'threads', sid: SID, threads: [thread('t1', far), thread('t2', older)] }
    p.tell(threads)
    const off = []
    for (const n of [0, 1]) {
      await p.page.click('.tabs a[href$="/comments"]')
      await p.page.locator('.cm-anchor button, .cm-list button, button', { hasText: 'Show in chat' }).nth(n).click()
      await p.page.waitForSelector('.timeline .flash', { timeout: 15000 })
      await p.page.waitForTimeout(1800)
      off.push(
        await p.page.evaluate(() => {
          const r = document.querySelector('.timeline .flash').getBoundingClientRect()
          const box = T.el().getBoundingClientRect()
          return Math.round(Math.max(0, box.top - r.top, r.bottom - box.bottom))
        }),
      )
    }
    await p.close()
    return { 'the comment is on screen (px outside)': [off[0], 0], '… also in a message that has to be loaded': [off[1], 0] }
  },

  /** Replying: a message's buttons under it, a passage selected, and the
   *  message box with what one replies to, which is higher. Then to the
   *  passages replied to. */
  async replies(browser) {
    const items = conversation(900)
    const texts = items.filter((it) => it.kind === 'text')
    const [near, far, older] = [texts.at(-3), texts.filter((it) => items.indexOf(it) > 620)[0], texts.filter((it) => items.indexOf(it) < 200).at(-1)]
    const word = (it) => it.text.split('\n')[0].slice(0, 12)
    const re = (it) => ({ item: it.id, text: word(it), passage: true })
    items.push({ id: 'mine', kind: 'user', ts: 1, done: true, text: 'Like this?', replies: [re(near), re(far), re(older)] })
    const p = await open(browser, { items })
    await p.page.waitForTimeout(400)
    const out = {}
    // At the end, and further up.
    for (const at of ['at the end', 'further up']) {
      // (To where two of the agent's messages are on screen.)
      if (at === 'further up') await p.page.evaluate(() => T.scroll(() => -150, (i) => i > 15 && T.said().length > 1))
      await p.page.waitForTimeout(300)
      const r = await p.page.evaluate(async (end) => {
        const out = {}
        const moved = (it, act) => (end ? T.watch(it, act).then(() => ({ worst: T.toEnd() })) : T.watch(it, act))
        const a = T.said()[0]
        const b = T.said().at(-1)
        const tap = (it) => it.querySelector('.msg-text > *').click()
        out.tap = await moved(a, () => tap(a))
        out.buttons = !!a.matches('.act')
        out.other = await moved(b, () => tap(b))
        // A passage in one while the other's buttons show, and none again.
        await moved(a, () => tap(a))
        const select = () => getSelection().selectAllChildren(b.querySelector('.msg-text > *'))
        out.select = await moved(b, select)
        out.none = await moved(b, () => getSelection().removeAllRanges())
        await moved(b, select)
        out.bar = !!document.querySelector('.sel-dock .sel-bar')
        const h = T.el().clientHeight
        out.reply = await moved(b, () => document.querySelector('.sel-bar button').click())
        out.higher = h - T.el().clientHeight
        out.unfocus = await moved(b, () => document.activeElement.blur())
        out.remove = await moved(b, () => document.querySelector('.reply-chips .icon-btn').click())
        return out
      }, at === 'at the end')
      if (!r.buttons || !r.bar || !r.higher) throw new Error(`${at}: no buttons, or no quote: ${JSON.stringify(r)}`)
      const px = at === 'at the end' ? 'px from it' : 'moves by'
      out[`${at}, a message's buttons: ${px}`] = [r.tap.worst, 2, r.tap]
      out[`… another one's: ${px}`.replace('…', at + ',')] = [r.other.worst, 2, r.other]
      out[`${at}, a passage selected: ${px}`] = [r.select.worst, 2, r.select]
      out[`${at}, none selected any more: ${px}`] = [r.none.worst, 2, r.none]
      out[`${at}, its quote in the message box: ${px}`] = [r.reply.worst, 2, r.reply]
      out[`${at}, the message box left: ${px}`] = [r.unfocus.worst, 2, r.unfocus]
      out[`${at}, the quote taken away: ${px}`] = [r.remove.worst, 2, r.remove]
    }
    // From the message that replied to what it replied to, as the agent writes.
    p.tell({ t: 'item', sid: SID, item: { id: 'live', kind: 'text', ts: 1, text: 'Writing. ' } })
    const live = setInterval(() => p.tell({ t: 'delta', sid: SID, id: 'live', f: 'text', d: 'more words, ' }), 30)
    for (const [i, name] of ['near', 'far up', 'in a message that has to be loaded'].entries()) {
      await p.page.evaluate(async () => {
        document.querySelector('.flash')?.classList.remove('flash')
        await T.scroll(() => 4000, () => T.toEnd() <= 1)
      })
      await p.page.waitForTimeout(400)
      await p.page.locator('[data-item="mine"] .bq').nth(i).click()
      await p.page.waitForSelector('.timeline .flash', { timeout: 15000 })
      const r = await p.page.evaluate(async () => {
        const it = document.querySelector('.timeline .flash')
        // (A short way is a smooth one.)
        for (let y; y !== T.el().scrollTop; await T.sleep(150)) y = T.el().scrollTop
        const there = T.top(it)
        const later = await T.watch(it, () => {}, 1200)
        const box = T.el().getBoundingClientRect()
        const r = it.getBoundingClientRect()
        return { later, there: Math.round(there), out: Math.round(Math.max(0, box.top - r.top, r.bottom - box.bottom)) }
      })
      out[`to the passage, ${name}: px outside the screen`] = [r.out, 0, r]
      out[`to the passage, ${name}: moves once there`] = [r.later.worst, 2, r.later]
    }
    clearInterval(live)
    await p.close()
    return out
  },

  /** The phone's connection drops and comes back while one reads further up:
   *  with earlier messages loaded, or with news from meanwhile. */
  async reconnect(browser) {
    const out = {}
    for (const [name, load, news] of [['with earlier messages', true, 0], ['with 40 new items', false, 40]]) {
      const all = conversation(900 + news)
      const items = all.slice(0, 900)
      // An earlier one the agent is still at, which ends meanwhile.
      const at = items.findIndex((it, i) => i > 350 && it.tool?.name === 'Bash')
      const ended = items[at]
      items[at] = { ...ended, done: false, tool: { ...ended.tool, status: 'running' } }
      const p = await open(browser, { items })
      const was = await p.page.evaluate(async (load) => {
        if (load) {
          await T.scroll(() => -4000, () => T.el().scrollTop <= 0)
          T.el().querySelector('.older').click()
          while (T.el().querySelectorAll('.it').length < 400 || T.drawing()) await T.sleep(50)
        }
        await T.scroll(() => -200, (i) => i > 20)
        await T.sleep(300)
        return { it: T.middle().dataset.item, top: T.top(T.middle()) }
      }, load)
      items[at] = ended
      items.push(...all.slice(900))
      await p.reconnect()
      await p.page.waitForTimeout(400)
      const now = await p.page.evaluate((id) => {
        const it = T.el().querySelector(`[data-item="${id}"]`)
        return it && T.top(it)
      }, was.it)
      if (load) out['… and an item that ended meanwhile says so'] = [await p.page.evaluate((id) => (T.el().querySelector(`[data-item="${id}"] .tool.ok`) ? 0 : 1), ended.id), 0]
      await p.close()
      out[`reconnecting ${name}: moves by (Infinity: it is gone)`] = [now === null ? Infinity : Math.round(Math.abs(now - was.top)), 2]
    }
    return out
  },

  /** A real finger (Chromium only): what is under it follows it, also as the agent writes. */
  async finger(browser) {
    if (opt.browser !== 'chromium') return {}
    const p = await open(browser, { items: conversation(400), status: 'running' })
    p.tell({ t: 'item', sid: SID, item: { id: 'live', kind: 'text', ts: 1, text: 'Writing. ' } })
    const live = setInterval(() => p.tell({ t: 'delta', sid: SID, id: 'live', f: 'text', d: 'some more words of it, ' }), 30)
    await p.page.waitForTimeout(400)
    const touch = (type, y) => p.cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x: 200, y }] })
    const at = () => p.page.evaluate(() => T.top(T.el().querySelector('[data-item="live"]')))
    await touch('touchStart', 400)
    // (The first pixels may still be a tap: the browser doesn't scroll for them.)
    for (let y = 400; y <= 430; y += 2) await touch('touchMove', y)
    await p.page.waitForTimeout(100)
    const a = await at()
    for (let y = 430; y <= 520; y += 2) await touch('touchMove', y)
    await p.page.waitForTimeout(100)
    const b = await at()
    await p.page.waitForTimeout(400)
    const c = await at()
    await touch('touchEnd')
    clearInterval(live)
    await p.close()
    return { 'under a finger: off it by': [Math.round(Math.abs(b - a - 90)), 2], '… resting there: moves by': [Math.round(Math.abs(c - b)), 2] }
  },

  /** Marks that turn for ever (the step each earlier plan was at) stand still
   *  off screen: the browser would work out all of them for every frame. */
  async still(browser) {
    const items = conversation(400)
    for (const it of items) if (it.tool?.name === 'TodoWrite') it.tool.input.todos[1].status = 'in_progress'
    const p = await open(browser, { items, status: 'running' })
    await p.page.waitForTimeout(500)
    const marks = () =>
      p.page.evaluate(() => {
        const out = { on: { turn: 0, still: 0 }, off: { turn: 0, still: 0 } }
        const box = T.el().getBoundingClientRect()
        for (const a of document.getAnimations()) {
          const r = a.effect.target.getBoundingClientRect()
          if (!a.effect.target.matches('.timeline .spinner')) continue
          out[r.bottom > box.top && r.top < box.bottom ? 'on' : 'off'][a.playState === 'running' ? 'turn' : 'still']++
        }
        return out
      })
    const end = await marks()
    await p.page.evaluate(async () => {
      const it = [...T.el().querySelectorAll('.it:has(.todos .spinner)')].at(-3)
      T.el().scrollTop += T.top(it) - 200
      await T.sleep(300)
    })
    const up = await marks()
    await p.close()
    return {
      'marks off screen (or the rest means nothing)': [end.off.still > 3 && up.on.turn > 0 ? 0 : 1, 0, { end, up }],
      '… that turn all the same': [end.off.turn + up.off.turn, 0],
      'marks on screen that stand still': [end.on.still + up.on.still, 0],
    }
  },

  /** What opening, scrolling and the agent's writing cost (try --cpu=4): ms
   *  from the conversation's arrival until it shows, and ms of work a frame. */
  async speed(browser) {
    const runs = []
    for (let i = 0; i < 3; i++) {
      const p = await open(browser, { items: conversation(900), status: 'running', soon: true })
      const r = { open: await p.page.evaluate(() => T.shown()) }
      if (p.cdp) r['open: work'] = (await p.work()).TaskDuration - p.before.TaskDuration
      if (p.cdp) r['open: layout'] = (await p.work()).LayoutDuration - p.before.LayoutDuration
      await p.page.waitForFunction(() => !T.drawing())
      if (p.cdp) r['all of it: work'] = (await p.work()).TaskDuration - p.before.TaskDuration
      await p.page.waitForTimeout(500)
      const cost = async (name, frames, fn) => {
        const a = await p.work()
        const times = await p.page.evaluate(fn, frames)
        const b = await p.work()
        if (p.cdp) r[name + ': work'] = (b.TaskDuration - a.TaskDuration) / frames
        r[name + ': 95% of frames within'] = times.sort((x, y) => x - y)[Math.floor(frames * 0.95)]
      }
      const up = async (frames) => {
        const times = []
        for (let i = 0, last = await T.frame(); i < frames; i++) {
          T.el().scrollTop -= 60
          const now = await T.frame()
          times.push(now - last)
          last = now
        }
        return times
      }
      await cost('scroll', 150, up)
      await p.page.evaluate(() => (T.el().scrollTop = 1e9))
      // A reply so far, and what the agent goes on writing.
      const lines = (n) => Array.from({ length: n }, (_, i) => `  const v${i} = await load(${i}, { name: "x${i}" }) // ${WORDS[i % WORDS.length]}`).join('\n')
      for (const [name, text, more] of [
        ['writing', 'Writing. ', () => 'some more words of it, '],
        ['writing after 200 lines of code', '```ts\n' + lines(200) + '\n```\n\nSo ', () => 'some more words of it, '],
        ['writing code, from line 200 on', '```ts\n' + lines(200) + '\n', (i) => `  const w${i} = await load(${i})\n`],
      ]) {
        let n = 0
        p.tell({ t: 'item', sid: SID, item: { id: name, kind: 'text', ts: 1, text } })
        await p.page.waitForTimeout(400)
        const live = setInterval(() => p.tell({ t: 'delta', sid: SID, id: name, f: 'text', d: more(n++) }), 16)
        await cost(name, 60, async (frames) => {
          const times = []
          for (let i = 0, last = await T.frame(); i < frames; i++) {
            const now = await T.frame()
            times.push(now - last)
            last = now
          }
          return times
        })
        clearInterval(live)
      }
      runs.push(r)
      await p.close()
    }
    const mid = (k) => Math.round(runs.map((r) => r[k]).sort((a, b) => a - b)[1] * 10) / 10
    return Object.fromEntries(Object.keys(runs[0]).map((k) => [`${k} (ms)`, [mid(k), Infinity]]))
  },
}

const pw = await loadPlaywright()
const kind = (pw.default || pw)[opt.browser]
const browser = await kind.launch()
const names = opt.only ? opt.only.split(',') : Object.keys(checks).filter((n) => n !== 'speed')
let failed = 0
const results = {}
await Promise.all(
  names.map(async (name) => {
    try {
      results[name] = await checks[name](browser)
    } catch (e) {
      results[name] = { [`${name}: ${String(e.message || e).split('\n')[0]}`]: [NaN, 0] }
    }
  }),
)
await browser.close()
if (opt.json) console.log(JSON.stringify(results))
for (const name of names) {
  for (const [what, [got, most, more]] of Object.entries(results[name])) {
    const ok = got <= most
    if (!ok) failed++
    if (!opt.json) console.log(`${ok ? '✓' : '✗'} ${name.padEnd(9)} ${what}: ${got}${more ? '  ' + JSON.stringify(more) : ''}`)
  }
}
if (failed) {
  console.error(`${failed} of the checks failed`)
  process.exit(1)
}
