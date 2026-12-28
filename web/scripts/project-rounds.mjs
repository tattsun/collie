// A project's settings in a real browser, for settings-browser-check.mjs:
// what each change asks first, and what it sends.
import fs from 'node:fs'
import path from 'node:path'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const WORKING = 'Agents in this project are working. Saving restarts them in the new environment. Continue?'
const RUNNING = 'Agents at work in it stop, and its terminals close, with anything running in them. Conversations resume on the next message.'

/** Keeps the page's sockets, for hear(). While window.__deaf is set, the
 *  page hears nothing from the server. */
export const sockets = () => {
  window.__socks = []
  window.WebSocket = class extends WebSocket {
    constructor(...a) {
      super(...a)
      window.__socks.push(this)
      this.addEventListener('message', (e) => window.__deaf && e.stopImmediatePropagation())
    }
  }
}
/** Has the page hear this as if the server had said it. */
export const hear = (p, m) => p.page.evaluate((m) => window.__socks.findLast((s) => s.onmessage && s.readyState === 1).onmessage(new MessageEvent('message', { data: JSON.stringify(m) })), m)

/** What each change on a project's settings asks first and sends: as it was
 *  when they were one form, but that each sends only what it is of. how: how
 *  it is made on the page, by its name. */
export function projectChanges({ part, api, ids, pd, paths, uid, how, image, suggested }) {
  const project = async (name) => (await api('GET', '/api/state')).projects.find((x) => x.id === ids[name])
  const is = (name, ...keys) => async () => {
    const p = (await project(name)) || {}
    return JSON.stringify(keys.map((k) => p[k] ?? null))
  }
  const on = (name, mark) => `#/p/${ids[name]}/settings?at=${mark}`
  /** Only that is sent, with what it was. */
  const patch = (name, body, was) => [['PATCH', `/api/projects/${ids[name]}`, { ...body, was }]]
  /** An agent at work in it. */
  const working = async (p, name) => {
    await hear(p, { t: 'session', session: { id: 'at-work', projectId: ids[name], title: 'At work', agent: 'claude', status: 'running', owner: uid, createdAt: Date.now(), updatedAt: Date.now() } })
    await p.page.waitForTimeout(100)
  }
  /** What its containers tried to reach. */
  const tried = (p, name) => p.page.route(`**/api/projects/${ids[name]}/network`, (r) => r.fulfill({ json: { recent: [{ host: 'registry.example.com', port: 443, blocked: 'list', count: 3, last: Date.now() }] } }))
  const said = (text) => (p) => p.page.locator('.toast').getByText(text).count()
  const limits = ['memory', 'cpus', 'pids']
  const net = ['network', 'netAllow']
  // (An allowlist that is empty begins with what most projects need.)
  const listed = patch('shop', { network: 'allowlist', netAllow: suggested }, { network: '', netAllow: [] })
  const pluginSet = (on) => ({ enabledPlugins: { 'lint@acme-tools': on }, extraKnownMarketplaces: {} })
  const plugins = (name) => [['PUT', `/api/projects/${ids[name]}/plugins`, { plugins: pluginSet(false), was: pluginSet(true) }]]
  const all = {
    runs: [
      { what: 'onto the server', passkey: 15, on: on('shop', 'runtime'), now: is('shop', 'runtime'), sends: patch('shop', { runtime: 'host' }, { runtime: 'container' }) },
      { what: 'onto the server, an agent at work', passkey: 15, says: WORKING, on: on('shop', 'runtime'), at: 'shop', now: is('shop', 'runtime'), sends: patch('shop', { runtime: 'host' }, { runtime: 'container' }) },
      { what: 'into a container', passkey: 0, on: on('site', 'runtime'), now: is('site', 'runtime'), sends: patch('site', { runtime: 'container' }, { runtime: 'host' }) },
      { what: 'into a container, an agent at work', passkey: 0, says: WORKING, on: on('site', 'runtime'), at: 'site', now: is('site', 'runtime'), sends: patch('site', { runtime: 'container' }, { runtime: 'host' }) },
      { what: 'more memory', passkey: 0, on: on('shop', 'limits'), now: is('shop', ...limits), sends: patch('shop', { memory: '8g' }, { memory: '' }) },
      { what: 'CPUs and processes', passkey: 0, on: on('shop', 'limits'), now: is('shop', ...limits), sends: patch('shop', { cpus: '2', pids: 512 }, { cpus: '', pids: 0 }) },
      { what: 'Podman inside', passkey: 15, on: on('shop', 'nested'), now: is('shop', 'nested'), sends: patch('shop', { nested: true }, { nested: false }) },
      { what: 'no Podman inside', passkey: 0, on: on('client-web', 'nested'), now: is('client-web', 'nested'), sends: patch('client-web', { nested: false }, { nested: true }) },
      { what: 'another image', passkey: 0, on: on('shop', 'image'), now: is('shop', 'image'), sends: patch('shop', { image }, { image: '' }) },
    ],
    network: [
      { what: 'an allowlist', passkey: 0, on: on('shop', 'network'), now: is('shop', ...net), sends: listed },
      { what: 'an allowlist, an agent at work', passkey: 0, says: WORKING, on: on('shop', 'network'), at: 'shop', now: is('shop', ...net), sends: listed },
      { what: 'the internet', passkey: 0, on: on('acme-app', 'network'), now: is('acme-app', ...net), sends: patch('acme-app', { network: '' }, { network: 'allowlist' }) },
      { what: 'the internet, an agent at work', passkey: 0, says: WORKING, on: on('acme-app', 'network'), at: 'acme-app', now: is('acme-app', ...net), sends: patch('acme-app', { network: '' }, { network: 'allowlist' }) },
      { what: 'one more host', passkey: 0, on: on('acme-app', 'network'), now: is('acme-app', ...net), sends: patch('acme-app', { netAllow: ['example.com', 'example.org'] }, { netAllow: ['example.com'] }), keeps: 'example.com\nexample.org' },
      { what: 'allowing what was blocked', passkey: 0, on: on('acme-app', 'network'), first: (p) => tried(p, 'acme-app'), now: is('acme-app', ...net), sends: patch('acme-app', { netAllow: ['example.com', 'registry.example.com'] }, { netAllow: ['example.com'] }) },
      { what: 'the internet, in a paddock', passkey: 2, on: on('client-web', 'network'), now: is('client-web', ...net), sends: patch('client-web', { network: '' }, { network: 'allowlist' }) },
      { what: 'one more host, in a paddock', passkey: 2, on: on('client-web', 'network'), now: is('client-web', ...net), sends: patch('client-web', { netAllow: ['example.com', 'example.org'] }, { netAllow: ['example.com'] }), keeps: 'example.com\nexample.org' },
      { what: 'one host less, in a paddock', passkey: 0, on: on('client-web', 'network'), now: is('client-web', ...net), sends: patch('client-web', { netAllow: [] }, { netAllow: ['example.com'] }) },
      { what: 'allowing what was blocked, in a paddock', passkey: 2, on: on('client-web', 'network'), first: (p) => tried(p, 'client-web'), now: is('client-web', ...net), sends: patch('client-web', { netAllow: ['example.com', 'registry.example.com'] }, { netAllow: ['example.com'] }) },
    ],
    given: [
      { what: 'secrets', passkey: 15, on: on('shop', 'secrets'), now: async () => (await api('GET', `/api/projects/${ids.shop}/env`)).env, sends: [['PUT', `/api/projects/${ids.shop}/env`, { env: 'SHOP_KEY=456', was: 'SHOP_KEY=123' }]], keeps: 'SHOP_KEY=456' },
      { what: 'plugins', passkey: 0, on: on('shop', 'plugins'), now: async () => JSON.stringify((await api('GET', `/api/projects/${ids.shop}/plugins`)).plugins), sends: plugins('shop') },
      { what: 'plugins of a group’s project', passkey: 15, on: on('acme-app', 'plugins'), now: async () => JSON.stringify((await api('GET', `/api/projects/${ids['acme-app']}/plugins`)).plugins), sends: plugins('acme-app') },
      { what: 'the check command', passkey: 0, on: on('shop', 'clean-check'), now: is('shop', 'checkCommand'), sends: patch('shop', { checkCommand: 'npm test' }, { checkCommand: '' }) },
      { what: 'the issue key, with issues', passkey: 0, says: 'Rename the 1 issues of “shop” from SHOP-… to ABC-…?', on: on('shop', 'issue-key'), now: async () => (await api('GET', `/api/issue-keys/${ids.shop}`)).key, sends: [['PUT', `/api/issue-keys/${ids.shop}`, { key: 'ABC', was: 'SHOP' }]], keeps: 'ABC' },
      { what: 'the issue key, without issues', passkey: 0, on: on('site', 'issue-key'), now: async () => (await api('GET', `/api/issue-keys/${ids.site}`)).key, sends: [['PUT', `/api/issue-keys/${ids.site}`, { key: 'ABC', was: 'SITE' }]] },
    ],
    stops: [
      { what: 'into a paddock', passkey: 2, on: on('shop', 'paddock'), now: is('shop', 'paddock'), sends: [['POST', `/api/projects/${ids.shop}/paddock`, { to: pd, githubOwners: [], delete: [] }]] },
      { what: 'out of its paddock', passkey: 2, on: on('client-web', 'paddock'), now: is('client-web', 'paddock'), sends: [['POST', `/api/projects/${ids['client-web']}/paddock`, { to: '', githubOwners: [], delete: [] }]] },
      { what: 'stopping its containers', passkey: 0, on: on('shop', 'containers'), now: said('Stopped'), sends: [['POST', `/api/projects/${ids.shop}/stop`, { kill: false }]] },
      { what: 'killing its containers', passkey: 0, says: 'Kill everything running in “shop” right now (all members)?\n\nAgents and shells are terminated immediately. Conversations can be resumed afterwards.', on: on('shop', 'containers'), now: said('Killed'), sends: [['POST', `/api/projects/${ids.shop}/stop`, { kill: true }]] },
      { what: 'restarting its containers', passkey: 0, says: 'Restart the container now?\n\n' + RUNNING, on: on('shop', 'runtime'), first: async (p) => hear(p, { t: 'project', project: { ...(await project('shop')), pending: [uid] } }), now: said('Restarted'), sends: [['POST', `/api/projects/${ids.shop}/restart`, {}]] },
      { what: 'deleting the old memory', passkey: 0, says: 'Delete the old shared auto memory of “acme-app”? This can’t be undone.', on: on('acme-app', 'old-memory'), now: async () => (await api('GET', `/api/projects/${ids['acme-app']}/old-memory`)).files.length, sends: [['DELETE', `/api/projects/${ids['acme-app']}/old-memory`, null]] },
      { what: 'removing it', passkey: 0, says: `Remove project “notes” from Collie?\n\nIts 0 session(s), its 0 issue(s) and its schedules are deleted, for everyone. Files in ${paths.notes} are NOT touched.`, on: () => on('notes', 'remove-project'), now: is('notes', 'id'), sends: () => [['DELETE', `/api/projects/${ids.notes}`, null]] },
    ],
  }[part]
  return all.map((op) => ({
    ...op,
    // What the row says, and what is chosen in it. (Not what is typed, nor in
    // a dialog over it.)
    stays: async (p) => {
      const mark = (typeof op.on === 'function' ? op.on() : op.on).split('?at=')[1]
      const row = p.at(mark)
      await row.locator('.sr-body:not([hidden]) :is(button, select, input, textarea), .sr-go').first().waitFor()
      return row.evaluate((row) => {
        const of = (x, f) => [...row.querySelectorAll(x)].filter((e) => !e.closest('[role=dialog], dialog, .plugin-id, .list-row')).map(f)
        return JSON.stringify([of('.sr-text', (e) => e.textContent), of('[role=radio]', (e) => e.getAttribute('aria-checked')), of('select', (e) => e.value), of('input[type=checkbox]', (e) => e.checked)])
      })
    },
    run: async (p) => {
      await op.first?.(p)
      if (op.at) await working(p, op.at)
      await how(p, ids)[op.what](p)
    },
  }))
}

