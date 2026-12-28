// Checks what is typed into Settings and isn't saved yet (src/settingsDrafts.ts):
// only saving it or undoing it takes it away, and Collie asks before it is left
// with it. The screens that show it: settings-browser-check.mjs.
//   node scripts/settings-drafts-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { pathToFileURL } from 'url'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/settingsDrafts.ts')
const signals = pathToFileURL(path.resolve(import.meta.dirname, '../node_modules/@preact/signals/dist/signals.mjs')).href
const code = (await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })).code.replace(/(['"])@preact\/signals\1/, JSON.stringify(signals))

const guards = new Set()
globalThis.addEventListener = (name, f) => name === 'beforeunload' && guards.add(f)
globalThis.removeEventListener = (name, f) => name === 'beforeunload' && guards.delete(f)
/** Whether the browser asks before the page is closed or loaded again. */
const asks = () => {
  let asked = false
  for (const f of guards) f({ preventDefault: () => (asked = true) })
  return asked
}
const { draftOf, hasDraft, dropDrafts } = await import('data:text/javascript,' + encodeURIComponent(code))
const name = (saved = 'Alice') => draftOf('look/display-name', saved)
const later = () => new Promise((ok) => setTimeout(ok))

const checks = {
  'nothing typed: what is saved, and nothing to ask'() {
    assert.deepEqual([name().value, name().dirty, hasDraft(), asks()], ['Alice', false, false, false])
  },
  'typed: it stays for whoever looks again, and Collie asks before it is left'() {
    name().set('Alice M.')
    assert.deepEqual([name().value, name().dirty, asks()], ['Alice M.', true, true])
  },
  'only its own topic has one'() {
    name().set('Alice M.')
    assert.deepEqual([hasDraft('look'), hasDraft('lo'), hasDraft('env'), hasDraft()], [true, false, false, true])
  },
  'two at once: undoing one leaves the other'() {
    name().set('Alice M.')
    draftOf('look/server-name', 'Collie').set('Acme')
    name().drop()
    assert.deepEqual([name().value, draftOf('look/server-name', 'Collie').value, asks()], ['Alice', 'Acme', true])
  },
  'it has been saved: nothing is left, but what was typed meanwhile is'() {
    name().set('Alice M.')
    name().done('Alice M.')
    assert.deepEqual([hasDraft(), asks()], [false, false])
    name().set('Alice M.')
    const { done } = name()
    name().set('Alice Mo')
    done('Alice M.')
    assert.deepEqual([name('Alice M.').value, name('Alice M.').dirty, asks()], ['Alice Mo', true, true])
    dropDrafts()
    done('Alice M.')
    assert.equal(hasDraft(), false)
  },
  'typed back to what is saved: no draft any more'() {
    name().set('Alice M.')
    name().set('Alice')
    assert.deepEqual([name().dirty, hasDraft(), asks()], [false, false, false])
  },
  'typed empty: that is a draft too'() {
    name().set('')
    assert.deepEqual([name().value, name().dirty], ['', true])
  },
  'something else is saved meanwhile: what is typed stays'() {
    name().set('Alice M.')
    assert.deepEqual([name('Ally').value, name('Ally').dirty], ['Alice M.', true])
  },
  async 'the same is saved on another device: nothing is left to save'() {
    name().set('Alice M.')
    assert.equal(name('Alice M.').dirty, false)
    await later()
    assert.deepEqual([hasDraft(), asks()], [false, false])
  },
  'lists are compared by what is in them'() {
    const hosts = () => draftOf('env/hosts', ['a.example.com'])
    hosts().set(['a.example.com', 'b.example.com'])
    assert.equal(hosts().dirty, true)
    hosts().set(['a.example.com'])
    assert.equal(hosts().dirty, false)
  },
  'more than one text in a setting: its row knows of all of them, and of no other’s'() {
    draftOf('tools/skills-me/claude/CLAUDE.md', '').set('Be brief.')
    draftOf('tools/skills-me/claude/mcp.json', '{}').set('{"mcpServers":{}}')
    assert.deepEqual([hasDraft('tools/skills-me'), hasDraft('tools/skills'), hasDraft('tools/skills-global'), hasDraft('tools')], [true, false, false, true])
  },
  'a file is deleted: what was typed into it goes, and nothing else'() {
    draftOf('tools/skills-me/claude/CLAUDE.md', '').set('Be brief.')
    draftOf('tools/skills-me/claude/mcp.json', '{}').set('{"mcpServers":{}}')
    dropDrafts('tools/skills-me/claude/CLAUDE.md')
    assert.deepEqual([hasDraft('tools/skills-me/claude/CLAUDE.md'), hasDraft('tools/skills-me/claude/mcp.json'), asks()], [false, true, true])
  },
  'a secret: kept nowhere but here'() {
    const kept = []
    const store = () => new Proxy({}, { get: (_, what) => (...a) => void kept.push([what, ...a]), set: (_, ...a) => !!kept.push(a) })
    for (const s of ['localStorage', 'sessionStorage', 'indexedDB', 'caches', 'history']) Object.defineProperty(globalThis, s, { value: store(), configurable: true })
    const said = ['log', 'info', 'warn', 'error', 'debug'].map((how) => [how, console[how]])
    for (const [how] of said) console[how] = (...a) => kept.push([how, ...a])
    try {
      draftOf('env/me', '').set('ACME_TOKEN=123')
      draftOf('env/me', '').set('ACME_TOKEN=1234')
      dropDrafts()
    } finally {
      for (const [how, f] of said) console[how] = f
    }
    assert.deepEqual(kept, [])
  },
  'signing out: all of it goes'() {
    name().set('Alice M.')
    draftOf('env/me', '').set('ACME_TOKEN=123')
    dropDrafts()
    assert.deepEqual([name().value, draftOf('env/me', '').value, hasDraft(), asks()], ['Alice', '', false, false])
  },
}
for (const [what, check] of Object.entries(checks)) {
  dropDrafts()
  try {
    await check()
  } catch (e) {
    console.error(`FAIL ${what}`)
    throw e
  }
}
console.log(`${Object.keys(checks).length} checks of the drafts in Settings passed`)
