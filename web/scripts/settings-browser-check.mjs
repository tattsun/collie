// Uses Settings in a real browser, on servers of its own with made-up people
// and projects: as an admin and a member of a team (groups, paddocks,
// containers), as the only one on a server without containers, and in the
// desktop app, on a phone and on a computer. Each setting it lists is
// searched for and opened, and has to come into view and stand out; what one
// may not open must not be listed.
//
// Not part of `mise run test`: it needs Playwright and a browser (Linux).
//   mise run settings-check   (or node scripts/settings-browser-check.mjs, run from web/)
//     --only=admin,phone  only the rounds whose names have all of these
//     --shots=<folder>    also take pictures of Settings, light and dark
//     --keep              leave the servers running (Ctrl+C ends them)
// No container is started: the "podman" the server finds is a script that
// does nothing.
import { execFileSync, spawn } from 'node:child_process'
import crypto from 'node:crypto'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { parseArgs } from 'node:util'
import { transformWithOxc } from 'vite'
import { loadPlaywright, phone, sleep } from '../../tools/demo/common.mjs'
import { buildCollie } from '../../tools/demo/stage.mjs'

const { values: opt } = parseArgs({ options: { only: { type: 'string', default: '' }, shots: { type: 'string', default: '' }, keep: { type: 'boolean', default: false }, bin: { type: 'string', default: '' } } })
const load = async (f) => import('data:text/javascript;base64,' + Buffer.from((await transformWithOxc(fs.readFileSync(new URL('../src/' + f, import.meta.url), 'utf8'), f)).code).toString('base64'))
const { SETTINGS } = await load('settingsIndex.ts')
const byId = new Map(SETTINGS.map((s) => [s.id, s]))

let failures = 0
const fail = (where, what) => {
  failures++
  console.error(`FAIL ${where}: ${what}`)
}

// ---------------------------------------------------------------- the servers

const work = fs.mkdtempSync(path.join(os.tmpdir(), 'collie-settings-'))
const podman = path.join(work, 'podman')
fs.writeFileSync(
  podman,
  `#!/bin/sh
case "$*" in
  *"image inspect"*) echo sha256:0123456789abcdef ;;
  *"--format json"*) echo '[]' ;;
  *" version"*) echo 5.4.0 ;;
  *" run "*|*" exec "*|*" build "*) exit 1 ;;
esac
`,
  { mode: 0o755 },
)
const children = []
const stopAll = () => {
  // (At once: one that ends in its own time writes its data again.)
  for (const c of children) c.kill('SIGKILL')
  fs.rmSync(work, { recursive: true, force: true, maxRetries: 5 })
}
process.on('exit', stopAll)
for (const [sig, code] of [['SIGINT', 130], ['SIGTERM', 143]]) process.on(sig, () => process.exit(code))

const now = Date.now()
/** auth.json for these people, each signed in with a cookie. */
function people(...names) {
  const users = []
  const sessions = []
  const cookies = {}
  for (const [i, name] of names.entries()) {
    const id = crypto.randomBytes(8).toString('hex')
    users.push({ id, handle: crypto.randomBytes(32).toString('base64'), name, displayName: name[0].toUpperCase() + name.slice(1), admin: i === 0, createdAt: now - 86400_000, lastSeen: now })
    cookies[name] = crypto.randomBytes(32).toString('base64url')
    sessions.push({ hash: crypto.createHash('sha256').update(cookies[name]).digest('hex'), userId: id, createdAt: now, expiresAt: now + 86400_000, lastSeen: now, verifiedAt: now, agent: 'Check' })
  }
  return { file: { users, sessions, invites: [], groups: [] }, cookies }
}

const freePort = async () => {
  const net = await import('node:net')
  return new Promise((ok) => {
    const s = net.createServer().listen(0, '127.0.0.1', () => {
      const { port } = s.address()
      s.close(() => ok(port))
    })
  })
}

