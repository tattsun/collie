// Checks what the New session form starts from in each project
// (src/startChoices.ts): the agent, permission mode and worktree I chose
// there last, never another project's (Vite strips its types, as not every
// Node can).
//   node scripts/start-choices-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/startChoices.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { agentOrder, startChoices, toRemember } = await import('data:text/javascript,' + encodeURIComponent(code))

const AGENTS = ['claude', 'codex', 'antigravity', 'opencode']
let clock = 0
/** A session of mine, started after those before it. */
const s = (projectId, agent, more) => ({ projectId, agent, owner: 'me', createdAt: ++clock, ...more })
const times = (n, ...args) => Array.from({ length: n }, () => s(...args))
const first = (sessions, projectId) => agentOrder(sessions, 'me', projectId, AGENTS)[0]

/** An open form, with what the page knows and what I do in it. */
function form({ sessions = [], prefs = {}, ready = true, cannot = {} } = {}) {
  const c = startChoices(AGENTS)
  const f = {
    sessions,
    prefs,
    ready,
    cannot,
    projectId: '',
    writing: false,
    on(projectId) {
      f.projectId = projectId
      return f.now()
    },
    now: () => c.show(f.projectId, f.ready, f.writing, () => ({ sessions: f.sessions, me: 'me', prefs: f.prefs }), (a) => !f.cannot[f.projectId]?.includes(a)),
    agent: (a) => c.pickAgent(f.projectId, a),
    mode: (m) => c.pickMode(f.projectId, f.now().agent, m),
    worktree: (on) => c.pickWorktree(f.projectId, on),
  }
  return f
}

const cases = []
const check = (name, fn) => cases.push([name, fn])

// ---- the agent, from my sessions

check('OpenCode in A, Claude in B as ever: back in B it is Claude, in A OpenCode', () => {
  const all = [...times(3, 'B', 'claude'), ...times(2, 'C', 'claude'), s('A', 'opencode')]
  const f = form({ sessions: all })
  assert.equal(f.on('B').agent, 'claude')
  assert.equal(f.on('A').agent, 'opencode')
  assert.equal(f.on('B').agent, 'claude')
})

check('the last one I chose in the project, in whatever order the sessions come', () => {
  const all = [s('A', 'claude'), s('A', 'codex'), s('A', 'opencode')]
  assert.equal(first(all, 'A'), 'opencode')
  assert.equal(first(all.toReversed(), 'A'), 'opencode')
  assert.equal(first([...all, s('A', 'codex', { archived: true })], 'A'), 'codex', 'archived ones count too')
})

check('sessions whose agent I did not choose do not count', () => {
  const mine = s('G', 'claude')
  for (const more of [{ owner: 'bob' }, { schedule: 'sc1' }, { startedByHome: 'home' }, { from: 'bobs' }, { quiet: true }])
    assert.equal(first([mine, ...times(3, 'G', 'codex', more)], 'G'), 'claude', JSON.stringify(more))
})

check('Home is a project like the others', () => {
  const all = [...times(3, 'B', 'claude'), s('home', 'codex'), s('paddock-home', 'opencode')]
  assert.equal(first(all, 'home'), 'codex')
  assert.equal(first(all, 'paddock-home'), 'opencode')
  assert.equal(first(all, 'B'), 'claude')
})

check('a project new to me: the agent of most of my projects, not the last one used', () => {
  assert.equal(first([...times(2, 'B', 'claude'), s('C', 'claude'), ...times(9, 'A', 'opencode')], 'new'), 'claude')
  assert.equal(first([s('B', 'codex'), s('C', 'codex'), s('A', 'claude')], 'new'), 'codex')
})

check('a project new to me: one tried once is not what I usually use', () => {
  assert.equal(first([], 'new'), 'claude')
  assert.equal(first([s('A', 'opencode')], 'new'), 'claude')
  assert.equal(first([s('A', 'opencode'), s('A', 'codex')], 'new'), 'claude')
  assert.equal(first(times(2, 'A', 'codex'), 'new'), 'codex', 'all I ever use')
})

check('a tie goes to the one I started more, then to Claude', () => {
  assert.equal(first([...times(2, 'A', 'opencode'), ...times(5, 'B', 'codex')], 'new'), 'codex')
  assert.equal(first([...times(2, 'B', 'claude'), ...times(2, 'A', 'opencode')], 'new'), 'claude')
})

check('what I usually use is what my latest projects say, not the many old ones', () => {
  const old = Array.from({ length: 20 }, (_, i) => s('old' + i, 'claude'))
  assert.equal(first([...old, s('n1', 'codex'), s('n2', 'codex')], 'new'), 'claude')
  assert.equal(first([...old, s('n1', 'codex'), s('n2', 'codex'), s('n3', 'codex')], 'new'), 'codex')
})

// ---- the mode and the worktree, from the server

