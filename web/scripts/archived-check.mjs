// Checks which sessions a project's page lists, and in which order
// (src/archived.ts): archived ones are out of the list until asked for, and
// then come below the others (Vite strips its types, as not every Node can).
//   node scripts/archived-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/archived.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { projectSessions, toggled } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])
const ids = (list) => list.map((s) => s.id).join(' ')

// (n: when it was last updated)
const s = (id, n, more) => ({ id, projectId: 'p', updatedAt: n, ...more })
const all = [s('old', 1), s('shelved-old', 2, { archived: true }), s('mid', 3), s('elsewhere', 4, { projectId: 'q' }), s('shelved-new', 5, { archived: true }), s('new', 6)]

check('archived sessions are hidden at first, and counted', () => {
  const l = projectSessions(all, 'p', false)
  assert.equal(ids(l.active), 'new mid old')
  assert.equal(ids(l.archived), '')
  assert.equal(l.archivedCount, 2)
})

check('shown, they come apart from the others, latest first too', () => {
  const l = projectSessions(all, 'p', true)
  assert.equal(ids(l.active), 'new mid old')
  assert.equal(ids(l.archived), 'shelved-new shelved-old')
  assert.equal(l.archivedCount, 2)
})

check('archiving takes a session out of the list, and undoing it puts it back in its place', () => {
  const set = (list, archived) => list.map((x) => (x.id === 'mid' ? { ...x, archived } : x))
  const gone = projectSessions(set(all, true), 'p', false)
  assert.equal(ids(gone.active), 'new old')
  assert.equal(gone.archivedCount, 3)
  assert.equal(ids(projectSessions(set(all, true), 'p', true).archived), 'shelved-new mid shelved-old')
  assert.equal(ids(projectSessions(set(set(all, true), false), 'p', false).active), 'new mid old')
})

check('all archived is not the same as none', () => {
  const shelved = projectSessions(all.filter((x) => x.archived), 'p', false)
  assert.deepEqual([shelved.active.length, shelved.archivedCount], [0, 2])
  const none = projectSessions(all, 'empty', false)
  assert.deepEqual([none.active.length, none.archivedCount], [0, 0])
})

check('the list it is given stays as it was', () => {
  const before = ids(all)
  projectSessions(all, 'p', true)
  assert.equal(ids(all), before)
})

check('each project’s page shows or hides its own', () => {
  const one = toggled(new Set(), 'p')
  const two = toggled(one, 'q')
  assert.deepEqual([...one], ['p'])
  assert.deepEqual([...two], ['p', 'q'])
  assert.deepEqual([...toggled(two, 'p')], ['q'])
})

let bad = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    bad++
    console.error(`FAIL ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
if (bad) process.exit(1)
console.log(`archived: ${cases.length} cases ok`)
