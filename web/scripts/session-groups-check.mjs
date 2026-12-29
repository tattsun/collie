// Checks how the session list is laid out (src/sessionGroups.ts) for people
// who use Home, that nothing is left out of it, that it says nothing of
// other people's Homes, and that it is as it always was for people who
// don't use Home (Vite strips its types, as not every Node can). And what its
// rows of one line say at their end (src/components/SessionGroups.tsx),
// drawn in Node as in side-menu-check.mjs: always how long ago something last
// happened, next to a word for their state when there is one, and it goes on
// while the page stays open without the rows being drawn again.
//   node scripts/session-groups-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { createServer, transformWithOxc } from 'vite'
import { nextFrame, page } from './page.mjs'

async function load(name) {
  const file = path.resolve(import.meta.dirname, '../src', name)
  const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
  return import('data:text/javascript,' + encodeURIComponent(code))
}
const { listState, busy } = await load('attention.ts')
const { groupSessions, inPlace, rowState, usesHome, QUIET_AFTER } = await load('sessionGroups.ts')

const cases = []
const check = (name, fn) => cases.push([name, fn])
const ids = (list) => list.map((s) => s.id).join(' ')
const convs = (list) => list.map((c) => c.s.id).join(' ')

const DAY = 24 * 3600_000
const NOW = new Date(2026, 5, 15, 18, 0).getTime()
const HOMES = new Set(['home', 'home-acme'])
const mine = (s) => !s.owner || s.owner === 'alice'
const homeChat = (s) => HOMES.has(s.projectId)
const state = (s) => listState(s, mine(s))

// (at, made: hours ago it was last active, and made)
const s = (id, at = 1, more = {}) => {
  const { made = at + 1, ...rest } = more
  return { id, projectId: 'recipes', status: 'idle', updatedAt: NOW - at * 3600_000, createdAt: NOW - made * 3600_000, owner: 'alice', ...rest }
}
const conv = (id, at, more) => s(id, at, { projectId: 'home', ...more })
const kid = (id, of, at, more) => s(id, at, { startedByHome: of, ...more })
const group = (sessions, more = {}) =>
  groupSessions({ sessions, match: () => true, showArchived: false, mine, homeChat, state, busy, name: (id) => id, now: NOW, ...more })

/** Every id in the list, once for each place it is in. */
const places = (g) => {
  const of = (b) => [...b.live, ...b.done].map((x) => x.id)
  return {
    needs: g.needs.map((x) => x.id),
    below: [...[...g.home, ...g.quiet].flatMap((c) => [c.s.id, ...of(c)]), ...of(g.loose), ...g.own.map((x) => x.id), ...g.people.flatMap(of)],
  }
}

check('a Home conversation has the sessions it started under it, and those I opened are on their own', () => {
  const g = group([conv('lead', 1), kid('a', 'lead', 1, { status: 'running' }), kid('b', 'lead', 2), s('own', 3)])
  assert.equal(convs(g.home), 'lead')
  assert.equal(ids(g.home[0].live), 'a')
  assert.equal(ids(g.home[0].done), 'b')
  assert.equal(ids(g.own), 'own')
  assert.equal(g.people.length, 0)
})

check('what needs me is at the top, and under its conversation too', () => {
  const g = group([conv('lead', 1), kid('a', 'lead', 1, { status: 'waiting' }), kid('f', 'lead', 1, { unread: true, failed: 'error' }), s('own', 1, { status: 'waiting' })])
  assert.equal(ids(g.needs), 'a own f') // those that wait before those that failed
  assert.equal(ids(g.home[0].live), 'a f')
  assert.equal(ids(g.own), '') // one of my own is in one place
  assert.deepEqual(rowState(g.home[0]), { state: 'needs', n: 1 })
})

check('a conversation that waits for me itself is at the top too, and says so before what is under it', () => {
  const g = group([conv('lead', 1, { doneAsk: 2 }), kid('a', 'lead', 1, { status: 'running' })])
  assert.equal(ids(g.needs), 'lead')
  assert.deepEqual(rowState(g.home[0]), { state: 'needs', n: 0 })
})

