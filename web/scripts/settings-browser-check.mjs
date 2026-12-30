// Uses Settings in a real browser, on servers of its own with made-up people
// and projects: as an admin and a member of a team (groups, paddocks,
// containers), as the only one on a server without containers, and in the
// desktop app, on a phone and on a computer. Each setting it lists is
// searched for and opened, and has to come into view and stand out; what one
// may not open must not be listed. The addresses settings had before have to
// lead to them too, what is typed and not saved has to stay, and to be kept
// nowhere, and what comes in late has to move nothing. Going to GitHub and
// coming back is in github-rounds.mjs, How agents work in behavior-rounds.mjs,
// signing the agents in in accounts-rounds.mjs, a
// project's in project-rounds.mjs, a paddock's in paddock-rounds.mjs, groups
// in groups-rounds.mjs, passkeys, devices, notifications and the activity in
// devices-rounds.mjs, the accounts of a server in users-rounds.mjs, and its
// containers, disks and updates in server-rounds.mjs.
//
// Not part of `mise run test`: it needs Playwright and a browser (Linux).
//   mise run settings-check   (or node scripts/settings-browser-check.mjs, run from web/)
//     --only=admin,phone  only the rounds whose names have all of these
//     --shots=<folder>    also take pictures of Settings, light and dark, in both languages
//     --browser=webkit    Safari's engine (default: chromium)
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
import { accountsRounds } from './accounts-rounds.mjs'
import { behaviorRounds } from './behavior-rounds.mjs'
import { devicesRounds } from './devices-rounds.mjs'
import { gitHubRounds } from './github-rounds.mjs'
import { groupsRounds } from './groups-rounds.mjs'
import { paddockPageRounds } from './paddock-page-rounds.mjs'
import { paddockRounds } from './paddock-rounds.mjs'
import { projectPageRounds } from './project-page-rounds.mjs'
import { projectRounds } from './project-rounds.mjs'
import { makePasskey } from './settings-rounds.mjs'
import { serverRounds } from './server-rounds.mjs'
import { usersRounds } from './users-rounds.mjs'

const { values: opt } = parseArgs({ options: { only: { type: 'string', default: '' }, shots: { type: 'string', default: '' }, keep: { type: 'boolean', default: false }, bin: { type: 'string', default: '' }, browser: { type: 'string', default: 'chromium' } } })
const load = async (f) => import('data:text/javascript;base64,' + Buffer.from((await transformWithOxc(fs.readFileSync(new URL('../src/' + f, import.meta.url), 'utf8'), f)).code).toString('base64'))
const { SETTINGS } = await load('settingsIndex.ts')
const byId = new Map(SETTINGS.map((s) => [s.id, s]))
const addresses = JSON.parse(fs.readFileSync(new URL('testdata/settings-addresses.json', import.meta.url), 'utf8'))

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
/** auth.json for these people, each signed in with a cookie; signIns are more
 *  of them: [who, how many minutes ago the passkey was checked]. */