async function server(name, bin, { names, args = [], projects, setup }) {
  const dir = path.join(work, name)
  const auth = people(...names)
  for (const d of ['data', 'projects', 'home', 'tmp']) fs.mkdirSync(path.join(dir, d), { recursive: true })
  fs.writeFileSync(path.join(dir, 'data/auth.json'), JSON.stringify(auth.file), { mode: 0o600 })
  for (const p of projects) {
    const at = path.join(dir, 'projects', p)
    fs.mkdirSync(at)
    fs.writeFileSync(path.join(at, 'README.md'), `# ${p}\n`)
    const git = (...a) => execFileSync('git', ['-c', 'user.name=Alice', '-c', 'user.email=alice@example.com', ...a], { cwd: at, stdio: 'ignore' })
    git('init', '-q', '-b', 'main')
    git('add', '-A')
    git('commit', '-q', '-m', 'Initial commit')
  }
  const port = await freePort()
  const log = fs.openSync(path.join(dir, 'log'), 'w')
  const none = '/nonexistent/'
  const child = spawn(
    bin,
    ['--addr', `127.0.0.1:${port}`, '--data', path.join(dir, 'data'), '--root', path.join(dir, 'projects'), '--claude', none + 'claude', '--codex', none + 'codex', '--agy', none + 'agy', '--opencode', none + 'opencode',
      '--idle-timeout', '0', '--update-repo', 'off', '--firewall-check', 'off', ...args],
    // (Nothing of the caller's reaches it: no tokens, no sign-ins in ~.)
    { env: { PATH: '/usr/local/bin:/usr/bin:/bin', HOME: path.join(dir, 'home'), TMPDIR: path.join(dir, 'tmp'), LANG: 'C.UTF-8' }, stdio: ['ignore', log, log] },
  )
  children.push(child)
  const base = `http://127.0.0.1:${port}`
  const api = async (as, method, p, body) => {
    const r = await fetch(base + p, { method, headers: { 'content-type': 'application/json', cookie: `collie_sess=${auth.cookies[as]}` }, body: body && JSON.stringify(body) })
    if (!r.ok) throw new Error(`${name}: ${method} ${p}: ${r.status} ${await r.text()}\n${fs.readFileSync(path.join(dir, 'log'), 'utf8').slice(-2000)}`)
    return r.json()
  }
  for (let i = 0; ; i++) {
    try {
      await api(names[0], 'GET', '/api/state')
      break
    } catch (e) {
      if (i > 100) throw e
      await sleep(100)
    }
  }
  const project = (as, name, runtime, extra = {}) => api(as, 'POST', '/api/projects', { kind: 'existing', path: path.join(dir, 'projects', name), runtime, ...extra })
  await setup?.({ api, project })
  return { base, cookies: auth.cookies, api }
}

// ---------------------------------------------------------------- who sees what

const settingsOf = (test) => SETTINGS.filter(test).map((s) => s.id)
const admins = settingsOf((s) => s.to.startsWith('#/admin'))
const containers = ['global-skills', 'global-plugins', 'my-skills', 'my-plugins', 'project-skills', 'project-plugins', 'limits', 'nested', 'gpu', 'network', 'project-image', 'project-containers', 'containers', 'agent-images', 'container-limit', 'default-limits', 'new-paddock', 'clean-check']
const inPaddocks = settingsOf((s) => s.to.includes('/paddocks'))
const sometimes = ['old-memory']
const inGroups = settingsOf((s) => s.to.startsWith('#/groups'))

const rounds = [
  { name: 'admin', on: 'team', as: 'alice', must: ['github-app', 'users', 'agent-images', 'nested', 'paddock-name', 'group-delete', 'remove-project', 'network', 'global-env', 'new-paddock'], not: ['desktop-sign-ins', 'gpu'] },
  { name: 'member', on: 'team', as: 'bob', must: ['passkeys', 'theme', 'claude', 'network', 'project-secrets', 'paddock-allow', 'group-members', 'my-plugins'], not: [...admins, 'nested', 'gpu', 'paddock-name', 'paddock-delete', 'group-delete', 'remove-project', 'desktop-sign-ins'] },
  { name: 'alone', on: 'alone', as: 'carol', must: ['users', 'passkeys', 'runtime', 'project-secrets', 'disks', 'version'], not: [...containers, ...inPaddocks, 'desktop-sign-ins'] },
  { name: 'desktop', on: 'desktop', as: 'dave', must: ['desktop-sign-ins', 'theme', 'project-secrets', 'disks', 'version', 'github-app'], not: [...containers, ...inPaddocks, ...inGroups, 'users', 'invite', 'server-name', 'global-env', 'metrics', 'activity', 'passkeys', 'devices', 'sign-out', 'claude'] },
]
const sizes = { phone: { ...phone, deviceScaleFactor: 2 }, computer: { viewport: { width: 1280, height: 860 } } }

// ---------------------------------------------------------------- the round