check('a row says the most pressing state in it, with how many: needs me, failed, at work, new', () => {
  const kids = [
    kid('n1', 'lead', 1, { unread: true }),
    kid('w1', 'lead', 1, { status: 'running' }),
    kid('w2', 'lead', 1, { status: 'idle', tasks: [{ id: 't' }] }),
    kid('f1', 'lead', 1, { unread: true, failed: 'limit' }),
    kid('q1', 'lead', 1, { status: 'waiting' }),
  ]
  const said = (list, own = {}) => rowState(group([conv('lead', 1, own), ...list]).home[0])
  assert.deepEqual(said(kids), { state: 'needs', n: 1 })
  assert.deepEqual(said(kids.slice(0, 4)), { state: 'failed', n: 1 })
  assert.deepEqual(said(kids.slice(0, 3)), { state: 'working', n: 2 })
  assert.deepEqual(said(kids.slice(0, 1)), { state: 'new', n: 1 })
  assert.deepEqual(said([]), { state: 'done', n: 0 })
  // Its own state, when nothing under it presses as much.
  assert.deepEqual(said(kids.slice(0, 1), { status: 'running' }), { state: 'working', n: 0 })
  assert.deepEqual(said(kids.slice(0, 2), { unread: true }), { state: 'working', n: 1 })
  assert.deepEqual(said([kid('d', 'lead', 1)], { unread: true }), { state: 'new', n: 0 })
})

check('finished is: not at work, nothing in the background, and read', () => {
  const g = group([
    conv('lead', 1),
    kid('read', 'lead', 1),
    kid('stopped', 'lead', 2, { status: 'stopped' }),
    kid('unread', 'lead', 1, { unread: true }),
    kid('bg', 'lead', 1, { tasks: [{ id: 't' }] }),
    kid('later', 'lead', 1, { failed: 'limit', autoContinue: { at: NOW } }),
    kid('comment', 'lead', 1, { commentsUnread: 2 }),
    kid('told', 'lead', 3, { unread: true, homeTells: true }), // new in its Home conversation, not here
  ])
  assert.equal(ids(g.home[0].done), 'read stopped told')
  assert.equal(g.home[0].live.length, 4)
  assert.equal(g.home[0].comments, 2)
})

check('the session something last happened in is first under its row, whenever it was started', () => {
  const a = { made: 9, status: 'running' }
  const under = (b, of = { of: 'lead' }) => {
    const more = of.owner ? { owner: of.owner } : { startedByHome: of.of }
    return group([conv('lead', 1), s('a', 3, { ...a, ...more }), s('b', 4, { made: 5, status: 'running', ...more, ...b }), s('c', 2, { made: 7, status: 'running', ...more })])
  }
  assert.equal(ids(under().home[0].live), 'c a b')
  assert.equal(ids(under({ status: 'waiting', updatedAt: NOW }).home[0].live), 'b c a')
  assert.equal(ids(under({ status: 'idle', unread: true, updatedAt: NOW }).home[0].live), 'b c a')
  // Its agent at work, or read by me, doesn't move it: only what happens in it.
  assert.equal(ids(under({ activity: 'edit', activityLabel: 'main.go' }).home[0].live), 'c a b')
  // The same under a person's row, and for those whose conversation is gone.
  assert.equal(ids(under({ updatedAt: NOW }, { owner: 'bob' }).people[0].live), 'b c a')
  assert.equal(ids(under({ updatedAt: NOW }, { of: 'gone' }).loose.live), 'b c a')
})

check('the conversation something last happened in is first, itself or a session under it', () => {
  const a = conv('a', 5, { made: 500 })
  const b = conv('b', 1, { made: 900 })
  const old = conv('old', 26, { made: 100 })
  const daily = conv('daily', 3, { made: 3, schedule: 'x' })
  assert.equal(convs(group([old, daily, a, b]).home), 'b daily a old')
  assert.equal(convs(group([old, daily, { ...a, updatedAt: NOW }, b]).home), 'a b daily old')
  assert.equal(convs(group([old, daily, a, b, kid('k', 'old', 0)]).home), 'old b daily a')
  // An earlier run of a schedule, or a session it started, counts for its row.
  assert.equal(convs(group([old, daily, a, b, conv('before', 0.5, { made: 30, schedule: 'x' })]).home), 'daily b a old')
  // Those not used lately, too.
  assert.equal(convs(group([conv('q', 90, { made: 900 }), conv('p', 100, { made: 200 }), kid('k', 'p', 80)]).quiet), 'p q')
})