function people(names, { signIns = {}, withPasskeys = false } = {}) {
  const users = []
  const sessions = []
  const cookies = {}
  const passkeys = {}
  const signIn = (cookie, userId, minutes = 0) => {
    cookies[cookie] = crypto.randomBytes(32).toString('base64url')
    sessions.push({ hash: crypto.createHash('sha256').update(cookies[cookie]).digest('hex'), userId, createdAt: now, expiresAt: now + 86400_000, lastSeen: now, verifiedAt: now - minutes * 60_000, agent: 'Check' })
  }
  for (const [i, name] of names.entries()) {
    const id = crypto.randomBytes(8).toString('hex')
    const handle = crypto.randomBytes(32).toString('base64')
    const passkey = withPasskeys ? makePasskey(handle) : undefined
    users.push({ id, handle, name, displayName: name[0].toUpperCase() + name.slice(1), admin: i === 0, passkeys: passkey && [passkey.kept], createdAt: now - 86400_000, lastSeen: now })
    passkeys[name] = passkey?.device
    signIn(name, id)
  }
  for (const [cookie, [name, minutes]] of Object.entries(signIns)) signIn(cookie, users.find((u) => u.name === name).id, minutes)
  return { file: { users, sessions, invites: [], groups: [] }, cookies, passkeys }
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

/** edit: changes auth.json before the server reads it. */
async function server(name, bin, { names, args = [], projects, setup, env = {}, signIns, passkeys, edit }) {
  const dir = path.join(work, name)
  const auth = people(names, { signIns, withPasskeys: passkeys })
  edit?.(auth.file)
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
    { env: { PATH: '/usr/local/bin:/usr/bin:/bin', HOME: path.join(dir, 'home'), TMPDIR: path.join(dir, 'tmp'), LANG: 'C.UTF-8', ...env }, stdio: ['ignore', log, log] },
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
  return { base, dir, cookies: auth.cookies, passkeys: auth.passkeys, api, log: () => fs.readFileSync(path.join(dir, 'log'), 'utf8') }
}

// ---------------------------------------------------------------- who sees what

const settingsOf = (test) => SETTINGS.filter(test).map((s) => s.id)
const admins = settingsOf((s) => s.when && !s.when({ admin: false, desktop: false, isolation: true, createGroups: true, paddocks: true, github: true }))
const containers = ['global-skills', 'global-plugins', 'my-skills', 'my-plugins', 'project-skills', 'project-plugins', 'limits', 'nested', 'gpu', 'home-gpu', 'network', 'project-image', 'project-containers', 'containers', 'agent-images', 'container-limit', 'default-limits', 'new-paddock', 'clean-check', 'github-commits']
const inPaddocks = settingsOf((s) => s.to.includes('/paddocks'))
const sometimes = ['old-memory']
const inGroups = settingsOf((s) => s.to.startsWith('#/settings/groups'))

const rounds = [
  { name: 'admin', on: 'team', as: 'alice', must: ['github-app', 'users', 'agent-images', 'nested', 'paddock-name', 'group-leave', 'group-delete', 'remove-project', 'network', 'global-env', 'new-paddock'], not: ['desktop-sign-ins', 'gpu', 'home-gpu', 'paddock-home-gpu'] },
  { name: 'member', on: 'team', as: 'bob', must: ['passkeys', 'theme', 'claude', 'network', 'project-secrets', 'paddock-allow', 'group-members', 'group-leave', 'my-plugins'], not: [...admins, 'nested', 'gpu', 'paddock-home-gpu', 'paddock-name', 'paddock-delete', 'group-delete', 'remove-project', 'desktop-sign-ins'] },
  { name: 'alone', on: 'alone', as: 'carol', must: ['users', 'passkeys', 'runtime', 'project-secrets', 'disks', 'version'], not: [...containers, ...inPaddocks, 'desktop-sign-ins'] },
  { name: 'desktop', on: 'desktop', as: 'dave', must: ['desktop-sign-ins', 'theme', 'project-secrets', 'disks', 'version', 'github-app'], not: [...containers, ...inPaddocks, ...inGroups, 'users', 'invite', 'server-name', 'global-env', 'metrics', 'activity', 'passkeys', 'devices', 'sign-out', 'claude'] },
]
const sizes = { phone: { ...phone, deviceScaleFactor: 2 }, computer: { viewport: { width: 1280, height: 860 } } }

// ---------------------------------------------------------------- the round

const box = (page) => page.locator('.set-input')
/** The list: on a computer, what a topic has is beside it. */
const inList = (page, id) => page.locator(id ? `.set-side .set-row[data-id="${id}"]` : '.set-side .set-row[data-id]')
/** The place with one of these marks once it stands out in view, or null. */
const standsOut = (page, marks) =>
  page
    .waitForFunction(
      (marks) => {
        const el = document.querySelector('.main [data-flash]')
        if (!el || !marks.some((m) => el.dataset.at.split(' ').includes(m))) return null
        const b = el.getBoundingClientRect()
        const m = el.closest('.set-main, .page, .tab-body').getBoundingClientRect()
        // In view: whole, or from its top on when it is taller than half the screen.
        const seen = Math.min(b.bottom, m.bottom) - Math.max(b.top, m.top)
        return b.top >= m.top - 2 && seen >= Math.min(b.height, m.height / 2) - 2 ? el.dataset.at : null
      },
      marks,
      { timeout: 6000 },
    )
    .then((h) => h.jsonValue())
    .catch(() => null)
/** A text to look for as it is in a regular expression. */
const escaped = (s) => s.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&')

async function round(browser, srv, r, size, lang) {
  const where = `${r.name}, ${size}, ${lang}`
  const ctx = await browser.newContext({ ...sizes[size], locale: lang === 'ja' ? 'ja-JP' : 'en-US', reducedMotion: 'no-preference' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[r.as], url: srv.base }])
  await ctx.addInitScript((l) => {
    localStorage.setItem('collie.lang', l)
    window.__marks = []
    window.__moves = []
    for (const f of ['pushState', 'replaceState']) {
      const was = history[f]
      history[f] = function (...a) {
        window.__moves.push(Date.now())
        return was.apply(this, a)
      }
    }
    // Once the page has drawn where Back led, with the focus where it belongs.
    window.__backs = 0
    addEventListener('popstate', () => requestAnimationFrame(() => setTimeout(() => window.__backs++, 20)))
    // Each place that stood out, as it does: it goes away again.
    new MutationObserver((ms) => {
      for (const m of ms) if (m.target.hasAttribute('data-flash')) window.__marks.push(m.target.getAttribute('data-at'))
    }).observe(document, { subtree: true, attributes: true, attributeFilter: ['data-flash'] })
  }, lang)
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  /** (The browser is back before the page is: typing right then would be cut off by the focus.) */
  const goBack = async () => {
    const n = await page.evaluate(() => window.__backs)
    await page.goBack()
    await page.waitForFunction((n) => window.__backs > n, n)
  }
  const errors = []
  page.on('pageerror', (e) => errors.push(String(e)))
  await page.goto(srv.base + '/#/settings')
  await box(page).waitFor()
  // (The checklist and release notes may be on top at the first visit.)
  const ids = () => inList(page).evaluateAll((els) => els.map((x) => x.dataset.id))

  // All there is: whatever is found by any setting's name.
  const names = new Map()
  for (const name of new Set(SETTINGS.map((s) => s.name))) {
    await box(page).fill(name)
    for (const id of await ids()) if (!names.has(id)) names.set(id, name)
  }
  for (const id of r.must) if (!names.has(id)) fail(where, `${id} isn't found`)
  for (const id of r.not) if (names.has(id)) fail(where, `${id} is found, and isn't theirs to open`)

  let opened = 0
  // Whose page each opened: what its {project}, {paddock} or {group} is.
  const whose = new Map()
  for (const [id, name] of names) {
    const s = byId.get(id)
    if (!s) continue
    // Safari takes 100 changes of the history in 10 seconds: more than anyone makes by hand.
    if (opt.browser === 'webkit') await page.waitForFunction(() => window.__moves.filter((t) => t > Date.now() - 11_000).length < 80, null, { timeout: 15_000 })
    await box(page).fill(name)
    const row = inList(page, id)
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
    const wanted = new RegExp('^' + to.split(/\{\w+\}/).map(escaped).join('([^/]+)') + '$')
    const ok = await standsOut(page, marks)
    const hash = await page.evaluate(() => location.hash)
    const found = wanted.exec(hash)
    if (!found) fail(where, `${id} opened ${hash}, not ${to}`)
    whose.set(id, Object.fromEntries([...to.matchAll(/\{(\w+)\}/g)].map((m, i) => [m[1], found?.[i + 1]])))
    // (Shown only while there is one: then that is said.)
    const said = !ok && sometimes.includes(id) && (await page.locator('.toast').count())
    if (said) opened++
    else if (!ok) fail(where, `${id}: ${marks.join(' or ')} doesn't stand out on ${hash} (stood out: ${await page.evaluate(() => window.__marks.join(', '))})`)
    else opened++
    // What says no more than "not for you" is no place to lead to.
    if (await page.locator('.main .center-page').count()) fail(where, `${id} leads to "${await page.locator('.main .center-page').innerText()}"`)
    // Back: the search as it was, on the row.
    await goBack()
    await box(page).waitFor()
    if ((await box(page).inputValue()) !== name) fail(where, `${id}: back on Settings, "${name}" isn't in the search any more`)
    const focused = await page.evaluate(() => document.activeElement?.dataset?.id)
    if (focused !== id) fail(where, `${id}: back on Settings, the focus is on ${focused || 'nothing'}`)
  }

  // Each topic leads somewhere, too.
  await page.goto(srv.base + '/?topics#/settings')
  await box(page).waitFor()
  const topics = await ids()
  for (const id of topics) {
    await inList(page, id).click()
    await sleep(60)
    const hash = await page.evaluate(() => location.hash)
    if (hash === '#/settings') fail(where, `the topic ${id} opens nothing`)
    else if (hash.startsWith('#/settings/') && !(await page.waitForFunction(() => document.querySelector('.set-main .sb-page .sr') || document.querySelectorAll('.set-main .set-row').length > 1, null, { timeout: 5000 }).catch(() => false))) fail(where, `the topic ${id} asks where to go, with only one place`)
    // On a computer it is beside the list, in which it is marked; Back leaves Settings.
    if (size === 'computer' && hash.startsWith('#/settings/')) {
      if ((await inList(page).and(page.locator('[aria-current="page"]')).getAttribute('data-id')) !== id) fail(where, `the topic ${id} isn't marked in the list`)
    } else await goBack()
    await box(page).waitFor()
  }

  // The addresses they had before: those of mine that have moved.
  let old = 0
  for (const id of names.keys()) {
    const s = byId.get(id)
    if (!s || sometimes.includes(id)) continue
    const mine = (a) => a.replace(/\{(\w+)\}/g, (_, of) => whose.get(id)[of])
    for (const was of addresses[id].filter((x) => x !== s.to).map(mine)) {
      await page.goto(`${srv.base}/?${id}${old++}${was}`)
      const ok = await standsOut(page, s.to.split('?at=')[1].split(','))
      const hash = await page.evaluate(() => location.hash)
      if (!ok || hash !== mine(s.to.split('?')[0])) fail(where, `${was}, where ${id} was, opens ${hash}${ok ? '' : ', and nothing stands out there'}`)
    }
  }
  if (errors.length) fail(where, 'errors on the page: ' + errors.slice(0, 3).join(' | '))
  console.log(`${where}: ${names.size} settings found, ${opened} opened, ${topics.length} topics, ${old} old addresses`)
  await ctx.close()
}

