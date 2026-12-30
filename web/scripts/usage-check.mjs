// Checks how old plan usage figures are said to be, and the pace worked out
// from them (src/usagePace.ts): as of when they came in, not now; and whose
// plans are shown, by what names (src/usagePlans.ts)
// (Vite strips their types, as not every Node can). Then the sidebar's own
// (src/components/Usage.tsx), drawn in Node as in render-check.mjs: its bars,
// and at the press of a button a line for each plan, which the device
// remembers. How they are laid out is in usage-browser-check.mjs.
//   node scripts/usage-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { createServer, transformWithOxc } from 'vite'
import { nextFrame, page } from './page.mjs'

const load = async (name) => {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { pace, paceMaxAge, takenAt, accountTakenAt, isStale } = await load('usagePace.ts')
const { lineWindows, plansOf, sessionPlan } = await load('usagePlans.ts')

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

check('a plan’s line: five hours and a week, a model’s only from 70%, else what there is', () => {
  const line = (...ws) => lineWindows(ws.map(([id, pct]) => ({ id, pct }))).map((w) => w.id)
  assert.deepEqual(line(['five_hour', 1], ['seven_day', 2], ['seven_day_opus', 69.9], ['seven_day_sonnet', 70]), ['five_hour', 'seven_day', 'seven_day_sonnet'])
  assert.deepEqual(line(['primary', 1], ['secondary', 2], ['x:primary', 5], ['x:secondary', 95]), ['primary', 'secondary', 'x:secondary'])
  assert.deepEqual(line(['seven_day', 2], ['seven_day_opus', 3]), ['seven_day'])
  assert.deepEqual(line(['seven_day_opus', 3], ['seven_day_sonnet', 4], ['seven_day_overage_included', 5]), ['seven_day_opus', 'seven_day_sonnet'])
  assert.deepEqual(line(['seven_day_opus', 3]), ['seven_day_opus'])
})

// ---------------------------------------------------------------- the sidebar's

// What the page keeps on the device.
const kept = new Map()
globalThis.localStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) }
const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const { h, render } = await import('preact')

/** The page loaded anew, with this usage, in this language. */
async function reload(usage, lang = 'en') {
  kept.set('collie.lang', lang)
  vite.moduleGraph.invalidateAll()
  const store = await vite.ssrLoadModule('/src/store.ts')
  const { SideUsage, UsagePanel } = await vite.ssrLoadModule('/src/components/Usage.tsx')
  store.usage.value = usage
  const draw = async (What) => {
    const el = page.createElement('div')
    render(h(What), el)
    await nextFrame()
    return el
  }
  return { side: await draw(SideUsage), more: await draw(UsagePanel) }
}
const all = (el, sel) => el.querySelectorAll(sel)
const attr = (els, k) => els.map((x) => x.getAttribute(k))
const press = async (el) => (el.dispatch('click'), nextFrame())
/** Each line: its name, its gauges as they read, and which have the mark. */
const lines = (el) => all(el, '.ul-row').map((r) => [r.getAttribute('title').split('\n')[0], ...all(r, '.ul-fig').map((f) => f.all((x) => /\b(ul-label|ul-pct)\b/.test(x.getAttribute('class'))).map((x) => x.textContent).join(' ') + (all(f, '.ul-warn').length ? ' !' : ''))])

const real = Date.now()
const win = (id, pct, left, more) => ({ id, pct, resetsAt: real + left, ...more })
const claude = (account, name, windows, age = 0) => ({ ['claude:' + account]: { agent: 'claude', account, name, windows, updatedAt: real - age } })
const USAGE = {
  // Used up at this pace: the week, not the five hours.
  ...claude('1', 'Work', [win('five_hour', 12, 2 * H), win('seven_day', 78, 3 * D), win('seven_day_opus', 92, H)]),
  // Old, and a model's week, not on the line, that will be used up.
  ...claude('2', 'Home', [win('five_hour', 4, 2 * H), win('seven_day', 20, 3 * D), win('seven_day_sonnet', 65, 3 * D)], 3 * H),
  codex: { agent: 'codex', windows: [win('primary', 0, H, { mins: 300 }), win('secondary', 71, D, { mins: 10080 })], updatedAt: real },
}

check('bars until the button is pressed, a line for each plan then, and after a reload', async () => {
  let { side, more } = await reload(USAGE)
  const bars = side.querySelectorAll('.usage-panel')[0].textContent
  assert.equal(all(side, '.ul-row').length, 0)
  let [button] = all(side, '.u-toggle')
  assert.equal(button.localName, 'button')
  assert.deepEqual(attr([button], 'aria-expanded'), ['true'])
  assert.deepEqual(attr([button], 'aria-label'), ['Usage details'])
  assert.equal(side.all((x) => x.getAttribute('id') === button.getAttribute('aria-controls')).length, 1)
  await press(button)
  assert.deepEqual(attr(all(side, '.u-toggle'), 'aria-expanded'), ['false'])
  assert.equal(all(side, '.u-toggle')[0], button) // (the same one: the focus stays on it)
  assert.equal(all(side, '.usage-panel').length, 0)
  assert.deepEqual(lines(side), [['Claude · Home', '5h 4%', 'Wk 20%'], ['Claude · Work', '5h 12%', 'Wk 78% !', 'Opus 92%'], ['Codex', '5h 0%', 'Wk 71%']])

  ;({ side, more } = await reload(USAGE, 'ja'))
  assert.deepEqual(lines(side)[1], ['Claude · Work', '5h 12%', '週 78% !', 'Opus 92%'])
  // A phone's More has the bars all the same, and no button.
  assert.deepEqual([all(more, '.usage-panel').length, all(more, '.ul-row').length, all(more, '.u-toggle').length], [1, 0, 0])
  await press(all(side, '.u-toggle')[0])
  ;({ side } = await reload(USAGE))
  assert.equal(side.querySelectorAll('.usage-panel')[0].textContent, bars)
  // A click on a line brings the bars back too, and is remembered.
  await press(all(side, '.u-toggle')[0])
  await press(all(side, '.ul-pct')[0])
  assert.equal(all(side, '.usage-panel').length, 1)
  ;({ side } = await reload(USAGE))
  assert.equal(all(side, '.usage-panel').length, 1)
})