check('cut off by one restart, at the same moment, they go by when they were started, however they come in', () => {
  const cut = { status: 'error', unread: true }
  const all = [conv('lead', 9, { made: 90 }), conv('other', 9, { made: 50 }), kid('a', 'lead', 1, { made: 5, ...cut }), kid('b', 'lead', 1, { made: 3, ...cut }), kid('c', 'other', 1, { made: 4, ...cut })]
  for (const l of [all, [...all].reverse()]) {
    const g = group(l)
    assert.equal(convs(g.home), 'other lead')
    assert.equal(ids(g.home[1].live), 'b a')
  }
})

check('conversations not used for three days are put away, unless something goes on in them', () => {
  const q = (more = {}, kids = [], extra) => {
    const g = group([conv('c', 80, more), ...kids], extra)
    return g.quiet.length ? 'quiet' : g.home.length ? 'home' : 'nowhere'
  }
  assert.equal(QUIET_AFTER, 3 * DAY)
  assert.equal(q(), 'quiet')
  assert.equal(q({}, [kid('k', 'c', 75)]), 'quiet')
  assert.equal(q({}, [kid('k', 'c', 20)]), 'home')
  assert.equal(q({}, [kid('k', 'c', 75, { status: 'running' })]), 'home')
  assert.equal(q({}, [kid('k', 'c', 75, { unread: true })]), 'home')
  assert.equal(q({}, [kid('k', 'c', 75, { commentsUnread: 1 })]), 'home')
  assert.equal(q({ unread: true }), 'home')
  assert.equal(q({ status: 'running' }), 'home')
  assert.equal(q({ commentsUnread: 1 }), 'home')
  // On screen, itself or a session under it.
  assert.equal(q({}, [], { active: 'c' }), 'home')
  assert.equal(q({}, [kid('k', 'c', 75)], { active: 'k' }), 'home')
})

check('a schedule’s conversations are one row, the latest one’s, with the earlier ones under it', () => {
  const run = (id, at, more) => conv(id, at, { schedule: 'daily', ...more })
  const g = group([run('mon', 50), run('wed', 2), run('tue', 26, { unread: true }), kid('k', 'mon', 49), conv('other', 5)])
  assert.equal(convs(g.home), 'wed other')
  assert.equal(ids(g.home[0].live), 'tue')
  assert.equal(ids(g.home[0].done), 'k mon')
})

check('what no conversation in the list can hold is still in it: the conversation is gone or archived, or Home’s schedule started it', () => {
  const g = group([conv('lead', 1), conv('shelved', 1, { archived: true }), kid('a', 'gone', 1), kid('b', 'shelved', 2), kid('c', 'home', 3, { schedule: 'x' })])
  assert.equal(convs(g.home), 'lead')
  assert.equal(ids(g.loose.done), 'a b c')
  // With the archived ones shown, its conversation is back.
  const all = group([conv('shelved', 90, { archived: true }), kid('b', 'shelved', 90)], { showArchived: true })
  assert.equal(convs(all.home), 'shelved')
  assert.equal(ids(all.home[0].done), 'b')
  assert.equal(all.loose.done.length, 0)
})

check('other people’s sessions are by person, by name', () => {
  const g = group([conv('lead', 1), s('x', 1, { owner: 'carol' }), s('y', 2, { owner: 'bob', status: 'running' }), s('z', 1, { owner: 'bob', status: 'waiting' })], { name: (id) => ({ bob: 'Bob', carol: 'Carol' })[id] })
  assert.deepEqual(g.people.map((p) => p.id), ['bob', 'carol'])
  assert.equal(ids(g.people[0].live), 'z y')
  // It waits for Bob: nothing of mine to do.
  assert.equal(ids(g.needs), '')
  assert.deepEqual([g.people[0].state, g.people[0].n], ['working', 1])
})

check('nothing in the list says what another person’s Home does, even if the server let it out', () => {
  // (It doesn't: Session.ForUser in internal/model takes startedByHome out.)
  const theirs = [s('x', 1, { owner: 'bob', startedByHome: 'bob-home', doneAsk: 0 }), s('y', 1, { owner: 'bob', startedByHome: 'lead' }), s('z', 1, { owner: 'bob', startedByHome: 'home' })]
  const g = group([conv('lead', 1), ...theirs])
  assert.equal(g.home[0].live.length + g.home[0].done.length, 0)
  assert.equal(g.loose.live.length + g.loose.done.length, 0)
  assert.equal(ids(g.people[0].done), 'x y z')
  // Someone who only sees them doesn't use Home by that.
  assert.equal(usesHome({ sessions: theirs, mine, homeChat }), false)
})