/** How each is made. */
const how = (p, ids) => {
  const save = (at) => p.at(at).getByRole('button', { name: 'Save', exact: true }).click()
  const choose = (at, name) => p.at(at).getByRole('radio', { name, exact: true }).click()
  const press = (at, name) => () => p.at(at).getByRole('button', { name, exact: true }).click()
  // What lets agents do more takes a tap on Save, and what lets them do less none.
  const host = async () => (await choose('runtime', 'Directly on the server'), await save('runtime'))
  const box = () => choose('runtime', 'Isolated container')
  const allowlist = () => choose('network', 'Allowlist only')
  const internet = async () => (await choose('network', 'Internet'), await save('network'))
  const typed = (at, fields) => async () => {
    for (const [k, v] of Object.entries(fields)) await p.at(at).getByLabel(k, { exact: true }).fill(v)
    await save(at)
  }
  const hosts = (text) => typed('network', { 'Hosts agents may reach': text })
  const move = (to) => async () => (await p.at('paddock').locator('select').selectOption(to), await p.page.getByRole('button', { name: 'Move it' }).click())
  const plugin = async () => (await p.at('plugins').locator('.list-row select').first().selectOption('off'), await save('plugins'))
  const key = typed('issue-key', { 'Issue key': 'abc' })
  return {
    'onto the server': host, 'onto the server, an agent at work': host, 'into a container': box, 'into a container, an agent at work': box,
    'more memory': typed('limits', { Memory: '8g' }), 'CPUs and processes': typed('limits', { CPUs: '2', Processes: '512' }),
    'Podman inside': async () => (await p.at('nested').locator('.toggle').click(), await save('nested')), 'no Podman inside': () => p.at('nested').locator('.toggle').click(),
    'another image': async () => (await p.at('image').locator('select').selectOption({ label: 'Tools' }), await save('image')),
    'an allowlist': allowlist, 'an allowlist, an agent at work': allowlist, 'the internet': internet, 'the internet, an agent at work': internet, 'the internet, in a paddock': internet,
    'one more host': hosts('example.com\nexample.org'), 'one more host, in a paddock': hosts('example.com\nexample.org'), 'one host less, in a paddock': hosts(''),
    'allowing what was blocked': press('network', 'Allow'), 'allowing what was blocked, in a paddock': press('network', 'Allow'),
    secrets: async () => (await p.page.waitForFunction(() => document.querySelector('[data-at="secrets"] textarea')?.disabled === false), await typed('secrets', { 'Project secrets': 'SHOP_KEY=456' })()),
    plugins: plugin, 'plugins of a group’s project': plugin,
    'the check command': typed('clean-check', { 'Check command': 'npm test' }), 'the issue key, with issues': key, 'the issue key, without issues': key,
    'into a paddock': move({ label: '🔒 Client A' }), 'out of its paddock': move(''),
    'stopping its containers': press('containers', 'Stop everything'), 'killing its containers': press('containers', 'Kill now'), 'restarting its containers': () => p.page.getByRole('button', { name: 'Restart now' }).click(),
    'deleting the old memory': press('old-memory', 'Delete'), 'removing it': () => p.at('remove-project').getByRole('button').click(),
  }
}

