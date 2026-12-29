// Shoots the landing page's media: product screenshots and loop videos of
// Collie for a page about it, in English and Japanese, light and dark.
//
//   mise run lp-media   (= mise run web && cd tools/demo && npm ci && node lp.mjs)
//
// Like shoot.mjs it runs a throwaway Collie whose "claude" is
// fake-claude.mjs, with made-up projects, people and data, in a home and
// temp folder of its own (see stage.mjs). Everything goes to
// tools/demo/out/lp/<lang>/<scheme>/ (or --out=DIR), with an index.md
// saying what each file shows.
//
//   --only=stills,video,team   a part (default: all three)
//   --lang=en,ja --scheme=light,dark --shots=hero-desktop,changes-phone
//
// stills: the hero pair (the same session on a 1440x900 desktop at 2x and a
// 390x844 iPhone at 3x) and the feature screenshots. video: the phone
// walkthrough as a loop (MP4, WebM, poster), and the same on the desktop.
// team: a group and its people, from a Collie with sign-in and several
// users. Phone screenshots leave the iPhone's status
// bar and home indicator areas (47 and 34 px at the top and bottom) to the
// mockup, as a web app added to the Home Screen does.
//
// Needs Playwright with Chromium, ffmpeg (FFMPEG=path) and the font Noto
// Sans CJK JP (DEMO_FONTS=folder): `mise run lp-media` brings them.
import { execFileSync } from 'node:child_process'
import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { inter, japaneseFont, loadPlaywright, phone2x, recentConnections, scrollToTop, serverLike4, serverPaths, sleep, systemFont, tapDot, tapper, waitStatus, zoom2x } from './common.mjs'
import { infra } from './repos.mjs'
import { encode, recorder } from './screencast.mjs'
import { buildCollie, gitRepo, mediaDir, stage, work } from './stage.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const arg = (k) => (process.argv.find((a) => a.startsWith(`--${k}=`)) || '').slice(k.length + 3)
const list = (k, all) => (arg(k) ? arg(k).split(',').filter(Boolean) : all)
const parts = list('only', ['stills', 'video', 'team'])
const langs = list('lang', ['en', 'ja'])
const schemes = list('scheme', ['light', 'dark'])
const onlyShots = list('shots', [])
const outRoot = path.resolve(arg('out') || path.join(here, 'out/lp'))
const ffmpeg = process.env.FFMPEG || 'ffmpeg'

const desktop = { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 }
const iphone = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true }
// An iPhone 13/14 in portrait: the status bar and the home indicator.
const insets = { top: 47, bottom: 34 }
// Where the made-up server keeps things (shown in project settings).
const serverHome = '/home/alex'

// ---- what the demo's people say and make, in each language ----

