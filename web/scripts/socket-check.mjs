// Checks when the page gives its WebSocket up for a new one
// (src/sockCheck.ts), and that it goes on with one of the two it has
// meanwhile (src/store.ts), with a clock and sockets of its own.
//   node scripts/socket-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { mock } from 'node:test'
import { createServer } from 'vite'

// The little of a page the store asks for.
const heard = {}
const on = (type, fn) => (heard[type] ??= []).push(fn)
const nothing = () => {}
const storage = { getItem: () => null, setItem: nothing, removeItem: nothing }
Object.assign(globalThis, {
  window: globalThis,
  document: { hidden: false, hasFocus: () => true, documentElement: { dataset: {} }, querySelectorAll: () => [], addEventListener: on },
  location: { protocol: 'https:', host: 'collie.example.com', hash: '#/', search: '', pathname: '/' },
  history: { state: null, pushState: nothing, replaceState: nothing },
  localStorage: storage,
  sessionStorage: storage,
  matchMedia: () => ({ matches: false, addEventListener: nothing }),
  getComputedStyle: () => ({ getPropertyValue: () => '' }),
  addEventListener: on,
  requestAnimationFrame: (fn) => setTimeout(fn, 16),
})
class Socket {
  static CONNECTING = 0
  static OPEN = 1
  static CLOSED = 3
  static all = []
  readyState = 0
  sent = []
  constructor() { Socket.all.push(this) }
  send(s) { this.sent.push(JSON.parse(s)) }
  /** By the page. */
  close() { this.readyState = 3 }
  /** By the network, or the server. */
  drop(code = 1006) { this.readyState = 3, this.onclose?.({ code }) }
  say(m) { this.readyState || ((this.readyState = 1), this.onopen?.()), this.onmessage?.({ data: JSON.stringify(m) }) }
}
globalThis.WebSocket = Socket

const every = globalThis.setInterval
globalThis.setInterval = (...a) => every(...a).unref()
const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const { sockCheck, OPEN_WAIT, PONG_WAIT, SPARE_WAIT } = await vite.ssrLoadModule('/src/sockCheck.ts')
const store = await vite.ssrLoadModule('/src/store.ts')
await vite.close()

const S = 1_000
const cases = []
const check = (name, fn) => cases.push([name, fn])

check('no socket yet: nothing to wait for, nothing to ask', () => {
  const c = sockCheck()
  assert.equal(c.due(), null)
  assert.equal(c.dead(1e9), false)
  assert.equal(c.front(1e9), null)
})

check('a socket that brings its init in time is kept, and nothing is waited for after', () => {
  const c = sockCheck()
  c.made(0)
  assert.equal(c.due(), OPEN_WAIT)
  assert.equal(c.dead(OPEN_WAIT - 1), false)
  assert.equal(c.heard(3 * S), true) // the init
  assert.equal(c.due(), null)
  assert.equal(c.dead(10 * OPEN_WAIT), false)
  assert.equal(c.heard(4 * S), false) // the rest of the stream isn't waited for
})

check('a socket that brings nothing (connecting for ever, or open without a word) is given up', () => {
  const c = sockCheck()
  c.made(0)
  assert.equal(c.dead(OPEN_WAIT), true)
})

check('back in front while the init is still coming: no ping, the first wait goes on', () => {
  const c = sockCheck()
  c.made(0)
  assert.equal(c.front(5 * S), null)
  assert.equal(c.due(), OPEN_WAIT)
  assert.equal(c.dead(OPEN_WAIT - 1), false)
  c.heard(OPEN_WAIT - 1) // a big state on a slow phone, but in time
  assert.equal(c.dead(OPEN_WAIT + 1), false)
})

check('back in front: a ping, kept when anything comes back in time', () => {
  const c = sockCheck()
  c.made(0)
  c.heard(S)
  assert.equal(c.front(60 * S), 'ping')
  assert.equal(c.due(), 60 * S + SPARE_WAIT)
  assert.equal(c.front(60 * S + 1), null) // one ping at a time
  assert.equal(c.due(), 60 * S + SPARE_WAIT)
  assert.equal(c.heard(60 * S + SPARE_WAIT - 1), true) // the pong, or what was queued before it
  assert.equal(c.due(), null)
  assert.equal(c.dead(600 * S), false)
  assert.equal(c.front(700 * S), 'ping') // and next time again
})

