// What the rounds of a topic of Settings share (settings-browser-check.mjs):
// a page of somebody's, passkeys, and a list of changes with what each asks first.
import crypto from 'node:crypto'
import { sleep } from '../../tools/demo/common.mjs'

/** How many times one can pass a passkey check in asking(). */
const N = 20
/** The sign-ins asking() takes, for server(): each check that is passed makes
 *  its sign-in a fresh one, so there is one for each. What a round itself
 *  sets needs none, however long it takes. */
export const oldSignIns = (who) => ({ [`${who} sets`]: [who, -60], [`${who} 5`]: [who, 5], [`${who} 60`]: [who, 60], ...Object.fromEntries(Array.from({ length: N }, (_, i) => [`${who} yes ${i}`, [who, 60]])) })

/** My rules for that Home are these, and no others: each a text, and the
 *  project it is for, if only one. */
export async function setRules(api, paddock, rules) {
  for (const r of (await api('GET', '/api/me/home-answers')).rules) if ((r.paddock || '') === paddock) await api('DELETE', `/api/me/home-answers/${r.id}`)
  for (const [text, project = ''] of rules) await api('POST', '/api/me/home-answers', { paddock, text, project })
}

export function roundTools({ opt, sizes, fail }) {
  /** A page of that sign-in's, in English. */
  async function open(browser, srv, size, who, { base = srv.base, init, headers = {}, workers = !!init } = {}) {
    // (What a service worker asks for can't be answered here instead.)
    const ctx = await browser.newContext({ ...sizes[size], locale: 'en-US', extraHTTPHeaders: headers, serviceWorkers: workers ? 'allow' : 'block' })
    if (who) await ctx.addCookies([{ name: 'collie_sess', value: srv.cookies[who], url: base }])
    await ctx.addInitScript(() => localStorage.setItem('collie.lang', 'en'))
    if (init) await ctx.addInitScript(init)
    const page = await ctx.newPage()
    page.setDefaultTimeout(8000)
    const at = (mark) => page.locator(`[data-at="${mark}"]`)
    const row = (name) => page.locator('.set-main .sr', { has: page.locator('.sr-name', { hasText: new RegExp(`^${name}$`) }) })
    const button = (name) => page.locator('.set-main').getByRole('button', { name, exact: true })
    const go = async (hash) => {
      await page.goto(`${base}/?${crypto.randomUUID()}${hash}`)
      await page.locator('.main').waitFor()
    }
    const opened = async (r) => {
      // (Its own: there may be rows in it.)
      const b = r.locator('.sr-btn').first()
      if ((await b.getAttribute('aria-expanded')) !== 'true') await b.click()
    }
    return { ctx, page, at, row, button, go, opened, base }
  }
  /** Whether it comes to be so. */
  const soon = async (f, ms = 8000) => {
    for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) if (await f()) return true
    return false
  }
  const shows = (loc) => loc.waitFor().then(() => true, () => false)

  /** What is asked first, for each of these changes: a question (says), and a
   *  passkey check of the last 15 or the last 2 minutes, as the server wants
   *  it (passkey; 0: none). on: the address; run: does it on that page; now:
   *  what it changes, compared before and after; sends: what the server gets
   *  for it, [method, path, body]; stays: what the page says it is set to,
   *  which is that again when the question or the check is left; keeps: what
   *  was typed, which stays then; types: into the question itself. init: run
   *  on each page before anything else; ready: with each page, before it goes
   *  anywhere. */
  async function asking({ where, browser, srv, size, base, who, all, before, init, ready }) {
    let done = 0
    const of = (x) => (typeof x === 'function' ? x() : x)
    for (const op of all) {
      /** One time, by a sign-in checked so long ago: what was asked, and whether it changed. */
      const time = async (as, { yes = true, passkey = false } = {}) => {
        await before(op)
        const p = await open(browser, srv, size, as, { base, init: of(op.init) ?? init, workers: false, headers: { 'X-Forwarded-For': `198.51.100.${1 + done}` } })
        const got = []
        p.page.on('request', (r) => r.method() !== 'GET' && /\/api\/(?!auth\/)/.test(r.url()) && !('timezone' in (r.postDataJSON() || {})) && got.push([r.method(), new URL(r.url()).pathname, r.postDataJSON()]))
        if (passkey) await withPasskey(p, srv.passkeys[who])
        const said = []
        p.page.on('dialog', async (d) => (said.push(d.message()), yes ? await d.accept(op.types && of(op.types)) : await d.dismiss()))
        await ready?.(p, op)
        await p.go(of(op.on))
        const was = await op.now(p)
        const changed = async () => (await op.now(p)) !== was
        const stood = await op.stays?.(p)
        await op.run(p)
        const verify = p.page.getByText('Confirm it’s you')
        await soon(async () => (await verify.count()) || (await changed()), yes ? 8000 : 700)
        const asked = !!(await verify.count())
        if (asked && passkey) await p.page.getByRole('button', { name: 'Use passkey' }).click()
        else if (asked) await p.page.getByRole('dialog').filter({ has: verify }).getByRole('button', { name: 'Cancel' }).click()
        if (asked) await verify.waitFor({ state: 'detached' })
        const did = await soon(changed, asked && !passkey ? 500 : 5000)
        const toasts = await p.page.locator('.toast').allInnerTexts()
        if (!did && op.stays) {
          const stands = await op.stays(p)
          if (stands !== stood) fail(where, `${op.what}, ${yes ? 'without the check' : 'having said no'}: the page says ${stands}, not ${stood} as before`)
          if (op.keeps && !(await p.page.locator('.main :is(input, textarea)').evaluateAll((l, x) => l.some((e) => e.value === x), op.keeps))) fail(where, `${op.what}, ${yes ? 'without the check' : 'having said no'}: what was typed is gone`)
        }
        await p.ctx.close()
        // (After a passkey check it is sent again.)
        return { said: said.join(' | '), asked, did, toasts, sends: [...new Set(got.map((x) => JSON.stringify(x)))].join('\n') }
      }
      const check = (what, got, wanted) => {
        for (const k of Object.keys(wanted)) if (got[k] !== wanted[k]) fail(where, `${op.what}, ${what}: ${{ said: 'the question before is', asked: 'a passkey is asked for:', did: 'it is changed:', sends: 'it sends' }[k]} ${JSON.stringify(got[k])}, not ${JSON.stringify(wanted[k])} (it says: ${got.toasts.join(' | ')})`)
      }
      // (Known once it is done: before() may have made what it is of.)
      const sends = () => op.sends && { sends: of(op.sends).map((x) => JSON.stringify(x)).join('\n') }
      const said = () => of(op.says) || ''
      if (op.says) check('having said no', await time(`${who} 60`, { yes: false }), { said: said(), asked: false, did: false, ...(op.sends && { sends: '' }) })
      const old = !!op.passkey
      check('an hour after the last check', await time(`${who} 60`), { said: said(), asked: old, did: !old, ...sends() })
      const soonAfter = op.passkey === 2
      check('5 minutes after the last check', await time(`${who} 5`), { said: said(), asked: soonAfter, did: !soonAfter })
      // (Only Chromium lets a script have a passkey.)
      if (op.passkey && opt.browser === 'chromium') check('with the passkey', await time(`${who} yes ${done}`, { passkey: true }), { said: said(), asked: true, did: true })
      done++
    }
    return done
  }
  return { open, soon, shows, asking }
}