const box = (page) => page.locator('.set-input')
/** A text to look for as it is in a regular expression. */
const escaped = (s) => s.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&')

async function round(browser, srv, r, size, lang) {
  const where = `${r.name}, ${size}, ${lang}`
  const ctx = await browser.newContext({ ...sizes[size], locale: lang === 'ja' ? 'ja-JP' : 'en-US', reducedMotion: 'no-preference' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[r.as], url: srv.base }])
  await ctx.addInitScript((l) => {
    localStorage.setItem('collie.lang', l)
    window.__marks = []
    // Each place that stood out, as it does: it goes away again.
    new MutationObserver((ms) => {
      for (const m of ms) if (m.target.hasAttribute('data-flash')) window.__marks.push(m.target.getAttribute('data-at'))
    }).observe(document, { subtree: true, attributes: true, attributeFilter: ['data-flash'] })
  }, lang)
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  const errors = []
  page.on('pageerror', (e) => errors.push(String(e)))
  await page.goto(srv.base + '/#/settings')
  await box(page).waitFor()
  // (The checklist and release notes may be on top at the first visit.)
  const ids = () => page.locator('.set-row[data-id]').evaluateAll((els) => els.map((x) => x.dataset.id))

  // All there is: whatever is found by any setting's name.
  const names = new Map()
  for (const name of new Set(SETTINGS.map((s) => s.name))) {
    await box(page).fill(name)
    for (const id of await ids()) if (!names.has(id)) names.set(id, name)
  }
  for (const id of r.must) if (!names.has(id)) fail(where, `${id} isn't found`)
  for (const id of r.not) if (names.has(id)) fail(where, `${id} is found, and isn't theirs to open`)

  let opened = 0
  for (const [id, name] of names) {
    const s = byId.get(id)
    if (!s) continue
    await box(page).fill(name)
    const row = page.locator(`.set-row[data-id="${id}"]`)
    await page.evaluate(() => (window.__marks = []))
    const asks = await row.getAttribute('aria-haspopup') // which project
    if (size === 'phone') await row.tap()
    else await row.click()
    if (asks) {
      const pick = page.locator('.finder-row').first()
      await pick.waitFor()
      if (size === 'phone') await pick.tap()
      else await pick.click()
    }
    const [to, at] = s.to.split('?at=')
    const marks = at.split(',')
    // (Its address, with whichever project's id where it has {project}.)
    const wanted = new RegExp('^' + to.split(/\{\w+\}/).map(escaped).join('[^/]+') + '$')
    const ok = await page
      .waitForFunction(
        (marks) => {
          const el = document.querySelector('.main [data-flash]')
          if (!el || !marks.some((m) => el.dataset.at.split(' ').includes(m))) return null
          const b = el.getBoundingClientRect()
          const m = el.closest('.page, .tab-body').getBoundingClientRect()
          // In view: whole, or from its top on when it is taller than half the screen.
          const seen = Math.min(b.bottom, m.bottom) - Math.max(b.top, m.top)
          return b.top >= m.top - 2 && seen >= Math.min(b.height, m.height / 2) - 2 ? el.dataset.at : null
        },
        marks,
        { timeout: 6000 },
      )
      .then((h) => h.jsonValue())
      .catch(() => null)
    const hash = await page.evaluate(() => location.hash)
    if (!wanted.test(hash)) fail(where, `${id} opened ${hash}, not ${to}`)
    // (Shown only while there is one: then that is said.)
    const said = !ok && sometimes.includes(id) && (await page.locator('.toast').count())
    if (said) opened++
    else if (!ok) fail(where, `${id}: ${marks.join(' or ')} doesn't stand out on ${hash} (stood out: ${await page.evaluate(() => window.__marks.join(', '))})`)
    else opened++
    // What says no more than "not for you" is no place to lead to.
    if (await page.locator('.main .center-page').count()) fail(where, `${id} leads to "${await page.locator('.main .center-page').innerText()}"`)
    // Back: the search as it was, on the row.
    await page.goBack()
    await box(page).waitFor()
    if ((await box(page).inputValue()) !== name) fail(where, `${id}: back on Settings, "${name}" isn't in the search any more`)
    const focused = await page.evaluate(() => document.activeElement?.dataset?.id)
    if (focused !== id) fail(where, `${id}: back on Settings, the focus is on ${focused || 'nothing'}`)
  }

  // Each topic leads somewhere, too.
  await box(page).fill('')
  const topics = await ids()
  for (const id of topics) {
    await page.locator(`.set-row[data-id="${id}"]`).click()
    await sleep(60)
    const hash = await page.evaluate(() => location.hash)
    if (hash === '#/settings') fail(where, `the topic ${id} opens nothing`)
    else if (hash.startsWith('#/settings/') && (await page.locator('.set-page .set-row').count()) < 2) fail(where, `the topic ${id} asks where to go, with only one place`)
    await page.goBack()
    await box(page).waitFor()
  }
  if (errors.length) fail(where, 'errors on the page: ' + errors.slice(0, 3).join(' | '))
  console.log(`${where}: ${names.size} settings found, ${opened} opened, ${topics.length} topics`)
  await ctx.close()
}

