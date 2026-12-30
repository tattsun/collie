// Checks Settings' contents (src/settingsIndex.ts) against the screens, and
// how a setting is found in them (src/settingsSearch.ts):
//   - every card, heading, switch and row (SettingRow.tsx) of the settings
//     screens is at a place (data-at) that the contents have, for the address
//     it is shown at: a setting added there and forgotten in the contents
//     fails this;
//   - every address in the contents is a screen, with that place on it, and a
//     topic's page has that topic's only;
//   - every address a setting ever had still leads to it (settingsMoved.ts);
//   - every heading there is found by its own words, in both languages;
//   - what another build adds (modules.ts) is listed and found, also when it
//     says no more than it had to before Settings was there;
//   - what people call things finds them;
//   - where a text says "Settings → a topic → …" (Collie's messages, the docs,
//     the manual, in both languages), the topic has a setting of that name;
//   - nothing in Collie still leads to an address that has moved.
// The screens are read, not run: the components are followed from each
// screen's own (Vite's parser and stripper of types).
//   node scripts/settings-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { parseSync, transformWithOxc } from 'vite'

const src = path.resolve(import.meta.dirname, '../src')
const load = async (file, edit = (s) => s) => {
  const { code } = await transformWithOxc(edit(fs.readFileSync(path.join(src, file), 'utf8')), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { addedDrafts, addedMark, addedSettings, draftsOf, GROUPS, SCOPES, SCREENS, SCREENS_GROUP, SETTINGS } = await load('settingsIndex.ts')
const { searchSettings, hitsIn } = await load('settingsSearch.ts')
const { movedTo } = await load('settingsMoved.ts')
const ja = {}
for (const f of fs.readdirSync(path.join(src, 'locales/ja'))) Object.assign(ja, (await load('locales/ja/' + f)).default)

let problems = 0
const bad = (s) => {
  problems++
  console.log(s)
}

// ---------------------------------------------------------------- the screens

/** Each settings screen: its address in the contents, and the component its content starts with. */
const screens = {
  '#/settings/devices': { of: 'DevicesTopic' },
  '#/settings/notifications': { of: 'NotificationsTopic' },
  '#/settings/look': { of: 'LookTopic' },
  '#/settings/log': { of: 'ActivityTopic' },
  '#/settings/accounts': { of: 'AccountsTopic' },
  '#/settings/tools': { of: 'Tools' },
  '#/settings/env': { of: 'Env' },
  '#/settings/github': { of: 'GitHubRows' },
  '#/settings/behavior': { of: 'BehaviorTopic' },
  '#/settings/projects': { of: 'ProjectsTopic' },
  '#/settings/paddocks': { of: 'PaddocksTopic' },
  '#/settings/paddocks/{paddock}': { of: 'PaddockPageOf' },
  '#/settings/groups': { of: 'GroupsTopic' },
  '#/settings/groups/{group}': { of: 'GroupPageOf' },
  '#/settings/users': { of: 'UsersTopic' },
  '#/settings/resources': { of: 'ResourcesTopic' },
  '#/settings/updates': { of: 'UpdatesTopic' },
  '#/p/{project}/settings': { of: 'ProjectSettings' },
}
/** Components whose insides are not settings of their own: dialogs, what is
 *  put into a card, and what is shown for a moment. */
const inside = new Set(['Modal', 'LinkBox', 'PendingBanner', 'ToSettings'])
/** What a topic's page is made of (SettingRow.tsx): what is put into them is
 *  read, and not they themselves. One that only says something, or leads to
 *  where it is set, needs no place; with one, it is a row like the others. */
const rows = new Set(['SettingRow', 'SettingField', 'SettingSwitch'])
const parts = new Set([...rows, 'SettingBlock', 'SettingFixed', 'SettingAct', 'SettingFailed', 'SettingLink', 'OwnChip', 'SaveBar', 'Unsaved'])

const walk = (n, f) => {
  if (!n || typeof n !== 'object') return
  if (Array.isArray(n)) return n.forEach((x) => walk(x, f))
  if (typeof n.type === 'string' && f(n) === false) return
  for (const k in n) if (k !== 'type') walk(n[k], f)
}
/** The components of src/components, by name. */
const components = new Map()
for (const f of fs.readdirSync(path.join(src, 'components')).filter((f) => f.endsWith('.tsx'))) {
  const text = fs.readFileSync(path.join(src, 'components', f), 'utf8')
  const { program, errors } = parseSync(f, text)
  assert.equal(errors.length, 0, f + ' can be parsed')
  for (const x of program.body) {
    const fn = x.type === 'ExportNamedDeclaration' ? x.declaration : x
    if (fn?.type === 'FunctionDeclaration' && /^[A-Z]/.test(fn.id.name)) components.set(fn.id.name, { file: f, text, body: fn.body })
  }
}
const lineOf = (c, n) => `${c.file}:${c.text.slice(0, n.start).split('\n').length}`

const attr = (el, name) => el.openingElement.attributes.find((a) => a.type === 'JSXAttribute' && a.name.name === name)?.value
/** The strings an attribute can have: its own, or those of what it is computed from. */
const strings = (v) => {
  const out = []
  walk(v, (n) => void (n.type === 'Literal' && typeof n.value === 'string' && out.push(n.value)))
  return out
}
/** The texts of a heading or a label: the t()'s in it, and what is written plainly. */
function textsOf(n) {
  const out = []
  walk(n, (x) => {
    if (x.type === 'CallExpression' && x.callee.name === 't' && x.arguments[0]?.type === 'Literal') out.push(x.arguments[0].value)
    else if (x === n && x.type === 'Literal' && typeof x.value === 'string') out.push(x.value)
    else if (x.type === 'JSXText' && /\p{L}/u.test(x.value)) out.push(x.value.trim())
    // (Not what a chip next to it says.)
    return !(x.type === 'JSXElement' && x !== n && x.openingElement.name.name === 'span')
  })
  return out
}

/** The rows in a block, also those a component in it is made of: their places, and how many there are. */
function rowsIn(root, seen = new Set()) {
  const out = { marks: [], rows: 0 }
  walk(root, (x) => {
    if (x.type !== 'JSXElement') return
    const tag = x.openingElement.name.name
    out.marks.push(...strings(attr(x, parts.has(tag) ? 'at' : 'data-at')))
    if (rows.has(tag)) out.rows++
    if (!components.has(tag) || parts.has(tag) || inside.has(tag) || seen.has(tag)) return
    seen.add(tag)
    const its = rowsIn(components.get(tag).body, seen)
    out.marks.push(...its.marks)
    out.rows += its.rows
  })
  return out
}

/** All that a screen has: its places, and its cards, headings and switches
 *  with the places they are in. */
function read(screen) {
  const places = new Map()
  const things = []
  const seen = new Set()
  const go = (name, marks, inCard = []) => {
    const c = components.get(name)
    if (!c || inside.has(name) || parts.has(name) || seen.has(name + marks)) return
    seen.add(name + marks)
    const visit = (root, marks, inCard) =>
      walk(root, (n) => {
        if (n.type !== 'JSXElement') return
        const tag = n.openingElement.name.name
        if (inside.has(tag)) return false
        const own = strings(attr(n, tag === 'Toggle' || parts.has(tag) ? 'at' : 'data-at')).flatMap((s) => s.split(' '))
        for (const m of own) places.set(m, lineOf(c, n))
        const here = [...marks, ...own]
        const cls = strings(attr(n, 'class')).join(' ')
        const kind = tag === 'Toggle' ? 'switch' : rows.has(tag) || (tag === 'SettingLink' && own.length) ? 'row' : tag === 'SettingBlock' ? 'heading' : /^h[23]$/.test(tag) ? 'heading' : tag === 'section' && /\bcard\b/.test(cls) ? 'card' : ''
        // A card, and its heading, are in the contents too by the places in it.
        let within = inCard
        if (kind === 'card') walk(n.children, (x) => void (x.type === 'JSXElement' && (within = [...within, ...strings(attr(x, parts.has(x.openingElement.name.name) ? 'at' : 'data-at'))])))
        // (Rows that only lead to where a thing is set, with no mark of their own, are for the contents to have by that place.)
        let leads = tag === 'SettingBlock' && !own.length
        if (tag === 'SettingBlock') {
          const its = rowsIn(n.children)
          within = [...within, ...its.marks]
          leads &&= !its.marks.length && !its.rows
        }
        if (kind && !leads) {
          things.push({ kind, at: lineOf(c, n), marks: here, within, texts: tag === 'SettingBlock' ? textsOf(attr(n, 'title')) : kind === 'row' ? textsOf(attr(n, 'name')) : kind === 'heading' ? textsOf(n.children) : kind === 'switch' ? textsOf(attr(n, 'label')) : [] })
        }
        if (components.has(tag)) go(tag, here, within)
        visit(n.children, here, within)
        for (const a of n.openingElement.attributes) if (a.value?.type === 'JSXExpressionContainer') visit(a.value, here, within)
        return false
      })
    visit(c.body, marks, inCard)
  }
  go(screen.of, [])
  return { places, things }
}

const at = (s) => s.to.split('?at=')
const byScreen = new Map()
for (const s of SETTINGS) {
  const [to] = at(s)
  byScreen.set(to, [...(byScreen.get(to) || []), s])
}
for (const to of byScreen.keys()) if (!screens[to]) bad(`settingsIndex.ts: ${byScreen.get(to)[0].id} leads to ${to}, which is no settings screen (in this script's list)`)

/** Headings that say nothing of their own: over several cards, or of a card with only a switch. */
const plain = new Set(['The whole paddock', 'Just for you', 'Settings'])
const inBoth = (k) => [...new Set([k, ja[k] ?? k])]
const all = SETTINGS.map((s) => ({ id: s.id, s, names: inBoth(s.name), words: s.words, hints: inBoth(s.hint) }))
const idsFor = (q, list = all) => searchSettings(list, q).found.map((x) => x.id)

const headings = []
/** What a topic's own page calls its blocks and rows. */
const onPage = new Map()
let nThings = 0
for (const [to, screen] of Object.entries(screens)) {
  const { places, things } = read(screen)
  const list = byScreen.get(to) || []
  if (!list.length) bad(`${to}: a settings screen with nothing in settingsIndex.ts`)
  const known = new Set(list.flatMap((s) => at(s)[1]?.split(',') || []))
  for (const s of list) {
    const marks = at(s)[1]?.split(',')
    if (!marks) bad(`settingsIndex.ts: ${s.id} doesn't say where on ${to} it is (?at=)`)
    for (const m of marks || []) if (!places.has(m)) bad(`settingsIndex.ts: ${s.id} leads to "${m}" on ${to}, where no data-at="${m}" is`)
  }
  for (const [m, where] of places) if (!known.has(m) && !m.startsWith('added-')) bad(`${where}: "${m}" on ${to} is not in settingsIndex.ts`)
  // (With what a paddock's own page has: a way to it may leave out which one.)
  const [, , topic] = to.split('/')
  if (to.startsWith('#/settings/')) onPage.set(topic, [...(onPage.get(topic) || []), ...things.filter((x) => x.kind !== 'card').flatMap((x) => x.texts)])
  for (const x of things) {
    nThings++
    const its = [...x.marks, ...x.within].filter((m) => known.has(m))
    if (!its.length && !x.texts.some((k) => plain.has(k)))
      bad(`${x.at}: a ${x.kind}${x.texts.length ? ` ("${x.texts[0]}")` : ''} on ${to} is not in Settings: give it a data-at and add it to settingsIndex.ts`)
    // Found by what it says itself.
    if (x.kind !== 'card') for (const text of x.texts) if (!plain.has(text) && !text.includes('{')) headings.push({ ...x, to, text, its })
  }
}
for (const h of headings) {
  const settings = byScreen.get(h.to).filter((s) => at(s)[1].split(',').some((m) => h.its.includes(m)))
  for (const text of inBoth(h.text)) {
    const got = idsFor(text)
    if (!settings.some((s) => got.includes(s.id))) bad(`${h.at}: "${text}" on ${h.to} doesn't find ${settings.map((s) => s.id).join(' or ') || 'anything'} (found: ${got.join(', ') || 'nothing'}): add it to its words in settingsIndex.ts`)
  }
}

// ---------------------------------------------------------------- the contents themselves

const topics = GROUPS.flatMap((g) => g.topics)
const ids = new Set()
for (const s of SETTINGS) {
  if (ids.has(s.id)) bad(`settingsIndex.ts: two are called ${s.id}`)
  ids.add(s.id)
  if (!topics.some((x) => x.id === s.topic)) bad(`settingsIndex.ts: ${s.id} is of no topic (${s.topic})`)
  if (!SCOPES[s.scope]) bad(`settingsIndex.ts: ${s.id} says for whom it is by a word there isn't (${s.scope})`)
  const page = /^#\/settings\/(\w+)$/.exec(at(s)[0])?.[1] // (not a paddock's own)
  if (page && page !== s.topic) bad(`settingsIndex.ts: ${s.id} is of the topic ${s.topic}, and on the page of ${page}`)
  if (!page && !SCREENS.some(([to]) => at(s)[0] === to)) bad(`settingsIndex.ts: SCREENS doesn't say what ${at(s)[0]} is called`)
  const own = { '{project}': s.project, '{paddock}': s.paddock, '{group}': s.group }
  for (const [k, test] of Object.entries(own)) if (s.to.includes(k) !== !!test) bad(`settingsIndex.ts: ${s.id} has ${k} in its address and no test of which have it, or the other way round`)
  // What only admins may open is said to be theirs.
  const nobody = { admin: false, desktop: false, isolation: true, createGroups: true, paddocks: true, github: true }
  if (s.scope === 'server' && (!s.when || s.when(nobody))) bad(`settingsIndex.ts: ${s.id} is an admin's, and is shown to everyone`)
  // Words in both languages.
  if (!/[a-z]/i.test(s.words) || !/[\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Han}]/u.test(s.words)) bad(`settingsIndex.ts: ${s.id} has words in one language only`)
}
for (const x of topics) if (!SETTINGS.some((s) => s.topic === x.id)) bad(`settingsIndex.ts: nothing is of the topic ${x.id}`)

// ---------------------------------------------------------------- their old addresses

// A setting that moves keeps its line in the file, with its new address added;
// one that is taken out keeps it too, and leads to what took its place.
const everywhere = JSON.parse(fs.readFileSync(path.resolve(import.meta.dirname, 'testdata/settings-addresses.json'), 'utf8'))
const now = new Set(SETTINGS.map((s) => s.to))
let nOld = 0
for (const [id, list] of Object.entries(everywhere))
  for (const old of list) {
    nOld++
    const to = movedTo(old)
    const s = SETTINGS.find((x) => x.id === id)
    if (s ? to !== s.to : !now.has(to)) bad(`settingsMoved.ts: ${old}, where ${id} was, leads to ${to}${s ? `, and not to ${s.to}` : ''}`)
  }
for (const s of SETTINGS) if (!everywhere[s.id]?.includes(s.to)) bad(`testdata/settings-addresses.json: add ${s.to} to ${s.id}`)

// ---------------------------------------------------------------- the ways to them that texts tell

/** The files with what Collie says and what is written about it, but the notes of past versions. */
const root = path.resolve(src, '../..')
const told = ['SECURITY.md', 'README.md', 'README.ja.md', 'web/public/sw.js', 'tools/demo/shoot.mjs']
const collect = (dir) => {
  for (const e of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
    const p = `${dir}/${e.name}`
    if (e.isDirectory()) collect(p)
    else if (/\.(md|go|tsx?|sh)$/.test(e.name) && !/_test\.go$|^docs\/releases\/v/.test(p)) told.push(p)
  }
}
for (const dir of ['docs', 'internal', 'deploy', 'web/src']) collect(dir)
/** Without what marks up the names in it: bold, an apostrophe's form, a pattern's escapes. */
const bare = (s) => s.replace(/\*\*|\\(?=[()])/g, '').replace(/’/g, "'")
const startOf = (list, text, name) => list.filter((x) => text.startsWith(name(x))).sort((a, b) => name(b).length - name(a).length)[0]
let nWays = 0
for (const f of told) {
  const md = f.endsWith('.md')
  for (const [i, line] of fs.readFileSync(path.join(root, f), 'utf8').split('\n').entries()) {
    // (Comments may say which screen it is.)
    if (!md && /^\s*(\/\/|\/?\*|#)/.test(line)) continue
    for (const [to] of line.matchAll(/#\/[\w/]+(\?at=[\w-]+)?/g)) if (movedTo(to) !== to && f !== 'web/src/settingsMoved.ts') bad(`${f}:${i + 1}: ${to} has moved to ${movedTo(to)}`)
    const text = bare(md ? line : line.replace(/\s\/\/ .*/, ''))
    if (/(Admin|管理者?) → /.test(text) && f !== 'web/src/i18n-ja.ts') bad(`${f}:${i + 1}: a way through Admin, which no menu has: say Settings → its topic`)
    // (Of a project's Settings, and other apps', only those that begin like one of ours are read.)
    for (const m of text.matchAll(/(?<!System |システム)(Settings|設定) → /g)) {
      const name = (x) => bare(m[1] === 'Settings' ? x.name : (ja[x.name] ?? x.name))
      const rest = text.slice(m.index + m[0].length)
      const topic = startOf(topics, rest, name)
      const next = topic && rest.slice(name(topic).length)
      if (!next?.startsWith(' → ')) continue
      nWays++
      // (One with a page: what is on it, a block's name first where there is one. The others: what is in the contents.)
      const names = onPage.has(topic.id) ? onPage.get(topic.id).map((x) => ({ name: x })) : SETTINGS.filter((s) => s.topic === topic.id)
      const first = startOf(names, next.slice(3), name)
      const more = first && next.slice(3 + name(first).length)
      if (!first || (onPage.has(topic.id) && more.startsWith(' → ') && !startOf(names, more.slice(3), name))) bad(`${f}:${i + 1}: "${m[0]}${rest.slice(0, 60)}…": ${topic.name} has nothing called that`)
    }
  }
}

// ---------------------------------------------------------------- how they are found

const cases = []
const check = (name, fn) => cases.push([name, fn])
/** q finds all of these, the first of them first. */
const finds = (q, first, ...also) => {
  const got = idsFor(q)
  if (first) assert.equal(got[0], first, `"${q}" finds ${got.join(', ') || 'nothing'}`)
  for (const id of also) assert.ok(got.includes(id), `"${q}" doesn't find ${id}, but ${got.join(', ') || 'nothing'}`)
}

check('a theme, by what one wants of it, in either language', () => {
  for (const q of ['暗く', 'dark', 'ダークモード', 'dark mode', 'テーマ', 'theme', '画面を暗くしたい']) finds(q, 'theme')
  finds('夜', null, 'bedtime', 'theme')
  finds('night', null, 'bedtime', 'theme')
})
check('tokens and keys: where they go, whatever they are called', () => {
  for (const q of ['トークン', 'token']) finds(q, null, 'github', 'project-github', 'paddock-github', 'my-env', 'project-secrets')
  finds('鍵', null, 'passkeys', 'claude', 'github', 'project-secrets')
  finds('APIキー', null, 'claude', 'codex', 'opencode')
  finds('api key', null, 'claude', 'codex', 'opencode')
  finds('シークレット', null, 'project-secrets', 'paddock-secrets')
})
check('a project’s: network, memory', () => {
  finds('ネットワーク', 'network', 'paddock-network', 'paddock-new-network')
  finds('network', 'network')
  finds('メモリ不足', null, 'limits', 'default-limits')
  finds('out of memory', null, 'limits', 'default-limits')
})
check('a group’s: leaving it, who is in it, who may make one', () => {
  for (const q of ['抜ける', '脱退', 'leave', 'leave a group']) finds(q, null, 'group-leave')
  for (const q of ['メンバー', 'オーナー', 'members', 'owner']) finds(q, null, 'group-members')
  finds('グループを作る', null, 'new-group', 'admin-groups')
})
check('updates', () => {
  finds('更新', null, 'version', 'update-now', 'auto-update')
  finds('update', 'update-now', 'auto-update')
  finds('アップデート', null, 'update-now', 'auto-update')
})
check('all the places a topic is in', () => {
  finds('github', null, 'github', 'project-github', 'paddock-github', 'github-app')
  finds('プラグイン', null, 'global-plugins', 'group-plugins', 'my-plugins', 'project-plugins', 'paddock-bring')
  finds('plugin', null, 'global-plugins', 'group-plugins', 'my-plugins', 'project-plugins', 'paddock-bring')
})
check('full and half width, capitals, katakana and hiragana are the same', () => {
  const same = (...qs) => {
    const [first, ...rest] = qs.map((q) => idsFor(q).join())
    assert.ok(first, qs[0])
    for (const x of rest) assert.equal(x, first, qs.join(' = '))
  }
  same('dark', 'DARK', 'ｄａｒｋ', 'Dark')
  same('トークン', 'とーくん', 'ﾄｰｸﾝ')
  same('ぱすきー', 'パスキー', 'ﾊﾟｽｷｰ')
  same('api key', 'API  KEY', 'ＡＰＩ　ＫＥＹ')
})
check('those with it in their name come first, then by other words, then by the line under it', () => {
  const list = [
    { id: 'hint', names: ['Theme'], words: '', hints: ['Which network'] },
    { id: 'word', names: ['Hosts'], words: 'network', hints: [] },
    { id: 'inside', names: ['Paddock network'], words: '', hints: [] },
    { id: 'start', names: ['Network'], words: '', hints: [] },
  ]
  assert.deepEqual(idsFor('network', list).slice(0, 2).sort(), ['inside', 'start'])
  assert.deepEqual(idsFor('network', list).slice(2), ['word', 'hint'])
})
check('letters inside another word don’t count, but in a name', () => {
  const list = [{ id: 'a', names: ['Mail'], words: 'email', hints: ['main'] }]
  assert.deepEqual(idsFor('ai', list), [])
  assert.deepEqual(idsFor('ail', list), ['a'])
})
check('who commits are by, by git’s own words too', () => {
  for (const q of ['commit email', 'commit name', 'author', 'user.email', 'user.name', 'git config', 'コミット', 'コミットの名前', 'コミット メールアドレス']) finds(q, 'github-commits')
  for (const q of ['git', 'email', 'メール', 'メールアドレス', '名前', 'name', 'noreply']) finds(q, null, 'github-commits')
})
check('several words: what has them all; a sentence, by its words', () => {
  finds('github project', null, 'project-github')
  assert.ok(!idsFor('github paddock').includes('github-app'))
  finds('通知を止める', 'bedtime')
})
check('nothing for nothing, and for what isn’t there', () => {
  assert.deepEqual(idsFor(''), [])
  assert.deepEqual(idsFor('  '), [])
  assert.deepEqual(idsFor('zzzz'), [])
  assert.deepEqual(idsFor('/ - .'), [])
})
check('what is highlighted is what was typed, and nothing else', () => {
  const hit = (text, q, list = all) => hitsIn(text, searchSettings(list, q).words).map((i) => Array.from(text)[i]).join('')
  assert.equal(hit('GitHub connections', 'ＧＩＴＨＵＢ'), 'GitHub')
  assert.equal(hit('エージェントに渡す変数', 'トークン'), '')
  assert.equal(hit('ネットワーク', 'ねっと'), 'ネット')
})
check('what is typed goes nowhere, and no names or values of variables are read', () => {
  for (const f of ['components/Settings.tsx', 'settingsIndex.ts', 'settingsSearch.ts']) assert.ok(!/\bfetch\(|\bapi[<(]/.test(fs.readFileSync(path.join(src, f), 'utf8')), f + ' asks the server for something')
})

const added = {
  tabs: [
    { id: 'license', label: () => 'License' }, // as modules did before there was Settings
    { id: 'audit-export', label: () => 'Audit export', words: 'siem csv 監査 書き出し', hint: () => 'Every night', topic: 'log' },
  ],
  sections: [{ id: 'update-token' }, { id: 'channel', label: () => 'Release channel', words: 'beta ベータ' }],
  screens: [{ path: 'reports', label: () => 'Reports' }],
}
const extra = addedSettings(added).map((s) => ({ id: s.id, s, names: [s.name], words: s.words, hints: [s.hint] }))
check('what another build adds is found, by its name if it says no more', () => {
  const got = (q) => idsFor(q, [...all, ...extra])
  assert.equal(got('license')[0], 'tab:license')
  assert.equal(got('reports')[0], 'screen:reports')
  assert.ok(got('update token').includes('section:update-token'))
  assert.equal(got('ベータ')[0], 'section:channel')
  assert.equal(got('書き出し')[0], 'tab:audit-export')
  const one = (id) => extra.find((x) => x.id === id).s
  assert.equal(one('tab:license').topic, 'license')
  assert.equal(one('tab:audit-export').topic, 'log')
  assert.equal(one('tab:license').to, '#/settings/license?at=' + addedMark('license'))
  assert.equal(one('tab:audit-export').to, '#/settings/log?at=' + addedMark('audit-export'))
  assert.equal(one('section:channel').to, '#/settings/updates?at=' + addedMark('channel'))
  assert.equal(one('screen:reports').to, '#/reports')
  assert.ok(SCREENS_GROUP.name)
  // (Admin's, and nobody else's.)
  assert.equal(one('tab:license').when({ admin: false }), false)
})
check('what is typed on a tab another build adds marks the topic it is in', () => {
  assert.deepEqual(draftsOf('log', added.tabs), ['log', addedDrafts('audit-export')])
  assert.deepEqual(draftsOf('license', added.tabs), ['license', addedDrafts('license')])
  assert.deepEqual(draftsOf('users', added.tabs), ['users'])
})

check('Admin’s addresses, also of what another build adds and with a place on it, lead on', () => {
  const to = {
    '#/admin': '#/settings',
    '#/admin/': '#/settings',
    '#/admin/users': '#/settings/users',
    '#/admin/containers': '#/settings/resources?at=containers',
    '#/admin/storage': '#/settings/resources?at=disks',
    '#/admin/metrics': '#/settings/resources?at=metrics',
    '#/admin/updates': '#/settings/updates',
    '#/admin/updates?at=added-update-token': '#/settings/updates?at=added-update-token',
    '#/admin/license': '#/settings/license?at=added-license',
    '#/admin/license?at=added-license': '#/settings/license?at=added-license',
    '#/admin/constructor': '#/settings/constructor?at=added-constructor', // (no name an object has by itself)
  }
  for (const [old, wanted] of Object.entries(to)) assert.equal(movedTo(old), wanted, old)
  // (And once only: what they lead to stays.)
  for (const x of Object.values(to)) assert.equal(movedTo(x), x)
})

for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    bad(`${name}: ${e.message}`)
  }
}
if (problems) {
  console.log(`settings: ${problems} problem(s)`)
  process.exit(1)
}
console.log(`settings: ${SETTINGS.length} in the contents, for all of the ${nThings} cards, headings, switches and rows on ${Object.keys(screens).length} screens; ${nOld} addresses they have had; ${nWays} ways to one in the texts`)
