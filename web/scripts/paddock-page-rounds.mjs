// A paddock's page in a real browser, for settings-browser-check.mjs: who can
// change what on it and what they get to know, two devices at once, the ways
// to the page and back, and what comes in late. (What each change asks first
// and sends: paddock-rounds.mjs.)
import path from 'node:path'
import { sleep } from '../../tools/demo/common.mjs'
import { MARKET, pinningPodman } from './paddock-rounds.mjs'
import { hear, sockets } from './project-rounds.mjs'
import { roundTools, setRules } from './settings-rounds.mjs'

export function paddockPageRounds({ opt, sizes, fail, standsOut, server, bin, work }) {
  const { open, soon, shows } = roundTools({ opt, sizes, fail })
  const page = (id, at) => `#/settings/paddocks/${id}${at ? '?at=' + at : ''}`
  const button = (r, name) => r.getByRole('button', { name, exact: true })
  const save = (r) => button(r, 'Save').click()
  const inner = (p, mark, name) => p.at(mark).locator('.sb-rows .sr', { has: p.page.locator('.sr-name', { hasText: new RegExp(`^${name}$`) }) })
  const ELSEWHERE = 'This was changed on another device while you were typing. It is now:'
  const MEANWHILE = 'This was changed on another device meanwhile.'

  /** erin owns the group acme and its paddock Acme; bob is a member, as is
   *  frank, an admin; alice, an admin, is neither in the group nor its
   *  owner; erin has a paddock of their own too (Client A). */
  async function stage(name) {
    const { podman, list } = pinningPodman(path.join(work, name, 'bin'))
    const srv = await server(name, bin, { names: ['alice', 'bob', 'erin', 'frank'], args: ['--podman', podman], projects: [] })
    const api = (...a) => srv.api('erin', ...a)
    const people = Object.fromEntries((await srv.api('alice', 'GET', '/api/admin/overview')).users.map((u) => [u.name, u.id]))
    await srv.api('alice', 'PATCH', `/api/admin/users/${people.frank}`, { admin: true })
    const g = await api('POST', '/api/groups', { name: 'acme' })
    for (const who of ['bob', 'frank']) await api('POST', `/api/groups/${g.id}/members`, { user: who, role: 'member' })
    const ids = {}
    for (const [x, extra] of [['client-web', {}], ['shop', {}], ['acme-app', { group: g.id }], ['acme-docs', { group: g.id }]]) ids[x] = (await api('POST', '/api/projects', { kind: 'new', name: x, runtime: 'container', ...extra })).id
    const own = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: ['example.com'] })).id
    const team = (await api('POST', '/api/paddocks', { name: 'Acme', group: g.id, netAllow: ['api.example.com'] })).id
    for (const [x, to] of [['client-web', own], ['acme-app', team], ['acme-docs', team]]) await api('POST', `/api/projects/${ids[x]}/paddock`, { to, githubOwners: [] })
    await api('PATCH', `/api/projects/${ids['acme-app']}`, { network: 'allowlist', netAllow: ['example.com'] })
    await api('PATCH', `/api/projects/${ids['acme-docs']}`, { network: '' })
    await api('PATCH', `/api/projects/${ids['client-web']}`, { network: 'allowlist', netAllow: [] })
    await api('PUT', `/api/groups/${g.id}/plugins`, { plugins: { enabledPlugins: { 'format@acme-tools': true, 'lint@acme-tools': true }, extraKnownMarketplaces: MARKET } })
    await api('PATCH', `/api/paddocks/${team}`, { allowOwn: true, allowConnectors: true, groupPlugins: ['lint@acme-tools'] })
    await api('PUT', `/api/paddocks/${team}/secrets`, { set: { ACME_KEY: 'hush-secret' } })
    // What each has there of their own, named after them.
    for (const who of ['erin', 'bob']) {
      const as = (...a) => srv.api(who, ...a)
      await as('PUT', '/api/profile/me/file?path=claude/mcp.json', { content: JSON.stringify({ mcpServers: { [who + '-search']: { command: 'search-mcp' }, [who + '-tracker']: { url: 'https://mcp.example.com/sse' } } }) })
      await as('PUT', `/api/paddocks/${team}/bring`, { mcp: [who + '-search'], plugins: [], connectors: true })
      await as('PUT', `/api/paddocks/${team}/env`, { env: `${who.toUpperCase()}_VAR=hush-of-${who}` })
      const acct = await as('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: who + '-plan' }).then(() => as('GET', '/api/me/claude/accounts'))
      await as('PUT', `/api/me/claude/paddocks/${team}`, { id: acct.accounts[0].id })
      await setRules(as, team, [[`Like ${who}-rule.`]])
    }
    const paddock = async (id) => (await api('GET', '/api/state')).paddocks.find((x) => x.id === id)
    return { srv, api, ids, own, team, paddock, group: g.id, list, people }
  }
  const drawn = (p) => p.page.locator('.set-main .sb').first().waitFor()

  /** What each row says, and what is in it to change it by. */
  async function roles(browser, size) {
    const where = `paddock-roles, ${size}`
    const { srv, api, own, team, people } = await stage(`qrol${size[0]}`)
    // text: only says it. Else what is in it, once it is opened.
    const mine = {
      claude: 'Claude account', codex: 'Sign in with ChatGPT, Use an API key', antigravity: 'Sign in with Google, Use an API key', opencode: 'rows', github: '', env: 'Environment variables (this paddock), Undo, Save',
      bring: 'erin-search, erin-tracker', connectors: 'Use my connectors and Codex apps in this paddock', 'home-answers': 'rows',
    }
    const owners = {
      network: 'Allowlist (recommended), Whole internet', 'new-network': 'Allowed hosts, Undo, Save', 'github-rule': 'Only connections that reach just this paddock’s repositories', 'github-owners': 'Look at their remotes again',
      allow: 'Members may bring in their own', 'allow-connectors': 'Members may use theirs here', 'group-plugins': 'format@acme-tools, lint@acme-tools, Check now', secrets: 'rows', name: 'Name, Undo, Save', delete: 'text: Move its projects out first',
    }
    const sees = {
      network: 'text: Allowlist only', 'new-network': '', 'github-rule': 'text: Any', 'github-owners': 'text: None', allow: 'text: May come in', 'allow-connectors': 'text: May come in', 'group-plugins': 'Check now', secrets: '', name: undefined, delete: undefined,
    }
    for (const [who, id, wanted, names] of [
      ['erin', team, { ...mine, ...owners }, true],
      ['erin', own, { ...mine, ...owners, claude: '', bring: 'link', connectors: 'link', allow: 'You may bring in your own', 'allow-connectors': 'You may use yours here', 'group-plugins': undefined }, false],
      ['bob', team, { ...mine, ...sees, bring: 'bob-search, bob-tracker' }, true],
      // (Neither has anything of their own there; being an admin of the server changes nothing.)
      ['frank', team, { ...mine, ...sees, claude: undefined, bring: '' }, true],
    ]) {
      const p = await open(browser, srv, size, who)
      const heard = []
      p.page.on('response', async (r) => r.url().includes('/api/') && heard.push([new URL(r.url()).pathname, await r.text().catch(() => '')]))
      await p.go(page(id))
      await drawn(p)
      const got = {}
      const says = {}
      for (const row of await p.page.locator('.set-main .sb > .sb-rows > .sr[data-at], .set-main .sb-page > .sb-rows > .sr[data-at]').all()) {
        const at = await row.getAttribute('data-at')
        says[at] = (await row.locator('.sr-text').first().count()) ? await row.locator('.sr-text').first().innerText() : ''
        if (await row.locator('.sr-go').count()) got[at] = 'link'
        else if (!(await row.locator('.sr-btn').count())) got[at] = 'text: ' + (says[at] || (await row.locator('.sr-sub').innerText()))
        else {
          await p.opened(row)
          await soon(async () => !(await row.locator('.spinner').count()) && !(await row.locator('textarea:disabled').count()))
          got[at] = await row.locator('.sr-body').first().evaluate((body) => {
            if (body.querySelector(':scope .sb-rows button')) return 'rows'
            const name = (e) => e.getAttribute('aria-label') || (e.labels?.[0]?.querySelector('.field-l') || e.labels?.[0]?.querySelector('.toggle-text > :first-child') || e.labels?.[0] || e).textContent.trim() || e.placeholder
            return [...body.querySelectorAll('input, textarea, select, button')].filter((e) => !e.matches('.pd-add')).map(name).join(', ')
          })
        }
      }
      for (const at of new Set([...Object.keys(wanted), ...Object.keys(got)])) if (wanted[at] !== got[at] && !(at === 'claude' && who === 'frank')) fail(where, `${who}, ${id === team ? 'Acme' : 'Client A'}, ${at}: ${JSON.stringify(got[at])}, not ${JSON.stringify(wanted[at])}`)
      // What each set for themselves, and what they are told of the others.
      if (id === team && who !== 'frank') for (const [at, x] of [['claude', who + '-plan'], ['env', '1 variable'], ['bring', '1 on'], ['connectors', 'On'], ['home-answers', '1 rule']]) if (says[at] !== x) fail(where, `${who}: ${at} says ${says[at]}, not ${x}`)
      for (const other of ['erin', 'bob'].filter((x) => x !== who))
        for (const [from, text] of [...heard, ['the page', await p.page.content()]]) {
          // (Their name is no secret to those in the group.)
          for (const x of ['-search', '-tracker', '-plan', '-rule']) if (text.includes(other + x)) fail(where, `${who} gets ${other}${x} (${from})`)
          for (const x of [`${other.toUpperCase()}_VAR`, `hush-of-${other}`]) if (text.includes(x)) fail(where, `${who} gets ${x} (${from})`)
        }
      for (const [from, text] of [...heard, ['the page', await p.page.content()]]) if (text.includes('hush-secret')) fail(where, `${who} gets the value of a secret (${from})`)
      if (names !== heard.some(([, text]) => text.includes('ACME_KEY')) && who !== 'erin') fail(where, `${who}: the names of the paddock’s secrets`)
      await p.ctx.close()
    }
    // An admin who is none of its members, and one's own to everybody else.
    for (const [who, id] of [['alice', team], ['alice', own], ['bob', own]]) {
      const p = await open(browser, srv, size, who)
      const heard = []
      p.page.on('response', async (r) => r.url().includes('/api/') && heard.push([new URL(r.url()).pathname, await r.text().catch(() => '')]))
      await p.go('#/settings/paddocks')
      await p.page.locator('.set-main .sr').first().waitFor()
      if (await p.page.locator(`.set-main a[href*="${id}"]`).count()) fail(where, `${who} has a paddock in the list that isn’t theirs`)
      for (const topic of ['env', 'tools', 'accounts', 'github', 'behavior']) {
        await p.go('#/settings/' + topic)
        await p.page.locator('.set-main .sr').first().waitFor()
        if (await p.page.locator(`.set-main a[href*="${id}"]`).count()) fail(where, `${who}, ${topic}: a row for a paddock that isn’t theirs`)
      }
      await p.go(page(id))
      if (!(await shows(p.page.getByText('No such paddock (any more).')))) fail(where, `${who}: a paddock they can’t see isn’t said not to be there`)
      if (await p.page.locator('.set-main .sr').count()) fail(where, `${who}: rows of a paddock they can’t see`)
      for (const [from, text] of heard) for (const x of [id, 'hush-secret', ...(who === 'alice' ? ['ACME_KEY'] : [])]) if (text.includes(x)) fail(where, `${who} gets ${x} (${from})`)
      await p.ctx.close()
    }
    // Made an owner, or none any more, while the page is open: it follows.
    const p = await open(browser, srv, size, 'bob')
    await p.go(page(team, 'name'))
    await drawn(p)
    if (await p.at('name').count()) fail(where, 'a member has a row for its name')
    const role = async (x) => {
      const now = (await api('GET', '/api/state')).groups[0]
      await api('PATCH', `/api/groups/${now.id}/members/${people.bob}`, { role: x }).catch(() => api('POST', `/api/groups/${now.id}/members`, { user: 'bob', role: x }))
    }
    await role('owner')
    await p.at('name').waitFor()
    await p.opened(p.at('new-network'))
    await p.at('new-network').locator('textarea').fill('example.org')
    await role('member')
    await p.at('name').waitFor({ state: 'detached' })
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'no owner any more, what was typed still counts as not saved')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Two devices at once. deaf: this one hasn't heard from the server of what the other did. */
  async function devices(browser, size) {
    const where = `paddock-devices, ${size}`
    const { srv, api, own, team, paddock } = await stage(`qdev${size[0]}`)
    const there = (body) => api('PATCH', `/api/paddocks/${team}`, body)
    const p = await open(browser, srv, size, 'erin', { init: sockets, workers: false })
    const deaf = (v) => p.page.evaluate((v) => void (window.__deaf = v), v)
    const visit = async (at, id = team) => {
      await p.go(page(id, at))
      await drawn(p)
      await p.opened(p.at(at))
      return p.at(at)
    }
    const is = async (what, keys, wanted) => {
      const now = await paddock(team)
      const got = JSON.stringify(keys.map((k) => now[k] ?? ''))
      if (got !== JSON.stringify(wanted)) fail(where, `${what}: ${keys} are ${got}, not ${JSON.stringify(wanted)}`)
    }
    const becomes = (keys, wanted) => soon(async () => {
      const now = await paddock(team)
      return JSON.stringify(keys.map((k) => now[k] ?? '')) === JSON.stringify(wanted)
    }, 4000)
    const elsewhere = (r) => r.getByText(ELSEWHERE)
    const toast = (text) => p.page.locator('.toast').getByText(text)

    // Typed, and saved elsewhere meanwhile, heard of: what that is, and which of both it is to be.
    let r = await visit('new-network')
    await r.getByLabel('Allowed hosts').fill('example.com')
    await there({ netAllow: ['example.net'], name: 'Acme Inc.' })
    if (!(await shows(elsewhere(r)))) fail(where, 'the hosts changed on another device: nothing is said')
    if (!/example\.net/.test(await r.locator('.sr-now').innerText())) fail(where, `what they are now: ${await r.locator('.sr-now').innerText()}`)
    if ((await r.getByLabel('Allowed hosts').inputValue()) !== 'example.com') fail(where, 'what was typed is gone')
    await is('before one has chosen', ['netAllow'], [['example.net']])
    await button(r, 'Save mine instead').click()
    if (!(await becomes(['netAllow', 'name'], [['example.com'], 'Acme Inc.']))) await is('mine instead', ['netAllow', 'name'], [['example.com'], 'Acme Inc.'])

    // Not heard of: the server says so, and takes nothing.
    r = await visit('new-network')
    await deaf(true)
    await there({ netAllow: ['example.net'] })
    await r.getByLabel('Allowed hosts').fill('example.com\nexample.org')
    await save(r)
    if (!(await shows(elsewhere(r)))) fail(where, 'the hosts changed on another device, unheard of: nothing is said')
    await is('refused', ['netAllow'], [['example.net']])
    await button(r, 'Keep that one').click()
    if ((await r.getByLabel('Allowed hosts').inputValue()) !== 'example.net') fail(where, 'keeping that one doesn’t show it')

    // What the other device changed besides stays, whatever is saved here.
    r = await visit('name')
    await deaf(true)
    await there({ homeNet: 'internet', githubFitOnly: true, allowConnectors: false, netAllow: ['example.com'], groupPlugins: ['format@acme-tools'] })
    await r.getByLabel('Name').fill('Acme')
    await save(r)
    await becomes(['name'], ['Acme'])
    await is('the others', ['name', 'homeNet', 'githubFitOnly', 'allowConnectors', 'netAllow', 'groupPlugins'], ['Acme', 'internet', true, '', ['example.com'], ['format@acme-tools']])

    // Saved as it is tapped: changed meanwhile, it isn't, and shows what it is.
    await there({ homeNet: '', githubFitOnly: false, groupPlugins: ['format@acme-tools', 'lint@acme-tools'] })
    r = await visit('group-plugins')
    const plugin = (x) => r.locator('.toggle', { hasText: x }).locator('input')
    await plugin('lint@').waitFor({ state: 'attached' })
    await deaf(true)
    await there({ groupPlugins: ['lint@acme-tools'] })
    await r.locator('.toggle', { hasText: 'lint@' }).click()
    if (!(await shows(toast(MEANWHILE)))) fail(where, 'one of the group’s plugins, and another device’s change: nothing is said')
    await is('the group’s plugins', ['groupPlugins'], [['lint@acme-tools']])
    if ((await plugin('format@').isChecked()) || !(await plugin('lint@').isChecked())) fail(where, 'the group’s plugins aren’t shown as they are now')

    // One of a few, chosen and not saved yet, meanwhile the same elsewhere: nothing is left to save.
    r = await visit('network')
    await r.getByRole('radio', { name: 'Whole internet' }).click()
    if (!(await r.locator('.sr-unsaved').count())) fail(where, 'chosen, it isn’t said that it isn’t saved')
    await is('chosen, not saved', ['homeNet'], [''])
    await there({ homeNet: 'internet' })
    if (!(await soon(async () => !(await p.at('network').locator('.sr-unsaved').count())))) fail(where, 'the same on another device: still not saved')
    await there({ homeNet: '' })
    if (!(await soon(async () => (await r.getByRole('radio', { name: 'Whole internet' }).getAttribute('aria-checked')) === 'false'))) fail(where, 'back on another device: this one still shows the internet')

    // A secret: another value for it, removed, or added there meanwhile.
    const secrets = (body) => api('PUT', `/api/paddocks/${team}/secrets`, body)
    const names = async () => (await api('GET', `/api/paddocks/${team}/secrets`)).keys.join()
    r = await visit('secrets')
    let one = inner(p, 'secrets', 'ACME_KEY')
    await one.waitFor()
    await p.opened(one)
    await deaf(true)
    await secrets({ set: { ACME_KEY: 'theirs' } })
    const before = (await api('GET', `/api/paddocks/${team}/secrets`)).revs.ACME_KEY
    await one.getByLabel('New value').fill('mine')
    await save(one)
    if (!(await shows(elsewhere(one)))) fail(where, 'a secret replaced on another device: nothing is said')
    if ((await api('GET', `/api/paddocks/${team}/secrets`)).revs.ACME_KEY !== before) fail(where, 'a secret replaced on another device is replaced again')
    await button(one, 'Save mine instead').click()
    if (!(await soon(async () => (await api('GET', `/api/paddocks/${team}/secrets`)).revs.ACME_KEY !== before))) fail(where, 'my secret instead isn’t saved')
    r = await visit('secrets')
    const add = inner(p, 'secrets', 'Add a secret')
    await add.waitFor()
    await p.opened(add)
    await deaf(true)
    await secrets({ set: { ACME_REGION: 'eu', ACME_OTHER: 'x' } })
    const theirs = (await api('GET', `/api/paddocks/${team}/secrets`)).revs.ACME_REGION
    await add.getByLabel('Name').fill('ACME_REGION')
    await add.getByLabel('Value').fill('us')
    await save(add)
    if (!(await shows(add.getByText('There is one with this name already')))) fail(where, 'one added on another device meanwhile: that isn’t said')
    if ((await add.getByLabel('Name').inputValue()) !== 'ACME_REGION') fail(where, 'one added on another device meanwhile: what was typed is gone')
    if ((await api('GET', `/api/paddocks/${team}/secrets`)).revs.ACME_REGION !== theirs) fail(where, 'one added on another device meanwhile is given my value')
    if ((await names()) !== 'ACME_KEY,ACME_OTHER,ACME_REGION') fail(where, `the secrets are ${await names()}`)
    r = await visit('secrets')
    one = inner(p, 'secrets', 'ACME_OTHER')
    await one.waitFor()
    await p.opened(one)
    await deaf(true)
    await secrets({ set: { ACME_OTHER: 'y' } })
    p.page.once('dialog', (d) => d.accept())
    await button(one, 'Remove').click()
    if (!(await shows(toast(MEANWHILE)))) fail(where, 'a secret given another value on another device, removed: nothing is said')
    if (!(await names()).includes('ACME_OTHER')) fail(where, 'a secret given another value on another device is removed')

    // What I bring in, and my variables.
    const brought = async () => (await api('GET', `/api/paddocks/${team}/bring`)).items.filter((x) => x.on).map((x) => x.name).join()
    r = await visit('bring')
    await r.locator('.toggle').first().waitFor()
    await deaf(true)
    await api('PUT', `/api/paddocks/${team}/bring`, { mcp: ['erin-search', 'erin-tracker'] })
    await r.locator('.toggle', { hasText: 'erin-search' }).click()
    if (!(await shows(toast(MEANWHILE)))) fail(where, 'what I bring in, and another device’s change: nothing is said')
    if ((await brought()) !== 'erin-search,erin-tracker') fail(where, `brought in: ${await brought()}`)
    if (!(await r.locator('.toggle', { hasText: 'erin-tracker' }).locator('input').isChecked())) fail(where, 'what I bring in isn’t shown as it is now')
    r = await visit('env')
    await p.page.waitForFunction(() => document.querySelector('[data-at="env"] textarea')?.disabled === false)
    await deaf(true)
    await api('PUT', `/api/paddocks/${team}/env`, { env: 'B=2' })
    await r.locator('textarea').fill('A=1')
    await save(r)
    if (!(await shows(elsewhere(r)))) fail(where, 'my variables changed on another device: nothing is said')
    if ((await api('GET', `/api/paddocks/${team}/env`)).env.trim() !== 'B=2') fail(where, 'my variables: what another device saved is gone')
    if ((await r.locator('textarea').inputValue()) !== 'A=1') fail(where, 'my variables: what was typed is gone')

    // Not allowed any more while it waits to be saved: the row says so, and nothing is left of it.
    await api('PATCH', `/api/paddocks/${own}`, { allowConnectors: true })
    r = await visit('connectors', own)
    await r.locator('.toggle').click()
    await p.at('connectors').locator('.sr-unsaved').first().waitFor({ state: 'attached' })
    await api('PATCH', `/api/paddocks/${own}`, { allowConnectors: false })
    if (!(await shows(p.at('connectors').getByText('Not allowed')))) fail(where, 'not allowed any more, the row doesn’t say so')
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'not allowed any more, it still counts as not saved')

    // Deleted on another device while the page is open.
    const late = (await api('POST', '/api/paddocks', { name: 'Late', group: '', netAllow: [] })).id
    r = await visit('new-network', late)
    await r.getByLabel('Allowed hosts').fill('example.com')
    await api('DELETE', `/api/paddocks/${late}`)
    if (!(await shows(p.page.getByText('No such paddock (any more).')))) fail(where, 'deleted on another device, the page doesn’t say so')
    await p.page.evaluate(() => void (location.hash = '#/settings/paddocks'))
    await p.page.locator(`.set-main .sr-go[href="${page(own)}"]`).waitFor()
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'what was typed for a deleted one still counts as not saved')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** There and back, also from where it was before; what is typed stays; making one, and deleting it. */
  async function ways(browser, size) {
    const where = `paddock-ways, ${size}`
    const { srv, api, ids, own, team } = await stage(`qway${size[0]}`)
    const p = await open(browser, srv, size, 'erin')
    // From the topics to that row, opened; Back is on the row it was opened from.
    for (const [topic, at, id] of [['tools', 'bring', team], ['env', 'secrets', team], ['env', 'env', team], ['accounts', 'claude', team], ['accounts', 'codex', own], ['accounts', 'antigravity', own], ['accounts', 'opencode', own], ['github', 'github', own], ['behavior', 'home-answers', team]]) {
      await p.go(`#/settings/${topic}`)
      const row = p.page.locator(`.set-main .sr-go[href="${page(id, at)}"]`)
      await row.click()
      await drawn(p)
      if (!(await standsOut(p.page, [at]))) fail(where, `${topic}: it doesn't lead to the paddock's ${at}`)
      if ((await p.at(at).locator('.sr-btn').first().getAttribute('aria-expanded')) !== 'true') fail(where, `${topic}: the paddock's ${at} isn't open`)
      await p.page.goBack()
      await row.waitFor()
      if (!(await soon(() => row.evaluate((el) => el === document.activeElement), 2000))) fail(where, `${topic}: back from the paddock, the focus isn't on its row, but on ${await p.page.evaluate(() => document.activeElement?.outerHTML.slice(0, 200))}`)
    }
    // What isn't allowed leads to where one allows it, on the same page.
    await p.go(page(own))
    await drawn(p)
    for (const [at, to] of [['bring', 'allow'], ['connectors', 'allow-connectors']]) {
      await p.at(at).locator('.sr-go').click()
      if (!(await standsOut(p.page, [to]))) fail(where, `${at}: it doesn’t lead to ${to}`)
      await p.page.goBack()
      await drawn(p)
    }
    // To a project's network, and back.
    const its = p.page.locator(`.set-main .sr-go[href="#/p/${ids['client-web']}/settings?at=network"]`)
    await its.click()
    if (!(await standsOut(p.page, ['network']))) fail(where, 'a project of it doesn’t lead to its network')
    await p.page.goBack()
    await its.waitFor()
    // Where they were before.
    for (const [old, to] of [
      ['#/account/paddocks', '#/settings/paddocks'],
      [`#/account/paddocks/${team}`, page(team)],
      [`#/account/paddocks/${team}?at=secrets`, page(team)],
      ['#/account/paddocks?at=new-paddock', '#/settings/paddocks'],
    ]) {
      await p.go(old)
      if (!(await soon(() => p.page.evaluate((to) => location.hash === to, to)))) fail(where, `${old} leads to ${await p.page.evaluate(() => location.hash)}, not ${to}`)
      const at = old.split('?at=')[1]
      if (at && !(await standsOut(p.page, [at]))) fail(where, `${old}: ${at} doesn’t stand out`)
    }
    // Its own list, and what is typed: also what isn't saved in a choice of a few.
    await p.go('#/settings/paddocks')
    const inList = p.page.locator(`.set-main .sr-go[href="${page(team)}"]`)
    if (!/2 projects · Its Home: Allowlist only\s*acme-docs: Whole internet/.test(await inList.innerText())) fail(where, `the list says ${await inList.innerText()}`)
    await inList.click()
    await drawn(p)
    await p.opened(p.at('new-network'))
    await p.at('new-network').locator('textarea').fill('example.com')
    await p.opened(p.at('network'))
    await p.at('network').getByRole('radio', { name: 'Whole internet' }).click()
    await p.opened(p.at('secrets'))
    await p.opened(inner(p, 'secrets', 'Add a secret'))
    await inner(p, 'secrets', 'Add a secret').getByLabel('Name').fill('ACME_REGION')
    await inner(p, 'secrets', 'Add a secret').getByLabel('Value').fill('typed-value')
    for (const at of ['network', 'new-network', 'secrets']) {
      await p.at(at).locator('.sr-btn').first().click()
      if (!(await p.at(at).locator('.sr-btn').first().locator('.sr-unsaved').count())) fail(where, `${at}: closed, the row doesn’t say that something isn’t saved`)
    }
    const kept = await p.page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, history.state]))
    if (kept.includes('typed-value')) fail(where, 'the browser keeps the value of a secret that was typed')
    await p.page.goBack()
    await inList.waitFor()
    if (!(await inList.locator('.sr-unsaved').count())) fail(where, 'the list doesn’t say that something of the paddock isn’t saved')
    await inList.click()
    await drawn(p)
    for (const [at, value] of [['new-network', 'example.com'], ['network', 'Whole internet'], ['secrets', 'ACME_REGION']]) {
      await p.opened(p.at(at))
      if (at === 'secrets') await p.opened(inner(p, at, 'Add a secret'))
      const now = at === 'network' ? await p.at(at).locator('[role=radio][aria-checked=true]').innerText() : at === 'secrets' ? await inner(p, at, 'Add a secret').getByLabel('Name').inputValue() : await p.at(at).locator('textarea').inputValue()
      if (now.trim() !== value) fail(where, `${at}: back again, it is ${now}`)
    }
    // Once saved, the row says what it is, and there is nothing left to save.
    await save(p.at('new-network'))
    await save(inner(p, 'secrets', 'Add a secret'))
    await inner(p, 'secrets', 'ACME_REGION').waitFor()
    await button(p.at('network'), 'Undo').click()
    if (!(await soon(async () => !(await p.page.locator('.set-main .sr-unsaved').count())))) fail(where, 'all saved or undone, something still isn’t saved')
    if (!/^2 variables/.test(await p.at('secrets').locator('.sr-text').first().innerText())) fail(where, `saved, the row says ${await p.at('secrets').locator('.sr-text').first().innerText()}`)

    // Making one: what is typed stays, and it opens the page of it; from there Back is the list.
    await p.go('#/settings/paddocks')
    const make = p.at('new-paddock')
    await p.opened(make)
    if (await button(make, 'Make the paddock').isEnabled()) fail(where, 'one without a name can be made')
    await make.getByLabel('Name', { exact: true }).fill('Client B')
    await p.page.evaluate(() => void (location.hash = '#/settings/look'))
    await p.at('theme').waitFor()
    await p.page.goBack()
    if (!(await make.locator('.sr-btn .sr-unsaved').count().then(async (n) => n || (await soon(() => make.locator('.sr-btn .sr-unsaved').count(), 2000))))) fail(where, 'a new one that was typed isn’t said not to be saved')
    await p.opened(make)
    if ((await make.getByLabel('Name', { exact: true }).inputValue()) !== 'Client B') fail(where, 'a new one that was typed is gone')
    await button(make, 'Make the paddock').click()
    await p.page.getByRole('heading', { name: 'Client B' }).waitFor()
    await drawn(p)
    const id = (await api('GET', '/api/state')).paddocks.find((x) => x.name === 'Client B').id
    if (!p.page.url().endsWith(page(id))) fail(where, `made, it leads to ${p.page.url()}`)
    const last = await p.page.locator('.set-main .sr[data-at]').last().getAttribute('data-at')
    if (last !== 'delete') fail(where, `the last one on the page is ${last}`)
    // Deleted, Back isn't on what is gone.
    p.page.once('dialog', (d) => d.accept())
    await p.at('delete').getByRole('button').click()
    await inList.waitFor()
    if (await p.page.locator(`.set-main .sr-go[href="${page(id)}"]`).count()) fail(where, 'deleted, it is still in the list')
    if (!/#\/settings\/paddocks$/.test(p.page.url())) fail(where, `deleted, it leads to ${p.page.url()}`)
    if (await make.locator('.sr-unsaved').count()) fail(where, 'made, the row to make one still says that it isn’t saved')
    // Its Home, and from a project's settings to the page.
    await p.go(page(own))
    await drawn(p)
    await p.page.getByRole('button', { name: 'Open Home · Client A' }).click()
    if (!(await soon(() => /#\/p\/[^/]+$/.test(p.page.url())))) fail(where, `its Home: ${p.page.url()}`)
    await p.go(`#/p/${ids['client-web']}/settings?at=paddock`)
    await p.at('paddock').getByText('Manage paddocks').click()
    if (!(await soon(() => /#\/settings\/paddocks/.test(p.page.url())))) fail(where, `from a project: ${p.page.url()}`)
    await p.ctx.close()

    // Nobody has any yet: what they are for, and the way to make one.
    const none = await open(browser, srv, size, 'alice')
    await none.go('#/settings/paddocks')
    if (!(await shows(none.page.getByText('No paddocks yet')))) fail(where, 'without any, it isn’t said that there are none')
    if ((await none.at('new-paddock').locator('.sr-btn').getAttribute('aria-expanded')) !== 'true') fail(where, 'without any, the way to make one isn’t open')
    await none.ctx.close()
    console.log(where + ': done')
  }

  /** Late answers move nothing, and closed rows ask for no more than what they say. */
  async function steady(browser, size) {
    const where = `paddock-steady, ${size}`
    const { srv, api, team, own } = await stage(`qste${size[0]}`)
    const uid = (await api('GET', '/api/state')).me.id
    const visit = async (slow) => {
      const p = await open(browser, srv, size, 'erin', { init: `localStorage.setItem('collie.start.${uid}', 'hidden')`, workers: false })
      const got = []
      p.page.on('request', (r) => /\/api\//.test(r.url()) && got.push(new URL(r.url()).pathname + new URL(r.url()).search))
      // (As seen from the first one: the page may be scrolled.)
      const places = () => p.page.locator('.set-main .sr').evaluateAll((l) => l.map((e) => [e.dataset.at, Math.round(e.getBoundingClientRect().top - l[0].getBoundingClientRect().top), e.offsetHeight].join(' ')).join('\n'))
      let answer
      const held = new Promise((ok) => (answer = ok))
      if (slow) await p.page.route(slow, async (r) => (await held, r.continue().catch(() => {})))
      await p.go(page(team))
      return { ...p, got, places, answer }
    }
    const late = async (slow) => {
      const p = await visit(slow)
      await p.page.locator('.set-main .spinner').first().waitFor()
      await sleep(400)
      if (await p.page.locator('.set-main .sr').count()) fail(where, `${slow}: some rows are there before it is known what they say`)
      p.answer()
      await drawn(p)
      const first = await p.places()
      await sleep(500)
      const then = await p.places()
      if (first !== then) fail(where, `${slow}: the rows move:\n${first}\n→\n${then}`)
      await p.ctx.close()
    }
    const once = async () => {
      const p = await visit()
      await drawn(p)
      await sleep(500)
      const own = p.got.filter((x) => x.includes(team) || /\/api\/me\/(github|home)/.test(x))
      const again = [...new Set(own.filter((x, i) => own.indexOf(x) !== i))]
      if (again.length) fail(where, `asked for more than once: ${again.join(', ')}`)
      for (const x of ['/env', '/secrets', '/owners', '/github', '/github/members', '/secrets']) if (own.some((y) => y.endsWith(team + x))) fail(where, `a closed row asks for ${x}`)
      if (await p.page.evaluate(() => document.documentElement.scrollWidth > innerWidth || document.querySelector('.set-main').scrollWidth > document.querySelector('.set-main').clientWidth)) fail(where, 'the page scrolls sideways')
      const low = await p.page.locator('.set-main .sr-btn').evaluateAll((l) => l.filter((e) => e.offsetHeight < 44).length)
      if (low) fail(where, `${low} rows are lower than 44px`)
      // Opened, what a row loads moves nothing above it; and another device's change moves nothing at all.
      const top = () => p.at('allow').evaluate((e) => Math.round(e.getBoundingClientRect().top - document.querySelector('.set-main .sr').getBoundingClientRect().top))
      const was = await top()
      await p.opened(p.at('secrets'))
      await p.at('secrets').locator('.sb-rows .sr').first().waitFor()
      if ((await top()) !== was) fail(where, 'a row that is opened moves those above it')
      await api('PATCH', `/api/paddocks/${team}`, { githubFitOnly: true, allowConnectors: false })
      await p.at('github-rule').getByText('Only those that fit').waitFor()
      await sleep(300)
      // (A row that says something longer now may take one more line: that is all.)
      const moved = (await top()) - was
      if (Math.abs(moved) > 40) fail(where, `another device’s change moves the rows by ${moved}px`)
      await p.ctx.close()
    }
    /** One that never answers: the page is there without it. */
    const never = async () => {
      const p = await visit()
      await p.page.route(`**/api/paddocks/${own}/plugins`, () => {})
      await p.go(page(own))
      if (!(await shows(p.page.locator('.set-main .sb').first()))) fail(where, 'one answer that doesn’t come keeps the page from showing')
      await p.ctx.close()
    }
    /** Those that fail: said in their rows, and the others work. */
    const failed = async () => {
      const p = await open(browser, srv, size, 'erin', { init: `localStorage.setItem('collie.start.${uid}', 'hidden')`, workers: false })
      for (const x of ['bring', 'secrets', 'sign-ins']) await p.page.route(`**/api/paddocks/${team}/${x}`, (r) => r.fulfill({ status: 500, json: { error: 'no' } }))
      await p.go(page(team, 'secrets'))
      await drawn(p)
      if (!(await shows(p.at('secrets').getByText('This can’t be read right now.')))) fail(where, 'secrets that can’t be read: it isn’t said')
      await p.opened(p.at('bring'))
      if (!(await shows(p.at('bring').getByText('This can’t be read right now.')))) fail(where, 'what is brought in can’t be read: it isn’t said')
      await p.opened(p.at('name'))
      await p.at('name').getByLabel('Name').fill('Acme Inc.')
      await save(p.at('name'))
      if (!(await soon(async () => (await api('GET', '/api/state')).paddocks.some((x) => x.name === 'Acme Inc.')))) fail(where, 'some can’t be read, and the others can’t be saved')
      await p.ctx.close()
    }
    await Promise.all([once(), never()])
    await failed()
    for (const slow of [/\/api\/paddocks\/[^/]+\/env/, /\/api\/paddocks\/[^/]+\/bring/, /\/api\/paddocks\/[^/]+\/plugins/, '**/api/me/claude/accounts', '**/api/me/github', '**/api/me/github/used', '**/api/me/home-answers']) await late(slow)
    console.log(where + ': done')
  }

  /** The rules for its Home, one by one: the others, here and elsewhere, stay as they are. */
  async function rules(browser, size) {
    const where = `paddock-rules, ${size}`
    const { srv, api, ids, own, team } = await stage(`qrul${size[0]}`)
    await setRules(api, '', [['Outside.']])
    await setRules(api, own, [['Everywhere.'], ['In client-web.', ids['client-web']]])
    const all = async () => (await api('GET', '/api/me/home-answers')).rules
    const like = async (what, wanted) => {
      const got = (await all()).map((r) => `${r.text}|${r.project || 'all'}|${r.paddock || 'out'}`).sort().join('\n')
      if (got !== wanted.sort().join('\n')) fail(where, `${what}:\n${got}`)
    }
    const p = await open(browser, srv, size, 'erin', { init: sockets, workers: false })
    const rule = (name) => inner(p, 'home-answers', name)
    await p.go(page(own, 'home-answers'))
    await rule('In client-web\\.').waitFor()
    for (const x of ['Outside\\.', 'Like erin-rule\\.']) if (await rule(x).count()) fail(where, `${x} is on the page of another Home’s`)
    // Meanwhile, on another device, which this page hasn't heard of: one more, and another one changed.
    await p.page.evaluate(() => void (window.__deaf = true))
    await api('POST', '/api/me/home-answers', { paddock: own, text: 'From the phone.', project: '' })
    const other = (await all()).find((r) => r.text === 'Everywhere.')
    await api('PUT', `/api/me/home-answers/${other.id}`, { text: 'Everywhere here.', project: '', was: { text: 'Everywhere.', project: '' } })
    await p.opened(rule('In client-web\\.'))
    await rule('In client-web\\.').locator('textarea').fill('Only there.')
    await save(rule('In client-web\\.'))
    await rule('Only there\\.').waitFor()
    const kept = ['Outside.|all|out', `Like erin-rule.|all|${team}`, `From the phone.|all|${own}`, `Everywhere here.|all|${own}`]
    await like('one rule saved', [...kept, `Only there.|${ids['client-web']}|${own}`])
    // The same one changed there: what it is now, and mine isn't put over it.
    await p.opened(rule('Only there\\.'))
    const there = (await all()).find((r) => r.text === 'Only there.')
    await api('PUT', `/api/me/home-answers/${there.id}`, { text: 'From the phone, too.', project: ids['client-web'], was: { text: 'Only there.', project: ids['client-web'] } })
    await rule('Only there\\.').locator('textarea').fill('Mine.')
    await save(rule('Only there\\.'))
    if (!(await shows(p.at('home-answers').getByText(ELSEWHERE)))) fail(where, 'a rule changed on another device: nothing is said')
    await like('refused', [...kept, `From the phone, too.|${ids['client-web']}|${own}`])
    await button(p.at('home-answers'), 'Keep that one').click()
    // A new one covers what one chooses, and nothing before that.
    await p.opened(rule('Add a rule'))
    await rule('Add a rule').locator('textarea').fill('Another one.')
    if (await button(rule('Add a rule'), 'Save').isEnabled()) fail(where, 'a new rule can be saved without what it covers')
    const offered = await rule('Add a rule').locator('option').allInnerTexts()
    if (offered.join() !== 'Choose…,All projects in this paddock,client-web') fail(where, `a rule may cover ${offered.join(', ')}`)
    // (Typed, and left: the lists say so; and it is the paddock's.)
    await rule('Add a rule').locator('select').selectOption('')
    await p.page.evaluate(() => void (location.hash = '#/settings/behavior'))
    const listed = p.page.locator(`.set-main .sr-go[href="${page(own, 'home-answers')}"]`)
    await listed.waitFor()
    if (!(await listed.locator('.sr-unsaved').count())) fail(where, 'How agents work doesn’t say that a rule isn’t saved')
    await p.page.goBack()
    await p.opened(p.at('home-answers'))
    await p.opened(rule('Add a rule'))
    if ((await rule('Add a rule').locator('textarea').inputValue()) !== 'Another one.') fail(where, 'the rule that was typed is gone')
    await save(rule('Add a rule'))
    await rule('Another one\\.').waitFor()
    await like('a new one', [...kept, `From the phone, too.|${ids['client-web']}|${own}`, `Another one.|all|${own}`])
    // Deleting asks, and takes that one alone.
    await p.opened(rule('Another one\\.'))
    const asked = []
    const answer = (yes) => p.page.once('dialog', (d) => (asked.push(d.message()), yes ? d.accept() : d.dismiss()))
    answer(false)
    await button(rule('Another one\\.'), 'Delete').click()
    await sleep(300)
    await like('not deleted after all', [...kept, `From the phone, too.|${ids['client-web']}|${own}`, `Another one.|all|${own}`])
    answer(true)
    await button(rule('Another one\\.'), 'Delete').click()
    await rule('Another one\\.').waitFor({ state: 'detached' })
    if (asked.length !== 2) fail(where, `deleting asks ${asked.length} times of 2`)
    await like('deleted', [...kept, `From the phone, too.|${ids['client-web']}|${own}`])
    await p.ctx.close()
    console.log(where + ': done')
  }

  return { 'paddock-roles': roles, 'paddock-devices': devices, 'paddock-ways': ways, 'paddock-steady': steady, 'paddock-rules': rules }
}
