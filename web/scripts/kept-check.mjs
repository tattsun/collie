// Checks the conversations the page keeps in its memory once I have left them
// (src/keptChats.ts, src/store.ts): that one I come back to shows at once and
// is then brought up to date, that only so many stay, that one I may not see
// any more never shows again, not for a moment, and that the open one comes
// from the server again when I may. For what must not show, everything the
// page draws is looked at, with Bob at the page and Alice, whose session it
// is, taking it away in every way there is.
// In Node, as render-check.mjs.
//   node scripts/kept-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'
import { Element, Socket, nextFrame, page } from './page.mjs'

// What the page would put on the device.
const saved = []
for (const s of ['localStorage', 'sessionStorage']) globalThis[s] = { getItem: () => null, setItem: (k, v) => saved.push(`${k}=${v}`), removeItem: () => {} }
// (What a session's page asks the server for besides has no answer here.)
globalThis.fetch = () => new Promise(() => {})
// Coming back to the front.
const heard = {}
page.addEventListener = (type, fn) => (heard[type] ??= []).push(fn)

const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { SessionView } = await vite.ssrLoadModule('/src/components/SessionView.tsx')
const { MOST, MOST_TEXT, textIn, tooMany } = await vite.ssrLoadModule('/src/keptChats.ts')
const { h, render, options } = await import('preact')

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('at most so many conversations, and so much text: those left longest ago go', () => {
  const l = (n, text) => Array.from({ length: n }, (_, i) => ({ sid: 's' + i, text }))
  assert.deepEqual(tooMany(l(MOST, 10)), [])
  assert.deepEqual(tooMany(l(MOST + 2, 10)), ['s0', 's1'])
  assert.deepEqual(tooMany(l(4, MOST_TEXT / 2)), ['s0', 's1'])
  assert.deepEqual(tooMany(l(1, MOST_TEXT + 1)), ['s0'])
  assert.equal(textIn({ a: 'four', b: [{ c: 'six...' }, 12, null, true] }), 10)
})

// ---------------------------------------------------------------- two people

const [alice, bob, carol] = ['alice', 'bob', 'carol'].map((id) => ({ id, name: id }))
const SECRET = 'What Alice found out'
const PERSONAL = 'What Bob writes for himself'
const at = { ts: 1700000000000, done: true }
const says = (id, text) => ({ ...at, id, kind: 'text', text })
const session = (id, projectId, owner) => ({ id, projectId, title: 'About ' + id, agent: 'claude', mode: 'default', owner, cwd: '/srv/app', status: 'idle', shared: true, createdAt: 1, updatedAt: 1 })
const all = { alices: session('alices', 'group', 'alice'), bobs: session('bobs', 'group', 'bob'), own: session('own', 'personal', 'bob') }
const members = { alice: {}, bob: {}, carol: {} }
const state = (me, ids) => ({
  t: 'init', me, users: [alice, bob, carol], groups: [{ id: 'g', name: 'Team', members }],
  projects: [{ id: 'group', name: 'app', path: '/srv/app', runtime: 'host', ownerGroup: 'g' }, { id: 'personal', name: 'mine', path: '/srv/mine', runtime: 'host', ownerUser: 'bob' }],
  sessions: ids.map((id) => all[id]), agents: { host: { claude: true } },
})
const items = { alices: [says('a1', SECRET)], bobs: [says('b1', 'What Bob asked')], own: [says('o1', PERSONAL)] }

/** What must not be drawn, and what was all the same. */
let never = []
let drawn = []
const commit = options.__c
assert.ok('__c' in options, 'Preact tells when it has drawn something')
const look = () => { for (const x of never) if (page.body.textContent.includes(x)) drawn.push(x) }
options.__c = (...a) => (commit?.(...a), look())
const shows = (x) => page.body.textContent.includes(x)
const draws = async () => { for (let i = 0; i < 4; i++) await nextFrame(), look() }

const say = (m) => Socket.last.onmessage({ data: JSON.stringify(m) })
const snap = (sid, l = items[sid], start = 0) => say({ t: 'snap', sid, items: l, start, caps: {} })
const open = async (id) => {
  render(id ? h(SessionView, { id }) : null, page.body)
  look()
  await draws()
}
const asked = () => Socket.last.sent.filter((m) => m.t === 'sub').at(-1)?.sid
/** Signed in and connected, with nothing kept. */
const signIn = async (me, ids) => {
  never = [], drawn = []
  await open(null)
  store.authed.value = false
  store.disconnect()
  store.authed.value = true
  store.connect()
  say(state(me, ids))
}
/** Bob has read Alice's session, and gone on to another one. */
const bobHasRead = async (...ids) => {
  await signIn(bob, ['alices', 'bobs', 'own'])
  for (const id of ['alices', ...ids, 'bobs']) {
    await open(id)
    assert.equal(asked(), id)
    snap(id)
    await draws()
    assert.ok(shows(items[id][0].text), id)
  }
}
const lost = () => (Socket.last.readyState = 3, Socket.last.onclose({ code: 1006 }))