/** What is typed and not saved: nothing but saving it or undoing it takes it away. */
async function unsaved(browser, srv, size) {
  const where = `unsaved, ${size}`
  const who = size === 'phone' ? 'bob' : 'ivan'
  const name = size === 'phone' ? 'Bob' : 'Ivan'
  const ctx = await browser.newContext({ ...sizes[size], locale: 'en-US' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[who], url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  const at = (mark) => page.locator(`[data-at="${mark}"]`)
  const button = (mark) => at(mark).locator('.sr-btn')
  const field = at('display-name').locator('input')
  const typed = async (when, { open = true } = {}) => {
    if (!(await at('display-name').locator('.sr-unsaved').waitFor({ state: 'attached', timeout: 3000 }).then(() => true, () => false))) fail(where, `${when}, its row doesn't say that it isn't saved`)
    if (open && (await button('display-name').getAttribute('aria-expanded')) !== 'true') await button('display-name').click()
    if ((await field.inputValue()) !== 'Robert') fail(where, `${when}, what was typed is gone`)
  }
  await page.goto(srv.base + '/#/settings/look?at=display-name')
  await field.fill('Robert')
  await typed('typed')
  await button('display-name').click()
  if (await field.isVisible()) fail(where, 'its row doesn’t close')
  await typed('its row closed and opened')
  await button('theme').click()
  await typed('another row opened')
  // Another topic, and another screen of Collie's.
  await page.evaluate(() => (location.hash = '#/settings'))
  if (!(await inList(page, 'look').locator('.sr-unsaved').count())) fail(where, 'the list of topics doesn’t say that something isn’t saved')
  await inList(page, 'github').click()
  await page.evaluate(() => (location.hash = '#/schedules'))
  await page.locator('.set-page').waitFor({ state: 'detached' })
  await page.evaluate(() => (location.hash = '#/settings/look'))
  await typed('back from another screen')
  await page.goBack()
  await page.goForward()
  await typed('back and forward')
  // Leaving Collie asks. (WebKit's test browser doesn't show it.)
  if (opt.browser === 'chromium') {
    const asked = page.waitForEvent('dialog', { timeout: 3000 }).then(async (d) => (await d.dismiss(), d.type()), () => 'nothing')
    page.evaluate(() => location.reload()).catch(() => {})
    if ((await asked) !== 'beforeunload') fail(where, 'reloading the page doesn’t ask')
    await typed('having stayed')
  }
  // Signing out asks too.
  const out = page.waitForEvent('dialog').then(async (d) => (await d.dismiss(), d.message()))
  if (size === 'phone') {
    await page.evaluate(() => (location.hash = '#/more'))
    await page.locator('.more-foot .danger').click()
  } else {
    await page.locator('.acct-trigger').click()
    await page.getByText('Sign out', { exact: true }).click()
  }
  if (!/isn’t saved/.test(await out)) fail(where, 'signing out doesn’t ask')
  await page.evaluate(() => (location.hash = '#/settings/look'))
  await typed('not signed out')
  // Undone, and saved.
  await at('display-name').getByRole('button', { name: 'Undo' }).click()
  if ((await field.inputValue()) !== name || (await page.locator('.sr-unsaved').count())) fail(where, 'it can’t be undone')
  await field.fill('Bobby')
  await field.press('Enter')
  await page.waitForFunction(() => document.querySelector('[data-at="display-name"] .sr-text')?.textContent === 'Bobby').catch(() => fail(where, 'saved, its row doesn’t say so'))
  if (await page.locator('.sr-unsaved').count()) fail(where, 'saved, it still says that it isn’t')
  await srv.api(who, 'PATCH', '/api/me', { displayName: name })
  await ctx.close()
  console.log(where + ': done')
}

/** What comes in late moves nothing on the first screen. */
async function steady(browser, srv, size) {
  const where = `late, ${size}`
  // (What its service worker asks for can't be held back.)
  const ctx = await browser.newContext({ ...sizes[size], locale: 'ja-JP', serviceWorkers: 'block' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'ja'))
  const page = await ctx.newPage()
  let answer
  const held = new Promise((ok) => (answer = ok))
  const asked = new Set()
  await page.route('**/api/**', async (route) => {
    const p = new URL(route.request().url()).pathname
    asked.add(p)
    if (p === '/api/me/github') {
      await held
      return route.fulfill({ json: { cli: true, default: 'a', conns: [{ id: 'a', login: 'alice-with-a-long-name', label: 'For everything that has no connection of its own' }] } })
    }
    return route.continue()
  })
  await page.goto(srv.base + '/#/settings')
  await box(page).waitFor()
  await sleep(700)
  const places = () => page.locator('.set-topic').evaluateAll((els) => els.map((x) => { const b = x.getBoundingClientRect(); return [x.dataset.id, b.top, b.height].join(' ') }).join('\n'))
  const before = await places()
  answer()
  await inList(page, 'github').getByText('For everything').waitFor().catch(() => fail(where, 'the value that came late doesn’t show'))
  if ((await places()) !== before) fail(where, `what comes in late moves the rows:\n${before}\n→\n${await places()}`)
  const more = [...asked].filter((p) => /admin|metrics|storage|containers|\/p\/|projects\/|settings\/|profile|plugins/.test(p))
  if (more.length) fail(where, `the first screen asks for ${more.join(', ')}`)
  await ctx.close()
  console.log(where + ': done')
}

/** A topic whose rows depend on what is set: they come all at once, and stay where they are. */
async function together(browser, srv, size) {
  const where = `rows, ${size}`
  const ctx = await browser.newContext({ ...sizes[size], locale: 'en-US', serviceWorkers: 'block' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
  const page = await ctx.newPage()
  let answer
  for (const x of ['settings/tools', 'me/github/used'])
    await page.route('**/api/' + x, async (route) => {
      await new Promise((ok) => (answer = ok))
      return route.continue()
    })
  const rows = page.locator('.set-main .sr')
  const places = () => rows.evaluateAll((els) => els.map((x) => { const b = x.getBoundingClientRect(); return [x.querySelector('.sr-name').textContent, b.top, b.height].join(' ') }).join('\n'))
  for (const [topic, wanted] of [['tools', ['The whole server', 'acme', 'You', 'shop', 'Set for one project', 'Client A']], ['github', ['Connect GitHub', 'By default', 'Client A', 'Acme', 'GitHub App']], ['env', ['The whole server', 'You', 'shop', 'Acme']]]) {
    await page.goto(`${srv.base}/?${topic}#/settings/${topic}`)
    await page.locator('.set-main h1').waitFor()
    await sleep(500)
    if (await rows.count()) fail(where, `${topic}: some rows are there before it is known which there are`)
    answer()
    await rows.first().waitFor()
    const [first, names] = [await places(), await rows.locator('.sr-name').allTextContents()]
    for (const n of wanted) if (!names.includes(n)) fail(where, `${topic}: no row for ${n} (${names.join(', ')})`)
    await sleep(700)
    if ((await places()) !== first) fail(where, `${topic}: the rows move:\n${first}\n→\n${await places()}`)
  }
  // Typed on while it is being saved: that isn't, and stays.
  const mine = page.locator('[data-at="my-env"]')
  let saved
  await page.route('**/api/me/env', async (route) => {
    if (route.request().method() === 'PUT') await new Promise((ok) => (saved = ok))
    return route.continue()
  })
  await mine.locator('.sr-btn').click()
  await page.waitForFunction(() => document.querySelector('[data-at="my-env"] textarea')?.disabled === false)
  await mine.locator('textarea').fill('ACME_MODE=a')
  await mine.getByRole('button', { name: 'Save', exact: true }).click()
  for (let i = 0; !saved && i < 50; i++) await sleep(100)
  await mine.locator('textarea').fill('ACME_MODE=ab')
  saved()
  await page.getByText('Saved — applies to').waitFor()
  await sleep(200)
  if ((await mine.locator('textarea').inputValue()) !== 'ACME_MODE=ab' || !(await mine.locator('.sr-btn .sr-unsaved').count())) fail(where, 'what is typed while it is being saved goes away')
  await ctx.close()
  console.log(where + ': done')
}

/** What the server gives everyone, to a member: by name and number, and
 *  only that. What is set elsewhere is one tap away, and Back is on its row. */
async function named(browser, srv, size) {
  const where = `named, ${size}`
  const ctx = await browser.newContext({ ...sizes[size], locale: 'en-US' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.bob, url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  const at = (mark) => page.locator(`[data-at="${mark}"]`)
  await page.goto(srv.base + '/#/settings/tools')
  for (const [mark, names] of [['global-skills', ['release-notes', 'playwright', 'and 1 not named here']], ['global-plugins', ['lint@acme-tools', 'loud@acme-tools']]]) {
    await at(mark).locator('.sr-btn').click()
    const text = await at(mark).locator('.sr-body').innerText()
    for (const n of names) if (!text.includes(n)) fail(where, `${mark} doesn't name ${n}: ${text}`)
    if (await at(mark).locator('input, textarea, select').count()) fail(where, `${mark} can be changed`)
  }
  const row = page.locator('.sr-go[href*="at=plugins"]', { hasText: 'acme-app' })
  await row.click()
  if (!(await standsOut(page, ['plugins']))) fail(where, 'the row of a project doesn’t lead to its plugins')
  await page.goBack()
  await row.waitFor()
  if (!(await row.evaluate((el) => el === document.activeElement))) fail(where, 'back from a project, the focus isn’t on its row')
  await page.goto(srv.base + '/?env#/settings/env')
  await at('global-env').waitFor()
  if (!/2 variables/.test(await at('global-env').innerText()) || (await at('global-env').locator('button').count())) fail(where, `the server’s variables: ${await at('global-env').innerText()}`)
  // (Bob owns no project: there is none to choose.)
  if (await page.getByText('Set for one project').count()) fail(where, 'it offers to set something for a project one can’t change')
  const all = await page.content()
  for (const x of ['mcp.example.com', 'ACME_PROXY']) if (all.includes(x)) fail(where, `the page has ${x}`)
  await ctx.close()
  console.log(where + ': done')
}

/** What the browser keeps, place by place. */
const whereKept = (page) =>
  page.evaluate(async () => {
    const out = [['localStorage', JSON.stringify({ ...localStorage })], ['sessionStorage', JSON.stringify({ ...sessionStorage })], ['the history', JSON.stringify(history.state) + location.href], ['the title', document.title], ['a cookie', document.cookie]]
    for (const { name } of (await indexedDB.databases?.()) || []) {
      const db = await new Promise((ok, no) => Object.assign(indexedDB.open(name), { onsuccess: (e) => ok(e.target.result), onerror: no }))
      for (const s of db.objectStoreNames) out.push([`IndexedDB ${name}/${s}`, JSON.stringify(await new Promise((ok) => (db.transaction(s).objectStore(s).getAll().onsuccess = (e) => ok(e.target.result))))])
      db.close()
    }
    for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) out.push([`the cache ${name}`, r.url + (await (await caches.match(r))?.text())])
    return out
  })

/** A secret that is typed: it is on the page only. Not in what the browser
 *  keeps, nor in a log, and somebody else who signs in doesn't get it. */
async function secret(browser, srv, size) {
  const where = `secret, ${size}`
  const [who, next] = size === 'phone' ? ['erin', 'frank'] : ['grace', 'heidi']
  const ctx = await browser.newContext({ ...sizes[size], locale: 'en-US' })
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[who], url: srv.base }])
  await ctx.addInitScript(() => {
    localStorage.setItem('collie.lang', 'en')
    window.__socks = []
    window.WebSocket = class extends WebSocket {
      constructor(...a) {
        super(...a)
        window.__socks.push(this)
      }
    }
  })
  const page = await ctx.newPage()
  page.setDefaultTimeout(8000)
  const heard = []
  page.on('console', (m) => heard.push('the console: ' + m.text()))
  page.on('request', (r) => heard.push('a request: ' + r.url() + ' ' + (r.postData() || '')))
  const at = (mark) => page.locator(`[data-at="${mark}"]`)
  const open = async (mark) => {
    if ((await at(mark).locator('.sr-btn').getAttribute('aria-expanded')) !== 'true') await at(mark).locator('.sr-btn').click()
  }
  const field = at('my-env').locator('textarea')
  const HUSH = 'typed-and-not-saved'
  const nowhere = async (when, what = HUSH) => {
    for (const [place, text] of [...(await whereKept(page)), ['the server’s log', srv.log()], ...heard.map((x) => [x.split(':')[0], x])]) if (text?.includes(what)) fail(where, `${when}, ${place} has what was typed`)
  }
  /** On the page, in a field or not. */
  const onPage = () => page.evaluate((x) => document.documentElement.outerHTML.includes(x) || [...document.querySelectorAll('input, textarea')].some((e) => e.value.includes(x)), HUSH)
  const type = async () => {
    await page.goto(`${srv.base}/?${Date.now()}#/settings/env?at=my-env`)
    await field.waitFor()
    await page.waitForFunction(() => !document.querySelector('[data-at="my-env"] textarea').disabled)
    await field.fill('ACME_TOKEN=' + HUSH)
    // A file of the profile, and another one looked at in between.
    await page.evaluate(() => (location.hash = '#/settings/tools?at=my-skills'))
    const files = at('my-skills')
    await files.getByRole('button', { name: 'Claude MCP servers' }).click()
    await files.locator('textarea').fill(`{"mcpServers":{"tracker":{"env":{"KEY":"${HUSH}"}}}}`)
    await files.getByRole('button', { name: 'Claude settings' }).click()
    await page.waitForFunction((x) => !document.querySelector('[data-at="my-skills"] textarea').value.includes(x), HUSH)
    await files.getByRole('button', { name: 'Claude MCP servers' }).click()
    await page.waitForFunction((x) => document.querySelector('[data-at="my-skills"] textarea').value.includes(x), HUSH).catch(() => fail(where, 'a file looked at in between takes away what was typed'))
    await at('my-skills').locator('.sr-btn').click()
    if (!(await at('my-skills').locator('.sr-btn .sr-unsaved').count())) fail(where, 'the closed row doesn’t say that a file isn’t saved')
    await page.evaluate(() => (location.hash = '#/settings/env'))
    await at('my-env').waitFor()
    if (!(await at('my-env').locator('.sr-btn .sr-unsaved').count())) fail(where, 'back on the topic, the row doesn’t say that it isn’t saved')
    await open('my-env')
    await page.waitForFunction((x) => document.querySelector('[data-at="my-env"] textarea').value.includes(x), HUSH).catch(() => fail(where, 'back on the topic, what was typed is gone'))
  }
  await type()
  await nowhere('typed')
  // Somebody else signs in, in another tab: this page hears of it when it connects again.
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[next], url: srv.base }])
  await page.evaluate(() => window.__socks.forEach((s) => s.close()))
  await page.waitForFunction(() => !document.querySelector('.sr-unsaved'), null, { timeout: 15_000 }).catch(() => fail(where, 'somebody else signed in, and it still says that something isn’t saved'))
  await open('my-env')
  await page.waitForFunction(() => document.querySelector('[data-at="my-env"] textarea')?.disabled === false)
  if (await onPage()) fail(where, 'somebody else signed in, and the page has what was typed before')
  await nowhere('somebody else having signed in')
  // Signing out, having said yes to losing it.
  await type()
  const asked = page.waitForEvent('dialog').then(async (d) => (await d.accept(), d.message()))
  if (size === 'phone') {
    await page.evaluate(() => (location.hash = '#/more'))
    await page.locator('.more-foot .danger').click()
  } else {
    await page.locator('.acct-trigger').click()
    await page.getByText('Sign out', { exact: true }).click()
  }
  if (!/isn’t saved/.test(await asked)) fail(where, 'signing out doesn’t ask')
  await page.waitForFunction(() => !document.querySelector('.main') && document.body.innerText.trim(), null, { timeout: 8000 }).catch(() => fail(where, 'signing out doesn’t get out'))
  if (await onPage()) fail(where, 'signed out, the page has what was typed')
  await nowhere('signed out')
  await page.goBack().catch(() => {})
  await sleep(500)
  if (await onPage()) fail(where, 'signed out, Back brings back what was typed')
  await ctx.close()
  console.log(where + ': done')
}

