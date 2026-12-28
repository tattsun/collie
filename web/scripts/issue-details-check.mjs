// Checks what the page has of the issues (src/issueDetails.ts): the state
// brings them in brief, and what an issue's own page shows is there once it
// was opened, never of an older time than what else it shows without being
// asked for again. Then the same with the web UI's own connection, fed by a
// stand-in for the socket and the server's answers: when an issue's page asks,
// and what it shows meanwhile.
//   node scripts/issue-details-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'
import { hasDetails, newer, withDetails } from '../src/issueDetails.ts'
import { keep } from '../src/keep.ts'

const cases = []
const check = (name, fn) => cases.push([name, fn])
const copy = (x) => JSON.parse(JSON.stringify(x))

const whole = (id, updatedAt, more) => ({ id, title: `Issue ${id}`, status: 'todo', updatedAt, description: `About ${id} at ${updatedAt}.`, events: [{ at: updatedAt, kind: 'created' }], ...more })
const brief = (x) => {
  const { description, events, ...rest } = copy(x)
  return { ...rest, brief: true }
}
/** What the page has after a state came. */
const page = (l) => new Map(l.map((x) => [x.id, x]))
const comes = (was, now) => keep(was, withDetails(page(was), now))

check('a page starts with the issues in brief, their details to be asked for', () => {
  const now = comes([], [brief(whole('a', 1))])
  assert.deepEqual(now, [brief(whole('a', 1))])
  assert.equal(hasDetails(now[0]), false)
})

check('one the page has all of, unchanged: the very issue that was there', () => {
  const was = [whole('a', 1), brief(whole('b', 2))]
  assert.equal(comes(was, [brief(was[0]), copy(was[1])]), was)
})

check('one that changed while the connection was lost: what was there shows, and is asked for again', () => {
  const was = [whole('a', 1), whole('b', 1)]
  const now = comes(was, [brief(whole('a', 5, { status: 'done' })), brief(was[1])])
  assert.deepEqual(now[0], { ...whole('a', 1), status: 'done', updatedAt: 5, brief: true })
  assert.equal(hasDetails(now[0]), true)
  assert.equal(now[1], was[1], 'the other one is as it was')
  // And another state before the answer.
  assert.deepEqual(comes(now, [brief(whole('a', 5, { status: 'done' })), brief(was[1])]), now, 'still to be asked for')
})

check('what changes without counting as a change is taken from the state', () => {
  const was = [whole('a', 1, { key: 'API-1', epic: 'e1' })]
  const { epic, ...now } = brief(was[0])
  assert.deepEqual(comes(was, [{ ...now, key: 'WEB-1' }]), [{ id: 'a', title: 'Issue a', status: 'todo', updatedAt: 1, key: 'WEB-1', description: was[0].description, events: was[0].events }])
})

check('without a description, or without a history', () => {
  const bare = { ...whole('a', 1), description: undefined }
  delete bare.description
  assert.equal(comes([bare], [brief(bare)])[0], bare)
  const { events, ...untold } = whole('b', 1)
  assert.equal(comes([untold], [brief(untold)])[0], untold)
  assert.deepEqual(comes([untold], [brief({ ...untold, updatedAt: 2 })]), [{ ...untold, updatedAt: 2, brief: true }])
})

check('a server from before this sends all of them whole', () => {
  const was = [whole('a', 1), whole('b', 1)]
  const now = [whole('a', 2, { description: 'Written anew.' }), copy(was[1])]
  delete now[0].events
  assert.deepEqual(comes(was, copy(now)), now, 'nothing of what was there is put back')
  assert.ok(now.every(hasDetails))
})

check('one that is gone from the state is gone, with its details', () => {
  assert.deepEqual(comes([whole('a', 1)], []), [])
  // (Seen again later: asked for again.)
  assert.equal(hasDetails(comes([], [brief(whole('a', 1))])[0]), false)
})