check('coming back to a conversation: it shows at once, and then as it is now', async () => {
  await bobHasRead()
  render(h(SessionView, { id: 'alices' }), page.body)
  assert.ok(shows(SECRET), 'in the first drawing')
  await draws()
  assert.equal(asked(), 'alices', 'the server is asked all the same')
  snap('alices', [says('a1', 'What Alice says now'), says('a2', 'and then')])
  await draws()
  assert.ok(shows('What Alice says now') && shows('and then') && !shows(SECRET))
})

check('Alice stops sharing it, or deletes it: gone', async () => {
  await bobHasRead()
  never = [SECRET]
  const tl = store.timeline('alices')
  say({ t: 'session_del', id: 'alices' })
  assert.deepEqual([tl.items.value, tl.loaded.value], [[], false], 'also for what still has it')
  await open('alices')
  assert.ok(shows('no longer exists'))
  assert.deepEqual(drawn, [])
  // Shared again, it comes from the server.
  say({ t: 'session', session: all.alices })
  await draws()
  assert.deepEqual(drawn, [])
  assert.equal(store.timeline('alices').loaded.value, false)
})

check('… while Bob reads it: gone from the screen with the very next drawing', async () => {
  await bobHasRead()
  await open('alices')
  assert.ok(shows(SECRET))
  never = [SECRET]
  say({ t: 'session_del', id: 'alices' })
  await draws()
  assert.ok(shows('no longer exists'))
  assert.deepEqual(drawn, [])
})

check('Bob leaves the group (the server sends his view anew), or the project goes', async () => {
  for (const m of [{ ...state(bob, ['own']), t: 'state' }, { t: 'project_del', id: 'group' }]) {
    await bobHasRead('own')
    never = [SECRET]
    say(m)
    await open('alices')
    assert.ok(shows('no longer exists'), m.t)
    await open('own')
    assert.ok(shows(PERSONAL), 'his own stays')
    // Back in the group: from the server only.
    say({ ...state(bob, ['alices', 'own']), t: 'state' })
    await open('alices')
    assert.ok(!shows('no longer exists'))
    assert.deepEqual(drawn, [], m.t)
  }
})

check('… while his phone has no connection: nothing of the group’s shows until the server has said what he may see', async () => {
  await bobHasRead('own')
  never = [SECRET]
  lost()
  await open('alices')
  assert.ok(!shows('no longer exists'))
  await open('own')
  assert.ok(shows(PERSONAL), 'nobody can take his own project away')
  await open('alices')
  store.connect()
  await draws()
  say(state(bob, ['own']))
  await draws()
  assert.ok(shows('no longer exists'))
  assert.deepEqual(drawn, [])
})

check('… and if he still may, it shows as soon as the server says so', async () => {
  await bobHasRead()
  lost()
  await open('alices')
  assert.ok(!shows(SECRET))
  store.connect()
  say(state(bob, ['alices', 'bobs', 'own']))
  await nextFrame()
  assert.ok(shows(SECRET), 'before the conversation itself comes')
})

check('the phone comes back to the front: the same until the server has answered', async () => {
  await bobHasRead()
  never = [SECRET]
  for (const fn of heard.visibilitychange) fn()
  assert.equal(Socket.last.sent.at(-1).t === 'ping' || Socket.last.sent.some((m) => m.t === 'ping'), true)
  await open('alices')
  say({ t: 'usages', usage: {} }) // (sent before the page was put away)
  await draws()
  assert.deepEqual(drawn, [])
  say({ t: 'session_del', id: 'alices' }) // (what was on its way comes before the answer)
  say({ t: 'pong' })
  await draws()
  assert.ok(shows('no longer exists'))
  assert.deepEqual(drawn, [])
  await bobHasRead()
  for (const fn of heard.visibilitychange) fn()
  await open('alices')
  assert.ok(!shows(SECRET))
  say({ t: 'pong' })
  await nextFrame()
  assert.ok(shows(SECRET))
})

