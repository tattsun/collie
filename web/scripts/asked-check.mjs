// Checks that the cards of approvals and questions show all that is asked
// (src/asked.ts, src/components/AskDetail.tsx): every argument, how much of
// a long one is left out, characters one can't see, that a part is masked,
// and that part for the session's owner once they ask for it, and that an
// answer goes by what the timeline has. In Node, with the little of a page
// that Preact asks for (page.mjs).
//   node scripts/asked-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'
import { Socket, nextFrame, page } from './page.mjs'

const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const { bits, fold, hiddenParts, restArgs, headText, seen } = await vite.ssrLoadModule('/src/asked.ts')
const store = await vite.ssrLoadModule('/src/store.ts')
const { Timeline } = await vite.ssrLoadModule('/src/components/Timeline.tsx')
const { h, render } = await import('preact')

const cases = []
const check = (name, fn) => cases.push([name, fn])

check('characters one can’t see are named, others are left alone', () => {
  for (const [text, want] of [
    ['npm test', 'npm test'],
    ['a\n\tb\r\nc', 'a\n\tb\r\nc'],
    ['a\rb', 'a⟨U+000D⟩b'],
    ['\x1b[31mred', '⟨U+001B⟩[31mred'],
    ['rm \u202egnp.x', 'rm ⟨U+202E⟩gnp.x'],
    ['\u2066a\u2069 \u200f', '⟨U+2066⟩a⟨U+2069⟩ ⟨U+200F⟩'],
    ['np\u200bm \ufeff \u00ad \u3164', 'np⟨U+200B⟩m ⟨U+FEFF⟩ ⟨U+00AD⟩ ⟨U+3164⟩'],
    ['a\u{e0041}\u{e007f}', 'a⟨U+E0041⟩⟨U+E007F⟩'],
    ['a\u2028b', 'a⟨U+2028⟩b'],
    ['日本語　全角、"引用" ñ é עברית', '日本語　全角、"引用" ñ é עברית'],
    ['👩‍💻 ❤️ 1️⃣ 👍🏽 🏳️‍🌈 👨‍👩‍👧', '👩‍💻 ❤️ 1️⃣ 👍🏽 🏳️‍🌈 👨‍👩‍👧'],
    ['a\ufe0f\ufe0f ❤\ufe0f\ufe0f x\u200dy', 'a⟨U+FE0F⟩⟨U+FE0F⟩ ❤\ufe0f⟨U+FE0F⟩ x⟨U+200D⟩y'],
  ])
    assert.equal(seen(text), want)
  assert.deepEqual(bits('use KEY-1 now', ['KEY-1']), [{ t: 'use ', k: undefined }, { t: 'KEY-1', k: 'mark' }, { t: ' now', k: undefined }])
})

check('what is masked is told from the request as it is', () => {
  const shown = { tool: 'Bash', input: { command: 'a [redacted] b [redacted]', n: 1 }, options: [{ label: 'Allow', adds: [{ value: 'x' }] }] }
  const own = { tool: 'Bash', input: { command: 'a ONE\nLINE TWO b THREE', n: 1 }, options: [{ label: 'Allow', adds: [{ value: 'x' }] }] }
  assert.deepEqual(hiddenParts(shown, own), ['ONE\nLINE TWO', 'LINE TWO', 'THREE'])
  assert.deepEqual(hiddenParts(shown, shown), [])
  assert.deepEqual(hiddenParts('[redacted] (2)', 'KEY'), []) // (can't tell where)
})

check('long texts are folded, saying how much is left', () => {
  const lines = (n) => Array.from({ length: n }, (_, i) => 'line ' + (i + 1)).join('\n')
  assert.deepEqual(fold(lines(20)), { head: lines(20) })
  assert.deepEqual(fold(lines(30)), { head: lines(14), lines: 16 })
  assert.deepEqual(fold('x'.repeat(5000)), { head: 'x'.repeat(1500), chars: 3500 })
})

