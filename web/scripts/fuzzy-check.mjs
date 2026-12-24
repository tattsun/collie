// Checks how projects are found by name (src/fuzzy.ts): the letters typed,
// in order, anywhere in the name; the likeliest name first; recently used
// ones first among equals (Vite strips its types, as not every Node can).
//   node scripts/fuzzy-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/fuzzy.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { fuzzyMatch, highlightParts, rank } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])
const names = (list) => list.map((x) => x.item)
const byName = (list, q, recent) => names(rank(list, q, (x) => x, (x) => x, recent))

check('the letters typed, in order, anywhere in the name', () => {
  assert.deepEqual(fuzzyMatch('tsci', 'tshirts-ci').at, [0, 1, 8, 9])
  assert.ok(fuzzyMatch('TSCI', 'tshirts-ci'), 'case does not matter')
  assert.ok(fuzzyMatch('tshirts ci', 'tshirts-ci'), 'spaces typed are ignored')
  assert.equal(fuzzyMatch('ict', 'tshirts-ci'), null, 'not in that order')
  assert.equal(fuzzyMatch('tshirts-cix', 'tshirts-ci'), null)
  assert.deepEqual(fuzzyMatch('', 'anything'), { score: 0, at: [] })
})

check('the start of a word is preferred to the same letter inside one', () => {
  // "ci" at the start of the last word, not the "c" … "i" spread through it.
  assert.deepEqual(fuzzyMatch('ci', 'recipe-ci').at, [7, 8])
  assert.deepEqual(fuzzyMatch('wa', 'web-app').at, [0, 4])
  assert.deepEqual(fuzzyMatch('ma', 'myApp').at, [0, 2], 'camelCase starts a word')
})

check('the likeliest name comes first', () => {
  const list = ['notes', 'tshirts-ci', 'test-scripts-ci', 'docs-site', 'tshirts']
  assert.equal(byName(list, 'tsci')[0], 'tshirts-ci')
  assert.deepEqual(byName(list, 'tshirts'), ['tshirts', 'tshirts-ci'], 'the whole name typed beats a longer one')
  assert.deepEqual(byName(list, 'doc'), ['docs-site'])
  assert.deepEqual(byName(list, 'zzz'), [])
})

check('recently used ones come first among equals, and when nothing is typed', () => {
  const list = ['api-one', 'api-two', 'api-three']
  assert.deepEqual(byName(list, '', ['api-three', 'api-two']), ['api-three', 'api-two', 'api-one'])
  assert.deepEqual(byName(list, 'api', ['api-two']), ['api-two', 'api-one', 'api-three'])
  // A much better match still beats a recent one.
  assert.equal(byName(['frontend', 'fe-tools'], 'frontend', ['fe-tools'])[0], 'frontend')
})

check('the matched letters are the ones highlighted', () => {
  assert.deepEqual(highlightParts('tshirts-ci', [0, 1, 8, 9]), [
    { text: 'ts', hit: true },
    { text: 'hirts-', hit: false },
    { text: 'ci', hit: true },
  ])
  assert.deepEqual(highlightParts('plain', []), [{ text: 'plain', hit: false }])
})

check('names in any script, with characters outside the BMP', () => {
  assert.ok(fuzzyMatch('かい', 'かいはつ環境'))
  assert.deepEqual(fuzzyMatch('ｔｓ', 'ts-app').at, [0, 1], 'full-width letters typed match')
  const m = fuzzyMatch('🐕b', '🐕-bark')
  assert.deepEqual(m.at, [0, 2])
  assert.deepEqual(highlightParts('🐕-bark', m.at)[0], { text: '🐕', hit: true })
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n  ${e.message}`)
  }
}
if (failed) {
  console.error(`${failed} of ${cases.length} failed`)
  process.exit(1)
}
console.log(`fuzzy: ${cases.length} checks passed`)
