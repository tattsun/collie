// Checks which MCP servers a session's sign-in card has and when it opens
// by itself (src/mcpWaiting.ts): servers somebody set up do, connectors of
// the user's claude.ai account never do (Vite strips its types, as not
// every Node can).
//   node scripts/mcp-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/mcpWaiting.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { waitingServers, plugOpens, plugCount, mcpName, connectorName } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])
const connectors = (n) => Array.from({ length: n }, (_, i) => `claude.ai Service ${String(i + 1).padStart(2, '0')}`)
/** A session whose agent waits for these. */
const session = (servers, account = []) => ({ mcpAuth: [...account, ...servers], mcpConnectors: account })
const w = (s, aside = [], opened) => waitingServers(s, new Set(aside), opened)

check('nothing waits: nothing to show', () => {
  for (const s of [{}, session([])]) assert.deepEqual(w(s), { servers: [], connectors: [], open: false, listed: false })
})

check('connectors alone stay folded, however many, and new ones too', () => {
  for (const n of [1, 3, 30]) assert.equal(w(session([], connectors(n))).open, false)
  assert.equal(w(session([], connectors(4)), connectors(3)).open, false)
})

check('the plug lists them at once, without a number of its own', () => {
  const folded = w(session([], connectors(3)))
  assert.equal(plugCount(folded), 0)
  const open = w(session([], connectors(3)), [], plugOpens(folded))
  assert.deepEqual([open.open, open.listed, open.connectors.length], [true, true, 3])
})

check('a server somebody set up opens the card until it is put aside', () => {
  assert.equal(w(session(['tracker'])).open, true)
  assert.equal(w(session(['tracker']), ['tracker']).open, false)
  assert.equal(w(session(['tracker', 'plugin:docs:docs']), ['tracker']).open, true)
})

check('with both, the connectors are only counted, and the plug’s number leaves them out', () => {
  const s = session(['tracker', 'plugin:docs:docs'], connectors(30))
  const x = w(s)
  assert.deepEqual([x.open, x.listed, x.servers, x.connectors.length], [true, false, ['tracker', 'plugin:docs:docs'], 30])
  const folded = w(s, ['tracker', 'plugin:docs:docs'])
  assert.deepEqual([folded.open, plugCount(folded)], [false, 2])
  // Opened again from the plug: as before.
  const again = w(s, ['tracker', 'plugin:docs:docs'], plugOpens(folded))
  assert.deepEqual([again.open, again.listed], [true, false])
})

check('put aside before connectors were told apart (their names among them): still folded', () => {
  const s = session(['tracker'], connectors(5))
  assert.equal(w(s, ['tracker', ...connectors(5)]).open, false)
  assert.equal(w(s, ['tracker', ...connectors(2)]).open, false)
})

check('the servers are signed in to: connectors nobody asked for don’t keep the card open', () => {
  assert.equal(w(session([], connectors(5)), [], { servers: true }).open, false)
  // Those the user has open stay.
  assert.equal(w(session([], connectors(5)), [], { servers: true, connectors: true }).open, true)
})

check('a server of the user’s own with a connector’s name is a server', () => {
  const x = w({ mcpAuth: ['claude.ai Mine', 'claude.ai Drive'], mcpConnectors: ['claude.ai Drive'] })
  assert.deepEqual([x.servers, x.connectors, x.open], [['claude.ai Mine'], ['claude.ai Drive'], true])
  // A Collie that doesn't say which are connectors: all are servers.
  assert.deepEqual(w({ mcpAuth: ['claude.ai Drive'] }).servers, ['claude.ai Drive'])
})

check('connectors are in the order of their names', () => {
  assert.deepEqual(w(session([], ['claude.ai monday.com', 'claude.ai Notion', 'claude.ai Asana'])).connectors, ['claude.ai Asana', 'claude.ai monday.com', 'claude.ai Notion'])
})

check('names as shown', () => {
  assert.deepEqual(['plugin:linear:linear', 'plugin:docs:search', 'tracker', 'claude.ai Mine'].map(mcpName), ['linear', 'docs search', 'tracker', 'claude.ai Mine'])
  assert.deepEqual(['claude.ai Drive', 'claude.ai ', 'other'].map(connectorName), ['Drive', 'claude.ai ', 'other'])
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
console.log(`mcp: ${cases.length} cases ok`)