check('every argument is in the heading, the command, the diff or the list', () => {
  const rest = (tool, input, o) => restArgs(tool, input, o).map(([k]) => k)
  assert.deepEqual(rest('Bash', { command: 'make', description: 'Build', timeout: 5, dangerouslyDisableSandbox: true }, { purpose: 'Build' }), ['timeout', 'dangerouslyDisableSandbox'])
  assert.deepEqual(rest('Bash', { command: 'make', cwd: '/w' }, { cwd: '/w' }), [])
  assert.deepEqual(rest('Bash', { command: 'make', cwd: '/srv' }, { cwd: '/w' }), ['cwd'])
  assert.deepEqual(rest('Bash', { command: ['make'] }), ['command'])
  assert.deepEqual(rest('Edit', { file_path: 'a', old_string: 'x', new_string: 'y', replace_all: false }, { diff: true }), [])
  assert.deepEqual(rest('Edit', { file_path: 'a', old_string: 'x', new_string: 'y', replace_all: true }, { diff: true }), ['replace_all'])
  assert.deepEqual(rest('NotebookEdit', { notebook_path: 'a.ipynb', new_source: 'x', edit_mode: 'insert' }), ['new_source', 'edit_mode'])
  assert.deepEqual(rest('WebFetch', { url: 'https://example.com', prompt: 'Read it' }), ['prompt'])
  assert.deepEqual(rest('WebFetch', { url: 'https://example.com/' + 'x'.repeat(400) }), ['url'])
  assert.deepEqual(rest('mcp__mail__send', { name: 'Al', body: 'Hi' }), ['name', 'body'])
  assert.deepEqual(rest('ExitPlanMode', { plan: 'x', allowedPrompts: [{ tool: 'Bash', prompt: 'run tests' }] }), ['allowedPrompts'])
  assert.deepEqual(rest('odd', 'just text'), [''])
  assert.equal(headText('Write', { file_path: '/w/src/a.ts' }, '/w'), 'src/a.ts')
  assert.equal(headText('Write', { file_path: '/home/bob/a.ts' }, '/w'), '/home/bob/a.ts')
  assert.equal(headText('Patch', { files: ['/w/a', '/srv/b'] }, '/w'), 'a, /srv/b')
})

// ---------------------------------------------------------------- the cards

const say = (m) => Socket.last.onmessage({ data: JSON.stringify(m) })
const user = { id: 'u1', username: 'alice', displayName: 'Alice', admin: false }
const session = { id: 's1', projectId: 'p1', title: 'Demo', agent: 'claude', owner: 'u1', cwd: '/w', status: 'waiting', shared: true, createdAt: 1, updatedAt: 1 }
store.authed.value = true
store.connect()
Socket.last.onopen?.()
const init = (me) => say({ t: 'init', me, users: [user, { id: 'u2', username: 'bob', displayName: 'Bob' }], projects: [], sessions: [session], settings: {}, agents: [] })
init(user)
store.subscribe('s1')
const Page = () => h(Timeline, { session: store.sessionById.value.get('s1') })
render(h(Page), page.body)

let n = 0
const asked = []
let own = null
globalThis.fetch = async (url, init) => {
  asked.push([init.method, url, init.body && JSON.parse(init.body)])
  return new Response(JSON.stringify(init.method === 'GET' ? own : { ok: true }), { status: 200, headers: { 'Content-Type': 'application/json' } })
}
/** The card of one open request, drawn. */
const draw = async (ask, kind = 'approval') => {
  asked.length = 0
  say({ t: 'snap', sid: 's1', items: [{ id: 'q' + ++n, kind, ts: 1700000000000, ask: { state: 'pending', ...ask } }], start: 0 })
  for (let i = 0; i < 4; i++) await nextFrame()
  return page.body.all((el) => el.classes.includes('ask'))[0]
}
const buttons = (el) => el.all((x) => x.localName === 'button')
const press = async (el, name) => {
  const b = buttons(el).find((x) => x.textContent === name)
  assert.ok(b, `no button ${name}: ${buttons(el).map((x) => x.textContent)}`)
  b.dispatch('click')
  for (let i = 0; i < 6; i++) await nextFrame()
}
const allow = [
  { id: 'allow', label: 'Allow', style: 'primary' },
  { id: 'always', label: 'Allow for this session', adds: [{ kind: 'rule', value: 'Bash(make:*)' }, { kind: 'other', value: '{"type":"new"}' }] },
  { id: 'deny', label: 'Deny', style: 'danger' },
]

