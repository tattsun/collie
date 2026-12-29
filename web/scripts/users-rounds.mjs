// The accounts of a server in a real browser, for settings-browser-check.mjs:
// what each thing an admin does with them asks first and what it sends, what
// is there for whom, two devices at once, and the ways to the page and back:
// from where it was before, from a notification, a banner and a group's page.
import crypto from 'node:crypto'
import fs from 'node:fs'
import { sleep } from '../../tools/demo/common.mjs'
import { sockets } from './project-rounds.mjs'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const LIST = '#/settings/users'
const MOVE = 'Move projects & schedules…'

export function usersRounds({ opt, sizes, fail, standsOut, server, bin, podman }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const button = (r, name) => r.getByRole('button', { name, exact: true })
  const hash = (p) => p.page.evaluate(() => location.hash)
  const drawn = (p) => p.at('users').waitFor()
  const said = (p, name) => p.row(name).locator('.sr-text').first().innerText()
  const dialog = (p) => p.page.getByRole('dialog').first()

  /** alice and frank are admins; bob and carol are in frank's group acme;
   *  the others are in none. */
  async function people(name, { others = ['dave', 'erin'], admins = ['alice', 'frank'], ...more } = {}) {
    const srv = await server(name, bin, {
      names: ['alice', 'frank', 'bob', 'carol', ...others],
      args: ['--podman', podman],
      projects: ['shop'],
      passkeys: true,
      ...more,
      edit: (file) => file.users.forEach((u) => (u.admin = admins.includes(u.name))),
    })
    const as = (who) => (...a) => srv.api(more.signIns ? `${who} sets` : who, ...a)
    const frank = as('frank')
    const all = async () => (await as(admins.at(-1))('GET', '/api/admin/users')).users
    const ids = Object.fromEntries((await all()).map((u) => [u.name, u.id]))
    const waiting = async () => (await frank('GET', '/api/state')).security.recoveries || []
    /** acme, with a paddock; and a Home of bob's in it that is kept since he left. */
    const team = async () => {
      const g = (await frank('POST', '/api/groups', { name: 'acme' })).id
      const paddock = (await frank('POST', '/api/paddocks', { name: 'Client A', group: g, netAllow: [] })).id
      return { g, paddock }
    }
    const leave = async ({ g, paddock }, who = 'bob', by = as(who)) => {
      await frank('POST', `/api/groups/${g}/members`, { user: ids[who], role: 'member' })
      await by('POST', `/api/paddocks/${paddock}/home`, {})
      await frank('DELETE', `/api/groups/${g}/members/${ids[who]}`)
    }
    const homes = async () => (await frank('GET', '/api/admin/held-homes')).homes
    return { srv, as, frank, all, ids, waiting, team, leave, homes }
  }
  /** "alice:admin bob dave:disabled" */
  const accounts = (list) => list.map((u) => u.name + (u.admin ? ':admin' : '') + (u.disabled ? ':disabled' : '')).sort().join(' ')

  async function asks(browser, size, part) {
    const where = `users-asks-${part}, ${size}`
    const spare = ['dave', 'erin', 'gina', 'hans', 'iris', 'jack']
    const { srv, frank, all, ids, waiting, team, leave, homes } = await people(`u${part.slice(0, 2)}${size[0]}`, { others: spare, signIns: { ...oldSignIns('alice'), ...oldSignIns('frank'), 'bob sets': ['bob', -60] } })
    const it = part === 'homes' ? await team() : {}
    const invites = async () => (await frank('GET', '/api/admin/users')).invites
    const patch = (who, body) => frank('PATCH', `/api/admin/users/${ids[who]}`, body)
    /** Whom it is about: whoever is deleted doesn't come back. */
    let who = 'dave'
    const names = Object.fromEntries(spare.map((n) => [n, n[0].toUpperCase() + n.slice(1)]))
    /** The request, the invitation or the kept Home it is about. */
    let id = ''
    const before = async (op) => {
      const now = await all()
      who = spare.find((n) => now.some((u) => u.name === n))
      for (const u of now) if (!!u.admin !== ['alice', 'frank'].includes(u.name)) await patch(u.name, { admin: !u.admin })
      if (now.find((u) => u.name === who).disabled) await patch(who, { disabled: false })
      if (op.was) await patch(who, op.was)
      for (const x of await waiting()) await frank('DELETE', `/api/admin/recoveries/${x.id}`)
      for (const x of await invites()) await frank('DELETE', `/api/admin/invites/${x.hash}`)
      if (op.asked) {
        await srv.api(op.asked + ' sets', 'POST', `/api/admin/users/${ids[who]}/link`)
        id = (await waiting())[0].id
      }
      if (op.invited) {
        await frank('POST', '/api/admin/invites', { admin: false, note: 'Hana', groups: {} })
        id = (await invites())[0].hash
      }
      if (part === 'leaving') {
        await frank('POST', '/api/projects', { kind: 'new', name: `notes-${crypto.randomUUID().slice(0, 6)}`, runtime: 'container' })
        await frank('POST', `/api/admin/users/${ids.frank}/transfer`, { to: `user:${ids[who]}`, scheduleOwner: '', shareSessions: false })
      }
      if (part === 'homes') {
        for (const h of await homes()) await frank('DELETE', `/api/admin/held-homes/${h.id}`)
        await leave(it, 'bob')
        if (op.back) await frank('POST', `/api/groups/${it.g}/members`, { user: ids.bob, role: 'member' })
        id = (await homes()).find((h) => !!h.member === !!op.back).id
      }
    }
    const within = (name, f) => async (p) => {
      const r = p.row(typeof name === 'function' ? name() : name)
      await r.waitFor()
      await p.opened(r)
      await f(r, p)
    }
    const their = (f) => within(() => names[who], f)
    const everyone = async () => accounts(await all())
    const one = { on: () => LIST, now: everyone, stays: (p) => said(p, names[who]) }
    const send = (body) => () => [['PATCH', `/api/admin/users/${ids[who]}`, body]]
    const press = (name) => (r) => button(r, name).click()
    const roles = [
      { what: 'making someone an admin', ...one, passkey: 15, sends: send({ admin: true }), run: their(async (r) => (await r.locator('select').selectOption('admin'), await press('Save')(r))) },
      { what: 'an admin made a member', ...one, was: { admin: true }, passkey: 15, sends: send({ admin: false }), run: their((r) => r.locator('select').selectOption('member')) },
      { what: 'giving up being an admin', ...one, stays: (p) => said(p, 'Alice'), passkey: 15, says: 'Stop being an admin?\n\nOnly another admin can make you one again.', sends: () => [['PATCH', `/api/admin/users/${ids.alice}`, { admin: false }]], run: within('Alice', (r) => r.locator('select').selectOption('member')) },
      { what: 'disabling someone', ...one, passkey: 15, says: () => `Disable ${names[who]}?\n\nThey are signed out everywhere, their agents and terminals are stopped at once, and their GitHub connections end. Nothing else of theirs is deleted.`, sends: send({ disabled: true }), run: their(press('Disable')) },
      { what: 'enabling someone', ...one, was: { disabled: true }, passkey: 15, sends: send({ disabled: false }), run: their(press('Enable')) },
    ]
    const theirs = async () => {
      const left = await frank('GET', `/api/admin/users/${ids[who]}/offboarding`).catch(() => null)
      return `${await everyone()} ${left ? left.preview.projects.length : 'gone'}`
    }
    const leaving = [
      { what: 'moving their projects', on: () => LIST, now: theirs, passkey: 15, sends: () => [['POST', `/api/admin/users/${ids[who]}/transfer`, { to: `user:${ids.bob}`, scheduleOwner: '', shareSessions: false }]], run: their(async (r, p) => (await press(MOVE)(r), await dialog(p).locator('select').first().selectOption(`user:${ids.bob}`), await button(dialog(p), 'Move').click())) },
      { what: 'deleting someone', on: () => LIST, now: theirs, passkey: 15, sends: () => [['DELETE', `/api/admin/users/${ids[who]}`, null]], run: their(async (r, p) => {
        await press('Delete…')(r)
        const yes = button(dialog(p), `Delete ${who}`)
        await yes.waitFor()
        if (await yes.isEnabled()) fail(where, 'they can be deleted without their name typed')
        await dialog(p).locator('input').fill(who)
        await yes.click()
      }) },
    ]
    const links = [
      { what: 'an invitation', passkey: 15, on: () => LIST + '?at=invite', now: async () => (await invites()).length, sends: [['POST', '/api/admin/invites', { admin: false, note: '', groups: {} }]], run: within('Invite someone', press('Create invitation link')) },
      { what: 'an admin’s, with a note', passkey: 15, on: () => LIST + '?at=invite', now: async () => (await invites()).length, sends: [['POST', '/api/admin/invites', { admin: true, note: 'Hana', groups: {} }]], run: within('Invite someone', async (r) => (await r.locator('input').fill(' Hana '), await r.getByRole('radio', { name: 'Administrator' }).click(), await press('Create invitation link')(r))) },
      { what: 'revoking an invitation', passkey: 0, invited: true, on: () => LIST + '?at=open-invites', now: async () => (await invites()).length, sends: () => [['DELETE', `/api/admin/invites/${id}`, null]], run: async (p) => p.page.getByRole('button', { name: 'Revoke: Hana' }).click() },
      { what: 'asking for a recovery link', passkey: 15, on: () => LIST, now: async () => (await waiting()).length, says: () => `Make a link that adds a passkey to ${names[who]} (${who})’s account? Whoever opens it can sign in as them. They are told about it.`, sends: () => [['POST', `/api/admin/users/${ids[who]}/link`, null]], run: their(press('Make a recovery link')) },
      { what: 'withdrawing it', passkey: 0, asked: 'alice', on: () => LIST, now: async () => (await waiting()).length, sends: () => [['DELETE', `/api/admin/recoveries/${id}`, null]], run: their(press('Withdraw the recovery link')) },
      { what: 'approving one', passkey: 15, asked: 'frank', on: () => LIST + '?at=recoveries', now: async () => `${(await waiting()).length} ${(await invites()).length}`, sends: () => [['POST', `/api/admin/recoveries/${id}/approve`, null]], run: async (p) => button(p.at('recoveries'), 'Approve').click() },
      { what: 'declining one', passkey: 0, asked: 'frank', on: () => LIST + '?at=recoveries', now: async () => (await waiting()).length, sends: () => [['DELETE', `/api/admin/recoveries/${id}`, null]], run: async (p) => button(p.at('recoveries'), 'Decline').click() },
    ]
    const got = async () => (await frank('GET', '/api/admin/audit?limit=100')).entries.filter((e) => e.action === 'home.export').length
    const home = { on: () => LIST + '?at=held-homes' }
    const whose = (f) => within('Bob · Client A \\(acme\\)', f)
    const its = [
      { what: 'downloading a kept Home', ...home, passkey: 2, now: got, sends: () => [['POST', `/api/admin/held-homes/${id}/export`, null]], run: whose(press('Download')) },
      { what: 'giving one back', ...home, back: true, passkey: 2, says: 'Give Bob back their Home in Client A? They see its conversations, files and memory again.', now: async () => (await homes()).length, sends: () => [['POST', `/api/admin/held-homes/${id}/give-back`, null]], run: whose(press('Give back')) },
      { what: 'deleting one', ...home, passkey: 2, says: 'Delete Bob’s Home in Client A for good, with its conversations, files and memory? Download it first if you may need it.', now: async () => (await homes()).length, sends: () => [['DELETE', `/api/admin/held-homes/${id}`, null]], run: whose(press('Delete')) },
    ]
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const n = await asking({ where, browser, srv, size, base, who: 'alice', all: { roles, leaving, links, homes: its }[part], before })
    console.log(`${where}: ${n} changes`)
  }

  /** What each row says and what can be done there, for those who may, and
   *  that nobody else gets any of it. */
  async function roles(browser, size) {
    const where = `users-roles, ${size}`
    const { srv, frank, all, ids, team, leave, waiting } = await people(`ur${size[0]}`)
    const t = await team()
    await leave(t, 'bob')
    await leave(t, 'carol')
    await frank('POST', `/api/groups/${t.g}/members`, { user: ids.bob, role: 'member' })
    await frank('PATCH', `/api/admin/users/${ids.erin}`, { disabled: true })
    await frank('POST', '/api/admin/invites', { admin: false, note: 'Hana', groups: { [t.g]: 'owner' } })
    await frank('POST', '/api/admin/invites', { admin: true, note: '', groups: {} })
    const rows = (p, mark) => p.at(mark).locator('.sb-rows > .sr').evaluateAll((l) => l.map((e) => [...e.querySelectorAll('.sr-name, .sr-sub, .sr-text')].map((x) => x.innerText.replace(/\s*\n\s*/g, ' / ')).filter(Boolean).join(' | ')))
    const same = (what, got, wanted) => JSON.stringify(got) !== JSON.stringify(wanted) && fail(where, `${what}: ${JSON.stringify(got)}, not ${JSON.stringify(wanted)}`)

    const p = await open(browser, srv, size, 'alice')
    await p.go(LIST)
    await drawn(p)
    await p.at('held-homes').waitFor()
    same('the rows', await rows(p, 'users'), [
      'Alice | you · alice · 1 passkey / seen now | admin',
      'Bob | bob · 1 passkey / seen now | member',
      'Carol | carol · 1 passkey / seen now | member',
      'Dave | dave · 1 passkey / seen now | member',
      'Erin | erin · 1 passkey / seen now | member · disabled',
      'Frank | frank · 1 passkey / seen now | admin',
    ])
    same('the kept Homes', (await rows(p, 'held-homes')).map((x) => x.replace(/left .*? · /, '')).sort(), ['Bob · Client A (acme) | 0 conversation(s) | in the group again', 'Carol · Client A (acme) | 0 conversation(s)'])
    same('the blocks', await p.page.locator('.set-main .sb-title').allInnerTexts(), ['Users', 'Invitations', 'Homes kept after leaving a group'])
    if (await p.at('recoveries').count()) fail(where, 'nobody asked for a recovery link, and there is a block for it')
    const does = async (name) => {
      const r = p.row(name)
      await p.opened(r)
      return [await r.locator('select').inputValue(), ...(await r.locator('.sr-body button').allInnerTexts()).map((x) => x.trim())]
    }
    same('Alice’s own', await does('Alice'), ['admin', 'Disable'])
    same('Bob’s', await does('Bob'), ['member', 'Make a recovery link', 'Disable', MOVE, 'Delete…'])
    same('Erin’s', await does('Erin'), ['member', 'Make a recovery link', 'Enable', MOVE, 'Delete…'])
    const its = async (name) => {
      const r = p.row(name)
      await p.opened(r)
      return (await r.locator('.sr-body button').allInnerTexts()).map((x) => x.trim())
    }
    same('a kept Home’s', [await its('Bob · Client A \\(acme\\)'), await its('Carol · Client A \\(acme\\)')], [['Download', 'Give back', 'Delete'], ['Download', 'Delete']])
    await p.opened(p.at('open-invites'))
    same('the invitations', (await p.at('open-invites').locator('.sr-body .sr').allInnerTexts()).map((x) => x.split(/\s*\n\s*/).join(' | ')), ['Hana | Member invite · joins acme (owner) · expires in 7d | Revoke', 'Admin invite | expires in 7d | Revoke'])

    // Nobody else has any of it, wherever they come from, nor is it asked for.
    for (const to of [LIST, '#/admin/users', '#/admin/users?at=invite']) {
      const b = await open(browser, srv, size, 'bob')
      const got = []
      b.page.on('request', (r) => /\/api\/admin\//.test(r.url()) && got.push(new URL(r.url()).pathname))
      await b.go(to)
      await b.page.locator('.set-side, .set-main').first().waitFor()
      await sleep(400)
      if (got.length) fail(where, `bob, ${to}: the page asks for ${got.join(', ')}`)
      if (await b.page.locator('.set-page [data-at="users"], .set-page [data-at="invite"], .set-row[data-id="users"]').count()) fail(where, `bob, ${to}: there is something of it`)
      if ((await b.page.locator('.main').innerText()).includes('Hana')) fail(where, `bob, ${to}: hears of an invitation`)
      await b.ctx.close()
    }

    // An admin no longer: the page goes, and what was typed there with it.
    await p.opened(p.at('invite'))
    await p.at('invite').locator('input').fill('Ivan')
    await frank('PATCH', `/api/admin/users/${ids.alice}`, { admin: false })
    if (!(await soon(async () => !(await p.at('users').count())))) fail(where, 'an admin no longer, and the page is still there')
    if (await p.page.locator('.sr-unsaved').count()) fail(where, 'an admin no longer, what was typed still counts as not saved')
    await frank('PATCH', `/api/admin/users/${ids.alice}`, { admin: true })
    await p.page.evaluate((x) => void (location.hash = x), LIST + '?at=invite')
    await drawn(p)
    if ((await p.at('invite').locator('input').inputValue()) !== '') fail(where, 'an admin again, what was typed before is back')

    // Oneself: asked first, and then out.
    await p.opened(p.row('Alice'))
    const asked = p.page.waitForEvent('dialog').then(async (d) => (await d.accept(), d.message()))
    await button(p.row('Alice'), 'Disable').click()
    const wanted = 'Disable your own account?\n\nYou are signed out everywhere, your agents and terminals are stopped at once, and your GitHub connections end. Only another admin can enable you again.'
    if ((await asked) !== wanted) fail(where, `disabling oneself asks ${JSON.stringify(await asked)}`)
    if (!(await soon(async () => !(await p.page.locator('.main').count())))) fail(where, 'having disabled oneself, one is still in')
    if (!accounts(await all()).startsWith('alice:admin:disabled ')) fail(where, `having disabled oneself: ${accounts(await all())}`)
    await p.ctx.close()
    if ((await waiting()).length) fail(where, 'something is asked for that nobody asked for')
    console.log(where + ': done')
  }

  /** With one admin there is nobody to approve a recovery link, and none who could stand in. */
  async function alone(browser, size) {
    const where = `users-alone, ${size}`
    const { srv, as, all, ids } = await people(`ul${size[0]}`, { admins: ['alice'] })
    const alice = as('alice')
    const p = await open(browser, srv, size, 'alice')
    await p.go(LIST)
    await drawn(p)
    const own = p.row('Alice')
    await p.opened(own)
    if (!(await own.locator('select').isDisabled()) || !(await button(own, 'Disable').isDisabled())) fail(where, 'the only admin could give it up, or disable themselves')
    if (!(await shows(own.getByText('The only admin. The server needs one: make someone else an admin first.')))) fail(where, 'the only admin: it isn’t said why')
    const link = async (name, yes = true) => {
      const r = p.row(name)
      await p.opened(r)
      p.page.once('dialog', (d) => (yes ? d.accept() : d.dismiss()))
      await button(r, 'Make a recovery link').click()
      return r
    }
    // A member's, at once.
    let r = await link('Bob')
    const box = r.locator('.link-box input')
    if (!(await shows(box))) fail(where, 'with one admin, there is no link')
    if (!/\?invite=\w/.test(await box.inputValue())) fail(where, `the link is ${await box.inputValue()}`)
    if (await p.at('recoveries').count()) fail(where, 'with one admin, a link waits to be approved')
    await p.opened(p.at('open-invites'))
    if (!(await shows(p.at('open-invites').getByRole('button', { name: 'Revoke: Bob' })))) fail(where, 'the link isn’t among the open ones, with whose it is')
    await r.locator('.link-box').getByRole('button', { name: 'Close' }).click()
    if (!(await shows(button(r, 'Make a recovery link')))) fail(where, 'the link closed, there is no way to make another')
    // Another admin's, only on the server: what to run stays there to be copied.
    for (const [name, make] of [['Erin', () => alice('PATCH', `/api/admin/users/${ids.erin}`, { admin: true })], ['Dave', () => alice('PATCH', `/api/admin/users/${ids.erin}`, { admin: false })]]) {
      await make()
      await soon(async () => (await said(p, 'Erin')) === (name === 'Erin' ? 'admin' : 'member'))
      r = await link(name)
      const no = r.getByRole('alert')
      if (!(await shows(no)) || !(await no.innerText()).includes(`collie link --user ${name.toLowerCase()}`)) fail(where, `${name}: it isn’t said how to make the link on the server`)
      if (await r.locator('.link-box').count()) fail(where, `${name}: there is a link`)
    }
    // With another one made, the first may go; that one, disabled, is none.
    await alice('PATCH', `/api/admin/users/${ids.carol}`, { admin: true })
    if (!(await soon(async () => !(await own.locator('select').isDisabled())))) fail(where, 'with another admin, the first still can’t give it up')
    await alice('PATCH', `/api/admin/users/${ids.carol}`, { disabled: true })
    if (!(await soon(async () => own.locator('select').isDisabled()))) fail(where, 'the other admin is disabled, and the first could give it up')
    if (accounts(await all()) !== 'alice:admin bob carol:admin:disabled dave erin frank') fail(where, `now ${accounts(await all())}`)
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Two admins at once. deaf: this page hasn't heard from the server of what the other did. */
  async function devices(browser, size) {
    const where = `users-devices, ${size}`
    const { srv, as, frank, all, ids, waiting, team } = await people(`ud${size[0]}`)
    const { g } = await team()
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const deaf = (v) => p.page.evaluate((v) => void (window.__deaf = v), v)
    const patch = (who, body) => frank('PATCH', `/api/admin/users/${ids[who]}`, body)
    const unsaved = () => p.page.locator('.set-main .sr-unsaved').count()
    const visit = async (name) => {
      await p.go(LIST)
      await drawn(p)
      if (name) await p.opened(p.row(name))
      return name && p.row(name)
    }
    // The same chosen here and there; and somebody who is gone.
    let r = await visit('Dave')
    await r.locator('select').selectOption('admin')
    if ((await unsaved()) !== 1) fail(where, 'chosen, it isn’t said that it isn’t saved')
    if (accounts(await all()).includes('dave:admin')) fail(where, 'made an admin without Save')
    await patch('dave', { admin: true })
    if (!(await soon(async () => (await said(p, 'Dave')) === 'admin' && !(await unsaved())))) fail(where, 'the same on another device, and still not saved')
    r = await visit('Erin')
    await r.locator('select').selectOption('admin')
    await frank('DELETE', `/api/admin/users/${ids.erin}`)
    if (!(await soon(async () => !(await p.row('Erin').count())))) fail(where, 'deleted on another device, and there is still a row for them')
    if (await unsaved()) fail(where, 'deleted on another device, what was chosen for them still counts as not saved')

    // Whom to move it to: kept when the window is closed by mistake, and none who is gone.
    r = await visit('Dave')
    await button(r, MOVE).click()
    const to = dialog(p).locator('select').first()
    await to.selectOption(`group:${g}`)
    await dialog(p).locator('select').nth(1).selectOption(ids.frank)
    await p.page.keyboard.press('Escape')
    await dialog(p).waitFor({ state: 'detached' })
    if (!(await r.locator('.sr-unsaved').count())) fail(where, 'chosen where to move it to, and it isn’t said that it isn’t done')
    await button(r, MOVE).click()
    if ((await to.inputValue()) !== `group:${g}` || (await dialog(p).locator('select').nth(1).inputValue()) !== ids.frank) fail(where, 'the window closed, what was chosen is gone')
    await to.selectOption(`user:${ids.carol}`)
    await patch('carol', { disabled: true })
    if (!(await soon(async () => (await to.inputValue()) === '' && (await button(dialog(p), 'Move').isDisabled())))) fail(where, 'disabled on another device, their projects could still be moved there')
    await button(dialog(p), 'Cancel').click()
    if (await unsaved()) fail(where, 'cancelled, it still counts as not saved')
    await patch('carol', { disabled: false })

    // A recovery link asked for there: it is on top, and in the list of topics; withdrawn, it goes.
    await visit()
    await frank('POST', `/api/admin/users/${ids.bob}/link`)
    if (!(await shows(button(p.at('recoveries'), 'Approve')))) fail(where, 'asked for on another device, there is nothing to approve')
    const [whose] = (await p.at('recoveries').locator('.sr').allInnerTexts()).map((x) => x.split(/\s*\n\s*/).slice(0, 2).join(' | '))
    if (!/^Bob \| bob · asked for by Frank · /.test(whose)) fail(where, `whose link it is to be, and who asks for it: ${JSON.stringify(whose)}`)
    if (size === 'computer' && !(await shows(p.page.locator('.set-row[data-id="users"] .warn')))) fail(where, 'the list of topics doesn’t say that something waits')
    const first = await p.page.locator('.set-main .sb').first().getAttribute('data-at')
    if (first !== 'recoveries') fail(where, `what waits for one isn’t on top, but ${first}`)
    await frank('DELETE', `/api/admin/recoveries/${(await waiting())[0].id}`)
    if (!(await soon(async () => !(await p.at('recoveries').count())))) fail(where, 'withdrawn, it still waits')
    // Withdrawn, and this page hasn't heard of it: no link comes of it.
    await frank('POST', `/api/admin/users/${ids.bob}/link`)
    await button(p.at('recoveries'), 'Approve').waitFor()
    await deaf(true)
    await frank('DELETE', `/api/admin/recoveries/${(await waiting())[0].id}`)
    await button(p.at('recoveries'), 'Approve').click()
    if (!(await shows(p.page.locator('.toast').first()))) fail(where, 'approving what was withdrawn: nothing is said')
    if (await p.page.locator('.link-box').count()) fail(where, 'approving what was withdrawn makes a link')

    // Mine waits on the row of whom it is for; approved there, that one has the link, and I don't.
    r = await visit('Bob')
    p.page.once('dialog', (d) => d.accept())
    await button(r, 'Make a recovery link').click()
    if (!(await shows(button(r, 'Withdraw the recovery link')))) fail(where, 'asked for, it can’t be withdrawn')
    if (!(await shows(r.getByText('Another admin has to approve it: frank.')))) fail(where, 'it isn’t said who can approve it')
    if (!(await shows(r.getByText('The recovery link waits for another admin.')))) fail(where, 'the row doesn’t say that it waits')
    if (await p.at('recoveries').count()) fail(where, 'one’s own waits for oneself')
    const f = await open(browser, srv, size, 'frank')
    await f.go(LIST + '?at=recoveries,users')
    await button(f.at('recoveries'), 'Approve').click()
    if (!(await shows(f.at('recoveries').locator('.link-box input')))) fail(where, 'approved, there is no link')
    if (!(await soon(async () => (await button(r, 'Make a recovery link').count()) > 0))) fail(where, 'approved on another device, it still waits')
    if (await p.page.locator('.link-box').count()) fail(where, 'who asked for it has the link too')
    if (!(await soon(async () => (await p.at('open-invites').locator('.sr-text').first().innerText()) === '1'))) fail(where, 'approved, the link isn’t among the open ones')
    // About oneself: it can only be declined.
    await as('dave')('POST', `/api/admin/users/${ids.frank}/link`)
    await button(f.at('recoveries'), 'Decline').waitFor()
    if (!(await shows(f.at('recoveries').getByText('for your account')))) fail(where, 'a link for one’s own account isn’t said to be that')
    if (await button(f.at('recoveries'), 'Approve').count()) fail(where, 'one could approve a link for oneself')
    await f.ctx.close()

    // An invitation revoked there.
    await visit()
    await p.opened(p.at('open-invites'))
    await deaf(true)
    const revoke = p.page.getByRole('button', { name: 'Revoke: Bob' })
    await revoke.waitFor()
    for (const x of (await frank('GET', '/api/admin/users')).invites) await frank('DELETE', `/api/admin/invites/${x.hash}`)
    await revoke.click()
    if (!(await soon(async () => !(await revoke.count())))) fail(where, 'revoked on another device, it is still in the list')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** There and back: from where it was before, a notification, a banner and
   *  a group's page; and an invitation, as it is written and made. */
  async function ways(browser, size) {
    const where = `users-ways, ${size}`
    const { srv, frank, ids, team, leave, all } = await people(`uw${size[0]}`)
    const t = await team()
    await leave(t, 'bob')
    await frank('POST', `/api/admin/users/${ids.dave}/link`)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const to = (h) => soon(async () => (await hash(p)) === h, 4000)
    for (const [from, mark] of [['', ''], ['/', ''], ['?at=users', 'users'], ['?at=invite', 'invite'], ['?at=open-invites,users', 'open-invites'], ['?at=recoveries,users', 'recoveries'], ['?at=held-homes,users', 'held-homes']]) {
      await p.go('#/admin/users' + from)
      if (!(await to(LIST))) fail(where, `#/admin/users${from} opens ${await hash(p)}`)
      await drawn(p)
      if (mark && !(await standsOut(p.page, [mark]))) fail(where, `#/admin/users${from}: ${mark} doesn’t stand out`)
    }
    for (const [from, then, mark] of [['#/admin/users?at=server-name', '#/settings/look', 'server-name'], ['#/admin/users?at=room-for-all', '#/settings/look', 'room-for-all'], ['#/admin/users?at=admin-groups', '#/settings/groups', 'admin-groups']]) {
      await p.go(from)
      if (!(await to(then)) || !(await standsOut(p.page, [mark]))) fail(where, `${from} opens ${await hash(p)}`)
    }
    // Its notifications: what the service worker opens for them.
    const pages = /const PAGES = \{([^}]+)\}/.exec(fs.readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8'))[1]
    const url = /'recovery-approval': '([^']+)'/.exec(pages)[1]
    await p.page.goto(`${srv.base}/?${crypto.randomUUID()}${url.slice(1)}`)
    if (!(await standsOut(p.page, ['recoveries']))) fail(where, `a notification of a recovery link opens ${url}, where it doesn’t stand out`)
    // The banner about it, and what came of it once it is approved.
    await p.go('#/schedules')
    if (!(await shows(p.page.locator('.banner').getByText('Frank (frank) asks for a passkey recovery link for Dave (dave), which needs another admin’s approval.').locator('visible=true')))) fail(where, `the banner doesn’t say who asks for whose link, but ${JSON.stringify(await p.page.locator('.banner').allInnerTexts())}`)
    await p.page.locator('.banner').getByRole('button', { name: 'Review' }).click()
    if (!(await standsOut(p.page, ['recoveries'])) || !(await to(LIST))) fail(where, 'the banner doesn’t lead to what waits')
    await button(p.at('recoveries'), 'Approve').click()
    if (!(await shows(p.at('recoveries').locator('.link-box input')))) fail(where, 'approved, there is no link')
    if (!(await shows(p.row('The link for Dave \\(dave\\)')))) fail(where, 'approved, it isn’t said whose link it is')
    if (await p.page.locator('.banner').getByRole('button', { name: 'Review' }).count()) fail(where, 'approved, the banner still asks for it')
    await p.at('recoveries').locator('.link-box').getByRole('button', { name: 'Close' }).click()
    if (!(await soon(async () => !(await p.at('recoveries').count())))) fail(where, 'the link closed, its block is still there')

    // From a group's page to the invitation, opened.
    await p.go('#/settings/groups/' + t.g)
    await p.opened(p.row('Add a member'))
    await p.row('Add a member').getByRole('link', { name: 'Invite someone' }).click()
    if (!(await to(LIST)) || !(await standsOut(p.page, ['invite']))) fail(where, `inviting someone opens ${await hash(p)}`)
    const form = p.at('invite')
    const note = form.locator('input').first()
    if (!(await shows(note))) fail(where, 'the invitation isn’t open')
    // What is written stays, and the list says so.
    await note.fill('Hana')
    await form.getByLabel('acme').selectOption('member')
    await p.page.evaluate(() => void (location.hash = '#/settings'))
    if (!(await shows(p.page.locator('.set-row[data-id="users"] .sr-unsaved')))) fail(where, 'the list of topics doesn’t say that an invitation isn’t made yet')
    await p.page.evaluate((x) => void (location.hash = x), LIST)
    await p.opened(form)
    if ((await note.inputValue()) !== 'Hana' || (await form.getByLabel('acme').inputValue()) !== 'member') fail(where, 'gone from the page, what was written is gone')
    // A group that is gone meanwhile isn't sent.
    const late = (await frank('POST', '/api/groups', { name: 'late' })).id
    await form.getByLabel('late').selectOption('owner')
    await frank('DELETE', `/api/groups/${late}`)
    await form.getByLabel('late').waitFor({ state: 'detached' })
    await note.press('Enter')
    const box = form.locator('.link-box input')
    if (!(await shows(box))) fail(where, 'there is no link')
    const inv = (await frank('GET', '/api/admin/users')).invites.find((x) => x.note === 'Hana')
    if (JSON.stringify(inv?.groups) !== JSON.stringify({ [t.g]: 'member' }) || inv.admin) fail(where, `the invitation is ${JSON.stringify(inv)}`)
    if (await p.page.locator('.set-main .sr-unsaved').count()) fail(where, 'made, it still counts as not made')
    await form.locator('.link-box').getByRole('button', { name: 'Close' }).click()
    if ((await note.inputValue()) !== '') fail(where, 'the next one begins with what was written for the last')
    await note.fill('x')
    await button(form, 'Undo').click()
    if ((await note.inputValue()) !== '' || (await p.page.locator('.set-main .sr-unsaved').count())) fail(where, 'it can’t be undone')

    // Someone who leaves: from the window to delete them to the one to move
    // what is theirs, and to disabling them.
    await p.opened(p.row('Carol'))
    await button(p.row('Carol'), 'Delete…').click()
    await button(dialog(p), 'Disable instead').click()
    if (!(await soon(async () => (await said(p, 'Carol')) === 'member · disabled'))) fail(where, 'disabled instead, the row doesn’t say so')
    const left = p.row('Carol').getByText('replace any token of theirs in project secrets')
    if (!(await shows(left))) fail(where, 'nothing says what else to do about someone who left')
    await button(p.row('Carol'), 'Enable').click()
    if (!(await soon(async () => (await said(p, 'Carol')) === 'member'))) fail(where, 'enabled again, the row doesn’t say so')
    if (await left.count()) fail(where, 'they are back, and it still says what to do about someone who left')
    // The last one on the page: what is gone for good.
    await p.opened(p.row('Dave'))
    if ((await p.row('Dave').locator('.sr-body button').last().innerText()).trim() !== 'Delete…') fail(where, 'the last thing to do with someone isn’t deleting them')
    await button(p.row('Dave'), 'Delete…').click()
    await dialog(p).locator('input').fill('dave')
    await button(dialog(p), 'Delete dave').click()
    if (!(await soon(async () => !(await p.row('Dave').count())))) fail(where, 'deleted, there is still a row for them')
    if (accounts(await all()).includes('dave')) fail(where, 'they aren’t deleted')

    // The firewall's warning: one line, and what to do about it with the containers.
    await p.page.evaluate(() => (window.__fw = { t: 'security', security: { notices: [], firewall: { checked: true, state: 'exposed', at: Date.now(), problems: ['example'] } } }))
    const warn = () => p.page.evaluate(() => window.__socks.findLast((s) => s.onmessage && s.readyState === 1).onmessage(new MessageEvent('message', { data: JSON.stringify(window.__fw) })))
    await warn()
    await p.page.locator('.banner').getByRole('button', { name: 'Details' }).click()
    if (!(await shows(p.page.locator('.banner').getByRole('button', { name: 'Check again' })))) fail(where, `the firewall’s warning opens ${await hash(p)}, without what to do about it`)
    if (new URL(/firewall: '([^']+)'/.exec(pages)[1], srv.base).hash !== (await hash(p)) + '?at=containers') fail(where, `its notification opens another page than its warning, ${await hash(p)}`)
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Late answers move nothing, and the page asks for no more than what it says. */
  async function steady(browser, size) {
    const where = `users-steady, ${size}`
    const { srv, frank, ids, team, leave } = await people(`us${size[0]}`)
    await leave(await team(), 'bob')
    await frank('POST', '/api/admin/invites', { admin: false, note: 'Hana', groups: {} })
    const p = await open(browser, srv, size, 'alice', { init: `localStorage.setItem('collie.start.${ids.alice}', 'hidden')`, workers: false })
    const got = []
    p.page.on('request', (r) => /\/api\//.test(r.url()) && got.push(new URL(r.url()).pathname))
    const places = () => p.page.locator('.set-main .sr').evaluateAll((l) => l.filter((e) => !e.closest('[data-at="held-homes"]')).map((e) => [e.querySelector('.sr-name').textContent, Math.round(e.getBoundingClientRect().top - l[0].getBoundingClientRect().top), e.offsetHeight].join(' ')).join('\n'))
    let answer
    const held = new Promise((ok) => (answer = ok))
    await p.page.route('**/api/admin/held-homes', async (r) => (await held, r.continue().catch(() => {})))
    await p.go(LIST)
    await drawn(p)
    const first = await places()
    answer()
    await p.at('held-homes').waitFor()
    if ((await places()) !== first) fail(where, `the kept Homes come late, and move the rows:\n${first}\n→\n${await places()}`)
    const asked = got.filter((x) => x.startsWith('/api/admin/')).sort().join()
    if (asked !== '/api/admin/held-homes,/api/admin/users') fail(where, `the page asks for ${asked}`)
    const heavy = got.filter((x) => /containers|metrics|storage|images|offboarding|audit/.test(x))
    if (heavy.length) fail(where, `the page asks for ${heavy.join(', ')}`)
    // What changes elsewhere moves nobody.
    await frank('PATCH', `/api/admin/users/${ids.carol}`, { admin: true })
    await soon(async () => (await said(p, 'Carol')) === 'admin')
    if ((await places()) !== first) fail(where, 'a role that changes on another device moves the rows')

    for (const b of await p.page.locator('.set-main .sr-btn').all()) if ((await b.getAttribute('aria-expanded')) === 'false') await b.click()
    await sleep(200)
    const wide = () => p.page.evaluate(() => document.documentElement.scrollWidth > innerWidth || document.querySelector('.set-main').scrollWidth > document.querySelector('.set-main').clientWidth)
    if (await wide()) fail(where, 'with all rows open, the page scrolls sideways')
    if (size === 'phone') {
      const low = await p.page.locator('.set-main .sr-btn').evaluateAll((l) => l.filter((e) => e.offsetHeight && e.offsetHeight < 44).map((e) => `${e.textContent.slice(0, 30)} ${e.offsetHeight}px`))
      if (low.length) fail(where, `lower than 44px: ${low.join(', ')}`)
    }
    // Neither of them can be read: it is said, and asked again.
    await p.page.unroute('**/api/admin/held-homes')
    let down = true
    for (const x of ['users', 'held-homes']) await p.page.route('**/api/admin/' + x, (r) => (down ? r.fulfill({ status: 500, json: { error: 'no' } }) : r.continue()))
    await p.go(LIST)
    const again = p.page.locator('.set-main').getByRole('button', { name: 'Try again' })
    if (!(await shows(again))) fail(where, 'they can’t be read, and nothing says so')
    if (await p.page.locator('.set-main .spinner').count()) fail(where, 'they can’t be read, and it still looks as if they came')
    down = false
    await again.click()
    if (!(await shows(p.at('users'))) || !(await shows(p.at('held-homes')))) fail(where, 'asked again, they don’t come')
    if (await again.count()) fail(where, 'read again, it still says that they can’t be')
    await p.ctx.close()
    console.log(where + ': done')
  }

  return {
    ...Object.fromEntries(['roles', 'leaving', 'links', 'homes'].map((x) => ['users-asks-' + x, (browser, size) => asks(browser, size, x)])),
    'users-roles': roles,
    'users-alone': alone,
    'users-devices': devices,
    'users-ways': ways,
    'users-steady': steady,
  }
}
