// Settings → How agents work in a real browser, for settings-browser-check.mjs:
// the instructions for all sessions, which nothing typed or saved elsewhere
// gets lost of; the rules for what Home may answer, each saved on its own and
// covering just what it did; what asks first; and Home's GPU, also a
// paddock's.
import { sleep } from '../../tools/demo/common.mjs'
import { hear, sockets } from './project-rounds.mjs'
import { oldSignIns, roundTools, setRules } from './settings-rounds.mjs'

const PAGE = '#/settings/behavior'

export function behaviorRounds({ opt, sizes, fail, server, bin, podman, whereKept }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const rulesOf = async (api) => (await api('GET', '/api/me/home-answers')).rules || []
  /** What each rule says and covers, one a line. */
  const lines = (rules) => rules.map((r) => [r.id, r.text, r.project || '', r.paddock || ''].join(' | ')).sort().join('\n')
  const setup = (withPaddock) => async ({ api, project }) => {
    const ids = {}
    for (const p of ['shop', 'site', 'client-web']) ids[p] = (await project('alice', p, 'container')).id
    if (!withPaddock) return
    const pd = await api('alice', 'POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })
    await api('alice', 'POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd.id, githubOwners: [] })
    const rule = (who, paddock, text, project = '') => api(who, 'POST', '/api/me/home-answers', { paddock, text, project })
    await rule('alice', '', 'Test names: like those around.')
    await rule('alice', '', 'Sorting: by name.', ids.shop)
    await rule('alice', pd.id, 'Labels: as they are.')
    await rule('bob', '', 'Bob’s rule.')
  }
  const idsOf = async (api) => Object.fromEntries((await api('GET', '/api/state')).projects.filter((x) => !x.home).map((x) => [x.name, x.id]))

  async function behavior(browser, size) {
    const where = `behavior, ${size}`
    const srv = await server(`behavior-${size}`, bin, { names: ['alice', 'bob', 'carol'], args: ['--podman', podman], projects: ['shop', 'site', 'client-web'], setup: setup(true) })
    const api = (...a) => srv.api('alice', ...a)
    const bobs = lines(await rulesOf((...a) => srv.api('bob', ...a)))
    const ids = await idsOf(api)
    const p = await open(browser, srv, size, 'alice', {
      workers: false,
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
    const { ctx, page, at, row, go, opened } = p
    const errors = []
    page.on('pageerror', (e) => errors.push(String(e)))
    page.on('dialog', (d) => d.type() === 'beforeunload' && d.accept())
    const asked = []
    page.on('request', (r) => asked.push(new URL(r.url()).pathname))

    // Opening it asks for nothing more than my rules; OpenCode's models are for its row.
    await go(PAGE)
    await row('Add a rule').waitFor()
    await sleep(400)
    const more = asked.filter((x) => /opencode|usage|models|accounts/.test(x))
    if (more.length) fail(where, `opening the page asks for ${more.join(', ')}`)
    if (asked.filter((x) => x === '/api/me/home-answers').length !== 1) fail(where, 'the rules aren’t asked for once')
    await opened(row('OpenCode'))
    if (!(await soon(() => asked.some((x) => x.endsWith('/opencode/models'))))) fail(where, 'its row opened, OpenCode’s models aren’t asked for')

    // A model for new sessions: its row says it, by its name.
    await opened(row('Claude Code'))
    await row('Claude Code').locator('select').first().selectOption('opus')
    if (!(await shows(row('Claude Code').locator('.sr-text', { hasText: /^Opus$/ })))) fail(where, `the row says ${await row('Claude Code').locator('.sr-text').innerText()}, not Opus`)
    if ((await api('GET', '/api/state')).prefs?.agents?.claude?.model !== 'opus') fail(where, 'the model isn’t saved')

    // The instructions: typed, and there again wherever one has been.
    const told = async () => (await api('GET', '/api/state')).prefs?.instructions || ''
    const mine = at('instructions')
    const field = mine.locator('textarea')
    const unsaved = mine.locator('.sr-btn .sr-unsaved')
    const has = (text) => soon(async () => (await field.count()) && (await field.inputValue()) === text)
    const LONG = 'Write pull request titles in English.\nRun the tests before each commit.\n' + 'Keep it short. '.repeat(40)
    await opened(mine)
    const top = async () => (await field.boundingBox()).y - (await page.locator('.set-main h1').boundingBox()).y
    const before = await top()
    await field.pressSequentially('W')
    await sleep(100)
    if ((await top()) !== before) fail(where, `the field moves by ${(await top()) - before}px as one starts to type`)
    await field.fill(LONG)
    await mine.locator('.sr-btn').click()
    if (!(await shows(unsaved))) fail(where, 'the closed row doesn’t say that it isn’t saved')
    await opened(mine)
    if (!(await has(LONG))) fail(where, 'the row closed and opened, what was typed is gone')
    await page.evaluate(() => (location.hash = '#/schedules'))
    await page.locator('.set-page').waitFor({ state: 'detached' })
    await page.goBack()
    await opened(mine)
    if (!(await has(LONG))) fail(where, 'back from another screen, what was typed is gone')
    // The page loaded again, as after a phone has ended it.
    for (const how of ['loaded again', 'in another tab']) {
      const next = how === 'loaded again' ? page : await ctx.newPage()
      await next.goto(`${srv.base}/?${how.length}${PAGE}?at=instructions`)
      const f = next.locator('[data-at="instructions"] textarea')
      await f.waitFor()
      if ((await f.inputValue()) !== LONG) fail(where, `${how}, what was typed is gone`)
      if (!(await next.locator('[data-at="instructions"] .sr-unsaved').count())) fail(where, `${how}, it isn’t said that it isn’t saved`)
      if (next !== page) await next.close()
    }
    if (await told()) fail(where, 'what is only typed is on the server')

    // Another device saves something else meanwhile: it is said, and nothing is saved over.
    const elsewhere = (instructions) => api('PATCH', '/api/me/session-prefs', { instructions })
    const other = mine.locator('.sr-changed')
    await elsewhere('From the other device.')
    if (!(await shows(other.getByText('From the other device.')))) fail(where, 'changed on another device, it isn’t said')
    if (!(await has(LONG)) || (await mine.getByRole('button', { name: 'Save', exact: true }).count())) fail(where, 'changed on another device, what is typed is gone, or can be saved without a choice')
    await mine.getByRole('button', { name: 'Keep that one' }).click()
    if (!(await has('From the other device.')) || (await unsaved.count())) fail(where, 'the other one kept, the field doesn’t have it')
    // Saved here just as another device saves something else: the server says no.
    let sooner
    await page.route('**/api/me/session-prefs', async (route) => {
      const what = sooner
      sooner = undefined
      if (what) await elsewhere(what)
      return route.continue()
    })
    const races = (what, press) => ((sooner = what), press())
    await field.fill('Mine.')
    await races('Saved just before.', () => mine.getByRole('button', { name: 'Save', exact: true }).click())
    if (!(await shows(other.getByText('Saved just before.')))) fail(where, 'saved just after another device, it isn’t said')
    if ((await told()) !== 'Saved just before.') fail(where, `saved just after another device, what that had saved is gone: ${await told()}`)
    await races('And once more.', () => mine.getByRole('button', { name: 'Save mine instead' }).click())
    if (!(await shows(other.getByText('And once more.'))) || (await told()) !== 'And once more.') fail(where, 'chosen over one text, mine is saved over another one')
    await mine.getByRole('button', { name: 'Save mine instead' }).click()
    if (!(await soon(async () => (await told()) === 'Mine.')) || !(await soon(async () => !(await unsaved.count()) && !(await other.count())))) fail(where, 'mine can’t be saved instead')
    if ((await whereKept(page)).some(([, text]) => text?.includes('settings.drafts'))) fail(where, 'saved, the browser still keeps what was typed')

    // The rules: what each covers, and a new one, which covers nothing until that is chosen.
    const kept = async () => lines(await rulesOf(api))
    const rules0 = await rulesOf(api)
    const names = await at('home-answers').locator('.sr-name').allInnerTexts()
    if (names.join() !== 'Test names: like those around.,Sorting: by name.,Add a rule') fail(where, `the rows of the rules are ${names.join(', ')}`)
    if (!/All projects outside paddocks/.test(await row('Test names: like those around.').innerText()) || !/Only in shop/.test(await row('Sorting: by name.').innerText())) fail(where, 'a rule’s row doesn’t say what it covers')
    if (!/1 rule/.test(await page.locator('.sr-go[href*="at=home-answers"]').innerText())) fail(where, 'the paddock’s row doesn’t say how many rules it has')
    if (/Bob/.test(await page.locator('.set-main').innerText())) fail(where, 'somebody else’s rule is there')
    const add = row('Add a rule')
    const save = (r) => r.getByRole('button', { name: 'Save', exact: true })
    await opened(add)
    await add.locator('textarea').fill('Ports: the next free one.')
    if (!(await save(add).isDisabled())) fail(where, 'a rule can be added without saying what it covers')
    const offered = await add.locator('select option').allInnerTexts()
    if (offered.slice(0, 2).join() !== 'Choose…,All projects outside paddocks' || offered.slice(2).sort().join() !== 'shop,site') fail(where, `a rule may cover ${offered.join(', ')}`)
    await add.locator('select').selectOption({ label: 'site' })
    await save(add).click()
    await row('Ports: the next free one.').waitFor()
    const rules1 = await rulesOf(api)
    const added = rules1.filter((r) => !rules0.some((x) => x.id === r.id))
    if (added.length !== 1 || added[0].project !== ids.site || added[0].paddock) fail(where, `added: ${JSON.stringify(added)}`)
    if (lines(rules1.filter((r) => r !== added[0])) !== lines(rules0)) fail(where, `a rule added, the others are not as they were:\n${lines(rules0)}\n→\n${lines(rules1)}`)
    if ((await add.locator('.sr-btn').getAttribute('aria-expanded')) === 'true' || (await add.locator('.sr-unsaved').count())) fail(where, 'a rule added, the form for one is still open')

    // Another device changes one while it is being changed here, and deletes one.
    const sorting = page.locator('.set-main .sr', { has: page.locator('.sr-name', { hasText: /^Sorting/ }) })
    const id = rules0.find((r) => r.text.startsWith('Sorting')).id
    await opened(sorting)
    await sorting.locator('textarea').fill('Sorting: by price.')
    await api('PUT', '/api/me/home-answers/' + id, { text: 'Sorting: by date.', project: ids.shop, was: { text: 'Sorting: by name.', project: ids.shop } })
    if (!(await shows(sorting.getByText('Sorting: by date. (shop)')))) fail(where, 'a rule changed on another device, it isn’t said')
    const then = await kept()
    await sorting.getByRole('button', { name: 'Save mine instead' }).click()
    if (!(await soon(async () => (await kept()) === then.replace('by date.', 'by price.')))) fail(where, `mine instead of the other device’s:\n${then}\n→\n${await kept()}`)
    await sorting.locator('textarea').fill('Sorting: by size.')
    await api('DELETE', '/api/me/home-answers/' + id)
    const gone = page.locator('.set-main .sr', { hasText: 'Deleted on another device' })
    if (!(await shows(gone))) fail(where, 'a rule deleted on another device, what was typed into it is gone')
    const without = await kept()
    await opened(gone)
    if ((await gone.locator('textarea').inputValue()) !== 'Sorting: by size.' || (await kept()) !== without) fail(where, 'a rule deleted on another device, what was typed isn’t kept, or is saved')
    await gone.getByRole('button', { name: 'Undo' }).click()
    if (!(await soon(async () => !(await gone.count())))) fail(where, 'what was typed into a deleted rule can’t be let go')
    if (lines(await rulesOf((...a) => srv.api('bob', ...a))) !== bobs) fail(where, 'somebody else’s rules have changed')

    // What comes in late moves nothing above it.
    const late = await open(browser, srv, size, 'alice')
    let answer
    await late.page.route('**/api/me/home-answers', async (route) => {
      await new Promise((ok) => (answer = ok))
      return route.continue()
    })
    await late.go(PAGE)
    await late.at('home-answers').waitFor()
    await sleep(500)
    const places = () => late.page.locator('.set-main h2, .set-main .sr').evaluateAll((els) => els.slice(0, 8).map((x) => [x.textContent.slice(0, 20), x.getBoundingClientRect().top].join(' ')).filter((x) => !x.startsWith('Test names')).slice(0, 7).join('\n'))
    const first = await places()
    answer()
    await late.row('Add a rule').waitFor()
    if ((await places()) !== first) fail(where, `the rules come late, and move the rest:\n${first}\n→\n${await places()}`)
    await late.ctx.close()

    // Somebody else signs in, in another tab: what was typed isn't theirs, nor are the rules.
    await field.fill('Only for me.')
    await opened(add)
    await add.locator('textarea').fill('Only my rule.')
    await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies.carol, url: srv.base }])
    await page.evaluate(() => window.__socks.forEach((s) => s.close()))
    if (!(await soon(async () => !(await page.locator('.sr-unsaved').count()), 15_000))) fail(where, 'somebody else signed in, and it still says that something isn’t saved')
    await go(PAGE + '?at=instructions')
    await row('Add a rule').waitFor()
    await opened(row('Add a rule'))
    const all = () => page.evaluate(() => [document.documentElement.outerHTML, ...[...document.querySelectorAll('input, textarea')].map((e) => e.value)].join('\n'))
    for (const x of ['Only for me.', 'Only my rule.', 'Test names', 'Mine.', 'Client A']) if ((await all()).includes(x)) fail(where, `somebody else signed in, and the page has “${x}”`)
    for (const [place, text] of await whereKept(page)) if (/Only for me|Only my rule/.test(text || '')) fail(where, `somebody else signed in, and ${place} has what was typed`)
    // Signing out with one typed: it asks, and takes it along.
    await field.fill('Only for me.')
    const out = page.waitForEvent('dialog').then(async (d) => (await d.accept(), d.message()))
    if (size === 'phone') {
      await page.evaluate(() => (location.hash = '#/more'))
      await page.locator('.more-foot .danger').click()
    } else {
      await page.locator('.acct-trigger').click()
      await page.getByRole('menuitem', { name: 'Sign out' }).click()
    }
    if (!/isn’t saved/.test(await out)) fail(where, 'signing out doesn’t ask')
    await page.waitForFunction(() => !document.querySelector('.main') && document.body.innerText.trim())
    if ((await whereKept(page)).some(([, text]) => text?.includes('Only for me'))) fail(where, 'signed out, the browser keeps what was typed')
    if (errors.length) fail(where, errors.join('\n'))
    await ctx.close()
    console.log(where + ': done')
  }

  /** What is asked first. */
  async function asks(browser, size) {
    const where = `behavior-asks, ${size}`
    const srv = await server(`behavior-asks-${size}`, bin, { names: ['alice'], args: ['--podman', podman], projects: ['shop', 'site', 'client-web'], passkeys: true, signIns: oldSignIns('alice'), setup: setup(false) })
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const api = (...a) => srv.api('alice sets', ...a)
    const ids = await idsOf(api)
    /** As it is before each: a rule for all, one for shop, and some instructions. */
    const before = async () => {
      await setRules(api, '', [['Everywhere.'], ['In shop.', ids.shop]])
      await api('PATCH', '/api/me/session-prefs', { instructions: 'Be brief.', agents: { claude: { model: '', effort: '' } } })
    }
    // (The ids are others each time.)
    const now = async () => (await rulesOf(api)).map((r) => `${r.text} ${r.project || 'all'}`).join('\n')
    const told = async () => JSON.stringify((await api('GET', '/api/state')).prefs)
    const change = (name, f) => async (p) => {
      const r = p.row(name)
      await p.opened(r)
      await f(r)
      await r.getByRole('button', { name: 'Save', exact: true }).click()
    }
    /** On the project's own page: those that cover it, each saved on its own there too. */
    const inShop = (name, f) => ({
      on: `#/p/${ids.shop}/settings?at=home-answers`,
      ready: (p) => ruleIn(p, 'Add a rule'),
      run: async (p) => (await p.opened(ruleIn(p, name)), await f(ruleIn(p, name))),
    })
    const ruleIn = (p, name) => p.at('home-answers').locator('.sr', { has: p.page.locator('.sr-name', { hasText: new RegExp(`^${name}$`) }) })
    const saves = (f) => async (r) => (await f(r), await r.getByRole('button', { name: 'Save', exact: true }).click())
    const ASKS = 'Delete this rule? The questions it covers come to you again.'
    const covers = (value) => (r) => r.locator('select').selectOption(value)
    const add = (value) => change('Add a rule', async (r) => (await r.locator('textarea').fill('Another one.'), await covers(value)(r)))
    const instructions = (text) => async (p) => {
      await p.opened(p.at('instructions'))
      await p.at('instructions').locator('textarea').fill(text)
      await p.at('instructions').getByRole('button', { name: 'Save', exact: true }).click()
    }
    const all = [
      { what: 'a new rule for one project', passkey: 15, run: add(ids.site) },
      { what: 'a new rule for all', passkey: 15, run: add('') },
      { what: 'other words', passkey: 15, run: change('In shop.', (r) => r.locator('textarea').fill('In this shop.')) },
      { what: 'from one project to all', passkey: 15, says: 'This rule covers only shop now. Let it cover this instead: All my projects?', run: change('In shop.', covers('')) },
      { what: 'from one project to another', passkey: 15, run: change('In shop.', covers(ids.site)) },
      { what: 'from all to one project', passkey: 0, run: change('Everywhere.', covers(ids.shop)) },
      { what: 'deleting a rule', passkey: 0, says: ASKS, run: async (p) => (await p.opened(p.row('In shop.')), await p.row('In shop.').getByRole('button', { name: 'Delete' }).click()) },
      { what: 'in the project, a new rule', passkey: 15, ...inShop('Add a rule', saves((r) => r.locator('textarea').fill('Another one.'))) },
      { what: 'in the project, other words', passkey: 15, ...inShop('In shop.', saves((r) => r.locator('textarea').fill('In this shop.'))) },
      { what: 'in the project, from it to all', passkey: 15, says: 'This rule covers only shop now. Let it cover this instead: All my projects?', ...inShop('In shop.', saves(covers(''))) },
      { what: 'in the project, deleting a rule', passkey: 0, says: ASKS, ...inShop('In shop.', (r) => r.getByRole('button', { name: 'Delete' }).click()) },
      { what: 'the instructions', passkey: 15, now: told, run: instructions('Be brief, and polite.') },
      { what: 'no instructions', passkey: 15, now: told, run: instructions('') },
      { what: 'the model of new sessions', passkey: 0, now: told, run: async (p) => (await p.opened(p.row('Claude Code')), await p.row('Claude Code').locator('select').first().selectOption('opus')) },
    ].map((op) => ({ on: PAGE, now, ...op, run: async (p) => (await (op.ready?.(p) || p.row('Add a rule')).waitFor(), await op.run(p)) }))
    const done = await asking({ where, browser, srv, size, base, who: 'alice', all, before })
    console.log(`${where}: ${done} changes`)
  }

  /** Home's GPU, here and on a paddock's page: no row where there is none to
   *  give; given with Save, and taken away at once, each Home its own. (This
   *  server has no GPU: the page hears of one, and what it sends is answered
   *  here.) */
  async function homeGpu(browser, size) {
    const where = `behavior-gpu, ${size}`
    const srv = await server(`behavior-gpu-${size}`, bin, { names: ['alice', 'bob'], args: ['--podman', podman], projects: ['shop', 'site', 'client-web'], setup: setup(true) })
    const [gpu, other] = ['nvidia.com/gpu=0', 'nvidia.com/gpu=1']
    for (const who of ['alice', 'bob']) {
      const state = () => srv.api(who, 'GET', '/api/state')
      const st = await state()
      const home = st.projects.find((x) => x.home)
      const pd = st.paddocks[0]
      const p = await open(browser, srv, size, who, { workers: false, init: sockets })
      const sent = []
      const has = {}
      await p.page.route(/\/api\/projects\/[^/]+$/, async (r) => {
        const id = new URL(r.request().url()).pathname.split('/').pop()
        const body = r.request().postDataJSON()
        sent.push([r.request().method(), id, JSON.stringify(body)].join(' '))
        has[id] = body.gpu
        return r.fulfill({ json: { ...(await state()).projects.find((x) => x.id === id), gpu: body.gpu } })
      })
      const said = []
      p.page.on('dialog', async (d) => (said.push(d.message()), said.length > 1 ? await d.accept() : await d.dismiss()))
      const row = p.at('home-gpu')
      const pick = row.locator('select')
      const visit = async (hash, sandbox = {}) => {
        await p.go(hash)
        await p.page.locator('.set-main .sr').first().waitFor()
        await hear(p, { t: 'sandbox', sandbox: { ...st.sandbox, ...sandbox } })
        await sleep(200)
      }
      const gpus = { gpus: [gpu, other] }
      await visit(PAGE)
      if (await row.count()) fail(where, `${who}: a row for a GPU the server hasn’t`)
      await visit(PAGE, gpus)
      if (who === 'bob') {
        // Nothing to give for who is no admin; one from when they were can go.
        if (await row.count()) fail(where, 'a member is offered a GPU for Home')
        await hear(p, { t: 'project', project: { ...home, gpu } })
        await p.opened(row)
        if ((await pick.locator('option').allTextContents()).join() !== `None,${gpu}`) fail(where, `a member can choose ${await pick.locator('option').allTextContents()}`)
        await pick.selectOption('')
        if (!(await soon(async () => said.length === 1 && (await pick.inputValue()) === gpu)) || sent.length) fail(where, `having said no, it is taken away: ${sent}`)
        await pick.selectOption('')
        if (!(await soon(async () => !(await row.count())))) fail(where, 'a member can’t take the GPU away')
        if (sent.join() !== `PATCH ${home.id} ${JSON.stringify({ gpu: '', was: { gpu } })}`) fail(where, `a member sends ${sent}`)
        await p.ctx.close()
        continue
      }
      await p.opened(row)
      await pick.selectOption(gpu)
      if (sent.length || !(await row.locator('.sr-btn .sr-unsaved').count())) fail(where, `a GPU is given without Save: ${sent}`)
      await row.getByRole('button', { name: 'Save', exact: true }).click()
      if (!(await shows(row.locator('.sr-text', { hasText: gpu })))) fail(where, 'the row doesn’t say which GPU Home has')
      // At work, it waits, and says how it can be had at once.
      await hear(p, { t: 'project', project: { ...home, gpu, pending: [st.me.id] } })
      if (!(await shows(row.getByRole('button', { name: 'Restart now' }))) || !(await row.locator('.sr-sub', { hasText: 'waiting to restart' }).count())) fail(where, 'the row doesn’t say that Home waits to restart')
      await pick.selectOption('')
      if (!(await soon(async () => sent.length === 2)) || said.length) fail(where, `taking the GPU away takes more than choosing None: ${said}`)
      const patch = (id, body) => `PATCH ${id} ${JSON.stringify(body)}`
      if (sent.join('\n') !== [patch(home.id, { gpu, was: { gpu: '' } }), patch(home.id, { gpu: '', was: { gpu } })].join('\n')) fail(where, `it sends\n${sent.join('\n')}`)
      // One the server no longer has can still go.
      await visit(PAGE)
      await hear(p, { t: 'project', project: { ...home, gpu } })
      await p.opened(row)
      if (!(await pick.locator('option').allTextContents()).includes(`${gpu} (not on this server)`)) fail(where, `one that is gone: ${await pick.locator('option').allTextContents()}`)
      // The paddock's Home, made with it.
      sent.length = 0
      await visit(`#/settings/paddocks/${pd.id}?at=home-gpu`, gpus)
      await p.opened(row)
      await pick.selectOption(other)
      const inPaddock = async () => (await state()).projects.find((x) => x.home && x.paddock === pd.id)
      if (await inPaddock()) fail(where, 'choosing a GPU makes a Home before it is saved')
      await row.getByRole('button', { name: 'Save', exact: true }).click()
      if (!(await shows(row.locator('.sr-text', { hasText: other })))) fail(where, 'the paddock’s row doesn’t say which GPU its Home has')
      if (sent.join() !== patch((await inPaddock())?.id, { gpu: other, was: { gpu: '' } })) fail(where, `for the paddock’s Home it sends ${sent}`)
      await p.ctx.close()
    }
    console.log(where + ': done')
  }

  return { behavior, 'behavior-asks': asks, 'behavior-gpu': homeGpu }
}
