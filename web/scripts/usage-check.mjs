// Checks how old plan usage figures are said to be, and the pace worked out
// from them (src/usagePace.ts): as of when they came in, not now; and whose
// plans are shown, by what names (src/usagePlans.ts)
// (Vite strips their types, as not every Node can).
//   node scripts/usage-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const load = async (name) => {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { pace, paceMaxAge, takenAt, accountTakenAt, isStale } = await load('usagePace.ts')
const { plansOf, sessionPlan } = await load('usagePlans.ts')

const MIN = 60_000
const H = 60 * MIN
const D = 24 * H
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

check('a five-hour window: no pace from figures more than an hour old', () => {
  const at = now - 61 * MIN
  const w = { id: 'five_hour', pct: 50, resetsAt: at + 3 * H }
  assert.equal(pace(w, at, now), null)
  assert.ok(pace(w, now - 59 * MIN, now))
})

check('a week: a pace from figures hours old, none past a day', () => {
  const w = { id: 'seven_day', pct: 30, resetsAt: now + 3 * D }
  const p = pace(w, now - 2 * H, now)
  assert.ok(p)
  assert.equal(Math.round(p.mark), Math.round(((4 * D - 2 * H) / (7 * D)) * 100)) // as of then
  assert.ok(pace(w, now - 23 * H, now))
  assert.equal(pace(w, now - 25 * H, now), null)
  // The models' weekly windows too.
  assert.ok(pace({ ...w, id: 'seven_day_opus' }, now - 23 * H, now))
  assert.equal(pace({ ...w, id: 'seven_day_opus' }, now - 25 * H, now), null)
})

check('the weekly warning still shows from figures 3 hours old', () => {
  // Then: 5 days into the week, 90% used: 18%/day, the rest in 13h20m.
  const at = now - 3 * H
  const w = { id: 'seven_day', pct: 90, resetsAt: at + 2 * D }
  const p = pace(w, at, now)
  assert.equal(p.full, at + (10 * 5 * D) / 90)
})

check('other windows (Codex): a fifth of their length', () => {
  assert.equal(paceMaxAge({ id: 'primary', mins: 300 }), H)
  assert.equal(paceMaxAge({ id: 'secondary', mins: 10080 }), (10080 * MIN) / 5) // 33.6h
  const week = { id: 'secondary', pct: 20, mins: 10080, resetsAt: now + 4 * D }
  assert.ok(pace(week, now - 33 * H, now))
  assert.equal(pace(week, now - 34 * H, now), null)
  const five = { id: 'primary', pct: 50, mins: 300, resetsAt: now + 2 * H }
  assert.ok(pace(five, now - 59 * MIN, now))
  assert.equal(pace(five, now - 61 * MIN, now), null)
  // A window of unknown length has no pace at all.
  assert.equal(pace({ id: 'other', pct: 50, resetsAt: now + H }, now, now), null)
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

const paddocks = { '': 'The default paddock', a: 'Acme', b: 'Beta' }
const nameOf = (pd) => paddocks[pd]
const of = (agent, more) => ({ agent, updatedAt: now, windows: [{ id: 'primary', pct: 10 }], ...more })
const shown = (usage, signedIn) => plansOf(usage, signedIn, nameOf).map((p) => `${p.key} ${p.name}`.trim())

check('one Codex sign-in, wherever it is: its bars go without a name', () => {
  assert.deepEqual(shown({ codex: of('codex') }, ['']), ['codex'])
  assert.deepEqual(shown({ codex: of('codex') }, []), ['codex']) // (on the host)
  assert.deepEqual(shown({ 'codex:a': of('codex', { paddock: 'a' }) }, ['a']), ['codex:a'])
})

check('more than one: each under its paddock, the default one first', () => {
  const both = { 'codex:b': of('codex', { paddock: 'b' }), 'codex:a': of('codex', { paddock: 'a' }), codex: of('codex') }
  assert.deepEqual(shown(both, ['', 'a', 'b']), ['codex The default paddock', 'codex:a Acme', 'codex:b Beta'])
  // One that hasn't reported yet counts: whose the bars are isn't plain.
  assert.deepEqual(shown({ codex: of('codex') }, ['', 'a']), ['codex The default paddock'])
  // So does one signed out since, while its bars show.
  assert.deepEqual(shown({ codex: of('codex'), 'codex:a': of('codex', { paddock: 'a' }) }, ['']), ['codex The default paddock', 'codex:a Acme'])
})

check('a paddock I don’t see any more has no bars, and doesn’t count', () => {
  assert.deepEqual(shown({ codex: of('codex'), 'codex:gone': of('codex', { paddock: 'gone' }) }, ['', 'gone']), ['codex'])
})

check('Claude’s go by their accounts’ names, before Codex’s, as ever', () => {
  const u = { codex: of('codex'), 'claude:2': of('claude', { account: '2', name: 'Work' }), 'claude:1': of('claude', { account: '1', name: 'Home' }), 'claude:3': of('claude', { windows: [] }) }
  assert.deepEqual(shown(u, ['']), ['claude:1 Home', 'claude:2 Work', 'codex'])
})

check('a session shows the plan it runs on, never another paddock’s', () => {
  const all = plansOf({ codex: of('codex'), 'codex:a': of('codex', { paddock: 'a' }), 'claude:1': of('claude', { account: '1' }) }, [], nameOf)
  const plan = (s, pd = '') => sessionPlan(all, s, pd)?.key
  assert.equal(plan({ agent: 'codex', usageKey: 'codex:a' }, 'a'), 'codex:a')
  assert.equal(plan({ agent: 'codex', usageKey: 'codex' }), 'codex')
  assert.equal(plan({ agent: 'codex', usageKey: 'codex:b' }, 'b'), undefined)
  // Not started yet: the sign-in for its paddock.
  assert.equal(plan({ agent: 'codex' }), 'codex')
  assert.equal(plan({ agent: 'codex' }, 'a'), 'codex:a')
  assert.equal(plan({ agent: 'codex' }, 'b'), undefined)
  assert.equal(plan({ agent: 'claude' }, 'a'), 'claude:1') // (there is just one)
  assert.equal(plan({ agent: 'opencode' }), undefined)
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