/** The keys alone, on a computer: from "/" to a setting, back, and up to Settings. */
async function keys(browser, srv) {
  const where = 'keyboard'
  const ctx = await browser.newContext(sizes.computer)
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
  const page = await ctx.newPage()
  const active = () => page.evaluate(() => ({ cls: document.activeElement?.className || '', id: document.activeElement?.dataset?.id, at: document.activeElement?.dataset?.at }))
  await page.goto(srv.base + '/#/account')
  await page.locator('.to-settings').focus()
  await page.keyboard.press('Enter')
  await box(page).waitFor()
  await page.keyboard.press('Tab')
  await page.evaluate(() => document.activeElement?.blur())
  await page.keyboard.press('/')
  if (!(await active()).cls.includes('set-input')) fail(where, '"/" doesn’t go to the search')
  if (await box(page).inputValue()) fail(where, '"/" is typed into the search')
  await page.keyboard.type('dark')
  await page.keyboard.press('ArrowDown')
  if ((await active()).id !== 'theme') fail(where, `the arrow key goes to ${JSON.stringify(await active())}, not the theme`)
  await page.keyboard.press('ArrowUp')
  if (!(await active()).cls.includes('set-input')) fail(where, 'the arrow key doesn’t go back up to the search')
  await page.keyboard.press('Enter')
  await page.locator('[data-at="theme"][data-flash]').waitFor({ timeout: 4000 }).catch(() => fail(where, 'Enter in the search doesn’t open the first one'))
  if ((await active()).at !== 'theme') fail(where, 'the place opened doesn’t have the focus')
  // A project's: the question for which one, by keys.
  await page.goto(srv.base + '/#/settings')
  await box(page).waitFor()
  await box(page).fill('network')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await page.locator('.finder').waitFor()
  await page.keyboard.type('shop')
  await page.keyboard.press('Enter')
  await page.locator('[data-at="network"][data-flash]').waitFor({ timeout: 4000 }).catch(() => fail(where, 'a project chosen by its name doesn’t open'))
  // "/" in a field types it.
  await page.goto(srv.base + '/#/settings')
  await box(page).waitFor()
  await box(page).fill('a')
  await page.keyboard.press('/')
  if ((await box(page).inputValue()) !== 'a/') fail(where, '"/" can’t be typed in the search')
  await page.keyboard.press('Escape')
  if (await box(page).inputValue()) fail(where, 'Escape doesn’t clear the search')
  // Coming from a project, that project's.
  const st = await srv.api('alice', 'GET', '/api/state')
  const shop = st.projects.find((p) => p.name === 'shop')
  await page.goto(`${srv.base}/#/p/${shop.id}`)
  await page.locator('.sess-title').waitFor()
  await page.evaluate(() => (location.hash = '#/settings'))
  await box(page).waitFor()
  await box(page).fill('network')
  await page.locator('.set-row[data-id="network"]').click()
  await page.waitForFunction((id) => location.hash === `#/p/${id}/settings`, shop.id, { timeout: 3000 }).catch(() => fail(where, 'from a project, its settings aren’t the ones opened'))
  await ctx.close()
  console.log('keyboard: done')
}

