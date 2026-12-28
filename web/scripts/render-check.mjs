// Counts what the chat draws again while the agent writes: the message being
// written and what shows it, not every row of a long conversation, which kept
// phones busy for as long as an agent was at work. And checks that what does
// change (a sub-agent's items, its open requests, reactions, comments, what a
// reply is written with) still shows while other text streams in. The same
// when the state and the conversation come again after a lost connection. And
// that a conversation, and earlier messages, are drawn some rows at a time,
// but all of them in the end, also when one goes to a message not drawn yet.
// In Node, with the web UI's own connection fed by a stand-in for the socket,
// and with the little of a page that Preact and the timeline ask for.
//   node scripts/render-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'

// ---------------------------------------------------------------- the page

/** How many changes there were to what the page has. */
let changes = 0
class Node {
  childNodes = []
  parentNode = null
  get firstChild() { return this.childNodes[0] ?? null }
  get nextSibling() { return this.parentNode?.childNodes[this.parentNode.childNodes.indexOf(this) + 1] ?? null }
  get isConnected() { return this === document.body || !!this.parentNode?.isConnected }
  insertBefore(n, at) {
    if (n.nodeType === 11) return [...n.childNodes].forEach((c) => this.insertBefore(c, at)), n
    n.remove()
    changes++
    this.childNodes.splice(at ? this.childNodes.indexOf(at) : this.childNodes.length, 0, n)
    n.parentNode = this
    return n
  }
  appendChild(n) { return this.insertBefore(n, null) }
  append(...l) { l.forEach((n) => this.insertBefore(n, null)) }
  removeChild(n) { return n.remove(), n }
  remove() {
    const l = this.parentNode?.childNodes
    if (l) l.splice(l.indexOf(this), 1), changes++
    this.parentNode = null
  }
  contains(n) { return !!n && (n === this || this.contains(n.parentNode)) }
}
class Text extends Node {
  nodeType = 3
  #data
  constructor(data) { super(), (this.data = data) }
  get data() { return this.#data }
  set data(v) { (this.#data = v), changes++ }
  get textContent() { return String(this.data) }
}
class Element extends Node {
  nodeType = 1
  namespaceURI = 'http://www.w3.org/1999/xhtml'
  attrs = new Map()
  classes = []
  on = {}
  style = { setProperty() {}, removeProperty() {} }
  scrollTop = 0
  scrollHeight = 0
  clientHeight = 0
  constructor(name) { super(), (this.localName = name) }
  get ownerDocument() { return document }
  get dataset() { return Object.fromEntries([...this.attrs].flatMap(([k, v]) => (k.startsWith('data-') ? [[k.slice(5), v]] : []))) }
  get children() { return this.childNodes.filter((n) => n.nodeType === 1) }
  get lastElementChild() { return this.children.at(-1) ?? null }
  get previousElementSibling() { const l = this.parentNode?.children ?? []; return l[l.indexOf(this) - 1] ?? null }
  get classList() { return { toggle() {}, add() {}, remove() {} } }
  setAttribute(k, v) { this.attrs.set(k, String(v)), k === 'class' && (this.classes = String(v).split(' '), changes++) }
  getAttribute(k) { return this.attrs.get(k) ?? null }
  removeAttribute(k) { this.attrs.delete(k), k === 'class' && (this.classes = []) }
  addEventListener(type, fn) { this.on[type.toLowerCase()] = fn }
  removeEventListener(type) { delete this.on[type.toLowerCase()] }
  /** An event that goes up from here. */
  dispatch(type) {
    const e = { type, target: this, preventDefault() {}, stopPropagation() { this.stopped = true } }
    for (let n = this; n && !e.stopped; n = n.parentNode) n.on?.[type]?.call(n, Object.assign(e, { currentTarget: n }))
  }
  set innerHTML(html) { this.childNodes.splice(0).forEach((n) => (n.parentNode = null)), html && this.appendChild(new Text(html)) }
  get textContent() { return this.childNodes.map((n) => n.textContent).join('') }
  getBoundingClientRect() { return { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0 } }
  matches(sel) { return this.classes.includes(sel.slice(1)) }
  closest(sel) { return this.matches(sel) ? this : (this.parentNode?.closest?.(sel) ?? null) }
  all(test, out = []) {
    for (const c of this.children) test(c) && out.push(c), c.all(test, out)
    return out
  }
  querySelectorAll(sel) { return this.all((el) => el.matches(sel)) }
  querySelector() { return null }
}

class Fragment extends Element {
  nodeType = 11
}

const noop = () => {}
const page = { hidden: false, hasFocus: () => true, body: new Element('body'), documentElement: new Element('html'), activeElement: null, querySelectorAll: () => [], querySelector: () => null, addEventListener: noop, removeEventListener: noop, createElement: (n) => new Element(n), createElementNS: (_, n) => new Element(n), createTextNode: (s) => new Text(s), createDocumentFragment: () => new Fragment('') }
/** What waits for the next frame. */
let frame = []
/** Who hears of an element's new height. */
const resized = new Map()
const nextFrame = async () => {
  for (const fn of frame.splice(0)) fn(0)
  await new Promise((r) => setTimeout(r)) // (Preact draws in a microtask)
}
class Socket {
  static OPEN = 1
  static CONNECTING = 0
  readyState = 1
  sent = []
  constructor() { Socket.last = this }
  send(s) { this.sent.push(JSON.parse(s)) }
  close() {}
}
Object.assign(globalThis, {
  document: page,
  window: globalThis,
  Element,
  HTMLElement: Element,
  WebSocket: Socket,
  location: { protocol: 'http:', host: 'collie.example.com', hash: '#/s/s1', search: '', pathname: '/' },
  history: { state: null, pushState: noop, replaceState: noop },
  localStorage: { getItem: () => null, setItem: noop, removeItem: noop },
  sessionStorage: { getItem: () => null, setItem: noop, removeItem: noop },
  matchMedia: () => ({ matches: false, addEventListener: noop }),
  getComputedStyle: () => ({ getPropertyValue: () => '' }),
  getSelection: () => null,
  addEventListener: noop,
  removeEventListener: noop,
  // (As in Safari before 27: what is on screen stays where it is by the page's own doing.)
  CSS: { supports: (x) => x !== 'overflow-anchor', escape: (s) => s },
  ResizeObserver: class { constructor(fn) { this.fn = fn } observe(el) { resized.set(el, this.fn) } disconnect() { resized.forEach((fn, el) => fn === this.fn && resized.delete(el)) } },
  IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
  requestAnimationFrame: (fn) => frame.push(fn),
  cancelAnimationFrame: noop,
})
// (The store's clock would keep this from ending.)
const every = globalThis.setInterval
globalThis.setInterval = (...a) => every(...a).unref()

const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { Timeline } = await vite.ssrLoadModule('/src/components/Timeline.tsx')
const { h, render, options } = await import('preact')

/** How often each component was drawn since the last look. */
let drawn = {}
/** The page's clock: only drawing a row takes time here, so long (ms). */
let clock = 10000
let takes = 2
performance.now = () => clock
const was = options.__r
assert.ok('__r' in options, 'Preact tells when it draws a component')
options.__r = (vnode) => {
  const name = vnode.type.displayName || vnode.type.name
  drawn[name] = (drawn[name] || 0) + 1
  if (name === 'Row') clock += takes
  was?.(vnode)
}
const count = () => {
  const d = drawn
  drawn = {}
  return d
}

// ---------------------------------------------------------------- the conversation

const at = { ts: 1700000000000, done: true }
const text = (id, more) => ({ ...at, id, kind: 'text', text: `Reply ${id}`, ...more })
const tool = (id, more) => ({ ...at, id, kind: 'tool', tool: { name: 'Bash', status: 'ok', input: { command: 'ls ' + id }, output: 'x' }, ...more })
const agent = (id, more) => ({ ...at, id, kind: 'tool', done: false, tool: { name: 'Agent', status: 'running', input: { description: 'Agent ' + id, prompt: 'Look' } }, ...more })
const ask = (id, parent, state) => ({ ...at, id, kind: 'approval', parent, ask: { tool: 'Bash', title: 'Run it', input: { command: 'make' }, state } })
const session = { id: 's1', projectId: 'p1', title: 'Demo', agent: 'claude', owner: 'u1', cwd: '/srv/app', status: 'running', shared: true, createdAt: 1, updatedAt: 1 }
const items = [{ ...at, id: 'u1', kind: 'user', text: 'Go' }, agent('a1'), tool('a1-1', { parent: 'a1' }), agent('a2', { parent: 'a1' }), text('a2-1', { parent: 'a2', done: false }), ...Array.from({ length: 290 }, (_, i) => (i % 3 ? tool('t' + i) : text('m' + i))), text('last', { done: false })]
const ROWS = items.filter((it) => !it.parent).length

store.authed.value = true
store.connect()
const socket = Socket.last
const say = (m) => socket.onmessage({ data: JSON.stringify(m) })
const copy = (x) => JSON.parse(JSON.stringify(x))
const init = { t: 'init', me: { id: 'u1', name: 'Alice' }, users: [{ id: 'u1', name: 'Alice' }, { id: 'u2', name: 'Bob' }], groups: [{ id: 'g1', name: 'Team', members: { u1: {}, u2: {} } }], projects: [{ id: 'p1', name: 'app', path: '/srv/app', runtime: 'host', ownerGroup: 'g1' }], sessions: [session] }
say(copy(init))
const now = () => store.timeline('s1').items.value
store.subscribe('s1')
say({ t: 'snap', sid: 's1', items, start: 0 })
/** As the page has it: drawn anew whenever the session changes. */
const Page = () => h(Timeline, { session: store.sessionById.value.get('s1') })
render(h(Page), page.body)
const row = (id) => page.body.all((el) => el.dataset.item === id)[0]
const rows = () => page.body.querySelectorAll('.it').length
/** Frames until n rows are there: how many more each brought. */
const pieces = async (n) => {
  const out = []
  for (let was = rows(), i = 0; was < n && i < 200; i++) {
    await nextFrame()
    if (rows() !== was) out.push(rows() - was)
    was = rows()
  }
  return out
}
const opened = await pieces(ROWS)
await nextFrame()
const delta = (id, d) => say({ t: 'delta', sid: 's1', id, f: 'text', d })

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('a row of the list has the button a swipe uncovers once it is swiped, not before', async () => {
  const { Archivable } = await vite.ssrLoadModule('/src/components/Archive.tsx')
  const list = page.createElement('div')
  render(h(Archivable, { s: session }, h('a', { class: 'srow' }, 'Demo')), list)
  const under = () => list.querySelectorAll('.sw-under').length
  const finger = (type, x) => {
    const el = list.querySelectorAll('.sw-top')[0]
    el.on[type].call(el, { type, target: el, currentTarget: el, pointerType: 'touch', isPrimary: true, pointerId: 1, clientX: x, clientY: 10 })
  }
  assert.equal(under(), 0)
  globalThis.innerWidth = list.children[0].offsetWidth = 390
  finger('pointerdown', 200)
  finger('pointermove', 180)
  await nextFrame()
  assert.equal(under(), 1)
  assert.ok(list.children[0].classes.includes('swiped'), 'uncovered from the first pixel')
  finger('pointermove', 198)
  finger('pointerup', 198)
  await nextFrame()
  assert.equal(under(), 1, 'it stays while the row slides back over it')
})

check('dates in a long list: the same as ever, without a new formatter for each', async () => {
  const { ago, clockTime, until } = await vite.ssrLoadModule('/src/util.ts')
  const { lang } = await vite.ssrLoadModule('/src/i18n.ts')
  const [real, mine] = [Intl.DateTimeFormat, lang.value]
  let made = 0
  const plain = ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString'].map((k) => [k, Date.prototype[k]])
  const day = 86_400_000
  for (const l of ['en', 'ja']) {
    lang.value = l
    const loc = l === 'ja' ? 'ja-JP' : undefined
    const past = Array.from({ length: 200 }, (_, i) => Date.now() - (8 + i * 3.1) * day)
    const want = past.map((ms) => {
      const d = new Date(ms)
      const date = (x) => new Date(x).toLocaleDateString(loc, { month: 'short', day: 'numeric' })
      return [date(ms), date(ms + 1300 * day), `${d.toLocaleDateString(loc, { month: 'numeric', day: 'numeric' })} ${d.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' })}`]
    })
    Intl.DateTimeFormat = function (...a) { return made++, new real(...a) }
    for (const [k, f] of plain) Date.prototype[k] = function (...a) { return made++, f.apply(this, a) }
    const got = past.map((ms) => [ago(ms), until(ms + 1300 * day), clockTime(ms)])
    Intl.DateTimeFormat = real
    for (const [k, f] of plain) Date.prototype[k] = f
    assert.deepEqual(got, want)
  }
  lang.value = mine
  // Without a time, as from an old server: what the browser says of such a date, and the list still shows.
  for (const none of [undefined, NaN, null, 'soon', -9e15]) {
    const d = new Date(none)
    const date = d.toLocaleDateString('en', { month: 'short', day: 'numeric' })
    assert.equal(ago(none), date, String(none))
    assert.equal(clockTime(none), `${d.toLocaleDateString('en', { month: 'numeric', day: 'numeric' })} ${d.toLocaleTimeString('en', { hour: '2-digit', minute: '2-digit' })}`)
  }
  assert.ok(made <= 12, `${made} made for 1,200 dates`)
})

check('opened, every row is drawn once', () => {
  const n = count()
  assert.equal(n.Row, ROWS)
  assert.equal(rows(), ROWS)
})

check('… some rows at a time: as many as take 40 ms', () => {
  assert.deepEqual(opened.slice(0, 3), [30, 20, 20])
  assert.ok(opened.slice(3).every((n) => n <= 20), `rows at a time: ${opened}`)
})

check('text streams in: only its own row is drawn again', async () => {
  for (let i = 0; i < 20; i++) {
    delta('last', ` word${i}`)
    await nextFrame()
  }
  assert.match(row('last').textContent, /Reply last word0 .*word19/)
  const n = count()
  assert.equal(n.Timeline, 20)
  assert.equal(n.Row, 20)
  assert.equal(n.Markdown, 20)
  assert.equal(n.ToolCall, undefined, 'no tool call')
  assert.equal(n.ReplyButton, undefined, 'no button of another row')
})

check('several words in a frame are drawn once', async () => {
  for (let i = 0; i < 10; i++) delta('last', ' more')
  await nextFrame()
  const n = count()
  assert.equal(n.Timeline, 1)
  assert.equal(n.Row, 1)
})

check('a new tool call: only its row', async () => {
  say({ t: 'item', sid: 's1', item: { ...tool('new'), done: false, tool: { name: 'Bash', status: 'running', input: { command: 'ls new' } } } })
  await nextFrame()
  let n = count()
  assert.deepEqual([n.Row, n.ToolCall], [1, 1])
  say({ t: 'item', sid: 's1', item: tool('new') })
  await nextFrame()
  n = count()
  assert.deepEqual([n.Row, n.ToolCall], [1, 1])
})

check('a sub-agent’s items: only the card they are in, folded', async () => {
  delta('a2-1', ' and on')
  await nextFrame()
  let n = count()
  assert.equal(n.Row, undefined)
  assert.ok((n.ToolCall || 0) <= 1)
  say({ t: 'item', sid: 's1', item: tool('a1-2', { parent: 'a1' }) })
  await nextFrame()
  n = count()
  assert.equal(n.ToolCall, 1)
  assert.equal(row('a1').querySelectorAll('.count')[0].textContent, '3')
})

check('… and unfolded, at any depth', async () => {
  row('a1').querySelectorAll('.row-btn')[0].dispatch('click')
  await nextFrame()
  const inner = row('a1').querySelectorAll('.kids')[0].querySelectorAll('.row-btn').find((el) => /Agent a2/.test(el.textContent))
  inner.dispatch('click')
  await nextFrame()
  assert.match(row('a1').textContent, /Reply a2-1 and on/)
  count()
  delta('a2-1', ' further')
  await nextFrame()
  assert.match(row('a1').textContent, /Reply a2-1 and on further/)
  const n = count()
  assert.equal(n.ToolCall, 1, 'the inner card, not the one around it')
  assert.equal(n.Markdown, 1)
  assert.equal(n.Row, undefined)
  // While the agent itself writes, too.
  delta('last', ' x')
  delta('a2-1', ' still')
  await nextFrame()
  assert.match(row('a1').textContent, /further still/)
})

check('a sub-agent asks, and gets its answer: its cards say so', async () => {
  count()
  const waits = () => row('a1').querySelectorAll('.asking').length
  say({ t: 'item', sid: 's1', item: ask('q1', 'a2', 'pending') })
  await nextFrame()
  assert.equal(waits(), 2, 'on its card and the one around it')
  assert.equal(row('q1').matches('.open-ask'), true)
  const n = count()
  assert.equal(n.ToolCall, 2)
  delta('last', ' y')
  await nextFrame()
  assert.equal(waits(), 2)
  assert.equal(count().ToolCall, undefined)
  say({ t: 'item', sid: 's1', item: ask('q1', 'a2', 'answered') })
  await nextFrame()
  assert.equal(waits(), 0)
  assert.equal(row('q1'), undefined, 'back in its sub-agent')
})

check('reactions and comments show while text streams in: only on their rows', async () => {
  count()
  say({ t: 'reaction', sid: 's1', item: 'm0', reactions: [{ emoji: '👍', by: ['u2'] }] })
  delta('last', ' z')
  await nextFrame()
  assert.match(row('m0').textContent, /👍/)
  assert.equal(count().Row, 2)
  say({ t: 'thread', sid: 's1', thread: { id: 'c1', anchor: { item: 'm3' }, comments: [{ id: 'c1a', by: 'u2', ts: at.ts, text: 'Why this?' }] } })
  delta('last', ' z')
  await nextFrame()
  assert.match(row('m3').textContent, /Why this\?/)
  assert.equal(count().Row, 2)
})

check('the session changes: rows of tool calls stay as they are', async () => {
  count()
  say({ t: 'session', session: { ...session, preview: 'x', updatedAt: 2 } })
  await nextFrame()
  const n = count()
  assert.ok(n.Row < ROWS / 2, `${n.Row} rows`)
  assert.equal(n.ToolCall, undefined)
  assert.equal(n.Markdown, undefined)
})

check('a turn that ends: its reply gets its buttons', async () => {
  const buttons = () => row('last').querySelectorAll('.cmt-btn').length
  assert.equal(buttons(), 0)
  say({ t: 'item', sid: 's1', item: text('last', { text: 'All done.' }) })
  await nextFrame()
  assert.ok(buttons() > 0)
  assert.match(row('last').textContent, /All done\./)
})

const state = (more) => ({ ...init, sessions: [store.sessionById.value.get('s1')], ...more })
const snap = (items) => ({ t: 'snap', sid: 's1', items, start: 0 })

check('the connection was lost, and nothing happened meanwhile: nothing is drawn', async () => {
  await nextFrame()
  count()
  say(copy(state()))
  say(copy(snap(now())))
  await nextFrame()
  assert.deepEqual(count(), {})
})

check('… and something did: only that', async () => {
  say(copy(state({ issues: [{ id: 'i1', projectId: 'p1', title: 'Another' }] })))
  say(copy(snap(now().map((it) => (it.id === 'm3' ? { ...it, text: 'Reply m3, corrected' } : it)))))
  await nextFrame()
  assert.match(row('m3').textContent, /Reply m3, corrected/)
  const n = count()
  assert.equal(n.Row, 1)
  assert.equal(n.Markdown, 1)
  assert.equal(n.ToolCall, undefined)
})

check('… and more was written: the new rows, at the end', async () => {
  say(copy(snap([...now(), text('late1'), tool('late2')])))
  await nextFrame()
  assert.match(page.body.textContent, /Reply late1/)
  assert.ok(row('late2'))
  assert.ok(count().Row <= 3)
})

// Another conversation, longer than what comes at first, and what the page asks for.
const long = [agent('b0', { done: true }), ...Array.from({ length: 599 }, (_, i) => (i % 3 ? tool('l' + i, i === 299 ? { parent: 'b0' } : {}) : text('l' + i)))]
const asked = []
globalThis.fetch = async (url) => {
  asked.push(url)
  const before = Number(new URL(url, 'http://collie.example.com').searchParams.get('before'))
  const start = Math.max(0, before - 300)
  return new Response(JSON.stringify({ items: long.slice(start, before), start }), { headers: { 'content-type': 'application/json' } })
}
const ids = () => page.body.querySelectorAll('.it').map((el) => el.dataset.item)

check('another conversation, and at once to a message further up that isn’t drawn yet', async () => {
  render(null, page.body)
  say({ t: 'session', session: { ...session, id: 's2', status: 'idle' } })
  store.subscribe('s2')
  say({ t: 'snap', sid: 's2', items: long.slice(300), start: 300 })
  const { jumpTo } = await vite.ssrLoadModule('/src/components/Comments.tsx')
  // (The page's own way to find an item is beyond this stand-in.)
  Element.prototype.querySelector = function (sel) {
    const id = /^\[data-item="(.*)"\]$/.exec(sel)?.[1]
    return (id && this.all((el) => el.dataset.item === id)[0]) || null
  }
  const went = []
  Element.prototype.scrollIntoView = function () { went.push(this.dataset.item) }
  render(h(Timeline, { session: store.sessionById.value.get('s2') }), page.body)
  jumpTo.value = { sid: 's2', item: 'l305', at: 1 }
  assert.equal(rows(), 30)
  await nextFrame()
  assert.ok(jumpTo.value && !row('l305'), 'it isn’t there yet')
  await pieces(300)
  for (let i = 0; i < 3; i++) await nextFrame()
  assert.equal(jumpTo.value, null)
  assert.deepEqual(went, ['l305'])
  assert.deepEqual(asked, [], 'without loading earlier messages')
  assert.deepEqual(ids(), long.slice(300).map((it) => it.id))
})

check('earlier messages: some rows at a time, none of those that are there', async () => {
  // (The first row goes into its sub-agent's card, which comes with them.)
  assert.equal(ids()[0], 'l299')
  count()
  takes = 0.5 // on a faster computer
  const button = () => page.body.querySelectorAll('.older')[0]
  button().dispatch('click')
  for (let i = 0; !asked.length && i < 20; i++) await nextFrame()
  assert.deepEqual(asked, ['/api/sessions/s2/items?before=300&limit=300'])
  // (At most twice as many as the time before.)
  assert.deepEqual((await pieces(599)).slice(-5), [20, 40, 80, 80, 80])
  await nextFrame()
  assert.equal(count().Row, 300)
  assert.equal(button(), undefined, 'nothing more to load')
  assert.deepEqual(ids(), long.filter((it) => !it.parent).map((it) => it.id))
})

check('after so long without a connection that none of it is left: as when it opens', async () => {
  takes = 2
  say({ t: 'snap', sid: 's2', items: Array.from({ length: 300 }, (_, i) => text('n' + i)), start: 2000 })
  await nextFrame()
  assert.equal(rows(), 30)
  await pieces(300)
  assert.equal(ids()[0], 'n0')
})

/** The timeline in a screen of 400 px, its rows 20 high, and 30 more for each
 *  time one gets longer. keeps: the browser keeps what is on screen in place
 *  itself, as rows above go or come (all do, but Safari before 27). */
const onScreen = (keeps) => {
  const el = page.body.querySelectorAll('.timeline')[0]
  // (Laid out again only when something has changed: the page asks often.)
  let laid = { by: -1 }
  const layout = () => {
    if (laid.by === changes) return laid
    const rows = page.body.querySelectorAll('.timeline-inner')[0].children.filter((x) => x.matches('.it'))
    const places = new Map()
    let total = 0
    for (const it of rows) {
      const height = 20 + 30 * it.textContent.split('More.').length - 30
      places.set(it, { top: total, height })
      total += height
    }
    return (laid = { by: changes, rows, places, total })
  }
  const top = () => layout().rows
  const total = () => layout().total
  const topOf = (it) => layout().places.get(it).top
  let [y, told, was, anchor, at] = [0, 0, 0, null, 0]
  // (As soon as anybody asks.)
  const place = () => {
    if (keeps && anchor?.isConnected) y += topOf(anchor) - at
    // With less in it than was scrolled, the browser moves it, too.
    y = Math.max(0, Math.min(y, total() - 400))
    anchor = top().find((it) => topOf(it) + layout().places.get(it).height > y) ?? null
    at = anchor && topOf(anchor)
    return y
  }
  const scrollTo = (v) => (place(), (y = v), (anchor = null), place())
  Object.defineProperties(el, { clientHeight: { get: () => 400 }, scrollHeight: { get: () => (place(), total()) }, scrollTop: { get: place, set: scrollTo } })
  const real = Element.prototype.getBoundingClientRect
  Element.prototype.getBoundingClientRect = function () {
    const it = this.closest('.it')
    if (!it) return real.call(this)
    const { top, height } = layout().places.get(it)
    const at = top - place()
    return { top: at, bottom: at + height, left: 0, right: 0, width: 0, height }
  }
  return {
    el, top, total, scrollTo,
    /** A frame as a browser has it: what scrolled, what waits for it, whose height is another. */
    frame: async () => {
      await new Promise((r) => setTimeout(r)) // (what the server sent is drawn before it)
      if (place() !== told) (told = y), el.dispatch('scroll')
      await nextFrame()
      if (total() !== was) (was = total()), resized.forEach((fn) => fn())
    },
    done: () => (Element.prototype.getBoundingClientRect = real),
  }
}

check('scrolled up a bit while the rows above come in, and the server changes some of them: what is on screen stays', async () => {
  render(null, page.body)
  const say3 = (items, start) => say({ t: 'snap', sid: 's3', items: copy(items), start })
  const more = (n) => ({ text: 'Again. ' + 'More. '.repeat(n) })
  const all = Array.from({ length: 360 }, (_, i) => (i === 200 ? agent('n200', { done: true }) : text('n' + i, i < 60 ? more(4) : {})))
  say({ t: 'session', session: { ...session, id: 's3', status: 'idle' } })
  store.subscribe('s3')
  say3(all.slice(0, 300), 0)
  render(h(Timeline, { session: store.sessionById.value.get('s3') }), page.body)
  const { el, top, total, scrollTo, frame: browser, done } = onScreen(false)
  await browser()
  scrollTo(el.scrollTop - 150)
  await browser()
  clock += 200
  await new Promise((r) => setTimeout(r, 200)) // (at rest, by its own timer)
  const first = top().findIndex((it) => it.getBoundingClientRect().bottom > 0)
  const above = top()[first - 3].dataset.item
  const seen = top().slice(first, first + 2)
  const at = seen.map((it) => it.getBoundingClientRect().top)
  /** By how much what is on screen has moved, after each frame. */
  let moved = []
  const look = async (l = seen) => (await browser(), moved.push(...l.map((it) => Math.round(it.getBoundingClientRect().top - at[seen.indexOf(it)]))))
  const longer = (n) => say({ t: 'item', sid: 's3', item: text(above, more(n)) })
  // As when one opens it again: 30 messages later.
  const anew = (from) => (store.subscribe(null), store.subscribe('s3'), say3(all.slice(from, from + 300), from))
  const all3 = () => top().length === store.timeline('s3').items.value.length
  for (let n = 0; n < 200 && (!all3() || n < 40); n++) {
    if (n === 7) anew(30)
    else if (n % 2) longer(1 + (n >> 1))
    await look()
  }
  assert.ok(seen.every((it) => it.isConnected) && all3(), 'all rows are there')
  assert.deepEqual(moved.filter((x) => x), [], 'while the rows come in')
  // Scrolled a bit further just now, which the page hasn't been told yet: by that much, and no more.
  moved = []
  const further = async (act, by = 3) => {
    scrollTo(el.scrollTop - by)
    act()
    await new Promise((r) => setTimeout(r)) // (drawn, before the next frame)
    moved.push(Math.round(seen[0].getBoundingClientRect().top - at[0]))
    await look([seen[0]])
  }
  await further(() => resized.forEach((fn) => fn()))
  // (The last time, more goes above it than there is below.)
  for (const [n, by] of [[40], [45], [42], [10, 400]]) await further(() => ((all[all.findIndex((it) => it.id === above)] = text(above, more(n))), anew(30)), by)
  scrollTo(el.scrollTop + 412)
  await look()
  assert.deepEqual(moved, [3, 3, 6, 6, 9, 9, 12, 12, 412, 412, 0, 0], 'scrolled meanwhile')
  clock += 200
  await new Promise((r) => setTimeout(r, 200)) // (at rest)
  // With less in it than before: the browser moves it, and says so.
  moved = []
  const was3 = total()
  anew(60)
  await look()
  await look()
  assert.ok(total() < was3 - 1000)
  assert.deepEqual(moved.filter((x) => x), [], 'less than there was')
  // The first row on screen goes into its sub-agent's card: the next one stays, whatever changes then.
  moved = []
  say({ t: 'item', sid: 's3', item: text(seen[0].dataset.item, { parent: 'n200' }) })
  await look([seen[1]])
  assert.ok(!seen[0].isConnected)
  for (const n of [30, 31, 32]) longer(n), await look([seen[1]])
  assert.deepEqual(moved.filter((x) => x), [], 'the first row goes')
  // Back at the end, which the page hasn't been told yet: it stays there.
  scrollTo(total() - 400)
  resized.forEach((fn) => fn())
  await browser()
  assert.equal(el.scrollTop, total() - 400, 'back at the end')
  done()
})

check('at its end, more comes there and rows above go: it follows, however the browser moves it meanwhile', async () => {
  for (const keeps of [true, false]) {
    render(null, page.body)
    const more = (i) => ({ text: 'Long. ' + 'More. '.repeat(i % 7) })
    const all = Array.from({ length: 500 }, (_, i) => text('e' + i, more(i)))
    // As when one opens it again, with what is there from the last time.
    const anew = (from) => (store.subscribe(null), store.subscribe('s4'), say({ t: 'snap', sid: 's4', items: copy(all.slice(from, from + 300)), start: from }))
    say({ t: 'session', session: { ...session, id: 's4', status: 'idle' } })
    store.subscribe('s4')
    anew(0)
    render(h(Timeline, { session: store.sessionById.value.get('s4') }), page.body)
    const { el, top, total, scrollTo, frame, done } = onScreen(keeps)
    for (let n = 0; n < 60; n++) await frame()
    assert.equal(top().length, 300)
    const toEnd = () => total() - 400 - el.scrollTop
    assert.equal(toEnd(), 0, 'opens at its end')
    // (More at the end than what goes above, by the heights, and less.)
    for (const from of [30, 34, 60, 63, 65]) {
      anew(from)
      await frame()
      assert.equal(toEnd(), 0, `from ${from}, ${keeps ? 'kept in place by the browser' : 'left where it was'}`)
    }
    // Scrolled up just now by a person, in the very same moment: left alone.
    scrollTo(el.scrollTop - 90)
    anew(100)
    await frame()
    assert.ok(toEnd() >= 90, 'not pulled back')
    done()
  }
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
console.log(`render-check: ${cases.length} cases ok`)
process.exit(0)
