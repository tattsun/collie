// Containers and storage, and Updates, in a real browser, for
// settings-browser-check.mjs: what each change asks first and what it sends,
// what is there for whom (also in the desktop app), what the server is asked
// for and when, an update from its release to the restart, two devices at
// once, and the ways there: from Admin's addresses, notifications, banners
// and what another screen says.
import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import { sleep } from '../../tools/demo/common.mjs'
import { hear, sockets } from './project-rounds.mjs'
import { oldSignIns, roundTools } from './settings-rounds.mjs'

const HERE = '#/settings/resources'
const UPDATES = '#/settings/updates'

/** A Podman with containers in it, which can be killed, and in which every
 *  image but a new build is there. It keeps what it did next to it. */
const PODMAN = `#!/bin/sh
d=$(dirname "$0")
case "$*" in
  *"image inspect"*) echo sha256:0123456789abcdef ;;
  *"ps -a --format json"*) cat "$d/ps.json" ;;
  *"--format json"*) echo '[]' ;;
  *" version"*) echo 5.4.0 ;;
  "kill "*|*" kill "*) for n in "$@"; do :; done; echo "$n" >> "$d/killed"; sed -i "/$n/s/running/exited/" "$d/ps.json" ;;
  *"memory.max"*) printf '8589934592\\n4096\\n' ;;
  "stats "*|*" stats "*) echo '1.2GB / 8GB|38.2%|61' ;;
  "run "*|*" run "*|"exec "*|*" exec "*|"build "*|*" build "*) exit 1 ;;
esac
`
/** A release that is out, as the server says it. */
const OUT = { current: '0.7.87', latest: '0.7.88', repo: 'example/collie', published: Date.now() - 3 * 3600_000, checkedAt: Date.now() - 20 * 60_000, enabled: true, available: true, canApply: true, devBuild: false, auto: false, busy: 0, notes: '- Something new' }