/** A phone: nothing small enough for iOS to zoom in on, no sideways scrolling. */
async function onPhone(browser, srv) {
  const ctx = await browser.newContext(sizes.phone)
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
  const page = await ctx.newPage()
  await page.goto(srv.base + '/#/more')
  await page.locator('.more-row[href="#/settings"]').tap()
  await box(page).tap()
  const m = await page.evaluate(() => ({ font: parseFloat(getComputedStyle(document.querySelector('.set-input')).fontSize), scale: visualViewport.scale, wide: document.documentElement.scrollWidth > innerWidth || document.querySelector('.set-page').scrollWidth > document.querySelector('.set-page').clientWidth, small: [...document.querySelectorAll('.set-row')].filter((x) => x.offsetHeight < 44).length }))
  if (m.font < 16) fail('phone', `the search's text is ${m.font}px: iOS zooms in on it`)
  if (m.scale !== 1) fail('phone', 'the page is zoomed in once the search is touched')
  if (m.wide) fail('phone', 'Settings scrolls sideways')
  if (m.small) fail('phone', `${m.small} rows are lower than 44px`)
  await ctx.close()
  console.log('phone: done')
}

const bin = opt.bin || buildCollie()
const { chromium } = await loadPlaywright()
const servers = {}
servers.team = await server('team', bin, {
  names: ['alice', 'bob'],
  args: ['--podman', podman],
  projects: ['shop', 'site', 'acme-app', 'acme-docs', 'client-web'],
  async setup({ api, project }) {
    const g = await api('alice', 'POST', '/api/groups', { name: 'acme' })
    await api('alice', 'POST', `/api/groups/${g.id}/members`, { user: 'bob', role: 'member' })
    await project('alice', 'shop', 'container')
    await project('alice', 'site', 'host')
    for (const p of ['acme-app', 'acme-docs']) await project('alice', p, 'container', { group: g.id })
    await api('alice', 'POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })
    await api('alice', 'POST', '/api/paddocks', { name: 'Acme', group: g.id, netAllow: [] })
    await api('alice', 'POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Personal' })
    await api('alice', 'POST', '/api/admin/invites', { admin: false, note: 'Erin', groups: {} })
  },
})
servers.alone = await server('alone', bin, { names: ['carol'], args: ['--podman', '/nonexistent/podman'], projects: ['notes'], setup: ({ project }) => project('carol', 'notes', 'host') })
servers.desktop = await server('desktop', bin, { names: ['dave'], args: ['--podman', '/nonexistent/podman', '--desktop'], projects: ['notes'], setup: ({ project }) => project('dave', 'notes', 'host') })

const browser = await chromium.launch({ channel: 'chromium' })
const wanted = (name) => opt.only.split(',').filter(Boolean).every((w) => name.split(', ').includes(w))
const jobs = []
for (const r of rounds) for (const size of Object.keys(sizes)) {
  const lang = size === 'phone' ? 'ja' : 'en'
  if (wanted(`${r.name}, ${size}, ${lang}`)) jobs.push(() => round(browser, servers[r.on], r, size, lang))
}
if (!opt.only) jobs.push(() => keys(browser, servers.team), () => onPhone(browser, servers.team))
const next = async () => {
  for (let j; (j = jobs.shift()); ) await j().catch((e) => fail('a round', e.stack || e))
}
await Promise.all(Array.from({ length: Math.min(jobs.length, Math.max(2, os.availableParallelism() >> 1)) }, next))

if (opt.shots) {
  fs.mkdirSync(opt.shots, { recursive: true })
  for (const size of Object.keys(sizes)) for (const scheme of ['light', 'dark']) {
    const ctx = await browser.newContext({ ...sizes[size], colorScheme: scheme })
    await ctx.addCookies([{ name: 'collie_sess', value: servers.team.cookies.alice, url: servers.team.base }])
    await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'ja'))
    const page = await ctx.newPage()
    const shot = async (name) => page.screenshot({ path: path.join(opt.shots, `${name}-${size}-${scheme}.png`) })
    await page.goto(servers.team.base + '/#/settings')
    await box(page).waitFor()
    await sleep(400)
    await shot('settings')
    await box(page).fill('トークン')
    await sleep(200)
    await shot('search')
    await box(page).fill('暗く')
    await page.locator('.set-row').first().click()
    await page.locator('[data-flash]').waitFor()
    await sleep(500)
    await shot('opened')
    await page.goto(servers.team.base + '/#/settings/github')
    await sleep(600)
    await shot('topic')
    await ctx.close()
  }
}
if (opt.keep) {
  for (const [name, s] of Object.entries(servers)) console.log(JSON.stringify({ name, base: s.base, cookies: s.cookies }))
  await new Promise(() => {})
}
await browser.close()
console.log(failures ? `\n${failures} failure(s)` : '\nSettings leads to all it lists')
process.exit(failures ? 1 : 0)
