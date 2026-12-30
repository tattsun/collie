// Settings → GitHub in a real browser, for settings-browser-check.mjs, with a
// GitHub on this machine (github-stand-in.mjs): going to GitHub and coming
// back, however that ends; GitHub CLI's sign-in; a pasted token, kept
// nowhere; what asks first, and what asks for a passkey; and what somebody
// else gets to see.
import fs from 'node:fs'
import path from 'node:path'
import { sleep } from '../../tools/demo/common.mjs'
import { ghStandIn, gitHubStandIn } from './github-stand-in.mjs'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const NEW_PLACE = /#\/settings\/github$/
const token = (who, n = 0) => `ghp_example_${who}_${String(n).padStart(12, '0')}`

export function gitHubRounds({ opt, sizes, fail, standsOut, inList, server, bin, podman, work, whereKept }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const env = (gh) => ({ COLLIE_GITHUB_URL: gh.url, COLLIE_GITHUB_API_URL: gh.url })

  const connectRow = (p) => p.row('Connect (GitHub|another account)')
  const conns = async (srv, who) => (await srv.api(who, 'GET', '/api/me/github')).conns || []
  /** Creating the app and connecting through it: GitHub's pages are in windows of their own. */
  async function app(browser, size) {
    const where = `github-app, ${size}`
    const gh = await gitHubStandIn()
    const srv = await server(`gh-app-${size}`, bin, { names: ['alice', 'bob'], args: ['--podman', podman], projects: ['shop'], env: env(gh), setup: ({ project }) => project('alice', 'shop', 'container') })
    const p = await open(browser, srv, size, 'alice')
    const { page, ctx, at, button, go, opened } = p
    const windowFrom = async (link) => {
      const next = ctx.waitForEvent('page')
      await link.click()
      const w = await next
      await w.waitForLoadState()
      return w
    }
    /** Where the window GitHub sent back ends up, unless it closed itself. */
    const ends = async (w, mark, when) => {
      await Promise.race([w.waitForEvent('close').catch(() => {}), w.waitForURL(NEW_PLACE).catch(() => {}), sleep(5000)])
      if (!w.isClosed() && (!NEW_PLACE.test(w.url()) || !(await standsOut(w, [mark])))) fail(where, `${when}, GitHub's window ends at ${w.url()}, not at ${mark}`)
      await w.close()
    }
    const waiting = () => shows(connectRow(p).getByText('Waiting for GitHub…').first())

    // -- the app: begun, left, and found again
    await go('#/settings/github?at=github-app')
    if (!(await standsOut(page, ['github-app']))) fail(where, 'the address of the app doesn’t lead to it')
    if (!/Not set up/.test(await at('github-app').locator('.sr-btn').innerText())) fail(where, 'without an app, its row doesn’t say so')
    await button('Create GitHub App').click()
    const form = at('github-app').getByRole('button', { name: 'Continue on GitHub' })
    let w = await windowFrom(form)
    await at('github-app').getByText('Waiting for GitHub…').first().waitFor()
    await w.close() // (closed without an answer)
    await at('github-app').locator('.sr-btn').click()
    if (!/Waiting for GitHub/.test(await at('github-app').locator('.sr-btn').innerText())) fail(where, 'its row closed, the app that is being created isn’t mentioned')
    await page.evaluate(() => (location.hash = '#/schedules'))
    await page.locator('.set-page').waitFor({ state: 'detached' })
    await page.evaluate(() => (location.hash = '#/settings/github'))
    if (!(await shows(form))) fail(where, 'back from another screen, creating the app can’t be continued')
    await go('#/settings/github')
    if (!(await shows(form))) fail(where, 'reloaded, creating the app can’t be continued')
    await at('github-app').getByRole('button', { name: 'Cancel' }).click()
    if (!(await shows(button('Create GitHub App')))) fail(where, 'creating the app can’t be cancelled')
    // It took too long: GitHub's form no longer works.
    const late = (key) =>
      page.evaluate((key) => {
        const x = JSON.parse(localStorage.getItem(key))
        localStorage.setItem(key, JSON.stringify({ ...x, until: Date.now() - 1000 }))
      }, key)
    await button('Create GitHub App').click()
    await form.waitFor()
    await late('collie.github.app')
    await go('#/settings/github')
    if (!(await shows(at('github-app').getByText('GitHub’s form works for 15 minutes')))) fail(where, 'too late, the app’s row doesn’t say so')
    if (!/Not finished/.test(await at('github-app').locator('.sr-btn').innerText())) fail(where, 'too late, the app’s row says it is waiting')
    // Made; and in this very window, as a phone may do it.
    await button('Create GitHub App').click()
    w = await windowFrom(form)
    if (size === 'phone') {
      const url = await w.locator('#create').getAttribute('href')
      await w.close()
      await page.goto(url)
      await page.waitForURL(NEW_PLACE)
      if (!(await standsOut(page, ['github-app']))) fail(where, 'the app created, GitHub doesn’t lead back to it')
    } else {
      await w.locator('#create').click()
      await ends(w, 'github-app', 'the app created')
    }
    if (!(await soon(async () => /Available/.test(await at('github-app').locator('.sr-btn').innerText())))) fail(where, 'the app created, its row doesn’t say so')
    if (!(await soon(() => page.evaluate(() => !localStorage.getItem('collie.github.app'))))) fail(where, 'the app created, it is still kept that it is being created')

    // -- opening the pages asks GitHub nothing
    const quiet = async (when) => {
      gh.asked.length = 0
      await go('#/settings')
      await inList(page, 'github').waitFor()
      await sleep(400)
      await go('#/settings/github')
      await at('github').waitFor()
      await sleep(400)
      if (gh.asked.length) fail(where, `${when}, opening Settings and GitHub's page asks GitHub ${gh.asked.join(', ')}`)
    }
    await quiet('nothing connected')

    // -- connecting: begun, and left alone
    const start = async () => {
      await opened(connectRow(p))
      await button('Connect on GitHub').click()
      await button('Finish').waitFor()
    }
    const link = connectRow(p).getByRole('link', { name: 'Continue on GitHub' })
    await start()
    await connectRow(p).locator('.sr-btn').click()
    if (!(await waiting())) fail(where, 'its row closed, it isn’t said that GitHub is waited for')
    await page.evaluate(() => (location.hash = '#/settings'))
    if (!(await shows(inList(page, 'github').getByText('Waiting for GitHub…')))) fail(where, 'the list of topics doesn’t say that GitHub is waited for')
    await page.evaluate(() => (location.hash = '#/settings/look'))
    await at('theme').waitFor()
    await go('#/settings/github')
    if (!(await shows(button('Finish')))) fail(where, 'left and reloaded, the code can’t be pasted any more')
    // No on GitHub.
    w = await windowFrom(link)
    await w.locator('#cancel').click()
    if (!(await shows(w.getByText('You cancelled on GitHub.')))) fail(where, 'cancelled, GitHub’s window doesn’t say so')
    if (!(await shows(connectRow(p).getByText('You cancelled on GitHub.')))) fail(where, 'cancelled, the page it was begun in doesn’t say so')
    if (!(await connectRow(p).getByText('Not finished').count())) fail(where, 'cancelled, its row doesn’t say so')
    await w.getByRole('button', { name: 'Back to Collie' }).click()
    await w.waitForURL(NEW_PLACE).catch(() => {})
    if (!(await standsOut(w, ['github']))) fail(where, `cancelled, one gets back to ${w.url()}`)
    await w.close()
    // It goes wrong.
    await start()
    w = await windowFrom(link)
    await w.locator('#broken').click()
    if (!(await shows(connectRow(p).getByText('The sign-in failed.')))) fail(where, 'failed, the page it was begun in doesn’t say so')
    if (!(await w.locator('.err').innerText()).trim()) fail(where, 'failed, GitHub’s window doesn’t say why')
    await w.close()
    // It takes too long, while one is looking.
    await start()
    const other = await ctx.newPage()
    await other.goto(srv.base + '/icon.svg')
    await other.evaluate(() => {
      const key = 'collie.github.connect2'
      localStorage.setItem(key, JSON.stringify({ ...JSON.parse(localStorage.getItem(key)), until: Date.now() - 1000 }))
    })
    await other.close()
    if (!(await shows(connectRow(p).getByText('This sign-in has ended')))) fail(where, 'too late, it isn’t said that it has ended')
    // Cancelled here.
    await start()
    await connectRow(p).getByRole('button', { name: 'Cancel' }).click()
    if (!(await shows(button('Connect on GitHub')))) fail(where, 'waiting can’t be cancelled')
    if ((await conns(srv, 'alice')).length) fail(where, 'something is connected, though none was finished')
    // Done, with its row closed.
    await start()
    w = await windowFrom(link)
    await connectRow(p).locator('.sr-btn').click()
    await w.locator('#authorize').click()
    await ends(w, 'github', 'connected')
    if (!(await shows(page.getByText('Connected @alice-dev.')))) fail(where, 'connected, the page it was begun in doesn’t say so')
    if (!(await shows(p.row('@alice-dev')))) fail(where, 'connected, the account isn’t there')
    if (await page.getByText('Waiting for GitHub…').count()) fail(where, 'connected, GitHub is still waited for')
    // Done while one is on another screen, or looks at the list of topics.
    gh.at.account = 'acme'
    await start()
    w = await windowFrom(link)
    await page.evaluate((x) => (location.hash = x), size === 'phone' ? '#/settings' : '#/schedules')
    await at('github').waitFor({ state: 'detached' })
    await w.locator('#authorize').click()
    await ends(w, 'github', 'a second account connected')
    if (size !== 'phone') await page.evaluate(() => (location.hash = '#/settings'))
    if (!(await shows(inList(page, 'github').getByText('@alice-dev, @alice-acme')))) fail(where, 'a second account connected, the list of topics doesn’t say so')
    await page.evaluate(() => (location.hash = '#/settings/github'))
    if (!(await shows(p.row('@alice-acme')))) fail(where, 'connected from another screen, the account isn’t there')
    if (!(await soon(async () => !(await page.getByText('Waiting for GitHub…').count())))) fail(where, 'connected from another screen, GitHub is still waited for')
    // GitHub in another browser (Safari, next to Collie on the Home Screen), with a code to paste.
    gh.at.account = 'client'
    await start()
    const safari = await browser.newContext({ ...sizes[size], locale: 'en-US' })
    await safari.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
    const there = await safari.newPage()
    await there.goto(await link.getAttribute('href'))
    await there.locator('#authorize').click()
    const code = await there.locator('.gh-code').innerText()
    if (/code|state/.test(new URL(there.url()).search)) fail(where, 'the code stays in the address')
    await safari.close()
    await connectRow(p).locator('input').fill(code)
    await button('Finish').click()
    if (!(await shows(p.row('@alice-client')))) fail(where, 'a pasted code doesn’t connect')

    // -- where an account reaches is asked once its row is opened
    await quiet('three accounts connected')
    await p.row('@alice-acme').locator('.sr-btn').click()
    if (!(await shows(p.row('@alice-acme').getByText('app, docs, infra')))) fail(where, 'opened, a connection doesn’t say where it reaches')
    if (!gh.asked.some((x) => x.includes('/user/installations'))) fail(where, 'opened, a connection asks GitHub nothing')

    // -- somebody else: whether there is an app, and no more
    const bob = await open(browser, srv, size, 'bob')
    const answers = []
    bob.page.on('response', async (r) => /\/api\//.test(r.url()) && answers.push(await r.text().catch(() => '')))
    await bob.go('#/settings')
    await bob.go('#/settings/github?at=github-app')
    if (!(await standsOut(bob.page, ['github-app']))) fail(where, 'a member isn’t led to the app')
    if (!/Available/.test(await bob.at('github-app').innerText()) || (await bob.at('github-app').locator('button, a, input').count())) fail(where, `a member has more of the app than whether there is one: ${await bob.at('github-app').innerText()}`)
    await sleep(300)
    const page2 = await bob.page.content()
    for (const x of ['990017', 'Iv1.example', 'app-secret-example', '/settings/apps', 'settingsUrl', 'alice-dev', 'alice-acme', 'alice-client']) {
      if (page2.includes(x)) fail(where, `a member's page has ${x}`)
      if (answers.some((a) => a.includes(x))) fail(where, `a member gets ${x} from the server`)
    }
    await bob.ctx.close()
    await ctx.close()
    gh.close()
    console.log(where + ': done')
  }

  /** GitHub CLI's sign-in: the server runs it, on whatever screen one is. */
  async function cli(browser, size) {
    const where = `github-cli, ${size}`
    const gh = await gitHubStandIn()
    const dir = path.join(work, `gh-${size}`)
    fs.mkdirSync(dir)
    const answer = path.join(dir, 'answer')
    fs.writeFileSync(path.join(dir, 'gh'), ghStandIn(answer, token('acme').replace('ghp_', 'gho_')), { mode: 0o755 })
    // (The desktop app too: it has the same page.)
    const srv = await server(`gh-cli-${size}`, bin, {
      names: ['alice'], args: ['--podman', '/nonexistent/podman', ...(size === 'computer' ? ['--desktop'] : [])], projects: ['shop'],
      env: { ...env(gh), PATH: `${dir}:/usr/local/bin:/usr/bin:/bin` }, setup: ({ project }) => project('alice', 'shop', 'host'),
    })
    const p = await open(browser, srv, size, 'alice')
    const { page, button, go, opened } = p
    const row = connectRow(p)
    const start = async () => {
      await opened(row)
      await button('Sign in with GitHub CLI').click()
      if (!(await shows(row.getByText('ABCD-1234')))) fail(where, 'the code to enter on GitHub doesn’t show')
    }
    await go('#/settings/github')
    // Cancelled: it ends on the server too.
    await start()
    const gone = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().includes('/api/me/github/cli/'))
    await button('Cancel').click()
    await gone.catch(() => fail(where, 'Cancel doesn’t end the sign-in on the server'))
    if (!(await shows(button('Sign in with GitHub CLI')))) fail(where, 'cancelled, it can’t be started again')
    // No on GitHub.
    await start()
    fs.writeFileSync(answer, 'no')
    if (!(await shows(row.getByText('GitHub CLI didn’t get a sign-in')))) fail(where, 'refused on GitHub, it isn’t said')
    if (!(await row.getByText('Not finished').count())) fail(where, 'refused on GitHub, the row doesn’t say so')
    // The server no longer has it: Collie was restarted, or the code is too old.
    await start()
    await page.route('**/api/me/github/cli/*', (r) => (r.request().method() === 'GET' ? r.fulfill({ status: 404, json: { error: 'not found' } }) : r.continue()))
    if (!(await shows(row.getByText('This sign-in has ended')))) fail(where, 'the server doesn’t know it any more, and it isn’t said')
    await page.unroute('**/api/me/github/cli/*')
    // Its row closed, another topic, another screen, a reload: the code is still there.
    await start()
    await row.locator('.sr-btn').click()
    if (!(await shows(row.getByText('Waiting for GitHub…').first()))) fail(where, 'its row closed, it isn’t said that GitHub is waited for')
    await row.locator('.sr-btn').click()
    if (!(await row.getByText('ABCD-1234').isVisible())) fail(where, 'its row opened again, the code is gone')
    for (const [to, what] of [['#/settings/look', 'another topic'], ['#/schedules', 'another screen']]) {
      await page.evaluate((x) => (location.hash = x), to)
      await row.waitFor({ state: 'detached' })
      await page.evaluate(() => (location.hash = '#/settings/github'))
      if (!(await shows(row.getByText('ABCD-1234')))) fail(where, `back from ${what}, the code is gone`)
    }
    await go('#/settings/github')
    if (!(await shows(row.getByText('ABCD-1234')))) fail(where, 'reloaded, the code is gone')
    // Yes, with the row closed.
    await row.locator('.sr-btn').click()
    fs.writeFileSync(answer, 'yes')
    if (!(await shows(page.getByText('Connected @alice-acme.')))) fail(where, 'signed in, the page doesn’t say so')
    if (!(await shows(p.row('@alice-acme')))) fail(where, 'signed in, the account isn’t there')
    if (await page.evaluate(() => localStorage.getItem('collie.github.connect2'))) fail(where, 'signed in, it is still kept that one is signing in')
    if (size === 'phone') {
      // Signing out ends one that is going on.
      await start()
      await page.evaluate(() => (location.hash = '#/more'))
      const ended = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().includes('/api/me/github/cli/'))
      await page.locator('.more-foot .danger').click()
      await ended.catch(() => fail(where, 'signing out doesn’t end the sign-in on the server'))
      if (!(await soon(() => page.evaluate(() => !localStorage.getItem('collie.github.connect2')).catch(() => false)))) fail(where, 'signed out, it is still kept that one is signing in')
    }
    await p.ctx.close()
    gh.close()
    console.log(where + ': done')
  }

  /** A pasted token: it is in its field, and nowhere else. */
  async function pasted(browser, size) {
    const where = `github-token, ${size}`
    const gh = await gitHubStandIn()
    const srv = await server(`gh-token-${size}`, bin, { names: ['alice', 'bob'], args: ['--podman', podman], projects: ['shop'], env: env(gh), setup: ({ project }) => project('alice', 'shop', 'container') })
    const p = await open(browser, srv, size, 'bob', {
      init: () => {
        window.__socks = []
        window.WebSocket = class extends WebSocket {
          constructor(...a) {
            super(...a)
            window.__socks.push(this)
          }
        }
      },
    })
    const { page, ctx, button, go, opened } = p
    const heard = []
    page.on('console', (m) => heard.push('the console: ' + m.text()))
    page.on('response', async (r) => r.url().includes('/api/') && heard.push(`an answer (${r.url()}): ` + (await r.text().catch(() => ''))))
    page.on('request', (r) => heard.push('a request: ' + r.url() + ' ' + (r.method() === 'POST' && r.url().endsWith('/api/me/github/token') ? '' : r.postData() || '')))
    const nowhere = async (when, what) => {
      for (const [place, text] of [...(await whereKept(page)), ['the server’s log', srv.log()], ...heard.map((x) => [x.split(':')[0], x])]) if (text?.includes(what)) fail(where, `${when}, ${place} has the token`)
    }
    /** On the page, in a field or not. */
    const onPage = (what) => page.evaluate((x) => document.documentElement.outerHTML.includes(x) || [...document.querySelectorAll('input, textarea')].some((e) => e.value.includes(x)), what)
    const dialog = page.getByRole('dialog')
    const field = dialog.getByLabel('Token', { exact: true })
    const type = async (what) => {
      await opened(connectRow(p))
      await button('Paste a token').click()
      if (await field.inputValue()) fail(where, 'the field isn’t empty at first')
      if ((await field.getAttribute('type')) !== 'password' || (await field.getAttribute('autocomplete')) !== 'off') fail(where, 'the field shows the token, or lets the browser keep it')
      await field.fill(what)
    }
    await go('#/settings/github')
    // Typed, and the dialog closed.
    const typed = token('dev', 1)
    await type(typed)
    await nowhere('typed', typed)
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    if (await onPage(typed)) fail(where, 'the dialog closed, the page still has the token')
    if (await page.locator('.sr-unsaved').count()) fail(where, 'the dialog closed, something is said to be unsaved')
    // Typed, and the screen left: Back doesn't bring it back.
    await type(typed)
    await page.evaluate(() => (location.hash = '#/schedules'))
    await page.locator('.set-page').waitFor({ state: 'detached' })
    if (await onPage(typed)) fail(where, 'the screen left, the page still has the token')
    await nowhere('the screen left', typed)
    await page.goBack()
    await connectRow(p).waitFor()
    await sleep(300)
    if (await onPage(typed)) fail(where, 'Back brings back the token')
    await page.evaluate(() => (location.hash = '#/settings'))
    await inList(page, 'github').waitFor()
    if (await page.locator('.sr-unsaved').count()) fail(where, 'the list of topics says that something isn’t saved')
    // One GitHub refuses: it stays in the field, to be looked at, and is nowhere else.
    await page.evaluate(() => (location.hash = '#/settings/github'))
    const wrong = token('nobody', 2)
    await type(wrong)
    await dialog.getByRole('button', { name: 'Save' }).click()
    await page.locator('.toast').first().waitFor()
    if ((await field.inputValue()) !== wrong) fail(where, 'refused, the token has to be pasted again')
    await nowhere('refused', wrong)
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    // Saved.
    const good = token('client', 3)
    await type(good)
    await dialog.getByRole('button', { name: 'Save' }).click()
    if (!(await shows(p.row('@alice-client')))) fail(where, 'saved, the account isn’t there')
    if (await onPage(good)) fail(where, 'saved, the page still has the token')
    await sleep(300)
    await nowhere('saved', good)
    // Another one for that connection, typed as somebody else signs in, in another tab.
    const renewed = token('client', 4)
    await opened(p.row('@alice-client'))
    await button('Paste a new token').click()
    await field.fill(renewed)
    await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.alice, url: srv.base }])
    await page.evaluate(() => window.__socks.forEach((s) => s.close()))
    if (!(await soon(async () => !(await dialog.count()), 15_000))) fail(where, 'somebody else signed in, and the dialog is still there')
    if (await onPage(renewed)) fail(where, 'somebody else signed in, and the page has the token')
    if (!(await soon(async () => !(await page.getByText('alice-client').count())))) fail(where, 'somebody else signed in, and the page has the connection of the one before')
    await nowhere('somebody else having signed in', renewed)
    // Signed out with one typed.
    await type(typed)
    await page.evaluate(() => (location.hash = '#/more'))
    await dialog.waitFor({ state: 'detached' })
    const out = page.waitForEvent('dialog', { timeout: 1500 }).then(async (d) => (await d.accept(), d.message()), () => '')
    if (size === 'phone') await page.locator('.more-foot .danger').click()
    else {
      await page.locator('.acct-trigger').click()
      await page.getByRole('menuitem', { name: 'Sign out' }).click()
    }
    if (await out) fail(where, `signing out asks about the token: ${await out}`)
    await page.waitForFunction(() => !document.querySelector('.main') && document.body.innerText.trim())
    if (await onPage(typed)) fail(where, 'signed out, the page has the token')
    await nowhere('signed out', typed)
    await ctx.close()
    gh.close()
    console.log(where + ': done')
  }

  /** What is asked first: each change that asks, or takes a passkey check of
   *  the last 15 or the last 2 minutes, as the server wants it. */
  async function asks(browser, size) {
    const where = `github-asks, ${size}`
    const gh = await gitHubStandIn()
    const srv = await server(`gh-asks-${size}`, bin, {
      names: ['alice'], args: ['--podman', podman], projects: ['shop', 'client-web'], env: env(gh), passkeys: true,
      signIns: oldSignIns('alice'),
      setup: async ({ project }) => (await project('alice', 'shop', 'container'), await project('alice', 'client-web', 'container')),
    })
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const api = (...a) => srv.api('alice sets', ...a)
    const ids = Object.fromEntries((await api('GET', '/api/state')).projects.filter((x) => !x.home).map((x) => [x.name, x.id]))
    const pd = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    await api('POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd, githubOwners: ['client-a'] })
    const mine = () => api('GET', '/api/me/github')
    const named = async (label) => (await mine()).conns?.find((c) => c.label === label)
    const makeApp = async () => {
      const m = await api('POST', '/api/admin/github/manifest', { org: '' })
      const html = await (await fetch(m.action, { method: 'POST', body: new URLSearchParams({ manifest: m.manifest }) })).text()
      const q = new URL(/href="([^"]+)"/.exec(html)[1].replaceAll('&amp;', '&')).searchParams
      await api('POST', '/api/admin/github/app', { code: q.get('code'), state: q.get('state') })
    }
    /** As it is before each: an app; Dev, used by default; Acme, the paddock's; Client. */
    const before = async (withApp) => {
      const g = await mine()
      if (withApp && !g.app) await makeApp()
      if (!withApp && g.app) await api('DELETE', '/api/admin/github/app')
      for (const [label, who] of [['Dev', 'dev'], ['Acme', 'acme'], ['Client', 'client']]) if (!(await named(label))) await api('POST', '/api/me/github/token', { token: token(who), label, replace: '' })
      for (const c of (await mine()).conns) if (!['Dev', 'Acme', 'Client'].includes(c.label)) await api('DELETE', `/api/me/github/conns/${c.id}`)
      const id = async (label) => (await named(label)).id
      await api('PATCH', `/api/me/github/conns/${await id('Client')}`, { authorName: '', authorEmail: '' })
      await api('PUT', '/api/me/github/default', { id: await id('Dev') })
      for (const x of Object.values(ids)) await api('PUT', `/api/me/github/projects/${x}`, { id: '' })
      await api('PUT', `/api/paddocks/${pd}/github`, { id: await id('Acme') })
    }
    let pastes = 10
    /** The dialog for a token. (WebKit puts the cursor into its field a moment
     *  after it opens, whoever has begun to type in another one.) */
    const tokenDialog = async (p) => {
      if (opt.browser === 'webkit') await p.page.waitForFunction(() => document.activeElement?.closest('[role=dialog]') && document.activeElement.getAttribute('aria-label') === 'Token')
      return p.page.getByRole('dialog')
    }
    const since = async (label) => (await named(label)).connectedAt
    const paste = (label) => async (p) => {
      // (Told in whole seconds: not in the one the token before was pasted in.)
      for (const last = await since(label); Date.now() < (last + 1) * 1000; ) await sleep(50)
      await p.opened(p.row(label))
      await p.button('Paste a new token').click()
      const d = await tokenDialog(p)
      await d.getByLabel('Token', { exact: true }).fill(token(label.toLowerCase(), pastes++))
      await d.getByRole('button', { name: 'Save' }).click()
    }
    const settings = '#/settings/github'
    const inProject = (name, value) => ({
      on: `#/p/${ids[name]}/settings?at=github`,
      run: async (p) => p.at('github').locator('select').selectOption(value === 'none' ? 'none' : { value: (await named(value)).id }),
      now: async () => (await mine()).projects?.[ids[name]] || '',
    })
    const paddock = (value) => ({
      on: `#/settings/paddocks/${pd}?at=github`,
      run: async (p) => {
        await p.page.waitForFunction(() => document.querySelector('[data-at="github"] select')?.value)
        await p.at('github').locator('select').selectOption(value ? { value: (await named(value)).id } : '')
        if (value) await p.at('github').getByRole('button', { name: 'Save', exact: true }).click()
      },
      now: async () => (await mine()).paddocks?.[pd] || '',
    })
    // passkey: how many minutes old the last check may be (0: none is needed). says: the question before.
    const all = [
      { what: 'connecting through the app', passkey: 0, on: settings, run: async (p) => (await p.opened(connectRow(p)), await p.button('Connect on GitHub').click()), now: (p) => p.button('Finish').count() },
      { what: 'GitHub CLI’s sign-in', passkey: 15, on: settings, run: async (p) => (await p.opened(connectRow(p)), await p.button('Sign in with GitHub CLI').click()), now: (p) => connectRow(p).getByText(/Starting GitHub CLI|GitHub CLI didn’t get a sign-in/).count() },
      { what: 'a token', passkey: 15, on: settings, run: async (p) => {
        await p.opened(connectRow(p))
        await p.button('Paste a token').click()
        const d = await tokenDialog(p)
        await d.getByLabel('Name').fill('Other')
        await d.getByLabel('Token', { exact: true }).fill(token('client', 8))
        await d.getByRole('button', { name: 'Save' }).click()
      }, now: async () => !!(await named('Other')) },
      { what: 'a new token for a connection', passkey: 15, on: settings, run: paste('Client'), now: () => since('Client') },
      { what: 'a new token for the paddock’s connection', passkey: 2, on: settings, run: paste('Acme'), now: () => since('Acme') },
      { what: 'another name', passkey: 0, on: settings, run: async (p) => {
        await p.opened(p.row('Client'))
        await p.row('Client').getByLabel('Name', { exact: true }).fill('Client B')
        await p.row('Client').getByRole('button', { name: 'Save', exact: true }).click()
      }, now: async () => !!(await named('Client B')) },
      { what: 'the name and email of commits', passkey: 0, on: settings, run: async (p) => {
        await p.opened(p.row('Client'))
        await p.row('Client').getByRole('button', { name: 'Fill in from the GitHub account' }).click()
        await p.row('Client').getByRole('button', { name: 'Save', exact: true }).click()
      }, now: async () => JSON.stringify([(await named('Client'))?.authorName, (await named('Client'))?.authorEmail]) },
      { what: 'disconnecting', passkey: 0, says: 'Disconnect @alice-client? Projects that use it get no GitHub connection until you choose another.', on: settings, run: async (p) => (await p.opened(p.row('Client')), await p.row('Client').getByRole('button', { name: 'Disconnect' }).click()), now: async () => !(await named('Client')) },
      { what: 'another default', passkey: 0, on: settings, run: async (p) => p.at('github-default').locator('select').selectOption({ value: (await named('Acme')).id }), now: async () => (await mine()).default },
      { what: 'a project’s choice', passkey: 0, ...inProject('shop', 'Acme') },
      { what: 'a project’s choice in a paddock', passkey: 2, ...inProject('client-web', 'Dev') },
      { what: 'none for a project in a paddock', passkey: 0, ...inProject('client-web', 'none') },
      { what: 'the paddock’s connection', passkey: 2, ...paddock('Client') },
      { what: 'none for the paddock', passkey: 0, ...paddock('') },
      { what: 'removing the app', passkey: 15, says: 'Remove the GitHub App from Collie? Everyone’s GitHub connection ends here. Delete the app on GitHub too, from its settings.', on: settings + '?at=github-app', run: (p) => p.at('github-app').getByRole('button', { name: 'Remove' }).click(), now: async () => !(await mine()).app },
      { what: 'creating the app', passkey: 15, app: false, on: settings + '?at=github-app', run: (p) => p.button('Create GitHub App').click(), now: (p) => p.at('github-app').getByRole('button', { name: 'Continue on GitHub' }).count() },
    ]
    const done = await asking({ where, browser, srv, size, base, who: 'alice', all, before: (op) => before(op.app !== false) })
    // The page says so, too, when a token is saved next to the choice.
    await before(true)
    const p = await open(browser, srv, size, 'alice')
    await p.go(`#/p/${ids.shop}/settings?at=github`)
    await p.at('github').locator('select').waitFor()
    const secrets = p.at('secrets')
    await p.opened(secrets)
    await p.page.waitForFunction(() => document.querySelector('[data-at="secrets"] textarea')?.disabled === false)
    await secrets.locator('textarea').fill('GH_TOKEN=example')
    await secrets.getByRole('button', { name: 'Save', exact: true }).click()
    if (!(await shows(p.at('github').getByText('Now: Its secrets have one')))) fail(where, 'a token among the project’s secrets, its page doesn’t say that it is used')
    await p.go('#/settings/github')
    if (!/A variable’s token/.test(await p.row('shop').innerText())) fail(where, `the project's row doesn't say that a variable's token is used: ${await p.row('shop').innerText()}`)
    await p.ctx.close()
    gh.close()
    console.log(`${where}: ${done} changes`)
  }

  /** The name and email of commits, a pair for each connection: filled in
   *  only when asked to, saved only when asked to, and told where a
   *  connection is chosen. */
  async function commits(browser, size) {
    const where = `github-commits, ${size}`
    const gh = await gitHubStandIn()
    const srv = await server(`gh-commits-${size}`, bin, {
      names: ['alice'], args: ['--podman', podman], projects: ['shop', 'client-web', 'plain'], env: env(gh),
      setup: async ({ project }) => (await project('alice', 'shop', 'container'), await project('alice', 'client-web', 'container'), await project('alice', 'plain', 'host')),
    })
    const api = (...a) => srv.api('alice', ...a)
    const ids = Object.fromEntries((await api('GET', '/api/state')).projects.filter((x) => !x.home).map((x) => [x.name, x.id]))
    const p = await open(browser, srv, size, 'alice')
    const { page, at, go, opened } = p
    const sent = []
    page.on('request', (r) => r.method() === 'PATCH' && r.url().includes('/conns/') && sent.push(r.postData()))
    const place = '#/settings/github?at=github-commits,github'
    const PROFILE = 'Alice <alice@users.noreply.collie>'

    // Nothing connected: it leads to where one connects.
    await go(place)
    if (!(await standsOut(page, ['github']))) fail(where, 'nothing connected, one isn’t led to connecting')
    const pd = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    await api('POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd, githubOwners: ['client-a'] })
    for (const [label, who] of [['Dev', 'dev'], ['Client', 'client']]) await api('POST', '/api/me/github/token', { token: token(who), label, replace: '' })
    const conn = async (label) => (await conns(srv, 'alice')).find((c) => c.label === label)

    // Led to the row of the connection used by default, which opens.
    await go(place)
    if (!(await standsOut(page, ['github-commits']))) fail(where, 'the address doesn’t lead to it')
    const row = p.row('Dev')
    const name = row.getByLabel('Commit name')
    const email = row.getByLabel('Commit email')
    const button = (x, r = row) => r.getByRole('button', { name: x, exact: true })
    const typed = async (r = row) => [await r.getByLabel('Commit name').inputValue(), await r.getByLabel('Commit email').inputValue()].join('|')
    if (!(await shows(email))) fail(where, 'the row it leads to isn’t open')
    if ((await typed()) !== '|') fail(where, `at first there is ${await typed()}`)
    if ((await name.getAttribute('placeholder')) !== 'Alice' || (await email.getAttribute('placeholder')) !== 'alice@users.noreply.collie') fail(where, 'the empty fields don’t show what the profile says')
    // Filled in, and nothing saved by that.
    await button('Fill in from the GitHub account').click()
    if ((await typed()) !== 'Alice|101+alice-dev@users.noreply.github.com') fail(where, `filled in: ${await typed()}`)
    await sleep(300)
    if (sent.length) fail(where, `filled in, it is sent already: ${sent}`)
    if (!(await button('Fill in from the GitHub account').isDisabled())) fail(where, 'filled in, it can be filled in again')
    await button('Undo').click()
    if ((await typed()) !== '|') fail(where, `undone, there is ${await typed()}`)
    // Typed, and the row closed: it stays, and the row says so.
    await name.fill('Alice Example')
    await email.fill('alice@example')
    await row.locator('.sr-btn').first().click()
    if (!(await row.getByText('Not saved yet').count())) fail(where, 'its row closed, it isn’t said that something isn’t saved')
    await opened(row)
    if ((await typed()) !== 'Alice Example|alice@example') fail(where, 'its row opened again, what was typed is gone')
    // One git can't use: said in words, and it stays to be put right.
    await email.fill('alice at example.com')
    await button('Save').click()
    if (!(await shows(page.locator('.toast', { hasText: 'isn\'t an email address' })))) fail(where, 'an address git can’t use, and it isn’t said')
    if ((await typed()) !== 'Alice Example|alice at example.com' || (await conn('Dev')).authorName) fail(where, 'refused, what was typed is gone, or half of it is saved')
    await email.fill('alice@example.com')
    await button('Save').click()
    if (!(await soon(async () => (await conn('Dev')).authorEmail === 'alice@example.com'))) fail(where, 'it isn’t saved')
    if (!(await soon(async () => !(await row.getByText('Not saved yet').count())))) fail(where, 'saved, it is still said not to be')
    // The other connection has its own.
    const other = p.row('Client')
    await opened(other)
    if ((await typed(other)) !== '|') fail(where, 'the other connection has it too')
    await button('Fill in from the GitHub account', other).click()
    await button('Save', other).click()
    if (!(await soon(async () => (await conn('Client')).authorEmail === '103+alice-client@users.noreply.github.com'))) fail(where, 'the other connection’s isn’t saved')
    const wide = () => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
    if ((await wide()) > 0) fail(where, `the page is ${await wide()} pixels too wide`)

    // Where one is chosen, it is told, as is another one then.
    const says = async (mark, who, when) => {
      const line = at(mark).getByText(/^Commits here are by /)
      if (!(await soon(async () => (await line.count()) && (await line.innerText()) === `Commits here are by ${who}.`))) fail(where, `${when}: ${(await line.count()) ? await line.innerText() : 'nothing is said of who commits are by'}, not ${who}`)
    }
    const DEV = 'Alice Example <alice@example.com>'
    const CLIENT = 'Alice <103+alice-client@users.noreply.github.com>'
    if (!(await shows(at('github-default').getByText(`Commits in containers are by ${DEV}.`)))) fail(where, 'the default doesn’t say who commits are by')
    await go(`#/p/${ids.shop}/settings?at=github`)
    await says('github', DEV, 'a project with the default')
    await at('github').locator('select').selectOption({ value: (await conn('Client')).id })
    await says('github', CLIENT, 'a project with another')
    await at('github').locator('select').selectOption('none')
    await says('github', PROFILE, 'a project with none')
    if ((await wide()) > 0) fail(where, `the project’s page is ${await wide()} pixels too wide`)
    await api('PUT', `/api/me/github/projects/${ids.shop}`, { id: '' })
    await api('PUT', `/api/projects/${ids.shop}/env`, { env: 'GH_TOKEN=example' })
    await go(`#/p/${ids.shop}/settings?at=github`)
    await says('github', PROFILE, 'a project with a token among its secrets')
    await go(`#/p/${ids.plain}/settings?at=github`)
    await at('github').getByText('In use').first().waitFor()
    await sleep(300)
    if (await at('github').getByText(/^Commits here are by /).count()) fail(where, 'a project on the server itself, where git has the server’s settings, and the page says who commits are by')
    await go(`#/settings/paddocks/${pd}?at=github`)
    await says('github', PROFILE, 'a paddock with none')
    await at('github').locator('select').selectOption({ value: (await conn('Client')).id })
    await says('github', CLIENT, 'a paddock with one')

    // What is recorded: that it changed, without the address.
    await go('#/settings/log')
    const line = page.getByText('changed the name or email of commits for a GitHub connection (alice-dev)')
    if (!(await shows(line.first()))) fail(where, 'the activity doesn’t have it')
    if (/alice@example\.com|103\+alice/.test(await page.locator('.set-main').innerText())) fail(where, 'the activity has the address')
    // Disconnected with something typed: nothing of it is left.
    await go('#/settings/github')
    await opened(p.row('Client'))
    await p.row('Client').getByLabel('Commit name').fill('Somebody')
    page.once('dialog', (d) => d.accept())
    await button('Disconnect', p.row('Client')).click()
    await p.row('Client').waitFor({ state: 'detached' })
    await page.evaluate(() => (location.hash = '#/settings'))
    await inList(page, 'github').waitFor()
    if (await page.locator('.sr-unsaved').count()) fail(where, 'disconnected, something is said to be unsaved')
    await p.ctx.close()
    gh.close()
    console.log(where + ': done')
  }

  return { 'github-app': app, 'github-commits': commits, 'github-cli': cli, 'github-token': pasted, 'github-asks': asks }
}