check('the filters above the list let through what they always did', () => {
  const all = [conv('lead', 1), conv('chat', 1), kid('a', 'lead', 1), kid('b', 'lead', 1, { projectId: 'blog', status: 'waiting' }), s('own', 1), s('own2', 1, { projectId: 'blog' }), s('x', 1, { owner: 'bob', projectId: 'blog' })]
  const by = (match) => {
    const g = group(all, { match })
    // A conversation the filter leaves out is there only as the head of what it started.
    const heads = [...g.home, ...g.quiet].filter((c) => !match(c.s))
    for (const c of heads) assert.ok(c.live.length + c.done.length, c.s.id)
    const p = places(g)
    return [...new Set([...p.needs, ...p.below])].filter((id) => !heads.some((c) => c.s.id === id)).sort().join(' ')
  }
  for (const match of [(x) => x.projectId === 'blog', (x) => x.projectId === 'home', (x) => !homeChat(x), mine, (x) => mine(x) && x.shared])
    assert.equal(by(match), all.filter(match).map((x) => x.id).sort().join(' '))
  assert.equal(by((x) => x.projectId === 'blog'), 'b own2 x')
})

// Lists of all kinds, made up from a seed.
function madeUp(seed, home) {
  const r = () => ((seed = (Math.imul(seed, 1103515245) + 12345) >>> 0) >>> 8) / 2 ** 24
  const pick = (l) => l[Math.floor(r() * l.length)]
  const list = []
  for (let i = 0; i < 40; i++) {
    const own = r() < 0.75
    const chat = home && own && r() < 0.25
    list.push(
      s('s' + i, r() * 200, {
        made: 200 + r() * 200,
        owner: own ? 'alice' : pick(['bob', 'carol']),
        projectId: chat ? pick(['home', 'home-acme']) : pick(['recipes', 'blog']),
        status: pick(['idle', 'idle', 'idle', 'stopped', 'running', 'starting', 'waiting', 'error']),
        ...(r() < 0.3 && { unread: true }),
        ...(r() < 0.2 && { failed: 'error' }),
        ...(r() < 0.2 && { archived: true }),
        ...(r() < 0.2 && { homeTells: own }),
        ...(r() < 0.2 && { schedule: pick(['p', 'q']) }),
        ...(r() < 0.1 && { commentsUnread: 1 }),
        ...(r() < 0.1 && { tasks: [{ id: 't' }] }),
        ...(home && own && !chat && r() < 0.6 && { startedByHome: pick(['s1', 's2', 's3', 's4', 's5', 's6', 'gone', 'home']) }),
      }),
    )
  }
  return list
}

check('every session is in the list, in one place, or at the top besides', () => {
  for (let seed = 1; seed <= 300; seed++)
    for (const showArchived of [false, true]) {
      const all = madeUp(seed, true)
      const { needs, below } = places(group(all, { showArchived }))
      const want = all.filter((x) => showArchived || !x.archived)
      assert.equal(new Set(below).size, below.length, 'twice: ' + below)
      assert.deepEqual([...new Set([...needs, ...below])].sort(), want.map((x) => x.id).sort())
      assert.deepEqual([...needs].sort(), want.filter((x) => mine(x) && ['needs', 'failed'].includes(state(x))).map((x) => x.id).sort())
    }
})

