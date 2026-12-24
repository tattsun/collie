// Checks that a terminal opened again doesn't answer the queries in the
// replayed scrollback (src/termReplay.ts), on xterm.js itself
// (its parser runs without a page; Vite strips the module's types, as not
// every Node can).
//   node scripts/term-replay-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/termReplay.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { replayGuard } = await import('data:text/javascript,' + encodeURIComponent(code))
const { Terminal } = await import(path.resolve(import.meta.dirname, '../node_modules/@xterm/xterm/lib/xterm.mjs'))

// What TUIs such as opencode ask the terminal when they start: what it is
// (DA1, DA2), its cursor (DSR, CPR), modes (DECRQM, ANSI and private),
// a setting (DECRQSS), and colors (OSC 4, 10, 11, 12).
const QUERIES = '\x1b[c\x1b[>c\x1b[5n\x1b[6n\x1b[?6n\x1b[4$p\x1b[?2026$p\x1b[?2027$p\x1bP$qm\x1b\\' +
  '\x1b]4;1;?\x07\x1b]10;?\x07\x1b]11;?\x1b\\\x1b]12;?\x07'

// A terminal as the page makes it, with what it sends the shell. Without a
// page, xterm.js leaves color queries to its renderer and answers none: what
// reaches its own handler for them (behind the guard's) stands for that.
function setup() {
  const term = new Terminal({ allowProposedApi: true })
  const colors = []
  for (const id of [4, 10, 11, 12]) {
    term.parser.registerOscHandler(id, (data) => {
      colors.push(`${id};${data}`)
      return false
    })
  }
  const guard = replayGuard(term)
  const sent = []
  term.onData((d) => {
    if (guard.passes(d)) sent.push(d)
  })
  const written = (data) => new Promise((res) => term.write(data, res))
  const replayed = (data) => new Promise((res) => guard.replay(data, res))
  return { term, replay: guard.replay, sent, colors, written, replayed }
}

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('the queries are answered as they are printed', async () => {
  const { sent, colors, written } = setup()
  await written(QUERIES)
  assert.deepEqual(sent, [
    '\x1b[?1;2c', '\x1b[>0;276;0c', '\x1b[0n', '\x1b[1;1R', '\x1b[?1;1R',
    '\x1b[4;2$y', '\x1b[?2026;2$y', '\x1b[?2027;0$y', '\x1bP1$r0m\x1b\\',
  ])
  assert.deepEqual(colors, ['4;1;?', '10;?', '11;?', '12;?'])
})

check('in a replay, none is answered, and the screen is drawn as usual', async () => {
  const { term, sent, colors, replayed } = setup()
  term.reset()
  await replayed('\x1b[2J\x1b[Hopencode' + QUERIES + '\r\n$ ')
  assert.deepEqual(sent, [])
  assert.deepEqual(colors, [])
  assert.equal(term.buffer.active.getLine(0).translateToString(true), 'opencode')
  assert.equal(term.buffer.active.getLine(1).translateToString(true), '$ ')
})

check('a color set in a replay still applies; a query in the same sequence is skipped', async () => {
  const { colors, replayed } = setup()
  await replayed('\x1b]4;1;rgb:ff/00/00\x07\x1b]11;#102030\x07\x1b]4;2;rgb:00/ff/00;3;?\x07\x1b]10;?;?\x07')
  assert.deepEqual(colors, ['4;1;rgb:ff/00/00', '11;#102030'])
})

check('what comes after the replay is answered, even when written before it is read', async () => {
  const { sent, colors, replay, written } = setup()
  // The replay and what no terminal has seen arrive together: the latter
  // has queries a running program still waits on.
  replay(QUERIES)
  await written('\x1b[c\x1b]11;?\x07')
  assert.deepEqual(sent, ['\x1b[?1;2c'])
  assert.deepEqual(colors, ['11;?'])
})

check('a replay that is all queries, then the shell asks again: answered once', async () => {
  const { sent, replayed, written } = setup()
  await replayed('\x1b[6n'.repeat(1000))
  await written('\x1b[6n')
  assert.deepEqual(sent, ['\x1b[1;1R'])
})

check('a replay as big as the scrollback: queries skipped all through', async () => {
  const { sent, replayed } = setup()
  const lines = Array.from({ length: 20000 }, (_, i) => `line ${i} \x1b[?2026$p\x1b]11;?\x07\x1b[6n\r\n`).join('')
  await replayed(lines)
  assert.deepEqual(sent, [])
})

check('turning focus reports on reports the focus: not in a replay', async () => {
  const { sent, replayed, written } = setup()
  await replayed('\x1b[?1004h')
  assert.deepEqual(sent, [])
  await written('\x1b[?1004l\x1b[?1004h')
  assert.deepEqual(sent, ['\x1b[O'])
})

check("the user's keys go through while a replay is read, and a running TUI's modes apply after it", async () => {
  const { term, sent, replayed } = setup()
  const reading = replayed('\x1b[?1004h\x1b[?1003h\x1b[?1006h' + 'x'.repeat(100000))
  term.input('ls\r') // (what typing does)
  await reading
  term.input('\x1b[I')
  assert.deepEqual(sent, ['ls\r', '\x1b[I'])
  assert.equal(term.modes.sendFocusMode, true)
  assert.equal(term.modes.mouseTrackingMode, 'any')
})

check('reset before the replay (each new connection) keeps the guard', async () => {
  const { term, sent, replayed, written } = setup()
  await written('\x1b[c')
  term.reset()
  await replayed('\x1b[c')
  assert.deepEqual(sent, ['\x1b[?1;2c'])
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
    console.log('ok   ' + name)
  } catch (e) {
    failed++
    console.log('FAIL ' + name + '\n' + e.message)
  }
}
if (failed) {
  console.log(`${failed} of ${cases.length} failed`)
  process.exit(1)
}
console.log(`all ${cases.length} passed`)
