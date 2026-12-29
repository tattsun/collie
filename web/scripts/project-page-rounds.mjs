// A project's settings in a real browser, for settings-browser-check.mjs:
// who can change what on the page, two devices at once, projects of another
// server, and the ways to the page and back. (What each change asks first
// and sends: project-rounds.mjs.)
import path from 'node:path'
import { sleep } from '../../tools/demo/common.mjs'
import { hear, sockets } from './project-rounds.mjs'
import { roundTools, setRules } from './settings-rounds.mjs'

export function projectPageRounds({ opt, sizes, fail, standsOut, server, bin, podman, work }) {
  const { open, soon, shows } = roundTools({ opt, sizes, fail })
  const settings = (id, at) => `#/p/${id}/settings${at ? '?at=' + at : ''}`
  const button = (r, name) => r.getByRole('button', { name, exact: true })
  const save = (r) => button(r, 'Save').click()

  /** alice (an admin) with projects of her own, one of them in a paddock, and
   *  a group's: erin owns it, bob and frank (an admin) are in it. */
  async function stage(name) {
    const srv = await server(name, bin, { names: ['alice', 'bob', 'erin', 'frank'], args: ['--podman', podman], projects: ['shop', 'site', 'client-web', 'acme-app', 'notes'] })
    const api = (...a) => srv.api('alice', ...a)
    const people = Object.fromEntries((await api('GET', '/api/admin/users')).users.map((u) => [u.name, u.id]))
    await api('PATCH', `/api/admin/users/${people.frank}`, { admin: true })
    const g = await api('POST', '/api/groups', { name: 'acme' })
    for (const [who, role] of [['erin', 'owner'], ['bob', 'member'], ['frank', 'member']]) await api('POST', `/api/groups/${g.id}/members`, { user: who, role })
    const ids = {}
    for (const [x, runtime, extra] of [['shop', 'container'], ['site', 'host'], ['client-web', 'container'], ['acme-app', 'container', { group: g.id }], ['notes', 'container']]) ids[x] = (await api('POST', '/api/projects', { kind: 'existing', path: path.join(work, name, 'projects', x), runtime, ...extra })).id
    const pd = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    await api('POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd, githubOwners: [] })
    await api('PATCH', `/api/projects/${ids['client-web']}`, { network: 'allowlist', netAllow: ['example.com'] })
    await api('PATCH', `/api/projects/${ids['acme-app']}`, { memory: '2g', nested: true, checkCommand: 'npm test' })
    await api('PUT', `/api/projects/${ids['acme-app']}/env`, { env: 'ACME_KEY=not-for-members' })
    const project = async (x) => (await api('GET', '/api/state')).projects.find((p) => p.id === ids[x])
    return { srv, api, ids, pd, project }
  }
  const drawn = (p) => p.page.locator('.psettings .sb').first().waitFor()

  /** Who can change what, on whose project: each row, and what it has to change it by. */
  async function roles(browser, size) {
    const where = `project-roles, ${size}`
    const { srv, api, ids } = await stage(`prole${size[0]}`)
    const image = (await api('POST', '/api/admin/images', { name: 'Tools', containerfile: 'RUN true' })).id
    await api('PATCH', `/api/projects/${ids['acme-app']}`, { image })
    ids.own = (await srv.api('bob', 'POST', '/api/projects', { kind: 'new', name: 'own', runtime: 'container' })).id
    // text: only says it. Else what is in it, once it is opened.
    const all = {
      claude: '', secrets: 'Project secrets, Undo, Save', plugins: 'Search the plugin directory, or type name@marketplace, Add, name, owner/repo · https://…, Add, Undo, Save', skills: 'link', 'home-answers': 'rules', paddock: 'Paddock',
      runtime: 'Isolated container, Directly on the server', network: 'Internet, Allowlist only', containers: 'Stop everything, Kill now', limits: 'Memory, CPUs, Processes, Undo, Save',
      image: 'Agent image', nested: 'Allow containers inside (Podman)', 'clean-check': 'Check command, Undo, Save', 'issue-key': 'Issue key, Undo, Save', 'remove-project': 'link',
    }
    const ADMINS = 'text: Admins change this'
    const notAdmin = { ...all, runtime: ADMINS, limits: ADMINS, nested: ADMINS }
    const OWNERS = 'text: The project’s owner manages this setting.'
    const member = { ...notAdmin, secrets: '', plugins: '', containers: 'Stop mine, Kill mine now', network: OWNERS, image: OWNERS, paddock: undefined, 'clean-check': '', 'issue-key': '', 'remove-project': undefined }
    const BOTH = 'text: An owner of its group who is an admin changes this'
    for (const [who, name, wanted] of [
      ['alice', 'acme-app', all],
      ['alice', 'site', { claude: all.claude, secrets: all.secrets, paddock: all.paddock, 'home-answers': 'rules', runtime: all.runtime, 'clean-check': all['clean-check'], 'issue-key': all['issue-key'], 'remove-project': 'link' }],
      ['erin', 'acme-app', notAdmin],
      ['bob', 'own', { ...notAdmin, nested: undefined }],
      ['bob', 'acme-app', member],
      ['frank', 'acme-app', { ...member, runtime: BOTH, limits: BOTH, nested: BOTH, containers: all.containers }],
    ]) {
      const p = await open(browser, srv, size, who)
      const heard = []
      p.page.on('response', async (r) => r.url().includes('/api/') && heard.push(await r.text().catch(() => '')))
      await p.go(settings(ids[name]))
      await drawn(p)
      const rows = p.page.locator('.psettings [data-at]')
      const got = {}
      for (const row of await rows.all()) {
        const at = await row.getAttribute('data-at')
        if (await row.locator('.sr-go').count()) got[at] = 'link'
        else if (!(await row.locator('.sr-btn').count())) got[at] = 'text: ' + (await row.locator('.sr-sub').innerText())
        else {
          await p.opened(row)
          await soon(async () => !(await row.locator('.spinner').count()) && !(await row.locator('textarea:disabled').count()))
          got[at] = await row.locator('.sr-body').first().evaluate((body) => {
            const name = (e) => e.getAttribute('aria-label') || (e.labels?.[0]?.querySelector('.field-l') || e.labels?.[0] || e).textContent.replace(/For projects that run.*/, '').trim() || e.placeholder
            return [...body.querySelectorAll('input, textarea, select, button')].map(name).join(', ')
          })
        }
      }
      // (Those have rounds of their own.)
      if (got['home-answers']) got['home-answers'] = 'rules'
      for (const at of new Set([...Object.keys(wanted), ...Object.keys(got)])) if (at !== 'github' && wanted[at] !== got[at]) fail(where, `${who}, ${name}, ${at}: ${JSON.stringify(got[at])}, not ${JSON.stringify(wanted[at])}`)
      if (who === 'bob' && name === 'acme-app') for (const [i, text] of [...heard, await p.page.content()].entries()) if (text.includes('not-for-members')) fail(where, `a member gets the value of a secret (${i < heard.length ? 'in an answer' : 'on the page'})`)
      if (who !== 'bob' || name !== 'acme-app') if (heard.some((x) => x.includes('not-for-members')) !== (name === 'acme-app' && who !== 'frank')) fail(where, `${who}: who manages the project gets its secrets, and nobody else`)
      await p.ctx.close()
    }
    // Nobody else's.
    const p = await open(browser, srv, size, 'bob')
    await p.go(settings(ids.shop))
    if (!(await shows(p.page.getByText('Project not found.')))) fail(where, 'a project one can’t see: it isn’t said that there is none')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Two devices at once. deaf: this one hasn't heard from the server of what the other did. */
  async function devices(browser, size) {
    const where = `project-devices, ${size}`
    const { srv, api, ids, project } = await stage(`pdev${size[0]}`)
    const there = (body) => api('PATCH', `/api/projects/${ids.shop}`, body)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const deaf = (v) => p.page.evaluate((v) => void (window.__deaf = v), v)
    const visit = async (at) => {
      await p.go(settings(ids.shop, at))
      await drawn(p)
      return p.at(at)
    }
    const is = async (what, keys, wanted) => {
      const now = await project('shop')
      const got = JSON.stringify(keys.map((k) => now[k] ?? ''))
      if (got !== JSON.stringify(wanted)) fail(where, `${what}: ${keys} are ${got}, not ${JSON.stringify(wanted)}`)
    }
    const elsewhere = (r) => r.getByText('This was changed on another device while you were typing. It is now:')

    // Typed, and saved elsewhere meanwhile: what that is, and which of both it is to be.
    let r = await visit('limits')
    await r.getByLabel('Memory').fill('8g')
    await there({ memory: '3g', cpus: '3' })
    if (!(await shows(elsewhere(r)))) fail(where, 'memory changed on another device: nothing is said')
    if (!/Memory: 3g/.test(await r.locator('.sr-now').innerText())) fail(where, `what it is now: ${await r.locator('.sr-now').innerText()}`)
    if ((await r.getByLabel('Memory').inputValue()) !== '8g') fail(where, 'what was typed is gone')
    if ((await r.getByLabel('CPUs').inputValue()) !== '3') fail(where, 'a field nothing was typed into doesn’t show what another device saved')
    await is('before one has chosen', ['memory', 'cpus'], ['3g', '3'])
    await button(r, 'Keep that one').click()
    if ((await r.getByLabel('Memory').inputValue()) !== '3g') fail(where, 'keeping that one doesn’t show it')
    await r.getByLabel('Memory').fill('8g')
    await there({ memory: '4g' })
    await elsewhere(r).waitFor()
    await button(r, 'Save mine instead').click()
    await elsewhere(r).waitFor({ state: 'detached' })
    await soon(async () => (await project('shop')).memory === '8g')
    await is('mine instead', ['memory', 'cpus'], ['8g', '3'])

    // Not heard of: the server says so, and takes nothing.
    r = await visit('limits')
    await deaf(true)
    await there({ memory: '1g' })
    await r.getByLabel('Memory').fill('6g')
    await r.getByLabel('Processes').fill('99')
    await save(r)
    if (!(await shows(elsewhere(r)))) fail(where, 'memory changed on another device, unheard of: nothing is said')
    await is('refused', ['memory', 'pids'], ['1g', ''])
    // What the other changed besides is left as it is.
    r = await visit('limits')
    await deaf(true)
    await there({ network: 'allowlist', netAllow: ['example.com'], checkCommand: 'npm test', nested: true })
    await r.getByLabel('Memory').fill('5g')
    await save(r)
    await soon(async () => (await project('shop')).memory === '5g')
    await is('the others', ['memory', 'cpus', 'network', 'netAllow', 'checkCommand', 'nested'], ['5g', '3', 'allowlist', ['example.com'], 'npm test', true])

    // One of a few.
    r = await visit('network')
    await deaf(true)
    await there({ network: '' })
    await r.getByLabel('Hosts agents may reach').fill('example.com\nexample.org')
    await there({ netAllow: ['example.com', 'example.net'] })
    await save(r)
    if (!(await shows(elsewhere(r)))) fail(where, 'hosts changed on another device: nothing is said')
    await is('hosts', ['netAllow'], [['example.com', 'example.net']])
    await button(r, 'Save mine instead').click()
    await soon(async () => (await project('shop')).netAllow[1] === 'example.org')
    await is('my hosts instead', ['netAllow', 'network'], [['example.com', 'example.org'], ''])

    // Allowing one more adds it to what the list is by then, and to what is typed.
    await there({ network: 'allowlist', netAllow: ['example.com'] })
    await p.page.route(`**/api/projects/${ids.shop}/network`, (x) => x.fulfill({ json: { recent: [{ host: 'registry.example.com', port: 443, blocked: 'list', count: 3, last: Date.now() }] } }))
    r = await visit('network')
    await r.getByLabel('Hosts agents may reach').fill('example.com\nexample.org')
    await button(r, 'Allow').waitFor()
    await deaf(true)
    await there({ netAllow: ['example.com', 'example.net'] })
    await button(r, 'Allow').click()
    await soon(async () => (await project('shop')).netAllow.length === 3)
    await is('one more host', ['netAllow'], [['example.com', 'example.net', 'registry.example.com']])
    if ((await r.getByLabel('Hosts agents may reach').inputValue()) !== 'example.com\nexample.org\nregistry.example.com') fail(where, `what is typed: ${await r.getByLabel('Hosts agents may reach').inputValue()}`)
    await button(r, 'Undo').click()

    // Saved as it is tapped: changed meanwhile, it isn't, and shows what it is.
    await there({ network: '', netAllow: [] })
    r = await visit('network')
    await deaf(true)
    await there({ netAllow: ['example.net'] })
    await r.getByRole('radio', { name: 'Allowlist only' }).click()
    if (!(await shows(p.page.locator('.toast').getByText('This was changed on another device meanwhile.')))) fail(where, 'a choice, and another device’s change: nothing is said')
    await is('the network', ['network', 'netAllow'], ['', ['example.net']])
    if (!(await r.getByRole('radio', { name: 'Internet' }).getAttribute('aria-checked').then((x) => x === 'true'))) fail(where, 'not saved, the choice stays')

    // Moved onto the server meanwhile: its walls are gone, and what was typed for them.
    r = await visit('limits')
    await r.getByLabel('Memory').fill('8g')
    await p.at('limits').locator('.sr-unsaved').waitFor({ state: 'attached' })
    await there({ runtime: 'host' })
    await r.waitFor({ state: 'detached' })
    await p.page.evaluate(() => void (location.hash = '#/settings/projects'))
    await p.page.locator(`.set-main .sr-go[href="${settings(ids.shop)}"]`).waitFor()
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'something typed for a row that is gone still counts as not saved')
    await there({ runtime: 'container' })

    // The rest of the page.
    for (const [at, field, value, change, now] of [
      ['secrets', 'Project secrets', 'A=1', () => api('PUT', `/api/projects/${ids.shop}/env`, { env: 'B=2' }), async () => (await api('GET', `/api/projects/${ids.shop}/env`)).env.trim() === 'B=2'],
      ['clean-check', 'Check command', 'make', () => there({ checkCommand: 'go test' }), async () => (await project('shop')).checkCommand === 'go test'],
      ['issue-key', 'Issue key', 'ONE', () => api('PUT', `/api/issue-keys/${ids.shop}`, { key: 'TWO' }), async () => (await api('GET', `/api/issue-keys/${ids.shop}`)).key === 'TWO'],
    ]) {
      r = await visit(at)
      await deaf(true)
      await p.page.waitForFunction((at) => document.querySelector(`[data-at="${at}"] :is(textarea, input)`)?.disabled === false, at)
      await change()
      await r.getByLabel(field, { exact: true }).fill(value)
      await save(r)
      if (!(await shows(elsewhere(r)))) fail(where, `${at} changed on another device: nothing is said`)
      if (!(await now())) fail(where, `${at}: what another device saved is gone`)
      if ((await r.getByLabel(field, { exact: true }).inputValue()) !== value) fail(where, `${at}: what was typed is gone`)
      await button(r, 'Keep that one').click()
    }
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** A project another server runs, offered here: as that server's, GPUs too. */
  async function another(browser, size) {
    const where = `project-elsewhere, ${size}`
    const { srv, ids, project } = await stage(`pels${size[0]}`)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const gpu = 'nvidia.com/gpu=0'
    const far = { ...(await project('shop')), id: 'far', name: 'far-shop', elsewhere: { name: 'Second server', gpus: [gpu, 'nvidia.com/gpu=1'] } }
    const sent = []
    let answer = (r, now) => r.fulfill({ json: now })
    await p.page.route(/\/api\/(projects|issue-keys)\/far\b/, async (r) => {
      const at = new URL(r.request().url()).pathname
      if (r.request().method() !== 'GET') {
        const body = r.request().postDataJSON()
        sent.push(`${r.request().method()} ${at} ${JSON.stringify(body)}`)
        const { was, ...set } = body
        return answer(r, { ...far, ...set })
      }
      if (at.endsWith('/runtime')) return r.fulfill({ json: { sandbox: { available: true, ready: true, memory: '6g', cpus: '3', pids: 700, images: [], netSuggested: ['example.com'] }, agents: {} } })
      if (at.endsWith('/env')) return r.fulfill({ json: { keys: [], env: '' } })
      if (at.endsWith('/container')) return r.fulfill({ json: [] })
      if (at.endsWith('/effective')) return r.fulfill({ json: { plugins: [] } })
      return r.fulfill({ status: 404, json: { error: 'not found' } })
    })
    const visit = async (at) => {
      await p.go('#/settings')
      await hear(p, { t: 'project', project: far })
      await p.page.evaluate((h) => void (location.hash = h), settings('far', at))
      await drawn(p)
      return at && p.at(at)
    }
    let r = await visit('gpu')
    // What it may take is that server's; walls are this one's, and its paddocks aren't there.
    if (!/6 GB · 3 CPUs/.test(await p.at('limits').innerText())) fail(where, `the limits aren't that server's: ${await p.at('limits').innerText()}`)
    for (const at of ['paddock', 'issue-key']) if (await p.at(at).count()) fail(where, `a row for its ${at}`)
    const pick = r.locator('select')
    if ((await pick.locator('option').allTextContents()).join() !== `None,${gpu},nvidia.com/gpu=1`) fail(where, `the GPUs: ${await pick.locator('option').allTextContents()}`)
    // Giving it one takes Save, and the passkey if the server says so; left, it has none.
    await pick.selectOption(gpu)
    if (sent.length) fail(where, `a GPU is given without Save: ${sent}`)
    answer = (x) => x.fulfill({ status: 403, json: { error: 'Confirm it’s you first.', reauth: true } })
    await save(r)
    const verify = p.page.getByText('Confirm it’s you')
    await verify.first().waitFor()
    await p.page.getByRole('dialog').filter({ has: verify }).getByRole('button', { name: 'Cancel' }).click()
    if (!(await soon(async () => (await pick.inputValue()) === ''))) fail(where, 'the check left, the GPU still seems to be chosen')
    if (await button(r, 'Save').count()) fail(where, 'the check left, there is still something to save')
    answer = (x, now) => x.fulfill({ json: now })
    await pick.selectOption(gpu)
    await save(r)
    await p.page.locator('.toast').getByText('Saved').first().waitFor()
    // None: at once.
    await pick.selectOption('')
    if (!(await soon(async () => sent.length === 3))) fail(where, 'taking the GPU away takes more than choosing None')
    const patch = (body) => `PATCH /api/projects/far ${JSON.stringify(body)}`
    if (sent.join('\n') !== [patch({ gpu, was: { gpu: '' } }), patch({ gpu, was: { gpu: '' } }), patch({ gpu: '', was: { gpu } })].join('\n')) fail(where, `it sends\n${sent.join('\n')}`)
    // The other choices are sent alone too.
    sent.length = 0
    r = await visit('limits')
    await r.getByLabel('Processes').fill('99')
    await save(r)
    await soon(async () => sent.length === 1)
    r = await visit('nested')
    await r.locator('.toggle').click()
    await save(r)
    await soon(async () => sent.length === 2)
    if (sent.join('\n') !== [patch({ pids: 99, was: { pids: 0 } }), patch({ nested: true, was: { nested: false } })].join('\n')) fail(where, `it sends\n${sent.join('\n')}`)
    // In the list, with where it is.
    await p.page.evaluate(() => void (location.hash = '#/settings/projects'))
    const row = p.page.locator(`.set-main .sr-go[href="${settings('far')}"]`)
    await row.waitFor()
    if (!(await row.innerText()).includes('Second server')) fail(where, `in the list: ${await row.innerText()}`)
    if ((await p.page.locator(`.set-main .sr-go[href="${settings(ids.shop)}"]`).count()) !== 1) fail(where, 'the project of this server isn’t in the list')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** One that another server runs, in the lists of what is used where, and
   *  what is said of what that server can't tell: that it isn't known. */
  async function away(browser, size) {
    const where = `project-offline, ${size}`
    const { srv, api, ids, project } = await stage(`poff${size[0]}`)
    await api('PUT', `/api/projects/${ids.shop}/env`, { env: 'SHOP_KEY=123' })
    for (const name of ['Personal', 'Work']) await api('POST', '/api/me/claude/token', { token: `sk-ant-oat01-${name}`, name, new: true })
    const work = (await api('GET', '/api/me/claude/accounts')).accounts.find((a) => a.name === 'Work').id
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const far = (offline, more) => project('shop').then((x) => ({ ...x, id: 'far', name: 'far-shop', memory: '', cpus: '', pids: 0, ...more, elsewhere: { name: 'Second server', offline } }))
    let offline = true
    let levels = {}
    // (One that is slow to answer, and one that can't.)
    let slow = null
    let broken = ''
    await p.page.route(/\/api\/projects\/far\b/, (r) => {
      const at = new URL(r.request().url()).pathname
      if (offline) return r.fulfill({ status: 503, json: { error: 'the server is offline' } })
      if (broken && at.endsWith(broken)) return r.fulfill({ status: 500, json: { error: 'no' } })
      if (slow && at.endsWith('/env')) return slow.then(() => r.fulfill({ json: { keys: ['FAR_KEY'], env: '' } }))
      if (at.endsWith('/runtime')) return r.fulfill({ json: { sandbox: { available: true, ready: true, memory: '6g', images: [] }, agents: {} } })
      if (at.endsWith('/env')) return r.fulfill({ json: { keys: ['FAR_KEY'], env: '' } })
      if (at.endsWith('/container')) return r.fulfill({ json: [] })
      return r.fulfill({ json: { plugins: [] } })
    })
    // What I chose for it is this server's to know, as it would be there.
    const answers = (glob, f) => p.page.route(glob, async (r) => {
      const res = await r.fetch()
      await r.fulfill({ response: res, json: f(await res.json()) })
    })
    let account = work
    let conn = 'c2'
    await answers('**/api/me/claude/accounts', (v) => ({ ...v, projects: { ...v.projects, far: account } }))
    await answers('**/api/me/github', (v) => ({ ...v, conns: [{ id: 'c1', label: 'alice', login: 'alice', connectedAt: 1 }, { id: 'c2', label: 'Acme', login: 'alice', connectedAt: 2 }], default: 'c1', projects: { far: conn } }))
    await answers('**/api/settings/tools', (v) => ({ ...v, ...levels, projects: { ...v.projects, ...levels.projects } }))
    const visit = async (hash, project) => {
      await p.go('#/settings/look')
      // (Its rows are there once the page has heard what there is.)
      await p.page.locator('.set-main .sb').first().waitFor()
      await hear(p, { t: 'project', project })
      await p.page.evaluate((h) => void (location.hash = h), hash)
    }

    // On its page: neither as usual nor none, where nobody knows.
    const UNREAD = 'Can’t be read right now (offline)'
    const sub = async (at) => (await p.at(at).locator('.sr-head').innerText()).split('\n').slice(1).join(' ')
    const value = (at) => p.at(at).locator('.sr-text').innerText()
    const says = async (what, at, wanted) => {
      const got = [await sub(at), await value(at)]
      if (got.join() !== wanted.join()) fail(where, `${what}, ${at}: ${JSON.stringify(got)}, not ${JSON.stringify(wanted)}`)
    }
    await visit(settings('far'), await far(true))
    await drawn(p)
    for (const at of ['secrets', 'plugins', 'containers', 'limits']) await says('offline', at, [UNREAD, ''])
    const THERE = 'Runs on Second server: a variable used there instead isn’t shown'
    await says('offline', 'claude', [`This project only ${THERE}`, 'Work'])
    await says('offline', 'github', [`This project only ${THERE}`, 'Acme'])
    // Back: as it says itself, without coming here again.
    offline = false
    await hear(p, { t: 'project', project: await far(false) })
    if (!(await soon(async () => (await value('secrets')) === '1 variable' && (await value('limits')) === '6 GB'))) fail(where, `back again: ${await value('secrets')}, ${await value('limits')}`)
    await says('back again', 'secrets', ['This project only', '1 variable'])
    await says('back again', 'plugins', ['As usual', 'None'])
    await says('back again', 'containers', ['', 'None running'])
    // There, but one of them fails, and another takes its time: only the
    // first is said not to be read.
    broken = '/container'
    let answer
    slow = new Promise((ok) => (answer = ok))
    await visit(settings('far'), await far(false))
    await drawn(p)
    await says('one fails', 'containers', ['Can’t be read right now', ''])
    await says('one is slow', 'secrets', ['', ''])
    answer()
    if (!(await soon(async () => (await value('secrets')) === '1 variable'))) fail(where, `once it answered: ${await value('secrets')}`)
    broken = ''
    slow = null
    // Its own limits are known all along.
    offline = true
    await visit(settings('far'), await far(true, { memory: '2g' }))
    await drawn(p)
    if (!/^2 GB/.test(await value('limits')) || (await sub('limits')) !== 'This project only') fail(where, `its own limits, offline: ${await sub('limits')}, ${await value('limits')}`)

    // Among those with an account, a connection, of their own.
    const row = (at) => p.page.locator(`.set-main .sr-go[href="${settings('far', at)}"]`)
    for (const [topic, at, name, set] of [['accounts', 'claude', 'Work', (v) => (account = v)], ['github', 'github', 'Acme', (v) => (conn = v)]]) {
      const kept = topic === 'accounts' ? account : conn
      await visit(`#/settings/${topic}`, await far(true))
      await row(at).waitFor()
      const text = (await row(at).innerText()).split('\n').join(' ')
      if (text !== `far-shop This project only ${THERE} ${name}`) fail(where, `${topic}: its row says ${JSON.stringify(text)}`)
      // One that is gone: as for the projects here.
      set('gone')
      await visit(`#/settings/${topic}`, await far(true))
      await row(at).waitFor()
      if (!(await row(at).innerText()).includes(topic === 'accounts' ? 'Choose an account' : 'None')) fail(where, `${topic}: chosen and gone, its row says ${await row(at).innerText()}`)
      set('')
      await visit(`#/settings/${topic}`, await far(true))
      await p.page.locator('.set-main .sr-btn').filter({ hasText: 'Set for one project' }).waitFor()
      if (await row(at).count()) fail(where, `${topic}: without a choice of its own it has a row`)
      set(kept)
    }

    // Its variables and plugins: as its server says, or that it couldn't be read.
    const note = p.page.locator('.set-main .sb-note')
    for (const [topic, at] of [['tools', 'plugins'], ['env', 'secrets']]) {
      const mine = p.page.locator('.set-main [data-at^="my-"]').first()
      levels = {}
      await visit(`#/settings/${topic}`, await far(false))
      await mine.waitFor()
      if (await note.count()) fail(where, `${topic}: with nothing left out it says ${await note.innerText()}`)
      levels = { projects: { far: { env: 2, plugins: { on: { names: ['lint@acme'], others: 0 }, off: { names: [], others: 0 } } } } }
      await visit(`#/settings/${topic}`, await far(false))
      await row(at).waitFor()
      levels = { unread: ['Second server', 'Third server'] }
      await visit(`#/settings/${topic}`, await far(true))
      await note.waitFor()
      if ((await note.allInnerTexts()).join() !== 'Second server, Third server couldn’t be read: what is set for projects there isn’t listed.') fail(where, `${topic}: ${await note.allInnerTexts()}`)
      if (await row(at).count()) fail(where, `${topic}: a row of what couldn't be read`)
    }
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** There and back; what is typed stays; and removing one. */
  async function ways(browser, size) {
    const where = `project-ways, ${size}`
    const { srv, api, ids } = await stage(`pway${size[0]}`)
    await api('PUT', `/api/projects/${ids.shop}/env`, { env: 'SHOP_KEY=123' })
    await api('PUT', `/api/projects/${ids.shop}/plugins`, { plugins: { enabledPlugins: { 'lint@acme-tools': true } } })
    await api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Personal' })
    const acct = (await api('GET', '/api/me/claude/accounts')).accounts[0].id
    await api('PUT', `/api/me/claude/projects/${ids.shop}`, { id: acct })
    const p = await open(browser, srv, size, 'alice')
    // From the topics to that row, opened; Back is on the row it was opened from.
    for (const [topic, at] of [['tools', 'plugins'], ['env', 'secrets'], ['accounts', 'claude']]) {
      await p.go(`#/settings/${topic}`)
      const row = p.page.locator(`.set-main .sr-go[href="${settings(ids.shop, at)}"]`)
      await row.click()
      await drawn(p)
      if (!(await standsOut(p.page, [at]))) fail(where, `${topic}: it doesn't lead to the project's ${at}`)
      if ((await p.at(at).locator('.sr-btn').getAttribute('aria-expanded')) !== 'true') fail(where, `${topic}: the project's ${at} isn't open`)
      await p.page.goBack()
      await row.waitFor()
      if (!(await soon(() => row.evaluate((el) => el === document.activeElement), 2000))) fail(where, `${topic}: back from the project, the focus isn't on its row`)
    }
    // Its own list, and what is typed.
    await p.go('#/settings/projects')
    const inList = p.page.locator(`.set-main .sr-go[href="${settings(ids.shop)}"]`)
    await inList.click()
    await drawn(p)
    await p.opened(p.at('limits'))
    await p.at('limits').getByLabel('Memory').fill('8g')
    await p.opened(p.at('secrets'))
    await p.page.waitForFunction(() => document.querySelector('[data-at="secrets"] textarea')?.disabled === false)
    await p.at('secrets').locator('textarea').fill('SHOP_KEY=456')
    await p.at('secrets').locator('.sr-btn').click()
    if (!(await p.at('secrets').locator('.sr-btn .sr-unsaved').count())) fail(where, 'closed, the row doesn’t say that something isn’t saved')
    await p.page.goBack()
    await inList.waitFor()
    if (!(await inList.locator('.sr-unsaved').count())) fail(where, 'the list doesn’t say that something of the project isn’t saved')
    await inList.click()
    await drawn(p)
    for (const at of ['limits', 'secrets']) if (!(await p.at(at).locator('.sr-btn .sr-unsaved').count())) fail(where, `${at}: back again, it isn't said that something isn't saved`)
    await p.opened(p.at('secrets'))
    await p.page.waitForFunction(() => document.querySelector('[data-at="secrets"] textarea')?.disabled === false)
    if ((await p.at('secrets').locator('textarea').inputValue()) !== 'SHOP_KEY=456') fail(where, 'what was typed is gone')
    // Once saved, the row says what it is, and there is nothing left to save.
    await p.opened(p.at('limits'))
    await save(p.at('limits'))
    if (!(await soon(async () => /^8 GB/.test(await p.at('limits').locator('.sr-text').innerText()) && !(await p.at('limits').locator('.sr-unsaved').count())))) fail(where, `saved, the row says ${await p.at('limits').locator('.sr-btn').innerText()}`)
    // Where removing it used to be, and from the search.
    await p.go(`#/p/${ids.notes}?at=remove-project`)
    if (!(await standsOut(p.page, ['remove-project']))) fail(where, 'the old address of removing a project doesn’t lead there')
    const last = await p.page.locator('.psettings .sr').last().getAttribute('data-at')
    if (last !== 'remove-project') fail(where, `the last one on the page is ${last}`)
    // Removed, Back isn't on what is gone.
    await p.go('#/settings/projects')
    await p.page.locator(`.set-main .sr-go[href="${settings(ids.notes)}"]`).click()
    await drawn(p)
    p.page.once('dialog', (d) => d.accept())
    await p.at('remove-project').getByRole('button').click()
    await inList.waitFor()
    if (await p.page.locator(`.set-main .sr-go[href="${settings(ids.notes)}"]`).count()) fail(where, 'removed, it is still in the list')
    if (!/#\/settings\/projects$/.test(p.page.url())) fail(where, `removed, it leads to ${p.page.url()}`)
    // With nowhere to go back to.
    const late = (await api('POST', '/api/projects', { kind: 'existing', path: path.join(work, `pway${size[0]}`, 'projects', 'notes'), runtime: 'container' })).id
    await p.go(settings(late))
    await drawn(p)
    p.page.once('dialog', (d) => d.accept())
    await p.at('remove-project').getByRole('button').click()
    if (!(await soon(async () => !p.page.url().includes(late)))) fail(where, `removed, opened by its address, it stays at ${p.page.url()}`)
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Late answers move nothing, and closed rows ask for nothing. */
  async function steady(browser, size) {
    const where = `project-steady, ${size}`
    const { srv, api, ids } = await stage(`pste${size[0]}`)
    await api('POST', '/api/me/claude/token', { token: 'sk-ant-oat01-example', name: 'Personal' })
    const uid = (await api('GET', '/api/state')).me.id
    /** A page of its own, and what it asks for. (Without the list of first steps, which asks for some of it too.) */
    const page = async () => {
      const p = await open(browser, srv, size, 'alice', { init: `localStorage.setItem('collie.start.${uid}', 'hidden')`, workers: false })
      const got = []
      p.page.on('request', (r) => /\/api\//.test(r.url()) && got.push(new URL(r.url()).pathname + new URL(r.url()).search))
      /** What it asks for of the project from now on. */
      const during = async (ms) => {
        const from = got.length
        await sleep(ms)
        return got.slice(from).filter((x) => x.includes(ids['acme-app']))
      }
      return { ...p, got, during, places: () => p.page.locator('.psettings .sr').evaluateAll((l) => l.map((e) => [e.dataset.at, Math.round(e.getBoundingClientRect().top + document.querySelector('.psettings').parentElement.scrollTop), e.offsetHeight].join(' ')).join('\n')) }
    }
    const late = async (slow) => {
      const p = await page()
      let answer
      const held = new Promise((ok) => (answer = ok))
      await p.page.route(slow, async (r) => (await held, r.continue().catch(() => {})))
      await p.go(settings(ids['acme-app']))
      await p.page.locator('.psettings').waitFor()
      await sleep(500)
      if (await p.page.locator('.psettings .sr').count()) fail(where, `${slow}: some rows are there before it is known what they say`)
      answer()
      await drawn(p)
      const first = await p.places()
      await sleep(600)
      const then = await p.places()
      if (first !== then) fail(where, `${slow}: the rows move:\n${first}\n→\n${then}`)
      await p.ctx.close()
    }
    /** Each thing once, and nothing for what isn't open. */
    const once = async () => {
      const p = await page()
      await p.go(settings(ids['acme-app']))
      await drawn(p)
      await sleep(500)
      const own = p.got.filter((x) => x.includes(ids['acme-app']) || /\/api\/me\/(github|home)/.test(x))
      // (My accounts, and which is used, are asked for again when the server says that they changed, as it does at the start.)
      const again = [...new Set(own.filter((x, j) => own.indexOf(x) !== j))]
      if (again.length) fail(where, `asked for more than once: ${again.join(', ')}`)
      // (The values of the secrets, and what its containers tried, are asked for once their rows are open.)
      for (const x of ['/network', '/env', '/plugins']) if (own.some((y) => y.endsWith(ids['acme-app'] + x))) fail(where, `a closed row asks for ${x}`)
      const closed = await p.during(6000)
      if (closed.length) fail(where, `with the rows closed, it goes on asking for ${closed.join(', ')}`)
      await p.ctx.close()
    }
    /** The containers are looked at again only while their row is open. */
    const looked = async () => {
      const p = await page()
      await p.go(settings(ids['acme-app']))
      await drawn(p)
      const row = p.at('containers')
      await p.opened(row)
      const opened = await p.during(6000)
      if (!opened.some((x) => x.endsWith('/container'))) fail(where, 'the containers aren’t looked at again while their row is open')
      await row.locator('.sr-btn').click()
      const again = await p.during(6000)
      if (again.length) fail(where, `closed again, it asks for ${again.join(', ')}`)
      await p.ctx.close()
    }
    /** One that never answers: the page is there without it. */
    const never = async () => {
      const p = await page()
      await p.page.route('**/api/me/github', () => {})
      await p.go(settings(ids.shop))
      if (!(await shows(p.page.locator('.psettings .sb').first()))) fail(where, 'one answer that doesn’t come keeps the page from showing')
      if (await p.page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) fail(where, 'the page scrolls sideways')
      await p.ctx.close()
    }
    await Promise.all([once(), looked(), never()])
    for (const slow of [/\/api\/projects\/[^/]+\/(env|container|plugins\/effective|old-memory)/, '**/api/issue-keys/*', '**/api/me/claude/accounts', '**/api/me/claude/used', '**/api/me/github', '**/api/me/github/used', '**/api/me/home-answers']) await late(slow)
    console.log(where + ': done')
  }

  /** The rules of a project, one by one: the others stay as they are. */
  async function rules(browser, size) {
    const where = `project-rules, ${size}`
    const { srv, api, ids, pd } = await stage(`prul${size[0]}`)
    await setRules(api, '', [['Everywhere.'], ['In shop.', ids.shop], ['In site.', ids.site]])
    await setRules(api, pd, [['In the paddock.']])
    const all = async () => (await api('GET', '/api/me/home-answers')).rules
    const now = async () => (await all()).map((r) => `${r.text}|${r.project || 'all'}|${r.paddock || 'out'}`).sort().join('\n')
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const card = p.at('home-answers')
    const rule = (name) => card.locator('.sr', { has: p.page.locator('.sr-name', { hasText: new RegExp(`^${name}$`) }) })
    await p.go(settings(ids.shop, 'home-answers'))
    await rule('In shop\\.').waitFor()
    if (await rule('In site\\.').count()) fail(where, 'another project’s rule is on this one’s page')
    if (await rule('In the paddock\\.').count()) fail(where, 'a paddock’s rule is on the page of a project outside')
    // Meanwhile, on another device, which this page hasn't heard of: one more, and another one changed.
    await p.page.evaluate(() => void (window.__deaf = true))
    await api('POST', '/api/me/home-answers', { paddock: '', text: 'From the phone.', project: '' })
    const site = (await all()).find((r) => r.text === 'In site.')
    await api('PUT', `/api/me/home-answers/${site.id}`, { text: 'In site, only.', project: ids.site, was: { text: 'In site.', project: ids.site } })
    await p.opened(rule('In shop\\.'))
    await rule('In shop\\.').locator('textarea').fill('In this shop.')
    await save(rule('In shop\\.'))
    await rule('In this shop\\.').waitFor()
    const kept = [`Everywhere.|all|out`, `From the phone.|all|out`, `In site, only.|${ids.site}|out`, `In the paddock.|all|${pd}`]
    const like = async (what, wanted) => {
      const got = await now()
      if (got !== wanted.sort().join('\n')) fail(where, `${what}:\n${got}`)
    }
    await like('one rule saved', [...kept, `In this shop.|${ids.shop}|out`])
    // A new one is for this project, unless one says otherwise.
    await p.opened(rule('Add a rule'))
    await rule('Add a rule').locator('textarea').fill('Another one.')
    await save(rule('Add a rule'))
    await rule('Another one\\.').waitFor()
    await like('a new one', [...kept, `In this shop.|${ids.shop}|out`, `Another one.|${ids.shop}|out`])
    // Deleting asks, and takes that one alone.
    await p.opened(rule('Another one\\.'))
    const asked = []
    const answer = (yes) => p.page.once('dialog', (d) => (asked.push(d.message()), yes ? d.accept() : d.dismiss()))
    answer(false)
    await button(rule('Another one\\.'), 'Delete').click()
    await sleep(300)
    await like('not deleted after all', [...kept, `In this shop.|${ids.shop}|out`, `Another one.|${ids.shop}|out`])
    answer(true)
    await button(rule('Another one\\.'), 'Delete').click()
    await rule('Another one\\.').waitFor({ state: 'detached' })
    if (asked.length !== 2) fail(where, `deleting asks ${asked.length} times of 2`)
    await like('deleted', [...kept, `In this shop.|${ids.shop}|out`])
    // In a paddock, its Home's.
    await p.go(settings(ids['client-web'], 'home-answers'))
    await rule('In the paddock\\.').waitFor()
    if (await rule('Everywhere\\.').count()) fail(where, 'a rule from outside is on the page of a project in a paddock')
    await p.opened(rule('Add a rule'))
    await rule('Add a rule').locator('textarea').fill('For this client.')
    // (Typed, and left: the row, and the list of the projects, say so.)
    await p.page.evaluate(() => void (location.hash = '#/settings/projects'))
    const listed = p.page.locator(`.set-main .sr-go[href="${settings(ids['client-web'])}"]`)
    await listed.waitFor()
    if (!(await listed.locator('.sr-unsaved').count())) fail(where, 'the list doesn’t say that a rule isn’t saved')
    await p.page.goBack()
    await p.opened(card)
    await p.opened(rule('Add a rule'))
    if ((await rule('Add a rule').locator('textarea').inputValue()) !== 'For this client.') fail(where, 'the rule that was typed is gone')
    await save(rule('Add a rule'))
    await rule('For this client\\.').waitFor()
    await like('a new one in the paddock', [...kept, `In this shop.|${ids.shop}|out`, `For this client.|${ids['client-web']}|${pd}`])
    await p.ctx.close()
    console.log(where + ': done')
  }

  return { 'project-roles': roles, 'project-devices': devices, 'project-elsewhere': another, 'project-offline': away, 'project-ways': ways, 'project-steady': steady, 'project-rules': rules }
}