check('without Home the list is what it was: what needs me, those at work, then the latest', () => {
  // (As Sidebar.tsx had it before there were groups.)
  const seen = (x) => x.unread && (x.status === 'idle' || x.status === 'stopped')
  const waits = (x) => x.status === 'waiting' || (x.doneAsk || 0) > 0
  const failed = (x) => (x.status === 'error' && !!x.unread) || !!(seen(x) && x.failed)
  const needsMe = (x) => mine(x) && (waits(x) || failed(x))
  const atWork = (x) => x.status === 'running' || x.status === 'starting' || !!x.tasks?.length
  const rank = (x) => (needsMe(x) ? (waits(x) ? 0 : 1) : atWork(x) ? 2 : 3)
  for (let seed = 1; seed <= 300; seed++) {
    const all = madeUp(seed, false)
    assert.equal(usesHome({ sessions: all, mine, homeChat }), false)
    const sorted = all.filter((x) => !x.archived).sort((a, b) => rank(a) - rank(b) || b.updatedAt - a.updatedAt)
    const g = group(all, { plain: true })
    assert.equal(ids(g.needs), ids(sorted.filter(needsMe)))
    assert.equal(ids(g.own), ids(sorted.filter((x) => !needsMe(x))), 'seed ' + seed)
    assert.equal(g.home.length + g.quiet.length + g.people.length + g.loose.live.length + g.loose.done.length, 0)
  }
})

check('one Home conversation, or one session Home started, is using Home, archived or not', () => {
  const uses = (...sessions) => usesHome({ sessions, mine, homeChat })
  assert.equal(uses(s('own')), false)
  assert.equal(uses(conv('c')), true)
  assert.equal(uses(conv('c', 1, { archived: true })), true)
  assert.equal(uses(kid('k', 'home', 1)), true)
})

check('held in place, rows keep their places and say what is so now', () => {
  const lead = conv('lead', 1)
  const a = kid('a', 'lead', 1, { made: 9, status: 'running' })
  const b = kid('b', 'lead', 1, { made: 8, status: 'running' })
  const own = s('own', 1)
  const own2 = s('own2', 2)
  const g = group([lead, a, b, own, own2, s('x', 1, { owner: 'bob' })])
  // a ends and is read, own2 starts, b waits for me, own is deleted, one comes in.
  const now = new Map([lead, { ...a, status: 'idle' }, { ...b, status: 'waiting' }, { ...own2, status: 'running', updatedAt: NOW }, s('new', 0), s('x', 1, { owner: 'bob', unread: true })].map((x) => [x.id, x]))
  const h = inPlace(g, (id) => now.get(id), state)
  assert.equal(ids(h.home[0].live), 'b a')
  assert.equal(h.home[0].live[1].status, 'idle')
  assert.deepEqual([h.home[0].state, h.home[0].n], ['needs', 1])
  assert.equal(ids(h.own), 'own2')
  assert.equal(ids(h.needs), '')
  assert.equal(h.people[0].state, 'new')
  // Let go, all of it goes where it belongs.
  const l = group([...now.values()])
  assert.equal(ids(l.needs), 'b')
  assert.equal(ids(l.home[0].done), 'a')
  assert.equal(ids(l.own), 'own2 new')
})

check('a row’s time is the latest of the sessions in it, and the rows of conversations go by it', () => {
  const g = group([conv('a', 5), kid('a1', 'a', 2), kid('a2', 'a', 3), conv('b', 1), kid('b1', 'b', 4), kid('x', 'gone', 6), kid('y', 'gone', 7), s('z', 8, { owner: 'bob' }), s('w', 3, { owner: 'bob', status: 'running' })])
  const ago = (b) => (NOW - b.at) / 3600_000
  assert.deepEqual(g.home.map((c) => [c.s.id, ago(c)]), [['b', 1], ['a', 2]])
  assert.equal(ago(g.loose), 6)
  assert.equal(ago(g.people[0]), 3)
  for (let seed = 1; seed <= 300; seed++)
    for (const match of [() => true, (x) => x.projectId === 'blog']) {
      const g = group(madeUp(seed, true), { match })
      for (const l of [g.home, g.quiet]) assert.deepEqual(l.map((c) => c.at), l.map((c) => c.at).sort((a, b) => b - a), 'seed ' + seed)
      const latest = (l) => Math.max(...l.map((x) => x.updatedAt))
      for (const c of [...g.home, ...g.quiet]) assert.equal(c.at, latest([c.s, ...c.live, ...c.done]))
      for (const b of [g.loose, ...g.people]) if (b.live.length + b.done.length) assert.equal(b.at, latest([...b.live, ...b.done]))
    }
  // Held in place, a row says when something last happened all the same.
  const now = new Map([conv('a', 5), kid('a1', 'a', 0), conv('b', 1)].map((x) => [x.id, x]))
  const h = inPlace(group([conv('a', 5), kid('a1', 'a', 2), conv('b', 1)]), (id) => now.get(id), state)
  assert.deepEqual(h.home.map((c) => [c.s.id, ago(c)]), [['b', 1], ['a', 0]])
})

