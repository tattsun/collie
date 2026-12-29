// Settings → Agent accounts in a real browser, for settings-browser-check.mjs:
// signing each agent in, which nothing one does meanwhile gets lost of
// (agents-stand-in.mjs signs them in without a container); keys and codes,
// kept nowhere; what asks first, and what asks for a passkey; and which
// account is used where, for oneself only.
import path from 'node:path'
import { sleep } from '../../tools/demo/common.mjs'
import { agentsStandIn } from './agents-stand-in.mjs'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const PAGE = '#/settings/accounts'
const KEPT = 'collie.signins'

export function accountsRounds({ opt, sizes, fail, inList, server, bin, podman, work, whereKept }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const socks = () => {
    window.__socks = []
    window.WebSocket = class extends WebSocket {
      constructor(...a) {
        super(...a)
        window.__socks.push(this)
      }
    }
  }
  const accounts = async (api) => (await api('GET', '/api/me/claude/accounts')).accounts
  const sso = { method: 'sso', startUrl: 'https://acme.awsapps.com/start', region: 'us-east-1', accountId: '123456789012', roleName: 'BedrockUser' }
  const login = { method: 'login', signInRegion: 'us-east-1', roleArn: 'arn:aws:iam::123456789012:role/BedrockUser' }
  const bedrock = (name, how) => ({ name, kind: 'bedrock', values: { AWS_REGION: 'us-east-1' }, sso: how })

  /** AWS, which Collie asks itself: answered in its place, for these accounts. */
  async function awsStandIn(ctx, isLogin) {
    const aws = { begun: [], cancelled: [], codes: [], signedIn: new Set(), all: new Map() }
    const answer = (l) => ({ id: l.id, state: l.state, url: `https://device.sso.us-east-1.amazonaws.com/?for=${l.id}`, host: 'device.sso.us-east-1.amazonaws.com', userCode: isLogin(l.account) ? '' : 'ABCD-EFGH', reason: l.reason || '', detail: '' })
    aws.set = (what) => {
      const l = aws.all.get(aws.begun.at(-1))
      Object.assign(l, what)
      if (what.state === 'done') aws.signedIn.add(l.account)
    }
    await ctx.route('**/api/me/claude/accounts/*/aws-login', (r) => {
      const account = r.request().url().split('/').at(-2)
      const l = { id: `aws${aws.begun.length}`, account, state: isLogin(account) ? 'code' : 'link' }
      aws.all.set(l.id, l)
      aws.begun.push(l.id)
      return r.fulfill({ json: answer(l) })
    })
    await ctx.route('**/api/me/claude/aws-login/**', (r) => {
      const [, id, code] = /aws-login\/(\w+)(\/code)?$/.exec(r.request().url())
      const l = aws.all.get(id)
      if (r.request().method() === 'DELETE') return aws.cancelled.push(id), aws.all.delete(id), r.fulfill({ json: { ok: true } })
      if (!l) return r.fulfill({ status: 404, json: { error: 'not found' } })
      if (code) {
        const given = r.request().postDataJSON().code
        aws.codes.push(given)
        Object.assign(l, given.includes('good') ? { state: 'done', reason: '' } : { reason: 'code' })
        if (l.state === 'done') aws.signedIn.add(l.account)
      }
      return r.fulfill({ json: answer(l) })
    })
    await ctx.route('**/api/me/claude/accounts', async (r) => {
      if (r.request().method() !== 'GET') return r.fallback()
      const res = await r.fetch()
      const d = await res.json()
      for (const a of d.accounts) if (aws.signedIn.has(a.id)) Object.assign(a.sso, { status: 'signed-in', signedInAt: 1700000000000 })
      return r.fulfill({ json: d })
    })
    return aws
  }

  /** Settings → Agent accounts, on a server whose agents can be signed in,
   *  and every way to do so. signedIn: that they are already. */
  async function stage(browser, where, size, signedIn) {
    // (Short: a paddock's socket is in there, whose path has to be.)
    const own = where.slice(9, 11) + size[0]
    const st = agentsStandIn(path.join(work, `agents-${own}`))
    let ids, pd
    const srv = await server(own, bin, {
      names: ['alice', 'bob'], args: ['--podman', st.podman], projects: ['shop', 'client-web'],
      setup: async ({ api, project }) => {
        ids = { shop: (await project('alice', 'shop', 'container')).id, client: (await project('alice', 'client-web', 'container')).id }
        pd = (await api('alice', 'POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
        await api('alice', 'POST', `/api/projects/${ids.client}/paddock`, { to: pd, githubOwners: [] })
        for (const [name, how] of [['Work', sso], ['Console', login]]) await api('alice', 'POST', '/api/me/claude/accounts', bedrock(name, how))
        if (!signedIn) return
        await api('alice', 'POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Claude subscription' })
        await api('alice', 'PUT', '/api/me/codex/key', { key: 'sk-example' })
        await api('alice', 'PUT', '/api/me/antigravity/key', { key: 'AIza-example' })
      },
    })
    const api = (...a) => srv.api('alice', ...a)
    const consoleId = (await accounts(api)).find((a) => a.name === 'Console').id
    const p = await open(browser, srv, size, 'alice', {
      workers: false,
      init: () => {
        // (Whether the app is in front, as a test can say it.)
        window.__front = (yes) => {
          Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => (yes ? 'visible' : 'hidden') })
          document.dispatchEvent(new Event('visibilitychange'))
        }
      },
    })
    const { ctx, page, at, row, go, opened } = p
    const aws = await awsStandIn(ctx, (id) => id === consoleId)
    const errors = []
    page.on('pageerror', (e) => errors.push(String(e)))
    const heard = []
    page.on('console', (m) => heard.push(['the console', m.text()]))
    page.on('request', (r) => r.url().endsWith('/code') || heard.push(['a request', `${r.url()} ${r.postData() || ''}`]))
    const front = (yes) => page.evaluate((x) => window.__front(x), yes)
    const to = (hash) => page.evaluate((x) => (location.hash = x), hash)
    const kept = () => page.evaluate((k) => localStorage.getItem(k), KEPT)
    const paste = async (r, code) => {
      await r.locator('form.signin').locator('input, textarea').fill(code)
      await r.locator('form.signin button[type=submit]').click()
    }

    const claudeRow = () => row('Add another account')
    const kinds = [
      { what: 'Claude', row: claudeRow, begin: 'Sign in with Claude', step: 'Paste the code it shows here.', finish: (r) => paste(r, 'good-code-1'), done: 'Signed in — used by your agents from their next start', after: () => shows(row('Claude subscription')) },
      { what: 'a Claude account again', row: () => row('Claude subscription'), begin: 'Sign in again', step: 'Paste the code it shows here.', finish: (r) => paste(r, 'good-code-2'), done: 'Signed in — used by your agents from their next start' },
      { what: 'AWS SSO', row: () => row('Work'), begin: 'Sign in with AWS', again: 'Sign in again', step: 'ABCD-EFGH', finish: () => aws.set({ state: 'done' }), done: 'Signed in to AWS — your agents get credentials', after: async () => !(await row('Work').getByText('Sign-in needed').count()) },
      { what: 'AWS’s console sign-in', row: () => row('Console'), begin: 'Sign in with AWS', again: 'Sign in again', step: 'AWS then shows a code.', finish: (r) => paste(r, 'good-code-3'), done: 'Signed in to AWS — your agents get credentials' },
      { what: 'Codex', row: () => at('codex'), begin: 'Sign in with ChatGPT', step: 'WXYZ-12345', finish: () => st.codex(true), again: 'Sign in again with ChatGPT', done: 'Signed in as alice@example.com (ChatGPT Plus).', after: () => shows(at('codex').locator('.sr-btn').getByText('ChatGPT Plus')) },
      { what: 'Antigravity', row: () => at('antigravity'), begin: 'Sign in with Google', step: 'Google then shows a code.', finish: (r) => paste(r, 'good-code-4'), again: 'Sign in again with Google', done: 'Signed in. Your Antigravity agents use it', after: () => shows(at('antigravity').locator('.sr-btn').getByText('Google account')) },
    ]
    const begun = () => st.begun().length + aws.begun.length
    const signing = (r) => r.locator('.sr-btn').getByText('Signing in…')
    /** The one that is going on, as the browser keeps it. */
    const going = async () => JSON.parse(await kept())?.list.find((b) => !b.ended)
    await go(PAGE)
    /** Leaves, with nothing of the codes anywhere, nor an error. */
    const over = async () => {
      for (const [place, text] of [...(await whereKept(page)), ['the server’s log', srv.log()], ...heard]) for (const x of ['good-code', 'some-code', 'it-is-over', 'sk-ant-oat01-example']) if (text?.includes(x)) fail(where, `${place} has ${x}`)
      if (errors.length) fail(where, 'errors on the page: ' + errors.slice(0, 3).join(' | '))
      await ctx.close()
      console.log(`${where}: ${begun()} sign-ins`)
    }
    return { ...p, st, srv, ids, pd, api, aws, front, to, kept, going, paste, kinds, begun, signing, over }
  }

  /** Every way to sign in, begun and left in every way there is. */
  async function signIns(browser, size) {
    const where = `accounts-sign-ins, ${size}`
    const { page, at, go, opened, api, front, to, kept, kinds, begun, signing, over } = await stage(browser, where, size)
    for (const k of kinds) {
      const r = k.row()
      const step = r.locator('form.signin').getByText(k.step)
      const lost = async (when) => {
        if (!(await shows(step))) fail(where, `${k.what}: ${when}, the sign-in is gone`)
      }
      const before = begun()
      await opened(r)
      await r.getByRole('button', { name: k.begin, exact: true }).click()
      await lost('begun')
      if (!(await soon(() => page.evaluate(() => !!document.activeElement?.closest('.signin')), 2000))) fail(where, `${k.what}: begun, the keyboard isn’t on what is to be done`)
      const link = await r.locator('form.signin a').getAttribute('href')
      // What is kept in the browser of it: which one, for whom, until when.
      const [{ ...one }] = JSON.parse(await kept()).list
      if (Object.keys(one).sort().join() !== 'id,of,until,was,what') fail(where, `${k.what}: this is kept of it: ${JSON.stringify(one)}`)
      for (const [place, text] of await whereKept(page)) for (const x of [link, 'WXYZ-12345', 'ABCD-EFGH']) if (text.includes(x)) fail(where, `${k.what}: ${place} has ${x}`)
      // Its row closed.
      await r.locator('.sr-btn').click()
      if (!(await shows(signing(r)))) fail(where, `${k.what}: its row closed, it isn’t said that one is signing in`)
      await opened(r)
      await lost('its row closed and opened')
      // Another topic, the list of them, and another screen.
      await to('#/settings/look')
      await at('theme').waitFor()
      await to(PAGE)
      await lost('another topic opened')
      await to('#/settings')
      if (!(await shows(inList(page, 'accounts').getByText('Signing in…')))) fail(where, `${k.what}: the list of topics doesn’t say that one is signing in`)
      await to('#/schedules')
      await page.locator('.set-page').waitFor({ state: 'detached' })
      await to(PAGE)
      await lost('another screen opened')
      // The browser loads Collie again.
      await go(PAGE)
      await lost('loaded again')
      if ((await r.locator('form.signin a').getAttribute('href')) !== link) fail(where, `${k.what}: loaded again, it is another sign-in`)
      // The maker's page in front, and back: on a phone, in another browser. Nothing is asked meanwhile.
      await front(false)
      await sleep(300)
      let asks = 0
      const count = (q) => /login\/\w+$/.test(q.url()) && asks++
      page.on('request', count)
      if (['AWS SSO', 'Codex'].includes(k.what)) {
        await k.finish(r)
        await sleep(2000)
        if (asks) fail(where, `${k.what}: Collie isn’t in front, and asks how the sign-in stands`)
        await front(true)
      } else {
        await sleep(300)
        await front(true)
        await lost('back from the maker’s page')
        await k.finish(r)
      }
      page.off('request', count)
      if (!(await shows(page.locator('.set-main').getByText(k.done)))) fail(where, `${k.what}: done, the page doesn’t say so`)
      if (await page.locator('.toast').count()) fail(where, `${k.what}: done, it is said twice`)
      if (k.after && !(await k.after())) fail(where, `${k.what}: done, its row doesn’t say so`)
      if (await signing(r).count()) fail(where, `${k.what}: done, it still says that one is signing in`)
      if (await kept()) fail(where, `${k.what}: done, it is still kept that one is signing in`)
      if (begun() !== before + 1) fail(where, `${k.what}: ${begun() - before} sign-ins were begun`)
    }
    if ((await accounts(api)).filter((a) => a.kind === 'subscription').length !== 1) fail(where, 'signing in to an account again makes another one')
    await over()
  }

  /** Begins one, whether or not there was one before. */
  const again = async (where, k) => {
    const button = k.row().getByRole('button', { name: new RegExp(`^(${k.begin}|${k.again})$`) })
    if (!(await button.count())) await k.row().locator('.sr-btn').click()
    await button.click()
    if (!(await shows(k.row().locator('form.signin').getByText(k.step)))) fail(where, `${k.what}: it can’t be begun again`)
  }

  /** Sign-ins that come to nothing, or end while Collie is away. */
  async function ended(browser, size) {
    const where = `accounts-ended, ${size}`
    const { page, at, row, go, st, api, aws, front, to, going, paste, kinds, over } = await stage(browser, where, size, true)
    const [claude, claudeAgain, work_, console_, codex, antigravity] = kinds
    const nothing = async (k, text) => {
      if (!(await shows(k.row().getByText(text).first()))) fail(where, `${k.what}: it isn’t said: ${text}`)
      if (!(await k.row().locator('.sr-btn').getByText('Not finished').count())) fail(where, `${k.what}: ended, its row doesn’t say so`)
    }
    // (A code that isn't one: Claude Code goes on waiting, AWS says so; both take another one.)
    await again(where, claude)
    await paste(claude.row(), 'some-code')
    if (!(await shows(claude.row().getByText('Checking the code… If nothing comes of it')))) fail(where, 'a wrong code for Claude: it isn’t said what to do')
    await paste(claude.row(), 'it-is-over')
    await nothing(claude, 'Sign-in ended without a token.')
    await again(where, claudeAgain)
    await paste(claudeAgain.row(), 'it-is-over')
    await nothing(claudeAgain, 'Sign-in ended without a token.')
    await again(where, console_)
    await paste(console_.row(), 'some-code')
    if (!(await shows(console_.row().getByText('That isn’t the code from AWS’s page.')))) fail(where, 'a wrong code for AWS: it isn’t said')
    aws.set({ state: 'error', reason: 'other' })
    await nothing(console_, 'That code is from another sign-in.')
    await again(where, work_)
    aws.set({ state: 'error', reason: 'denied' })
    await nothing(work_, 'The request was denied on the AWS page.')
    await again(where, codex)
    st.codex(false)
    await nothing(codex, 'The sign-in didn’t go through.')
    if (!(await at('codex').getByRole('button', { name: 'Sign out of Codex' }).count())) fail(where, 'a sign-in that failed takes the one before away')
    await again(where, antigravity)
    await paste(antigravity.row(), 'some-code')
    await nothing(antigravity, 'Google didn’t take the code.')
    await to('#/settings')
    if (await inList(page, 'accounts').getByText('Signing in…').count()) fail(where, 'all ended, the list still says that one is signing in')
    await go(PAGE)
    await nothing(codex, 'The sign-in didn’t go through.')

    // -- the server no longer has it: over for a while, or Collie restarted
    const LOGIN = /\/api\/me\/(claude|codex|antigravity)\/login\/\w+$/
    const forgotten = (r) => (r.request().method() === 'GET' ? r.fulfill({ status: 404, json: { error: 'not found' } }) : r.fallback())
    for (const [k, text, finish] of [[claude, 'The sign-in expired before you finished.', 'good-code-5'], [codex, 'The code expired before you finished.'], [antigravity, 'The sign-in expired before you finished.', 'good-code-6']]) {
      await again(where, k)
      await page.route(LOGIN, forgotten)
      await nothing(k, text)
      await page.unroute(LOGIN)
      // Done while Collie was away: then that is said, not that it ended.
      await again(where, k)
      const { id } = await going()
      await page.route(LOGIN, forgotten)
      await front(false)
      if (finish) await api('POST', `/api/me/${k.what.toLowerCase()}/login/${id}/code`, { code: finish })
      else st.codex(true)
      await soon(async () => (await api('GET', `/api/me/${k.what.toLowerCase()}/login/${id}`)).state === 'done')
      await front(true)
      if (!(await shows(page.locator('.set-main').getByText(k.done.replace(/ as .*/, '')).first()))) fail(where, `${k.what}: done while Collie was away, it isn’t said`)
      if (await k.row().getByText('Not finished').count()) fail(where, `${k.what}: done while Collie was away, it is said that it isn’t finished`)
      await page.unroute(LOGIN)
    }
    if ((await accounts(api)).filter((a) => a.kind === 'subscription').length !== 2) fail(where, 'one signed in while Collie was away isn’t there')

    await over()
  }

  /** Cancelled; done elsewhere than where it was begun; and by somebody else. */
  async function elsewhere(browser, size) {
    const where = `accounts-elsewhere, ${size}`
    const { ctx, page, row, go, st, srv, ids, pd, api, to, kept, going, paste, kinds, begun, over } = await stage(browser, where, size, true)
    const [claude, , work_, , codex, antigravity] = kinds

    // -- Cancel ends it, on the server too
    for (const k of [claude, work_, codex, antigravity]) {
      await again(where, k)
      const { id } = await going()
      const gone = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().endsWith('/' + id))
      await k.row().locator('form.signin').getByRole('button', { name: 'Cancel' }).click()
      await gone.catch(() => fail(where, `${k.what}: Cancel doesn’t end it on the server`))
      if (!(await shows(k.row().getByRole('button', { name: new RegExp(`^(${k.begin}|${k.again})$`) })))) fail(where, `${k.what}: cancelled, it can’t be begun again`)
      if (await k.row().locator('.sr-btn').getByText(/Signing in…|Not finished/).count()) fail(where, `${k.what}: cancelled, its row still speaks of it`)
      if (k !== work_ && !(await soon(async () => !(await api('GET', `/api/me/${k.what.toLowerCase()}/login/${id}`).then(() => true, () => false))))) fail(where, `${k.what}: cancelled, the server still has it`)
    }
    if (await going()) fail(where, 'all cancelled, it is still kept that one is signing in')

    // -- several at a time; done on another screen, or in another window of Collie's
    await again(where, codex)
    await again(where, claude)
    const other = await ctx.newPage()
    await other.goto(srv.base + '/' + PAGE)
    const there = other.locator('.set-main .sr', { hasText: 'Add another account' })
    if (!(await shows(there.getByText(claude.step))) || !(await shows(other.locator('[data-at=codex]').getByText('WXYZ-12345')))) fail(where, 'another window of Collie’s doesn’t have the sign-ins')
    await to('#/schedules')
    await page.locator('.set-page').waitFor({ state: 'detached' })
    st.codex(true)
    if (!(await shows(page.locator('.toast').getByText('Signed in as alice@example.com')))) fail(where, 'done, another screen doesn’t say so')
    await paste(there, 'good-code-7')
    if (!(await shows(other.locator('.set-main').getByText(claude.done)))) fail(where, 'done in another window, that one doesn’t say so')
    await other.close()
    await to(PAGE)
    await claude.row().waitFor()
    if (!(await soon(async () => !(await going())))) fail(where, 'done in another window, it is still kept that one is signing in')
    if ((await accounts(api)).filter((a) => a.kind === 'subscription').length !== 2) fail(where, 'done in another window, the account isn’t there')

    // -- begun on a paddock's page: it goes on in the window before a message there
    const paddock = page.locator('.main [data-at="codex"]')
    const dialog = page.getByRole('dialog')
    await go(`#/settings/paddocks/${pd}?at=codex`)
    await paddock.getByRole('button', { name: 'Sign in with ChatGPT' }).click()
    if (!(await shows(paddock.getByText('WXYZ-12345')))) fail(where, 'a paddock’s page doesn’t show the code')
    const n = begun()
    await go(PAGE)
    const inPaddock = page.locator(`.set-main a[href="#/settings/paddocks/${pd}?at=codex"]`)
    if (!(await shows(inPaddock.getByText('Signing in…')))) fail(where, 'the paddock’s row doesn’t say that one is signing in')
    await go(`#/new?project=${ids.client}`)
    await page.locator('.adv-title').click()
    await page.locator('.agent-opt.codex').click()
    const more = page.locator('.need-account').getByRole('button', { name: 'Go on signing in' })
    await more.click()
    if (!(await shows(dialog.getByText('WXYZ-12345')))) fail(where, `the window before a message doesn’t show the code: ${await dialog.allInnerTexts()}`)
    await dialog.getByRole('button', { name: 'Close' }).first().click()
    await more.click()
    if (!(await shows(dialog.getByText('WXYZ-12345')))) fail(where, 'the window opened again has lost the code')
    st.codex(true)
    await page.locator('.need-account').waitFor({ state: 'detached' }).catch(() => fail(where, 'done, a message still can’t be sent'))
    if (begun() !== n) fail(where, 'going on begins another sign-in')
    await go(`#/settings/paddocks/${pd}?at=codex`)
    if (!(await shows(paddock.locator('.sr-btn').getByText('ChatGPT Plus')))) fail(where, 'done, the paddock’s page doesn’t have it')

    // -- somebody else gets nothing of it all
    await go(PAGE)
    await again(where, codex)
    const { id } = await going()
    if (await srv.api('bob', 'GET', `/api/me/codex/login/${id}`).then(() => true, () => false)) fail(where, 'somebody else gets one’s sign-in from the server')
    if (size === 'phone') {
      // Somebody else signs in, in this browser.
      await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.bob, url: srv.base }])
      await go(PAGE)
      await row('Add a Claude account').waitFor()
      if (await page.locator('.set-main').getByText(/Signing in…|WXYZ|alice@|Work|Console/).count()) fail(where, 'somebody else sees one’s sign-in or accounts')
      if (await kept()) fail(where, 'somebody else signed in, one’s sign-in is still kept')
    } else {
      // Signing out ends them, and doesn't wait for an answer that never comes.
      await page.route((u) => u.pathname.endsWith('/' + id), (r) => (r.request().method() === 'DELETE' ? undefined : r.continue()))
      const out = page.waitForRequest((r) => r.method() === 'DELETE' && r.url().endsWith('/' + id))
      await page.locator('.acct-trigger').click()
      await page.getByRole('menuitem', { name: 'Sign out' }).click()
      await out.catch(() => fail(where, 'signing out doesn’t end the sign-in on the server'))
      await page.waitForFunction(() => !document.querySelector('.main') && document.body.innerText.trim(), null, { timeout: 6000 }).catch(() => fail(where, 'signing out waits for the server to end the sign-in'))
      if (!(await soon(() => page.evaluate((k) => !localStorage.getItem(k), KEPT).catch(() => false)))) fail(where, 'signed out, it is still kept that one is signing in')
    }
    await over()
  }

  /** The dialogs a key is typed into: from which button, and into which fields. */
  const add = (label) => async (p) => {
    const r = p.page.locator('.set-main .sr', { has: p.page.locator('.sr-name', { hasText: /^Add (another|a Claude) account$/ }) })
    await p.opened(r)
    await r.getByRole('button', { name: label, exact: true }).click()
  }
  const inRow = (at, label) => async (p) => {
    await p.opened(p.at(at))
    await p.at(at).getByRole('button', { name: label, exact: true }).click()
  }
  /** A field by what is written over it, or its name. (A label has its hint in it, too.) */
  const fieldOf = (d, label) => d.locator('label.field', { has: d.page().locator('.field-l', { hasText: new RegExp(`^${label}$`) }) }).locator('input').or(d.locator(`:is(input, textarea)[aria-label="${label}"]`)).first()
  const tab = (name) => (p) => p.page.getByRole('dialog').getByText(name, { exact: true }).first().click()
  const typed = [
    { what: 'an Anthropic API key', from: add('Use an API key'), into: { ANTHROPIC_API_KEY: 'sk-ant-api03-' } },
    { what: 'a Bedrock API key', from: add('Use Amazon Bedrock'), then: tab('Bedrock API key'), into: { 'Bedrock API key': 'ABSK' } },
    { what: 'AWS access keys', from: add('Use Amazon Bedrock'), then: tab('Access keys'), into: { AWS_SECRET_ACCESS_KEY: '', AWS_SESSION_TOKEN: '' } },
    // (Its owner gets these back, to change them, as before.)
    { what: 'other variables', from: add('Use other variables'), into: { 'Environment variables': 'ANTHROPIC_AUTH_TOKEN=' }, back: true },
    { what: 'a Claude token', from: add('Paste a token'), into: { Token: 'sk-ant-oat01-' } },
    { what: 'an OpenAI API key', from: inRow('codex', 'Use an API key'), into: { 'OpenAI API key': 'sk-' } },
    { what: 'a Gemini API key', from: inRow('antigravity', 'Use an API key'), into: { 'Gemini API key': 'AIza' } },
    { what: 'a key for OpenCode', from: async (p) => {
      const r = p.page.locator('[data-at="opencode"] .sr', { has: p.page.locator('.sr-name', { hasText: /^Add (a|another) provider$/ }) })
      await p.opened(r)
      await r.getByRole('button', { name: 'Add an API key' }).click()
    }, into: { 'API key': 'sk-or-' } },
  ]

  /** A key that is typed: it is in its field, and nowhere else. */
  async function keys(browser, size) {
    const where = `accounts-keys, ${size}`
    const srv = await server(`acc-keys-${size}`, bin, { names: ['alice', 'bob'], args: ['--podman', podman], projects: ['shop'], setup: ({ project }) => project('alice', 'shop', 'container') })
    const p = await open(browser, srv, size, 'alice', { init: socks })
    const { ctx, page, go, opened, row } = p
    const heard = []
    const errors = []
    page.on('pageerror', (e) => errors.push(String(e)))
    page.on('console', (m) => heard.push(['the console', m.text()]))
    page.on('response', async (r) => r.url().includes('/api/') && heard.push([`an answer (${new URL(r.url()).pathname})`, await r.text().catch(() => '')]))
    const saves = /\/api\/me\/(claude\/(accounts|token)|(codex|antigravity|opencode)\/key)$/
    page.on('request', (r) => heard.push(['a request', `${r.url()} ${saves.test(r.url()) ? '' : r.postData() || ''}`]))
    let n = 0
    const nowhere = async (when, x, f, back) => {
      for (const [place, text] of [...(await whereKept(page)), ['the server’s log', srv.log()], ...heard]) if (text?.includes(x) && !(back && /claude\/accounts/.test(place))) fail(where, `${f.what}: ${when}, ${place} has it`)
    }
    const onPage = (x) => page.evaluate((x) => document.documentElement.outerHTML.includes(x) || [...document.querySelectorAll('input, textarea')].some((e) => e.value.includes(x)), x)
    const dialog = page.getByRole('dialog')
    const field = (label) => fieldOf(dialog, label)
    /** Types one into each of its fields: what is looked for later. */
    const type = async (f) => {
      const x = `typed-example-${String(n++).padStart(8, '0')}`
      await f.from(p)
      await f.then?.(p)
      for (const [label, head] of Object.entries(f.into)) {
        if (await field(label).inputValue()) fail(where, `${f.what}: ${label} isn’t empty at first`)
        const how = await field(label).evaluate((e) => [e.type, e.autocomplete].join())
        if (!['password,off', 'textarea,off'].includes(how)) fail(where, `${f.what}: ${label} is shown, or the browser may keep it (${how})`)
        await field(label).fill(head + x)
      }
      return x
    }
    await go(PAGE)
    for (const f of typed) {
      let x = await type(f)
      await nowhere('typed', x, f)
      await dialog.getByRole('button', { name: 'Cancel' }).click()
      if (await onPage(x)) fail(where, `${f.what}: the dialog closed, the page still has it`)
      if (await page.locator('.sr-unsaved').count()) fail(where, `${f.what}: the dialog closed, something is said to be unsaved`)
      await f.from(p)
      await f.then?.(p)
      for (const label of Object.keys(f.into)) if (await field(label).inputValue()) fail(where, `${f.what}: opened again, the dialog still has it`)
      await dialog.getByRole('button', { name: 'Cancel' }).click()
      // The screen left, and Back.
      x = await type(f)
      await page.evaluate(() => (location.hash = '#/schedules'))
      await page.locator('.set-page').waitFor({ state: 'detached' })
      if (await onPage(x)) fail(where, `${f.what}: the screen left, the page still has it`)
      await page.goBack()
      await p.at('claude').waitFor()
      if ((await onPage(x)) || (await dialog.count())) fail(where, `${f.what}: Back brings it back`)
      await nowhere('the screen left', x, f)
      // Saved.
      x = await type(f)
      if (f.what === 'AWS access keys') await field('AWS_ACCESS_KEY_ID').fill('AKIAEXAMPLE')
      await dialog.getByRole('button', { name: 'Save' }).click()
      if (!(await shows(page.locator('.toast').getByText(/^Saved/).last()))) fail(where, `${f.what}: it isn’t saved`)
      await dialog.waitFor({ state: 'detached' })
      await sleep(200)
      if (await onPage(x)) fail(where, `${f.what}: saved, the page still has it`)
      await nowhere('saved', x, f, f.back)
    }
    // Changed later: what is saved isn't in the field.
    await opened(row('API key'))
    await row('API key').getByRole('button', { name: 'Edit' }).click()
    if ((await field('ANTHROPIC_API_KEY').inputValue()) || !/leave empty to keep/.test(await field('ANTHROPIC_API_KEY').getAttribute('placeholder'))) fail(where, 'a saved key is in its field again, or it isn’t said that it is kept')
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    // Somebody else signs in, in another tab, with one typed.
    let as = 'alice'
    for (const f of [typed[0], ...typed.slice(5)]) {
      const x = await type(f)
      as = as === 'alice' ? 'bob' : 'alice'
      await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[as], url: srv.base }])
      await page.evaluate(() => window.__socks.splice(0).forEach((s) => s.close()))
      if (!(await soon(async () => !(await dialog.count()), 15_000))) fail(where, `${f.what}: somebody else signed in, and the dialog is still there`)
      if (await onPage(x)) fail(where, `${f.what}: somebody else signed in, and the page has it`)
      await nowhere('somebody else having signed in', x, f)
      if (as === 'bob' && !(await soon(async () => !(await row('API key').count())))) fail(where, 'somebody else signed in, and the page has the accounts of the one before')
      await go(PAGE)
      await p.at('codex').waitFor()
    }
    // Signed out with one typed.
    const x = await type(typed[0])
    await page.evaluate(() => (location.hash = '#/more'))
    await dialog.waitFor({ state: 'detached' })
    const out = page.waitForEvent('dialog', { timeout: 1500 }).then(async (d) => (await d.accept(), d.message()), () => '')
    if (size === 'phone') await page.locator('.more-foot .danger').click()
    else {
      await page.locator('.acct-trigger').click()
      await page.getByRole('menuitem', { name: 'Sign out' }).click()
    }
    if (await out) fail(where, `signing out asks about the key: ${await out}`)
    await page.waitForFunction(() => !document.querySelector('.main') && document.body.innerText.trim())
    if (await onPage(x)) fail(where, 'signed out, the page has the key')
    await nowhere('signed out', x, typed[0])
    if (errors.length) fail(where, 'errors on the page: ' + errors.slice(0, 3).join(' | '))
    await ctx.close()
    console.log(`${where}: ${typed.length} dialogs`)
  }

  /** What is asked first: a question, or a passkey check of the last 15
   *  minutes, as the server wants it. */
  async function asks(browser, size, part) {
    const where = `accounts-asks-${part}, ${size}`
    const st = agentsStandIn(path.join(work, `agents-asks-${part}-${size}`))
    const srv = await server(`as${part}${size[0]}`, bin, {
      names: ['alice'], args: ['--podman', st.podman], projects: ['shop', 'client-web'], passkeys: true, signIns: oldSignIns('alice'),
      setup: async ({ project }) => (await project('alice', 'shop', 'container'), await project('alice', 'client-web', 'container')),
    })
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const api = (...a) => srv.api('alice sets', ...a)
    const ids = Object.fromEntries((await api('GET', '/api/state')).projects.filter((x) => !x.home).map((x) => [x.name, x.id]))
    const pd = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    await api('POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd, githubOwners: [] })
    const mine = () => api('GET', '/api/me/claude/accounts')
    const names = async () => (await accounts(api)).map((a) => a.name).join()
    const named = async (name) => (await accounts(api)).find((a) => a.name === name)
    /** As it is before each: a plan, used by default; a key; Bedrock, chosen
     *  for the paddock and for shop; and every other agent signed in. */
    const before = async () => {
      if ((await names()) !== 'Personal,Key,Work') {
        for (const a of await accounts(api)) await api('DELETE', `/api/me/claude/accounts/${a.id}`)
        await api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Personal' })
        await api('POST', '/api/me/claude/accounts', { name: 'Key', kind: 'apikey', values: { ANTHROPIC_API_KEY: 'sk-ant-api03-example' } })
        await api('POST', '/api/me/claude/accounts', bedrock('Work', sso))
      }
      const [personal, , bed] = await accounts(api)
      await api('PUT', '/api/me/claude/default', { id: personal.id })
      await api('PUT', `/api/me/claude/projects/${ids.shop}`, { id: bed.id })
      await api('PUT', `/api/me/claude/paddocks/${pd}`, { id: bed.id })
      for (const at of ['/api/me', `/api/paddocks/${pd}`]) {
        await api('PUT', `${at}/codex/key`, { key: 'sk-example' })
        await api('PUT', `${at}/antigravity/key`, { key: 'AIza-example' })
        await api('DELETE', `${at}/opencode/provider?id=anthropic`)
        await api('PUT', `${at}/opencode/key`, { provider: 'openrouter', key: 'sk-or-example', fields: {} })
      }
    }
    const page = `#/settings/paddocks/${pd}`
    const inDialog = async (p, fields) => {
      const d = p.page.getByRole('dialog')
      for (const [label, x] of Object.entries(fields)) await fieldOf(d, label).fill(x)
      await d.getByRole('button', { name: 'Save' }).click()
    }
    const inAccount = (name, label) => async (p) => (await p.opened(p.row(name)), await p.row(name).getByRole('button', { name: label, exact: true }).click())
    const signing = (p) => p.page.locator('form.signin').count()
    const saved = (p) => p.page.locator('.toast').getByText(/^Saved/).count()
    const signedOut = (at, agent) => async () => !(await api('GET', `${at}/${agent}`)).login
    const providers = (at) => async () => (await api('GET', `${at}/opencode`)).providers.length
    const button = (at, label) => (p) => p.at(at).getByRole('button', { name: label, exact: true }).click()
    // passkey: how many minutes old the last check may be (0: none is needed). says: the question before.
    const all = {
      claude: [
        { what: 'signing in with Claude', passkey: 15, on: PAGE, run: add('Sign in with Claude'), now: signing },
        { what: 'signing in to a Claude account again', passkey: 15, on: PAGE, run: inAccount('Personal', 'Sign in again'), now: signing },
        { what: 'a pasted token', passkey: 15, on: PAGE, run: async (p) => (await add('Paste a token')(p), await inDialog(p, { Token: 'sk-ant-oat01-another' })), now: names },
        { what: 'an account with a key', passkey: 15, on: PAGE, run: async (p) => (await add('Use an API key')(p), await inDialog(p, { ANTHROPIC_API_KEY: 'sk-ant-api03-another' })), now: names },
        { what: 'another key for an account', passkey: 15, on: PAGE, run: async (p) => (await inAccount('Key', 'Edit')(p), await inDialog(p, { ANTHROPIC_API_KEY: 'sk-ant-api03-another' })), now: saved },
        { what: 'another name for an account', passkey: 15, on: PAGE, run: async (p) => (await inAccount('Key', 'Edit')(p), await p.page.getByRole('dialog').locator('input').first().fill('Key 2'), await inDialog(p, {})), now: names },
        { what: 'another name for a plan', passkey: 15, on: PAGE, run: async (p) => (await inAccount('Personal', 'Edit')(p), await p.page.getByRole('dialog').locator('input').first().fill('Plan'), await inDialog(p, {})), now: names },
        { what: 'signing in to AWS', passkey: 0, on: PAGE, run: async (p) => (await awsStandIn(p.ctx, () => false), await inAccount('Work', 'Sign in with AWS')(p)), now: signing },
        { what: 'deleting the default account', passkey: 0, says: 'Delete account “Personal”?\n\nYour default becomes Key.', on: PAGE, run: inAccount('Personal', 'Delete'), now: names },
        { what: 'deleting an account chosen somewhere', passkey: 0, says: 'Delete account “Work”?\n\nYou chose it for: the paddock Client A. Claude Code won’t start there until you choose another account: it doesn’t go on with one by itself.\n\nThese projects go back to your default account: shop.', on: PAGE, run: inAccount('Work', 'Delete'), now: names },
      ],
      choices: [
        { what: 'another default', passkey: 0, on: PAGE, run: async (p) => p.at('claude-default').locator('select').selectOption({ label: 'Key' }), now: async () => (await mine()).default },
        { what: 'a project’s choice', passkey: 0, on: `#/p/${ids.shop}/settings?at=claude`, run: async (p) => p.at('claude').locator('select').selectOption((await named('Key')).id), now: async () => (await mine()).projects[ids.shop] },
        { what: 'no choice for a project', passkey: 0, on: `#/p/${ids.shop}/settings?at=claude`, run: async (p) => p.at('claude').locator('select').selectOption(''), now: async () => (await mine()).projects[ids.shop] || '' },
        { what: 'a paddock’s choice', passkey: 0, on: page + '?at=claude', run: async (p) => p.at('claude').locator('select').selectOption((await named('Key')).id), now: async () => (await mine()).paddocks[pd] },
        { what: 'going on after a usage limit', passkey: 0, on: PAGE + '?at=auto-continue', run: (p) => p.at('auto-continue').click(), now: async () => !!(await api('GET', '/api/state')).prefs?.autoContinue },
        { what: 'signing out of Codex', passkey: 0, says: 'Sign Codex out of all of your projects?', on: PAGE, run: inRow('codex', 'Sign out of Codex'), now: signedOut('/api/me', 'codex') },
        { what: 'signing out of Antigravity', passkey: 0, says: 'Sign Antigravity out of all of your projects?', on: PAGE, run: inRow('antigravity', 'Sign out of Antigravity'), now: signedOut('/api/me', 'antigravity') },
        { what: 'removing a provider', passkey: 0, says: 'Remove OpenRouter from OpenCode in all of your projects?', on: PAGE, run: inAccount('OpenRouter', 'Remove'), now: providers('/api/me') },
        { what: 'signing out of Codex in a paddock', passkey: 0, says: 'Sign Codex out of this paddock?', on: page + '?at=codex', run: button('codex', 'Sign out of Codex'), now: signedOut(`/api/paddocks/${pd}`, 'codex') },
        { what: 'signing out of Antigravity in a paddock', passkey: 0, says: 'Sign Antigravity out of this paddock?', on: page + '?at=antigravity', run: button('antigravity', 'Sign out of Antigravity'), now: signedOut(`/api/paddocks/${pd}`, 'antigravity') },
        { what: 'removing a provider in a paddock', passkey: 0, says: 'Remove OpenRouter from OpenCode in this paddock?', on: page + '?at=opencode', run: async (p) => {
          const r = p.at('opencode').locator('.sb-rows .sr', { hasText: 'OpenRouter' })
          await p.opened(r)
          await r.getByRole('button', { name: 'Remove', exact: true }).click()
        }, now: providers(`/api/paddocks/${pd}`) },
      ],
      others: [
        { what: 'signing in to Codex', passkey: 15, on: PAGE, run: inRow('codex', 'Sign in again with ChatGPT'), now: signing },
        { what: 'a key for Codex', passkey: 15, on: PAGE, run: async (p) => (await inRow('codex', 'Use an API key')(p), await inDialog(p, { 'OpenAI API key': 'sk-another' })), now: saved },
        { what: 'signing in to Antigravity', passkey: 15, on: PAGE, run: inRow('antigravity', 'Sign in again with Google'), now: signing },
        { what: 'a key for Antigravity', passkey: 15, on: PAGE, run: async (p) => (await inRow('antigravity', 'Use an API key')(p), await inDialog(p, { 'Gemini API key': 'AIza-another' })), now: saved },
        { what: 'a key for OpenCode', passkey: 15, on: PAGE, run: async (p) => (await typed.at(-1).from(p), await inDialog(p, { 'API key': 'sk-ant-api03-another' })), now: providers('/api/me') },
        { what: 'another key for OpenCode', passkey: 15, on: PAGE, run: async (p) => (await inAccount('OpenRouter', 'Replace the key')(p), await inDialog(p, { 'API key': 'sk-or-another' })), now: saved },
        { what: 'signing in to Codex in a paddock', passkey: 15, on: page + '?at=codex', run: button('codex', 'Sign in again with ChatGPT'), now: signing },
        { what: 'a key for Codex in a paddock', passkey: 15, on: page + '?at=codex', run: async (p) => (await button('codex', 'Use an API key')(p), await inDialog(p, { 'OpenAI API key': 'sk-another' })), now: saved },
        { what: 'signing in to Antigravity in a paddock', passkey: 15, on: page + '?at=antigravity', run: button('antigravity', 'Sign in again with Google'), now: signing },
        { what: 'a key for Antigravity in a paddock', passkey: 15, on: page + '?at=antigravity', run: async (p) => (await button('antigravity', 'Use an API key')(p), await inDialog(p, { 'Gemini API key': 'AIza-another' })), now: saved },
      ],
    }[part]
    const done = await asking({ where, browser, srv, size, base, who: 'alice', all, before })
    console.log(`${where}: ${done} changes`)
  }

  /** Which account is used where; that opening the page asks for no more than
   *  that; and that nobody gets anything of somebody else's. */
  async function used(browser, size) {
    const where = `accounts-used, ${size}`
    const st = agentsStandIn(path.join(work, `agents-used-${size}`))
    const ids = {}
    let pd
    const srv = await server(`us${size[0]}`, bin, {
      names: ['alice', 'bob', 'carol'], args: ['--podman', st.podman], projects: ['shop', 'site', 'notes', 'client-web', 'acme-app'],
      setup: async ({ api, project }) => {
        const g = await api('alice', 'POST', '/api/groups', { name: 'acme' })
        await api('alice', 'POST', `/api/groups/${g.id}/members`, { user: 'bob', role: 'member' })
        for (const x of ['shop', 'notes', 'client-web']) ids[x] = (await project('alice', x, 'container')).id
        ids.site = (await project('alice', 'site', 'host')).id
        ids['acme-app'] = (await project('alice', 'acme-app', 'container', { group: g.id })).id
        pd = (await api('alice', 'POST', '/api/paddocks', { name: 'Client A', group: g.id, netAllow: [] })).id
        const own = (await api('alice', 'POST', '/api/paddocks', { name: 'Own', group: '', netAllow: [] })).id
        await api('alice', 'POST', `/api/projects/${ids['client-web']}/paddock`, { to: own, githubOwners: [] })
        const id = {}
        for (const [name, token] of [['Alice plan', 'one'], ['Alice work', 'two']]) id[name] = (await api('alice', 'POST', '/api/me/claude/token', { token: 'sk-ant-oat01-' + token, name, new: true })).id
        for (const a of (await api('alice', 'GET', '/api/me/claude/accounts')).accounts) id[a.name] = a.id
        await api('alice', 'PUT', '/api/me/claude/default', { id: id['Alice plan'] })
        ids.work = id['Alice work']
        for (const at of [`projects/${ids.shop}`, `projects/${ids['acme-app']}`, `paddocks/${own}`]) await api('alice', 'PUT', '/api/me/claude/' + at, { id: id['Alice work'] })
        await api('alice', 'PUT', `/api/paddocks/${pd}/env`, { env: 'ANTHROPIC_API_KEY=hush' })
        await api('alice', 'PUT', '/api/me/codex/key', { key: 'sk-hush' })
        await api('alice', 'PUT', `/api/paddocks/${pd}/antigravity/key`, { key: 'AIza-hush' })
      },
    })
    const errors = []
    /** The page of one of them, with what it asked for and got. */
    const see = async (who) => {
      const p = await open(browser, srv, size, who)
      const asked = []
      const got = []
      p.page.on('pageerror', (e) => errors.push(String(e)))
      p.page.on('request', (r) => /\/api\//.test(r.url()) && asked.push(`${r.method()} ${new URL(r.url()).pathname}`))
      p.page.on('response', async (r) => /\/api\//.test(r.url()) && got.push([new URL(r.url()).pathname, await r.text().catch(() => '')]))
      await p.go('#/settings')
      await inList(p.page, 'accounts').waitFor()
      await sleep(500)
      const before = asked.splice(0)
      await p.page.evaluate((x) => (location.hash = x), PAGE)
      await p.at('claude').waitFor()
      await sleep(700)
      const says = async (r, ...wanted) => {
        const text = (await r.innerText().catch(() => 'nothing')).replace(/\s+/g, ' ')
        for (const x of wanted) if (!text.includes(x)) fail(where, `${who}: “${x}” isn’t in: ${text}`)
      }
      return { ...p, asked, got, before, says }
    }
    const a = await see('alice')
    const calls = a.asked.map((x) => x.replace(/^GET /, ''))
    const may = ['/api/me/claude/accounts', '/api/me/claude/used', '/api/me/opencode', '/api/opencode/providers', '/api/me']
    const more = calls.filter((x) => !may.includes(x))
    if (more.length) fail(where, `opening the page asks for ${more.join(', ')}`)
    if (new Set(calls).size !== calls.length) fail(where, `opening the page asks more than once: ${calls.join(', ')}`)
    if (a.before.some((x) => /claude|codex|antigravity|opencode|usage/.test(x))) fail(where, `opening the list of topics asks for ${a.before.join(', ')}`)
    if (st.begun().length) fail(where, 'opening the page starts an agent')
    const select = a.at('claude-default').locator('select')
    const chosen = () => select.evaluate((e) => e.selectedOptions[0].textContent)
    if ((await chosen()) !== 'Alice plan') fail(where, `the default is ${await chosen()}`)
    await a.says(a.row('Alice plan'), 'Used by default')
    if (await a.row('Alice work').getByText('Used by default').count()) fail(where, 'an account that isn’t the default says that it is used by default')
    await a.says(a.row('Own').first(), 'Alice work', 'Chosen for the paddock’s projects')
    await a.says(a.row('Client A').first(), 'A variable’s key', 'Your variables for the paddock have one, which is used instead of an account')
    await a.says(a.row('shop'), 'Alice work', 'This project only')
    await a.says(a.row('acme-app'), 'Alice work', 'This project only')
    // (An account is used in a project on the server itself, too.)
    for (const x of ['notes', 'client-web', 'site']) if (await a.row(x).count()) fail(where, `${x} has nothing of its own, and is listed`)
    await a.says(a.at('codex'), 'OpenAI API key')
    // (Its paddocks: for Claude Code, Codex, Antigravity and OpenCode.)
    await a.says(a.row('Client A').nth(1), 'not signed in')
    await a.says(a.row('Client A').nth(2), 'Gemini API key')
    // Another default.
    await select.selectOption({ label: 'Alice work' })
    if (!(await soon(async () => (await srv.api('alice', 'GET', '/api/me/claude/accounts')).default === ids.work))) fail(where, 'another default can’t be chosen')
    await a.says(a.row('Client A').first(), 'A variable’s key')
    await select.selectOption({ label: 'Alice plan' })
    await soon(async () => (await srv.api('alice', 'GET', '/api/me/claude/accounts')).default !== ids.work)
    // A key of one's own is used everywhere instead: it is said so, with the account chosen.
    await srv.api('alice', 'PUT', '/api/me/env', { env: 'ANTHROPIC_API_KEY=hush' })
    if (!(await shows(a.at('claude-default').getByText('Now: Your variables have one, which is used instead of an account')))) fail(where, 'a key among one’s variables: it isn’t said that it is used by default')
    await a.says(a.row('shop'), 'A variable’s key', 'Your variables have one')
    if (await a.page.getByText('Used by default').count()) fail(where, 'a key among one’s variables, and an account still says that it is used by default')
    await a.says(a.row('Own').first(), 'A variable’s key')
    if ((await chosen()) !== 'Alice plan') fail(where, 'a key among one’s variables changes the default that is shown')
    await a.go(`#/p/${ids.shop}/settings?at=claude`)
    if (!(await shows(a.at('claude').getByText('Now: Your variables have one')))) fail(where, 'the project’s page doesn’t say that the key is used')
    await srv.api('alice', 'PUT', '/api/me/env', { env: '' })
    if (!(await soon(async () => !(await a.at('claude').getByText('Now:').count())))) fail(where, 'the key gone, the project’s page still says that it is used')
    // Coming from a project, that one is there too, and a row leads to its choice.
    await a.go(`#/p/${ids.notes}`)
    await a.page.evaluate((x) => (location.hash = x), PAGE)
    await a.says(a.row('notes'), 'Nothing of its own', 'Alice plan')
    await a.row('shop').click()
    if (!(await shows(a.at('claude').locator('select')))) fail(where, 'the row of a project doesn’t lead to its choice')
    await a.ctx.close()

    // In the group, and outside of it: nothing of hers.
    for (const who of ['bob', 'carol']) {
      const b = await see(who)
      await b.says(b.at('claude-default'), 'None')
      if (await b.row('acme-app').count()) fail(where, `${who}’s page has a row for a project somebody else chose an account for`)
      const inside = who === 'bob' ? 4 : 0
      if ((await b.row('Client A').count()) !== inside) fail(where, `${who}: ${await b.row('Client A').count()} rows of the paddock`)
      if (inside) await b.says(b.row('Client A').nth(2), 'not signed in')
      const text = await b.page.content()
      for (const x of ['Alice plan', 'Alice work', 'hush', 'Gemini API key</', 'shop', 'Own']) {
        if (text.includes(x)) fail(where, `${who}’s page has ${x}`)
        for (const [from, answer] of b.got) if (answer.includes(x)) fail(where, `${who} gets ${x} from ${from}`)
      }
      if (b.got.some(([from, x]) => /claude\/used/.test(from) && /email|usage|limit|name/.test(x))) fail(where, `${who} gets more than where`)
      await b.ctx.close()
    }
    if (errors.length) fail(where, 'errors on the page: ' + errors.slice(0, 3).join(' | '))
    console.log(where + ': done')
  }

  return {
    'accounts-sign-ins': signIns, 'accounts-ended': ended, 'accounts-elsewhere': elsewhere, 'accounts-keys': keys, 'accounts-used': used,
    ...Object.fromEntries(['claude', 'choices', 'others'].map((x) => [`accounts-asks-${x}`, (browser, size) => asks(browser, size, x)])),
  }
}
