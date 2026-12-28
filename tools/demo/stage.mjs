// Stages the demo: throwaway projects, a fresh Collie (bin/collie) whose
// "claude" is fake-claude.mjs, and the sessions the README shows.
import { execFileSync, spawn } from 'node:child_process'
import fs from 'node:fs'
import http from 'node:http'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { apiServer, blog, recipeBox, recipeBoxAfter } from './repos.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
export const repoRoot = path.resolve(here, '../..')
export const work = process.env.DEMO_DIR || '/tmp/collie-demo'
export const mediaDir = path.join(work, 'media')
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

function writeTree(dir, files) {
  for (const [name, body] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(dir, name)), { recursive: true })
    fs.writeFileSync(path.join(dir, name), body)
  }
}

export function gitRepo(dir, files) {
  writeTree(dir, files)
  const git = (...a) => execFileSync('git', ['-c', 'user.name=Demo', '-c', 'user.email=demo@example.com', ...a], { cwd: dir, stdio: 'ignore' })
  git('init', '-q', '-b', 'main')
  git('add', '-A')
  git('commit', '-q', '-m', 'Initial commit')
}

// Serves a directory over http (ES modules do not load from file://).
export function serveDir(dir) {
  const types = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript', '.css': 'text/css' }
  const srv = http.createServer((req, res) => {
    const p = path.join(dir, decodeURIComponent(new URL(req.url, 'http://x').pathname).replace(/\/$/, '/index.html'))
    fs.readFile(p, (err, b) => {
      if (err) return res.writeHead(404).end()
      res.writeHead(200, { 'content-type': types[path.extname(p)] || 'application/octet-stream' }).end(b)
    })
  })
  return new Promise((resolve) => srv.listen(0, '127.0.0.1', () => resolve({ url: `http://127.0.0.1:${srv.address().port}/`, close: () => srv.close() })))
}

// Builds Collie from this checkout, labelled with the latest release: a
// commit hash in the sidebar would only date the screenshots.
export function buildCollie() {
  const dist = path.join(repoRoot, 'web/dist/index.html')
  if (!fs.existsSync(dist)) throw new Error('build the web UI first: mise run web')
  let v = 'dev'
  try {
    v = execFileSync('git', ['describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*'], { cwd: repoRoot, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] })
      .trim()
      .replace(/^v/, '')
  } catch {}
  const bin = path.join(here, '.bin/collie')
  execFileSync('go', ['build', '-trimpath', '-ldflags', `-X github.com/tattsun/collie/internal/version.Version=${v}`, '-o', bin, '.'], { cwd: repoRoot, stdio: 'inherit' })
  return bin
}

// The app screenshots the search scenario shows with show_media.
async function appShots(browser) {
  const dir = path.join(work, 'recipe-box-after')
  writeTree(dir, recipeBoxAfter())
  const srv = await serveDir(dir)
  const page = await browser.newPage({ viewport: { width: 390, height: 700 }, deviceScaleFactor: 2, locale: 'en-US' })
  await page.goto(srv.url)
  await page.screenshot({ path: path.join(mediaDir, 'app-all.png') })
  await page.fill('#q', 'tomato')
  await page.screenshot({ path: path.join(mediaDir, 'app-tomato.png') })
  await page.close()
  srv.close()
}

// What the demo's user asks, as [title, prompt] (commit: a follow-up to the
// search session): in English, or in Japanese for the user manual's
// Japanese screenshots (fake-claude then answers in Japanese, see
// scenarios.ja.mjs).
const asks = {
  en: {
    pagination: ['Fix empty pages after page 1', 'The post list is empty from page 2 on. Please fix it'],
    webhook: ['Make Stripe webhooks idempotent', 'Stripe webhooks are sometimes processed twice. Make the handler idempotent'],
    dark: ['Dark mode', 'I want a dark mode'],
    search: ['Add a search box', 'Add a search box to the recipe list. It should match ingredients too'],
    home: ['What needs me?', 'What needs me right now? Also, have the blog add an RSS feed'],
    commit: 'Looks good. Commit it',
    publish: ['Publish the site', 'Publish the recipe site'],
  },
  ja: {
    pagination: ['2 ページ目から空になるのを直す', '記事一覧が 2 ページ目から空になります。直してください'],
    webhook: ['Stripe の Webhook を冪等にする', 'Stripe の Webhook がときどき二重に処理されます。ハンドラを冪等にしてください'],
    dark: ['ダークモード', 'ダークモードがほしい'],
    search: ['検索ボックスを付ける', 'レシピ一覧に検索ボックスを付けてください。材料でも探せるように'],
    home: ['対応が必要なもの', 'いま私の対応が必要なのはどれ？あと、blog に RSS フィードを付けてもらって'],
    commit: 'よさそうです。コミットしてください',
    publish: ['サイトを公開する', 'レシピのサイトを公開して'],
  },
}

// The demo Collie's environment: none of the caller's (no tokens or keys
// reach it or its agents), a home and temp folder of its own (nothing it or
// the agents run reads or writes the real sign-ins in ~), and only the
// fake claude: the other agents' commands lead nowhere.
function demoEnv(user) {
  const home = path.join(work, 'home')
  const tmp = path.join(work, 'tmp')
  fs.mkdirSync(home, { recursive: true })
  fs.mkdirSync(tmp, { recursive: true })
  // The PATH without folders in the caller's home (tools there may read
  // it), but with this node, which runs the fake claude.
  const realHome = os.homedir()
  const dirs = (process.env.PATH || '/usr/bin:/bin').split(':').filter((d) => d && d !== realHome && !d.startsWith(realHome + '/'))
  const env = {
    PATH: [...new Set([path.dirname(process.execPath), ...dirs])].join(':'),
    HOME: home,
    TMPDIR: tmp,
    USER: user,
    LANG: process.env.LANG || 'C.UTF-8',
    // npm (the agents' npm test) would look for its own update first.
    NO_UPDATE_NOTIFIER: '1',
    npm_config_update_notifier: 'false',
    npm_config_fund: 'false',
    npm_config_audit: 'false',
  }
  if (process.env.DEMO_DEV_PORT) env.DEMO_DEV_PORT = process.env.DEMO_DEV_PORT
  return env
}

