// Checks what the page keeps of what it has when the server sends it again
// (src/keep.ts): the result says exactly what was sent, and what is the same
// is the same object, so nothing is drawn again for it.
//   node scripts/keep-check.mjs   (run from web/)
import assert from 'assert/strict'
import { keep } from '../src/keep.ts'

const copy = (x) => JSON.parse(JSON.stringify(x))
const cases = []
const check = (name, fn) => cases.push([name, fn])
const state = () => ({ sessions: [{ id: 'a', title: 'One', usage: { used: 1 }, tags: ['x'] }, { id: 'b', title: 'Two', usage: { used: 2 }, tags: [] }, { id: 'c', title: 'Three', usage: null, tags: ['y', 'z'] }], n: 1, none: null })

check('nothing changed: all of it is what was there', () => {
  const was = state()
  assert.equal(keep(was, copy(was)), was)
})

check('one thing changed: it and what it is in are new, the rest stays', () => {
  const was = state()
  const sent = copy(was)
  sent.sessions[1].usage.used = 3
  const now = keep(was, copy(sent))
  assert.deepEqual(now, sent)
  assert.notEqual(now.sessions, was.sessions)
  assert.notEqual(now.sessions[1], was.sessions[1])
  assert.equal(now.sessions[1].tags, was.sessions[1].tags)
  assert.equal(now.sessions[0], was.sessions[0])
  assert.equal(now.sessions[2], was.sessions[2])
  assert.equal(was.sessions[1].usage.used, 2, 'what was there is left as it was')
})

check('in another order, some gone, some new: found by their id', () => {
  const was = state()
  const [a, b, c] = was.sessions
  const sent = [copy(c), { id: 'd', title: 'New' }, copy(a)]
  const now = keep(was.sessions, copy(sent))
  assert.deepEqual(now, sent)
  assert.equal(now[0], c)
  assert.equal(now[2], a)
  const less = keep(was.sessions, [copy(a), copy(b)])
  assert.notEqual(less, was.sessions)
  assert.deepEqual(less, [a, b])
  assert.equal(less[1], b)
})

check('of another kind, or empty', () => {
  for (const [a, b] of [[null, { a: 1 }], [{ a: 1 }, null], [[], {}], [{}, []], [undefined, []], [[1], [1, 2]], [[1, 2], [1]], [{ a: 1 }, {}], [{}, { a: null }], [{ a: undefined }, { b: 1 }], ['x', 'y'], [0, false], [[{ id: 1 }], [{ id: '1' }]], [[null], [{ id: 'a' }]], [[{ id: 'a' }], [null]]]) {
    assert.deepEqual(keep(a, copy({ b }).b), b)
  }
})

// The same with anything at all in it, against what was sent.
check('whatever is sent is what comes out', () => {
  let seed = 7
  const n = (k) => (seed = (seed * 48271) % 2147483647) % k
  const any = (d) => {
    const k = n(d > 3 ? 5 : 9)
    if (k < 5) return [null, n(3), 'xyz'[n(3)], !n(2), ''][k]
    if (k < 7) return Array.from({ length: n(4) }, () => any(d + 1))
    return Object.fromEntries([...(n(2) ? [['id', 'abcd'[n(4)]]] : []), ...Array.from({ length: n(4) }, () => ['pqr'[n(3)], any(d + 1)])])
  }
  let kept = 0
  for (let i = 0; i < 20000; i++) {
    const was = any(0)
    const before = copy({ was })
    const sent = n(3) ? any(0) : copy({ was }).was
    if (sent && typeof sent === 'object' && n(2)) sent[Array.isArray(sent) ? n(3) : 'q'] = any(2)
    const now = keep(was, copy({ sent }).sent)
    assert.deepEqual({ now: copy({ now }).now }, { now: copy({ sent }).sent })
    assert.deepEqual({ was }, before)
    if (now === was && was && typeof was === 'object') kept++
  }
  assert.ok(kept > 1000)
})

for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    console.error(`FAIL ${name}\n  ${String(e.stack).split('\n').slice(0, 12).join('\n  ')}`)
    process.exitCode = 1
  }
}
if (!process.exitCode) console.log(`keep-check: ${cases.length} cases ok`)
