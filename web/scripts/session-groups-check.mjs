// Checks how the session list is laid out (src/sessionGroups.ts) for people
// who use Home, that nothing is left out of it, that it says nothing of
// other people's Homes, and that it is as it always was for people who
// don't use Home (Vite strips its types, as not every Node can).
//   node scripts/session-groups-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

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

check('the list it is given stays as it was', () => {
  const all = madeUp(7, true)
  const before = ids(all)
  group(all)
  assert.equal(ids(all), before)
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
console.log(`session groups: ${cases.length} cases ok`)