const text = {
  en: {
    tz: 'America/New_York',
    me: 'Alex Morgan',
    personal: 'Personal',
    asks: {
      rateLimit: ['Rate-limit the public API', 'Add rate limiting to the public API: 60 requests a minute per API key'],
      postgres: ['Upgrade staging to Postgres 17', 'Upgrade the staging database to Postgres 17. Show me the plan before applying anything'],
      cards: ['Recipe card designs', 'Show me a few card designs for the recipe list before we change it'],
      home: ['Across my projects', 'What’s going on across my projects? Also, have the blog add an RSS feed'],
      newSession: 'Add a print button to each recipe card that prints only that recipe',
      video: 'Add a search box to the recipe list',
    },
    schedules: [
      { key: 'deps', project: 'shop', title: 'Weekly dependency check', cron: '0 9 * * 1', prompt: 'Check the dependencies for updates. Update what can be updated safely, run the tests and keep it on the run’s branch.' },
      { project: 'recipe', title: 'Nightly test report', cron: '0 2 * * *', prompt: 'Run the full test suite and summarize any failures, with the changes that likely caused them.' },
      { project: 'blog', title: 'Monthly link check', cron: '0 10 1 * *', prompt: 'Check every post for broken links and fix the ones you can.' },
    ],
    // recipe-box's board (session: the one working on it).
    issues: [
      { title: 'Find recipes by ingredient', status: 'todo', priority: 2, labels: ['search'], mine: true, session: 'search' },
      { title: 'New design for the recipe cards', status: 'todo', priority: 3, labels: ['design'], mine: true, session: 'cards' },
      { title: 'Recipe photos load slowly on phones', status: 'todo', priority: 1, labels: ['bug', 'mobile'], mine: true },
      { title: 'Print button on each recipe card', status: 'todo', priority: 3, labels: ['ui'], checklist: ['Prints only that recipe', 'No buttons on paper'] },
      { title: 'Dark mode', status: 'in_progress', priority: 3, labels: ['ui'], mine: true },
      { title: 'Share a recipe by link', status: 'in_review', priority: 2, labels: ['feature'] },
      { title: 'Shopping list from a recipe', status: 'backlog', priority: 4, labels: ['feature'] },
      { title: 'Convert grams and ounces', status: 'backlog' },
      { title: 'Remember the last search', status: 'backlog', labels: ['search'] },
      { title: 'Wrong cooking time for Minestrone', status: 'done', labels: ['bug'] },
      { title: 'Add a favicon', status: 'done', labels: ['ui'] },
    ],
    epic: {
      name: 'Open the Japanese store',
      description: 'Sell in Japan from April: prices in yen, konbini payments, a Tokyo region and the launch post in Japanese.',
      contract: 'Amounts in JPY are whole yen (no minor units). The API returns `currency: "JPY"` and `amount` as an integer; the shop formats it with `Intl.NumberFormat("ja-JP")`.',
      issues: [
        { key: 'jpy', project: 'shop', title: 'Prices in yen', status: 'done', priority: 2 },
        { key: 'konbini', project: 'shop', title: 'Konbini payments with Stripe', status: 'in_progress', priority: 2, blockedBy: ['jpy'], mine: true },
        { project: 'shop', title: 'Japanese invoices (qualified invoice system)', status: 'todo', priority: 3, blockedBy: ['jpy'] },
        { key: 'tokyo', project: 'infra', title: 'Tokyo region (ap-northeast-1)', status: 'in_review', priority: 2, mine: true },
        { project: 'infra', title: 'CDN in front of the Japanese storefront', status: 'todo', priority: 3, blockedBy: ['tokyo'] },
        { project: 'blog', title: 'Launch post in Japanese', status: 'todo', priority: 3, blockedBy: ['konbini'] },
      ],
    },
    cards: {
      title: 'Recipe card: three directions',
      a: ['A', 'Photo first'],
      b: ['B', 'Compact list'],
      c: ['C', 'Ingredients up front'],
      min: 'min',
      recipes: [
        ['Tomato & Egg Stir-fry', 10, ['tomato', 'egg', 'scallion']],
        ['Lemon Garlic Chicken', 20, ['chicken', 'lemon', 'garlic']],
        ['Mushroom Butter Pasta', 15, ['spaghetti', 'shiitake', 'butter']],
      ],
    },
  },
  ja: {
    tz: 'Asia/Tokyo',
    me: '佐藤 葵',
    personal: '個人',
    asks: {
      rateLimit: ['公開 API にレート制限を付ける', '公開 API にレート制限を付けてください。API キーごとに毎分 60 リクエストまで'],
      postgres: ['ステージングを Postgres 17 に上げる', 'ステージングのデータベースを Postgres 17 に上げてください。適用する前にプランを見せて'],
      cards: ['レシピカードのデザイン案', 'レシピ一覧のカードのデザイン案をいくつか見せてください。変える前に比べたいので'],
      home: ['プロジェクト全体の状況', 'プロジェクト全体でいまどうなってる？あと、blog に RSS フィードを付けてもらって'],
      newSession: 'レシピのカードごとに印刷ボタンを付けて、そのレシピだけを印刷できるようにしてください',
      video: 'レシピ一覧に検索ボックスを付けて',
    },
    schedules: [
      { key: 'deps', project: 'shop', title: '依存パッケージの週次チェック', cron: '0 9 * * 1', prompt: '依存パッケージの更新を確かめてください。安全に更新できるものは更新してテストを実行し、この実行のブランチに残してください。' },
      { project: 'recipe', title: '毎晩のテストレポート', cron: '0 2 * * *', prompt: 'テストをすべて実行し、失敗があれば、原因になったと思われる変更と一緒にまとめてください。' },
      { project: 'blog', title: '毎月のリンク切れチェック', cron: '0 10 1 * *', prompt: 'すべての記事のリンク切れを確かめ、直せるものは直してください。' },
    ],
    issues: [
      { title: '材料からレシピを探せるようにする', status: 'todo', priority: 2, labels: ['検索'], mine: true, session: 'search' },
      { title: 'レシピカードの新しいデザイン', status: 'todo', priority: 3, labels: ['デザイン'], mine: true, session: 'cards' },
      { title: 'スマホでレシピの写真の表示が遅い', status: 'todo', priority: 1, labels: ['バグ', 'スマホ'], mine: true },
      { title: 'レシピのカードに印刷ボタンを付ける', status: 'todo', priority: 3, labels: ['UI'], checklist: ['そのレシピだけを印刷する', '紙にボタンを出さない'] },
      { title: 'ダークモード', status: 'in_progress', priority: 3, labels: ['UI'], mine: true },
      { title: 'レシピをリンクで共有する', status: 'in_review', priority: 2, labels: ['機能'] },
      { title: 'レシピから買い物リストを作る', status: 'backlog', priority: 4, labels: ['機能'] },
      { title: 'グラムとオンスを換算する', status: 'backlog' },
      { title: '最後の検索を覚えておく', status: 'backlog', labels: ['検索'] },
      { title: 'ミネストローネの調理時間が違う', status: 'done', labels: ['バグ'] },
      { title: 'ファビコンを付ける', status: 'done', labels: ['UI'] },
    ],
    epic: {
      name: '日本向けストアの公開',
      description: '4 月から日本で販売する: 円での価格、コンビニ払い、東京リージョン、日本語の告知記事。',
      contract: 'JPY の金額は円単位の整数 (補助単位なし)。API は `currency: "JPY"` と整数の `amount` を返し、ストアは `Intl.NumberFormat("ja-JP")` で表示する。',
      issues: [
        { key: 'jpy', project: 'shop', title: '価格を円で出す', status: 'done', priority: 2 },
        { key: 'konbini', project: 'shop', title: 'Stripe でコンビニ払い', status: 'in_progress', priority: 2, blockedBy: ['jpy'], mine: true },
        { project: 'shop', title: '適格請求書 (インボイス) に対応する', status: 'todo', priority: 3, blockedBy: ['jpy'] },
        { key: 'tokyo', project: 'infra', title: '東京リージョン (ap-northeast-1)', status: 'in_review', priority: 2, mine: true },
        { project: 'infra', title: '日本向けストアの前に CDN を置く', status: 'todo', priority: 3, blockedBy: ['tokyo'] },
        { project: 'blog', title: '日本語の告知記事', status: 'todo', priority: 3, blockedBy: ['konbini'] },
      ],
    },
    cards: {
      title: 'レシピカード: 3 つの方向性',
      a: ['A', '写真が主役'],
      b: ['B', 'コンパクトな一覧'],
      c: ['C', '材料が先'],
      min: '分',
      recipes: [
        ['トマトと卵の炒め物', 10, ['トマト', '卵', '小ねぎ']],
        ['レモンガーリックチキン', 20, ['鶏むね肉', 'レモン', 'にんにく']],
        ['きのこのバターパスタ', 15, ['スパゲッティ', 'しいたけ', 'バター']],
      ],
    },
  },
}