check('in short, a gauge for each figure: as full, colored and marked as its bar', async () => {
  kept.set('collie.usage', 'short')
  const { side, more } = await reload({
    ...USAGE,
    ...claude('3', 'Zero', [win('five_hour', 0, 2 * H), win('seven_day', 130, 3 * D)]),
  })
  const width = (el) => (typeof el.style.width === 'string' ? el.style.width : undefined)
  const gauges = all(side, '.ul-fig').map((f) => [f.all((x) => x.localName === 'i').map(width)[0], f.all((x) => x.localName === 'b').map((x) => /[\d.]+%/.exec(x.style.left)[0])[0], f.classes.find((c) => c === 'mid' || c === 'hi')])
  // The bars of the same windows, without the one that is not on the line.
  const bars = all(more, '.ubar').map((b) => [b.all((x) => x.localName === 'i').map(width)[0], b.all((x) => x.localName === 'b').map((x) => x.style.left)[0], b.classes.find((c) => c === 'mid' || c === 'hi')])
  assert.equal(bars.length, gauges.length + 1)
  assert.deepEqual(gauges, bars.filter(([w]) => w !== '65%'))
  assert.deepEqual(gauges.at(-3)[0], '100%') // (never past its end)
  // Read out: the window, its figure, then the warning, whatever the order on screen.
  const [, week] = all(all(side, '.ul-row')[1], '.ul-fig')
  assert.deepEqual(week.children.filter((x) => x.localName === 'span').map((x) => x.getAttribute('class')), ['ul-label', 'ul-pct', 'ul-warn'])
})

check('in short, the colors of the bars, and what will be used up in words', async () => {
  kept.set('collie.usage', 'short')
  const { side, more } = await reload(USAGE)
  const [home, work, codex] = all(side, '.ul-row')
  assert.deepEqual(attr(all(work, '.ul-fig'), 'class'), ['ul-fig', 'ul-fig mid', 'ul-fig hi'])
  assert.deepEqual(attr(all(codex, '.ul-fig'), 'class'), ['ul-fig', 'ul-fig mid'])
  // The words of the warning under the bar, for the pointer and for screen readers.
  const said = all(more, '.u-pace').map((x) => x.textContent.replace('(', ' ('))
  const [mark] = all(work, '.ul-warn')
  assert.match(mark.getAttribute('title'), /^At this pace, the limit is reached .+ \(\d+d before it resets\)$/)
  assert.ok(said.includes(mark.getAttribute('title')))
  assert.deepEqual([mark.getAttribute('role'), mark.getAttribute('aria-label')], ['img', mark.getAttribute('title')])
  assert.ok(all(work, '.ul-fig')[1].getAttribute('title').startsWith(mark.getAttribute('title') + '\nWeek: 78% used · resets '))
  // One that is not on the line: by the plan's name, saying which.
  const [other] = all(all(home, '.ul-who')[0], '.ul-warn')
  assert.match(other.getAttribute('title'), /^Sonnet: At this pace, /)
  assert.equal(all(side, '.ul-warn').length, 2)
})

check('in short, old figures look it, and say as of when', async () => {
  kept.set('collie.usage', 'short')
  const { side } = await reload(USAGE)
  const [home, work] = all(side, '.ul-row')
  for (const f of all(home, '.ul-fig')) {
    assert.ok(f.classes.includes('old'))
    assert.match(f.getAttribute('title'), /\nAs of 3h ago\nUpdated /)
  }
  assert.match(home.getAttribute('title'), /^Claude · Home\nAs of 3h ago · Updated /)
  assert.match(all(home, '.sr-only').at(-1).textContent, /^As of 3h ago/)
  assert.deepEqual([all(work, '.old').length, all(work, '.sr-only').length], [0, 1])
  assert.equal(work.getAttribute('title'), 'Claude · Work')
})

check('in short, two plans of the same name say whose they are, and a model’s windows which is which', async () => {
  kept.set('collie.usage', 'short')
  const { side } = await reload({
    ...claude('1', 'Work', [win('five_hour', 5, 2 * H)]),
    codex: { agent: 'codex', name: 'Work', windows: [win('x:primary', 75, H, { label: 'Some-Model', mins: 300 }), win('x:secondary', 92, H, { label: 'Some-Model', mins: 10080 })], updatedAt: real },
  })
  assert.deepEqual(lines(side), [['Claude · Work', '5h 5%'], ['Codex · Work', 'Some-Model 5h 75%', 'Some-Model Wk 92%']])
  assert.deepEqual(all(side, '.ul-who').map((x) => x.textContent), ['Claude Work', 'Codex Work']) // (for screen readers)
})

check('no plan: nothing, not even the button', async () => {
  for (const how of ['short', 'full']) {
    kept.set('collie.usage', how)
    assert.equal((await reload({})).side.childNodes.length, 0)
  }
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
await vite.close()
if (failed) {
  console.error(`usage-check: ${failed} of ${cases.length} failed`)
  process.exit(1)
}
console.log(`usage-check: ${cases.length} cases ok`)
process.exit(0)
