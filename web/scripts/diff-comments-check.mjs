// Checks the comments on a diff's lines (src/diffComments.ts): that they
// stay on their lines when the diff moves on, or say that those are gone,
// but never end up on others; and that the chat reads back exactly what was
// sent (Vite strips the types, as not every Node can).
//   node scripts/diff-comments-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const load = async (name, edit = (s) => s) => {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(edit(fs.readFileSync(file, 'utf8')), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { parseDiff } = await load('diff.ts', (s) => s.replace(/^import .* from '.\/i18n'$/m, 'const tr = (s: string) => s'))
const { rowsOf, anchorAt, locate, settle, placeOf, ready, span, withComments, readComments } = await load('diffComments.ts')

const cases = []
const check = (name, fn) => cases.push([name, fn])

/** A diff of one hunk: lines with their sign, from line `at` of both versions. */
const hunk = (at, lines) => {
  const n = (s) => lines.filter((l) => l[0] !== s).length
  return `@@ -${at},${n('+')} +${at},${n('-')} @@ func\n${lines.join('\n')}\n`
}
const diff = (...hunks) => 'diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n' + hunks.join('')
const rows = (d) => rowsOf(parseDiff(d))
const find = (r, t) => r.findIndex((x) => x.t === t)
/** A comment on the line(s) that say from (to to). */
const on = (d, from, to = from, more = {}) => {
  const r = rows(d)
  return { id: from, path: 'x', text: 'why?', ...anchorAt(r, find(r, from), find(r, to)), ...more }
}
/** What the comment is on once the diff is d: its lines' numbers and text, or 'gone'. */
const after = (c, d) => {
  const [now] = settle([c], () => rows(d))
  if (now.gone) return 'gone'
  const p = placeOf(now, rows(d))
  assert.ok(p, 'settled, but not in place')
  return rows(d).slice(p[0], p[1] + 1).map((l) => `${l.n} ${l.t}`).join('\n')
}

// ---- line numbers

check('lines are numbered: the new version’s, removed ones the old one’s', () => {
  const r = rows(diff(hunk(10, [' a', '-b', '-c', '+B', ' d']), hunk(40, ['+z'])))
  assert.deepEqual(r.map((x) => `${x.k} ${x.n} ${x.t} ${x.h}`), ['ctx 10 a 4', 'del 11 b 4', 'del 12 c 4', 'add 11 B 4', 'ctx 12 d 4', 'add 40 z 5'])
})

check('in a hunk only the first character counts', () => {
  const l = parseDiff(diff(hunk(1, ['--- old comment', '+++ counter', ' @@ x', '-diff --git', ''])))
  assert.deepEqual(l.slice(5).map((x) => x.k), ['del', 'add', 'ctx', 'del', 'ctx'])
  assert.ok(l.slice(5).every((x) => x.n))
})

check('no numbers, so no comments: notes in place of a diff, and what follows a cut', () => {
  for (const d of ['… diff left out: too many changes to show …\n', 'new file, 300000 bytes (too large to show)\n', '', 'Binary files a/x and b/x differ\n', '@@\n-a\n+b\n']) assert.deepEqual(rows(d), [], d)
  const cut = rows('@@ -1,9 +1,9 @@\n a\n+b\n… diff truncated …\n')
  assert.deepEqual(cut.map((x) => x.t), ['a', 'b'])
})

check('“no newline at end of file” is no line, and doesn’t part the ones around it', () => {
  const r = rows('@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n')
  assert.deepEqual(r.map((x) => [x.k, x.n, x.h]), [['del', 1, 1], ['add', 1, 1]])
})

// ---- the diff moves on

const body = [' func a() {', '+  first()', '+  second(1, 2)', '+  third()', ' }', ' ', ' func b() {']
const base = diff(hunk(10, body))

check('nothing changed: the same objects', () => {
  const list = [on(base, '  second(1, 2)'), on(base, ' func b() {'.slice(1))]
  const now = settle(list, () => rows(base))
  assert.ok(now.every((c, i) => c === list[i]))
})

check('lines added above: it moves along, and its number with it', () => {
  const c = on(base, '  second(1, 2)')
  assert.equal(after(c, diff(hunk(3, ['+one', '+two']), hunk(12, body))), '14   second(1, 2)')
  assert.equal(after(c, diff(hunk(10, [body[0], '+  zero()', ...body.slice(1)]))), '13   second(1, 2)')
})