// The HTML page the cards scenario shows: three directions for the recipe
// card, drawn with the same recipes (pictures are made of gradients: the
// page may load nothing).
function cardDesigns(lang) {
  const c = text[lang].cards
  const food = [
    'radial-gradient(circle at 34% 42%, #e4572e 0 17%, transparent 18%), radial-gradient(circle at 60% 58%, #f3c443 0 15%, transparent 16%), radial-gradient(circle at 70% 30%, #6a9f3f 0 6%, transparent 7%), linear-gradient(135deg, #f6e7cf, #ecd2aa)',
    'radial-gradient(circle at 45% 50%, #e9b44c 0 22%, transparent 23%), radial-gradient(circle at 68% 36%, #f4e04d 0 9%, transparent 10%), radial-gradient(circle at 30% 30%, #7fa650 0 6%, transparent 7%), linear-gradient(135deg, #efe4d2, #dcc7a4)',
    'radial-gradient(circle at 40% 52%, #f1dcb0 0 24%, transparent 25%), radial-gradient(circle at 64% 40%, #8b5e3c 0 9%, transparent 10%), radial-gradient(circle at 30% 34%, #a0703f 0 7%, transparent 8%), linear-gradient(135deg, #f3eadb, #e2d3b8)',
  ]
  const esc = (s) => String(s).replace(/[&<>]/g, (x) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[x])
  const mins = (m) => (lang === 'ja' ? `${m}${c.min}` : `${m} ${c.min}`)
  const a = c.recipes
    .map(([t, m, ing], i) => `<div class="ca"><div class="pic" style="background:${food[i]}"></div><div class="body"><h3>${esc(t)}</h3><p>${mins(m)} · ${esc(ing.join(lang === 'ja' ? '、' : ', '))}</p></div></div>`)
    .join('')
  const b = c.recipes
    .map(([t, m], i) => `<div class="cb"><div class="thumb" style="background:${food[i]}"></div><div><h3>${esc(t)}</h3><p>${mins(m)}</p></div></div>`)
    .join('')
  const cc = c.recipes
    .map(([t, , ing]) => `<div class="cc"><h3>${esc(t)}</h3><div class="chips">${ing.map((x) => `<span>${esc(x)}</span>`).join('')}</div></div>`)
    .join('')
  const col = ([k, name], body) => `<section><h2><b>${k}</b> ${esc(name)}</h2>${body}</section>`
  return `<!doctype html><html lang="${lang}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${esc(c.title)}</title><style>
@font-face { font-family: I; src: url(data:font/woff2;base64,${inter()}) format('woff2'); font-weight: 100 900 }
* { box-sizing: border-box }
body { margin: 0; padding: 18px; font: 13px/1.4 I, 'Noto Sans CJK JP', sans-serif; background: #fbf8f3; color: #2b2622; -webkit-font-smoothing: antialiased }
h1 { margin: 0 0 14px; font-size: 17px; font-weight: 650; letter-spacing: -.01em }
.grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 12px; align-items: start }
section { background: #f1ebe2; border-radius: 12px; padding: 10px }
h2 { margin: 0 0 10px; font-size: 12.5px; white-space: nowrap; font-weight: 600; color: #6b6158 }
h2 b { display: inline-grid; place-items: center; width: 22px; height: 22px; margin-right: 4px; border-radius: 6px; background: #c9742c; color: #fff; font-size: 12px }
h3 { margin: 0; font-size: 13px; font-weight: 620; line-height: 1.3 }
p { margin: 3px 0 0; color: #7a6f66; font-size: 11.5px }
.ca { background: #fff; border-radius: 12px; overflow: hidden; box-shadow: 0 1px 2px rgb(60 40 20 / 12%); margin-bottom: 10px }
.ca .pic { height: 64px } .ca .body { padding: 8px 10px 10px }
.cb { display: flex; align-items: center; gap: 8px; background: #fff; border-radius: 10px; padding: 7px; margin-bottom: 6px; box-shadow: 0 1px 2px rgb(60 40 20 / 10%) }
.cb .thumb { width: 34px; height: 34px; border-radius: 7px; flex: none } .cb > div:nth-child(2) { flex: 1; min-width: 0 }
.cc { background: #fff; border-radius: 10px; padding: 9px 10px; margin-bottom: 8px; border-left: 4px solid #c9742c; box-shadow: 0 1px 2px rgb(60 40 20 / 10%) }
.chips { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 7px }
.chips span { padding: 1px 7px; border-radius: 99px; background: #f6e3cf; color: #8a4b17; font-size: 11px }
@media (prefers-color-scheme: dark) {
  body { background: #1c1a18; color: #efe8df }
  section { background: #292520 } h2 { color: #b3a89c } p { color: #a99e93 }
  .ca, .cb, .cc { background: #35302a; box-shadow: none }
  .chips span { background: #4b3a2a; color: #f2c79a }
}
</style></head><body><h1>${esc(c.title)}</h1><div class="grid">${col(c.a, a)}${col(c.b, b)}${col(c.c, cc)}</div></body></html>`
}

// ---- the browser ----

async function lpContext(b, demo, lang, scheme, device) {
  const ja = lang === 'ja'
  const ctx = await b.newContext({ locale: ja ? 'ja-JP' : 'en-US', timezoneId: text[lang].tz, colorScheme: scheme, bypassCSP: true, ...device })
  // The demo runs without passkeys; hide the banner nagging about it.
  await ctx.addInitScript(() => {
    addEventListener('DOMContentLoaded', () => {
      const s = document.createElement('style')
      s.textContent = '.banner.warn { display: none !important }'
      document.head.append(s)
    })
  })
  await ctx.addInitScript(systemFont, { font: inter(), then: "'Noto Sans CJK JP', sans-serif" })
  // The Getting started checklist put away, and issues as a board.
  const { me } = await demo.api('GET', '/api/state')
  await ctx.addInitScript((key) => {
    localStorage.setItem(key, 'hidden')
    localStorage.setItem('collie.issues.view', 'board')
  }, 'collie.start.' + me.id)
  await ctx.grantPermissions(['notifications'], { origin: demo.base })
  await ctx.route(
    (u) => u.pathname.startsWith('/api/'),
    async (route) => {
      const req = route.request()
      if (req.method() === 'GET' && /^\/api\/projects\/[^/]+\/network$/.test(new URL(req.url()).pathname)) return route.fulfill({ json: { recent: recentConnections(Date.now()) } })
      const res = await route.fetch()
      if (!(res.headers()['content-type'] || '').includes('json')) return route.fulfill({ response: res })
      await route.fulfill({ response: res, json: serverLike4(JSON.parse(serverPaths(await res.text(), serverHome))) })
    },
  )
  await ctx.routeWebSocket(/\/api\/ws(\?|$)/, (ws) => {
    const server = ws.connectToServer()
    ws.onMessage((m) => server.send(m))
    server.onMessage((m) => {
      let o = null
      try {
        o = typeof m === 'string' && JSON.parse(serverPaths(m, serverHome))
      } catch {}
      ws.send(o ? JSON.stringify(serverLike4(o)) : m)
    })
  })
  return ctx
}

// A page; on a phone, with the iPhone's safe areas.
async function lpPage(ctx, isPhone) {
  const page = await ctx.newPage()
  if (isPhone) await safeAreas(page)
  return page
}
async function safeAreas(page) {
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Emulation.setSafeAreaInsetsOverride', { insets: { top: insets.top, bottom: insets.bottom, left: 0, right: 0 } })
}

