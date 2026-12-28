// Checks what the sidebar folds away above its list (src/components/
// Sidebar.tsx, HomeRows.tsx), and that it still shows there what I am on and
// what waits for me: the tools under "Tools (n)", not when they are only one
// or two, and my Homes in paddocks at the end of Home's row, with or without
// a Home outside them. Each fold is a button that says whether it is open and
// what it opens, is in no link, and is remembered on the device. On a phone,
// More lists every tool.
// In Node, as render-check.mjs.
//   node scripts/side-menu-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'
import { nextFrame, page } from './page.mjs'

// What the page keeps on the device.
const kept = new Map()
globalThis.localStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) }
globalThis.fetch = () => new Promise(() => {})

const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { screens } = await vite.ssrLoadModule('/src/modules.ts')
const { paddocksOpen } = await vite.ssrLoadModule('/src/components/HomeRows.tsx')
const { listTab, Sidebar } = await vite.ssrLoadModule('/src/components/Sidebar.tsx')
const { MorePage } = await vite.ssrLoadModule('/src/components/More.tsx')
const { h, render } = await import('preact')

const at = { createdAt: 1, updatedAt: 1 }
const project = (id, more) => ({ id, name: id, path: '/srv/' + id, runtime: 'container', ...at, ...more })
const HOME = project('home', { name: 'Home', home: true })
const inPaddock = (id) => project('home-' + id, { name: 'Home', home: true, paddock: id })
const paddock = (id) => ({ id, name: id, ownerUser: 'u1', ...at })
const session = (id, projectId, status) => ({ id, projectId, status, title: id, agent: 'claude', mode: 'default', cwd: '/srv', owner: 'u1', ...at })
const tool = (id) => ({ path: id, label: () => id, note: () => id + ' says', view: () => null })

/** The page as this state has it. */
async function draw({ room = true, tools = [], home = true, paddocks = [], sessions = [], at: r = { name: 'schedules' } }, What = Sidebar) {
  screens.value = tools.map(tool)
  store.applyState({ me: { id: 'u1', name: 'alice' }, projects: [...(home ? [HOME] : []), ...paddocks.map(inPaddock), project('app')], paddocks: paddocks.map(paddock), sessions, roomDefault: room })
  store.route.value = { query: new URLSearchParams(), ...r }
  const el = page.createElement('div')
  render(h(What), el)
  await nextFrame()
  return el
}
const first = (el, sel) => el.querySelectorAll(sel)[0]
const rows = (el, sel) => el.querySelectorAll(sel).map((x) => x.textContent)
/** The tools' rows: those under the fold, or all below Schedules. */
const tools = (el) => (first(el, '.side-nav') || el).querySelectorAll('.sched-row').filter((x) => x.localName === 'a' && !/^#\/(issues|schedules)$/.test(x.getAttribute('href'))).map((x) => x.getAttribute('href').slice(2))
const press = async (el) => (el.dispatch('click'), nextFrame())
/** A fold's button: outside any link, and it names what it opens. */
function isFold(el, b, open) {
  assert.equal(b.localName, 'button')
  assert.equal(b.getAttribute('type'), 'button')
  assert.equal(b.getAttribute('aria-expanded'), String(open))
  assert.ok(el.all((x) => x.getAttribute('id') === b.getAttribute('aria-controls')).length === 1, 'what it opens is there, folded or not')
  for (let n = b.parentNode; n; n = n.parentNode) assert.notEqual(n.localName, 'a')
}

// (The session list has a part for Home itself, once there are conversations with one.)
listTab.value = 'projects'

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('no tools, one or two: as they are, nothing to open', async () => {
  for (const [state, want] of [
    [{ room: false }, []],
    [{}, ['room']],
    [{ tools: ['a'] }, ['room', 'a']],
    [{ room: false, tools: ['a', 'b'] }, ['a', 'b']],
  ]) {
    const el = await draw(state)
    assert.deepEqual(tools(el), want)
    assert.equal(first(el, '.tools-head'), undefined)
  }
})

check('three tools or more are folded, and the device remembers them opened', async () => {
  const state = { tools: ['a', 'b'] }
  let el = await draw(state)
  let head = first(el, '.tools-head')
  assert.equal(head.textContent, 'Tools (3)')
  assert.equal(head.getAttribute('title'), 'Room · a · b')
  isFold(el, head, false)
  assert.deepEqual(tools(el), [])
  await press(head)
  isFold(el, head, true)
  assert.deepEqual(tools(el), ['room', 'a', 'b'])
  assert.equal(kept.get('collie.tools'), '1')
  el = await draw(state)
  head = first(el, '.tools-head')
  assert.deepEqual(tools(el), ['room', 'a', 'b'])
  await press(head)
  assert.deepEqual(tools(el), [])
  assert.equal(kept.get('collie.tools'), '0')
})

check('folded, the tool I am on still shows, marked, and only that one', async () => {
  for (const [id, r] of [['room', { name: 'room' }], ['b', { name: 'module', id: 'b' }]]) {
    const el = await draw({ tools: ['a', 'b'], at: r })
    isFold(el, first(el, '.tools-head'), false)
    assert.deepEqual(tools(el), [id])
    const on = first(el, '.side-nav').querySelectorAll('.active')
    assert.deepEqual(on.map((x) => [x.getAttribute('href'), x.getAttribute('aria-current')]), [['#/' + id, 'page']])
  }
})

check('paddocks open at the end of Home’s row; folded, those that wait for me and the one I am in show', async () => {
  const state = { paddocks: ['acme', 'globex', 'initech'], sessions: [session('s1', 'home-globex', 'waiting')], at: { name: 'project', id: 'home-initech' } }
  const el = await draw(state)
  const box = first(el, '.home-box')
  const head = first(box, '.pd-fold-head')
  assert.equal(head.textContent, 'Paddocks 3')
  assert.equal(head.parentNode, first(box, '.home-row').parentNode)
  isFold(el, head, false)
  assert.deepEqual(rows(box, '.pd-row'), ['globex', 'initech'])
  await press(head)
  isFold(el, head, true)
  assert.deepEqual(rows(box, '.pd-row'), ['acme', 'globex', 'initech'])
  assert.equal(kept.get('collie.paddocks'), '1')
  paddocksOpen.value = false
})

check('without paddocks Home is a row alone; paddocks without a Home have a line of their own', async () => {
  assert.equal(rows(await draw({}), '.pd-fold-head').length, 0)
  const el = await draw({ home: false, paddocks: ['acme'], at: { name: 'project', id: 'home-acme' } })
  assert.equal(rows(el, '.home-row').length, 0)
  assert.deepEqual(rows(el, '.pd-fold-head'), ['Paddocks (1)'])
  isFold(el, first(el, '.pd-fold-head'), false)
  assert.deepEqual(rows(el, '.pd-row'), ['acme'])
  assert.equal(rows(await draw({ home: false }), '.home-box').length, 0)
})

check('a phone’s More lists every tool, with nothing to open', async () => {
  const el = await draw({ tools: ['a', 'b', 'c'], at: { name: 'more' } }, MorePage)
  assert.deepEqual(tools(el), ['room', 'a', 'b', 'c'])
  assert.equal(first(el, '.tools-head'), undefined)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    failed++
    console.error(`FAIL ${name}\n  ${String(e.stack || e.message).split('\n').slice(0, 12).join('\n  ')}`)
  }
}
await vite.close()
if (failed) process.exit(1)
console.log(`side-menu-check: ${cases.length} cases ok`)
process.exit(0)