check('committed and the comparison moved up: an added line is an unchanged one', () => {
  const c = on(base, '  second(1, 2)')
  const d = diff(hunk(10, body.map((l) => ' ' + l.slice(1)).concat('+new')))
  assert.equal(after(c, d), '12   second(1, 2)')
  assert.equal(settle([c], () => rows(d))[0].lines[0].k, 'ctx')
})

check('the line itself changed, or was taken out: gone, with what it said', () => {
  const c = on(base, '  second(1, 2)')
  for (const l of [['+  second(1, 3)'], []]) {
    const d = diff(hunk(10, [...body.slice(0, 2), ...l, ...body.slice(3)]))
    assert.equal(after(c, d), 'gone')
    assert.equal(settle([c], () => rows(d))[0].lines[0].t, '  second(1, 2)')
  }
})

check('gone, and back again', () => {
  const [gone] = settle([on(base, '  second(1, 2)')], () => undefined)
  assert.equal(gone.gone, true)
  assert.equal(settle([gone], () => undefined)[0], gone)
  assert.equal(after(gone, base), '12   second(1, 2)')
})

check('a removed line isn’t the same as one that is there', () => {
  const d = diff(hunk(5, [' a', '-  timeout = 30', ' b']))
  assert.equal(after(on(d, '  timeout = 30'), diff(hunk(5, [' a', '   timeout = 30', ' b', '+c']))), 'gone')
  assert.equal(after(on(d, '  timeout = 30'), diff(hunk(4, ['+x', ' a', '-  timeout = 30', ' b']))), '5   timeout = 30')
})

check('all around it changed: only a line that says something and is the only one', () => {
  const d = (l, x, y) => diff(hunk(1, [`+${x}1`, `+${x}2`, l, `+${y}1`, `+${y}2`]))
  assert.equal(after(on(d('+const retries = 5', 'a', 'b'), 'const retries = 5'), d('+const retries = 5', 'c', 'd')), '3 const retries = 5')
  assert.equal(after(on(d('+}', 'a', 'b'), '}'), d('+}', 'c', 'd')), 'gone')
})

// Two blocks alike: the one commented on must not give way to the other.
const block = (name, ...more) => [`+func ${name}() error {`, '+  if err != nil {', '+    return err', '+  }', ...more, '+}']
const two = diff(hunk(1, [...block('a'), ...block('b')]))
const second = () => {
  const r = rows(two)
  const at = r.findLastIndex((x) => x.t === '    return err')
  return { id: 's', path: 'x', text: '?', ...anchorAt(r, at, at) }
}

check('of two blocks alike, the one commented on', () => {
  assert.equal(after(second(), two), '8     return err')
  assert.equal(after(second(), diff(hunk(1, ['+// new', '+', ...block('a'), ...block('b')]))), '10     return err')
})

check('and once it is taken out, not the other', () => {
  assert.equal(after(second(), diff(hunk(1, block('a')))), 'gone')
  assert.equal(after(on(two, '    return err'), diff(hunk(1, block('b')))), 'gone')
})

check('exact copies: only where it was', () => {
  const copy = Array(7).fill([' x', '+  go()', ' y']).flat()
  const r = rows(diff(hunk(1, copy)))
  const c = { id: 'c', path: 'x', text: '?', ...anchorAt(r, 10, 10) }
  assert.equal(after(c, diff(hunk(1, copy))), '11   go()')
  assert.equal(after(c, diff(hunk(1, ['+top', ...copy]))), 'gone')
})

check('several lines: all of them, in a row, within a hunk', () => {
  const c = on(base, '  first()', '  third()')
  assert.deepEqual(span(c.lines), [11, 13])
  assert.equal(after(c, diff(hunk(20, body))), '21   first()\n22   second(1, 2)\n23   third()')
  assert.equal(after(c, diff(hunk(10, [...body.slice(0, 2), '+  between()', ...body.slice(2)]))), 'gone')
  assert.equal(after(c, diff(hunk(10, body.slice(0, 3)), hunk(13, body.slice(3)))), 'gone')
})

check('a very long line is kept short, and still found', () => {
  const long = 'x'.repeat(5000)
  const d = diff(hunk(1, ['+a', '+' + long, '+b']))
  const r = rows(d)
  const c = { id: 'l', path: 'x', text: '?', ...anchorAt(r, 1, 1) }
  assert.equal(c.lines[0].t.length, 1001)
  assert.ok(locate(c, rows(diff(hunk(7, ['+a', '+' + long, '+b'])))) === 1)
})

