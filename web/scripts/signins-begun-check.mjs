// Checks what this browser remembers of my agents' sign-ins that I began and
// haven't finished (src/signInsBegun.ts): they outlive the page, end in time,
// and are for nobody else. The screens that show them: accounts-rounds.mjs.
//   node scripts/signins-begun-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { pathToFileURL } from 'url'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/signInsBegun.ts')
const signals = pathToFileURL(path.resolve(import.meta.dirname, '../node_modules/@preact/signals/dist/signals.mjs')).href
const code = (await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })).code.replace(/(['"])@preact\/signals\1/, JSON.stringify(signals))

const KEY = 'collie.signins'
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
let { begin, begunBy, end, forget, tick, dropSignIns, endOnServer, signInsAt } = await load()
const MIN = 60_000
const some = (what, of = '', id = what + of) => ({ what, of, id, until: now + 10 * MIN, was: '' })
const ids = (uid = 'alice', page = { begunBy }) => page.begunBy(uid).map((b) => b.id)

const checks = {
  'nothing begun'() {
    assert.deepEqual([begunBy('alice'), begunBy(undefined)], [[], []])
    end('x', 'failed')
    forget('x')
    tick()
    assert.deepEqual([begunBy('alice'), kept.size], [[], 0])
  },
  'begun: for whoever began it, and nobody else'() {
    begin('alice', some('claude'))
    assert.deepEqual([ids(), ids('bob'), begunBy(undefined)], [['claude'], [], []])
  },
  async 'loaded again: still there'() {
    begin('alice', some('aws', 'a1'))
    assert.deepEqual((await load()).begunBy('alice'), begunBy('alice'))
  },
  'several at a time, and one for each thing'() {
    for (const b of [some('claude'), some('claude', 'c1'), some('aws', 'a1'), some('aws', 'a2'), some('codex')]) begin('alice', b)
    assert.deepEqual(ids(), ['claude', 'claudec1', 'awsa1', 'awsa2', 'codex'])
    begin('alice', some('aws', 'a1', 'again'))
    begin('alice', some('claude', '', 'new'))
    assert.deepEqual(ids(), ['claudec1', 'awsa2', 'codex', 'again', 'new'])
  },
  'Codex and Antigravity: one a person, for whichever paddock, as the server has it'() {
    begin('alice', some('codex'))
    begin('alice', some('antigravity', 'p1'))
    begin('alice', some('codex', 'p1'))
    begin('alice', some('antigravity'))
    assert.deepEqual(ids(), ['codexp1', 'antigravity'])
  },
  async 'too late: it has ended, also for a page loaded then, and is forgotten after a while'() {
    begin('alice', some('codex'))
    now += 10 * MIN - 1
    tick()
    assert.equal(begunBy('alice')[0].ended, undefined)
    now += 1
    assert.equal((await load()).begunBy('alice')[0].ended, 'expired')
    tick()
    assert.equal(begunBy('alice')[0].ended, 'expired')
    now += 46 * MIN
    assert.deepEqual(ids('alice', await load()), [])
  },
  'how it ended: the first thing said about it'() {
    begin('alice', some('codex'))
    end('codex', 'refused')
    end('codex', 'failed')
    now += 10 * MIN
    tick()
    assert.equal(begunBy('alice')[0].ended, 'refused')
    begin('alice', some('codex'))
    assert.equal(begunBy('alice')[0].ended, undefined)
  },
  'done, or cancelled: only that one is gone'() {
    begin('alice', some('codex'))
    begin('alice', some('claude'))
    forget('codex')
    assert.deepEqual(ids(), ['claude'])
    forget('claude')
    assert.deepEqual([ids(), kept.size], [[], 0])
  },
  async 'another window says how it went'() {
    begin('alice', some('codex'))
    const other = await load()
    other.end('codex', 'refused')
    elsewhere('something.else')
    assert.equal(begunBy('alice')[0].ended, undefined)
    elsewhere(KEY)
    assert.equal(begunBy('alice')[0].ended, 'refused')
    other.forget('codex')
    elsewhere(null)
    assert.deepEqual(ids(), [])
  },
  'somebody else signs in: gone, and mine stay mine'() {
    begin('alice', some('codex'))
    assert.deepEqual([dropSignIns('alice'), ids()], [[], ['codex']])
    // (Theirs, not to be ended by whoever signs in: the server ends it in time.)
    assert.deepEqual([dropSignIns('bob').length, ids(), ids('bob'), kept.size], [1, [], [], 0])
    begin('alice', some('codex'))
    begin('bob', some('claude'))
    assert.deepEqual([ids(), ids('bob')], [[], ['claude']])
  },
  async 'signing out: gone, and those that were going on are told, to end them on the server'() {
    begin('alice', some('codex', 'p 1', 'l1'))
    begin('alice', some('claude', '', 'l2'))
    begin('alice', some('aws', 'a1', 'l3'))
    end('l2', 'expired')
    const list = dropSignIns()
    assert.deepEqual([list.map((b) => b.id), ids(), kept.size], [['l1', 'l3'], [], 0])
    const asked = []
    const { fetch } = globalThis
    globalThis.fetch = async (url, o) => (asked.push(o.method + ' ' + url), Promise.reject(new Error('no answer')))
    await endOnServer(list, ['/api/me/github/cli/g1'])
    globalThis.fetch = fetch
    assert.deepEqual(asked, ['DELETE /api/paddocks/p%201/codex/login/l1', 'DELETE /api/me/claude/aws-login/l3', 'DELETE /api/me/github/cli/g1'])
    kept.set(KEY, '{"uid":"alice"}') // (what a page can't read)
    ;(await load()).dropSignIns()
    assert.equal(kept.size, 0)
  },
  async 'signing out on a connection that hangs: a few seconds, and then on'() {
    const { fetch, setTimeout } = globalThis
    const waits = []
    globalThis.setTimeout = (f, ms) => (waits.push(ms), setTimeout(f, ms / 100))
    globalThis.fetch = (_, { signal }) => new Promise((_, no) => signal.addEventListener('abort', () => no(signal.reason)))
    const went = await Promise.race([endOnServer([some('codex'), some('claude')], ['/x']).then(() => true), new Promise((ok) => setTimeout(() => ok(false), 2000))])
    Object.assign(globalThis, { fetch, setTimeout })
    assert.deepEqual([went, waits], [true, [3000]])
  },
  'where the server has them'() {
    assert.deepEqual(
      [['claude', 'c1'], ['aws', 'a1'], ['codex', ''], ['antigravity', 'p1']].map((x) => signInsAt(...x)),
      ['/api/me/claude/login', '/api/me/claude/aws-login', '/api/me/codex/login', '/api/paddocks/p1/antigravity/login'],
    )
  },
  async 'what is kept is broken, or can’t be kept: nothing begun, and no error'() {
    for (const x of ['{', 'null', '1', '{"uid":"alice"}', '{"uid":1,"list":[]}', '{"uid":"alice","list":[null,{}]}']) {
      kept.set(KEY, x)
      assert.deepEqual(ids('alice', await load()), [])
    }
    Object.defineProperty(globalThis, 'localStorage', { get: () => { throw new Error('not allowed') }, configurable: true })
    try {
      const page = await load()
      page.begin('alice', some('codex'))
      assert.deepEqual(ids('alice', page), ['codex'])
      page.dropSignIns()
      assert.deepEqual(ids('alice', page), [])
    } finally {
      Object.defineProperty(globalThis, 'localStorage', { get: () => storage, configurable: true })
    }
  },
}
for (const [what, check] of Object.entries(checks)) {
  dropSignIns()
  kept.clear()
  try {
    await check()
  } catch (e) {
    console.error(`FAIL ${what}`)
    throw e
  }
}
console.log(`${Object.keys(checks).length} checks of what sign-ins are begun passed`)