export async function stage(browser, { bin, port = Number(process.env.DEMO_PORT) || 7979, speed = 1, lang = 'en', user = 'demo', auth = null, setup = null }) {
  const ask = asks[lang]
  fs.rmSync(work, { recursive: true, force: true })
  const root = path.join(work, 'projects')
  fs.mkdirSync(mediaDir, { recursive: true })
  gitRepo(path.join(root, 'recipe-box'), recipeBox)
  gitRepo(path.join(root, 'shop-api'), apiServer)
  gitRepo(path.join(root, 'blog'), blog)
  await appShots(browser)

  // auth: users of their own, signed in with cookies (see lp.mjs's team),
  // instead of no sign-in at all.
  if (auth) {
    fs.mkdirSync(path.join(work, 'data'), { recursive: true })
    fs.writeFileSync(path.join(work, 'data/auth.json'), JSON.stringify(auth.file, null, 2), { mode: 0o600 })
  }
  const base = `http://127.0.0.1:${port}`
  const proc = spawn(
    bin,
    [...(auth ? [] : ['--no-auth']), '--addr', `127.0.0.1:${port}`, '--data', path.join(work, 'data'), '--root', root,
      '--claude', path.join(here, 'fake-claude.mjs'), '--codex', '/nonexistent/codex', '--agy', '/nonexistent/agy', '--opencode', '/nonexistent/opencode',
      '--podman', '/nonexistent/podman', '--idle-timeout', '0', '--update-repo', 'off',
      // The projects run on the host: there is no agents' firewall to check.
      '--firewall-check', 'off'],
    {
      env: {
        ...demoEnv(user),
        DEMO_MEDIA: mediaDir,
        DEMO_TASKS: path.join(work, 'tasks'),
        DEMO_SPEED: String(speed),
        // Who the agents' commits are by.
        GIT_AUTHOR_NAME: 'Demo',
        GIT_AUTHOR_EMAIL: 'demo@example.com',
        GIT_COMMITTER_NAME: 'Demo',
        GIT_COMMITTER_EMAIL: 'demo@example.com',
      },
      stdio: ['ignore', 'ignore', process.env.DEMO_LOG ? 'inherit' : 'ignore'],
    },
  )
  const stop = () => {
    process.off('exit', stop)
    proc.kill()
    killLeftovers()
  }
  process.on('exit', stop)
  // as: whose cookie the request carries (auth only; the first user's by default).
  const apiAs = async (as, method, p, body) => {
    const headers = { 'content-type': 'application/json' }
    if (auth) headers.cookie = `collie_sess=${auth.cookies[as || auth.owner]}`
    const r = await fetch(base + p, { method, headers, body: body && JSON.stringify(body) })
    if (!r.ok) throw new Error(`${method} ${p}: ${r.status} ${await r.text()}`)
    return r.json()
  }
  const api = (method, p, body) => apiAs(null, method, p, body)
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(base + '/api/state', { headers: auth ? { cookie: `collie_sess=${auth.cookies[auth.owner]}` } : {} })).ok) break
    } catch {}
    if (i > 100) throw new Error('collie did not start')
    await sleep(100)
  }
  const project = (name, extra = {}) => api('POST', '/api/projects', { kind: 'existing', path: path.join(root, name), runtime: 'host', ...extra })
  // What the caller sets up before any session starts (lp.mjs); it may
  // give more fields for the projects, by name.
  const more = (setup && (await setup({ api, apiAs }))) || {}
  const blogP = await project('blog', more.blog)
  const shop = await project('shop-api', more['shop-api'])
  const recipe = await project('recipe-box', more['recipe-box'])

  const session = (p, [title, prompt], extra = {}) =>
    api('POST', '/api/sessions', { projectId: p.id, agent: 'claude', mode: 'acceptEdits', title, prompt, ...extra })
  const sessions = {}
  sessions.pagination = await session(blogP, ask.pagination)
  await sleep(1500)
  sessions.webhook = await session(shop, ask.webhook)
  await sleep(1500)
  sessions.dark = await session(recipe, ask.dark)
  await sleep(1500)
  return {
    base,
    api,
    apiAs,
    root,
    // More projects and sessions (lp.mjs).
    project,
    session,
    projects: { blog: blogP, shop, recipe },
    sessions,
    ask,
    // The search session is started by the caller, so it can be filmed.
    // extra: { issue } starts it from an issue (the manual's screenshots).
    startSearch: (extra) => session(recipe, ask.search, { worktree: true, ...extra }),
    stop,
  }
}

// Stops what the agents left running in the demo's folders (the dev
// server the search scenario starts), should their agent not have.
function killLeftovers() {
  let pids = []
  try {
    pids = fs.readdirSync('/proc').filter((x) => /^\d+$/.test(x))
  } catch {
    return
  }
  for (const pid of pids) {
    let cwd
    try {
      cwd = fs.readlinkSync(`/proc/${pid}/cwd`)
    } catch {
      continue
    }
    if (cwd === work || cwd.startsWith(work + '/')) {
      try {
        process.kill(Number(pid), 'SIGTERM')
      } catch {}
    }
  }
}
