// Checks how old plan usage figures are said to be, and the pace worked out
// from them (src/usagePace.ts): as of when they came in, not now
// (Vite strips its types, as not every Node can).
//   node scripts/usage-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/usagePace.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { pace, takenAt, accountTakenAt, isStale } = await import('data:text/javascript,' + encodeURIComponent(code))

const MIN = 60_000
const H = 60 * MIN
const now = 1_000 * H

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('figures up to 10 minutes old are not said to be old', () => {
  assert.equal(isStale(now - 9 * MIN, now), false)
  assert.equal(isStale(now - 10 * MIN, now), false)
  assert.equal(isStale(now - 11 * MIN, now), true)
  assert.equal(isStale(0, now), false) // never reported
  assert.equal(isStale(now + MIN, now), false) // a clock a little ahead
})

check('a window not in the latest update keeps the time it came in', () => {
  const u = { updatedAt: now, windows: [{ id: 'five_hour', pct: 10, at: now }, { id: 'seven_day', pct: 40, at: now - 3 * H }, { id: 'seven_day_opus', pct: 5 }] }
  assert.equal(takenAt(u.windows[1], u), now - 3 * H)
  assert.equal(takenAt(u.windows[2], u), now) // from before windows kept their time
  assert.equal(accountTakenAt(u), now)
})

check('an update with no windows does not make the account’s figures new', () => {
  const u = { updatedAt: now, windows: [{ id: 'five_hour', pct: 10, at: now - 2 * H }, { id: 'seven_day', pct: 40, at: now - 3 * H }] }
  assert.equal(accountTakenAt(u), now - 2 * H)
  assert.equal(accountTakenAt({ updatedAt: now - H, windows: [] }), now - H)
})

check('fresh figures: the pace as before', () => {
  // Five hours, two of them gone, 50% used.
  const w = { id: 'five_hour', pct: 50, resetsAt: now + 3 * H }
  const p = pace(w, now, now)
  assert.equal(Math.round(p.mark), 40)
  assert.equal(p.full, now + 2 * H) // 25%/h: the other 50% in 2h, an hour before it resets
})

check('old figures: the pace as of when they came in, not slowed by the time since', () => {
  // Reported 30 min ago: 2h into the window, 50% used.
  const at = now - 30 * MIN
  const w = { id: 'five_hour', pct: 50, resetsAt: at + 3 * H }
  const p = pace(w, at, now)
  assert.equal(Math.round(p.mark), 40) // where the window was then, not 50%
  assert.equal(p.full, at + 2 * H)
  // Over the time gone until now (2.5h), it would only run out at the reset.
})

check('no pace from figures more than an hour old', () => {
  const at = now - 61 * MIN
  const w = { id: 'five_hour', pct: 50, resetsAt: at + 3 * H }
  assert.equal(pace(w, at, now), null)
  assert.ok(pace(w, now - 59 * MIN, now))
  // Not for a week either.
  assert.equal(pace({ id: 'seven_day', pct: 30, resetsAt: now + 3 * 24 * H }, now - 2 * H, now), null)
})

check('no limit time that has already passed', () => {
  // 40 minutes ago: 1h into the window, 80% used: at 80%/h, full 15 min later.
  const at = now - 40 * MIN
  const w = { id: 'five_hour', pct: 80, resetsAt: at + 4 * H }
  const p = pace(w, at, now)
  assert.ok(p)
  assert.equal(p.full, undefined)
})

check('no pace for a window that has reset, nor too early in one', () => {
  assert.equal(pace({ id: 'five_hour', pct: 0, resetsAt: undefined }, now, now), null)
  assert.equal(pace({ id: 'five_hour', pct: 50, resetsAt: now - MIN }, now - 2 * MIN, now), null)
  // 10 minutes into five hours: a line but no guess.
  const p = pace({ id: 'five_hour', pct: 30, resetsAt: now + 5 * H - 10 * MIN }, now, now)
  assert.ok(p.mark > 0)
  assert.equal(p.full, undefined)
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
if (failed) {
  console.error(`usage-check: ${failed} of ${cases.length} failed`)
  process.exit(1)
}
console.log(`usage-check: ${cases.length} cases ok`)
