// Checks where the timeline shows each item (src/timelineTree.ts): a
// sub-agent's inside the tool call that started it, and approvals and
// questions still open at the end, whoever asked; which requests to mark
// issues Done the bar above the composer has; what stays on the page when
// the connection was lost, and where earlier messages go as they come; and
// when it follows what the agent writes
// (src/timelineScroll.ts); and that the marks in it that turn for ever stand
// still off screen (src/offScreen.ts), and that a new row doesn't have the
// styles of the others worked out again. In a browser: scroll-check.mjs.
// (Vite strips their types, as not every Node can.)
//   node scripts/timeline-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

async function load(name) {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { arrange, ancestors, lastOf, openAsk, openDoneAsks, prepend, rejoin, settled } = await load('timelineTree.ts')
const { placeAt, followsAfter } = await load('timelineScroll.ts')

const tool = (id, parent, name = 'Bash') => ({ id, kind: 'tool', parent, tool: { name, status: 'running' } })
const text = (id, parent) => ({ id, kind: 'text', parent, text: id })
const ask = (id, parent, state = 'pending', kind = 'approval') => ({ id, kind, parent, ask: { state } })
const ids = (l) => l.map((it) => it.id)
const kidsOf = (t, id) => ids(t.kids.get(id) || [])

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('what moves for ever moves only by what the graphics card does by itself', () => {
  // (Anything else has the page drawn again 60 times a second for as long as
  // it shows: "Working…" did, for as long as an agent worked.)
  const css = fs.readFileSync(path.resolve(import.meta.dirname, '../src/styles.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
  const frames = new Map([...css.matchAll(/@keyframes ([\w-]+) \{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)].map((m) => [m[1], m[2]]))
  const endless = new Set([...css.matchAll(/animation:([^;]*\binfinite\b[^;]*);/g)].flatMap((m) => m[1].split(/[\s,]+/)).filter((w) => frames.has(w)))
  assert.ok(endless.has('spin') && endless.has('light'), [...endless].join(' '))
  for (const name of endless) {
    const props = [...frames.get(name).matchAll(/([\w-]+)\s*:/g)].map((m) => m[1])
    assert.deepEqual(props.filter((x) => !['transform', 'opacity', 'rotate', 'scale', 'translate', 'animation-timing-function'].includes(x)), [], `@keyframes ${name}`)
  }
})

// Two background sub-agents; one asks, and the main
// agent goes on taking turns (a task ended) after it.
const report = [
  { id: 'u1', kind: 'user', text: 'Audit the docs' },
  tool('agent-a', undefined, 'Agent'),
  tool('agent-b', undefined, 'Agent'),
  text('t1'),
  tool('a-ls', 'agent-a'),
  tool('b-curl', 'agent-b'),
  ask('ask-b', 'agent-b'),
  { id: 'r1', kind: 'result' },
  text('a-done', 'agent-a'),
  { id: 'n1', kind: 'notice', text: 'Background task finished' },
  text('t2'),
  { id: 'r2', kind: 'result' },
]

check('a sub-agent’s open approval is shown at the end, not in its card', () => {
  const t = arrange(report)
  assert.deepEqual(ids(t.top), ['u1', 'agent-a', 'agent-b', 't1', 'r1', 'n1', 't2', 'r2'])
  assert.deepEqual(ids(t.asks), ['ask-b'])
  assert.deepEqual(kidsOf(t, 'agent-b'), ['b-curl'])
  assert.deepEqual(kidsOf(t, 'agent-a'), ['a-ls', 'a-done'])
  assert.deepEqual([...t.asking], ['agent-b'])
})

check('once answered, it goes back into its sub-agent, in place', () => {
  const t = arrange(report.map((it) => (it.id === 'ask-b' ? ask('ask-b', 'agent-b', 'answered') : it)))
  assert.deepEqual(t.asks, [])
  assert.deepEqual(kidsOf(t, 'agent-b'), ['b-curl', 'ask-b'])
  assert.equal(t.asking.size, 0)
  const c = arrange(report.map((it) => (it.id === 'ask-b' ? ask('ask-b', 'agent-b', 'cancelled') : it)))
  assert.deepEqual(kidsOf(c, 'agent-b'), ['b-curl', 'ask-b'])
})

check('at any depth: a sub-agent’s sub-agent’s question, and the cards it is in', () => {
  const items = [tool('outer', undefined, 'Agent'), tool('inner', 'outer', 'Agent'), tool('x', 'inner'), ask('q', 'inner', 'pending', 'question'), text('after')]
  const t = arrange(items)
  assert.deepEqual(ids(t.top), ['outer', 'after'])
  assert.deepEqual(kidsOf(t, 'outer'), ['inner'])
  assert.deepEqual(kidsOf(t, 'inner'), ['x'])
  assert.deepEqual(ids(t.asks), ['q'])
  assert.deepEqual([...t.asking].sort(), ['inner', 'outer'])
  const byId = new Map(items.map((it) => [it.id, it]))
  assert.deepEqual(ids(ancestors(items[3], byId)), ['outer', 'inner'])
})

check('the agent’s own open requests go at the end too, in the order asked', () => {
  const t = arrange([ask('a1'), { id: 'n', kind: 'notice', text: 'Background task finished' }, ask('a2', 'agent-b'), tool('agent-b', undefined, 'Agent')])
  assert.deepEqual(ids(t.asks), ['a1', 'a2'])
  assert.deepEqual(ids(t.top), ['n', 'agent-b'])
})

check('a parent not loaded (older than the page): shown in the timeline itself', () => {
  const t = arrange([text('k', 'gone'), ask('a', 'gone')])
  assert.deepEqual(ids(t.top), ['k'])
  assert.deepEqual(ids(t.asks), ['a'])
  assert.equal(t.asking.size, 0)
  assert.deepEqual(ancestors(t.asks[0], new Map()), [])
})

check('parents in a loop: shown in the timeline itself, not lost', () => {
  const t = arrange([text('a', 'b'), text('b', 'a'), text('self', 'self')])
  assert.deepEqual(ids(t.top), ['a', 'b', 'self'])
  assert.equal(t.kids.size, 0)
})

check('only unanswered approvals and questions count as open', () => {
  assert.equal(openAsk(ask('a')), true)
  assert.equal(openAsk(ask('q', undefined, 'pending', 'question')), true)
  assert.equal(openAsk(ask('a', undefined, 'answered')), false)
  assert.equal(openAsk({ id: 'd', kind: 'done_ask', doneAsk: { state: 'pending' } }), false)
  assert.equal(openAsk({ id: 'x', kind: 'approval' }), false)
})

const done = (id) => ({ ...text(id), done: true })
const range = (from, to) => Array.from({ length: to - from }, (_, i) => done('i' + (from + i)))

/** What the page has: items from start on, after those from further back (early). */
const loaded = (items, start, early = []) => ({ items: [...early, ...items], start, early: early.length })
const doneAsk = (id, state = 'pending') => ({ id, kind: 'done_ask', done: true, doneAsk: { state, issues: [] } })

check('requests to mark issues Done: those still open, oldest first, wherever they are', () => {
  const items = [doneAsk('d1'), ...range(100, 110), doneAsk('d2', 'confirmed'), doneAsk('d3'), text('x'), doneAsk('d4', 'declined'), ask('a'), doneAsk('d5')]
  assert.deepEqual(ids(openDoneAsks(items)), ['d1', 'd3', 'd5'])
  assert.deepEqual(openDoneAsks(range(0, 3)), [])
  assert.deepEqual(openDoneAsks([{ id: 'x', kind: 'done_ask' }]), [])
})

check('… the same list while the agent writes, another once one changes', () => {
  const items = [doneAsk('d1'), doneAsk('d2'), text('x')]
  const was = openDoneAsks(items)
  assert.equal(openDoneAsks([...items.slice(0, 2), { ...items[2], text: 'more' }, text('y')], was), was)
  assert.deepEqual(ids(openDoneAsks([doneAsk('d1', 'declined'), ...items.slice(1)], was)), ['d2'])
  const again = [{ ...items[0] }, ...items.slice(1)]
  assert.equal(openDoneAsks(again, was)[0], again[0])
})

check('a request to mark issues Done stays where Home asked, answered or not', () => {
  for (const state of ['pending', 'confirmed', 'declined']) {
    const t = arrange([text('a'), doneAsk('d', state), text('b')])
    assert.deepEqual(ids(t.top), ['a', 'd', 'b'])
    assert.deepEqual(t.asks, [])
  }
})

check('from further back than the page: not in the timeline until the messages around it are', () => {
  for (const it of [doneAsk('x'), doneAsk('x', 'confirmed'), ask('x', undefined, 'answered')]) assert.deepEqual(ids(arrange([it, ...range(100, 103)], 1).top), ['i100', 'i101', 'i102'])
  // An approval still open is at the end, as ever.
  const t = arrange([ask('a'), doneAsk('d'), ...range(100, 102)], 2)
  assert.deepEqual(ids(t.asks), ['a'])
  assert.deepEqual(ids(t.top), ['i100', 'i101'])
})

check('earlier messages come: each item once, in its place', () => {
  // d1 is between 10 and 11, d2 between 60 and 61; the page has 100 on.
  let t = loaded(range(100, 400), 100, [doneAsk('d1'), doneAsk('d2')])
  t = prepend(t, [...range(50, 61), doneAsk('d2'), ...range(61, 100)], 50)
  assert.deepEqual(ids(t.items), ['d1', ...ids(range(50, 61)), 'd2', ...ids(range(61, 400))])
  assert.deepEqual([t.start, t.early], [50, 1])
  assert.deepEqual(ids(arrange(t.items, t.early).top).slice(0, 12), [...ids(range(50, 61)), 'd2'])
  assert.deepEqual(ids(openDoneAsks(t.items)), ['d1', 'd2'])
  t = prepend(t, [...range(0, 11), doneAsk('d1'), ...range(11, 50)], 0)
  assert.deepEqual(ids(t.items), [...ids(range(0, 11)), 'd1', ...ids(range(11, 61)), 'd2', ...ids(range(61, 400))])
  assert.deepEqual([t.start, t.early], [0, 0])
})

check('earlier messages come: one answered since they were asked for stays answered', () => {
  const t = prepend(loaded(range(100, 400), 100, [doneAsk('d', 'confirmed')]), [doneAsk('d'), ...range(1, 100)], 0)
  assert.equal(t.items[0].doneAsk.state, 'confirmed')
  assert.deepEqual(openDoneAsks(t.items), [])
})

check('connected again: the earlier items on the page stay above the latest', () => {
  // 100…399 loaded, 0…99 not; meanwhile 40 more came.
  const t = rejoin(loaded(range(100, 400), 100), loaded(range(140, 440), 140))
  assert.deepEqual(ids(t.items), ids(range(100, 440)))
  assert.equal(t.start, 100)
  assert.equal(t.stale, undefined)
})

check('connected again: items are as the server has them now', () => {
  const now = range(140, 440).map((it) => (it.id === 'i399' ? { ...it, text: 'finished' } : it))
  assert.equal(rejoin(loaded([...range(100, 399), text('i399')], 100), loaded(now, 140)).items[299].text, 'finished')
})

check('connected again: an open request from before the snapshot keeps its place', () => {
  for (const [it, server] of [[ask('a'), 'now'], [doneAsk('a'), 'now'], [ask('a'), 'from before early']]) {
    const cur = [...range(100, 110), it, ...range(111, 400)]
    const snap = server === 'now' ? loaded(range(140, 440), 140, [it]) : loaded([it, ...range(140, 440)], 140)
    const t = rejoin(loaded(cur, 100), snap)
    assert.equal(t.items[10].id, 'a')
    assert.equal(ids(t.items).filter((id) => id === 'a').length, 1)
    assert.equal(t.early, 0)
    assert.equal(t.stale, undefined)
  }
})

check('connected again: requests from further back than the page are those still open', () => {
  // d1 was answered meanwhile; d3, at the snapshot's very start, is new.
  const cur = loaded(range(100, 400), 100, [doneAsk('d1'), doneAsk('d2')])
  const t = rejoin(cur, loaded([...range(140, 400), doneAsk('d3'), ...range(400, 440)], 140, [doneAsk('d2')]))
  assert.deepEqual(ids(t.items), ['d2', ...ids(range(100, 400)), 'd3', ...ids(range(400, 440))])
  assert.deepEqual([t.start, t.early, t.stale], [100, 1, undefined])
  assert.deepEqual(ids(openDoneAsks(t.items)), ['d2', 'd3'])
})

check('connected again: an earlier item that wasn’t finished has to be read again', () => {
  for (const it of [tool('x'), { ...tool('x'), done: true }, ask('x'), text('x'), doneAsk('x')]) assert.equal(rejoin(loaded([...range(100, 110), it, ...range(111, 400)], 100), loaded(range(140, 440), 140)).stale, 'x')
  assert.equal(settled(doneAsk('x', 'confirmed')), true)
})

check('connected again, too much later or with nothing earlier: only the latest', () => {
  assert.equal(rejoin(loaded(range(100, 400), 100), loaded(range(450, 750), 450)), null)
  assert.equal(rejoin(loaded(range(100, 400), 100), loaded(range(100, 400), 100)), null)
  assert.equal(rejoin(loaded(range(140, 400), 100, [doneAsk('d')]), loaded(range(140, 440), 140, [doneAsk('d')])), null)
  assert.equal(rejoin(loaded([], 0), loaded([], 0)), null)
})

// Scrolling from y to y, in a timeline whose end is at 1000 and whose open
// request (if any) rests at ask.
const scrolled = (was, from, to, ask = 1000) => followsAfter(was, placeAt(from, ask, 1000), placeAt(to, ask, 1000))

check('scrolled up from the end, however little: no longer followed', () => {
  assert.equal(scrolled('end', 1000, 998), false)
  assert.equal(scrolled('end', 1000, 960), false)
  assert.equal(scrolled(false, 960, 955), false)
})

check('scrolled down to the end, or nearly: followed', () => {
  assert.equal(scrolled(false, 900, 950), 'ask')
  assert.equal(scrolled(false, 900, 930), false)
  assert.equal(scrolled(false, 940, 1000), 'ask')
})

check('pulled past the end, as iOS lets one: still at the end', () => {
  assert.equal(scrolled('end', 1000, 1040), 'ask')
  assert.equal(scrolled('end', 1040, 1010), 'ask')
})

check('at an open request: let go when one reads on in it, or goes back up', () => {
  assert.equal(scrolled('ask', 700, 700, 700), 'ask')
  assert.equal(scrolled('ask', 700, 720, 700), false)
  assert.equal(scrolled('ask', 700, 680, 700), false)
  assert.equal(scrolled(false, 780, 740, 700), 'ask')
  assert.equal(scrolled(false, 900, 960, 700), 'end')
})

check('not scrolled by the user: goes on as it was', () => {
  // It grew by 300 since: the timeline hasn't followed yet.
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(1000, 1300, 1300)), 'end')
  assert.equal(followsAfter(false, placeAt(990, 1000, 1000), placeAt(990, 1000, 1000)), false)
})

check('kept in place by the browser as something above grew: not taken for scrolling to the end', () => {
  assert.equal(followsAfter(false, placeAt(950, 1000, 1000), placeAt(1150, 1200, 1200)), false)
})

check('moved by the browser as it grew, before the timeline followed: goes on following', () => {
  assert.equal(followsAfter('ask', placeAt(700, 700, 1000), placeAt(900, 1700, 2000)), 'ask')
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(1200, 1900, 1900)), 'end')
  // Up is the user, also then.
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(990, 1100, 1100)), false)
  // Rows above went, and more came at the end: the browser scrolled up by as
  // much, and what is on screen stayed.
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(700, 1100, 1100), 0), 'end')
  assert.equal(followsAfter('ask', placeAt(700, 700, 1000), placeAt(400, 500, 1100), -0.6), 'ask')
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(700, 1100, 1100), -1.4), 'end')
  // The same as a finger pulled it down by 20: that moved with it.
  assert.equal(followsAfter('end', placeAt(1000, 1000, 1000), placeAt(680, 1100, 1100), 20), false)
  // However slowly: a pixel at a time.
  assert.equal(followsAfter('end', placeAt(999, 1000, 1000), placeAt(998, 1000, 1000), 1), false)
  assert.equal(followsAfter('end', placeAt(999, 1000, 1000), placeAt(996, 1000, 1000), 3), false)
})