check('back in front: nothing back in time, the socket is dead', () => {
  const c = sockCheck()
  c.made(0)
  c.heard(S)
  c.front(60 * S)
  assert.equal(c.dead(60 * S + PONG_WAIT - 1), false)
  assert.equal(c.dead(60 * S + PONG_WAIT), true)
})

check('a page stopped past its wait (timers did not run) says so as soon as it is asked', () => {
  const c = sockCheck()
  c.made(0) // made just before the phone put Collie away
  assert.equal(c.dead(3600 * S), true)
})

check('a new socket starts over', () => {
  const c = sockCheck()
  c.made(0)
  c.heard(S)
  c.front(10 * S)
  c.made(100 * S)
  assert.equal(c.due(), 100 * S + OPEN_WAIT)
  assert.equal(c.dead(100 * S + PONG_WAIT), false)
  assert.equal(c.front(101 * S), null)
})

check('a ping not answered soon: a second socket, once, and the first still has its time', () => {
  const c = sockCheck()
  c.made(0)
  c.heard(S)
  c.front(60 * S)
  assert.equal(c.spare(60 * S + SPARE_WAIT - 1), false)
  assert.equal(c.spare(60 * S + SPARE_WAIT), true)
  c.spared()
  assert.equal(c.spare(65 * S), false)
  assert.equal(c.due(), 60 * S + PONG_WAIT)
  c.spareFailed(62 * S) // no network yet, say
  assert.equal(c.spare(62 * S + SPARE_WAIT), true)
  assert.equal(c.dead(60 * S + PONG_WAIT), true)
})

check('a line that is only slow: the next time, the second socket waits longer', () => {
  const c = sockCheck()
  c.made(0)
  c.heard(S)
  c.front(60 * S)
  c.spared()
  c.heard(61.5 * S)
  c.front(100 * S)
  assert.equal(c.spare(102.9 * S), false)
  assert.equal(c.spare(103 * S), true) // twice as long as the answer took
  c.heard(100 * S + 100)
  c.front(200 * S)
  assert.equal(c.due(), 200 * S + SPARE_WAIT) // fast again
})

// ---------------------------------------------------------------- the page's connection

const init = (title) => ({ t: 'init', projects: [{ id: 'p1', name: 'app' }], sessions: [{ id: 's1', projectId: 'p1', title, status: 'idle' }] })
const title = () => store.sessions.value[0]?.title
const socks = () => Socket.all
const live = () => Socket.all.filter((s) => s.readyState !== 3)
const kinds = (s) => s.sent.map((m) => m.t)
/** The phone puts Collie away, and brings it back. */
const away = () => {
  document.hidden = true
  heard.visibilitychange.forEach((fn) => fn())
  mock.timers.tick(60 * S)
  document.hidden = false
  heard.visibilitychange.forEach((fn) => fn())
}
/** A page with a socket that works, showing a session. */
const page = (name, fn) =>
  check(name, async () => {
    Socket.all = []
    store.disconnect()
    mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1e12 })
    try {
      store.authed.value = true
      store.subscribe(null)
      store.connect()
      socks()[0].say(init('first'))
      store.subscribe('s1')
      socks()[0].say({ t: 'snap', sid: 's1', items: [], start: 0 })
      // (Answered at once: the line is a fast one, whatever the page before found.)
      away()
      socks()[0].say({ t: 'pong' })
      socks()[0].sent = []
      await fn()
    } finally {
      mock.timers.reset()
    }
  })

page('brought back, the socket answers: no second one', () => {
  away()
  assert.ok(kinds(socks()[0]).includes('ping'))
  mock.timers.tick(200)
  socks()[0].say({ t: 'pong' })
  mock.timers.tick(60 * S)
  assert.equal(socks().length, 1)
})