export function projectRounds({ opt, sizes, fail, server, bin, podman, work }) {
  const { asking } = roundTools({ opt, sizes, fail })

  async function asks(browser, size, part) {
    const where = `project-asks-${part}, ${size}`
    const name = `pa${part}${size[0]}`
    const srv = await server(name, bin, { names: ['alice'], args: ['--podman', podman], projects: ['shop', 'site', 'client-web', 'acme-app', 'notes'], passkeys: true, signIns: oldSignIns('alice') })
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const api = (...a) => srv.api('alice sets', ...a)
    const dir = path.join(work, name)
    const g = await api('POST', '/api/groups', { name: 'acme' })
    const add = (x, runtime, extra) => api('POST', '/api/projects', { kind: 'existing', path: path.join(dir, 'projects', x), runtime, ...extra })
    const ids = {}
    for (const [x, runtime, extra] of [['shop', 'container'], ['site', 'host'], ['client-web', 'container'], ['acme-app', 'container', { group: g.id }], ['notes', 'container']]) ids[x] = (await add(x, runtime, extra)).id
    const pd = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    await api('POST', `/api/projects/${ids['client-web']}/paddock`, { to: pd, githubOwners: [] })
    await api('POST', '/api/issues', { projectId: ids.shop, title: 'Sort by price' })
    const image = (await api('POST', '/api/admin/images', { name: 'Tools', containerfile: 'RUN true' })).id
    const st = await api('GET', '/api/state')
    const plugins = { plugins: { enabledPlugins: { 'lint@acme-tools': true } } }
    /** As it is before each. */
    const before = async (op) => {
      if (!(await api('GET', '/api/state')).projects.some((x) => x.id === ids.notes)) ids.notes = (await add('notes', 'container')).id
      for (const [x, to] of [['shop', ''], ['client-web', pd]]) {
        const p = (await api('GET', '/api/state')).projects.find((y) => y.id === ids[x])
        if ((p.paddock || '') !== to) await api('POST', `/api/projects/${ids[x]}/paddock`, { to, githubOwners: [] })
      }
      const none = { memory: '', cpus: '', pids: 0, image: '', checkCommand: '' }
      await api('PATCH', `/api/projects/${ids.shop}`, { ...none, runtime: 'container', nested: false, network: '', netAllow: [] })
      await api('PATCH', `/api/projects/${ids.site}`, { runtime: 'host' })
      await api('PATCH', `/api/projects/${ids['client-web']}`, { ...none, nested: true, network: 'allowlist', netAllow: ['example.com'] })
      await api('PATCH', `/api/projects/${ids['acme-app']}`, { network: 'allowlist', netAllow: ['example.com'] })
      await api('PUT', `/api/projects/${ids.shop}/env`, { env: 'SHOP_KEY=123' })
      for (const x of ['shop', 'acme-app']) await api('PUT', `/api/projects/${ids[x]}/plugins`, plugins)
      for (const [x, key] of [['shop', 'SHOP'], ['site', 'SITE']]) await api('PUT', `/api/issue-keys/${ids[x]}`, { key })
      if (op.what === 'deleting the old memory') {
        const at = path.join(dir, 'data/projmem', ids['acme-app'])
        fs.mkdirSync(at, { recursive: true })
        fs.writeFileSync(path.join(at, 'MEMORY.md'), '- the tests need Node 22\n')
      }
    }
    const ops = projectChanges({ part, api, ids, pd, image, suggested: st.sandbox.netSuggested, uid: st.me.id, paths: Object.fromEntries(st.projects.map((x) => [x.name, x.path])), how })
    const n = await asking({ where, browser, srv, size, base, who: 'alice', all: ops, before, init: sockets })
    console.log(`${where}: ${n} changes`)
  }

  return Object.fromEntries(['runs', 'network', 'given', 'stops'].map((x) => [`project-asks-${x}`, (browser, size) => asks(browser, size, x)]))
}