check('an answer takes the place of what was there, unless a change came first', () => {
  const x = whole('a', 5)
  assert.equal(newer(brief(x), x), true)
  assert.equal(newer(brief(whole('a', 4)), x), true, 'it changed in between, and the answer has that')
  assert.equal(newer(brief(whole('a', 6)), x), false, 'a newer state came: asked for again')
  assert.equal(newer(whole('a', 6), x), false, 'the change itself came, whole')
  assert.equal(newer(whole('a', 5), x), false, 'the same')
  assert.equal(newer(undefined, x), false, 'it is gone, or no longer mine to see')
})

// ---------------------------------------------------------------- with the page's connection

class Socket {
  static OPEN = 1
  static CONNECTING = 0
  readyState = 1
  constructor(url) { (Socket.last = this), (this.url = url) }
  send() {}
  close() {}
  /** What the server sends. */
  says(m) { this.onmessage({ data: JSON.stringify(m) }) }
}
/** The questions the page asked that wait for their answers. */
let asked = []
const noop = () => {}
const el = { style: { setProperty: noop }, classList: { toggle: noop, add: noop, remove: noop }, dataset: {}, setAttribute: noop }
Object.assign(globalThis, {
  document: { hidden: false, hasFocus: () => true, body: el, documentElement: el, querySelector: () => null, querySelectorAll: () => [], addEventListener: noop },
  window: globalThis,
  WebSocket: Socket,
  location: { protocol: 'http:', host: 'collie.example.com', hash: '#/i/a', search: '', pathname: '/' },
  history: { state: null, pushState: noop, replaceState: noop },
  localStorage: { getItem: () => null, setItem: noop, removeItem: noop },
  sessionStorage: { getItem: () => null, setItem: noop, removeItem: noop },
  matchMedia: () => ({ matches: false, addEventListener: noop }),
  getComputedStyle: () => ({ getPropertyValue: () => '' }),
  addEventListener: noop,
  // (Effects run after the next frame.)
  requestAnimationFrame: (fn) => setTimeout(fn, 1),
  cancelAnimationFrame: clearTimeout,
  fetch: (url, o) => new Promise((yes, no) => asked.push({ url: `${o.method ?? 'GET'} ${url}`, says: (x, status = 200) => yes({ status, ok: status < 300, statusText: '', headers: new Map(), json: async () => copy(x) }), fails: () => no(new TypeError('Failed to fetch')) })),
})
// (The store's clock would keep this from ending.)
const every = globalThis.setInterval
globalThis.setInterval = (...a) => every(...a).unref()

const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { useDetails } = await vite.ssrLoadModule('/src/components/IssueView.tsx')
const { h, render } = await import('preact')

const settle = async () => { for (let i = 0; i < 4; i++) await new Promise((r) => setTimeout(r, 5)) }
const state = (...l) => ({ t: 'state', me: { id: 'u1', name: 'alice' }, issues: copy(l) })
/** What the issue's page shows: its description, and what it says of it. */
let shows
function Page({ id }) {
  const x = store.issueById.value.get(id)
  if (!x) return (shows = null)
  const d = useDetails(x)
  shows = { description: d.here ? x.description : undefined, events: d.here ? x.events?.length : undefined, note: d.note, rest: d.rest, status: x.status, again: d.again }
  return null
}
const root = { nodeType: 1, childNodes: [], firstChild: null, insertBefore: noop, removeChild: noop, contains: () => true }
/** An issue's page opened on a page that has just connected. */
const opened = async (id, ...l) => {
  asked = []
  render(null, root)
  store.applyState(state()) // (nothing of the case before)
  store.applyState(state(...l))
  store.connect()
  Socket.last.says({ ...state(...l), t: 'init' })
  render(h(Page, { id }), root)
  await settle()
}
const now = async (want) => {
  await settle()
  const { again, ...is } = shows
  assert.deepEqual(is, want)
}
const A = whole('a', 1), A2 = whole('a', 2, { status: 'done' })
const all = (x) => ({ description: x.description, events: 1, note: '', rest: true, status: x.status })
const nothing = (note) => ({ description: undefined, events: undefined, note, rest: note !== 'loading', status: 'todo' })