// Waits for the page's frames (an agent's HTML page runs in a process of
// its own) to load and be painted.
async function settleFrames(page) {
  for (const f of page.frames()) {
    await f.waitForLoadState('load').catch(() => {})
    await f.evaluate(() => document.fonts.ready).catch(() => {})
  }
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  await sleep(1500)
}

// Each screen is loaded afresh, as when opened from a link.
const shower = (page, base) => async (hash) => {
  await page.goto('about:blank')
  await page.goto(base + '/' + hash)
  await page.waitForLoadState('networkidle')
  await page.evaluate(() => document.fonts.ready)
}

// ---- the world the stills are shot in ----

// Before the first session: my name, a Claude account (a made-up token:
// the fake claude never uses it) and the release notes read.
const setupFor = (lang) => async ({ api }) => {
  const tx = text[lang]
  await api('PATCH', '/api/me', { displayName: tx.me })
  await api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-demo', name: tx.personal })
  const notes = await api('GET', `/api/release-notes?unread=1&lang=${lang}`)
  if (notes.unread?.length) await api('POST', `/api/release-notes/read?lang=${lang}`, { version: notes.unread[0] })
}

async function world(b, lang) {
  const tx = text[lang]
  const demo = await stage(b, { bin, lang, user: 'alex', setup: setupFor(lang) })
  const { me } = await demo.api('GET', '/api/state')
  demo.me = me
  gitRepo(path.join(demo.root, 'infra'), infra)
  demo.projects.infra = await demo.project('infra')
  fs.writeFileSync(path.join(mediaDir, 'card-designs.html'), cardDesigns(lang))
  const P = demo.projects

  // Schedules, with a run of the dependency check (seen, then archived:
  // its session would crowd the list).
  for (const s of tx.schedules) {
    const sc = await demo.api('POST', '/api/schedules', { projectId: P[s.project].id, title: s.title, prompt: s.prompt, agent: 'claude', mode: 'acceptEdits', worktree: true, cron: s.cron, tz: tx.tz })
    if (s.key) demo.schedule = sc
  }
  const runs = async () => (await demo.api('GET', '/api/state')).sessions.filter((s) => s.schedule === demo.schedule.id)
  await demo.api('POST', `/api/schedules/${demo.schedule.id}/run`, {})
  for (let i = 0; ; i++) {
    const rs = await runs()
    if (rs.length && rs.every((r) => r.status === 'idle')) break
    if (i > 300) throw new Error('the schedule’s run did not finish')
    await sleep(100)
  }

  // recipe-box's board and the epic.
  const issue = {}
  for (const { mine, checklist, session, ...x } of tx.issues) {
    const made = await demo.api('POST', '/api/issues', {
      projectId: P.recipe.id,
      ...x,
      ...(mine && { assignee: me.id }),
      ...(checklist && { checklist: checklist.map((line, i) => ({ text: line, done: i === 0 })) }),
    })
    if (session) issue[session] = made
  }
  const e = tx.epic
  demo.epic = await demo.api('POST', '/api/epics', { name: e.name, description: e.description, projects: [P.shop.id, P.infra.id, P.blog.id], lead: me.id, target: nextApril() })
  await demo.api('PATCH', `/api/epics/${demo.epic.id}`, { contract: e.contract })
  const byKey = {}
  for (const { key, project, blockedBy, mine, ...x } of e.issues) {
    const made = await demo.api('POST', '/api/issues', {
      projectId: P[project].id,
      epic: demo.epic.id,
      ...x,
      ...(mine && { assignee: me.id }),
      ...(blockedBy && { blockedBy: blockedBy.map((k) => byKey[k].id) }),
    })
    if (key) byKey[key] = made
  }

  // The sessions, the last started on top: shop-api's second, infra's
  // upgrade, the card designs, then the search (the hero).
  const s = demo.sessions
  s.rateLimit = await demo.session(P.shop, tx.asks.rateLimit, { worktree: true })
  await sleep(1500)
  s.postgres = await demo.session(P.infra, tx.asks.postgres, { worktree: true })
  await sleep(1500)
  s.cards = await demo.session(P.recipe, tx.asks.cards, { worktree: true, issue: issue.cards.id })
  await sleep(1500)
  s.search = demo.search = await demo.startSearch({ issue: issue.search.id })
  await waitStatus(demo, s.search.id, (st) => st === 'waiting')
  await waitStatus(demo, s.postgres.id, (st) => st === 'waiting')
  await waitStatus(demo, s.dark.id, (st) => st === 'waiting')
  await waitStatus(demo, s.cards.id, (st) => st === 'idle')
  // Home, asked what is going on (it starts the blog's RSS feed).
  const home = (await demo.api('GET', '/api/state')).projects.find((p) => p.home)
  const [title, prompt] = tx.asks.home
  s.home = await demo.api('POST', '/api/sessions', { projectId: home.id, agent: 'claude', title, prompt })
  await waitStatus(demo, s.home.id, (st) => st === 'idle')
  await sleep(800)

  // Seen by now: the finished pagination fix, Home's answer and the
  // schedule's runs, which are put away.
  const ctx = await lpContext(b, demo, lang, 'light', desktop)
  const page = await ctx.newPage()
  const show = shower(page, demo.base)
  for (const r of await runs()) {
    await show(`#/s/${r.id}`)
    await sleep(400)
  }
  for (const sid of [s.pagination.id, s.home.id]) {
    await show(`#/s/${sid}`)
    await sleep(400)
  }
  await ctx.close()
  await demo.api('POST', '/api/sessions/archive', { ids: (await runs()).map((r) => r.id), archived: true })
  return demo
}

// The next 1 April, as the epic's target.
function nextApril() {
  const d = new Date()
  const y = d.getUTCMonth() >= 3 ? d.getUTCFullYear() + 1 : d.getUTCFullYear()
  return `${y}-04-01`
}

// Allows the search's npm test, has it commit, and waits for its dev server.
async function finishSearch(demo) {
  const sid = demo.search.id
  const { items } = await demo.api('GET', `/api/sessions/${sid}/items`)
  const it = items.findLast((x) => x.ask?.state === 'pending')
  if (!it) throw new Error('no approval to answer in the search session')
  const allow = it.ask.options.find((o) => o.style === 'primary') || it.ask.options[0]
  await demo.api('POST', `/api/sessions/${sid}/asks/${it.id}`, { option: allow.id })
  await waitStatus(demo, sid, (st) => st === 'idle')
  await demo.api('POST', `/api/sessions/${sid}/messages`, { text: demo.ask.commit })
  for (let i = 0; !(await demo.api('GET', `/api/sessions/${sid}/changes`)).commits?.length; i++) {
    if (i > 300) throw new Error('the search session did not commit')
    await sleep(100)
  }
  await waitStatus(demo, sid, (st) => st === 'idle')
  for (let i = 0; !(await demo.api('GET', `/api/sessions/${sid}/ports`)).ports?.length; i++) {
    if (i > 150) throw new Error('the dev server did not show up')
    await sleep(100)
  }
}