page('brought back, the socket is dead: the page goes on with a second one, within the time a connection takes', () => {
  away()
  mock.timers.tick(SPARE_WAIT)
  assert.equal(socks().length, 2)
  const [old, sock] = socks()
  assert.equal(store.conn.value, 'online') // (nothing flashes meanwhile)
  assert.deepEqual(sock.sent, [])
  mock.timers.tick(300)
  sock.say(init('second'))
  assert.equal(title(), 'second')
  assert.deepEqual(live(), [sock], 'the old one is closed')
  assert.equal(kinds(sock).filter((k) => k === 'sub').length, 1, 'the session it shows comes again, once')
  assert.ok(kinds(sock).includes('vis'), 'and the server hears what it shows')
  // What the old one still brings counts for nothing.
  old.say({ t: 'session', session: { id: 's1', projectId: 'p1', title: 'late', status: 'idle' } })
  old.drop()
  assert.equal(title(), 'second')
  mock.timers.tick(600 * S)
  assert.equal(socks().length, 2, 'and no more are made')
  // Its first message was heard like any other: the next ping is timed anew.
  away()
  mock.timers.tick(SPARE_WAIT - 1)
  assert.equal(socks().length, 2)
  sock.say({ t: 'pong' })
  mock.timers.tick(60 * S)
  assert.deepEqual(live(), [sock])
  assert.equal(store.conn.value, 'online')
})

page('brought back, the socket is only slow: it stays, and the second one goes unused', () => {
  away()
  mock.timers.tick(SPARE_WAIT + 500)
  const [old, sock] = socks()
  old.say({ t: 'pong' })
  assert.deepEqual(live(), [old])
  sock.say(init('second')) // on its way as it was closed
  assert.equal(title(), 'first')
  assert.deepEqual(sock.sent, [], 'it never says that the page is open')
  old.say({ t: 'session', session: { id: 's1', projectId: 'p1', title: 'news', status: 'idle' } })
  assert.equal(title(), 'news')
  // The same again and again: the page has learned how slow the line is.
  for (let i = 0; i < 5; i++) {
    away()
    mock.timers.tick(SPARE_WAIT + 500)
    old.say({ t: 'pong' })
  }
  mock.timers.tick(60 * S)
  assert.equal(socks().length, 2)
  assert.deepEqual(live(), [old])
})

page('neither has answered in time: the page waits for the second one, not a third', () => {
  away()
  mock.timers.tick(PONG_WAIT)
  const [old, sock] = socks()
  assert.equal(socks().length, 2)
  assert.deepEqual(live(), [sock])
  assert.equal(store.conn.value, 'connecting')
  mock.timers.tick(3 * S) // (a big init on a slow line)
  sock.say(init('second'))
  assert.equal(title(), 'second')
  assert.equal(store.conn.value, 'online')
  old.drop()
  mock.timers.tick(60 * S)
  assert.equal(socks().length, 2)
})

page('the first one closes while the second connects: the second it is', () => {
  away()
  mock.timers.tick(SPARE_WAIT)
  socks()[0].drop()
  mock.timers.tick(5 * S)
  assert.equal(socks().length, 2)
  socks()[1].say(init('second'))
  assert.equal(title(), 'second')
})

page('no network yet as the second one is made: another, until one connects', () => {
  away()
  mock.timers.tick(SPARE_WAIT)
  socks()[1].drop()
  mock.timers.tick(SPARE_WAIT)
  assert.equal(socks().length, 3)
  socks()[2].say(init('third'))
  assert.equal(title(), 'third')
  assert.deepEqual(live(), [socks()[2]])
})

page('signed out meanwhile: neither stays', () => {
  away()
  mock.timers.tick(SPARE_WAIT)
  store.disconnect()
  mock.timers.tick(60 * S)
  assert.equal(socks().length, 2)
  assert.deepEqual(live(), [])
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    failed++
    console.error(`✗ ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
if (failed) {
  console.error(`${failed} of ${cases.length} socket checks failed`)
  process.exit(1)
}
console.log(`socket-check: ${cases.length} cases ok`)
process.exit(0)
