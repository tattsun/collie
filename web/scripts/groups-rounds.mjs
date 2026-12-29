// Groups in a real browser, for settings-browser-check.mjs: what each change
// asks first and what it sends, who can change what and what they get to know,
// two devices at once, and the ways to a group's page and back: from the other
// topics, from where it was before, and from an invitation.
import { sleep } from '../../tools/demo/common.mjs'
import { sockets } from './project-rounds.mjs'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const MARKET = { 'acme-tools': { source: { source: 'git', url: 'https://example.com/acme/tools.git' } } }
const plugins = (...on) => ({ enabledPlugins: Object.fromEntries(on.map((x) => [x + '@acme-tools', true])), extraKnownMarketplaces: MARKET })
const STOPS = 'agents in its projects are stopped at once.'
const HOMES = 'The Homes they have in its paddocks are kept for the admins.'
const MY_HOMES = 'The Homes you have in its paddocks are kept for the admins. You don’t get them back by joining again.'
const MEANWHILE = 'This was changed on another device meanwhile.'
const ELSEWHERE = 'This was changed on another device while you were typing. It is now:'
const LAST = 'a group needs at least one owner'

export function groupsRounds({ opt, sizes, fail, standsOut, server, bin, podman }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const LIST = '#/settings/groups'
  const page = (id, at) => `${LIST}/${id}${at ? '?at=' + at : ''}`
  const button = (r, name) => r.getByRole('button', { name, exact: true })
  const drawn = (p) => p.page.locator('.set-main .sb').first().waitFor()
  const hash = (p) => p.page.evaluate(() => location.hash)
  /** Opens a row and does that in it. */
  const within = (name, f) => async (p) => {
    const r = p.row(name)
    await r.waitFor()
    await p.opened(r)
    await f(r, p)
  }
  const chosen = (r, role) => r.locator('select').selectOption(role)

  /** erin owns acme; bob is in it, as is frank, an admin; alice, an admin,
   *  isn't in it, and dave neither. */
  async function people(name, more = {}) {
    const srv = await server(name, bin, { names: ['alice', 'bob', 'dave', 'erin', 'frank'], args: ['--podman', podman], projects: [], ...more })
    const admin = (...a) => srv.api(more.signIns ? 'alice sets' : 'alice', ...a)
    const erin = (...a) => srv.api(more.signIns ? 'erin sets' : 'erin', ...a)
    const ids = Object.fromEntries((await admin('GET', '/api/admin/users')).users.map((u) => [u.name, u.id]))
    await admin('PATCH', `/api/admin/users/${ids.frank}`, { admin: true })
    const groups = async () => (await admin('GET', '/api/state')).groups
    const who = (g) => Object.entries(g?.members || {}).map(([id, role]) => `${Object.keys(ids).find((n) => ids[n] === id)}:${role}`).sort().join(' ') || 'gone'
    const make = async (group, roles, owner = erin) => {
      const g = await owner('POST', '/api/groups', { name: group })
      for (const [n, role] of Object.entries(roles)) await owner('POST', `/api/groups/${g.id}/members`, { user: ids[n], role })
      return g.id
    }
    return { srv, admin, erin, ids, groups, make, who: async (id) => who((await groups()).find((g) => g.id === id)) }
  }

  async function asks(browser, size, part) {
    const where = `groups-asks-${part}, ${size}`
    const { srv, admin, erin, ids, groups, make, who } = await people(`ga${part[0]}${size[0]}`, { passkeys: true, signIns: { ...oldSignIns('erin'), ...oldSignIns('alice') } })
    let g = ''
    let paddock = ''
    // Each time a group as it was: whoever has left it can't do so again.
    const before = async (op) => {
      for (const x of await groups()) await admin('DELETE', `/api/groups/${x.id}`)
      await admin('PATCH', '/api/admin/settings', { adminGroups: false })
      g = await make('acme', { bob: 'member', frank: 'owner', ...op.also })
      await erin('PUT', `/api/groups/${g}/plugins`, { plugins: plugins('lint') })
      if (op.only) await admin('PATCH', '/api/admin/settings', { adminGroups: true })
      paddock = op.paddock ? (await erin('POST', '/api/paddocks', { name: 'Client A', group: g, netAllow: [] })).id : ''
    }
    const at = (mark) => () => page(g, mark)
    const members = () => who(g)
    const post = (n, role, was) => () => [['POST', `/api/groups/${g}/members`, { user: ids[n], role, was }]]
    const gone = (n) => () => [['DELETE', `/api/groups/${g}/members/${ids[n]}`, null]]
    const del = () => [['DELETE', `/api/groups/${g}`, null]]
    const press = (name, r) => button(r, name).click()
    const role = (p, name) => p.row(name).locator('.sr-text').first().innerText()
    const bob = { on: at('members'), now: members, stays: (p) => role(p, 'Bob') }
    const remove = within('Bob', (r) => press('Remove from the group', r))
    const only = async () => (await admin('GET', '/api/admin/settings')).adminGroups
    /** Once it is known. */
    const onlyThem = async (p) => {
      const v = p.at('admin-groups').locator('.sr-text').first()
      await soon(async () => (await v.innerText()) !== '')
      return v.innerText()
    }
    const flip = async (p) => {
      const t = p.at('admin-groups').locator('.sr-body .toggle')
      await t.waitFor()
      await t.click()
    }
    const roles = [
      { what: 'a new group', passkey: 0, on: () => LIST + '?at=new-group', now: async () => (await groups()).map((x) => x.name).sort().join(), sends: [['POST', '/api/groups', { name: 'platform' }]], run: within('New group', async (r) => (await r.locator('input').fill(' Platform '), await press('Create', r))) },
      { what: 'adding someone', passkey: 15, on: at('members'), now: members, sends: post('dave', 'member', ''), run: within('Add a member', async (r) => (await chosen(r, ids.dave), await press('Add', r))) },
      { what: 'making someone an owner', ...bob, passkey: 15, sends: post('bob', 'owner', 'member'), run: within('Bob', async (r) => (await chosen(r, 'owner'), await press('Save', r))) },
      { what: 'an owner made a member', ...bob, also: { bob: 'owner' }, passkey: 15, sends: post('bob', 'member', 'owner'), run: within('Bob', (r) => chosen(r, 'member')) },
    ]
    const out = [
      { what: 'giving up being an owner', passkey: 15, says: 'Stop being an owner of acme?\n\nOnly another owner, or an admin, can make you one again.', on: at('members'), now: members, stays: (p) => role(p, 'Erin'), sends: post('erin', 'member', 'owner'), run: within('Erin', (r) => chosen(r, 'member')) },
      { what: 'removing someone', ...bob, passkey: 15, says: `Remove Bob from acme?\n\nTheir ${STOPS}`, sends: gone('bob'), run: remove },
      { what: 'removing someone, with a paddock', ...bob, paddock: true, passkey: 15, says: `Remove Bob from acme?\n\nTheir ${STOPS}\n\n${HOMES}`, sends: gone('bob'), run: remove },
    ]
    const whole = [
      { what: 'its plugins', passkey: 15, on: at('plugins'), now: async () => JSON.stringify((await erin('GET', `/api/groups/${g}/plugins`)).plugins.enabledPlugins), sends: () => [['PUT', `/api/groups/${g}/plugins`, { plugins: plugins(), was: plugins('lint') }]], run: async (p) => (await p.at('plugins').getByLabel('Remove', { exact: true }).first().click(), await press('Save', p.at('plugins'))) },
      { what: 'leaving it', passkey: 0, says: `Leave acme?\n\nYour ${STOPS}`, on: at('leave'), now: members, sends: gone('erin'), run: (p) => p.at('leave').getByRole('button').click() },
      { what: 'leaving it, with a paddock', paddock: true, passkey: 0, says: `Leave acme?\n\nYour ${STOPS}\n\n${MY_HOMES}`, on: at('leave'), now: members, sends: gone('erin'), run: (p) => p.at('leave').getByRole('button').click() },
      { what: 'deleting it', passkey: 0, says: 'Delete the group acme?', on: at('delete'), now: members, sends: del, run: (p) => p.at('delete').getByRole('button').click() },
      { what: 'deleting it, with a paddock', paddock: true, passkey: 15, says: 'Delete the group acme?\n\nIts paddocks are deleted with it (Client A), and every member’s Home in them: conversations, workspace and memory.', on: at('delete'), now: async () => `${await members()} ${(await erin('GET', '/api/state')).paddocks.some((x) => x.id === paddock)}`, sends: del, run: (p) => p.at('delete').getByRole('button').click() },
    ]
    // An admin who isn't in it: the same checks, and what they can't see is
    // said as it may be, and asked for whether it is there or not.
    const other = 'The paddocks it has are deleted with it, and every member’s Home in them: conversations, workspace and memory.'
    const admins = [
      { what: 'an admin adding someone', passkey: 15, on: at('members'), now: members, sends: post('dave', 'member', ''), run: within('Add a member', async (r) => (await chosen(r, ids.dave), await press('Add', r))) },
      { what: 'an admin removing someone', ...bob, passkey: 15, says: `Remove Bob from acme?\n\nTheir ${STOPS}\n\n${HOMES}`, sends: gone('bob'), run: remove },
      { what: 'an admin deleting it, with a paddock', paddock: true, passkey: 15, says: `Delete the group acme?\n\n${other}`, on: at('delete'), now: members, sends: del, run: (p) => p.at('delete').getByRole('button').click() },
      { what: 'an admin deleting it, without one', passkey: 15, says: `Delete the group acme?\n\n${other}`, on: at('delete'), now: members, sends: del, run: (p) => p.at('delete').getByRole('button').click() },
      { what: 'only admins making groups', passkey: 15, on: () => LIST + '?at=admin-groups', now: only, stays: onlyThem, sends: [['PATCH', '/api/admin/settings', { adminGroups: true }]], run: flip },
      { what: 'everyone making groups', only: true, passkey: 15, on: () => LIST + '?at=admin-groups', now: only, stays: onlyThem, sends: [['PATCH', '/api/admin/settings', { adminGroups: false }]], run: async (p) => (await flip(p), await press('Save', p.at('admin-groups'))) },
    ]
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const n = await asking({ where, browser, srv, size, base, who: part === 'admins' ? 'alice' : 'erin', all: { roles, out, whole, admins }[part], before })
    console.log(`${where}: ${n} changes`)
  }

  /** What each row says and what is in it, for everybody. */
  async function roles(browser, size) {
    const where = `groups-roles, ${size}`
    const { srv, admin, erin, ids, make, who } = await people(`gr${size[0]}`)
    const g = await make('acme', { bob: 'member', frank: 'member' })
    const alone = await make('solo', {})
    for (const x of ['hush-app', 'hush-docs']) await erin('POST', '/api/projects', { kind: 'new', name: x, runtime: 'container', group: g })
    await erin('POST', '/api/paddocks', { name: 'hush client', group: g, netAllow: [] })
    await erin('PUT', `/api/groups/${g}/plugins`, { plugins: { ...plugins('lint'), enabledPlugins: { 'lint@acme-tools': true, 'format@acme-tools': false } } })
    const manage = { edit: 'member,owner', remove: true }
    const PROJECTS = ['hush-app', 'hush-docs', 'New group project']
    for (const [as, id, wanted] of [
      ['erin', g, { lead: '3 members · you are an owner', members: ['Erin | you · erin | owner | last', 'Bob | bob | member | member,owner +', 'Frank | frank | member | member,owner +', 'Add a member'], projects: PROJECTS, plugins: '1 on, 1 off', editable: true, end: ['leave: You are its only owner: make someone else an owner first', 'delete: Delete or move its projects first'] }],
      ['bob', g, { lead: '3 members · you are a member', members: ['Bob | you · bob | member', 'Erin | erin | owner', 'Frank | frank | member'], projects: PROJECTS, plugins: '1 on, 1 off', end: ['leave: button'] }],
      ['frank', g, { lead: '3 members · you are a member', members: ['Frank | you · frank | member | member,owner', 'Bob | bob | member | member,owner +', 'Erin | erin | owner | last', 'Add a member'], projects: PROJECTS, plugins: '1 on, 1 off', editable: true, end: ['leave: button', 'delete: Delete or move its projects first'] }],
      ['alice', g, { lead: '3 members · you manage it as an admin', members: ['Bob | bob | member | member,owner +', 'Erin | erin | owner | last', 'Frank | frank | member | member,owner +', 'Add a member'], projects: ['Only its members see them.'], plugins: '1 on, 1 off', editable: true, end: ['delete: button'] }],
      ['erin', alone, { lead: '1 member · you are an owner', members: ['Erin | you · erin | owner | last', 'Add a member'], projects: ['No group projects yet.', 'New group project'], plugins: 'None', editable: true, end: ['leave: You are the only one in it: delete it instead', 'delete: button'] }],
    ]) {
      const p = await open(browser, srv, size, as)
      const heard = []
      p.page.on('response', async (r) => r.url().includes('/api/') && heard.push([new URL(r.url()).pathname, await r.text().catch(() => '')]))
      await p.go(page(id))
      await drawn(p)
      const got = { lead: await p.page.locator('.set-main .set-lead').innerText(), members: [], projects: await p.at('projects').locator('.sr-name').allInnerTexts(), end: [] }
      for (const r of await p.at('members').locator('.sb-rows > .sr').all()) {
        const [name, sub, value] = await Promise.all(['.sr-name', '.sr-sub', '.sr-text'].map(async (x) => ((await r.locator(x).count()) ? r.locator(x).first().innerText() : '')))
        let does = ''
        if (name !== 'Add a member' && (await r.locator('.sr-btn').count())) {
          await p.opened(r)
          const s = r.locator('select')
          const kick = button(r, 'Remove from the group')
          does = (await s.isDisabled()) ? ((await r.getByText('The only owner.').count()) && !((await kick.count()) && (await kick.isEnabled())) ? 'last' : 'disabled') : (await s.locator('option').allInnerTexts()).join() + ((await kick.count()) ? ' +' : '')
        }
        got.members.push([name, sub, value, does].filter(Boolean).join(' | '))
      }
      await soon(async () => (await p.at('plugins').locator('.sr-text').first().innerText()) !== '', 3000)
      got.plugins = await p.at('plugins').locator('.sr-text').first().innerText()
      await p.opened(p.at('plugins'))
      await soon(async () => !(await p.at('plugins').locator('.sr-body .spinner').count()))
      if (await button(p.at('plugins'), 'Save').count()) got.editable = true
      for (const x of ['leave', 'delete']) if (await p.at(x).count()) got.end.push(`${x}: ${(await p.at(x).getByRole('button').count()) ? 'button' : await p.at(x).locator('.sr-sub').innerText()}`)
      for (const k of new Set([...Object.keys(wanted), ...Object.keys(got)])) if (JSON.stringify(wanted[k]) !== JSON.stringify(got[k])) fail(where, `${as}, ${id === g ? 'acme' : 'solo'}, ${k}: ${JSON.stringify(got[k])}, not ${JSON.stringify(wanted[k])}`)
      if (as === 'alice') for (const [from, text] of [...heard, ['the page', await p.page.content()]]) if (text.includes('hush')) fail(where, `alice gets what only its members see (${from})`)
      await p.ctx.close()
    }
    // The lists: whose groups they are, and who may make one.
    const list = async (as) => {
      const p = await open(browser, srv, size, as)
      const heard = []
      p.page.on('response', async (r) => r.url().includes('/api/') && heard.push(await r.text().catch(() => '')))
      await p.go(LIST)
      await drawn(p)
      const said = (await p.page.locator('.set-main .sb-page .sr').allInnerTexts()).map((x) => x.split(/\s*\n\s*/).filter(Boolean).join(' | '))
      return { p, said, heard }
    }
    for (const [as, wanted] of [
      ['erin', ['acme | 3 members · 2 projects | owner', 'solo | 1 member · 0 projects | owner', 'New group']],
      ['frank', ['acme | 3 members · 2 projects | member', 'New group', 'solo | 1 member', 'Only admins can create groups | Off']],
    ]) {
      const { p, said } = await list(as)
      if (JSON.stringify(said) !== JSON.stringify(wanted)) fail(where, `${as}'s groups: ${JSON.stringify(said)}, not ${JSON.stringify(wanted)}`)
      await p.ctx.close()
    }
    const dave = await list('dave')
    if (!dave.said[0]?.startsWith('You are not in any group yet.') || !dave.said[1]?.startsWith('New group') || dave.said.length !== 2) fail(where, `dave's groups: ${JSON.stringify(dave.said)}`)
    if ((await dave.p.at('new-group').locator('.sr-btn').getAttribute('aria-expanded')) !== 'true') fail(where, 'without any, the way to make one isn’t open')
    // (What is typed for one goes once only admins may make them; nothing says it isn't saved.)
    await dave.p.at('new-group').locator('input').fill('mine')
    await admin('PATCH', '/api/admin/settings', { adminGroups: true })
    await dave.p.go(LIST)
    if (!(await shows(dave.p.at('new-group').getByText('On this server, only admins create groups.')))) fail(where, 'only admins make groups, and it isn’t said')
    if (await dave.p.at('new-group').locator('.sr-btn, input').count()) fail(where, 'only admins make groups, and dave could')
    for (const text of dave.heard) for (const x of [g, alone, 'hush']) if (text.includes(x)) fail(where, `dave gets ${x}`)
    await dave.p.go(page(g))
    if (!(await shows(dave.p.page.getByText('No such group (any more).')))) fail(where, 'a group that isn’t dave’s: it isn’t said not to be there')
    if (await dave.p.page.locator('.set-main .sr').count()) fail(where, 'a group that isn’t dave’s has rows')
    await dave.p.ctx.close()
    await admin('PATCH', '/api/admin/settings', { adminGroups: false })

    // Made an owner, a member again, and taken out, while the page is open: it follows.
    const p = await open(browser, srv, size, 'bob')
    await p.go(page(g, 'members'))
    await drawn(p)
    const set = (role) => erin('POST', `/api/groups/${g}/members`, { user: ids.bob, role })
    if (await p.row('Add a member').count()) fail(where, 'a member could add someone')
    await set('owner')
    await p.row('Add a member').waitFor()
    await p.opened(p.row('Add a member'))
    await chosen(p.row('Add a member'), ids.dave)
    await p.opened(p.row('Frank'))
    await chosen(p.row('Frank'), 'owner')
    if ((await p.page.locator('.set-main .sr-unsaved').count()) !== 2) fail(where, 'chosen, it isn’t said that it isn’t saved')
    await set('member')
    await p.row('Add a member').waitFor({ state: 'detached' })
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'no owner any more, what was chosen still counts as not saved')
    await set('owner')
    await p.row('Add a member').waitFor()
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'an owner again, what was chosen before is back')
    await erin('DELETE', `/api/groups/${g}/members/${ids.bob}`)
    if (!(await shows(p.page.getByText('No such group (any more).')))) fail(where, 'taken out of it, the page is still there')
    if (await p.page.locator('.set-main .sr').count()) fail(where, 'taken out of it, there are still rows')
    if ((await who(g)) !== 'erin:owner frank:member') fail(where, `now ${await who(g)}`)
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Two devices at once. deaf: this one hasn't heard from the server of what the other did. */
  async function devices(browser, size) {
    const where = `groups-devices, ${size}`
    const { srv, admin, erin, ids, make, who, groups } = await people(`gd${size[0]}`)
    const g = await make('acme', { bob: 'member', frank: 'member' })
    const there = (n, role) => (role ? erin('POST', `/api/groups/${g}/members`, { user: ids[n], role }) : erin('DELETE', `/api/groups/${g}/members/${ids[n]}`))
    const p = await open(browser, srv, size, 'erin', { init: sockets, workers: false })
    const deaf = (v) => p.page.evaluate((v) => void (window.__deaf = v), v)
    const toast = (text) => p.page.locator('.toast').getByText(text)
    const visit = async (name, id = g) => {
      await p.go(page(id))
      await drawn(p)
      if (!name) return
      await p.opened(p.row(name))
      return p.row(name)
    }
    const are = async (what, wanted) => {
      if (!(await soon(async () => (await who(g)) === wanted, 3000))) fail(where, `${what}: now ${await who(g)}, not ${wanted}`)
    }

    // A role for someone who was taken out: they don't come back by it.
    let r = await visit('Bob')
    await deaf(true)
    await there('bob', '')
    await chosen(r, 'owner')
    await button(r, 'Save').click()
    // (The answer says who they are now: nobody here.)
    if (!(await soon(async () => !(await p.row('Bob').count())))) fail(where, 'taken out meanwhile, and there is still a row for them')
    await are('a role for someone who was taken out', 'erin:owner frank:member')
    // An owner, made a member as it is tapped, meanwhile taken out.
    await there('bob', 'owner')
    r = await visit('Bob')
    await deaf(true)
    await there('bob', '')
    await chosen(r, 'member')
    if (!(await shows(toast(MEANWHILE)))) fail(where, 'an owner taken out meanwhile, made a member: nothing is said')
    await are('an owner taken out meanwhile', 'erin:owner frank:member')
    // Added there, and as an owner: adding them here doesn't make them less.
    r = await visit('Add a member')
    await chosen(r, ids.bob)
    await deaf(true)
    await there('bob', 'owner')
    await button(r, 'Add').click()
    if (!(await shows(toast(MEANWHILE)))) fail(where, 'added meanwhile, as an owner: nothing is said')
    if (!(await soon(async () => (await p.row('Bob').locator('.sr-text').first().innerText()) === 'owner'))) fail(where, 'added meanwhile, the page doesn’t say as what')
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'added meanwhile, there is still something to save')
    await are('added meanwhile', 'bob:owner erin:owner frank:member')
    // Heard of: chosen here, and the same there, or gone.
    r = await visit('Frank')
    await chosen(r, 'owner')
    await there('frank', 'owner')
    if (!(await soon(async () => !(await p.page.locator('.set-main .sr-unsaved').count())))) fail(where, 'the same on another device, and still not saved')
    await there('frank', 'member')
    r = await visit('Frank')
    await chosen(r, 'owner')
    await there('frank', '')
    await p.row('Frank').waitFor({ state: 'detached' })
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'taken out on another device, their role still counts as not saved')
    r = await visit('Add a member')
    await chosen(r, ids.frank)
    await there('frank', 'member')
    await p.row('Frank').waitFor()
    if (!(await soon(async () => !(await p.page.locator('.set-main .sr-unsaved').count())))) fail(where, 'added on another device, and still chosen to be added')

    // The last owner: here two, there one of them has just gone.
    r = await visit('Bob')
    await deaf(true)
    await there('bob', 'member')
    r = p.row('Erin')
    await p.opened(r)
    p.page.once('dialog', (d) => d.accept())
    await chosen(r, 'member')
    if (!(await shows(toast(LAST)))) fail(where, 'the only owner by now, made a member: nothing is said')
    if ((await r.locator('select').inputValue()) !== 'owner') fail(where, 'the only owner, and the page says they are none')
    p.page.once('dialog', (d) => d.accept())
    await p.at('leave').getByRole('button').click()
    if (!(await soon(async () => (await toast(LAST).count()) > 0))) fail(where, 'the only owner by now, leaving: nothing is said')
    if ((await hash(p)) !== page(g)) fail(where, `the only owner can’t leave, and the page is ${await hash(p)}`)
    await are('the only owner', 'bob:member erin:owner frank:member')

    // Its plugins, changed there: they are shown, and mine aren't put over them.
    await erin('PUT', `/api/groups/${g}/plugins`, { plugins: plugins('lint') })
    r = await visit('Plugins')
    await r.getByText('lint').first().waitFor()
    await erin('PUT', `/api/groups/${g}/plugins`, { plugins: plugins('lint', 'format') })
    await r.getByLabel('Remove', { exact: true }).first().click()
    await button(r, 'Save').click()
    if (!(await shows(r.getByText(ELSEWHERE)))) fail(where, 'its plugins, changed on another device: nothing is said')
    const set = async () => Object.keys((await erin('GET', `/api/groups/${g}/plugins`)).plugins.enabledPlugins).sort().join()
    if ((await set()) !== 'format@acme-tools,lint@acme-tools') fail(where, `its plugins are ${await set()}`)
    await button(r, 'Keep that one').click()
    if (!(await shows(r.getByText('format').first()))) fail(where, 'its plugins aren’t shown as they are now')
    // (Closed, the row says what there is once it is saved.)
    await r.getByLabel('Remove', { exact: true }).first().click()
    await button(r, 'Save').click()
    if (!(await soon(async () => (await r.locator('.sr-text').first().innerText()) === '1 on'))) fail(where, `saved, the row says ${await r.locator('.sr-text').first().innerText()}`)

    // Deleted there, with something chosen here; and a name that is taken.
    const late = await make('late', { bob: 'member' })
    r = await visit('Bob', late)
    await chosen(r, 'owner')
    await erin('DELETE', `/api/groups/${late}`)
    if (!(await shows(p.page.getByText('No such group (any more).')))) fail(where, 'deleted on another device, the page doesn’t say so')
    await p.page.evaluate((x) => void (location.hash = x), LIST)
    await p.at('new-group').waitFor()
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'what was chosen for a deleted one still counts as not saved')
    await p.opened(p.at('new-group'))
    const name = p.at('new-group').locator('input')
    await name.fill('acme')
    await button(p.at('new-group'), 'Create').click()
    if (!(await shows(p.page.locator('.toast').first()))) fail(where, 'a name that is taken: nothing is said')
    if ((await name.inputValue()) !== 'acme' || (await hash(p)) !== LIST) fail(where, 'a name that is taken: what was typed is gone')
    if ((await groups()).length !== 1) fail(where, 'there are two groups of one name')
    await p.ctx.close()

    // Who may make groups, turned there.
    const a = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    await a.go(LIST + '?at=admin-groups')
    const t = a.at('admin-groups').locator('.sr-body .toggle')
    await t.click()
    if (!(await soon(async () => (await admin('GET', '/api/admin/settings')).adminGroups))) fail(where, 'only admins making groups isn’t saved as it is tapped')
    await soon(async () => (await a.at('admin-groups').locator('.sr-text').first().innerText()) === 'On')
    await t.click()
    await button(a.at('admin-groups'), 'Save').waitFor()
    if (!(await admin('GET', '/api/admin/settings')).adminGroups) fail(where, 'everyone making groups is saved without Save')
    await a.page.evaluate(() => void (location.hash = '#/settings/look'))
    await a.at('theme').waitFor()
    await a.page.goBack()
    if (!(await soon(async () => (await a.at('admin-groups').locator('.sr-unsaved').count()) > 0))) fail(where, 'who may make groups: gone from the page, what was chosen is gone')
    await a.ctx.close()
    console.log(where + ': done')
  }

  /** There and back, also from where it was before; making one, leaving and
   *  deleting it; and an invitation that leads into it. */
  async function ways(browser, size) {
    const where = `groups-ways, ${size}`
    const { srv, admin, erin, ids, make, who, groups } = await people(`gw${size[0]}`)
    const g = await make('acme', { bob: 'owner', frank: 'member' })
    const app = (await erin('POST', '/api/projects', { kind: 'new', name: 'acme-app', runtime: 'container', group: g })).id
    await erin('PUT', `/api/groups/${g}/plugins`, { plugins: plugins('lint') })
    const p = await open(browser, srv, size, 'erin')
    const go = (x) => p.page.evaluate((x) => void (location.hash = x), x)
    // From the topic of the plugins to the group's, opened; Back is on the row it was opened from.
    await p.go('#/settings/tools')
    const row = p.page.locator(`.set-main .sr-go[href="${page(g, 'plugins')}"]`)
    await row.click()
    await drawn(p)
    if (!(await standsOut(p.page, ['plugins']))) fail(where, 'the plugins’ topic doesn’t lead to the group’s')
    if ((await p.at('plugins').locator('.sr-btn').first().getAttribute('aria-expanded')) !== 'true') fail(where, 'the group’s plugins aren’t open')
    await p.at('plugins').getByLabel('Remove', { exact: true }).first().click()
    await p.page.goBack()
    await row.waitFor()
    if (!(await soon(() => row.evaluate((el) => el === document.activeElement), 2000))) fail(where, 'back from the group, the focus isn’t on its row')
    if (!(await row.locator('.sr-unsaved').count())) fail(where, 'the plugins’ topic doesn’t say that the group’s aren’t saved')
    // Its list says so too, and it is still there.
    await p.go(LIST)
    await go('#/settings/tools')
    await row.click()
    await p.at('plugins').getByLabel('Remove', { exact: true }).first().click()
    await go(LIST)
    const mine = p.page.locator(`.set-main .sr-go[href="${page(g)}"]`)
    await mine.waitFor()
    if (!(await mine.locator('.sr-unsaved').count())) fail(where, 'the list doesn’t say that something of the group isn’t saved')
    await mine.click()
    await drawn(p)
    await p.opened(p.at('plugins'))
    await button(p.at('plugins'), 'Undo').click()
    if (!(await soon(async () => !(await p.page.locator('.set-main .sr-unsaved').count())))) fail(where, 'undone, it still isn’t saved')

    // Where they were before.
    const old = async (q, from, to, at) => {
      await q.go(from)
      if (!(await soon(async () => (await hash(q)) === to))) fail(where, `${from} leads to ${await hash(q)}, not ${to}`)
      if (at && !(await standsOut(q.page, [at]))) fail(where, `${from}: ${at} doesn’t stand out`)
    }
    for (const [from, to, at] of [
      ['#/groups', LIST],
      ['#/groups?at=groups', LIST, 'groups'],
      ['#/groups?at=new-group', LIST, 'new-group'],
      [`#/groups/${g}`, page(g)],
      ...['members', 'projects', 'plugins', 'delete'].map((x) => [`#/groups/${g}?at=${x}`, page(g), x]),
    ]) await old(p, from, to, at)
    const a = await open(browser, srv, size, 'alice')
    await old(a, '#/admin/users?at=admin-groups', LIST, 'admin-groups')
    if ((await a.at('admin-groups').locator('.sr-btn').getAttribute('aria-expanded')) !== 'true') fail(where, 'who may make groups isn’t open')
    // Nobody is left to add: that is said, with the way to invite someone.
    await a.go(page(g, 'members'))
    await a.opened(a.row('Add a member'))
    await a.row('Add a member').getByRole('link', { name: 'Invite someone' }).click()
    if (!(await soon(async () => (await hash(a)).startsWith('#/settings/users')))) fail(where, `inviting someone leads to ${await hash(a)}`)
    if (await a.at('admin-groups').count()) fail(where, 'who may make groups is in two places')
    await a.ctx.close()

    // To one of its projects and back; a new one of the group's.
    await p.go(page(g))
    const its = p.page.locator(`.set-main .sr-go[href="#/p/${app}"]`)
    await its.click()
    if (!(await soon(async () => (await hash(p)).startsWith(`#/p/${app}`)))) fail(where, `its project: ${await hash(p)}`)
    await p.page.goBack()
    await its.waitFor()
    await p.row('New group project').locator('.sr-go').click()
    const whose = p.page.locator('select', { has: p.page.locator(`option[value="${g}"]`) }).first()
    await whose.waitFor()
    if ((await whose.inputValue()) !== g) fail(where, 'a new project of the group’s isn’t the group’s')

    // Making one: only a name that fits; what is typed stays; it opens its page, and Back is the list.
    await p.go(LIST)
    const add = p.at('new-group')
    await p.opened(add)
    for (const [x, fits] of [['', false], ['a b', false], ['Ümlaut', false], ['x'.repeat(33), false], ['Design_2', true]]) {
      await add.locator('input').fill(x)
      if ((await button(add, 'Create').isEnabled()) !== fits) fail(where, `a group called "${x}" ${fits ? 'can’t' : 'can'} be made`)
    }
    await go('#/settings/look')
    await p.at('theme').waitFor()
    await p.page.goBack()
    await add.waitFor()
    if (!(await soon(() => add.locator('.sr-unsaved').count(), 2000))) fail(where, 'a new one that was typed isn’t said not to be saved')
    await p.opened(add)
    if ((await add.locator('input').inputValue()) !== 'Design_2') fail(where, 'a new one that was typed is gone')
    await add.locator('input').press('Enter')
    await p.page.getByRole('heading', { name: 'design_2' }).waitFor()
    const made = (await groups()).find((x) => x.name === 'design_2')?.id
    if ((await hash(p)) !== page(made)) fail(where, `made, it leads to ${await hash(p)}`)
    if (!(await p.at('delete').getByRole('button').count())) fail(where, 'a new one can’t be deleted')
    await p.page.goBack()
    await mine.waitFor()
    if (await add.locator('.sr-unsaved').count()) fail(where, 'made, the row to make one still says that it isn’t saved')
    // Deleted, and left: the list, without it, and Back isn't on what is gone.
    const inList = (id) => p.page.locator(`.set-main .sr-go[href="${page(id)}"]`).count()
    for (const [at, id] of [['delete', made], ['leave', g]]) {
      await p.go(page(id))
      await drawn(p)
      const last = await p.page.locator('.set-main .sr[data-at]').last().getAttribute('data-at')
      if (last !== 'delete') fail(where, `the last one on the page is ${last}`)
      p.page.once('dialog', (d) => d.accept())
      await p.at(at).getByRole('button').click()
      if (!(await soon(async () => (await hash(p)) === LIST))) fail(where, `${at}: it leads to ${await hash(p)}`)
      await p.at('new-group').waitFor()
      if (await inList(id)) fail(where, `${at}: it is still in the list`)
      if (!(await p.page.locator('.toast').count())) fail(where, `${at}: nothing says that it is done`)
    }
    if ((await who(g)) !== 'bob:owner frank:member') fail(where, `left, it has ${await who(g)}`)
    await p.go(page(g))
    if (!(await shows(p.page.getByText('No such group (any more).')))) fail(where, 'left, its page is still there')
    await p.ctx.close()
    // An admin who leaves still manages it, as one who isn't in it.
    const f = await open(browser, srv, size, 'frank')
    await f.go(page(g))
    await drawn(f)
    f.page.once('dialog', (d) => d.accept())
    await f.at('leave').getByRole('button').click()
    await f.page.getByText('Other groups').waitFor()
    if (!(await f.page.locator(`.set-main .sr-go[href="${page(g)}"]`).count())) fail(where, 'an admin who left it doesn’t manage it any more')
    await f.ctx.close()

    // The checklist of a new member leads to their groups, and an invitation into one.
    const inv = await admin('POST', '/api/admin/invites', { admin: false, note: '', groups: { [g]: 'member' } })
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const n = await open(browser, srv, size, null, { base })
    if (opt.browser === 'chromium') {
      const cdp = await n.ctx.newCDPSession(n.page)
      await cdp.send('WebAuthn.enable')
      await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } })
    }
    await n.page.goto(base + '/?invite=' + new URL(inv.url, base).searchParams.get('invite'))
    if (!(await shows(n.page.getByText('You’ll join: acme')))) fail(where, 'the invitation doesn’t say which group it is for')
    if (opt.browser === 'chromium') {
      await n.page.getByLabel('User name').fill('grace')
      await n.page.getByLabel('Display name').fill('Grace')
      await n.page.locator('form button[type=submit]').click()
      const inIt = async () => Object.values((await groups()).find((x) => x.id === g).members).sort().join()
      if (!(await soon(async () => (await inIt()) === 'member,owner'))) fail(where, `invited, and in it are ${await inIt()}`)
      // (Signed in, it is Collie that is there.)
      await n.page.getByLabel('User name').waitFor({ state: 'detached' })
      await n.page.goto(`${base}/?in${LIST}`)
      const theirs = n.page.locator(`.set-main .sr-go[href="${page(g)}"]`)
      if (!(await shows(theirs))) fail(where, 'invited into it, they don’t have it in their list')
      if (!/2 members[^]*member/.test(await theirs.innerText())) fail(where, `invited into it: ${await theirs.innerText()}`)
      await theirs.click()
      await drawn(n)
      if (await n.row('Add a member').count()) fail(where, 'invited as a member, they could add someone')
    }
    await n.ctx.close()
    console.log(where + ': done')
  }

  /** Late answers move nothing, and the pages ask for no more than what they say. */
  async function steady(browser, size) {
    const where = `groups-steady, ${size}`
    const { srv, erin, ids, make } = await people(`gs${size[0]}`)
    const g = await make('acme', { bob: 'member', frank: 'member', dave: 'owner' })
    await erin('PUT', `/api/groups/${g}/plugins`, { plugins: plugins('lint') })
    const url = `/api/groups/${g}/plugins`
    const p = await open(browser, srv, size, 'erin', { init: `localStorage.setItem('collie.start.${ids.erin}', 'hidden')`, workers: false })
    const got = []
    p.page.on('request', (r) => /\/api\//.test(r.url()) && got.push(new URL(r.url()).pathname))
    const places = () => p.page.locator('.set-main .sr').evaluateAll((l) => l.map((e) => [e.dataset.at, Math.round(e.getBoundingClientRect().top - l[0].getBoundingClientRect().top), e.offsetHeight].join(' ')).join('\n'))
    let answer
    const held = new Promise((ok) => (answer = ok))
    await p.page.route('**' + url, async (r) => (await held, r.continue().catch(() => {})))
    await p.go(page(g))
    await drawn(p)
    const first = await places()
    answer()
    await p.at('plugins').getByText('1 on').waitFor()
    if ((await places()) !== first) fail(where, `what its plugins are comes late, and moves the rows:\n${first}\n→\n${await places()}`)
    if (got.filter((x) => x === url).length !== 1) fail(where, `its plugins are asked for ${got.filter((x) => x === url).length} times`)
    const heavy = got.filter((x) => /catalog|admin|metrics|storage|containers|github\/used|claude\/accounts/.test(x))
    if (heavy.length) fail(where, `the page asks for ${heavy.join(', ')}`)
    // A role that changes moves nobody.
    const names = () => p.at('members').locator('.sr-name').allInnerTexts()
    const order = (await names()).join()
    if (order !== 'Erin,Bob,Dave,Frank,Add a member') fail(where, `the members are in the order ${order}`)
    await erin('POST', `/api/groups/${g}/members`, { user: ids.frank, role: 'owner' })
    await soon(async () => (await p.row('Frank').locator('.sr-text').first().innerText()) === 'owner')
    if ((await names()).join() !== order || (await places()) !== first) fail(where, 'a role that changes on another device moves the rows')
    for (const at of [LIST, page(g)]) {
      await p.go(at)
      await drawn(p)
      if (await p.page.evaluate(() => document.documentElement.scrollWidth > innerWidth || document.querySelector('.set-main').scrollWidth > document.querySelector('.set-main').clientWidth)) fail(where, `${at} scrolls sideways`)
    }
    for (const b of await p.page.locator('.set-main .sr-btn').all()) if ((await b.getAttribute('aria-expanded')) === 'false') await b.click()
    await p.at('plugins').getByText('lint').first().waitFor()
    await sleep(200)
    if (await p.page.evaluate(() => document.querySelector('.set-main').scrollWidth > document.querySelector('.set-main').clientWidth)) fail(where, 'with all rows open, the page scrolls sideways')
    if (size === 'phone') {
      const low = await p.page.locator('.set-main .sr-btn').evaluateAll((l) => l.filter((e) => e.offsetHeight && e.offsetHeight < 44).map((e) => `${e.textContent.slice(0, 30)} ${e.offsetHeight}px`))
      if (low.length) fail(where, `lower than 44px: ${low.join(', ')}`)
    }
    // Its plugins can't be read: the rest is there.
    await p.page.unroute('**' + url)
    await p.page.route('**' + url, (r) => r.fulfill({ status: 500, json: { error: 'no' } }))
    await p.go(page(g))
    await drawn(p)
    if ((await names()).join() !== order || !(await p.at('leave').count())) fail(where, 'its plugins can’t be read, and the page isn’t there')
    await p.opened(p.at('plugins'))
    if (!(await shows(p.at('plugins').getByText('This can’t be read right now.')))) fail(where, 'its plugins can’t be read: it isn’t said')
    await p.page.unroute('**' + url)
    await button(p.at('plugins'), 'Try again').click()
    if (!(await shows(p.at('plugins').getByText('lint').first()))) fail(where, 'its plugins, tried again, aren’t there')
    await p.ctx.close()
    console.log(where + ': done')
  }

  const part = (x) => (browser, size) => asks(browser, size, x)
  return { 'groups-asks-roles': part('roles'), 'groups-asks-out': part('out'), 'groups-asks-whole': part('whole'), 'groups-asks-admins': part('admins'), 'groups-roles': roles, 'groups-devices': devices, 'groups-ways': ways, 'groups-steady': steady }
}
