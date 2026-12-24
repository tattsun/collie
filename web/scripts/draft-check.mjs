// Checks the text of the message box that isn't sent yet (src/draft.ts):
// nothing typed is lost when the box or the page goes away, and what was
// sent doesn't come back (Vite strips its types, as not every Node can).
//   node scripts/draft-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { pathToFileURL } from 'url'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/draft.ts')
const signals = pathToFileURL(path.resolve(import.meta.dirname, '../node_modules/@preact/signals/dist/signals.mjs')).href
const code = (await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })).code.replace(/(['"])@preact\/signals\1/, JSON.stringify(signals))

// A browser: what it keeps, and its pages, each loaded anew. Another page
// hears of a change, as from a browser.
const kept = new Map()
let pages = []
let full = false
let n = 0
globalThis.localStorage = {
  getItem: (k) => kept.get(k) ?? null,
  setItem(k, v) {
    if (full) throw new Error('QuotaExceededError')
    kept.set(k, v)
    tell(k, v)
  },
  removeItem(k) {
    kept.delete(k)
    tell(k, null)
  },
}
let writer
const tell = (key, newValue) => pages.filter((p) => p !== writer).forEach((p) => p.hear?.({ key, newValue }))
async function load() {
  const p = {}
  globalThis.addEventListener = (name, fn) => name === 'storage' && (p.hear = fn)
  const m = await import('data:text/javascript,' + encodeURIComponent(code + `\n// page ${++n}`))
  const as = (fn) => (...a) => {
    writer = p
    return fn(...a)
  }
  p.set = as(m.setDraft)
  p.putBack = as(m.putBack)
  p.takeOut = as(m.takeOut)
  p.setUnanswered = as(m.setUnanswered)
  p.unanswered = m.unanswered
  p.text = (sid) => m.draft(sid).value
  p.arrived = m.arrived
  pages.push(p)
  return p
}
const fresh = () => {
  kept.clear()
  pages = []
  full = false
}

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('every key is kept at once: the page may go away right after it', async () => {
  const p = await load()
  for (const v of ['h', 'he', 'hel', 'に', 'にほ', '日本']) {
    p.set('s1', v)
    assert.equal((await load()).text('s1'), v)
  }
})

check('each session has its own', async () => {
  const p = await load()
  p.set('s1', 'one')
  p.set('s2', 'two')
  assert.deepEqual([p.text('s1'), p.text('s2')], ['one', 'two'])
  const q = await load()
  assert.deepEqual([q.text('s1'), q.text('s2'), q.text('s3')], ['one', 'two', ''])
})

check('sent: gone at once, here and for the next page', async () => {
  const p = await load()
  p.set('s1', 'hello')
  p.set('s1', '')
  assert.equal(p.text('s1'), '')
  assert.equal((await load()).text('s1'), '')
  assert.equal(kept.size, 0)
})

check('not sent after all: back, above what was typed since', async () => {
  const p = await load()
  p.putBack('s1', 'hello')
  assert.equal((await load()).text('s1'), 'hello')
  p.set('s1', 'and more')
  p.putBack('s1', 'hello')
  assert.equal(p.text('s1'), 'hello\n\nand more')
  p.putBack('s1', '') // (only an image, say)
  assert.equal(p.text('s1'), 'hello\n\nand more')
})

check('another tab of the browser has the same', async () => {
  const a = await load()
  const b = await load()
  assert.equal(b.text('s1'), '')
  a.set('s1', 'hello')
  assert.equal(b.text('s1'), 'hello')
  b.set('s1', '') // sent there
  assert.equal(a.text('s1'), '')
})

check('a browser that keeps nothing (full, or not allowed): still here when the box is back', async () => {
  const p = await load()
  full = true
  p.set('s1', 'hello')
  assert.equal(p.text('s1'), 'hello')
})

const user = (text, ts, o) => ({ id: 'u' + ts, kind: 'user', text, ts, ...o })
check('whether a message without an answer arrived', async () => {
  const { arrived } = await load()
  const sent = { message: 'go on', since: 20 }
  const before = [user('go on', 10), { id: 'a1', kind: 'text', text: 'done', ts: 20 }]
  assert.equal(arrived(sent, []), false)
  assert.equal(arrived(sent, before), false) // said before, too
  assert.equal(arrived(sent, [...before, user('go on', 30)]), true)
  assert.equal(arrived({ ...sent, message: 'go on \n' }, [...before, user('go on', 30)]), true) // (the server trims it)
  assert.equal(arrived(sent, [...before, user('stop', 30)]), false)
  assert.equal(arrived(sent, [...before, user('go on', 30, { via: 'schedule' })]), false)
  assert.equal(arrived(sent, [...before, { id: 'a2', kind: 'text', text: 'go on', ts: 30 }]), false)
  assert.equal(arrived({ ...sent, message: '' }, [...before, user(undefined, 30, { images: ['x'] })]), true)
})

check('put back for want of an answer, then found to have arrived: out again, on the next page too', async () => {
  const u = { message: 'hello', text: 'hello', since: 1, notes: [{ id: 'c1', text: 'x' }], atts: [] }
  const p = await load()
  p.putBack('s1', 'hello')
  p.setUnanswered('s1', u)
  const q = await load()
  assert.deepEqual(q.unanswered('s1'), u)
  assert.equal(q.unanswered('s2'), null)
  q.takeOut('s1', 'hello')
  q.setUnanswered('s1', null)
  assert.equal(q.text('s1'), '')
  assert.equal((await load()).unanswered('s1'), null)
  // What was typed since stays, and so does one that was changed.
  q.set('s1', 'more')
  q.putBack('s1', 'hello')
  q.takeOut('s1', 'hello')
  assert.equal(q.text('s1'), 'more')
  q.set('s1', 'hello there')
  q.takeOut('s1', 'hello')
  assert.equal(q.text('s1'), 'hello there')
  q.takeOut('s1', '') // (only an image, say)
  assert.equal(q.text('s1'), 'hello there')
})

for (const [name, fn] of cases) {
  fresh()
  try {
    await fn()
  } catch (e) {
    console.error('FAIL: ' + name)
    throw e
  }
}
console.log(`draft: ${cases.length} cases`)
