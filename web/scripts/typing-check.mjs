// Checks when the phone's tab bar steps aside for the keyboard and when it
// comes back (src/typing.ts): never in the middle of a tap, which would miss
// its button, and always in the end. With a page and a clock of its own
// (Vite strips its types, as not every Node can).
//   node scripts/typing-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { mock } from 'node:test'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/typing.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { watchTyping } = await import('data:text/javascript,' + encodeURIComponent(code))
mock.timers.enable({ apis: ['setTimeout'] })
const wait = (ms) => mock.timers.tick(ms)

const TALL = 800
const KEYBOARD = 300

// A page with a text field, buttons, and the tab bar under them.
function page() {
  const p = { doc: new EventTarget(), view: new EventTarget(), h: TALL, on: '', bar: true, moves: 0 }
  watchTyping({ doc: p.doc, view: p.view, height: () => p.h, inText: () => p.on.startsWith('field') }, (up) => {
    if (p.bar === up) p.moves++
    p.bar = !up
  })
  const say = (name) => p.doc.dispatchEvent(new Event(name))
  p.focus = (to) => {
    if (p.on === to) return
    if (p.on) {
      p.on = ''
      say('focusout')
    }
    p.on = to
    if (to) say('focusin')
  }
  p.height = (h) => {
    p.h = h
    p.view.dispatchEvent(new Event('resize'))
  }
  p.down = () => say('pointerdown')
  p.up = () => say('pointerup')
  p.cancel = () => say('pointercancel')
  // Its click: whether it still found the button where the finger was.
  p.click = (was) => {
    const hit = p.bar === was
    say('click')
    return hit
  }
  // A tap. The focus moves after the finger has gone and before the click: to
  // the button (Chrome, WebKit on Linux), or to nothing (Safari on an iPhone).
  p.tap = (to, { late = 0, slow = 0 } = {}) => {
    const was = p.bar
    p.down()
    wait(80)
    p.up()
    wait(late)
    p.focus(to)
    wait(slow)
    return p.click(was)
  }
  // Typing, with the keyboard up.
  p.type = () => {
    p.focus('field')
    wait(200)
    p.height(TALL - KEYBOARD)
    assert.equal(p.bar, false)
    return p
  }
  return p
}

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('the bar steps aside as soon as a field has the focus', () => {
  const p = page()
  p.focus('field')
  assert.equal(p.bar, false)
  wait(5000)
  assert.equal(p.bar, false) // (a keyboard of its own: the view stays as tall)
})

check('a tap on a button while typing finds it, and the bar is back right after', () => {
  const p = page().type()
  assert.equal(p.tap('button'), true)
  wait(0)
  assert.equal(p.bar, true)
  p.height(TALL) // the keyboard has gone
  wait(5000)
  assert.equal(p.bar, true)
  assert.equal(p.moves, 2) // away and back, once each
})

check('so does one that leaves the focus nowhere, with a pause before the click (iPhone, iPad with a mouse)', () => {
  for (const o of [{}, { slow: 5 }, { late: 350 }, { late: 350, slow: 5 }]) {
    const p = page().type()
    assert.equal(p.tap('', o), true, JSON.stringify(o))
    wait(0)
    assert.equal(p.bar, true, JSON.stringify(o))
  }
})

check('two taps in a row both find their buttons', () => {
  const p = page().type()
  p.down()
  wait(50)
  p.up()
  p.focus('button')
  // (its click is never told)
  wait(200)
  assert.equal(p.tap('button 2'), true)
  wait(0)
  assert.equal(p.bar, true)
})

check('a button that gives the focus back to the field leaves the bar away', () => {
  const p = page().type()
  p.down()
  p.up()
  p.focus('button')
  assert.equal(p.click(false), true)
  p.focus('field') // in the click's handler
  wait(5000)
  assert.equal(p.bar, false)
  assert.equal(p.moves, 1)
})

check('turned to its side, the view is as tall as it is then', () => {
  const p = page()
  p.height(400)
  p.focus('field')
  p.height(400 - KEYBOARD)
  assert.equal(p.bar, false)
  p.height(400) // Android's back button
  assert.equal(p.bar, true)
})

check('from one field to another, the bar stays away', () => {
  const p = page().type()
  assert.equal(p.tap('field 2'), true)
  wait(5000)
  assert.equal(p.bar, false)
  assert.equal(p.moves, 1)
})

check('scrolling while typing changes nothing, and keeps nothing from coming back later', () => {
  const p = page().type()
  p.down()
  p.cancel()
  wait(5000)
  assert.equal(p.bar, false)
  p.focus('') // Done on the iPhone's keyboard
  wait(0)
  assert.equal(p.bar, true)
})

check('the keyboard put away without a tap: at once', () => {
  const back = page().type()
  back.height(TALL) // Android's back button: the field keeps the focus
  assert.equal(back.bar, true)
  const done = page().type()
  done.focus('')
  wait(0)
  assert.equal(done.bar, true)
})

check('the keyboard put away as a scroll begins', () => {
  const p = page().type()
  p.down()
  p.focus('')
  wait(0)
  p.cancel()
  wait(0)
  assert.equal(p.bar, true)
})

check('a tap on nothing (no click), and a finger whose end is never told: the bar comes back all the same', () => {
  const p = page().type()
  p.down()
  p.up()
  p.focus('')
  wait(500)
  assert.equal(p.bar, true)
  const lost = page().type()
  lost.down()
  lost.focus('')
  wait(3000)
  assert.equal(lost.bar, true)
})

check('a finger that rests on a button', () => {
  const p = page().type()
  p.down()
  wait(1500)
  p.up()
  p.focus('button')
  assert.equal(p.click(false), true)
  wait(0)
  assert.equal(p.bar, true)
})

for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    console.error('FAIL: ' + name)
    throw e
  }
}
console.log(`typing: ${cases.length} cases`)