export function serverRounds({ opt, sizes, fail, standsOut, server, bin, work }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const button = (r, name) => r.getByRole('button', { name, exact: true })
  const hash = (p) => p.page.evaluate(() => location.hash)
  const said = (p, name) => p.row(name).locator('.sr-text').first().innerText()
  /** Of what a page asks the server for: what is about the server itself. */
  const asksFor = (p) => {
    const got = []
    p.page.on('request', (r) => /\/api\/(admin|metrics|sandbox)/.test(r.url()) && got.push(new URL(r.url()).pathname + new URL(r.url()).search))
    return got
  }

  /** alice and frank are admins, bob isn't. alice has a container in her
   *  project shop, and bob one in his, notes. */
  async function machine(name, { containers = true, ...more } = {}) {
    const dir = path.join(work, 'podman-' + name)
    fs.mkdirSync(dir)
    fs.writeFileSync(path.join(dir, 'podman'), PODMAN, { mode: 0o755 })
    fs.writeFileSync(path.join(dir, 'ps.json'), '[]')
    const srv = await server(name, bin, {
      names: ['alice', 'frank', 'bob'],
      args: ['--podman', path.join(dir, 'podman')],
      projects: ['shop', 'notes'],
      passkeys: true,
      ...more,
      edit: (file) => file.users.forEach((u) => (u.admin = u.name !== 'bob')),
    })
    const as = (who) => (...a) => srv.api(more.signIns ? `${who} sets` : who, ...a)
    const frank = as('frank')
    const ids = Object.fromEntries((await frank('GET', '/api/admin/users')).users.map((u) => [u.name, u.id]))
    const shop = (await as('alice')('POST', '/api/projects', { kind: 'new', name: 'shop-app', runtime: 'container' })).id
    const notes = (await as('bob')('POST', '/api/projects', { kind: 'new', name: 'notes-app', runtime: 'container' })).id
    const one = (p, u, state) => JSON.stringify({ Id: p + u, Names: [`collie-${p}-${u}`], State: state, Labels: { 'collie.project': p, 'collie.user': u } })
    const start = () => fs.writeFileSync(path.join(dir, 'ps.json'), `[\n${[one(shop, ids.alice, 'running'), one(notes, ids.bob, 'running')].join(',\n')}\n]\n`)
    const killed = () => (fs.existsSync(path.join(dir, 'killed')) ? fs.readFileSync(path.join(dir, 'killed'), 'utf8').trim().split('\n').length : 0)
    if (containers) start()
    const settings = async () => frank('GET', '/api/admin/settings')
    return { srv, as, frank, ids, shop, notes, start, killed, settings, dir }
  }
  const signIns = () => ({ ...oldSignIns('alice'), 'frank sets': ['frank', -60], 'bob sets': ['bob', -60] })

  /** Every page hears that this is how the update stands, whatever the server says. */
  const updateIs = (u) => `(${(u) => {
    window.WebSocket = class extends WebSocket {
      constructor(...a) {
        super(...a)
        this.addEventListener('message', (e) => {
          if (!e.isTrusted) return
          const x = JSON.parse(e.data)
          if (!['init', 'state', 'update'].includes(x.t)) return
          e.stopImmediatePropagation()
          this.onmessage(new MessageEvent('message', { data: JSON.stringify({ ...x, update: u }) }))
        })
      }
    }
  }})(${JSON.stringify(u)})`

  async function asks(browser, size, part) {
    const where = `server-asks-${part}, ${size}`
    const { srv, frank, ids, shop, notes, start, killed, settings } = await machine(`s${part.slice(0, 2)}${size[0]}`, { signIns: signIns() })
    const patch = (body) => frank('PATCH', '/api/admin/settings', body)
    const images = () => frank('GET', '/api/admin/images')
    const audited = (action) => async () => (await frank('GET', '/api/admin/audit?limit=200')).entries.filter((e) => e.action === action).length
    const within = (mark, f) => async (p) => {
      const r = mark[0] === '@' ? p.at(mark.slice(1)) : p.row(mark)
      await r.waitFor()
      await p.opened(r)
      await f(r, p)
    }
    const press = (name) => async (r) => button(r, name).click()
    const choose = (v, save) => async (r) => {
      await r.locator('select').waitFor()
      await r.locator('select').selectOption(v)
      if (save) await button(r, 'Save').click()
    }

    // ---- containers and images
    let id = ''
    let old = ''
    const list = `${HERE}?at=agent-images`
    const theImage = { name: 'Android', containerfile: 'RUN true\n' }
    const default_ = async () => (await images()).default || ''
    const containers = [
      { what: 'killing a container', on: `${HERE}?at=containers`, now: killed, passkey: 0, says: 'Kill bob\'s container for notes-app (bob)?', sends: () => [['POST', '/api/admin/containers/kill', { projectId: notes, userId: ids.bob }]], run: within('@containers', (r) => r.getByRole('button', { name: 'Kill: notes-app (bob) · bob' }).click()) },
      { what: 'building Collie’s image again', on: list, now: audited('image.build'), passkey: 0, sends: [['POST', '/api/sandbox/build', { refresh: true }]], run: within('Collie standard', press('Rebuild (update agents)')) },
      { what: 'building one’s own again', on: list, now: audited('image.build'), passkey: 0, sends: () => [['POST', `/api/admin/images/${id}/build`, null]], run: within('Android', press('Rebuild')) },
      { what: 'another default image', on: list, now: default_, passkey: 15, stays: (p) => p.row('Default image').locator('select').inputValue(), says: 'Projects that don’t pick an image, and everyone’s Home, run “Android” from their next start. Continue?', sends: () => [['PATCH', '/api/admin/images', { default: id, was: '' }]], run: async (p) => p.row('Default image').locator('select').selectOption(id) },
      { what: 'Collie’s as the default again', was: true, on: list, now: default_, passkey: 15, stays: (p) => p.row('Default image').locator('select').inputValue(), says: 'Projects that don’t pick an image, and everyone’s Home, run “Collie standard” from their next start. Continue?', sends: () => [['PATCH', '/api/admin/images', { default: '', was: id }]], run: async (p) => p.row('Default image').locator('select').selectOption('') },
    ]
    const own = [
      { what: 'a new image', on: list, now: async () => (await images()).images.length, passkey: 15, sends: [['POST', '/api/admin/images', { name: 'Data', containerfile: 'RUN echo data' }]], run: within('New image', async (r) => (await r.locator('input').fill('Data'), await r.locator('textarea').fill('RUN echo data'), await button(r, 'Create & build').click())) },
      { what: 'changing an image', on: list, now: async () => (await images()).images[0].containerfile, passkey: 15, stays: async () => '', keeps: 'RUN echo more', sends: () => [['PUT', `/api/admin/images/${id}`, { name: 'Android', containerfile: 'RUN echo more', was: theImage }]], run: within('Android', async (r) => (await r.locator('textarea').fill('RUN echo more'), await button(r, 'Save & build').click())) },
      { what: 'deleting an image', on: list, now: async () => (await images()).images.length, passkey: 15, says: 'Delete the image “Android”?\n\nProjects that use it switch to the default image the next time they start.', sends: () => [['DELETE', `/api/admin/images/${id}`, null]], run: within('Android', press('Delete…')) },
    ]

    // ---- limits, and what is deleted by itself
    const set = (body, was) => [['PATCH', '/api/admin/settings', { ...body, was }]]
    const of = (key) => async () => JSON.stringify((await settings())[key])
    const as = (name) => async (p) => (await soon(() => said(p, name)), said(p, name))
    const limits = [
      ...[
        ['fewer containers per person', 5, '3', false, 3],
        ['more of them', 3, '5', true, 5],
        ['a limit where there was none', 0, '5', false, 5],
        ['no limit any more', 5, '0', true, 0],
      ].map(([what, from, to, save, n]) => ({ what, was: { maxContainers: from }, on: `${HERE}?at=container-limit`, now: of('maxContainers'), passkey: 15, stays: as('Running containers per person'), sends: set({ maxContainers: n }, { maxContainers: from }), run: within('@container-limit', choose(to, save)) })),
      { what: 'a default limit', was: { containerMemory: '' }, on: `${HERE}?at=default-limits`, now: of('containerMemory'), passkey: 15, stays: (p) => p.row('Default limits per container').locator('.sr-sub').innerText(), keeps: '1g', sends: set({ containerMemory: '1g' }, { containerMemory: '' }), run: within('@default-limits', async (r) => (await r.getByLabel('Memory').fill('1g'), await button(r, 'Save').click())) },
      { what: 'the server’s own again', was: { containerMemory: '1g', containerPids: 512 }, on: `${HERE}?at=default-limits`, now: of('containerPids'), passkey: 15, sends: set({ containerPids: 0 }, { containerPids: 512 }), run: within('@default-limits', async (r) => (await r.getByLabel('Processes').fill(''), await button(r, 'Save').click())) },
    ]
    const RUNS = 'Sessions kept per schedule'
    const DAYS = 'Delete archived sessions'
    const space = [
      { what: 'more runs kept', was: { keepScheduleRuns: 10 }, on: `${HERE}?at=clean-up`, now: of('keepScheduleRuns'), passkey: 15, stays: as(RUNS), sends: set({ keepScheduleRuns: 0 }, { keepScheduleRuns: 10 }), run: within(RUNS, choose('0')) },
      { what: 'fewer runs kept', was: { keepScheduleRuns: 0 }, on: `${HERE}?at=clean-up`, now: of('keepScheduleRuns'), passkey: 15, stays: as(RUNS), sends: set({ keepScheduleRuns: 5 }, { keepScheduleRuns: 0 }), run: within(RUNS, choose('5', true)) },
      { what: 'archived sessions kept', was: { archiveDays: 30 }, on: `${HERE}?at=clean-up`, now: of('archiveDays'), passkey: 15, stays: as(DAYS), sends: set({ archiveDays: 0 }, { archiveDays: 30 }), run: within(DAYS, choose('0')) },
      { what: 'archived sessions deleted', was: { archiveDays: 0 }, on: `${HERE}?at=clean-up`, now: of('archiveDays'), passkey: 15, stays: as(DAYS), sends: set({ archiveDays: 7 }, { archiveDays: 0 }), run: within(DAYS, choose('7', true)) },
      { what: 'the metrics for everyone', was: { metricsPublic: false }, on: `${HERE}?at=metrics-public`, now: of('metricsPublic'), passkey: 15, stays: as('Let everyone see the server’s metrics'), sends: set({ metricsPublic: true }, { metricsPublic: false }), run: within('@metrics-public', async (r) => (await r.locator('.toggle').click(), await button(r, 'Save').click())) },
      { what: 'the metrics for admins', was: { metricsPublic: true }, on: `${HERE}?at=metrics-public`, now: of('metricsPublic'), passkey: 15, stays: as('Let everyone see the server’s metrics'), sends: set({ metricsPublic: false }, { metricsPublic: true }), run: within('@metrics-public', (r) => r.locator('.toggle').click()) },
    ]
    const report = async () => (await frank('GET', '/api/admin/storage')).report
    const scanned = async () => {
      const was = (await report())?.at
      await frank('POST', '/api/admin/storage/scan')
      if (!(await soon(async () => (await report())?.at > (was || 0) && !(await frank('GET', '/api/admin/storage')).running))) fail(where, 'the scan doesn’t end')
    }
    const left = () => (old = path.join(srv.dir, 'projects/users/alice/old-site'))
    const left_ = [
      { what: 'a scan', on: `${HERE}?at=disk-usage`, now: async () => (await report())?.at || 0, passkey: 0, sends: [['POST', '/api/admin/storage/scan', null]], run: within('@disk-usage', (r) => r.getByRole('button', { name: /^Scan/ }).click()) },
      { what: 'deleting what is left over', scan: true, on: `${HERE}?at=disk-usage`, now: () => fs.existsSync(old), passkey: 15, says: () => `Delete ${old} and everything in it from the server? This can’t be undone.\n\nType the folder’s name (old-site) to confirm.`, types: 'old-site', sends: () => [['POST', '/api/admin/storage/leftovers/delete', { path: old, confirm: 'old-site' }]], run: within('@disk-usage', (r) => r.getByRole('button', { name: `Delete: ${old}` }).click()) },
    ]

    // ---- updates: what is sent is answered here, but for what a passkey check is for
    let sent = 0
    let auto = false
    const out = { on: `${UPDATES}?at=update-now`, now: () => sent, passkey: 0 }
    const apply = (when) => [['POST', '/api/admin/update/apply', { when }]]
    const newer = (f) => within('@update-now', f)
    const updates = [
      { what: 'updating now', ...out, says: 'Collie restarts for a moment. Restart now?', sends: apply('now'), run: newer(press('Now')) },
      { what: 'updating now, with agents at work', ...out, update: { busy: 3 }, says: '3 running session(s), terminal(s) or preview(s) will be interrupted (conversations resume with the next message). Restart now?', sends: apply('now'), run: newer(press('Now')) },
      { what: 'updating in 5 minutes', ...out, sends: apply('later'), run: newer(press('In 5 minutes, telling everyone')) },
      { what: 'updating once it is quiet', ...out, sends: apply('quiet'), run: newer(press('When nothing is in use')) },
      { what: 'not waiting any longer', ...out, update: { phase: 'waiting', busy: 2 }, says: '2 running session(s), terminal(s) or preview(s) will be interrupted (conversations resume with the next message). Restart now?', sends: apply('now'), run: newer(press('Update now')) },
      { what: 'cancelling it', ...out, update: { phase: 'scheduled', restartAt: Date.now() + 240_000 }, sends: [['POST', '/api/admin/update/cancel', null]], run: newer(press('Cancel the update')) },
      { what: 'looking for one', on: `${UPDATES}?at=version`, now: () => sent, passkey: 0, update: { available: false, latest: '0.7.87' }, sends: [['POST', '/api/admin/update/check', null]], run: within('@version', press('Check now')) },
      ...[true, false].map((on) => ({ what: on ? 'installing them by itself' : 'not by itself any more', auto: !on, on: `${UPDATES}?at=auto-update`, now: async () => (await frank('GET', '/api/state')).update.auto, passkey: 15, stays: (p) => p.at('auto-update').locator('input').isChecked(), sends: [['PATCH', '/api/admin/update/settings', { auto: on }]], run: (p) => p.at('auto-update').locator('.track').click() })),
    ].map((op) => ({ ...op, init: () => updateIs({ ...OUT, auto, ...op.update }) }))

    const before = async (op) => {
      if (part === 'containers' || part === 'images') {
        start()
        await frank('PATCH', '/api/admin/images', { default: '' })
        for (const x of (await images()).images) await frank('DELETE', `/api/admin/images/${x.id}`)
        id = (await frank('POST', '/api/admin/images', theImage)).id
        const ready = () => soon(async () => (await images()).status.some((x) => x.id === id && x.ready && !x.building))
        if (!(await ready())) fail(where, 'the image isn’t there')
        if (op.was) await frank('PATCH', '/api/admin/images', { default: id })
      } else if (part === 'updates') {
        auto = !!op.auto
        await frank('PATCH', '/api/admin/update/settings', { auto })
      } else {
        if (op.was) await patch(op.was)
        if (part !== 'left') return
        fs.mkdirSync(left(), { recursive: true })
        fs.writeFileSync(path.join(old, 'index.html'), 'old')
        if (op.scan) await scanned()
      }
    }
    const ready = async (p) => {
      if (part !== 'updates') return
      await p.page.route(/\/api\/admin\/update\/(apply|cancel|check)$/, (r) => (sent++, r.fulfill({ json: { ...OUT, phase: 'downloading' } })))
    }
    const base = srv.base.replace('127.0.0.1', 'localhost') // (where a passkey works without HTTPS)
    const n = await asking({ where, browser, srv, size, base, who: 'alice', all: { containers, images: own, limits, space, left: left_, updates }[part], before, ready })
    if (shop && part === 'containers' && !killed()) fail(where, 'nothing was killed')
    console.log(`${where}: ${n} changes`)
  }

  /** What each page has, for those who may; and that nobody else gets any
   *  of it, but the metrics while they are everyone's. */
  async function roles(browser, size) {
    const where = `server-roles, ${size}`
    const { srv, as, frank, shop, notes, ids } = await machine(`sr${size[0]}`)
    const bob = as('bob')
    await as('alice')('PATCH', `/api/projects/${shop}`, { memory: '1g' })
    // (Limits are for admins to set: bob's project has its own from when he was one.)
    await frank('PATCH', `/api/admin/users/${ids.bob}`, { admin: true })
    await bob('PATCH', `/api/projects/${notes}`, { memory: '1g' })
    await frank('PATCH', `/api/admin/users/${ids.bob}`, { admin: false })
    await bob('POST', '/api/sessions', { projectId: notes, title: 'Hush hush', agent: 'claude', draft: true })
    fs.writeFileSync(path.join(srv.dir, 'projects/users/bob/notes-app/hush.txt'), 'hush')
    const same = (what, got, wanted) => JSON.stringify(got) !== JSON.stringify(wanted) && fail(where, `${what}: ${JSON.stringify(got)}, not ${JSON.stringify(wanted)}`)
    const p = await open(browser, srv, size, 'alice')
    const blocks = (x = p) => x.page.locator('.set-main .sb-title').allInnerTexts()
    const rows = (x = p) => x.page.locator('.set-main .sb-rows > :is(.sr, .added) > :first-child .sr-name, .set-main .sb-rows > .sr-field .sr-name').allInnerTexts()
    await p.go(HERE)
    await p.at('containers').waitFor()
    same('its blocks', await blocks(), ['Containers', 'Agent images', 'Disks', 'Clean-up', 'Metrics'])
    same('its rows', await rows(), ['Everyone’s containers', 'Running containers per person', 'Default limits per container', 'Collie standard', 'New image', 'Free space', 'What takes the space', 'Sessions kept per schedule', 'Delete archived sessions', 'Server metrics', 'Let everyone see the server’s metrics'])
    await p.opened(p.at('containers'))
    await p.at('containers').getByText('notes-app (bob)').waitFor()
    same('the containers', (await p.at('containers').locator('.list-row').allInnerTexts()).map((x) => x.replace(/\s+/g, ' ').replace(/ · Memory .*(?= Kill)/, '')), ['notes-app (bob) · bob Kill', 'shop-app (alice) · alice Kill'])
    await p.opened(p.at('default-limits'))
    await p.at('default-limits').locator('.sr-go').first().waitFor()
    same('the projects with limits of their own', await p.at('default-limits').locator('.sr-go .sr-name').allInnerTexts(), ['shop-app'])
    await p.opened(p.at('disk-usage'))
    await p.at('disk-usage').getByRole('button', { name: 'Scan', exact: true }).click()
    await p.at('disk-usage').getByText('notes-app').first().waitFor({ timeout: 20_000 })
    for (const d of await p.at('disk-usage').locator('summary').all()) if (!(await d.evaluate((e) => e.parentElement.open))) await d.click()
    const all = await p.page.locator('.main').innerText()
    for (const x of ['Hush', 'hush.txt']) if (all.includes(x)) fail(where, `an admin sees ${x}, which is bob’s`)
    await p.go(UPDATES)
    await p.at('version').waitFor()
    same('the updates’ blocks', await blocks(), ['Version'])
    if ((await p.at('update-now').count()) || !(await p.at('auto-update').count())) fail(where, 'with no newer version, there is one to install, or no switch for installing them')
    if (await p.page.locator('.set-main .added').count()) fail(where, 'there is a place for what another build adds, with nothing in it')

    // Bob: nothing of it, wherever he comes from, and nothing is asked for.
    const b = await open(browser, srv, size, 'bob')
    const got = asksFor(b)
    for (const to of [HERE, HERE + '?at=containers', UPDATES, '#/admin', '#/admin/containers', '#/admin/storage?at=clean-up', '#/admin/metrics', '#/admin/updates?at=auto-update']) {
      await b.go(to)
      await b.page.locator('.set-side, .set-main').first().waitFor()
      await sleep(300)
      if (await b.page.locator('[data-at="containers"], [data-at="disks"], [data-at="metrics-public"], [data-at="version"], .set-row[data-id="resources"], .set-row[data-id="updates"]').count()) fail(where, `bob, ${to}: there is something of it`)
      if (/shop-app|auto|up to date/.test(await b.page.locator('.set-page').innerText())) fail(where, `bob, ${to}: he hears of something`)
    }
    if (got.length) fail(where, `bob: the pages ask for ${got.join(', ')}`)
    // The metrics: his once they are everyone's, at once, and without the admins' part.
    const entry = async () => {
      await b.go(size === 'phone' ? '#/more' : '#/schedules')
      if (size !== 'phone') await b.page.locator('.acct-trigger').click()
      const n = await b.page.getByText('Server metrics', { exact: true }).count()
      if (size !== 'phone') await b.page.keyboard.press('Escape')
      return n
    }
    if (await entry()) fail(where, 'bob is offered the metrics, which are the admins’')
    await p.go(`${HERE}?at=metrics-public`)
    await p.at('metrics-public').locator('.toggle').click()
    if (await bob('GET', '/api/metrics?range=now').then(() => true, () => false)) fail(where, 'turned on and not saved, the metrics are bob’s')
    await button(p.at('metrics-public'), 'Save').click()
    if (!(await soon(async () => (await said(p, 'Let everyone see the server’s metrics')) === 'On'))) fail(where, 'saved, the row doesn’t say that everyone sees them')
    if (!(await soon(entry))) fail(where, 'everyone’s, and bob isn’t offered the metrics')
    await b.go('#/metrics')
    await b.page.locator('.metrics .card').first().waitFor()
    if (await b.page.locator('.to-settings, .main a[href*="settings"]').count()) fail(where, 'bob’s metrics lead to settings that aren’t his')
    await p.go('#/metrics')
    await p.page.getByText('Everyone on this server sees this page.').waitFor()
    await p.page.getByRole('link', { name: 'Change this' }).click()
    if (!(await standsOut(p.page, ['metrics-public']))) fail(where, 'the metrics don’t lead to who sees them')
    await p.at('metrics-public').locator('.toggle').click()
    if (!(await soon(async () => (await said(p, 'Let everyone see the server’s metrics')) === 'Off'))) fail(where, 'turned off, the row doesn’t say so')
    if (!(await soon(async () => !(await entry())))) fail(where, 'the admins’ again, and bob is still offered them')

    // An admin no longer: the page goes, and what was typed there with it.
    await p.opened(p.at('container-limit'))
    await p.at('container-limit').locator('select').selectOption('3')
    await button(p.at('container-limit'), 'Save').waitFor({ state: 'detached', timeout: 4000 }).catch(() => {})
    await p.opened(p.row('New image'))
    await p.row('New image').locator('input').fill('Hana')
    await frank('PATCH', `/api/admin/users/${ids.alice}`, { admin: false })
    if (!(await soon(async () => !(await p.at('disks').count())))) fail(where, 'an admin no longer, and the page is still there')
    if (await p.page.locator('.sr-unsaved').count()) fail(where, 'an admin no longer, what was typed still counts as not saved')
    await p.ctx.close()
    await b.ctx.close()

    // The desktop app, and a server without containers.
    for (const [kind, args, wanted] of [['desktop', ['--desktop'], ['Disks', 'Clean-up']], ['alone', [], ['Disks', 'Clean-up', 'Metrics']]]) {
      const own = await server(`${kind[0]}s${size[0]}`, bin, { names: ['dave'], args: ['--podman', '/nonexistent/podman', ...args], projects: [] })
      const d = await open(browser, own, size, 'dave')
      const asked = asksFor(d)
      for (const to of [HERE, '#/admin/containers', '#/admin/metrics']) {
        await d.go(to)
        await d.at('disks').waitFor()
        same(`${kind}, ${to}`, await blocks(d), wanted)
      }
      await d.go(UPDATES)
      await d.at('auto-update').waitFor()
      if (kind === 'desktop' && asked.some((x) => /metrics|containers|images|users/.test(x))) fail(where, `the desktop app asks for ${asked.join(', ')}`)
      if (asked.some((x) => /containers|images|sandbox/.test(x))) fail(where, `${kind}: with no containers, the page asks for ${asked.join(', ')}`)
      await d.ctx.close()
    }
    console.log(where + ': done')
  }

  /** A release, from when it is out to the restart, as the server says it:
   *  also when all of it was begun elsewhere. */
  async function updating(browser, size) {
    const where = `server-updating, ${size}`
    const { srv } = await machine(`su${size[0]}`)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const is = (u) => hear(p, { t: 'update', update: { ...OUT, ...u } })
    const row = p.at('update-now')
    const places = () => p.page.locator('.set-main .sr').evaluateAll((l) => l.map((e) => `${e.dataset.at} ${Math.round(e.getBoundingClientRect().top)} ${e.offsetHeight}`).join('\n'))
    const topic = () => p.page.locator('.set-row[data-id="updates"]').innerText()
    /** The row says that, with those ways to go on in it. */
    const stands = async (what, value, ways, { mark = 'update-now', texts = [], warns = false, list } = {}) => {
      const r = p.at(mark)
      if (!(await soon(async () => (await r.locator('.sr-text').first().innerText()).trim() === value, 3000))) fail(where, `${what}: the row says ${JSON.stringify(await r.locator('.sr-text').first().innerText())}, not ${JSON.stringify(value)}`)
      if (!!(await r.locator('.sr-text .warn').count()) !== warns) fail(where, `${what}: ${warns ? 'nothing says that something is to be done' : 'it is in the color of what is to be done'}`)
      if (list && size === 'computer' && !(await topic()).includes(list)) fail(where, `${what}: the list of topics says ${JSON.stringify(await topic())}, not ${list}`)
      if (!ways) return
      await p.opened(r)
      const got = (await r.locator('.sr-way button').allInnerTexts()).map((x) => x.trim())
      if (got.join() !== ways.join()) fail(where, `${what}: one can ${got.join(', ') || 'do nothing'}, not ${ways.join(', ') || 'nothing'}`)
      const text = await r.locator('.sr-body').innerText()
      for (const x of texts) if (!text.includes(x)) fail(where, `${what}: it doesn’t say “${x}”, but ${JSON.stringify(text)}`)
    }
    const WHEN = ['In 5 minutes, telling everyone', 'When nothing is in use', 'Now']
    await p.go(UPDATES)
    await p.at('version').waitFor()

    // ---- none, or it isn't known
    await is({ available: false, latest: '0.7.87', last: { ok: true, from: '0.7.86', to: '0.7.87', at: Date.now() - 3600_000 } })
    await stands('the latest', 'up to date', ['Check now'], { mark: 'version', texts: ['Updated from v0.7.86 to v0.7.87', 'v0.7.87', 'Last checked'], list: 'dev' })
    if (await row.count()) fail(where, 'there is nothing newer, and something to install')
    await is({ available: false, latest: '', checkedAt: 0 })
    await stands('never looked for', 'not checked yet', ['Check now'], { mark: 'version' })
    await is({ available: false, checkError: 'no release found' })
    await stands('it can’t be looked for', 'Couldn’t check', ['Check now'], { mark: 'version', texts: ['no release found'], warns: true })
    await is({ available: false, latest: '', checkedAt: 0, enabled: false })
    await p.at('version').getByText('Update checks are turned off (--update-repo off).').waitFor()
    if (await button(p.at('version'), 'Check now').isEnabled()) fail(where, 'turned off, one can still look for one')

    // ---- one is out, and is begun on another device
    await p.go(UPDATES)
    await p.at('version').waitFor()
    await is({ busy: 2 })
    await stands('one is out', '', null, { list: '0.7.88 is out' })
    if ((await row.locator('.sr-name').first().innerText()) !== 'v0.7.88 is available') fail(where, 'one is out, and the row doesn’t say which')
    const closed = await places()
    await is({ phase: 'downloading' })
    await stands('begun elsewhere', 'Downloading…', null, { list: 'Downloading…' })
    if ((await places()) !== closed) fail(where, `begun on another device, it moves the rows:\n${closed}\n→\n${await places()}`)
    await stands('downloading', 'Downloading…', ['Cancel the update'], { texts: ['Downloading and verifying…', 'This server stays on v0.7.87.', 'Something new'] })
    await is({ phase: 'preparing' })
    await stands('preparing', 'Preparing…', ['Cancel the update'], { texts: ['Building the new version’s agent image'] })
    await is({ phase: 'waiting', busy: 2 })
    await stands('waiting', 'Waiting…', ['Update now', 'Cancel the update'], { texts: ['Will update once nothing is running', '2 session(s), terminal(s) or preview(s) in use right now.'] })
    await is({ phase: 'waiting' })
    await stands('waiting for nothing', 'Waiting…', ['Update now', 'Cancel the update'], { texts: ['the update starts within about 10 minutes'] })
    const restartAt = new Date(2026, 0, 2, 9, 5).getTime()
    await is({ phase: 'scheduled', restartAt })
    await stands('announced', 'Restarts at 09:05 AM', ['Update now', 'Cancel the update'], { texts: ['Everyone was told', 'Restarts at 09:05 AM.'] })
    await is({ phase: 'restarting' })
    await stands('restarting', 'Restarting…', [], { texts: ['this page reloads by itself'] })

    // ---- what went wrong
    await is({ error: 'no space left on device' })
    await stands('it failed', 'It failed', WHEN, { texts: ['no space left on device', 'Nothing is in use right now.'], warns: true, list: 'The last update failed' })
    await is({ error: 'no space left on device', auto: true })
    await stands('it failed by itself', 'It failed', WHEN, { texts: ['Automatic updates don’t try this release again until Collie restarts.'], warns: true })
    await is({ error: 'the connection was closed', auto: true, retry: true })
    await stands('the download failed', 'It failed', WHEN, { texts: ['automatic updates try again at the next check'], warns: true })
    const last = { ok: false, from: '0.7.87', to: '0.7.88', at: Date.now() - 60_000, error: 'it didn’t start' }
    await is({ last })
    await stands('it went back', 'The last update failed', ['Check now'], { mark: 'version', texts: ['The update to v0.7.88 failed and Collie went back to v0.7.87', 'it didn’t start'], warns: true, list: 'The last update failed' })
    await is({ last: { ...last, rollback: true, from: '0.7.88', to: '0.7.87' } })
    await stands('back by hand', '', ['Check now'], { mark: 'version', texts: ['Rolled back by hand from v0.7.88 to v0.7.87'] })
    await is({ canApply: false, why: 'systemd-run is not available' })
    await stands('it can’t update itself', 'by hand', [], { texts: ['This server cannot update itself: systemd-run is not available'] })
    if (await p.at('auto-update').locator('input').isEnabled()) fail(where, 'a server that can’t update itself can be told to do it by itself')
    await is({ auto: true, devBuild: true })
    await p.at('auto-update').getByText('This server runs a development build').waitFor()
    await is({ auto: true })
    await p.at('auto-update').getByText('A new release installs itself once').waitFor()
    if (!(await p.at('auto-update').locator('input').isChecked())) fail(where, 'turned on elsewhere, the switch isn’t')

    // Coming while it goes on, or has failed: that row is open.
    for (const [u, x] of [[{ phase: 'preparing' }, 'Cancel the update'], [{ error: 'no space left on device' }, 'Now']]) {
      const q = await open(browser, srv, size, 'alice', { init: updateIs({ ...OUT, ...u }), workers: false })
      await q.go(UPDATES)
      if (!(await shows(button(q.at('update-now'), x)))) fail(where, `coming to it, the row isn’t open: ${JSON.stringify(u)}`)
      // The version, at the foot of the list of sessions or of More, leads there.
      await q.go(size === 'phone' ? '#/more' : '#/schedules')
      await q.page.locator('.foot-btn.on:visible').filter({ hasText: /0\.7\.88|Updating/ }).first().click()
      if (!(await standsOut(q.page, ['update-now']))) fail(where, 'the version at the foot doesn’t lead to the new one')
      await q.ctx.close()
    }
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** Two devices, or two admins, at once: nothing is saved over without a word. */
  async function devices(browser, size) {
    const where = `server-devices, ${size}`
    const { srv, frank, ids, notes, settings, killed } = await machine(`sd${size[0]}`)
    const patch = (body) => frank('PATCH', '/api/admin/settings', body)
    const img = (await frank('POST', '/api/admin/images', { name: 'Android', containerfile: 'RUN true' })).id
    const image = async () => (await frank('GET', '/api/admin/images')).images.find((x) => x.id === img)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const deaf = (v) => p.page.evaluate((v) => (window.__deaf = v), v)
    const other = (r) => r.locator('.sr-changed')
    const toast = (x) => shows(p.page.locator('.toast', { hasText: x }))
    await p.go(HERE)

    // A limit that is typed, and set there meanwhile.
    const limits = p.at('default-limits')
    await p.opened(limits)
    await limits.getByLabel('Memory').fill('1g')
    await limits.getByLabel('Processes').fill('512')
    await patch({ containerMemory: '768m' })
    await button(limits, 'Save').click()
    if (!(await shows(other(limits).getByText('Memory: 768m')))) fail(where, 'a limit set on another device isn’t shown next to what is typed')
    if ((await settings()).containerPids) fail(where, 'one of the limits was saved, although another had been changed')
    if ((await limits.getByLabel('Memory').inputValue()) !== '1g') fail(where, 'what was typed is gone')
    await button(limits, 'Save mine instead').click()
    if (!(await soon(async () => ((x) => x.containerMemory === '1g' && x.containerPids === 512)(await settings())))) fail(where, `saved over it: ${JSON.stringify(await settings())}`)
    // Fewer containers, tapped: another number was set there.
    const most = p.at('container-limit')
    await p.opened(most)
    await patch({ maxContainers: 2 })
    await most.locator('select').selectOption('5')
    if (!(await toast('This was changed on another device meanwhile.')) || !(await soon(async () => (await most.locator('select').inputValue()) === '2')) || (await settings()).maxContainers !== 2) fail(where, 'a limit chosen over another one is saved, or it isn’t said that there is another')
    // More runs than were kept: one keeps what the other set.
    const runs = p.row('Sessions kept per schedule')
    await p.opened(runs)
    await runs.locator('select').selectOption('3')
    await patch({ keepScheduleRuns: 20 })
    await button(runs, 'Save').click()
    await other(runs).waitFor()
    await button(runs, 'Keep that one').click()
    if ((await said(p, 'Sessions kept per schedule')) !== '20' || (await settings()).keepScheduleRuns !== 20) fail(where, 'what the other device set isn’t kept')

    // The steps of an image, changed there while they are written here.
    const android = p.row('Android')
    await p.opened(android)
    await android.locator('textarea').fill('RUN echo mine')
    await frank('PUT', `/api/admin/images/${img}`, { name: 'Android', containerfile: 'RUN echo theirs' })
    await button(android, 'Save & build').click()
    if (!(await shows(other(android).getByText('RUN echo theirs')))) fail(where, 'the steps written on another device aren’t shown next to mine')
    if (!(await image()).containerfile.includes('theirs')) fail(where, 'an image is saved over what another device wrote')
    if ((await android.locator('textarea').inputValue()) !== 'RUN echo mine') fail(where, 'what was written is gone')
    await button(android, 'Save mine instead').click()
    if (!(await soon(async () => (await image()).containerfile.includes('mine')))) fail(where, 'mine isn’t saved instead')
    if (!(await soon(async () => !(await android.locator('.sr-unsaved').count())))) fail(where, 'saved, it still counts as not saved')
    // The default image, chosen there while this page doesn't hear of it.
    await deaf(true)
    await frank('PATCH', '/api/admin/images', { default: img })
    p.page.once('dialog', (d) => d.accept())
    const other_ = (await frank('POST', '/api/admin/images', { name: 'Data', containerfile: 'RUN true' })).id
    await deaf(false)
    await hear(p, { t: 'sandbox', sandbox: { ...(await frank('GET', '/api/state')).sandbox, defaultImage: '' } })
    await p.row('Data').waitFor()
    await p.row('Default image').locator('select').selectOption(other_)
    if (!(await shows(p.page.locator('.toast').first())) || (await frank('GET', '/api/admin/images')).default !== img) fail(where, 'the default image is changed over what another device chose')
    // Deleted there: its row goes, and what was written for it.
    await p.opened(p.row('Data'))
    await p.row('Data').locator('textarea').fill('RUN echo more')
    await frank('DELETE', `/api/admin/images/${other_}`)
    if (!(await soon(async () => !(await p.row('Data').count()) && !(await p.page.locator('.set-main .sr-unsaved').count())))) fail(where, 'deleted on another device, the image is still there, or what was written for it counts as not saved')

    // A container killed there already: once more does no harm, and the list says how it is.
    const list = p.at('containers')
    await p.opened(list)
    const kill = list.getByRole('button', { name: 'Kill: notes-app (bob) · bob' })
    await kill.waitFor()
    await frank('POST', '/api/admin/containers/kill', { projectId: notes, userId: ids.bob })
    p.page.once('dialog', (d) => d.accept())
    await kill.click()
    if (!(await soon(async () => !(await kill.count()))) || !(await shows(list.getByText('stopped')))) fail(where, 'killed, the container isn’t said to be stopped')
    if (!killed()) fail(where, 'nothing was killed')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** There, from where it was before, a notification, a banner and another screen; and back. */
  async function ways(browser, size) {
    const where = `server-ways, ${size}`
    const { srv, shop } = await machine(`sw${size[0]}`)
    const p = await open(browser, srv, size, 'alice', { init: sockets, workers: false })
    const to = (h) => soon(async () => (await hash(p)) === h, 4000)
    const lead = async (what, page, ...marks) => {
      if (!(await to(page))) fail(where, `${what} opens ${await hash(p)}, not ${page}`)
      if (marks.length && !(await standsOut(p.page, marks))) fail(where, `${what}: ${marks.join(' or ')} doesn’t stand out`)
    }
    for (const [old, page, ...marks] of [
      ['#/admin/containers', HERE, 'containers'], ['#/admin/containers?at=containers', HERE, 'containers'], ['#/admin/containers?at=agent-images', HERE, 'agent-images'], ['#/admin/containers?at=container-limit', HERE, 'container-limit'], ['#/admin/containers?at=default-limits', HERE, 'default-limits'],
      ['#/admin/storage', HERE, 'disks'], ['#/admin/storage?at=disks', HERE, 'disks'], ['#/admin/storage?at=clean-up', HERE, 'clean-up'], ['#/admin/storage?at=disk-usage', HERE, 'disk-usage'],
      ['#/admin/metrics', HERE, 'metrics'], ['#/admin/metrics?at=metrics-public', HERE, 'metrics-public'],
      ['#/admin/updates', UPDATES], ['#/admin/updates?at=version', UPDATES, 'version'], ['#/admin/updates?at=auto-update', UPDATES, 'auto-update'], ['#/admin/updates?at=update-now,version', UPDATES, 'version'],
      ['#/admin/users', '#/settings/users'], ['#/admin/github', '#/settings/github', 'github-app'], ['#/admin/activity', '#/settings/log', 'activity'], ['#/admin/env', '#/settings/env', 'global-env'],
    ]) {
      await p.go(old)
      await lead(old, page, ...marks)
    }
    for (const old of ['#/admin', '#/admin/']) {
      await p.go(old)
      if (!(await hash(p)).startsWith('#/settings')) fail(where, `${old} opens ${await hash(p)}`)
      await p.page.locator('.set-input').waitFor()
    }
    // The notifications: what the service worker opens for them.
    const sw = fs.readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8')
    for (const [what, re, mark] of [['the firewall’s notification', /firewall: '(\/#[^']+)'/, 'containers'], ['a full disk’s notification', /startsWith\('disk\.'\) \? '([^']+)'/, 'disks']]) {
      await p.page.goto(`${srv.base}/?${crypto.randomUUID()}${re.exec(sw)[1].slice(1)}`)
      await lead(what, HERE, mark)
    }
    // The banners about them, on another screen: one line, and more with the containers.
    await p.go('#/schedules')
    await hear(p, { t: 'security', security: { notices: [], firewall: { checked: true, state: 'exposed', at: Date.now(), problems: ['example'] } } })
    const banner = p.page.locator('.banner', { hasText: 'Agents can reach places they must never reach.' })
    if (await button(banner, 'Check again').count()) fail(where, 'on another screen the firewall’s warning takes more than a line')
    await button(banner, 'Details').click()
    await lead('the firewall’s warning', HERE, 'containers')
    if (!(await shows(button(banner, 'Check again')))) fail(where, 'the firewall’s warning doesn’t say what to do about it')
    for (const [what, ops, name, mark] of [['a disk that is almost full', { diskFull: true }, 'Storage', 'disks'], ['an alert about a disk', { diskFull: false, alerts: [{ id: 'a1', kind: 'disk.warn', at: Date.now(), level: 'warn', text: 'The disk with /srv is 88% full (110 GB free).' }] }, 'Storage', 'disks']]) {
      await p.go('#/schedules')
      await hear(p, { t: 'ops', ops })
      await button(p.page.locator('.banner').filter({ has: p.page.getByRole('button', { name }) }).first(), name).click()
      await lead(what, HERE, mark)
    }
    // An image that couldn't be built.
    await p.go(size === 'phone' ? '#/more' : '#/schedules')
    const sandbox = (await srv.api('alice', 'GET', '/api/state')).sandbox
    await hear(p, { t: 'sandbox', sandbox: { ...sandbox, images: [{ id: 'x', name: 'Android', ready: false, current: false, building: false, error: 'exit status 1' }] } })
    await p.page.getByText('Image build failed').locator('visible=true').first().click()
    await lead('an image that couldn’t be built', HERE, 'agent-images')
    if ((await said(p, 'Android')).trim() !== 'Build failed') fail(where, 'the image that couldn’t be built doesn’t say so')

    // To the metrics, and to a project with limits of its own, and back on the row.
    await srv.api('alice', 'PATCH', `/api/projects/${shop}`, { memory: '1g' })
    await p.go(HERE)
    for (const [row, there] of [[p.at('metrics').locator('.sr-go'), '#/metrics'], [p.at('default-limits').locator('.sr-go'), `#/p/${shop}/settings`]]) {
      if (there !== '#/metrics') await p.opened(p.at('default-limits'))
      await row.click()
      await lead('a row', there)
      await p.page.goBack()
      if (!(await shows(row)) || !(await soon(() => row.evaluate((e) => e === document.activeElement)))) fail(where, `back from ${there}, the focus isn’t on its row`)
    }
    if (size === 'computer') {
      await p.go('#/metrics')
      await p.page.locator('.to-settings').click()
      if (!(await soon(async () => (await hash(p)).startsWith('#/settings')))) fail(where, 'there is no way from the metrics up to Settings')
    }

    // What is written for an image stays, and the list says so.
    await p.go(`${HERE}?at=agent-images`)
    const image = p.row('New image')
    await p.opened(image)
    await image.locator('textarea').fill('RUN echo more')
    if (await button(image, 'Create & build').isEnabled()) fail(where, 'an image without a name can be made')
    await p.page.evaluate(() => void (location.hash = '#/settings'))
    if (!(await shows(p.page.locator('.set-row[data-id="resources"] .sr-unsaved')))) fail(where, 'the list of topics doesn’t say that an image isn’t saved')
    await p.page.evaluate((x) => void (location.hash = x), HERE)
    await p.opened(image)
    if ((await image.locator('textarea').inputValue()) !== 'RUN echo more') fail(where, 'gone from the page, what was written is gone')
    await button(image, 'Undo').click()
    if ((await image.locator('textarea').inputValue()) || (await p.page.locator('.set-main .sr-unsaved').count())) fail(where, 'it can’t be undone')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** What the server has to look for is asked for once its row is opened;
   *  late answers move nothing, and those that don't come are said. */
  async function steady(browser, size) {
    const where = `server-steady, ${size}`
    const { srv, ids, frank } = await machine(`ss${size[0]}`)
    await frank('POST', '/api/admin/images', { name: 'Android', containerfile: 'RUN true' })
    const p = await open(browser, srv, size, 'alice', { init: `localStorage.setItem('collie.start.${ids.alice}', 'hidden')`, workers: false })
    const got = asksFor(p)
    const places = () => p.page.locator('.set-main .sr').evaluateAll((l) => l.map((e) => [e.querySelector('.sr-name').textContent, Math.round(e.getBoundingClientRect().top), e.offsetHeight].join(' ')).join('\n'))
    let answer
    const held = new Promise((ok) => (answer = ok))
    let broken = false
    await p.page.route(/\/api\/(admin\/|metrics)/, async (r) => {
      await held
      return broken ? r.fulfill({ status: 500, json: { error: 'example trouble' } }) : r.continue().catch(() => {})
    })
    await p.go(HERE)
    await p.at('containers').waitFor()
    await sleep(500)
    const first = await places()
    answer()
    if (!(await soon(async () => (await said(p, 'Running containers per person')) === 'No limit' && /CPU|memory/.test(await said(p, 'Server metrics'))))) fail(where, 'the values don’t come')
    if ((await places()) !== first) fail(where, `the values come late, and move the rows:\n${first}\n→\n${await places()}`)
    if ([...got].sort().join() !== '/api/admin/settings,/api/metrics?range=now') fail(where, `the page asks for ${got.join(', ')}`)
    // Row by row.
    for (const [r, wanted] of [[p.at('containers'), '/api/admin/containers'], [p.at('disks'), '/api/admin/storage'], [p.at('disk-usage'), '/api/admin/storage'], [p.row('Android'), '/api/admin/images'], [p.at('container-limit'), ''], [p.at('default-limits'), ''], [p.row('Collie standard'), '']]) {
      got.length = 0
      await p.opened(r)
      await sleep(400)
      const its = [...new Set(got.filter((x) => !x.startsWith('/api/metrics')))].join()
      if (its !== wanted) fail(where, `a row opened, the page asks for ${its || 'nothing'}, not ${wanted || 'nothing'}`)
      if (r !== p.row('Android')) await r.locator('.sr-btn').first().click()
    }
    // (And on the updates' page nothing: it is all told already.)
    got.length = 0
    await p.go(UPDATES)
    await p.at('version').waitFor()
    await sleep(300)
    if (got.length) fail(where, `the updates’ page asks for ${got.join(', ')}`)

    await p.go(HERE)
    await p.at('containers').waitFor()
    for (const b of await p.page.locator('.set-main .sr-btn:not(.sr-go)').all()) if ((await b.getAttribute('aria-expanded')) === 'false') await b.click()
    await p.at('containers').locator('.list-row').first().waitFor()
    await sleep(200)
    if (await p.page.evaluate(() => document.documentElement.scrollWidth > innerWidth || document.querySelector('.set-main').scrollWidth > document.querySelector('.set-main').clientWidth)) fail(where, 'with all rows open, the page scrolls sideways')
    if (size === 'phone') {
      const low = await p.page.locator('.set-main :is(.sr-btn, .sr-field)').evaluateAll((l) => l.filter((e) => e.offsetHeight && e.offsetHeight < 44).map((e) => `${e.textContent.slice(0, 30)} ${e.offsetHeight}px`))
      if (low.length) fail(where, `lower than 44px: ${low.join(', ')}`)
    }
    // None of it can be read: it is said, and asked again.
    broken = true
    await p.go(HERE)
    for (const mark of ['containers', 'container-limit', 'disk-usage']) {
      await p.opened(p.at(mark))
      if (!(await shows(p.at(mark).getByText('example trouble')))) fail(where, `${mark} can’t be read, and nothing says why`)
    }
    broken = false
    for (const [mark, there] of [['containers', '.list-row'], ['container-limit', 'select'], ['disk-usage', '.sr-way']]) {
      await button(p.at(mark), 'Try again').click()
      if (!(await shows(p.at(mark).locator('.sr-body').locator(there).first()))) fail(where, `${mark}: asked again, it isn’t there`)
    }
    await p.ctx.close()
    console.log(where + ': done')
  }

  const parts = ['containers', 'images', 'limits', 'space', 'left', 'updates']
  return { ...Object.fromEntries(parts.map((x) => [`server-asks-${x}`, (b, s) => asks(b, s, x)])), 'server-roles': roles, 'server-updating': updating, 'server-devices': devices, 'server-ways': ways, 'server-steady': steady }
}
