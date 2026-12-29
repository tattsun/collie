// Checks how the page reads the time of a schedule that runs once
// (src/schedule.ts): in its time zone, over daylight saving, and with the
// year when it isn't this one.
//   node scripts/schedule-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

process.env.TZ = 'Asia/Tokyo' // the browser's
const file = path.resolve(import.meta.dirname, '../src/schedule.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
// (Its texts as they are written, in English.)
const i18n = `const lang = { value: 'en' }; const t = (s, v = {}) => s.replace(/\\{(\\w+)\\}/g, (_, k) => v[k]);\n`
const { clockIn, fmtWhen, isDone, momentOf, nextDate, onceAt, pausedPast, reportChoices, timingOf, toCron, toOnce } = await import(
  'data:text/javascript,' + encodeURIComponent(i18n + code.replace(/^import .*$/gm, ''))
)

// A clock's time and its moment, both ways.
for (const [at, tz, utc] of [
  ['2026-12-28T12:05', 'Asia/Tokyo', '2026-12-28T03:05Z'],
  ['2026-12-31T23:30', 'America/New_York', '2027-01-01T04:30Z'],
  ['2027-03-14T01:59', 'America/New_York', '2027-03-14T06:59Z'], // the clocks go forward at 2:00
  ['2027-03-14T03:00', 'America/New_York', '2027-03-14T07:00Z'],
  ['2027-06-01T00:00', 'Asia/Kolkata', '2027-05-31T18:30Z'],
]) {
  assert.equal(momentOf(at, tz), Date.parse(utc), `${at} ${tz}`)
  assert.equal(clockIn(Date.parse(utc), tz), at)
}

// The day offered with a time: today while it is still to come there.
const noon = Date.parse('2026-12-31T03:00Z') // 12:00 in Tokyo, the day before in New York
assert.equal(nextDate('12:01', 'Asia/Tokyo', noon), '2026-12-31')
assert.equal(nextDate('12:00', 'Asia/Tokyo', noon), '2027-01-01')
assert.equal(nextDate('09:00', 'America/New_York', noon), '2026-12-31')
assert.equal(nextDate('23:00', 'America/New_York', noon), '2026-12-30')

// The year only when it isn't this one, on that time zone's calendar.
const year = new Date().getFullYear()
assert.ok(!fmtWhen(new Date(year, 6, 1, 9).getTime()).includes(String(year)))
assert.ok(fmtWhen(new Date(year + 1, 6, 1, 9).getTime()).includes(String(year + 1)))

// The form: nothing to save until both are chosen, and no expression.
const once = { cron: '', tz: 'Asia/Tokyo', once: '2026-12-28T12:05' }
const timing = timingOf(once)
assert.deepEqual([timing.freq, timing.date, timing.time, toOnce(timing), toCron(timing)], ['once', '2026-12-28', '12:05', once.once, ''])
assert.equal(toOnce({ ...timing, time: '' }), '')
assert.equal(toOnce(timingOf({ cron: '0 9 * * *', tz: 'Asia/Tokyo' })), '')

// What it is now: done once it ran, not while it runs, waits for me or is paused.
const ran = { ...once, runs: [{ status: 'ok' }] }
assert.ok(isDone(ran))
for (const s of [{ ...once, nextAt: 1 }, { ...once, notRun: 'x' }, { ...once, paused: true }, { ...once, runs: [{ status: 'running' }] }, { cron: '0 9 * * *' }]) assert.ok(!isDone(s))
assert.equal(onceAt(ran), Date.parse('2026-12-28T03:05Z'))
assert.ok(pausedPast({ ...once, paused: true }, onceAt(ran)))
assert.ok(!pausedPast({ ...once, paused: true }, onceAt(ran) - 1))
assert.ok(!pausedPast(once, onceAt(ran)))

// The conversations it can report to: in the Home of its project's paddock, none archived or
// that a schedule started; the latest active first.
const chats = [
  { id: 'old', projectId: 'home', updatedAt: 1 },
  { id: 'new', projectId: 'home', updatedAt: 3 },
  { id: 'archived', projectId: 'home', updatedAt: 4, archived: true },
  { id: 'run', projectId: 'home', updatedAt: 5, schedule: 's1' },
  { id: 'acme', projectId: 'acme-home', updatedAt: 2 },
  { id: 'work', projectId: 'shop', updatedAt: 6 },
]
const homeIn = (s) => ({ home: '', 'acme-home': 'acme' })[s.projectId]
assert.deepEqual(reportChoices(chats, homeIn, '').map((s) => s.id), ['new', 'old'])
assert.deepEqual(reportChoices(chats, homeIn, 'acme').map((s) => s.id), ['acme'])

console.log('schedule-check: ok')