// ---- the stills ----

// name: the file; device: desktop or phone; after: once the search is
// approved and committed; ready() opens the screen and gets it ready.
const stillShots = [
  {
    name: 'hero-desktop',
    device: 'desktop',
    about: 'Hero, desktop: the “Add a search box” session asking to run `npm test` (Allow / Allow for this session / Deny), with the sidebar’s Needs you and running sessions across four projects.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}`)
      await page.locator('.ask-actions').waitFor()
    },
  },
  {
    name: 'hero-phone',
    device: 'phone',
    about: 'Hero, iPhone: the same session in the same state, the approval card at the bottom of the chat.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}`)
      await page.locator('.ask-actions').waitFor()
    },
  },
  {
    name: 'needs-you-phone',
    device: 'phone',
    about: 'Needs you on the phone: three sessions waiting, each with what it asks (two approvals and a question), above the Home conversation, with the session it started folded under it, and the first of four more running or done in shop-api, recipe-box and blog.',
    async ready({ page, show }) {
      await show('#/')
      await page.locator('.lrow').first().waitFor() // Home's conversation
      await page.locator('.srow').nth(6).waitFor()
    },
  },
  {
    name: 'needs-you-desktop',
    device: 'desktop',
    about: 'Parallel sessions on the desktop: shop-api’s webhook session running its tests, with Needs you and the other sessions in the sidebar.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.webhook.id}`)
      await page.locator('.timeline').waitFor()
    },
  },
  {
    name: 'approval-phone',
    device: 'phone',
    about: 'An approval card on the phone: the infra session asks to run `terraform plan` on staging (it applies nothing).',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.postgres.id}`)
      await page.locator('.ask-actions').waitFor()
    },
  },
  {
    name: 'media-desktop',
    device: 'desktop',
    about: 'An agent showing an HTML page: three recipe card designs, opened beside the chat.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.cards.id}`)
      await page.locator('.media-page-open').first().click()
      await page.locator('.side-page').waitFor()
      await settleFrames(page)
    },
  },
  {
    name: 'home-desktop',
    device: 'desktop',
    about: 'Home: asked what is going on, it reads every session across the projects, says which three wait for you, and starts a session in blog.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.home.id}`)
      await page.locator('.timeline').waitFor()
    },
  },
  {
    name: 'home-phone',
    device: 'phone',
    about: 'Home on the phone: the same conversation.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.sessions.home.id}`)
      await page.locator('.timeline').waitFor()
    },
  },
  {
    name: 'issues-desktop',
    device: 'desktop',
    // Wider than the others, for all five columns.
    size: { width: 1760, height: 1000 },
    about: 'recipe-box’s issues as a board (Backlog, Todo, In progress, In review, Done); two issues are being worked on by sessions. 1760x1000 at 2x, wider than the other desktop shots so all five columns fit.',
    async ready({ page, show, demo }) {
      await show(`#/p/${demo.projects.recipe.id}/issues`)
      await page.locator('.iboard-wrap').waitFor()
    },
  },
  {
    name: 'epic-desktop',
    device: 'desktop',
    about: 'An epic across three projects (shop-api, infra, blog): progress, the contract the projects share, and issues with their dependencies.',
    async ready({ page, show, demo }) {
      await show(`#/epic/${demo.epic.id}`)
      await page.locator('.epic-issues').waitFor()
    },
  },
  {
    name: 'schedules-desktop',
    device: 'desktop',
    about: 'Schedules: three recurring tasks in three projects, with their next runs.',
    async ready({ page, show }) {
      await show('#/schedules')
      await sleep(300)
    },
  },
  {
    name: 'schedules-phone',
    device: 'phone',
    about: 'Schedules on the phone.',
    async ready({ page, show }) {
      await show('#/schedules')
      await sleep(300)
    },
  },
  {
    name: 'schedule-runs-desktop',
    device: 'desktop',
    about: 'One schedule: its prompt, when it runs, and its last run.',
    async ready({ page, show, demo }) {
      await show(`#/schedules/${demo.schedule.id}`)
      await sleep(300)
    },
  },
  {
    name: 'new-session-phone',
    device: 'phone',
    about: 'The new session form on the phone, Advanced settings open: the agents (Claude Code, Codex, Antigravity, OpenCode), permissions, model and effort.',
    async ready({ page, show, demo, tx }) {
      await show(`#/new?project=${demo.projects.recipe.id}`)
      const box = page.locator('.composer-box textarea')
      await box.fill(tx.asks.newSession)
      await box.blur()
      await page.locator('.new-adv summary').click()
    },
  },
  {
    name: 'new-session-desktop',
    device: 'desktop',
    about: 'The new session form on the desktop, Advanced settings open, with the four agents.',
    async ready({ page, show, demo, tx }) {
      await show(`#/new?project=${demo.projects.recipe.id}`)
      const box = page.locator('.composer-box textarea')
      await box.fill(tx.asks.newSession)
      await box.blur()
      await page.locator('.new-adv summary').click()
    },
  },
  {
    name: 'network-desktop',
    device: 'desktop',
    about: 'recipe-box’s settings, Network: agents reach only an allowlist (GitHub, npm), with what they connected to lately and what was blocked.',
    async ready({ page, show, demo }) {
      await show(`#/p/${demo.projects.recipe.id}/settings`)
      await page.locator('.net-h + * .list-row').first().waitFor()
      await scrollToTop(page.locator('.card', { has: page.locator('.net-h') }), 24)
    },
  },
  {
    name: 'network-phone',
    device: 'phone',
    about: 'The same Network settings on the phone.',
    async ready({ page, show, demo }) {
      await show(`#/p/${demo.projects.recipe.id}/settings`)
      await page.locator('.net-h + * .list-row').first().waitFor()
      await scrollToTop(page.locator('.card', { has: page.locator('.net-h') }), 14)
    },
  },
  {
    name: 'changes-desktop',
    device: 'desktop',
    after: true,
    about: 'Changes: the search session’s worktree diff (src/app.js) and its commit on its own branch.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/changes`)
      await page.locator('.commit').first().waitFor()
      await page.locator('.cfile .row-btn', { hasText: 'src/app.js' }).click()
    },
  },
  {
    name: 'changes-phone',
    device: 'phone',
    after: true,
    about: 'Changes on the phone: the commit and the diff of src/app.js.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/changes`)
      await page.locator('.commit').first().waitFor()
      await page.locator('.cfile .row-btn', { hasText: 'src/app.js' }).click()
    },
  },
  {
    name: 'screenshots-phone',
    device: 'phone',
    after: true,
    about: 'An agent showing images: the search session’s screenshots of the result, in the chat on the phone.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}`)
      const g = page.locator('.media-tile').first()
      await g.waitFor()
      await page.evaluate(() => document.querySelectorAll('.media-tile img').forEach((i) => (i.loading = 'eager')))
      await scrollToTop(page.locator('.media-card').first(), 70)
      await page.waitForFunction(() => [...document.querySelectorAll('.media-tile img')].every((i) => i.complete && i.naturalWidth))
    },
  },
  {
    name: 'preview-ports-phone',
    device: 'phone',
    after: true,
    about: 'Preview: the dev server the agent started (port 5173, npm run dev), one tap from opening.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/ports`)
      await page.locator('.port-row').first().waitFor({ timeout: 15_000 })
    },
  },
  {
    name: 'preview-app-phone',
    device: 'phone',
    after: true,
    about: 'The preview itself: the app from that dev server, opened on the phone, with the new search box in use. It opens in a browser tab, so unlike the other phone shots it has no safe areas (put it below a browser’s address bar).',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/ports`)
      const row = page.locator('.port-row').first()
      await row.waitFor({ timeout: 15_000 })
      const opened = page.context().waitForEvent('page')
      await row.click()
      const preview = await opened
      await safeAreas(preview)
      await preview.waitForURL((u) => !u.pathname.startsWith('/__collie'), { timeout: 15_000 }).catch(() => {})
      await preview.locator('#q').fill('tomato')
      await sleep(300)
      return preview
    },
  },
  {
    name: 'preview-desktop',
    device: 'desktop',
    after: true,
    about: 'Preview on the desktop: the Preview tab with the dev server the agent started.',
    async ready({ page, show, demo }) {
      await show(`#/s/${demo.search.id}/ports`)
      await page.locator('.port-row').first().waitFor({ timeout: 15_000 })
    },
  },
]