/** The keys alone, on a computer: from "/" to a setting, back, and up to Settings. */
async function keys(browser, srv) {
  const where = 'keyboard'
  const ctx = await browser.newContext(sizes.computer)
  await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
  await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
  const page = await ctx.newPage()
  const active = () => page.evaluate(() => ({ cls: document.activeElement?.className || '', id: document.activeElement?.dataset?.id, at: document.activeElement?.dataset?.at }))
  await page.goto(srv.base + '/#/metrics')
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
  await inList(page, 'network').click()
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
const engine = (await loadPlaywright())[opt.browser]
const servers = {}
servers.team = await server('team', bin, {
  names: ['alice', 'bob', 'erin', 'frank', 'grace', 'heidi', 'ivan'],
  args: ['--podman', podman],
  projects: ['shop', 'site', 'acme-app', 'acme-docs', 'client-web'],
  async setup({ api, project }) {
    const g = await api('alice', 'POST', '/api/groups', { name: 'acme' })
    await api('alice', 'POST', `/api/groups/${g.id}/members`, { user: 'bob', role: 'member' })
    const shop = await project('alice', 'shop', 'container')
    await project('alice', 'site', 'host')
    const [app] = [await project('alice', 'acme-app', 'container', { group: g.id }), await project('alice', 'acme-docs', 'container', { group: g.id })]
    // Something at each level.
    const plugins = { plugins: { enabledPlugins: { 'lint@acme-tools': true, 'loud@acme-tools': false } } }
    for (const at of ['shared', `groups/${g.id}`, `projects/${shop.id}`, `projects/${app.id}`]) await api('alice', 'PUT', `/api/${at}/plugins`, plugins)
    await api('alice', 'PUT', '/api/shared/env', { env: 'ACME_PROXY=http://proxy.example.com\nACME_REGION=eu' })
    await api('alice', 'PUT', `/api/projects/${shop.id}/env`, { env: 'SHOP_KEY=123' })
    const file = (p, content) => api('alice', 'PUT', '/api/profile/global/file?path=' + encodeURIComponent(p), { content })
    await file('claude/skills/release-notes/SKILL.md', '# release-notes')
    await file('claude/mcp.json', JSON.stringify({ mcpServers: { playwright: { command: 'playwright-mcp' }, 'https://mcp.example.com/sse?key=123': { url: 'https://mcp.example.com/sse?key=123' } } }))
    await api('alice', 'POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })
    await api('alice', 'POST', '/api/paddocks', { name: 'Acme', group: g.id, netAllow: [] })
    await api('alice', 'POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Personal' })
    await api('alice', 'POST', '/api/admin/invites', { admin: false, note: 'Erin', groups: {} })
  },
})
servers.alone = await server('alone', bin, { names: ['carol'], args: ['--podman', '/nonexistent/podman'], projects: ['notes'], setup: ({ project }) => project('carol', 'notes', 'host') })
servers.desktop = await server('desktop', bin, { names: ['dave'], args: ['--podman', '/nonexistent/podman', '--desktop'], projects: ['notes'], setup: ({ project }) => project('dave', 'notes', 'host') })

const browser = await engine.launch(opt.browser === 'chromium' ? { channel: 'chromium' } : {})
const wanted = (name) => opt.only.split(',').filter(Boolean).every((w) => name.split(', ').includes(w))
const jobs = []
for (const r of rounds) for (const size of Object.keys(sizes)) {
  const lang = size === 'phone' ? 'ja' : 'en'
  if (wanted(`${r.name}, ${size}, ${lang}`)) jobs.push(() => round(browser, servers[r.on], r, size, lang))
}
if (wanted('keyboard')) jobs.push(() => keys(browser, servers.team))
if (wanted('touch')) jobs.push(() => onPhone(browser, servers.team))
for (const size of Object.keys(sizes)) {
  if (wanted(`unsaved, ${size}`)) jobs.push(() => unsaved(browser, servers.team, size))
  if (wanted(`late, ${size}`)) jobs.push(() => steady(browser, servers.team, size))
  if (wanted(`rows, ${size}`)) jobs.push(() => together(browser, servers.team, size))
  if (wanted(`named, ${size}`)) jobs.push(() => named(browser, servers.team, size))
  if (wanted(`secret, ${size}`)) jobs.push(() => secret(browser, servers.team, size))
  // (Each on a server of its own, and with a GitHub of its own.)
  const own = { opt, sizes, fail, standsOut, inList, server, bin, podman, work, whereKept }
  for (const [name, f] of Object.entries({ ...gitHubRounds(own), ...behaviorRounds(own), ...accountsRounds(own), ...projectRounds(own), ...projectPageRounds(own), ...paddockRounds(own), ...paddockPageRounds(own), ...devicesRounds(own), ...groupsRounds(own), ...usersRounds(own), ...serverRounds(own) })) if (wanted(`${name}, ${size}`)) jobs.push(() => f(browser, size))
}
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