check('a mode chosen in one project stays there, and with its agent', () => {
  const f = form({ sessions: times(2, 'A', 'claude'), prefs: { A: { modes: { claude: 'bypassPermissions' }, noWorktree: true } } })
  assert.deepEqual(f.on('A'), { agent: 'claude', mode: 'bypassPermissions', worktree: false })
  assert.deepEqual(f.on('B'), { agent: 'claude', mode: '', worktree: true })
  f.on('A')
  f.agent('codex')
  assert.deepEqual(f.now(), { agent: 'codex', mode: '', worktree: false })
})

check('only what is not the default is kept, and only when it changed', () => {
  const start = (prefs, mode, worktree) => toRemember(prefs, { agent: 'claude', mode, worktree })
  assert.equal(start(undefined, '', true), null)
  assert.equal(start(undefined, '', undefined), null)
  assert.deepEqual(start(undefined, 'plan', true), { modes: { claude: 'plan' } })
  assert.deepEqual(start(undefined, '', false), { noWorktree: true })
  const kept = { modes: { claude: 'plan' }, noWorktree: true }
  assert.equal(start(kept, 'plan', false), null)
  assert.deepEqual(start(kept, '', true), { modes: { claude: '' }, noWorktree: false }, 'back to the defaults')
  assert.deepEqual(start(kept, '', undefined), { modes: { claude: '' } }, 'no git: nothing said about the worktree')
  assert.deepEqual(start({ modes: { codex: 'full' } }, 'plan', true), { modes: { claude: 'plan' } }, "another agent's is another matter")
})

// ---- while the form is open

check('what I pick in one project does not go to the next, and is there when I come back', () => {
  const f = form({ sessions: times(3, 'B', 'claude') })
  f.on('A')
  f.agent('opencode')
  f.mode('full')
  f.worktree(false)
  assert.deepEqual(f.now(), { agent: 'opencode', mode: 'full', worktree: false })
  assert.deepEqual(f.on('B'), { agent: 'claude', mode: '', worktree: true })
  assert.deepEqual(f.on('A'), { agent: 'opencode', mode: 'full', worktree: false })
})

check('a default picked by hand beats what was kept', () => {
  const f = form({ prefs: { A: { modes: { claude: 'bypassPermissions' }, noWorktree: true } } })
  f.on('A')
  f.mode('auto')
  f.worktree(true)
  assert.deepEqual(f.now(), { agent: 'claude', mode: 'auto', worktree: true })
})

check('opened before the page has loaded: right once it has, also with words in it', () => {
  for (const writing of [false, true]) {
    const f = form({ ready: false })
    f.writing = writing
    assert.deepEqual(f.on('A'), { agent: 'claude', mode: '', worktree: true })
    f.sessions = [s('A', 'codex')]
    f.prefs = { A: { modes: { codex: 'read-only' } } }
    f.ready = true
    assert.deepEqual(f.now(), { agent: 'codex', mode: 'read-only', worktree: true })
  }
})

check('picked before the page has loaded: my pick stays', () => {
  const f = form({ ready: false })
  f.on('A')
  f.agent('opencode')
  f.sessions = times(3, 'A', 'codex')
  f.ready = true
  assert.equal(f.now().agent, 'opencode')
})

check('an untouched form follows my other devices; one I write in does not', () => {
  const f = form({ sessions: [s('A', 'claude')] })
  assert.equal(f.on('A').agent, 'claude')
  f.sessions = [...f.sessions, s('A', 'codex')]
  assert.equal(f.now().agent, 'codex')
  f.writing = true
  f.now()
  f.sessions = [...f.sessions, s('A', 'opencode')]
  f.prefs = { A: { modes: { codex: 'full' }, noWorktree: true } }
  assert.deepEqual(f.now(), { agent: 'codex', mode: '', worktree: true })
  f.writing = false
  assert.equal(f.now().agent, 'opencode')
})

check('my pick holds the rest of the form still too', () => {
  const f = form({ sessions: [s('A', 'claude')] })
  f.on('A')
  f.worktree(false)
  f.sessions = [...f.sessions, s('A', 'codex')]
  assert.deepEqual(f.now(), { agent: 'claude', mode: '', worktree: false })
})

check('one that can not run there gives way to one that can', () => {
  const all = [...times(3, 'B', 'codex'), s('A', 'opencode')]
  assert.equal(form({ sessions: all, cannot: { A: ['opencode'] } }).on('A').agent, 'codex')
  assert.equal(form({ sessions: all, cannot: { A: ['opencode', 'codex'] } }).on('A').agent, 'claude')
  assert.equal(form({ sessions: all, cannot: { A: AGENTS } }).on('A').agent, 'opencode', 'none can: the form says why for mine')
  // Known only later (a project on another server): it changes then.
  const f = form({ sessions: all })
  f.writing = true
  assert.equal(f.on('A').agent, 'opencode')
  f.cannot = { A: ['opencode'] }
  assert.equal(f.now().agent, 'codex')
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`✗ ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
}
if (failed) {
  console.error(`${failed} of ${cases.length} start choice checks failed`)
  process.exit(1)
}
console.log(`start-choices-check: ${cases.length} cases ok`)