async function stills(b, lang) {
  const tx = text[lang]
  const shots = stillShots.filter((s) => !onlyShots.length || onlyShots.includes(s.name))
  if (!shots.length) return
  const demo = await world(b, lang)
  try {
    let answered = false
    for (const group of [shots.filter((s) => !s.after), shots.filter((s) => s.after)]) {
      if (!group.length) continue
      if (group[0].after && !answered) {
        await finishSearch(demo)
        answered = true
      }
      for (const scheme of schemes) {
        const dir = path.join(outRoot, lang, scheme)
        fs.mkdirSync(dir, { recursive: true })
        for (const device of ['desktop', 'phone']) {
          const these = group.filter((s) => s.device === device)
          if (!these.length) continue
          const isPhone = device === 'phone'
          const ctx = await lpContext(b, demo, lang, scheme, isPhone ? iphone : desktop)
          const page = await lpPage(ctx, isPhone)
          const show = shower(page, demo.base)
          for (const s of these) {
            await page.setViewportSize(s.size || (isPhone ? iphone.viewport : desktop.viewport))
            const other = await s.ready({ page, show, demo, tx, lang })
            await sleep(900)
            const file = path.join(dir, `${s.name}.png`)
            await (other || page).screenshot({ path: file })
            if (other) await other.close()
            console.log(`${lang}/${scheme}/${s.name}.png`)
          }
          await ctx.close()
        }
      }
    }
  } finally {
    demo.stop()
  }
}

// ---- the loop videos ----

// The phone walkthrough: a new task, the agent at work, an approval, the
// screenshot it shows, the diff. It ends where it began (the list), so it
// loops.
async function phoneVideo(b, lang, scheme) {
  const tx = text[lang]
  const demo = await stage(b, { bin, lang, user: 'alex', speed: 4, setup: setupFor(lang) })
  await waitStatus(demo, demo.sessions.dark.id, (s) => s === 'waiting')
  const ctx = await lpContext(b, demo, lang, scheme, phone2x)
  await ctx.addInitScript(zoom2x)
  await ctx.addInitScript(tapDot)
  const page = await ctx.newPage()
  await safeAreas(page)
  const tap = tapper(page, { pause: 140 })
  const frames = path.join(work, 'frames')
  const rec = recorder(frames, { width: 780, height: 1688 })
  await shower(page, demo.base)('#/')
  await rec.show(page)
  await sleep(300)
  rec.start()
  try {
    await sleep(900)
    rec.mark('poster')
    await tap(page.locator('.side-head .btn.primary'))
    await page.locator('.composer-box textarea').waitFor()
    await sleep(350)
    await tap(page.locator('button.proj-chip'))
    await sleep(250)
    await tap(page.locator('.pick-opt', { hasText: 'recipe-box' }))
    await tap(page.locator('.composer-box textarea'))
    await page.keyboard.type(tx.asks.video, { delay: lang === 'ja' ? 70 : 32 })
    await sleep(350)
    await tap(page.locator('.new-session .send'))

    // It works, then asks to run the tests.
    const allow = page.locator('.ask-actions .btn.primary')
    await allow.waitFor({ timeout: 60_000 })
    await sleep(1100)
    rec.mark('approval')
    await tap(allow)
    const sid = decodeURIComponent(page.url().split('#/s/')[1] || '')

    // The screenshot it shows.
    await waitStatus(demo, sid, (s) => s === 'idle')
    await sleep(500)
    const jump = page.locator('.timeline .jump')
    if (await jump.isVisible()) await jump.click()
    await sleep(400)
    await tap(page.locator('.media-img').nth(1))
    await sleep(1300)
    rec.mark('screenshot')
    await tap(page.locator('.viewer-bar .icon-btn').last())
    await sleep(300)

    // The diff.
    await tap(page.locator('nav.tabs a.tab').nth(1))
    await tap(page.locator('.cfile .row-btn', { hasText: 'src/app.js' }))
    await sleep(700)
    await page.mouse.move(195 * 2, 500 * 2)
    for (let i = 0; i < 5; i++) {
      await page.mouse.wheel(0, 140)
      await sleep(50)
    }
    await sleep(900)
    rec.mark('diff')
    await sleep(600)
    // Back to the list, where it began.
    await tap(page.locator('.sess-head .back'))
    await sleep(1200)
  } finally {
    await rec.stop()
    await ctx.close()
    demo.stop()
  }
  return { rec, frames }
}

