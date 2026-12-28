// Counts what the chat draws again while the agent writes: the message being
// written and what shows it, not every row of a long conversation, which kept
// phones busy for as long as an agent was at work. And checks that what does
// change (a sub-agent's items, its open requests, reactions, comments, what a
// reply is written with) still shows while other text streams in. The same
// when the state and the conversation come again after a lost connection.
// In Node, with the web UI's own connection fed by a stand-in for the socket,
// and with the little of a page that Preact and the timeline ask for.
//   node scripts/render-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'

// ---------------------------------------------------------------- the page

class Node {
  childNodes = []
  parentNode = null
  get firstChild() { return this.childNodes[0] ?? null }
  get nextSibling() { return this.parentNode?.childNodes[this.parentNode.childNodes.indexOf(this) + 1] ?? null }
  get isConnected() { return this === document.body || !!this.parentNode?.isConnected }
  insertBefore(n, at) {
    if (n.nodeType === 11) return [...n.childNodes].forEach((c) => this.insertBefore(c, at)), n
    n.remove()
    this.childNodes.splice(at ? this.childNodes.indexOf(at) : this.childNodes.length, 0, n)
    n.parentNode = this
    return n
  }
  appendChild(n) { return this.insertBefore(n, null) }
  append(...l) { l.forEach((n) => this.insertBefore(n, null)) }
  removeChild(n) { return n.remove(), n }
  remove() {
    const l = this.parentNode?.childNodes
    if (l) l.splice(l.indexOf(this), 1)
    this.parentNode = null
  }
  contains(n) { return !!n && (n === this || this.contains(n.parentNode)) }
}
class Text extends Node {
  nodeType = 3
  constructor(data) { super(), (this.data = data) }
  get textContent() { return String(this.data) }
}
class Element extends Node {
  nodeType = 1
  namespaceURI = 'http://www.w3.org/1999/xhtml'
  attrs = new Map()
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
  get classes() { return (this.attrs.get('class') || '').split(' ') }
  get classList() { return { toggle() {}, add() {}, remove() {} } }
  setAttribute(k, v) { this.attrs.set(k, String(v)) }
  getAttribute(k) { return this.attrs.get(k) ?? null }
  removeAttribute(k) { this.attrs.delete(k) }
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
  CSS: { supports: () => true, escape: (s) => s },
  ResizeObserver: class { observe() {} disconnect() {} },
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
const was = options.__r
assert.ok('__r' in options, 'Preact tells when it draws a component')
options.__r = (vnode) => {
  const name = vnode.type.displayName || vnode.type.name
  drawn[name] = (drawn[name] || 0) + 1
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
for (let i = 0; i < 3; i++) await nextFrame()
const row = (id) => page.body.all((el) => el.dataset.item === id)[0]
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
  assert.equal(page.body.querySelectorAll('.it').length, ROWS)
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
