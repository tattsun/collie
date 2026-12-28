// Checks which sessions the number in the tab's title counts
// (src/attention.ts): those that wait for me, failed or have news for me,
// but not news my Home tells me (Vite strips its types, as not every Node
// can).
//   node scripts/attention-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/attention.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { wantsMe, failed, waitsForAnswer, listState } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])
const counted = (s) => assert.equal(wantsMe(s), true, JSON.stringify(s))
const left = (s) => assert.equal(wantsMe(s), false, JSON.stringify(s))

check('a finished turn counts until I have read it', () => {
  counted({ status: 'idle', unread: true })
  counted({ status: 'stopped', unread: true }) // its idle agent was stopped since
  counted({ status: 'running', unread: true }) // at work again, still unread
  left({ status: 'idle' })
  left({ status: 'running' })
})

check('one my Home tells me about does not, whatever its agent does next', () => {
  for (const status of ['idle', 'stopped', 'starting', 'running']) left({ status, unread: true, homeTells: true })
  left({ status: 'idle', homeTells: true })
})

check('the Home conversation the report arrives in counts, until I have read it', () => {
  // (Home conversations are never watched: no homeTells.)
  const report = [
    { id: 'home', status: 'idle', unread: true },
    { id: 'watched', status: 'idle', unread: true, homeTells: true },
  ]
  assert.deepEqual(report.filter(wantsMe).map((s) => s.id), ['home'])
})

check('waiting for me counts, read or not, and also while Home may answer', () => {
  counted({ status: 'waiting', waits: 'approval', unread: true })
  counted({ status: 'waiting', waits: 'question' })
  counted({ status: 'waiting', waits: 'question', unread: true, homeMayAnswer: 1 })
  counted({ status: 'idle', doneAsk: 2 }) // Home asks to mark issues Done
})

check('a failure counts until I have seen it, Home’s turn or not: the list has it under Needs you', () => {
  for (const homeTells of [undefined, true]) {
    for (const s of [
      { status: 'idle', failed: 'error' },
      { status: 'stopped', failed: 'error' },
      { status: 'error' },
    ]) {
      counted({ ...s, homeTells, unread: true })
      left({ ...s, homeTells })
    }
  }
  counted({ status: 'idle', failed: 'limit', unread: true })
})

check('nothing the list has under Needs you is left out', () => {
  for (const status of ['starting', 'running', 'waiting', 'idle', 'stopped', 'error'])
    for (const unread of [undefined, true])
      for (const homeTells of [undefined, true])
        for (const fail of [undefined, 'error', 'limit'])
          for (const doneAsk of [undefined, 1]) {
            const s = { status, unread, homeTells, failed: fail, doneAsk }
            if (waitsForAnswer(s) || failed(s)) counted(s)
          }
})

check('archived sessions never count', () => {
  left({ status: 'idle', unread: true, archived: true })
  left({ status: 'waiting', archived: true })
})

check('in a word: what the lists say of a session', () => {
  const says = (word, s, mine = true) => assert.equal(listState(s, mine), word, JSON.stringify(s))
  says('needs', { status: 'waiting' })
  says('waiting', { status: 'waiting' }, false) // someone else's: theirs to answer
  says('needs', { status: 'running', doneAsk: 1 })
  says('failed', { status: 'idle', unread: true, failed: 'error', homeTells: true })
  says('done', { status: 'idle', failed: 'error' }) // seen
  says('working', { status: 'starting' })
  says('working', { status: 'idle', unread: true, tasks: [{ id: 't' }] })
  says('later', { status: 'idle', failed: 'limit', autoContinue: { at: 1 } })
  says('new', { status: 'idle', unread: true })
  says('done', { status: 'idle', unread: true, homeTells: true }) // new in my Home conversation
  says('done', { status: 'idle', unread: true, archived: true })
  says('done', { status: 'stopped' })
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
console.log(`attention: ${cases.length} cases ok`)
