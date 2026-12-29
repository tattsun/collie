// Settings → Devices and sign-in, Notifications and Activity in a real
// browser, for settings-browser-check.mjs: what each change asks first and
// what it sends, what is said when it fails or is left, what notifications
// say in each kind of browser and app, and every way there from before.
import crypto from 'node:crypto'
import fs from 'node:fs'
import { oldSignIns, roundTools, withPasskey } from './settings-rounds.mjs'

const NOT_CONFIRMED = 'Not confirmed — nothing was changed.'

export function devicesRounds({ opt, sizes, fail, standsOut, server, bin, podman }) {
  const { open, soon, shows, asking } = roundTools({ opt, sizes, fail })
  const chromium = opt.browser === 'chromium'

  /** erin, with spare passkeys and other devices to try things on. */
  const spares = (n, devices) => (file) => {
    const erin = file.users.find((u) => u.name === 'erin')
    const day = 86400_000
    for (let i = 0; i < n; i++) erin.passkeys.push({ ...erin.passkeys[0], id: crypto.randomBytes(16).toString('base64url'), name: 'Spare', createdAt: Date.now() - (i + 2) * day })
    for (let i = 0; i < devices; i++) file.sessions.push({ hash: crypto.randomBytes(32).toString('hex'), userId: erin.id, createdAt: Date.now() - (i + 2) * day, expiresAt: Date.now() + day, lastSeen: Date.now() - day, verifiedAt: 0, agent: 'Old phone', ip: '198.51.100.7' })
  }
  const toast = (p, text) => shows(p.page.locator('.toast', { hasText: text }).first())
  const cancel = (p) => p.page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click()

  /** What each change asks first, and sends. */
  async function asks(browser, size) {
    const where = `devices-asks, ${size}`
    const srv = await server(`dv${size[0]}`, bin, { names: ['alice', 'erin'], args: ['--podman', podman], projects: [], passkeys: true, signIns: oldSignIns('erin'), edit: spares(4, 4) })
    const api = (...a) => srv.api('erin sets', ...a)
    const mine = () => api('GET', '/api/me')
    const prefs = async () => (await api('GET', '/api/state')).prefs
    const first = await mine()
    const phone = first.passkeys.find((p) => p.name === 'Phone')
    const spare = async () => (await mine()).passkeys.find((p) => p.name === 'Spare')
    const old = async () => (await mine()).sessions.find((s) => s.agent === 'Old phone')
    const [firstSpare, firstOld] = [await spare(), await old()]
    const device = '#/settings/devices'
    const quiet = '#/settings/notifications'
    const pick = async (p, name) => {
      const r = p.row(name).first()
      await r.waitFor()
      await p.opened(r)
      return r
    }
    const flip = (name) => async (p) => {
      await p.row(name).waitFor()
      await p.row(name).click()
    }
    const time = (name, v) => async (p) => {
      const input = p.row(name).locator('input')
      await input.fill(v)
      await input.blur()
    }
    const rows = async (p, name) => (await shows(p.row(name).first()), p.row(name).count())
    const links = async () => (await api('GET', '/api/me/audit?type=link.')).entries.length
    const all = [
      { what: 'naming a passkey', on: device, now: async () => (await mine()).passkeys.map((p) => p.name).join(), run: async (p) => { const r = await pick(p, 'Phone'); await r.locator('input').fill('Blue phone'); await r.getByRole('button', { name: 'Save', exact: true }).click() }, sends: [['PATCH', `/api/me/passkeys/${phone.id}`, { name: 'Blue phone' }]] },
      { what: 'deleting a passkey', on: device, says: 'Delete passkey “Spare”?', passkey: 15, now: async () => (await mine()).passkeys.length, stays: (p) => rows(p, 'Spare'), run: async (p) => (await pick(p, 'Spare')).getByRole('button', { name: 'Delete' }).click(), sends: [['DELETE', `/api/me/passkeys/${firstSpare.id}`, null]] },
      { what: 'a link for another device', on: device, passkey: 15, now: links, run: async (p) => (await pick(p, 'Add another device')).getByRole('button', { name: 'Make a link' }).click(), sends: [['POST', '/api/me/link', null]] },
      { what: 'signing a device out', on: device, says: 'Sign out “Old phone”?', now: async () => (await mine()).sessions.filter((s) => s.agent === 'Old phone').length, stays: (p) => rows(p, 'Old phone'), run: (p) => p.row('Old phone').first().getByRole('button', { name: 'Sign out: Old phone' }).click(), sends: [['DELETE', `/api/me/sessions/${firstOld.id}`, null]] },
      { what: 'notifications about comments', on: quiet, now: async () => !!(await prefs()).noCommentPush, run: flip('Comments'), sends: [['PATCH', '/api/me/session-prefs', { noCommentPush: true }]] },
      { what: 'bedtime mode', on: quiet, now: async () => !!(await prefs()).bedtime?.on, run: flip('Every night'), sends: [['PATCH', '/api/me/session-prefs', { bedtime: { on: true, start: '22:30', end: '05:45' } }]] },
      { what: 'when bedtime begins', on: quiet, now: async () => (await prefs()).bedtime?.start, run: time('From', '21:15'), sends: [['PATCH', '/api/me/session-prefs', { bedtime: { start: '21:15' } }]] },
      { what: 'when bedtime ends', on: quiet, now: async () => (await prefs()).bedtime?.end, run: time('Until', '04:00'), sends: [['PATCH', '/api/me/session-prefs', { bedtime: { end: '04:00' } }]] },
    ]
    const before = async () => {
      await api('PATCH', `/api/me/passkeys/${phone.id}`, { name: 'Phone' })
      await api('PATCH', '/api/me/session-prefs', { noCommentPush: false, timezone: 'UTC', bedtime: { on: false, start: '22:30', end: '05:45' } })
    }
    await before()
    const done = await asking({ where, browser, srv, size, base: srv.base.replace('127.0.0.1', 'localhost'), who: 'erin', all, before })
    console.log(`${where}: ${done} changes`)
  }

  /** What is said when one is left, or fails; adding a passkey here and on
   *  another device; and signing out, there and here. */
  async function ends(browser, size) {
    const where = `devices, ${size}`
    const srv = await server(`de${size[0]}`, bin, { names: ['alice', 'erin', 'bob'], args: ['--podman', podman], projects: [], passkeys: true, signIns: { ...oldSignIns('erin'), 'erin other': ['erin', 0], 'bob old': ['bob', 60] }, edit: spares(1, 2) })
    const base = srv.base.replace('127.0.0.1', 'localhost')
    const mine = (who = 'erin sets') => srv.api(who, 'GET', '/api/me')
    const check = async (what, ok) => void ((await ok) || fail(where, what))
    const on = '#/settings/devices'
    const open1 = async (who, init) => {
      const p = await open(browser, srv, size, who, { base, init, workers: false })
      const sent = []
      p.page.on('request', (r) => r.method() !== 'GET' && /\/api\/(?!auth\/)/.test(r.url()) && sent.push(`${r.method()} ${new URL(r.url()).pathname}`))
      const said = []
      let yes = true
      p.page.on('dialog', async (d) => (said.push(d.message()), yes ? await d.accept() : await d.dismiss()))
      return { ...p, sent, said, answer: (v) => (yes = v) }
    }
    const openRow = async (p, name) => {
      const r = p.row(name).first()
      await r.waitFor()
      await p.opened(r)
      return r
    }

    // Left at the passkey check, and refused by the server.
    // (WebKit on Linux has no passkeys.)
    let p = await open1('erin 60', "window.PublicKeyCredential ??= class {}; navigator.credentials || Object.defineProperty(navigator, 'credentials', { value: {} })")
    await p.go(on)
    let r = await openRow(p, 'Spare')
    await r.getByRole('button', { name: 'Delete' }).click()
    await cancel(p)
    await check('deleting a passkey, left at the check: it isn’t said that nothing changed', toast(p, NOT_CONFIRMED))
    await check('deleting a passkey, left at the check: it can’t be tried again', soon(() => p.row('Spare').first().getByRole('button', { name: 'Delete' }).isEnabled()))
    r = await openRow(p, 'Add another device')
    await r.getByRole('button', { name: 'Make a link' }).click()
    await cancel(p)
    await check('a link, left at the check: it can’t be tried again', soon(() => r.getByRole('button', { name: 'Make a link' }).isEnabled()))
    if (await p.page.locator('.link-box').count()) fail(where, 'a link, left at the check: there is one')
    r = await openRow(p, 'Add another passkey')
    await r.getByRole('button', { name: 'Add a passkey on this device' }).click()
    await cancel(p)
    await check('adding a passkey, left at the check: it can’t be tried again', soon(() => r.getByRole('button', { name: 'Add a passkey on this device' }).isEnabled()))
    if ((await mine()).passkeys.length !== 2) fail(where, 'having left the checks, there are other passkeys')
    await p.ctx.close()

    p = await open1('erin')
    const refuse = (path, method, error, status = 400) => p.page.route('**' + path, (route) => (route.request().method() === method ? route.fulfill({ status, json: { error } }) : route.continue()))
    await refuse('/api/me/passkeys/*', 'DELETE', 'this is your last passkey: add another one first, then remove this one')
    await refuse('/api/me/sessions/*', 'DELETE', 'not found', 404)
    await refuse('/api/me/signout-others', 'POST', 'the disk is full', 500)
    await refuse('/api/me/link', 'POST', 'the disk is full', 500)
    await p.go(on)
    r = await openRow(p, 'Spare')
    await r.getByRole('button', { name: 'Delete' }).click()
    await check('a passkey the server doesn’t delete: it isn’t said why', toast(p, 'this is your last passkey'))
    await check('a passkey the server doesn’t delete: its row is gone', shows(p.row('Spare').first()))
    await p.row('Old phone').first().getByRole('button').click()
    await check('a device that isn’t signed out: it isn’t said', toast(p, 'not found'))
    if ((await p.row('Old phone').count()) !== 2) fail(where, 'a device that isn’t signed out: its row is gone')
    await soon(() => p.row('All other devices').getByRole('button').isEnabled())
    // The question first, and no.
    p.answer(false)
    p.sent.length = 0
    await p.row('All other devices').getByRole('button').click()
    if (p.said.at(-1) !== 'Sign out all other devices?' || p.sent.length) fail(where, `signing out all other devices: asked “${p.said.at(-1)}”, and with no it sends ${p.sent}`)
    p.answer(true)
    await p.row('All other devices').getByRole('button').click()
    await check('other devices that aren’t signed out: it isn’t said', toast(p, 'the disk is full'))
    if ((await p.row('Old phone').count()) !== 2) fail(where, 'other devices that aren’t signed out: their rows are gone')
    r = await openRow(p, 'Add another device')
    await r.getByRole('button', { name: 'Make a link' }).click()
    await check('a link that can’t be made: it can’t be tried again', soon(() => r.getByRole('button', { name: 'Make a link' }).isEnabled()))
    await p.ctx.close()

    // It can't be read: why, and signing out is there all the same.
    p = await open1('erin')
    let broken = true
    await p.page.route('**/api/me', (route) => (broken ? route.fulfill({ status: 500, json: { error: 'the disk is full' } }) : route.continue()))
    await p.go(on)
    await check('what can’t be read: it isn’t said', shows(p.page.locator('.set-main [role="alert"]', { hasText: 'the disk is full' })))
    await check('what can’t be read: one can’t sign out', shows(p.at('sign-out')))
    broken = false
    await p.button('Try again').click()
    await check('what couldn’t be read isn’t there once it can be', shows(p.at('passkeys')))
    await p.ctx.close()

    // A browser without passkeys: why there is no adding one here.
    p = await open1('erin', 'delete window.PublicKeyCredential')
    await p.go(on)
    r = await openRow(p, 'Add another passkey')
    await check('a browser without passkeys: it isn’t said', shows(r.getByText('This browser cannot use passkeys here (HTTPS is required).')))
    if (await r.getByRole('button', { name: 'Add a passkey on this device' }).isEnabled()) fail(where, 'a browser without passkeys: one can be added')
    await p.ctx.close()

    // In the browser's own prompt: left, had one already, and done.
    const deny = (name) => `window.PublicKeyCredential ??= class {}; Object.defineProperty(navigator, 'credentials', { value: { create: async () => { throw new DOMException('no', '${name}') } } })`
    for (const [name, says] of [['NotAllowedError', 'Cancelled or timed out.'], ['InvalidStateError', 'This device already has a passkey for this account.']]) {
      p = await open1('erin', deny(name))
      await p.go(on)
      r = await openRow(p, 'Add another passkey')
      await r.getByRole('button', { name: 'Add a passkey on this device' }).click()
      await check(`adding a passkey, ${name} from the browser: it doesn’t say “${says}”`, toast(p, says))
      if ((await p.row('Spare').count()) !== 1) fail(where, `adding a passkey, ${name}: the list isn’t as it was`)
      await p.ctx.close()
    }
    if (chromium) {
      p = await open1('bob old')
      await withPasskey(p, srv.passkeys.bob)
      await p.go(on)
      r = await openRow(p, 'Phone')
      if (await r.getByRole('button', { name: 'Delete' }).isEnabled()) fail(where, 'one’s last passkey can be deleted')
      await check('one’s last passkey: it isn’t said why it can’t be deleted', shows(r.getByText('Your last passkey can’t be deleted')))
      // After the check, this browser takes a tap of its own for the new one.
      await p.page.evaluate(() => {
        const was = navigator.credentials.create.bind(navigator.credentials)
        let first = true
        navigator.credentials.create = (o) => {
          if (first) return (first = false), Promise.reject(new DOMException('no', 'NotAllowedError'))
          // (The device has bob's already: this is another device's.)
          delete o.publicKey.excludeCredentials
          return was(o)
        }
      })
      r = await openRow(p, 'Add another passkey')
      const add = r.getByRole('button', { name: 'Add a passkey on this device' })
      await add.click()
      await p.page.getByRole('button', { name: 'Use passkey' }).click()
      await check('a browser that takes one prompt a tap: it isn’t said to tap again', toast(p, 'Confirmed. Tap “Add a passkey on this device” again.'))
      await add.click()
      await check('adding a passkey: it isn’t said', toast(p, 'Passkey added'))
      if ((await mine('bob')).passkeys.length !== 2) fail(where, 'adding a passkey: there isn’t one more')
      if (size === 'computer') await check('the topic doesn’t say how many passkeys there are now', shows(p.page.locator('.set-topic[data-id="devices"]', { hasText: '2 passkeys' })))
      // A link, opened on another device: signed in there, and listed here.
      r = await openRow(p, 'Add another device')
      await r.getByRole('button', { name: 'Make a link' }).click()
      const url = await p.page.locator('.link-box input').inputValue()
      const other = await open(browser, srv, size, '', { base, workers: false })
      await withPasskey(other, { ...srv.passkeys.alice })
      await other.page.goto(url.replace('127.0.0.1', 'localhost'))
      await other.page.getByRole('button', { name: 'Create passkey' }).click()
      await check('a link opened on another device doesn’t sign it in', soon(async () => (await (await other.page.request.get(`${base}/api/me`)).json()).user?.name === 'bob'))
      if ((await mine('bob')).passkeys.length !== 3) fail(where, 'a link opened on another device: there is no passkey of its own')
      // (Used, it is no more.)
      await p.button('Close').click()
      if (await p.page.locator('.link-box').count()) fail(where, 'a link can’t be put away')
      await other.ctx.close()
      await p.ctx.close()
    }

    // All the others are signed out, and this one isn't; then this one.
    p = await open1('erin')
    const there = await open(browser, srv, size, 'erin other', { base, workers: false })
    await there.go('#/settings/notifications')
    await p.go(on)
    await p.row('All other devices').getByRole('button').click()
    await check('the other devices: it isn’t said that they are signed out', toast(p, 'Signed out there'))
    await check('the other devices are still listed', soon(async () => !(await p.row('Old phone').count()) && !(await p.row('All other devices').count())))
    await check('another device stays on its page', soon(async () => !(await there.page.locator('.main').count())))
    if ((await mine('erin')).sessions.length !== 1) fail(where, 'signing out all the others leaves some')
    await there.ctx.close()
    if ((await p.at('sign-out').getByRole('button').getAttribute('aria-haspopup')) !== null) fail(where, 'signing out says it opens a dialog')
    p.said.length = 0
    await p.at('sign-out').getByRole('button').click()
    await check('signing out doesn’t get out', soon(async () => !(await p.page.locator('.main').count())))
    if (p.said.length) fail(where, `signing out asks ${p.said}`)
    if ((await fetch(srv.base + '/api/me', { headers: { cookie: `collie_sess=${srv.cookies.erin}` } })).status !== 401) fail(where, 'signed out, the sign-in still works')
    await p.ctx.close()
    console.log(where + ': done')
  }

  // ---- notifications

  /** A browser of that kind: what it has, and what it says when asked. */
  const kinds = {
    iphone: `Object.defineProperty(navigator, 'userAgent', { get: () => 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)' }); delete window.PushManager`,
    'iphone, old, from the Home Screen': `Object.defineProperty(navigator, 'userAgent', { get: () => 'Mozilla/5.0 (iPhone; CPU iPhone OS 16_1 like Mac OS X)' }); Object.defineProperty(navigator, 'standalone', { get: () => true }); delete window.PushManager`,
    insecure: `Object.defineProperty(window, 'isSecureContext', { get: () => false })`,
    unsupported: `delete window.PushManager`,
  }
  /** Permission as said, a service worker that is ready, and a push service. */
  const asked = (now, answer, sub = `{ endpoint: 'https://push.example.com/1', options: {}, toJSON: () => ({ endpoint: 'https://push.example.com/1', keys: { p256dh: 'a', auth: 'b' } }), unsubscribe: async () => ((window.__sub = null), true) }`) => `
    window.__asked = 0
    let is = '${now}'
    window.Notification = class { static get permission() { return is } static async requestPermission() { window.__asked++; window.__byTap = navigator.userActivation?.isActive ?? true; return (is = '${answer}') } }
    window.PushManager ??= class {}
    window.__sub = null
    const reg = { pushManager: { getSubscription: async () => window.__sub, subscribe: async () => { if (!(${sub})) throw new Error('no push service'); return (window.__sub = ${sub}) } } }
    Object.defineProperty(navigator, 'serviceWorker', { value: { ready: Promise.resolve(reg), register: async () => reg, getRegistration: async () => reg, addEventListener() {}, controller: null } })`
  const app = (windows, answer = 'null') => `
    window.__told = []
    ${windows ? `Object.defineProperty(navigator, 'userAgent', { get: () => 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Edg/130' });` : ''}
    window.__TAURI_INTERNALS__ = { invoke: async (cmd, args) => { if (cmd !== 'notify') return null; window.__told.push(args); if (${answer}) throw ${answer}; return null } }`

  async function notifications(browser, size) {
    const where = `notifications, ${size}`
    const srv = await server(`no${size[0]}`, bin, { names: ['alice', 'erin'], args: ['--podman', podman], projects: [], passkeys: true })
    await srv.api('erin', 'PATCH', '/api/me/session-prefs', { timezone: 'UTC' })
    const on = '#/settings/notifications'
    const one = async (kind, init, f) => {
      const p = await open(browser, srv, size, 'erin', { init, workers: false })
      const sent = []
      await p.page.route('**/api/push{,/**}', async (route) => {
        const [m, u] = [route.request().method(), new URL(route.request().url()).pathname]
        if (m !== 'GET') sent.push(`${m} ${u}`)
        return route.fulfill({ json: u === '/api/push' ? { key: 'AQID' } : u.endsWith('subscriptions') ? { id: 'p1' } : { ok: true } })
      })
      await p.go(on)
      const row = p.at('notifications')
      await row.waitFor()
      const bad = (what) => fail(where, `${kind}: ${what}`)
      await f({ ...p, row, box: row.locator('input'), test: p.button('Send: Test notification'), text: () => p.page.locator('.set-main').innerText(), sent, bad, says: async (x) => void ((await shows(p.page.locator('.set-main').getByText(x))) || bad(`it doesn’t say “${x}”`)), told: async (x) => void ((await toast(p, x)) || bad(`it doesn’t tell “${x}”`)) })
      await p.ctx.close()
    }
    const lead = 'When a session needs your approval or an answer, finishes, or stops with an error'
    for (const [kind, hint, can] of [
      ['iphone', 'On iPhone and iPad, notifications need Collie on the Home Screen: Share → Add to Home Screen, then open it from there (iOS 16.4 or later).', false],
      ['iphone, old, from the Home Screen', 'This iOS version can’t deliver notifications from web apps. Update to iOS 16.4 or later.', false],
      ['insecure', 'Notifications need the HTTPS address of Collie.', true],
      ['unsupported', 'This browser can’t receive notifications while Collie is closed; you get them only while it is open.', true],
    ])
      await one(kind, asked('default', 'granted') + ';' + kinds[kind], async (p) => {
        await p.says(lead)
        await p.says(hint)
        if ((await p.box.isEnabled()) !== can) p.bad(can ? 'they can’t be turned on' : 'they can be turned on')
        if (await p.test.isEnabled()) p.bad('a test can be sent')
        if (!can) return
        await p.row.click()
        await soon(() => p.box.isChecked())
        if (!(await p.box.isChecked()) || p.sent.length) p.bad(`turned on, it is ${await p.box.isChecked()}, and the server got ${p.sent}`)
        if (await p.test.isEnabled()) p.bad('turned on, a test can be sent to a device that gets none')
      })
    await one('allowed', asked('default', 'granted'), async (p) => {
      await p.says(lead)
      await p.says('also while Collie is closed')
      if (await p.page.evaluate(() => window.__asked)) p.bad('the browser is asked before one taps')
      await p.row.click()
      await p.says('This device is set up for them.')
      const [n, byTap] = await p.page.evaluate(() => [window.__asked, window.__byTap])
      if (n !== 1 || !byTap) p.bad(`the browser was asked ${n} times${byTap ? '' : ', and not right at the tap'}`)
      if (!(await p.box.isChecked())) p.bad('the switch isn’t on')
      await p.test.click()
      await p.told('It should arrive in a few seconds.')
      // At bedtime the others wait.
      const h = (d) => String((new Date().getUTCHours() + d + 24) % 24).padStart(2, '0') + ':00'
      await srv.api('erin', 'PATCH', '/api/me/session-prefs', { bedtime: { on: true, start: h(-1), end: h(2) } })
      await p.says('now, until')
      await p.test.click()
      await p.told('others wait until bedtime ends')
      await srv.api('erin', 'PATCH', '/api/me/session-prefs', { bedtime: { on: false } })
      await p.row.click()
      await soon(async () => !(await p.box.isChecked()))
      const wanted = 'POST /api/push/subscriptions\nPOST /api/push/test\nPOST /api/push/test\nPOST /api/push/unsubscribe'
      await soon(() => p.sent.join('\n') === wanted, 3000)
      if ((await p.box.isChecked()) || p.sent.join('\n') !== wanted) p.bad(`turned off, the server got\n${p.sent.join('\n')}`)
    })
    await one('refused when asked', asked('default', 'denied'), async (p) => {
      await p.row.click()
      await p.told('Notifications need HTTPS and permission')
      await p.says('Notifications for Collie are blocked in this browser’s settings. Allow them there, then turn them on here.')
      if ((await p.box.isChecked()) || (await p.box.isEnabled())) p.bad('the switch is on, or can be turned on')
      // The switch under More says the same.
      await p.page.evaluate(() => (location.hash = '#/more'))
      const more = p.page.locator('.more-toggle input')
      await more.waitFor()
      await p.page.locator('.more-toggle .toggle').click()
      await p.page.waitForTimeout(300)
      if (await more.isChecked()) p.bad('the switch under More looks on, and they aren’t')
    })
    await one('no push service', asked('granted', 'granted', 'null'), async (p) => {
      await p.row.click()
      await p.says('Couldn’t set up notifications for while Collie is closed: no push service')
      if (!(await p.box.isChecked()) || (await p.test.isEnabled())) p.bad('the switch is off, or a test can be sent')
    })
    for (const [kind, windows, texts, no] of [
      ['the Mac app', false, ['macOS asks at the first one whether Collie may notify you. To change that, or how they look, open System Settings → Notifications → Collie.'], 'macOS doesn’t let Collie notify you. Allow it in System Settings → Notifications → Collie.'],
      ['the Windows app', true, ['To turn them off, or change how they look, open Settings → System → Notifications → Collie.'], 'Windows doesn’t let Collie notify you. Allow it in Settings → System → Notifications → Collie.'],
    ]) {
      await one(kind, app(windows), async (p) => {
        for (const x of ['while the app runs — also with its window closed', ...texts]) await p.says(x)
        if (!(await p.box.isChecked())) await p.row.click()
        await p.says('This device is set up for them.')
        await p.test.click()
        if (!(await soon(() => p.page.evaluate((w) => window.__told.some((x) => x.body.includes(w ? 'this PC gets' : 'this Mac gets')), windows)))) p.bad('the app doesn’t get the test')
        if (p.sent.length) p.bad(`the server got ${p.sent}`)
        await p.row.click()
        if (!(await soon(async () => !(await p.box.isChecked()) && !(await p.test.isEnabled())))) p.bad('they can’t be turned off')
      })
      await one(kind + ', not allowed', app(windows, `'denied'`), async (p) => {
        if (!(await p.box.isChecked())) await p.row.click()
        await p.test.click()
        await p.told(no)
      })
    }

    // Bedtime's times: what is typed next waits, and one that isn't saved goes back.
    const p = await open(browser, srv, size, 'erin', { workers: false })
    const got = []
    let answer
    let status = 200
    await p.page.route('**/api/me/session-prefs', async (route) => {
      got.push(route.request().postDataJSON())
      await new Promise((ok) => (answer = ok))
      return status === 200 ? route.continue() : route.fulfill({ status, json: { error: 'the disk is full' } })
    })
    await p.go(on)
    const from = p.row('From').locator('input')
    const answered = async (n) => {
      if (!(await soon(() => got.length >= n && !!answer, 4000))) fail(where, `bedtime: change ${n} isn’t sent`)
      const f = answer
      answer = null
      f?.()
    }
    await from.waitFor()
    await from.fill('20:00')
    await soon(() => !!answer)
    await from.fill('20:30')
    await p.page.waitForTimeout(200)
    if (got.length !== 1) fail(where, 'bedtime: two times are on their way at once')
    await answered(1)
    await answered(2)
    if (!(await soon(async () => (await srv.api('erin', 'GET', '/api/state')).prefs.bedtime.start === '20:30')) || (await from.inputValue()) !== '20:30') fail(where, `bedtime: typed 20:30 last, the page says ${await from.inputValue()}`)
    status = 500
    await from.fill('21:00')
    await answered(3)
    if (!(await toast(p, 'the disk is full')) || !(await soon(async () => (await from.inputValue()) === '20:30'))) fail(where, `bedtime: a time that isn’t saved stays as ${await from.inputValue()}`)
    await from.fill('')
    await from.blur()
    if (!(await soon(async () => (await from.inputValue()) === '20:30')) || got.length !== 3) fail(where, 'bedtime: an empty time doesn’t go back to what is set')
    // Emptied, and typed as it was: nothing to save, and another device's time still shows.
    const there = async (start) => {
      await srv.api('erin', 'PATCH', '/api/me/session-prefs', { bedtime: { start } })
      if (!(await soon(async () => (await from.inputValue()) === start, 4000))) fail(where, `bedtime: ${start} was set on another device, and the page says ${await from.inputValue()}`)
    }
    await from.fill('')
    await from.fill('20:30')
    await p.page.waitForTimeout(200)
    if (got.length !== 3) fail(where, 'bedtime: a time typed as it was is sent')
    await there('19:15')
    // (A time that was set before is one like any other.)
    status = 200
    await from.fill('20:30')
    await answered(4)
    if (!(await soon(async () => (await srv.api('erin', 'GET', '/api/state')).prefs.bedtime.start === '20:30'))) fail(where, 'bedtime: back to a time it was before isn’t saved')
    await there('18:45')
    await p.ctx.close()
    console.log(where + ': done')
  }

  // ---- the activity, and the ways from before

  async function activity(browser, size) {
    const where = `activity, ${size}`
    const srv = await server(`ac${size[0]}`, bin, { names: ['alice', 'erin'], args: ['--podman', podman], projects: [], passkeys: true })
    await srv.api('erin', 'PUT', '/api/me/env', { env: 'ACME_MODE=1' })
    await srv.api('alice', 'POST', '/api/groups', { name: 'acme' })
    const asksFor = (p) => {
      const got = []
      p.page.on('request', (r) => /audit/.test(r.url()) && got.push(new URL(r.url()).pathname + new URL(r.url()).search))
      return got
    }
    const heading = (p, x) => shows(p.page.locator('.set-main h2', { hasText: x }))
    // An admin: mine first, everyone's when asked for, and that again on coming back.
    let p = await open(browser, srv, size, 'alice')
    let got = asksFor(p)
    await p.go('#/settings/log')
    if (!(await heading(p, 'Your activity'))) fail(where, 'an admin’s page doesn’t begin with their own')
    if (got.some((x) => x.includes('/admin/'))) fail(where, 'everyone’s is asked for before one wants it')
    await p.page.getByRole('radio', { name: 'Everyone' }).click()
    if (!(await heading(p, 'Everyone’s activity'))) fail(where, 'everyone’s doesn’t open')
    await p.page.getByLabel('User').selectOption({ label: 'Alice (alice)' })
    await p.page.getByLabel('Type').selectOption({ label: 'Groups' })
    if (!(await soon(() => got.some((x) => x.startsWith('/api/admin/audit?') && /user=/.test(x) && /type=group/.test(x))))) fail(where, `the filters ask for ${got}`)
    if (!(await shows(p.page.locator('.sr-entry', { hasText: 'acme' }).first()))) fail(where, 'the group that was made isn’t there')
    await p.page.evaluate(() => (location.hash = '#/schedules'))
    await p.page.locator('.set-page').waitFor({ state: 'detached' })
    await p.page.goBack()
    if (!(await heading(p, 'Everyone’s activity'))) fail(where, 'back on the page, it isn’t the one it was left at')
    await p.ctx.close()
    // One that can't be read.
    p = await open(browser, srv, size, 'erin')
    let broken = true
    await p.page.route('**/api/me/audit?*', (route) => (broken ? route.fulfill({ status: 500, json: { error: 'the disk is full' } }) : route.continue()))
    await p.go('#/settings/log')
    if (!(await shows(p.page.locator('.set-main [role="alert"]', { hasText: 'the disk is full' })))) fail(where, 'what can’t be read: it isn’t said')
    broken = false
    await p.button('Try again').click()
    if (!(await shows(p.page.locator('.sr-entry', { hasText: 'ACME_MODE' }).first()))) fail(where, 'a member’s own isn’t there')
    await p.ctx.close()
    // Older ones: added below, and what is there stays when they can't be read.
    p = await open(browser, srv, size, 'erin')
    let down = true
    const entry = (t, name) => ({ t, action: 'env.personal', scope: 'personal', actor: 'x', actorName: 'erin', detail: { keys: [name] } })
    await p.page.route('**/api/me/audit?*', (route) => {
      const before = new URL(route.request().url()).searchParams.get('before')
      if (!before) return route.fulfill({ json: { entries: [entry(2000, 'ACME_NEW')], more: true } })
      if (down) return route.fulfill({ status: 500, json: { error: 'the disk is full' } })
      return route.fulfill({ json: { entries: before === '2000' ? [entry(1000, 'ACME_OLD')] : [], more: false } })
    })
    await p.go('#/settings/log')
    await p.button('Older').click()
    if (!(await toast(p, 'the disk is full')) || !(await shows(p.page.locator('.sr-entry', { hasText: 'ACME_NEW' })))) fail(where, 'older ones that can’t be read: it isn’t said, or what was there is gone')
    down = false
    await p.button('Older').click()
    if (!(await shows(p.page.locator('.sr-entry', { hasText: 'ACME_OLD' }))) || !(await p.page.locator('.sr-entry', { hasText: 'ACME_NEW' }).count())) fail(where, 'older ones aren’t added to what is there')
    if (await p.button('Older').count()) fail(where, 'there is a way to older ones where there are none')
    await p.ctx.close()
    // A member, by an address of an admin's too: theirs, and nothing else.
    p = await open(browser, srv, size, 'erin')
    got = asksFor(p)
    await p.go('#/settings/log?at=activity')
    if (!(await heading(p, 'Your activity')) || (await p.page.getByRole('radio').count())) fail(where, 'a member is offered everyone’s')
    await p.page.waitForTimeout(500)
    if (got.some((x) => x.includes('/admin/'))) fail(where, 'a member’s page asks for everyone’s')
    await p.ctx.close()
    console.log(where + ': done')
  }

  /** From an address, a banner, a notification: to where that is now. */
  async function ways(browser, size) {
    const where = `account-ways, ${size}`
    const srv = await server(`aw${size[0]}`, bin, {
      names: ['alice', 'erin'], args: ['--podman', podman], projects: [], passkeys: true,
      edit: (file) => file.users.find((u) => u.name === 'erin').passkeys.push({ ...file.users[0].passkeys[0], id: crypto.randomBytes(16).toString('base64url'), name: 'Laptop', via: 'server' }),
    })
    const p = await open(browser, srv, size, 'erin')
    const at = (hash) => soon(async () => (await p.page.evaluate(() => location.hash)) === hash, 4000)
    for (const [from, to, mark] of [
      ['#/account', '#/settings'],
      ['#/account/', '#/settings'],
      ['#/account?at=gone', '#/settings'],
      ['#/account/anything', '#/settings'],
      ['#/account/activity', '#/settings/log', 'my-activity'],
      ['#/admin/activity', '#/settings/log'],
    ]) {
      await p.go(from)
      if (!(await at(to))) fail(where, `${from} opens ${await p.page.evaluate(() => location.hash)}, not ${to}`)
      if (mark && !(await standsOut(p.page, [mark]))) fail(where, `${from}: ${mark} doesn’t stand out`)
    }
    // Its notifications: what the service worker opens for them.
    const pages = /const PAGES = \{([^}]+)\}/.exec(fs.readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8'))[1]
    for (const kind of ['recovery-link', 'recovery-used']) {
      const url = new RegExp(`'${kind}': '([^']+)'`).exec(pages)[1]
      await p.page.goto(`${srv.base}/?${crypto.randomUUID()}${url.slice(1)}`)
      if (!(await standsOut(p.page, ['passkeys']))) fail(where, `a notification of ${kind} opens ${url}, where the passkeys don’t stand out`)
    }
    // The banner about it.
    await p.go('#/schedules')
    await p.page.locator('.banner').getByRole('button', { name: 'Passkeys' }).click()
    if (!(await standsOut(p.page, ['passkeys'])) || !(await at('#/settings/devices'))) fail(where, 'the banner doesn’t lead to the passkeys')
    if (!(await shows(p.row('Laptop').getByText('added with a link made on the server')))) fail(where, 'a passkey somebody else had a hand in doesn’t say so')
    // Signing out, from everywhere: as near as it was.
    if (size === 'phone') {
      await p.go('#/more')
      if (!(await p.page.locator('.more-foot').getByRole('button', { name: 'Sign out' }).isVisible())) fail(where, 'More has no way to sign out')
    } else {
      await p.go('#/schedules')
      await p.page.locator('.acct-trigger').click()
      if (!(await p.page.getByText('Sign out', { exact: true }).isVisible())) fail(where, 'the menu has no way to sign out')
    }
    await p.ctx.close()
    console.log(where + ': done')
  }

  return { 'devices-asks': asks, devices: ends, notifications, activity, 'account-ways': ways }
}