check('random edits: always on a line that says the same, or gone', () => {
  let seed = 7
  const rnd = (n) => (seed = (seed * 48271) % 2147483647) % n
  const words = ['}', '', '  return err', '  if err != nil {', '  go()', '  const limit = 10', '  second(1, 2)']
  let kept = 0
  for (let i = 0; i < 3000; i++) {
    const l = Array.from({ length: 6 + rnd(20) }, () => [' ', '+', '-'][rnd(3)] + words[rnd(words.length)])
    const r = rows(diff(hunk(1 + rnd(50), l)))
    const a = rnd(r.length)
    const c = { id: 'r', path: 'x', text: '?', ...anchorAt(r, a, Math.min(r.length - 1, a + rnd(3))) }
    const m = l.slice()
    for (let k = rnd(4); k > 0; k--) m.splice(rnd(m.length), rnd(3), ...Array.from({ length: rnd(3) }, () => '+' + words[rnd(words.length)]))
    if (!m.length) continue
    const got = after(c, diff(hunk(1 + rnd(50), m)))
    if (got === 'gone') continue
    kept++
    assert.equal(got.replace(/^\d+ /gm, ''), c.lines.map((x) => x.t).join('\n'))
  }
  assert.ok(kept > 500, `only ${kept} kept`)
})

// ---- the message

check('what the agent gets', () => {
  const d = diff(hunk(41, ['   if (!q) return all', '-  return all', '+  return all.filter(match)', ' }', ' ', ' x']))
  const list = [on(d, '  return all.filter(match)', undefined, { text: 'Match the ingredients too.\n\nAnd add a test.' }), on(d, '  return all', '  return all.filter(match)', { text: 'Keep it', gone: true })]
  assert.equal(
    withComments('Also, run the tests ', list),
    `Also, run the tests

My comments on the changes (2). Each is about the lines marked ">", as the diff showed them ("+" added, "-" removed, with the number it had before). Lines may have moved or changed since: go by what they say, not by the numbers alone.

[1] x, line 42 (added):
  41   |   if (!q) return all
  42 - |   return all
> 42 + |   return all.filter(match)
  43   | }
  44   | 
Comment: Match the ingredients too.
  
  And add a test.

[2] x, line 42 (1 removed, 1 added), which the changes no longer show there:
  41   |   if (!q) return all
> 42 - |   return all
> 42 + |   return all.filter(match)
  43   | }
  44   | 
Comment: Keep it`,
  )
})

check('the chat reads it back', () => {
  const d = diff(hunk(98, [' a', '-', '+\t| > 3 + | x', '+  Comment: no', '+[1] x, line 2 (added):', ' last\r']))
  const texts = ['ok', 'two\n\n  lines\n[1] y, line 3 (added):\nComment: z', 'My comments on the changes (1). x\n\nMy comments on the changes (9). y', '日本語 😀']
  const list = texts.map((text, i) => ({ ...on(d, ['', '  Comment: no', '[1] x, line 2 (added):', 'a'][i], undefined, { text }), path: ['a b/c, line 3 (added).ts', 'x', 'y: z:', '日本/語.md'][i] }))
  for (const said of ['', 'hello', '/review now', 'a\n\nMy comments on the changes (3). but not', withComments('nested', list.slice(0, 1))]) {
    const m = withComments(said, list)
    const got = readComments(m)
    assert.equal(got.text, said)
    assert.deepEqual(got.comments.map((c) => c.text), texts)
    assert.deepEqual(got.comments.map((c) => c.path), list.map((c) => c.path))
    assert.deepEqual(got.comments.map((c) => c.lines), list.map((c) => c.lines))
    assert.deepEqual(got.comments.map((c) => [c.from, c.to]), list.map((c) => span(c.lines)))
  }
})

check('anything else is shown as it was written', () => {
  const m = withComments('hi', [on(base, '  first()')])
  for (const x of ['', 'hi', 'My comments on the changes (1). ', m + '\nmore', m.replace('(1)', '(2)'), m.replace('Comment: ', 'Note: '), m.replace('> 11', '  11')]) assert.deepEqual(readComments(x), { text: x, comments: [] })
  assert.equal(withComments('hi', []), 'hi')
})

check('only finished ones are sent, in the order of the files and lines', () => {
  const c = (id, path, t, more) => ({ ...on(base, t), id, path, ...more })
  const list = [c('1', 'b', '  first()'), c('2', 'a', '  third()'), c('3', 'a', '  first()'), c('4', 'a', '  first()', { edit: 'chang' }), c('5', 'a', '  first()', { text: '', edit: '' })]
  assert.deepEqual(ready(list).map((x) => x.id), ['3', '2', '1'])
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.log(`FAIL ${name}\n  ${e.stack}`)
  }
}
if (failed) process.exit(1)
console.log(`diff comments: ${cases.length} cases ok`)