check('a mark that turns stands still off screen, and turns again back on it', async () => {
  const made = []
  globalThis.IntersectionObserver = class {
    seen = new Set()
    constructor(tell) { (this.tell = tell), made.push(this) }
    observe(el) { this.seen.add(el) }
    unobserve(el) { this.seen.delete(el) }
  }
  const { stillOffScreen } = await load('offScreen.ts')
  const mark = () => {
    const c = new Set()
    return { still: () => c.has('off-screen'), classList: { toggle: (x, on) => (on ? c.add(x) : c.delete(x)) } }
  }
  const [a, b] = [mark(), mark()]
  const done = stillOffScreen(a)
  stillOffScreen(b)
  assert.equal(made.length, 1) // one observer for all of them
  assert.equal(a.still(), false)
  made[0].tell([{ target: a, isIntersecting: false }, { target: b, isIntersecting: true }])
  assert.deepEqual([a.still(), b.still()], [true, false])
  made[0].tell([{ target: a, isIntersecting: true }])
  assert.equal(a.still(), false)
  done()
  assert.deepEqual([...made[0].seen], [b])
  // Spinners ask for it, and the styles do it.
  const read = (f) => fs.readFileSync(path.resolve(import.meta.dirname, '../src', f), 'utf8')
  assert.match(read('components/icons.tsx'), /stillOffScreen\(el\.current!\)/)
  assert.match(read('styles.css'), /\.spinner\.off-screen \{\s*animation-play-state: paused;/)
})

check('a new row doesn’t have the browser work out the styles of all the others', () => {
  // (Chromium does, for all that follows an element that comes in and all that
  // is in it, where a rule for what follows something could be about it:
  // `.x > * + *` for all of the page, `li + li` for every list in it, `.it + .it`
  // for every row. For one message above 1,200 rows, 12 ms on a fast computer.
  // `li:not(:first-child)` is only about the list something comes into.)
  const costly = (css) => {
    const selectors = css.replace(/\/\*[\s\S]*?\*\//g, '').match(/[^{};]+(?=\{)/g) || []
    const parts = selectors.filter((x) => !x.trim().startsWith('@')).flatMap((x) => x.replace(/:(nth-[\w-]+)\([^()]*\)/g, ':$1').split(','))
    // What stands before a + or ~ has to have a class or the like, and not a row's; what stands after it, a name.
    return parts.map((x) => x.trim()).filter((x) => [...x.matchAll(/([^\s>+~]*)\s*[+~]\s*([^\s>+~]*)/g)].some(([, a, b]) => !/[.#[]|:checked/.test(a.replace(/^:has\($/, '.')) || /\.it\b/.test(a) || !/[\w-]/.test(b.replace(/:.*/, ''))))
  }
  assert.deepEqual(costly('/* a + * */ .a > * + * { b: c } .a ~ :hover {} .a + .b:hover, li + li {} .a:nth-child(2n + 1) {} .it-tool + .b, .a:has(+ .b) {} @media (min-width: calc(1px + 2px)) { .c + * { d: e } input:checked + .f { g: h } }'), ['.a > * + *', '.a ~ :hover', 'li + li', '.it-tool + .b', '.c + *'])
  for (const f of ['styles.css', 'themes.css']) assert.deepEqual(costly(fs.readFileSync(path.resolve(import.meta.dirname, '../src', f), 'utf8')), [], f)
})

check('of a conversation I leave, its latest items stay, and the requests from further back still open', () => {
  const l = (from, n) => Array.from({ length: n }, (_, i) => text('t' + (from + i)))
  const cur = { items: [ask('far'), ...l(100, 200)], start: 100, early: 1 }
  assert.equal(lastOf(cur, 200), cur)
  const open = { ...cur, items: [...cur.items.slice(0, 11), ask('here'), ask('was', undefined, 'answered'), ...cur.items.slice(13)] }
  const kept = lastOf(open, 100)
  assert.deepEqual([kept.start, kept.early, kept.items.length], [200, 2, 102])
  assert.deepEqual(ids(kept.items).slice(0, 3), ['far', 'here', 't200'])
  // As the server says it, 20 messages later: nothing above goes.
  const now = rejoin(kept, { items: [ask('far'), ...l(220, 100)], start: 220, early: 1 })
  assert.deepEqual([now.start, now.early, now.items.length], [200, 1, 121])
  assert.deepEqual(ids(now.items).slice(0, 2), ['far', 't200'])
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
if (failed) {
  console.error(`timeline-check: ${failed} of ${cases.length} failed`)
  process.exit(1)
}
console.log(`timeline-check: ${cases.length} cases ok`)
