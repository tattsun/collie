// The little of a page that Preact and the chat ask for, for the checks that
// draw it in Node (render-check, kept-check): a tree of elements without
// styles or sizes, a stand-in for the server's socket, and frames that come
// when the check says so. Import it before the page's own code.

/** How many changes there were to what the page has. */
export let changes = 0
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
export class Element extends Node {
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
  get classList() {
    const has = (c) => this.classes.includes(c)
    const add = (c) => has(c) || this.setAttribute('class', [...this.classes, c].join(' ').trim())
    const remove = (c) => this.setAttribute('class', this.classes.filter((x) => x !== c).join(' '))
    return { contains: has, add, remove, toggle: (c, on = !has(c)) => (on ? add(c) : remove(c)) }
  }
  setAttribute(k, v) { this.attrs.set(k, String(v)), k === 'class' && (this.classes = String(v).split(' '), changes++) }
  getAttribute(k) { return this.attrs.get(k) ?? null }
  removeAttribute(k) { this.attrs.delete(k), k === 'class' && (this.classes = []) }
  toggleAttribute(k, on) { on ? this.setAttribute(k, '') : this.removeAttribute(k) }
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
  scrollIntoView() {}
  focus() {}
}

class Fragment extends Element {
  nodeType = 11
}

const noop = () => {}
export const page = { hidden: false, hasFocus: () => true, body: new Element('body'), documentElement: new Element('html'), activeElement: null, querySelectorAll: () => [], querySelector: () => null, addEventListener: noop, removeEventListener: noop, createElement: (n) => new Element(n), createElementNS: (_, n) => new Element(n), createTextNode: (s) => new Text(s), createDocumentFragment: () => new Fragment('') }
/** What waits for the next frame. */
let frame = []
/** Who hears of an element's new height. */
export const resized = new Map()
export const nextFrame = async () => {
  for (const fn of frame.splice(0)) fn(0)
  await new Promise((r) => setTimeout(r)) // (Preact draws in a microtask)
}
export class Socket {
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
  ResizeObserver: class { constructor(fn) { this.fn = fn } observe(el) { resized.set(el, this.fn) } unobserve(el) { resized.delete(el) } disconnect() { resized.forEach((fn, el) => fn === this.fn && resized.delete(el)) } },
  MutationObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
  requestAnimationFrame: (fn) => frame.push(fn),
  cancelAnimationFrame: noop,
})

// (The store's clock would keep this from ending.)
const every = globalThis.setInterval
globalThis.setInterval = (...a) => every(...a).unref()