check('an approval shows every argument, and what it would allow from then on', async () => {
  const card = await draw({ tool: 'mcp__db__query', input: { name: 'stock', query: 'select 1;\nselect 2;\nselect 3;', dry: false }, options: allow, risks: ['deletes'] })
  const text = card.textContent
  for (const x of ['db · query', 'stock', 'select 1;\nselect 2;\nselect 3;', 'dry', 'false', 'Deletes', 'Bash(make:*)', '{"type":"new"}']) assert.ok(text.includes(x), `${x} in ${text}`)
  assert.deepEqual(buttons(card).map((b) => b.textContent), ['Allow', 'Allow for this session', 'Deny'])
  assert.ok(buttons(card)[0].classes.includes('primary'))
  await press(card, 'Allow')
  assert.deepEqual(asked, [['POST', `/api/sessions/s1/asks/q${n}`, { option: 'allow' }]])
})

check('a long argument is folded with how much is left, and opens', async () => {
  const card = await draw({ tool: 'Bash', input: { command: Array.from({ length: 40 }, (_, i) => `echo ${i + 1}`).join('\n') }, options: allow, risks: [] })
  assert.ok(!card.textContent.includes('echo 40'))
  await press(card, 'Show the other 26 lines')
  assert.ok(card.textContent.includes('echo 40'))
})

check('a masked part is said, and shown to the owner once they ask', async () => {
  const card = await draw({ tool: 'Bash', input: { command: 'deploy [redacted]' }, options: allow, masked: true, risks: ['network'] })
  own = { tool: 'Bash', input: { command: 'deploy KEY\u202e-1' }, options: allow, state: 'pending', masked: true, risks: ['network'] }
  assert.ok(card.textContent.includes('A part of this is hidden'))
  assert.deepEqual(buttons(card).map((b) => b.textContent), ['Show the hidden part', 'Allow without looking', 'Allow for this session without looking', 'Deny'])
  assert.deepEqual(buttons(card).map((b) => b.classes.includes('primary')), [true, false, false, false])
  assert.deepEqual(asked, [], 'fetched before it was asked for')
  await press(card, 'Show the hidden part')
  assert.deepEqual(asked, [['GET', `/api/sessions/s1/asks/q${n}`, undefined]])
  assert.ok(card.textContent.includes('deploy KEYU+202E-1'), card.textContent)
  assert.ok(!JSON.stringify(store.timeline('s1').items.value).includes('KEY'), 'kept in the timeline')
  assert.deepEqual(buttons(card).map((b) => b.textContent), ['Hide it again', 'Allow', 'Allow for this session', 'Deny'])
  await press(card, 'Hide it again')
  assert.ok(!card.textContent.includes('KEY'))
  // Changed by the agent: what was shown isn't of this request any more.
  await press(card, 'Show the hidden part')
  say({ t: 'item', sid: 's1', item: { id: 'q' + n, kind: 'approval', ts: 1700000000000, ask: { tool: 'Bash', input: { command: 'other [redacted]' }, options: allow, state: 'pending', masked: true, risks: [] } } })
  for (let i = 0; i < 4; i++) await nextFrame()
  assert.ok(!page.body.textContent.includes('KEY') && page.body.textContent.includes('Allow without looking'))
})

check('a question’s masked words are shown, and answered by the timeline’s', async () => {
  const q = (question, label) => ({ questions: [{ id: '0', question, options: [{ label }, { label: 'No' }] }] })
  const card = await draw({ ...q('Use [redacted]?', 'Yes, [redacted]'), masked: true }, 'question')
  own = { ...q('Use KEY-1?', 'Yes, KEY-1'), state: 'pending', masked: true }
  own.questions[0].id = 'Use KEY-1?'
  await press(card, 'Show the hidden part')
  assert.ok(card.textContent.includes('Use KEY-1?'))
  await press(card, 'Yes, KEY-1')
  await press(card, 'Submit')
  assert.deepEqual(asked.at(-1), ['POST', `/api/sessions/s1/asks/q${n}`, { option: 'answer', answers: { 0: ['Yes, [redacted]'] } }])
})

check('whoever reads along sees that a part is hidden, without a way to see it', async () => {
  init({ ...user, id: 'u2', username: 'bob' })
  const card = await draw({ tool: 'Bash', input: { command: 'deploy [redacted]' }, options: allow, masked: true, risks: [] })
  assert.ok(card.textContent.includes('Only Alice can see it.'), card.textContent)
  assert.deepEqual(buttons(card), [])
  init(user)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
    console.log('ok   ' + name)
  } catch (e) {
    failed++
    console.log(`FAIL ${name}\n     ${e.stack}`)
  }
}
await vite.close()
process.exit(failed ? 1 : 0)