check('Bob signs out, or somebody else signs in at this page: nothing stays', async () => {
  await bobHasRead()
  never = [SECRET]
  store.authed.value = false
  store.disconnect()
  store.authed.value = true
  store.connect()
  say(state(bob, ['alices', 'bobs']))
  await open('alices')
  assert.deepEqual(drawn, [], 'after signing out')
  // In another tab: this one hears of it as it connects again.
  await bobHasRead()
  await open('alices')
  assert.ok(shows(SECRET))
  never = [SECRET]
  lost()
  store.connect()
  say(state(carol, ['alices', 'bobs']))
  await draws()
  assert.equal(asked(), 'alices')
  snap('alices', [says('a1', 'For Carol')])
  await draws()
  assert.ok(shows('For Carol'))
  assert.deepEqual(drawn, [], 'Carol')
})

// ------------------------------------------------ gone, and back again

const spins = () => page.body.querySelectorAll('.spinner').length > 0
const subs = () => Socket.last.sent.filter((m) => m.t === 'sub').map((m) => m.sid)
/** What takes Alice's session from the list of Bob, who has it open, and
 *  what brings it back. */
const away = {
  'no longer shared, and shared again': [() => say({ t: 'session_del', id: 'alices' }), () => say({ t: 'session', session: all.alices })],
  'out of the group, and back in it': [() => say({ ...state(bob, ['bobs', 'own']), t: 'state' }), () => say({ ...state(bob, ['alices', 'bobs', 'own']), t: 'state' })],
  'a new connection, to a server that hears of it a little later': [() => (lost(), store.connect(), say(state(bob, ['bobs', 'own']))), () => say({ t: 'session', session: all.alices })],
}
for (const [how, [goes, comes]] of Object.entries(away))
  for (const between of [true, false])
    check(`${how}${between ? '' : ' before the page has drawn that it was gone'}: the open conversation comes from the server again`, async () => {
      await bobHasRead()
      await open('alices')
      snap('alices')
      await draws()
      never = [SECRET]
      goes()
      const before = subs().length
      if (between) {
        await draws()
        assert.ok(shows('no longer exists') && !spins())
      }
      assert.equal(subs().length, before, 'not asked for while it is gone')
      comes()
      await draws()
      assert.ok(!shows('no longer exists'))
      assert.deepEqual(subs().slice(before), ['alices'], 'asked for, once')
      snap('alices', [says('a1', 'What Alice says now')])
      await draws()
      assert.ok(shows('What Alice says now') && !spins())
      assert.deepEqual(drawn, [], 'and nothing from before')
      // And it is followed again.
      say({ t: 'item', sid: 'alices', item: says('a2', 'and then') })
      await draws()
      assert.ok(shows('and then'))
    })

check('a lost connection while it stays in the list: asked for once on the new one', async () => {
  await bobHasRead()
  await open('alices')
  snap('alices')
  lost()
  store.connect()
  assert.deepEqual(subs(), [])
  say(state(bob, ['alices', 'bobs', 'own']))
  await draws()
  assert.deepEqual(subs(), ['alices'])
  assert.ok(shows(SECRET))
})

check('a session just started, whose page opens before it is in the list', async () => {
  await signIn(bob, ['bobs'])
  await open('own')
  assert.ok(!spins())
  say({ t: 'session', session: all.own })
  await draws()
  assert.deepEqual(subs(), ['own'])
  snap('own')
  await draws()
  assert.ok(shows(PERSONAL) && !spins() && !shows('no longer exists'))
  say({ t: 'session', session: { ...all.own, status: 'running' } })
  await draws()
  assert.deepEqual(subs(), ['own'], 'not again as it changes')
})

check('the address of a session that isn’t there, or that I may not see: the page says so, and doesn’t wait for it', async () => {
  await signIn(bob, ['bobs'])
  await open('alices')
  assert.ok(shows('no longer exists') && !spins())
  // Also after a new connection, and with one of mine opened from there.
  lost()
  store.connect()
  say(state(bob, ['bobs']))
  await draws()
  assert.ok(shows('no longer exists') && !spins())
  await open('bobs')
  assert.equal(asked(), 'bobs')
  snap('bobs')
  await draws()
  assert.ok(shows('What Bob asked'))
})

check('what the page asked for before comes too late', async () => {
  await bobHasRead()
  await open('alices')
  never = [SECRET, 'Too late']
  say({ t: 'session_del', id: 'alices' })
  store.setItemReactions('alices', 'a1', [{ emoji: '👍', by: ['bob'] }])
  store.upsertThread('alices', { id: 't', anchor: {}, comments: [{ id: 'c', by: 'alice', text: 'Too late', ts: 1 }] })
  await open('bobs')
  snap('alices', [says('a1', 'Too late')])
  say({ t: 'session', session: all.alices })
  await open('alices')
  assert.deepEqual(drawn, [])
})

