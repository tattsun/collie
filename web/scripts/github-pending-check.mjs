// Checks what this browser remembers of what I began on GitHub and haven't
// finished (src/githubPending.ts): it outlives the page, ends in time, and is
// for nobody else. The screens that show it: github-rounds.mjs.
//   node scripts/github-pending-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { pathToFileURL } from 'url'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/githubPending.ts')
const signals = pathToFileURL(path.resolve(import.meta.dirname, '../node_modules/@preact/signals/dist/signals.mjs')).href
const code = (await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })).code.replace(/(['"])@preact\/signals\1/, JSON.stringify(signals))

const kept = new Map()
const storage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => void kept.set(k, String(v)), removeItem: (k) => void kept.delete(k) }
Object.defineProperty(globalThis, 'localStorage', { get: () => storage, configurable: true })
const heard = new Set()
globalThis.addEventListener = (name, f) => name === 'storage' && heard.add(f)
/** Another window changed that. */
const elsewhere = (key) => heard.forEach((f) => f({ key }))
let now = Date.now()
Date.now = () => now

let pages = 0
/** The page, loaded again. */
const load = () => import(`data:text/javascript,${encodeURIComponent(code)}//${++pages}`)
let { connecting, creating, dropPending, cliRunning, TTL } = await load()
const MIN = 60_000
const app = { how: 'app', url: 'https://github.com/login/oauth/authorize?state=abc', state: 'abc', prev: {} }
const cli = { how: 'cli', id: 'l1', prev: {} }

const checks = {
  'nothing begun'() {
    assert.deepEqual([connecting.of('alice'), connecting.of(undefined), cliRunning()], [null, null, ''])
  },
  'begun: for whoever began it, and nobody else'() {
    connecting.begin('alice', app)
    assert.deepEqual([connecting.of('alice').v, connecting.of('bob'), connecting.of(undefined), creating.of('alice')], [app, null, null, null])
  },
  async 'loaded again: still there'() {
    connecting.begin('alice', cli)
    const again = await load()
    assert.deepEqual([again.connecting.of('alice').v, again.cliRunning()], [cli, 'l1'])
  },
  async 'too late: it has ended, also for a page loaded then, and is forgotten after a while'() {
    connecting.begin('alice', app)
    now += TTL - 1000
    connecting.tick()
    assert.equal(connecting.of('alice').ended, undefined)
    now += 1000
    assert.equal((await load()).connecting.of('alice').ended, 'expired')
    connecting.tick()
    assert.equal(connecting.of('alice').ended, 'expired')
    now += 46 * MIN
    assert.equal((await load()).connecting.of('alice'), null)
  },
  'how it ended: the first thing said about it'() {
    connecting.begin('alice', app)
    connecting.end('cancelled')
    connecting.end('failed')
    now += TTL
    connecting.tick()
    assert.equal(connecting.of('alice').ended, 'cancelled')
    connecting.begin('alice', app)
    assert.equal(connecting.of('alice').ended, undefined)
  },
  'nothing begun: nothing ends'() {
    connecting.end('failed')
    connecting.tick()
    connecting.change(app)
    assert.deepEqual([connecting.now(), kept.size], [null, 0])
  },
  async 'another window says how it went'() {
    connecting.begin('alice', app)
    const other = await load()
    other.connecting.end('cancelled')
    elsewhere('something.else')
    assert.equal(connecting.of('alice').ended, undefined)
    elsewhere('collie.github.connect2')
    assert.equal(connecting.of('alice').ended, 'cancelled')
    other.connecting.drop()
    elsewhere(null)
    assert.equal(connecting.of('alice'), null)
  },
  'somebody else signs in: gone, and mine stays mine'() {
    connecting.begin('alice', cli)
    creating.begin('alice', { action: '', manifest: '{}', state: 'abc' })
    dropPending('alice')
    assert.deepEqual([connecting.of('alice').v, !!creating.of('alice')], [cli, true])
    dropPending('bob')
    assert.deepEqual([connecting.of('alice'), creating.of('alice'), cliRunning(), kept.size], [null, null, '', 0])
  },
  async 'signing out: gone, also what a page can’t read'() {
    connecting.begin('alice', app)
    kept.set('collie.github.app', '{"state":"abc"}')
    const page = await load()
    page.dropPending()
    assert.equal(kept.size, 0)
  },
  'GitHub CLI’s sign-in is running until it has ended'() {
    connecting.begin('alice', cli, TTL + 2 * MIN)
    now += TTL + MIN
    connecting.tick()
    assert.equal(cliRunning(), 'l1')
    connecting.end('refused')
    assert.equal(cliRunning(), '')
  },
  async 'what is kept is broken, or can’t be kept: nothing begun, and no error'() {
    for (const x of ['{', 'null', '1', '{"uid":"alice"}']) {
      kept.set('collie.github.connect2', x)
      assert.equal((await load()).connecting.of('alice'), null)
    }
    Object.defineProperty(globalThis, 'localStorage', { get: () => { throw new Error('not allowed') }, configurable: true })
    try {
      const page = await load()
      page.connecting.begin('alice', app)
      assert.deepEqual(page.connecting.of('alice').v, app)
      page.dropPending()
      assert.equal(page.connecting.of('alice'), null)
    } finally {
      Object.defineProperty(globalThis, 'localStorage', { get: () => storage, configurable: true })
    }
  },
}
for (const [what, check] of Object.entries(checks)) {
  connecting.drop()
  creating.drop()
  kept.clear()
  try {
    await check()
  } catch (e) {
    console.error(`FAIL ${what}`)
    throw e
  }
}
console.log(`${Object.keys(checks).length} checks of what is begun on GitHub passed`)