// The same on a desktop: 1440x900 filmed at 1x.
async function desktopVideo(b, lang, scheme) {
  const tx = text[lang]
  const demo = await stage(b, { bin, lang, user: 'alex', speed: 4, setup: setupFor(lang) })
  await waitStatus(demo, demo.sessions.dark.id, (s) => s === 'waiting')
  const ctx = await lpContext(b, demo, lang, scheme, { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 })
  await ctx.addInitScript(tapDot)
  const page = await ctx.newPage()
  const tap = tapper(page, { pause: 140 })
  const frames = path.join(work, 'frames')
  const rec = recorder(frames, { width: 1440, height: 900 })
  await shower(page, demo.base)(`#/s/${demo.sessions.webhook.id}`)
  await rec.show(page)
  await sleep(300)
  rec.start()
  try {
    await sleep(900)
    rec.mark('poster')
    await tap(page.locator('.side-head .btn.primary'))
    await page.locator('.composer-box textarea').waitFor()
    await sleep(300)
    await tap(page.locator('button.proj-chip'))
    await sleep(200)
    await tap(page.locator('.pick-opt', { hasText: 'recipe-box' }))
    await page.locator('.composer-box textarea').click()
    await page.keyboard.type(tx.asks.video, { delay: lang === 'ja' ? 70 : 32 })
    await sleep(300)
    await tap(page.locator('.new-session .send'))
    const allow = page.locator('.ask-actions .btn.primary')
    await allow.waitFor({ timeout: 60_000 })
    await sleep(1100)
    rec.mark('approval')
    await tap(allow)
    const sid = decodeURIComponent(page.url().split('#/s/')[1] || '')
    await waitStatus(demo, sid, (s) => s === 'idle')
    await sleep(500)
    const jump = page.locator('.timeline .jump')
    if (await jump.isVisible()) await jump.click()
    await sleep(300)
    await tap(page.locator('.media-img').nth(1))
    await sleep(1500)
    rec.mark('screenshot')
    await tap(page.locator('nav.tabs a.tab').nth(1))
    await tap(page.locator('.cfile .row-btn', { hasText: 'src/app.js' }))
    await sleep(900)
    await page.mouse.move(900, 600)
    for (let i = 0; i < 4; i++) {
      await page.mouse.wheel(0, 90)
      await sleep(50)
    }
    await sleep(1000)
    rec.mark('diff')
    await sleep(500)
    // Back where it began.
    await tap(page.locator('.srow', { hasText: demo.ask.webhook[0] }).first())
    await sleep(1200)
  } finally {
    await rec.stop()
    await ctx.close()
    demo.stop()
  }
  return { rec, frames }
}