// ---------------------------------------------------------------- up to date

const buttons = () => page.body.querySelectorAll('.ask-actions').flatMap((el) => el.querySelectorAll('.btn'))
const off = (el) => el.disabled === true || el.getAttribute('disabled') !== null
check('a request from memory can’t be answered until the server has sent the conversation again', async () => {
  const ask = (state) => ({ ...at, done: state !== 'pending', id: 'q', kind: 'approval', ask: { tool: 'Bash', title: 'Run it', input: { command: 'make' }, state, options: [{ id: 'allow', label: 'Allow' }, { id: 'deny', label: 'Deny' }] } })
  const which = (state) => ({ ...at, done: state !== 'pending', id: 'w', kind: 'question', ask: { state, questions: [{ id: 'x', question: 'Which?', options: [{ label: 'One' }] }] } })
  const done = (state) => ({ ...at, id: 'd', kind: 'done_ask', doneAsk: { state, issues: [{ id: 'i1', key: 'APP-1', title: 'It', project: 'app', status: 'in_review' }] } })
  items.bobs = [says('b1', 'What Bob asked'), ask('pending'), which('pending'), done('pending')]
  await bobHasRead()
  assert.ok(buttons().some((el) => !off(el)), 'open: they can be pressed')
  await open('own')
  render(h(SessionView, { id: 'bobs' }), page.body)
  assert.ok(buttons().length >= 5)
  assert.ok(buttons().every(off) && page.body.querySelectorAll('.q-opt').every(off))
  await draws()
  assert.ok(buttons().every(off))
  snap('bobs')
  await draws()
  assert.ok(buttons().some((el) => !off(el)), 'still open')
  // Answered on another device meanwhile.
  await open('own')
  const pressable = []
  const was = options.__c
  options.__c = (...a) => (was(...a), pressable.push(...buttons().filter((el) => !off(el))))
  await open('bobs')
  snap('bobs', [says('b1', 'What Bob asked'), ask('answered'), which('answered'), done('answered')])
  await draws()
  options.__c = was
  assert.equal(buttons().length, 0)
  assert.equal(pressable.length, 0)
  items.bobs = [says('b1', 'What Bob asked')]
})

const many = (from, n) => Array.from({ length: n }, (_, i) => says('m' + (from + i), 'Message ' + (from + i)))
check('of a long conversation the latest messages stay; earlier ones that come after I left don’t', async () => {
  await signIn(bob, ['alices', 'bobs', 'own'])
  await open('own')
  snap('own', many(600, 300), 600)
  const tl = store.timeline('own')
  tl.prepend(many(300, 300), 300, 600)
  assert.equal(tl.items.value.length, 600)
  await open('bobs')
  assert.deepEqual([tl.items.value.length, tl.start.value, tl.items.value[0].id], [300, 600, 'm600'])
  tl.prepend(many(0, 300), 0, 300)
  assert.deepEqual([tl.items.value.length, tl.start.value], [300, 600])
  // Back, 40 messages later: those above stay where they are.
  await open('own')
  snap('own', many(640, 300), 640)
  assert.deepEqual([tl.items.value.length, tl.start.value, tl.items.value[0].id, tl.items.value.at(-1).id], [340, 600, 'm600', 'm939'])
  // Back, a thousand later: only the latest.
  await open('bobs')
  await open('own')
  snap('own', many(1640, 300), 1640)
  assert.deepEqual([tl.items.value.length, tl.start.value], [300, 1640])
})

check('only so many stay in memory, and nothing goes onto the device', async () => {
  const ids = Array.from({ length: MOST + 5 }, (_, i) => 'n' + i)
  for (const id of ids) all[id] = session(id, 'personal', 'bob')
  await signIn(bob, ['own', ...ids])
  for (const id of [...ids, 'own']) {
    store.subscribe(id)
    snap(id, [says('x', 'Kept ' + id)])
  }
  assert.deepEqual(ids.filter((id) => store.timeline(id).loaded.value), ids.slice(5))
  assert.deepEqual(saved.filter((x) => /Kept|What|Message/.test(x)), [])
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n  ${String(e.stack || e.message).split('\n').slice(0, 12).join('\n  ')}`)
  }
}
await vite.close()
if (failed) process.exit(1)
console.log(`kept-check: ${cases.length} cases ok`)
process.exit(0)
