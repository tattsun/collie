// Checks which Claude account the pages say my agents use where
// (src/claudeAccount.ts): it must be the one the server gives them
// (sandbox/accounts.go and its tests: the project's, else its paddock's,
// else the default, and none once the one chosen was deleted).
//   node scripts/claude-account-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/claudeAccount.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { accountIn, deleting } = await import('data:text/javascript,' + encodeURIComponent(code))

const accounts = ['me', 'acme', 'beta'].map((id) => ({ id }))
const d = (more) => ({ accounts, default: 'me', projects: {}, paddocks: {}, ...more })
const says = (x, pd, p, want, by) => assert.deepEqual([accountIn(x, pd, p).account?.id, accountIn(x, pd, p).by], [want, by])

const all = d({ projects: { site: 'beta', gone: 'x' }, paddocks: { A: 'acme', B: 'x' } })
says(d(), '', 'site', 'me', 'default')
says(d(), 'A', 'site', 'me', 'default')
says(all, 'A', 'api', 'acme', 'paddock')
says(all, 'A', '', 'acme', 'paddock')
says(all, '', 'api', 'me', 'default')
says(all, 'A', 'site', 'beta', 'project')
says(all, 'B', 'site', 'beta', 'project')
// Deleted: the project's gives way to its paddock's, never to the default.
says(all, 'A', 'gone', 'acme', 'paddock')
says(all, 'B', 'api', undefined, 'lost')
says(all, '', 'gone', undefined, 'lost')
says(d({ accounts: [], default: '' }), 'A', 'api', undefined, 'default')

// What deleting acme does, as said before it is deleted. (A project I no
// longer see isn't named.)
const x = d({ projects: { inA: 'acme', inB: 'acme', out: 'acme', other: 'beta', unseen: 'acme' }, paddocks: { A: 'beta', C: 'acme' } })
const pd = { inA: 'A', inB: 'B', out: '', other: 'B' }
assert.deepEqual(deleting(x, 'acme', (p) => pd[p]), { paddocks: ['C'], waiting: ['inB'], back: ['out'], next: undefined })
assert.deepEqual(deleting(x, 'me', (p) => pd[p]), { paddocks: [], waiting: [], back: [], next: { id: 'acme' } })

console.log('claude account: the pages say the one the server gives')
