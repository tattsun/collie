// Checks when the page gives its WebSocket up for a new one
// (src/sockCheck.ts), with a clock of its own (Vite strips its types, as
// not every Node can).
//   node scripts/socket-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/sockCheck.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { sockCheck, OPEN_WAIT, PONG_WAIT } = await import('data:text/javascript,' + encodeURIComponent(code))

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
  assert.equal(c.due(), 60 * S + PONG_WAIT)
  assert.equal(c.front(61 * S), null) // one ping at a time
  assert.equal(c.due(), 60 * S + PONG_WAIT)
  assert.equal(c.heard(62 * S), true) // the pong, or what was queued before it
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

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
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