// ---------------------------------------------------------------- the rows, drawn

const kept = new Map([['collie.list.open', JSON.stringify(['h:lead', 'done:h:lead', 'loose', 'p:bob', 'done:p:bob', 'quiet'])]])
globalThis.localStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) }
globalThis.fetch = () => new Promise(() => {})
const vite = await createServer({ root: path.resolve(import.meta.dirname, '..'), logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const store = await vite.ssrLoadModule('/src/store.ts')
const { lang } = await vite.ssrLoadModule('/src/i18n.ts')
const { Sidebar } = await vite.ssrLoadModule('/src/components/Sidebar.tsx')
const { h, options, render } = await import('preact')

const MIN = 60_000
const realNow = Date.now
let list
/** The sidebar with these sessions, at NOW; how long ago something happened in them is in minutes here. */
async function draw(sessions, { language = 'en', schedules = [], archived = false } = {}) {
  Date.now = () => NOW
  lang.value = language
  const people = ['alice', 'bob', 'carol'].map((id) => ({ id, name: id, displayName: id[0].toUpperCase() + id.slice(1) }))
  const project = (id, more) => ({ id, name: id, path: '/srv/' + id, runtime: 'host', createdAt: 1, updatedAt: 1, ...more })
  store.applyState({ me: people[0], users: people, projects: [project('home', { home: true }), project('recipes'), project('blog')], sessions: sessions.map((x) => ({ title: x.id, agent: 'claude', mode: 'default', cwd: '/srv', ...x })), schedules })
  store.route.value = { name: 'schedules', query: new URLSearchParams() }
  if (list) render(null, list)
  list = page.createElement('div')
  render(h(Sidebar), list)
  await nextFrame()
  if (!archived) return
  list.querySelectorAll('.list-foot')[0].children.at(-1).dispatch('click')
  await nextFrame()
}
const mins = (n) => n / 60
const only = (el, sel) => el.querySelectorAll(sel)[0]
/** The row with that title: its words for its state and its time, as they are read out. */
const row = (title) => list.querySelectorAll('.lrow').find((r) => only(r, '.lrow-title')?.textContent === title)
const end = (title) => {
  const go = only(row(title), '.lrow-go') || row(title)
  const [word, time] = ['.lrow-state', '.lrow-time'].map((c) => go.children.filter((x) => x.matches(c)))
  assert.ok(word.length <= 1 && time.length === 1, `${title}: one time, at most one word`)
  assert.equal(go.children.at(-1), time[0], `${title}: the time is last`)
  return (word[0]?.textContent || '') + time[0].textContent
}

check('every row of one line says how long ago something last happened in it, with a word for its state or without', async () => {
  const all = [
    conv('lead', mins(50)), kid('at work', 'lead', mins(3), { status: 'running' }), kid('unread', 'lead', mins(42), { unread: true }), kid('asks', 'lead', 2, { status: 'waiting' }), kid('broke', 'lead', 5, { unread: true, failed: 'error' }), kid('read', 'lead', 26),
    conv('answered', mins(15), { unread: true }),
    conv('talk', 7),
    conv('silent', 5 * 24),
    kid('left over', 'gone', 23, { unread: true }), kid('left over too', 'gone', 30),
    s('bobs', mins(12), { owner: 'bob', unread: true }), s('bobs other', 4, { owner: 'bob' }),
    s('carols', 48, { owner: 'carol' }),
  ]
  await draw(all)
  const want = {
    // Home's conversations, and those not used lately
    lead: '1 needs you, 3m', answered: 'New reply, 15m', talk: ', 7h', silent: ', 5d',
    // what is under one, the finished too
    'at work': 'Working, 3m', unread: 'New result, 42m', asks: 'Needs you, 2h', broke: 'Error, 5h', read: ', 1d',
    // what is left of others
    'Other sessions Home started': '1 new result, 23h', 'left over': 'New result, 23h',
    // other people
    Bob: '1 new result, 12m', bobs: 'New result, 12m', 'bobs other': ', 4h', Carol: ', 2d',
  }
  for (const [title, says] of Object.entries(want)) assert.equal(end(title), says, title)
  await draw(all, { language: 'ja' })
  assert.equal(end('lead'), '要対応 1、3分前')
  assert.equal(end('talk'), '、7時間前')
  assert.equal(end('Bob'), '新しい結果 1、12分前')
})

check('an archived row says it too', async () => {
  await draw([conv('lead', 1), kid('away', 'lead', 9 * 24, { archived: true }), conv('shelved', 2, { archived: true })], { archived: true })
  assert.equal(end('shelved'), ', 2h')
  assert.match(end('away'), /^, .*\d/)
})

check('a conversation a schedule starts has a clock alone on its row, which says when it runs', async () => {
  const sched = (id, cron) => ({ id, owner: 'alice', projectId: 'home', prompt: 'x', agent: 'claude', mode: 'default', cron, tz: 'UTC', createdAt: 1, updatedAt: 1 })
  await draw([conv('once a year', 3, { schedule: 'odd' }), conv('daily', 1, { schedule: 'daily' }), conv('deleted', 4, { schedule: 'none' })], { schedules: [sched('odd', '5 12 29 12 *'), sched('daily', '0 9 * * *')] })
  for (const [title, says, time] of [['once a year', '5 12 29 12 *', ', 3h'], ['daily', 'Every day at 09:00', ', 1h'], ['deleted', '', ', 4h']]) {
    const [mark, ...more] = row(title).all((x) => x.getAttribute('role') === 'img')
    assert.equal(more.length, 0)
    assert.equal(mark.getAttribute('aria-label'), ['Started by a schedule', says].filter(Boolean).join(' · '))
    assert.equal(mark.getAttribute('title'), mark.getAttribute('aria-label'))
    assert.equal(mark.textContent, '')
    // Nothing on the row reads as a time but its time.
    assert.equal(row(title).textContent, title + time)
  }
})

check('one that goes on by itself says when in words, apart from its time', async () => {
  const later = (h) => ({ failed: 'limit', resetsAt: NOW + h * 3600_000, autoContinue: { at: NOW + h * 3600_000 } })
  await draw([conv('lead', 1), kid('paused', 'lead', 3, later(3)), kid('past midnight', 'lead', 4, later(8)), kid('for days', 'lead', 5, later(69))], { language: 'ja' })
  assert.equal(end('paused'), '21:00 に続行、3時間前')
  // The time or the day, never both: they don't fit, and a time cut short is another time.
  assert.equal(end('past midnight'), '02:00 に続行、4時間前')
  assert.equal(end('for days'), '6/18 に続行、5時間前')
  assert.equal(only(row('paused'), '.lrow-state').children.length, 0, 'no clock: that is the mark of a schedule')
})

check('the times go on while the page stays open, and only those that say something else are drawn', async () => {
  const many = Array.from({ length: 200 }, (_, i) => kid('k' + i, 'lead', 24 + i / 10))
  await draw([conv('lead', 9), kid('new', 'lead', mins(3), { status: 'running' }), ...many, s('own', mins(5))])
  const own = () => only(only(list, '.srow'), '.srow-time').textContent
  assert.deepEqual([end('lead'), end('new'), end('k0'), own()], ['1 working, 3m', 'Working, 3m', ', 1d', '5m'])
  const drawn = {}
  const was = options.__r
  options.__r = (v) => {
    const name = v.type.displayName || v.type.name
    drawn[name] = (drawn[name] || 0) + 1
    was?.(v)
  }
  try {
    Date.now = () => NOW + 2 * MIN
    store.clock.value = Date.now()
    await nextFrame()
  } finally {
    options.__r = was
  }
  assert.deepEqual([end('lead'), end('new'), end('k0'), own()], ['1 working, 5m', 'Working, 5m', ', 1d', '7m'])
  // (Those two tell the time as well.)
  const { OpsBanner, UsagePanel, ...inList } = drawn
  assert.deepEqual(inList, { Ago: 3 }, 'drawn again')
})

check('the list it is given stays as it was', () => {
  const all = madeUp(7, true)
  const before = ids(all)
  group(all)
  assert.equal(ids(all), before)
})

let bad = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    bad++
    console.error(`FAIL ${name}\n  ${e.message.split('\n').join('\n  ')}`)
  }
  Date.now = realNow
}
await vite.close()
if (bad) process.exit(1)
console.log(`session groups: ${cases.length} cases ok`)
process.exit(0)