check('the page asks for the issues in brief, and for one as it is opened', async () => {
  await opened('a', brief(A), brief(whole('b', 1)))
  assert.ok(Socket.last.url.endsWith('/api/ws?issues=brief'), Socket.last.url)
  assert.deepEqual(asked.map((q) => q.url), ['GET /api/issues/a'])
  await now(nothing('loading'))
  asked[0].says(A)
  await now(all(A))
  assert.equal(asked.length, 1, 'once')
  // The whole state again (users or groups changed): it is all there still.
  Socket.last.says(state(brief(A), brief(whole('b', 1))))
  await now(all(A))
  assert.equal(asked.length, 1, 'and not again')
})

check('a server from before this: nothing to ask for', async () => {
  await opened('a', A)
  await now(all(A))
  assert.equal(asked.length, 0)
})

check('it changes before the answer comes: the change stays', async () => {
  await opened('a', brief(A))
  Socket.last.says({ t: 'issue', issue: A2 })
  await now(all(A2))
  asked[0].says(A)
  await now(all(A2))
})

check('it is deleted before the answer comes: it stays away', async () => {
  await opened('a', brief(A))
  Socket.last.says({ t: 'issue_del', id: 'a' })
  asked[0].says(A)
  await settle()
  assert.equal(shows, null)
  assert.equal(store.issues.value.length, 0)
})

check('a newer state comes before the answer: asked for again', async () => {
  await opened('a', brief(A))
  Socket.last.says(state(brief(A2)))
  await settle()
  asked[0].says(A)
  await now({ ...nothing('loading'), status: 'done' })
  assert.equal(asked.length, 2)
  // And another, before an answer that never comes.
  const A3 = whole('a', 3)
  Socket.last.says(state(brief(A3)))
  await settle()
  asked[1].fails()
  await now(nothing('loading'))
  asked[2].says(A3)
  await now(all(A3))
})

check('it can’t be had: said, with what else there is, until it is tried again', async () => {
  await opened('a', brief(A))
  asked[0].fails()
  await now(nothing('failed'))
  assert.equal(asked.length, 1, 'not over and over')
  shows.again()
  await settle()
  assert.equal(asked.length, 2)
  // (The rest stays: a comment may be half written in it.)
  await now({ ...nothing('loading'), rest: true })
  asked[1].says({ error: 'bad gateway' }, 502)
  await now(nothing('failed'))
  shows.again()
  await settle()
  asked[2].says(A)
  await now(all(A))
})

check('the connection is lost: said, and it comes once it is back', async () => {
  await opened('b', brief(A), brief(whole('b', 1)))
  Socket.last.onclose({ code: 1006 })
  await now(nothing('lost'))
  asked[0].fails()
  await now(nothing('lost'))
  asked = []
  render(h(Page, { id: 'a' }), root) // (another one, opened now)
  await now(nothing('lost'))
  assert.equal(asked.length, 0, 'nothing is asked without a connection')
  render(h(Page, { id: 'b' }), root)
  store.connect()
  await now(nothing('lost')) // (not while it is still connecting)
  assert.equal(asked.length, 0)
  Socket.last.says({ ...state(brief(A), brief(whole('b', 1))), t: 'init' })
  await settle()
  assert.deepEqual(asked.map((q) => q.url), ['GET /api/issues/b'])
  asked[0].says(whole('b', 1))
  await now(all(whole('b', 1)))
})

check('it changed while the connection was lost: what was there shows until what is there now', async () => {
  await opened('a', brief(A))
  asked[0].says(A)
  await now(all(A))
  Socket.last.onclose({ code: 1006 })
  await now(all(A))
  store.connect()
  Socket.last.says({ ...state(brief(A2)), t: 'init' })
  await now({ ...all(A), status: 'done' })
  assert.equal(asked.length, 2)
  asked[1].fails()
  await now({ ...all(A), status: 'done', note: 'failed' })
  shows.again()
  await settle()
  asked[2].says(A2)
  await now(all(A2))
})

for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    console.error(`FAIL ${name}\n  ${String(e.stack).split('\n').slice(0, 24).join('\n  ')}`)
    process.exitCode = 1
  }
}
if (!process.exitCode) console.log(`issue-details-check: ${cases.length} cases ok`)
await vite.close()
process.exit()
