// Fails when a time in the web UI would stand still while the page stays
// open: when a source file writes one with ago() or until() (src/util.ts)
// itself, and not through src/components/Ago.tsx. Those that may are listed
// below, each with why. Then checks that component: a time and the sentence
// it is in go on by themselves, and only they are drawn again, and only when
// they say something else.
// In Node, as render-check.mjs.
//   node scripts/ago-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { createServer } from 'vite'
import { nextFrame, page } from './page.mjs'

/** Who may write a time itself, how many times, and why. */
const MAY = {
  'components/Ago.tsx': [0, 'is what the others use'],
  'components/Files.tsx': [1, 'a tooltip: an attribute, for which each of the folder’s rows would have to be drawn again'],
  'components/PaddockBring.tsx': [1, 'in a role="status": it would be read out again each minute'],
  'components/Usage.tsx': [2, 'its bars go on with the clock, and all of it is drawn again for them'],
}

const root = path.resolve(import.meta.dirname, '..')
const src = path.join(root, 'src')
const cases = []
const check = (name, fn) => cases.push([name, fn])

check('no time stands still', () => {
  const wrong = []
  for (const f of fs.readdirSync(src, { recursive: true })) {
    if (!/\.tsx?$/.test(f) || f === 'util.ts') continue
    const name = f.split(path.sep).join('/')
    const text = fs.readFileSync(path.join(src, f), 'utf8')
    const from = [...text.matchAll(/import\s*\{([^}]*)\}\s*from\s*'[^']*\/util'/g)].flatMap((m) => m[1].split(',').map((x) => x.trim()))
    const has = from.some((x) => /^(ago|until)\b/.test(x))
    const lines = has ? text.split('\n').flatMap((l, i) => [...l.matchAll(/(?<![.\w])(ago|until)\(/g)].map(() => i + 1)) : []
    const [n, why] = MAY[name] || [0]
    if (has && !why) wrong.push(`src/${name}:${lines[0] || 1}: a time that stands still while the page stays open. Write it with <Ago> or <Until> (components/Ago.tsx), or say in scripts/ago-check.mjs why it may.`)
    else if (lines.length !== n) wrong.push(`src/${name}: ago() or until() ${lines.length} times (lines ${lines}), and scripts/ago-check.mjs knows of ${n}: ${why}.`)
  }
  assert.deepEqual(wrong, [])
})

globalThis.fetch = () => new Promise(() => {})
const vite = await createServer({ root, logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { clock } = store
const { lang } = await vite.ssrLoadModule('/src/i18n.ts')
const { Ago, Until } = await vite.ssrLoadModule('/src/components/Ago.tsx')
const { ProjectPage } = await vite.ssrLoadModule('/src/components/Projects.tsx')
const { h, options, render } = await import('preact')

const NOW = Date.UTC(2026, 5, 15, 9)
const MIN = 60_000
const setNow = async (ms) => {
  Date.now = () => ms
  clock.value = ms
  await nextFrame()
}
/** The components drawn while fn runs. */
async function drawn(fn) {
  const names = []
  const was = options.__r
  options.__r = (v) => (names.push(v.type.displayName || v.type.name), was?.(v))
  try {
    await fn()
  } finally {
    options.__r = was
  }
  return names
}
let last
async function draw(what) {
  if (last) render(null, last) // (or it would be drawn again, too)
  lang.value = 'en'
  await setNow(NOW)
  const el = (last = page.createElement('div'))
  function Page() {
    return what()
  }
  const again = async () => (render(h(Page), el), nextFrame())
  await again()
  return { el, again }
}

check('a time and the sentence it is in go on, and nothing else is drawn', async () => {
  const { el } = await draw(() => [h(Ago, { at: NOW - 3 * MIN }), ', ', h(Ago, { at: NOW - 5 * MIN, says: (time) => `updated ${time} by alice` }), ', ', h(Until, { at: NOW + 9 * MIN, says: (time) => `ends in ${time}` })])
  assert.equal(el.textContent, '3m, updated 5m by alice, ends in 9m')
  assert.deepEqual(await drawn(() => setNow(NOW + 2 * MIN)), ['Ago', 'Ago', 'Until'])
  assert.equal(el.textContent, '5m, updated 7m by alice, ends in 7m')
})

check('one that says the same is not drawn', async () => {
  const { el } = await draw(() => [h(Ago, { at: NOW - 3 * 3600_000 }), h(Ago, { at: NOW - 50 * 3600_000, says: (time) => ', seen ' + time })])
  assert.equal(el.textContent, '3h, seen 2d')
  assert.deepEqual(await drawn(() => setNow(NOW + 2 * MIN)), [])
  assert.equal(el.textContent, '3h, seen 2d')
})

check('it says what is around it now, and it in the language now', async () => {
  let by = 'alice'
  let at = NOW - 3 * MIN
  const { el, again } = await draw(() => {
    const who = by
    return h(Ago, { at, says: (time) => `${time}, ${who}` })
  })
  assert.equal(el.textContent, '3m, alice')
  by = 'bob'
  await again()
  assert.equal(el.textContent, '3m, bob')
  at = NOW
  await again()
  assert.equal(el.textContent, 'now, bob')
  lang.value = 'ja'
  await nextFrame()
  assert.equal(el.textContent, 'たった今, bob')
})

check('a long list: a tick draws the times that say something else, a change its own row', async () => {
  const at = { createdAt: 1, updatedAt: 1 }
  const session = (id, ago, more) => ({ id, projectId: 'app', status: 'idle', title: id, agent: 'claude', mode: 'default', cwd: '/srv/app', owner: 'u1', createdAt: 1, updatedAt: NOW - ago, ...more })
  const sessions = [session('new', 3 * MIN), ...Array.from({ length: 50 }, (_, i) => session('s' + i, 26 * 3600_000 + i))]
  store.applyState({ me: { id: 'u1', name: 'alice' }, projects: [{ id: 'app', name: 'app', path: '/srv/app', runtime: 'host', ...at }], sessions })
  store.route.value = { name: 'project', id: 'app', query: new URLSearchParams() }
  const { el } = await draw(() => h(ProjectPage, { id: 'app' }))
  const times = () => el.querySelectorAll('.sw-hide').map((x) => x.textContent)
  assert.deepEqual(times().slice(0, 2), ['3m', '1d'])
  assert.deepEqual(await drawn(() => setNow(NOW + 2 * MIN)), ['Ago'])
  assert.deepEqual(times().slice(0, 2), ['5m', '1d'])
  const s7 = session('s7', 26 * 3600_000 + 7, { preview: 'Done.' })
  const names = await drawn(() => ((store.sessions.value = store.sessions.value.map((s) => (s.id === 's7' ? s7 : s))), nextFrame()))
  assert.equal(names.filter((x) => x === 'ProjectSession').length, 1, 'rows drawn again')
  assert.match(el.textContent, /Done\./)
})

let bad = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    bad++
    console.error(`FAIL ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
await vite.close()
if (bad) process.exit(1)
console.log(`ago: ${cases.length} cases ok`)
process.exit(0)
