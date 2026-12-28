// A paddock's settings in a real browser, for settings-browser-check.mjs:
// what each change asks first, and what it sends. (Who can change what, two
// devices at once and the ways there: paddock-page-rounds.mjs. The GitHub
// connection, and signing the agents in: github-rounds.mjs, accounts-rounds.mjs.)
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { hear, sockets } from './project-rounds.mjs'
import { oldSignIns, roundTools, setRules } from './settings-rounds.mjs'

const HOME_AT_WORK = 'A Home of this paddock is at work. Saving stops it, to start again on the new network. Continue?'
const AT_WORK = 'Agents are at work in this paddock. Saving stops those it changes what comes in for, to start again with what comes in then. Continue?'
const TAKING = 'Agents are at work in this paddock. Taking it in stops those it comes in for, to start again with it. Continue?'

/** A "podman" that pins plugins, and does nothing else: what a marketplace
 *  lists is in the folder's file "listed", a plugin's name and its version
 *  on each line. */
export function pinningPodman(dir) {
  fs.mkdirSync(dir, { recursive: true })
  const at = path.join(dir, 'podman')
  const pin = path.join(dir, 'pin.cjs')
  fs.writeFileSync(
    pin,
    `const fs = require('fs')
const listed = new Map(fs.readFileSync(${JSON.stringify(path.join(dir, 'listed'))}, 'utf8').trim().split('\\n').map((l) => l.split(' ')))
const { plugins } = JSON.parse(fs.readFileSync(0, 'utf8'))
const sha = (v) => String(v).repeat(40).slice(0, 40)
console.log(JSON.stringify({ plugins: plugins.map((w) => (listed.has(w.name) ? { ...w, entry: { name: w.name, source: { source: 'url', url: 'https://example.com/acme/tools.git', sha: sha(listed.get(w.name)) } }, tree: sha(listed.get(w.name)), version: listed.get(w.name) + '.0.0' } : { ...w, missing: true })) }))
`,
  )
  fs.writeFileSync(
    at,
    `#!/bin/sh
case "$*" in
  *plugin-pin*) exec "${process.execPath}" "${pin}" ;;
  *"image inspect"*) echo sha256:0123456789abcdef ;;
  *"--format json"*) echo '[]' ;;
  *" version"*) echo 5.4.0 ;;
  *" run "*|*" exec "*|*" build "*) exit 1 ;;
esac
`,
    { mode: 0o755 },
  )
  const list = (x) => fs.writeFileSync(path.join(dir, 'listed'), Object.entries(x).map((l) => l.join(' ')).join('\n') + '\n')
  list({ lint: 1, format: 1, mine: 1, old: 1 })
  return { podman: at, list }
}

export const MARKET = { 'acme-tools': { source: { source: 'git', url: 'https://example.com/acme/tools.git' } } }