// Encodes a loop for the page: H.264 (yuv420p, faststart) and VP9, each
// under about 3 MB, and a poster (the first frame, which the loop starts
// from).
function encodeLoop(rec, base, { width }) {
  const list = rec.list()
  const ff = (...a) => execFileSync(ffmpeg, ['-hide_banner', '-loglevel', 'error', '-y', ...a], { stdio: 'inherit' })
  const input = ['-f', 'concat', '-safe', '0', '-i', list]
  const vf = `fps=30,scale=${width}:-2:flags=lanczos:in_range=full:in_color_matrix=bt601:out_range=limited:out_color_matrix=bt709,format=yuv420p`
  const color = ['-color_range', 'tv', '-colorspace', 'bt709', '-color_primaries', 'bt709', '-color_trc', 'bt709']
  const limit = 2.9 * 1024 * 1024
  for (const crf of [24, 27, 30, 33]) {
    ff(...input, '-vf', vf, ...color, '-an', '-c:v', 'libx264', '-preset', 'slow', '-crf', String(crf), '-profile:v', 'high', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', base + '.mp4')
    if (fs.statSync(base + '.mp4').size <= limit) break
  }
  for (const crf of [34, 38, 42, 46]) {
    ff(...input, '-vf', vf, ...color, '-an', '-c:v', 'libvpx-vp9', '-crf', String(crf), '-b:v', '0', '-row-mt', '1', '-deadline', 'good', '-cpu-used', '2', base + '.webm')
    if (fs.statSync(base + '.webm').size <= limit) break
  }
  const poster = rec.stills().find((s) => s.name === 'poster')
  ff('-i', poster.file, '-vf', `scale=${width}:-2:flags=lanczos`, base + '-poster.png')
}

async function videos(b, lang) {
  for (const scheme of schemes) {
    const dir = path.join(outRoot, lang, scheme)
    fs.mkdirSync(dir, { recursive: true })
    for (const [name, film, width] of [
      ['loop-phone', phoneVideo, 780],
      ['loop-desktop', desktopVideo, 1440],
    ]) {
      if (onlyShots.length && !onlyShots.includes(name)) continue
      const { rec, frames } = await film(b, lang, scheme)
      encodeLoop(rec, path.join(dir, name), { width })
      fs.rmSync(frames, { recursive: true, force: true })
      const mb = (f) => (fs.statSync(path.join(dir, f)).size / 1024 / 1024).toFixed(2)
      console.log(`${lang}/${scheme}/${name}: ${rec.duration().toFixed(1)} s, mp4 ${mb(name + '.mp4')} MB, webm ${mb(name + '.webm')} MB`)
    }
  }
}

// ---- team: a group and its people ----

// Four people (made up) for a Collie with sign-in: its auth.json, with a
// cookie for each.
function teamAuth(lang) {
  const ja = lang === 'ja'
  const people = [
    { name: 'alex', display: ja ? '佐藤 葵' : 'Alex Morgan', admin: true },
    { name: 'mina', display: ja ? '田中 美奈' : 'Mina Park', admin: false },
    { name: 'leo', display: ja ? '鈴木 蓮' : 'Leo Fischer', admin: false },
    { name: 'priya', display: ja ? '高橋 結衣' : 'Priya Shah', admin: false },
  ]
  const now = Date.now()
  const users = []
  const sessions = []
  const cookies = {}
  for (const [i, p] of people.entries()) {
    const id = crypto.randomBytes(8).toString('hex')
    users.push({ id, handle: crypto.randomBytes(32).toString('base64'), name: p.name, displayName: p.display, admin: p.admin, createdAt: now - (30 - i) * 86400_000, lastSeen: now })
    const secret = crypto.randomBytes(32).toString('base64url')
    cookies[p.name] = secret
    sessions.push({ hash: crypto.createHash('sha256').update(secret).digest('hex'), userId: id, createdAt: now, expiresAt: now + 7 * 86400_000, lastSeen: now, verifiedAt: now })
  }
  return { file: { users, sessions, invites: [], groups: [] }, cookies, owner: 'alex', people, ids: Object.fromEntries(users.map((u) => [u.name, u.id])) }
}

// Group projects (where teammates see each other's sessions and comment
// on them) always run in containers, and the demo has none: what it shows
// of a team is the group and the people.
const teamShots = [
  {
    name: 'team-group-desktop',
    device: 'desktop',
    about: 'Multi-user: the shop-team group, its four members (made up) and their roles. Its projects say “No group projects yet”: group projects run in containers, which the demo has none of.',
    async ready({ page, show, demo }) {
      await show(`#/settings/groups/${demo.group.id}`)
      await sleep(500)
    },
  },
]

// A Collie with sign-in and four people, each with a cookie, and a group.
async function team(b, lang) {
  const shots = teamShots.filter((s) => !onlyShots.length || onlyShots.includes(s.name))
  if (!shots.length) return
  const tx = text[lang]
  const auth = teamAuth(lang)
  let group
  const demo = await stage(b, {
    bin,
    lang,
    user: 'alex',
    auth,
    setup: async ({ api }) => {
      await api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-demo', name: tx.personal })
      const notes = await api('GET', `/api/release-notes?unread=1&lang=${lang}`)
      if (notes.unread?.length) await api('POST', `/api/release-notes/read?lang=${lang}`, { version: notes.unread[0] })
      group = await api('POST', '/api/groups', { name: 'shop-team' })
      for (const [user, role] of [['mina', 'owner'], ['leo', 'member'], ['priya', 'member']]) await api('POST', `/api/groups/${group.id}/members`, { user, role })
    },
  })
  demo.group = group
  try {
    await waitStatus(demo, demo.sessions.dark.id, (st) => st === 'waiting')
    for (const scheme of schemes) {
      const dir = path.join(outRoot, lang, scheme)
      fs.mkdirSync(dir, { recursive: true })
      const ctx = await lpContext(b, demo, lang, scheme, desktop)
      await ctx.addCookies([{ name: 'collie_sess', value: auth.cookies.alex, url: demo.base }])
      const page = await lpPage(ctx, false)
      const show = shower(page, demo.base)
      for (const s of shots) {
        await s.ready({ page, show, demo, tx, lang })
        await sleep(900)
        await page.screenshot({ path: path.join(dir, `${s.name}.png`) })
        console.log(`${lang}/${scheme}/${s.name}.png`)
      }
      await ctx.close()
    }
  } finally {
    demo.stop()
  }
}

// ---- main ----

// What each file shows, for index.md.
const index = new Map([
  ...[...stillShots, ...teamShots].map((s) => [`${s.name}.png`, s.about]),
  ['loop-phone.mp4', 'Hero loop, iPhone (780x1688, 390x844 at 2x): start a task in recipe-box, the agent works, approve `npm test`, open the screenshot it shows, read the diff, back to the list. About 18 s; H.264, yuv420p, faststart, no audio.'],
  ['loop-phone.webm', 'The same as VP9 WebM.'],
  ['loop-phone-poster.png', 'Its poster: the first frame, where the loop starts.'],
  ['loop-desktop.mp4', 'The same walkthrough on a 1440x900 desktop (1x), starting and ending on another session. About 18 s; H.264, yuv420p, faststart, no audio.'],
  ['loop-desktop.webm', 'The same as VP9 WebM.'],
  ['loop-desktop-poster.png', 'Its poster: the first frame, where the loop starts.'],
])

const { chromium } = await loadPlaywright()
const bin = buildCollie()
try {
  for (const lang of langs) {
    // A browser of its own for each language, with the Japanese font (its
    // own controls follow the browser's language, not the page's).
    const ja = lang === 'ja'
    const env = japaneseFont()
    // Sandboxed frames (an agent's HTML page) in the page's own process:
    // in a process of their own, screenshots at 2x and 3x draw them into a
    // quarter of their box.
    const args = [`--lang=${ja ? 'ja' : 'en-US'}`, '--disable-features=IsolateSandboxedIframes']
    const b = await chromium.launch({ channel: 'chromium', args, env: { ...env, LANG: ja ? 'ja_JP.UTF-8' : 'en_US.UTF-8' } })
    try {
      if (parts.includes('stills')) await stills(b, lang)
      if (parts.includes('video')) await videos(b, lang)
      if (parts.includes('team')) await team(b, lang)
    } finally {
      await b.close()
    }
  }
} finally {
  writeIndex()
}

function writeIndex() {
  const where = new Map() // file name -> ['en/light', …]
  for (const lang of fs.existsSync(outRoot) ? fs.readdirSync(outRoot) : []) {
    for (const scheme of ['light', 'dark']) {
      const dir = path.join(outRoot, lang, scheme)
      if (!fs.existsSync(dir)) continue
      for (const f of fs.readdirSync(dir)) where.set(f, [...(where.get(f) || []), `${lang}/${scheme}`])
    }
  }
  if (!where.size) return
  const lines = [
    '# Collie landing page media',
    '',
    'Made by tools/demo/lp.mjs (`mise run lp-media`) from a throwaway Collie with a scripted agent and made-up projects, people and data.',
    'Files are in <lang>/<scheme>/ (en, ja × light, dark). Desktop shots are 1440x900 CSS px at 2x (2880x1800) unless noted; phone shots are 390x844 at 3x (1170x2532), leaving the status bar (top 47 px) and the home indicator (bottom 34 px) to the mockup.',
    '',
    ...[...where.keys()].sort().map((f) => `- \`${f}\` (${where.get(f).join(', ')}): ${index.get(f) || ''}`),
    '',
    'Not shown, as the demo can’t show them honestly: a group project with shared sessions and comments (group projects run in containers, and the demo starts none), and Codex, Antigravity or OpenCode at work (only Claude Code has a scripted stand-in; the others are choices in the new session form).',
    '',
  ]
  fs.writeFileSync(path.join(outRoot, 'index.md'), lines.join('\n'))
}