/** A device with that passkey (Chromium). */
let count = 1
export async function withPasskey({ ctx, page }, key) {
  const cdp = await ctx.newCDPSession(page)
  await cdp.send('WebAuthn.enable')
  const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } })
  await cdp.send('WebAuthn.addCredential', { authenticatorId, credential: { ...key, rpId: 'localhost', isResidentCredential: true, signCount: (count += 10) } })
}

/** A passkey as Collie keeps it (auth.json), and as Chromium takes it. */
export function makePasskey(handle) {
  const { publicKey, privateKey } = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' })
  const { x, y } = publicKey.export({ format: 'jwk' })
  const id = crypto.randomBytes(16)
  // COSE: {1: 2 (EC2), 3: -7 (ES256), -1: 1 (P-256), -2: x, -3: y}
  const cose = Buffer.concat([Buffer.from('a5010203262001215820', 'hex'), Buffer.from(x, 'base64url'), Buffer.from('225820', 'hex'), Buffer.from(y, 'base64url')])
  return {
    kept: { id: id.toString('base64url'), name: 'Phone', createdAt: Date.now() - 86400_000, lastUsed: Date.now(), cred: { id: id.toString('base64'), publicKey: cose.toString('base64'), flags: { userPresent: true, userVerified: true, backupEligible: false, backupState: false }, authenticator: { signCount: 0 }, attestation: {} } },
    device: { credentialId: id.toString('base64'), privateKey: privateKey.export({ format: 'der', type: 'pkcs8' }).toString('base64'), userHandle: handle },
  }
}