export function paddockRounds({ opt, sizes, fail, server, bin, work }) {
  const { asking } = roundTools({ opt, sizes, fail })

  /** erin, who isn't an admin, with a paddock of their own (Client A) and one
   *  of the group they own (Acme), and what each member may bring in. */
  async function stage(name) {
    const dir = path.join(work, name)
    const { podman, list } = pinningPodman(path.join(dir, 'bin'))
    const srv = await server(name, bin, { names: ['alice', 'erin', 'bob'], args: ['--podman', podman], projects: [], passkeys: true, signIns: oldSignIns('erin') })
    const api = (...a) => srv.api('erin sets', ...a)
    const g = await api('POST', '/api/groups', { name: 'acme' })
    await api('POST', `/api/groups/${g.id}/members`, { user: 'bob', role: 'member' })
    const ids = {}
    for (const [x, extra] of [['client-web', {}], ['acme-app', { group: g.id }], ['acme-docs', { group: g.id }]]) ids[x] = (await api('POST', '/api/projects', { kind: 'new', name: x, runtime: 'container', ...extra })).id
    const own = (await api('POST', '/api/paddocks', { name: 'Client A', group: '', netAllow: [] })).id
    const team = (await api('POST', '/api/paddocks', { name: 'Acme', group: g.id, netAllow: [] })).id
    for (const [x, to] of [['client-web', own], ['acme-app', team], ['acme-docs', team]]) await api('POST', `/api/projects/${ids[x]}/paddock`, { to, githubOwners: [] })
    const homes = { own: (await api('POST', `/api/paddocks/${own}/home`)).id, team: (await api('POST', `/api/paddocks/${team}/home`)).id }
    await api('PUT', '/api/profile/me/file?path=claude/mcp.json', { content: JSON.stringify({ mcpServers: { search: { command: 'search-mcp' }, tracker: { url: 'https://mcp.example.com/sse' } } }) })
    await api('PUT', '/api/me/plugins', { plugins: { enabledPlugins: { 'mine@acme-tools': true }, extraKnownMarketplaces: MARKET } })
    await api('PUT', `/api/groups/${g.id}/plugins`, { plugins: { enabledPlugins: { 'format@acme-tools': true, 'lint@acme-tools': true, 'old@acme-tools': true }, extraKnownMarketplaces: MARKET } })
    const st = await api('GET', '/api/state')
    return { srv, api, dir, list, ids, own, team, homes, group: g.id, uid: st.me.id }
  }

  async function asks(browser, size, part) {
    const where = `paddock-asks-${part}, ${size}`
    const s = await stage(`qa${part}${size[0]}`)
    const { srv, api, dir, ids, own, team, homes, group, uid } = s
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const at = { own, team }
    const paddocks = async () => (await api('GET', '/api/state')).paddocks
    const is = (pd, ...keys) => async () => {
      const p = (await paddocks()).find((x) => x.id === at[pd]) || {}
      return JSON.stringify(keys.map((k) => p[k] ?? null))
    }
    const on = (pd, mark) => `#/settings/paddocks/${at[pd]}?at=${mark}`
    /** Only that is sent, with what it was. */
    const patch = (pd, body, was) => [['PATCH', `/api/paddocks/${at[pd]}`, { ...body, was }]]
    const bringing = (pd, body, was) => [['PUT', `/api/paddocks/${at[pd]}/bring`, { ...body, was }]]
    const brought = (pd) => async () => {
      const v = await api('GET', `/api/paddocks/${at[pd]}/bring`)
      return JSON.stringify([v.items.filter((x) => x.on).map((x) => x.name), v.connectors])
    }
    const pins = async () => api('GET', `/api/paddocks/${team}/plugins`)
    /** An agent at work: in a project of the paddock's, or in its Home. */
    const atWork = (where) => async (p) => {
      await hear(p, { t: 'session', session: { id: 'at-work', projectId: where, title: 'At work', agent: 'claude', status: 'running', owner: uid, createdAt: Date.now(), updatedAt: Date.now() } })
      await p.page.waitForTimeout(100)
    }
    const button = (mark, name) => (p) => p.at(mark).getByRole('button', { name, exact: true }).click()
    const save = (mark) => button(mark, 'Save')
    const both = (...f) => async (p) => {
      for (const x of f) await x(p)
    }
    const choose = (mark, name) => (p) => p.at(mark).getByRole('radio', { name, exact: true }).click()
    const flip = (mark, name) => async (p) => {
      const x = p.at(mark).locator('.toggle', { hasText: name }).first()
      await x.waitFor()
      await x.click()
    }
    const within = (mark, name, f) => async (p) => {
      const r = p.at(mark).locator('.sb-rows .sr', { has: p.page.locator('.sr-name', { hasText: new RegExp(`^${name}$`) }) })
      await r.waitFor()
      await p.opened(r)
      await f(r, p)
    }
    const press = (r, name) => r.getByRole('button', { name, exact: true }).click()
    const hosts = (text) => both((p) => p.at('new-network').getByLabel('Allowed hosts').fill(text), save('new-network'))
    const internet = both(choose('network', 'Whole internet'), save('network'))
    const allowlist = choose('network', 'Allowlist (recommended)')
    const secret = (k, text) => within('secrets', k, async (r) => (await r.getByLabel('New value').fill(text), await press(r, 'Save')))
    const secrets = async () => JSON.stringify(await api('GET', `/api/paddocks/${team}/secrets`))
    const vars = async () => (await api('GET', `/api/paddocks/${own}/env`)).env
    const rules = async () => (await api('GET', '/api/me/home-answers')).rules.map((r) => `${r.text} ${r.project || 'all'} ${r.paddock || 'out'}`).sort().join('\n')
    const newPaddock = (fields, whose) => async (p) => {
      const r = p.at('new-paddock')
      await p.opened(r)
      for (const [k, v] of Object.entries(fields)) await r.getByLabel(k, { exact: true }).fill(v)
      if (whose) await r.locator('select').selectOption({ label: whose })
      await press(r, 'Make the paddock')
    }
    const named = async () => (await paddocks()).map((x) => x.name).sort().join()
    const said = (text) => (p) => p.page.locator('.toast').getByText(text).count()
    const CHECKED = { group: [], groupDropped: [], own: [], ownDropped: [], canTake: true }

    // What was asked, and by which check, before each of these was saved on its own.
    const all = {
      walls: [
        { what: 'its Homes onto the internet', passkey: 2, on: on('own', 'network'), now: is('own', 'homeNet'), sends: patch('own', { homeNet: 'internet' }, { homeNet: '' }), run: internet },
        { what: 'its Homes onto the internet, one at work', passkey: 2, says: HOME_AT_WORK, first: atWork(homes.own), on: on('own', 'network'), now: is('own', 'homeNet'), sends: patch('own', { homeNet: 'internet' }, { homeNet: '' }), run: internet },
        { what: 'its Homes back onto the allowlist', passkey: 0, set: () => ['own', { homeNet: 'internet' }], on: on('own', 'network'), now: is('own', 'homeNet'), sends: patch('own', { homeNet: '' }, { homeNet: 'internet' }), run: allowlist },
        { what: 'its Homes back onto the allowlist, one at work', passkey: 0, says: HOME_AT_WORK, set: () => ['own', { homeNet: 'internet' }], first: atWork(homes.own), on: on('own', 'network'), now: is('own', 'homeNet'), sends: patch('own', { homeNet: '' }, { homeNet: 'internet' }), run: allowlist },
        { what: 'one more host', passkey: 2, on: on('team', 'new-network'), now: is('team', 'netAllow'), sends: patch('team', { netAllow: ['example.com', 'example.org'] }, { netAllow: ['example.com'] }), run: hosts('example.com\nexample.org'), keeps: 'example.com\nexample.org' },
        { what: 'one host less', passkey: 15, on: on('team', 'new-network'), now: is('team', 'netAllow'), sends: patch('team', { netAllow: [] }, { netAllow: ['example.com'] }), run: hosts('') },
        { what: 'any GitHub connection', passkey: 2, set: () => ['team', { githubFitOnly: true }], on: on('team', 'github-rule'), now: is('team', 'githubFitOnly'), sends: patch('team', { githubFitOnly: false }, { githubFitOnly: true }), run: both(flip('github-rule', 'Only connections'), save('github-rule')) },
        { what: 'only connections that fit', passkey: 0, on: on('team', 'github-rule'), now: is('team', 'githubFitOnly'), sends: patch('team', { githubFitOnly: true }, { githubFitOnly: false }), run: flip('github-rule', 'Only connections') },
        { what: 'noting whose its repositories are', passkey: 2, on: on('team', 'github-owners'), now: is('team', 'githubOwners'), sends: [['POST', `/api/paddocks/${team}/owners`, { owners: ['acme'] }]], run: both(button('github-owners', 'Look at their remotes again'), button('github-owners', 'Note them')) },
      ],
      lets: ['allowOwn', 'allowConnectors'].flatMap((field) => {
        const mark = field === 'allowOwn' ? 'allow' : 'allow-connectors'
        const x = { on: on('team', mark), now: is('team', field) }
        const less = { ...x, passkey: 0, sends: patch('team', { [field]: false }, { [field]: true }), run: flip(mark, 'Members may') }
        const set = () => ['team', { [field]: true }]
        return [
          { ...x, what: field, passkey: 2, set: () => ['team', { [field]: false }], sends: patch('team', { [field]: true }, { [field]: false }), run: both(flip(mark, 'Members may'), save(mark)) },
          { ...less, what: `no ${field}`, set },
          { ...less, what: `no ${field}, an agent at work`, says: AT_WORK, set, first: atWork(ids['acme-app']) },
          { ...less, what: `no ${field}, a Home at work`, says: AT_WORK, set, first: atWork(homes.team) },
        ]
      }),
      plugins: [
        ...[['', undefined, ''], [', an agent at work', ids['acme-app'], AT_WORK], [', only its Home at work', homes.team, '']].flatMap(([when, busy, says]) => {
          const x = { says, first: busy && atWork(busy), on: on('team', 'group-plugins'), now: is('team', 'groupPlugins') }
          return [
            { ...x, what: 'one of the group’s plugins' + when, passkey: 2, sends: patch('team', { groupPlugins: ['format@acme-tools', 'lint@acme-tools'] }, { groupPlugins: ['lint@acme-tools'] }), run: both(flip('group-plugins', 'format@'), save('group-plugins')) },
            { ...x, what: 'one of the group’s plugins less' + when, passkey: 0, sends: patch('team', { groupPlugins: [] }, { groupPlugins: ['lint@acme-tools'] }), run: flip('group-plugins', 'lint@') },
          ]
        }),
      ],
      updates: [
        ...['group', 'own'].flatMap((scope) => {
          const id = scope === 'group' ? 'lint@acme-tools' : 'mine@acme-tools'
          const mark = scope === 'group' ? 'group-plugins' : 'bring'
          const x = { on: on('team', mark), now: async () => (await pins())[scope].map((p) => `${p.id} ${p.version}`).join(), sends: () => [['POST', `/api/paddocks/${team}/plugins`, { [scope]: { [id]: s.hash[scope] } }]], run: button(mark, 'Take it in') }
          return [
            { ...x, what: `an update of ${scope === 'group' ? 'the group’s' : 'my own'}`, passkey: 2 },
            { ...x, what: `an update of ${scope === 'group' ? 'the group’s' : 'my own'}, an agent at work`, passkey: 2, says: TAKING, first: atWork(ids['acme-app']) },
            // (The group's don't come into Homes.)
            { ...x, what: `an update of ${scope === 'group' ? 'the group’s' : 'my own'}, a Home at work`, passkey: 2, says: scope === 'group' ? '' : TAKING, first: atWork(homes.team) },
          ]
        }),
        { what: 'having seen what was taken out', passkey: 0, on: on('team', 'group-plugins'), now: async () => (await pins()).groupDropped.length, sends: [['POST', `/api/paddocks/${team}/plugins`, { forget: 'group' }]], run: button('group-plugins', 'Dismiss') },
        { what: 'looking for updates', passkey: 0, first: (p) => p.page.route('**/plugins/check', (r) => r.fulfill({ json: CHECKED })), on: on('team', 'group-plugins'), now: said('Checked'), sends: [['POST', `/api/paddocks/${team}/plugins/check`, null]], run: button('group-plugins', 'Check now') },
      ],
      bring: [
        ...[['', undefined, ''], [', an agent at work', ids['acme-app'], AT_WORK], [', a Home at work', homes.team, AT_WORK]].flatMap(([when, busy, says]) => {
          const x = { says, first: busy && atWork(busy), on: on('team', 'bring'), now: brought('team') }
          return [
            { ...x, what: 'an MCP server of my own' + when, passkey: 2, sends: bringing('team', { mcp: ['search', 'tracker'] }, { mcp: ['search'] }), run: both(flip('bring', 'tracker'), save('bring')) },
            { ...x, what: 'an MCP server of my own less' + when, passkey: 0, sends: bringing('team', { mcp: [] }, { mcp: ['search'] }), run: flip('bring', 'search') },
          ]
        }),
        { what: 'a plugin of my own', passkey: 2, set: () => ['mine', []], on: on('team', 'bring'), now: brought('team'), sends: bringing('team', { plugins: ['mine@acme-tools'] }, { plugins: [] }), run: both(flip('bring', 'mine@'), save('bring')) },
        { what: 'a plugin of my own less', passkey: 0, on: on('team', 'bring'), now: brought('team'), sends: bringing('team', { plugins: [] }, { plugins: ['mine@acme-tools'] }), run: flip('bring', 'mine@') },
        { what: 'my connectors', passkey: 2, on: on('own', 'connectors'), now: brought('own'), sends: bringing('own', { connectors: true }, { connectors: false }), run: both(flip('connectors', 'Use my connectors'), save('connectors')) },
        { what: 'my connectors no more', passkey: 0, on: on('team', 'connectors'), now: brought('team'), sends: bringing('team', { connectors: false }, { connectors: true }), run: flip('connectors', 'Use my connectors') },
        { what: 'my connectors no more, a Home at work', passkey: 0, says: AT_WORK, first: atWork(homes.team), on: on('team', 'connectors'), now: brought('team'), sends: bringing('team', { connectors: false }, { connectors: true }), run: flip('connectors', 'Use my connectors') },
      ],
      given: [
        { what: 'a secret', passkey: 2, on: on('team', 'secrets'), now: secrets, sends: [['PUT', `/api/paddocks/${team}/secrets`, { set: { ACME_REGION: 'eu' }, was: { ACME_REGION: '' } }]], run: within('secrets', 'Add a secret', async (r) => (await r.getByLabel('Name').fill('ACME_REGION'), await r.getByLabel('Value').fill('eu'), await press(r, 'Save'))), keeps: 'ACME_REGION' },
        { what: 'another value of a secret', passkey: 2, on: on('team', 'secrets'), now: secrets, sends: [['PUT', `/api/paddocks/${team}/secrets`, { set: { ACME_KEY: '456' }, was: { ACME_KEY: 'first' } }]], run: secret('ACME_KEY', '456'), keeps: '456' },
        { what: 'a secret less', passkey: 15, says: 'Remove ACME_KEY from the paddock’s secrets? Agents and shells started from now on won’t have it.', on: on('team', 'secrets'), now: secrets, sends: [['PUT', `/api/paddocks/${team}/secrets`, { remove: ['ACME_KEY'], was: { ACME_KEY: 'first' } }]], run: within('secrets', 'ACME_KEY', (r) => press(r, 'Remove')) },
        { what: 'removing the secrets that aren’t used', passkey: 15, on: on('team', 'secrets'), now: secrets, sends: [['PUT', `/api/paddocks/${team}/secrets`, { remove: ['HTTPS_PROXY'] }]], run: button('secrets', 'Remove them') },
        { what: 'my variables', passkey: 2, on: on('own', 'env'), now: vars, sends: [['PUT', `/api/paddocks/${own}/env`, { env: 'CLIENT_KEY=456', was: 'CLIENT_KEY=123' }]], run: async (p) => (await p.page.waitForFunction(() => document.querySelector('[data-at="env"] textarea')?.disabled === false), await p.at('env').locator('textarea').fill('CLIENT_KEY=456'), await save('env')(p)), keeps: 'CLIENT_KEY=456' },
        { what: 'none of my variables', passkey: 2, on: on('own', 'env'), now: vars, sends: [['PUT', `/api/paddocks/${own}/env`, { env: '', was: 'CLIENT_KEY=123' }]], run: async (p) => (await p.page.waitForFunction(() => document.querySelector('[data-at="env"] textarea')?.disabled === false), await p.at('env').locator('textarea').fill(''), await save('env')(p)) },
        ...[
          { what: 'a new rule for its Home', passkey: 15, sends: [['POST', '/api/me/home-answers', { text: 'Another one.', project: ids['client-web'], paddock: own }]], run: within('home-answers', 'Add a rule', async (r) => (await r.locator('textarea').fill('Another one.'), await r.locator('select').selectOption(ids['client-web']), await press(r, 'Save'))), keeps: 'Another one.' },
          { what: 'a rule for its Home in other words', passkey: 15, run: within('home-answers', 'In client-web.', async (r) => (await r.locator('textarea').fill('Only there.'), await press(r, 'Save'))), keeps: 'Only there.' },
          { what: 'a rule for its Home, from one project to all of them', passkey: 15, says: 'This rule covers only client-web now. Let it cover this instead: All projects in this paddock?', run: within('home-answers', 'In client-web.', async (r) => (await r.locator('select').selectOption(''), await press(r, 'Save'))) },
          { what: 'a rule for its Home, from all projects to one', passkey: 0, run: within('home-answers', 'Everywhere.', async (r) => (await r.locator('select').selectOption(ids['client-web']), await press(r, 'Save'))) },
          { what: 'a rule for its Home less', passkey: 0, says: 'Delete this rule? The questions it covers come to you again.', run: within('home-answers', 'Everywhere.', (r) => press(r, 'Delete')) },
        ].map((x) => ({ ...x, on: on('own', 'home-answers'), now: rules })),
      ],
      whole: [
        { what: 'its name', passkey: 0, on: on('team', 'name'), now: is('team', 'name'), sends: patch('team', { name: 'Acme Inc.' }, { name: 'Acme' }), run: both((p) => p.at('name').locator('input').fill('Acme Inc.'), save('name')) },
        { what: 'a new one', passkey: 0, on: '#/settings/paddocks', now: named, sends: [['POST', '/api/paddocks', { name: 'Client B', group: '', netAllow: [] }]], run: newPaddock({ Name: 'Client B' }) },
        { what: 'a new one that reaches hosts', passkey: 2, on: '#/settings/paddocks', now: named, sends: [['POST', '/api/paddocks', { name: 'Client B', group: '', netAllow: ['example.com', '*.example.org'] }]], run: newPaddock({ Name: 'Client B', 'Allowed hosts': 'example.com\n\n*.example.org' }), keeps: 'Client B' },
        { what: 'a new one of the group', passkey: 0, on: '#/settings/paddocks', now: named, sends: [['POST', '/api/paddocks', { name: 'Client B', group, netAllow: [] }]], run: newPaddock({ Name: 'Client B' }, 'Group acme') },
        { what: 'deleting one', passkey: 15, says: 'Delete the paddock Empty?\n\nIts Homes are deleted with it: every member’s conversations there, its workspace and its memory. Its epics stay, for people.', on: () => on('empty', 'delete'), now: named, sends: () => [['DELETE', `/api/paddocks/${at.empty}`, null]], run: (p) => p.at('delete').getByRole('button').click() },
      ],
    }[part]

    const secretsFile = path.join(dir, 'data/paddocks', team, 'secrets.env')
    const pinFiles = { group: path.join(dir, 'data/paddocks', team, 'group-plugins.json'), own: path.join(dir, 'data/users', uid, 'paddocks', team, 'plugin-pins.json') }
    /** As it is before each. */
    const calm = { name: 'Acme', homeNet: '', netAllow: ['example.com'], githubFitOnly: false, allowOwn: true, allowConnectors: true, groupPlugins: ['lint@acme-tools'] }
    const before = async (op) => {
      const [which, set] = op.set?.() || []
      await api('PATCH', `/api/paddocks/${team}`, { ...calm, ...(which === 'team' && set) })
      await api('PATCH', `/api/paddocks/${own}`, { homeNet: '', netAllow: ['example.com'], githubFitOnly: false, allowOwn: true, allowConnectors: true, ...(which === 'own' && set) })
      if (['plugins', 'updates', 'bring'].includes(part)) {
        await api('PUT', `/api/paddocks/${team}/bring`, { mcp: ['search'], plugins: which === 'mine' ? set : ['mine@acme-tools'], connectors: true })
        await api('PUT', `/api/paddocks/${own}/bring`, { mcp: [], plugins: [], connectors: false })
      }
      // (With an update for each, and one that is gone from its marketplace.)
      if (part === 'updates') for (const [scope, f] of Object.entries(pinFiles)) fs.writeFileSync(f, s.pinned[scope])
      if (part === 'given') {
        await api('PUT', `/api/paddocks/${own}/env`, { env: 'CLIENT_KEY=123' })
        await setRules(api, own, [['Everywhere.'], ['In client-web.', ids['client-web']]])
        // (One of them from before Collie refused such names.)
        await api('PUT', `/api/paddocks/${team}/secrets`, { set: { ACME_KEY: '123' }, remove: ['ACME_REGION', 'HTTPS_PROXY'] })
        fs.appendFileSync(secretsFile, 'HTTPS_PROXY=http://proxy.example.com\n')
        fs.writeFileSync(secretsFile.replace('.env', '-revs.json'), JSON.stringify({ ACME_KEY: 'first' }))
      }
      if (part === 'whole') {
        for (const x of await paddocks()) if (x.name === 'Client B') await api('DELETE', `/api/paddocks/${x.id}`)
        if (!(await paddocks()).some((x) => x.id === at.empty)) at.empty = (await api('POST', '/api/paddocks', { name: 'Empty', group: '', netAllow: [] })).id
      }
      if (part === 'walls') {
        const { path: cwd } = (await api('GET', '/api/state')).projects.find((x) => x.id === ids['acme-app'])
        const git = (...a) => execFileSync('git', a, { cwd, stdio: 'ignore' })
        if ((await paddocks()).find((x) => x.id === team).githubOwners?.length) {
          git('remote', 'remove', 'origin')
          await api('POST', `/api/paddocks/${team}/owners`, { owners: [] })
          s.remote = false
        }
        if (!s.remote) git('remote', 'add', 'origin', 'https://github.com/acme/app.git')
        s.remote = true
      }
    }
    if (part === 'updates') {
      await api('PATCH', `/api/paddocks/${team}`, { allowOwn: true, groupPlugins: ['lint@acme-tools', 'old@acme-tools'] })
      await api('PUT', `/api/paddocks/${team}/bring`, { plugins: ['mine@acme-tools'] })
      s.list({ lint: 2, format: 2, mine: 2 })
      const v = await api('POST', `/api/paddocks/${team}/plugins/check`)
      s.hash = { group: v.group.find((p) => p.id === 'lint@acme-tools').update.hash, own: v.own[0].update.hash }
      s.pinned = Object.fromEntries(Object.entries(pinFiles).map(([k, f]) => [k, fs.readFileSync(f)]))
    }
    const rows = async (p, mark) => {
      const row = p.at(mark)
      await row.locator('.sr-body:not([hidden]) :is(button, select, input, textarea), .sr-go').first().waitFor()
      await row.locator('.spinner').first().waitFor({ state: 'detached' })
      return row.evaluate((row) => {
        const of = (x, f) => [...row.querySelectorAll(x)].map(f)
        return JSON.stringify([of('.sr-text', (e) => e.textContent), of('[role=radio]', (e) => e.getAttribute('aria-checked')), of('input[type=checkbox]', (e) => e.checked)])
      })
    }
    const n = await asking({
      where, browser, srv, size, base, who: 'erin', before, init: sockets,
      all: all.map((op) => ({
        ...op,
        // What the row says, and what is chosen in it. (Not what is typed.)
        stays: op.on === '#/settings/paddocks' ? undefined : (p) => rows(p, (typeof op.on === 'function' ? op.on() : op.on).split('?at=')[1]),
        run: async (p) => {
          await op.first?.(p)
          await op.run(p)
        },
      })),
    })
    console.log(`${where}: ${n} changes`)
  }

  return Object.fromEntries(['walls', 'lets', 'plugins', 'updates', 'bring', 'given', 'whole'].map((x) => [`paddock-asks-${x}`, (browser, size) => asks(browser, size, x)]))
}
