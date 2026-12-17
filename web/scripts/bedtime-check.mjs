// Checks when Collie asks whether to go on at bedtime (src/bedtimeAsk.ts),
// with a clock of its own (Vite strips its types, as not every Node can).
//   node scripts/bedtime-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/bedtimeAsk.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { bedtimeAsker, AWAY } = await import('data:text/javascript,' + encodeURIComponent(code))

const MIN = 60_000

// A page: its clock, whether it is hidden, and my preferences as the page
// has them (empty until the state arrives: never bedtime).
function page({ hidden = false } = {}) {
  const p = { ms: 0, hidden, prefs: null, skipped: false, asked: 0 }
  // Bedtime from 10 to 100 minutes on this clock, with the preferences.
  const at = (ms) => !!p.prefs?.on && ms >= 10 * MIN && ms < 100 * MIN
  const a = bedtimeAsker(at, (ms) => at(ms) && !p.skipped, hidden, 0)
  p.load = (prefs = { on: true }) => {
    p.prefs = prefs
    if (a.loaded(p.ms)) p.asked++
  }
  p.wait = (ms) => {
    // The page's 30-second tick, unless it is stopped (an iPhone in the background).
    for (const end = p.ms + ms; p.ms + 30_000 <= end; ) {
      p.ms += 30_000
      if (!p.frozen) {
        const r = a.tick(p.hidden, p.ms)
        if (r === 'ask') p.asked++
        if (r === 'close') p.closed = true
      }
    }
  }
  p.at = (ms) => (p.ms = ms)
  p.hide = () => {
    p.hidden = true
    a.visibility(true, p.ms)
  }
  p.show = () => {
    p.hidden = false
    if (a.visibility(false, p.ms)) p.asked++
  }
  return p
}

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('loading at bedtime asks once the state arrives, even when it comes late', () => {
  const p = page()
  p.at(20 * MIN)
  p.wait(MIN) // the state is slow: ticks see no bedtime and note nothing
  assert.equal(p.asked, 0)
  p.load()
  assert.equal(p.asked, 1)
  p.wait(5 * MIN) // not "bedtime began" afterwards
  assert.equal(p.asked, 1)
})

check('a reconnect sending the state again does not ask', () => {
  const p = page()
  p.at(20 * MIN)
  p.load()
  p.load()
  p.load()
  assert.equal(p.asked, 1)
})

check('loading outside bedtime asks once when it begins', () => {
  const p = page()
  p.at(5 * MIN)
  p.load()
  assert.equal(p.asked, 0)
  p.wait(6 * MIN)
  assert.equal(p.asked, 1)
  p.wait(10 * MIN)
  assert.equal(p.asked, 1)
})

check('coming back after AWAY or more asks; a quick look elsewhere does not', () => {
  const p = page()
  p.at(20 * MIN)
  p.load()
  p.hide()
  p.wait(AWAY - 30_000)
  p.show()
  assert.equal(p.asked, 1)
  p.hide()
  p.wait(AWAY)
  p.show()
  assert.equal(p.asked, 2)
})

check('bedtime beginning while hidden asks on coming back, however soon', () => {
  const p = page()
  p.at(9 * MIN)
  p.load()
  p.hide()
  p.wait(MIN)
  p.show()
  assert.equal(p.asked, 1)
  p.wait(MIN)
  assert.equal(p.asked, 1)
})

check('the same when the page was stopped while hidden (no ticks)', () => {
  const p = page()
  p.at(9 * MIN)
  p.load()
  p.hide()
  p.frozen = true
  p.wait(MIN)
  p.frozen = false
  p.show()
  assert.equal(p.asked, 1)
  p.wait(MIN)
  assert.equal(p.asked, 1)
})

check('a page loaded hidden asks with the state, as before', () => {
  const p = page({ hidden: true })
  p.at(20 * MIN)
  p.load()
  assert.equal(p.asked, 1)
})

check('nothing before the state: coming back does not ask yet', () => {
  const p = page({ hidden: true })
  p.at(20 * MIN)
  p.wait(AWAY)
  p.show()
  assert.equal(p.asked, 0)
  p.load()
  assert.equal(p.asked, 1)
})

check('"Not tonight" stops every way of asking; the end of bedtime closes', () => {
  const p = page()
  p.at(9 * MIN)
  p.load()
  p.skipped = true
  p.wait(2 * MIN) // bedtime begins
  p.closed = false // (each tick outside bedtime closes the question)
  p.hide()
  p.wait(AWAY)
  p.show()
  assert.equal(p.asked, 0)
  assert.ok(!p.closed)
  p.at(99 * MIN)
  p.wait(MIN)
  assert.ok(p.closed)
})

check('bedtime off asks nothing', () => {
  const p = page()
  p.at(20 * MIN)
  p.load({ on: false })
  p.hide()
  p.wait(AWAY)
  p.show()
  assert.equal(p.asked, 0)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
if (failed) process.exit(1)
console.log(`bedtime: ${cases.length} cases ok`)
