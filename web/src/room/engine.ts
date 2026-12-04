// The room: one robot per session, going about what its agent does (its
// session's status and activity), and the user's Home as a collie. Drawn
// on a canvas at the pictures' own size (CSS scales it up, pixelated),
// with the speech bubbles and name tags in an HTML layer over it.
import { DOORS, FOOT, ROOMS, SIZE, route, type Dir, type Pt, type RoomId, type Spot } from './world'
import { drawFrame, framesOf, type Art, type Frame, type Sheet } from './sprites'

export type AgentStatus = 'starting' | 'running' | 'waiting' | 'idle' | 'stopped' | 'error'

/** A session, as the room sees it. */
export interface AgentIn {
  id: string
  agent: 'claude' | 'codex'
  /** the owner's name for a tag; '' for mine */
  owner: string
  status: AgentStatus
  activity?: string
  label?: string
  unread: boolean
  failed?: 'error' | 'limit'
  /** work running in the background */
  tasks: number
  updatedAt: number
  commentAt?: number
}

/** The user's Home agent, drawn as a collie. */
export interface HomeIn {
  busy: boolean
  waiting: boolean
}

/** Texts the room shows, from the page (translated there). */
export interface Words {
  needsYou: string
  waitingFor: (name: string) => string
  done: string
  error: string
  limit: string
  starting: string
  background: (n: number) => string
  home: string
}

export interface EngineOpts {
  words: Words
  /** a robot (session id) or the collie ('home') was tapped; null: nothing */
  onSelect: (id: string | null) => void
  /** the world's size changed (pixels at scale 1) */
  onLayout: (w: number, h: number) => void
  reduced: boolean
}

type Pose = 'type' | 'idle' | 'wave' | 'sad' | 'sit' | 'sleep' | 'drink' | 'read' | 'think' | 'talk' | 'look'
type BubbleKind = 'small' | 'ask' | 'done' | 'err'
interface Bubble {
  kind: BubbleKind
  text: string
}
interface Way extends Pt {
  room: RoomId
  jump?: boolean
}
interface Mover extends Pt {
  room: RoomId
  path: Way[]
  dir: Dir
  moving: boolean
  pops: string[]
}
interface Agent extends Mover {
  in: AgentIn
  claim: string // the spot it holds ("room:list:i")
  goal: Way | null
  /** when it last set off for another spot */
  goalAt: number
  /** when what it does at work last changed */
  actSince: number
  /** when to look again at where it should be */
  replanAt: number
  pose: Pose
  face: Dir
  desk: number
  bubble: Bubble | null
  alpha: number
  leaving: boolean
  gone: boolean
  cheerUntil: number
  /** what it does at leisure, and until when */
  leisure: string
  leisureUntil: number
  phase: number
}
interface Dog extends Mover {
  mode: 'roam' | 'visit' | 'call'
  target: string | null
  wait: number
  rest: boolean
  barkUntil: number
  bubble: Bubble | null
}
interface Fx {
  name: string
  room: RoomId
  x: number
  y: number
  t0: number
  loop: boolean
  owner?: string
}

const WALK = 34
const HURRY = 54
const LOUNGE_ON = 7 // agents in the room before the lounge opens
const LOUNGE_OFF = 4
/** A command or thinking that goes on this long (s) takes it from its desk
 *  to the rack or the whiteboard; shorter ones it does at the desk. */
const LINGER = 4
const SLEEPY = 10 * 60_000 // idle this long: asleep

const rnd = <T>(a: T[]): T => a[Math.floor(Math.random() * a.length)]

export class RoomEngine {
  private ctx: CanvasRenderingContext2D
  private agents = new Map<string, Agent>()
  private dog: Dog | null = null
  private home: HomeIn | null = null
  private claims = new Map<string, string>()
  /** desk index → the agent whose desk it is */
  private desks = new Map<number, string>()
  private fx: Fx[] = []
  private els = new Map<string, HTMLElement>()
  /** this frame's bubbles, placed once all are known (placeBubbles) */
  private bubbles: { e: HTMLElement; x: number; y: number }[] = []
  private T = 0
  private last = 0
  private raf = 0
  private first = true
  lounge = false
  horizontal = true
  private width = 0
  selected: string | null = null

  constructor(
    private art: Art,
    private canvas: HTMLCanvasElement,
    private layer: HTMLElement,
    private opts: EngineOpts,
  ) {
    this.ctx = canvas.getContext('2d')!
    canvas.addEventListener('click', this.onClick)
    this.layout()
  }

  // ------------------------------------------------------------ input

  /** The sessions in the room now (and the Home), from the page. */
  update(list: AgentIn[], home: HomeIn | null) {
    const seen = new Set<string>()
    for (const inp of list) {
      seen.add(inp.id)
      const a = this.agents.get(inp.id)
      if (!a) this.arrive(inp)
      else this.change(a, inp)
    }
    for (const a of this.agents.values()) {
      if (!seen.has(a.in.id) && !a.leaving) this.leave(a)
    }
    this.setHome(home)
    const n = [...this.agents.values()].filter((a) => !a.leaving).length
    if (!this.lounge && n >= LOUNGE_ON) this.setLounge(true)
    else if (this.lounge && n <= LOUNGE_OFF) this.setLounge(false)
    for (const a of this.agents.values()) this.plan(a)
    this.first = false
  }

  /** The stage's width in CSS pixels: wide enough, the rooms go side by side. */
  setWidth(w: number) {
    if (Math.abs(w - this.width) < 1) return
    this.width = w
    for (const e of this.els.values()) delete e.dataset.w // their sizes follow the stage's
    this.layout()
  }

  select(id: string | null) {
    this.selected = id
  }

  start() {
    if (this.raf) return
    this.last = performance.now()
    const frame = (now: number) => {
      this.raf = requestAnimationFrame(frame)
      if (document.hidden) {
        this.last = now
        return
      }
      const dt = Math.min(0.1, (now - this.last) / 1000)
      this.last = now
      this.tick(dt)
      this.draw()
    }
    this.raf = requestAnimationFrame(frame)
  }

  stop() {
    cancelAnimationFrame(this.raf)
    this.raf = 0
  }

  destroy() {
    this.stop()
    this.canvas.removeEventListener('click', this.onClick)
    this.layer.replaceChildren()
  }

  // ------------------------------------------------------------ layout

  private offset(room: RoomId): Pt {
    if (room === 'office' || !this.lounge) return { x: 0, y: 0 }
    return this.horizontal ? { x: SIZE, y: 0 } : { x: 0, y: SIZE }
  }

  private layout() {
    const horizontal = this.width === 0 || this.width >= 600
    this.horizontal = horizontal
    const w = this.lounge && horizontal ? 2 * SIZE : SIZE
    const h = this.lounge && !horizontal ? 2 * SIZE : SIZE
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w
      this.canvas.height = h
      this.ctx.imageSmoothingEnabled = false
    }
    this.opts.onLayout(w, h)
  }

  private setLounge(on: boolean) {
    this.lounge = on
    if (!on) {
      // Everyone in the lounge comes back through the door.
      for (const a of [...this.agents.values()]) {
        if (a.room === 'lounge') this.place(a, 'office', DOORS.officeEast.in)
        a.goal = null
        a.leisureUntil = 0
      }
      if (this.dog?.room === 'lounge') this.place(this.dog, 'office', DOORS.officeEast.in)
      for (const k of [...this.claims.keys()]) if (k.startsWith('lounge:')) this.claims.delete(k)
    } else {
      for (const a of this.agents.values()) a.leisureUntil = 0
    }
    this.layout()
  }

  private place(m: Mover, room: RoomId, p: Pt) {
    m.room = room
    m.x = p.x
    m.y = p.y
    m.path = []
    m.moving = false
  }

  // ------------------------------------------------------------ agents

  private arrive(inp: AgentIn) {
    const a: Agent = {
      in: inp,
      room: 'office',
      x: DOORS.outside.out.x,
      y: DOORS.outside.out.y + 6,
      path: [],
      dir: 'north',
      moving: false,
      pops: [],
      claim: '',
      goal: null,
      goalAt: -99,
      actSince: this.T,
      replanAt: 0,
      pose: 'idle',
      face: 'south',
      desk: -1,
      bubble: null,
      alpha: this.first ? 1 : 0,
      leaving: false,
      gone: false,
      cheerUntil: 0,
      leisure: '',
      leisureUntil: 0,
      phase: Math.random() * 10,
    }
    this.agents.set(inp.id, a)
    if (this.first) {
      // Already here when the room opened: at its place, no walking in.
      this.plan(a)
      if (a.goal) this.place(a, a.goal.room, a.goal)
    } else if (!this.opts.reduced) {
      this.fx.push({ name: 'sparkle', room: 'office', x: DOORS.outside.in.x, y: DOORS.outside.in.y - FOOT, t0: this.T, loop: false })
    }
  }

  private change(a: Agent, inp: AgentIn) {
    const was = a.in
    a.in = inp
    if (inp.activity !== was.activity || inp.label !== was.label || inp.status !== was.status) a.actSince = this.T
    const turnEnded = (was.status === 'running' || was.status === 'waiting' || was.status === 'starting') && (inp.status === 'idle' || inp.status === 'stopped')
    if (turnEnded && inp.unread && !inp.failed) this.celebrate(a)
    if (inp.status === 'waiting' && was.status !== 'waiting' && !inp.owner) this.dogVisit(a.in.id)
    if ((inp.status === 'error' || inp.failed === 'error') && was.status !== 'error' && was.failed !== 'error') a.pops.push('💥')
    if (inp.commentAt && was.commentAt && inp.commentAt > was.commentAt) a.pops.push('💬')
    if (inp.status !== was.status) a.leisureUntil = 0
  }

  private leave(a: Agent) {
    a.leaving = true
    this.release(a)
    if (a.desk >= 0 && this.desks.get(a.desk) === a.in.id) this.desks.delete(a.desk)
    a.desk = -1
    a.goal = null
  }

  private celebrate(a: Agent) {
    a.cheerUntil = this.T + 2.4
    if (!this.opts.reduced) this.fx.push({ name: 'confetti', room: a.room, x: a.x, y: a.y - FOOT - 10, t0: this.T, loop: false })
    a.pops.push('🎉')
    for (const b of this.agents.values()) {
      if (b === a || b.leaving || !(b.in.status === 'idle' || b.in.status === 'stopped') || b.room !== a.room) continue
      if (Math.random() < 0.7) {
        const delay = 0.3 + Math.random() * 0.8
        setTimeout(() => {
          b.cheerUntil = this.T + 1.6
          b.pops.push(rnd(['👏', '✨', '🎉']))
        }, delay * 1000)
      }
    }
    if (!a.in.owner) this.dogVisit(a.in.id)
  }

  private release(a: Agent) {
    if (a.claim && this.claims.get(a.claim) === a.in.id) this.claims.delete(a.claim)
    a.claim = ''
  }

  /** A spot of a list for a: the one it holds, else a free one, else any. */
  private pick(a: Agent, room: RoomId, list: string): Spot | null {
    const spots = ROOMS[room].spots[list]
    if (!spots?.length) return null
    const key = (i: number) => `${room}:${list}:${i}`
    const held = spots.findIndex((_, i) => key(i) === a.claim)
    if (held >= 0) return spots[held]
    const free = spots.map((_, i) => i).filter((i) => !this.claims.has(key(i)))
    if (!free.length) return null
    const i = rnd(free)
    this.release(a)
    this.claims.set(key(i), a.in.id)
    a.claim = key(i)
    return spots[i]
  }

  /** a's own desk; one that is free, or one whose agent is at leisure, if it has none. */
  private deskOf(a: Agent): Spot | null {
    const desks = ROOMS.office.spots.desk
    if (a.desk < 0 || this.desks.get(a.desk) !== a.in.id) {
      a.desk = -1
      const atWork = (id: string) => {
        const b = this.agents.get(id)
        return !!b && !b.leaving && (b.in.status !== 'idle' && b.in.status !== 'stopped' || b.in.tasks > 0)
      }
      let i = desks.findIndex((_, i) => !this.desks.has(i))
      if (i < 0) i = desks.findIndex((_, i) => !atWork(this.desks.get(i)!))
      if (i < 0) return null
      const was = this.agents.get(this.desks.get(i) || '')
      if (was) was.desk = -1
      this.desks.set(i, a.in.id)
      a.desk = i
    }
    this.release(a) // the spot it held elsewhere
    return desks[a.desk]
  }

  /** Where a goes and what it does there, from its session. */
  private plan(a: Agent) {
    const w = this.opts.words
    const inp = a.in
    let room: RoomId = 'office'
    let spot: Spot | null = null
    let pose: Pose = 'idle'
    let bubble: Bubble | null = null
    // At work, it stays where it is a few seconds before going elsewhere.
    const hold = inp.status === 'running' && !!a.goal && a.goal.room === 'office' && this.T - a.goalAt < 6
    const take = (list: string): Spot | null => {
      if (hold) return null
      return list === 'desk' ? this.deskOf(a) : this.pick(a, 'office', list)
    }
    const desk = () => {
      spot = take('desk') ?? take('floor')
    }
    if (a.leaving) {
      a.bubble = null
      if (!a.goal) {
        a.goal = { room: 'office', ...DOORS.outside.out }
        this.walk(a, 'office', DOORS.outside.in)
        a.path.push({ room: 'office', ...DOORS.outside.out })
      }
      return
    }
    const failedError = inp.status === 'error' || (inp.failed === 'error' && inp.status !== 'running' && inp.status !== 'starting')
    if (inp.status === 'waiting') {
      spot = this.pick(a, 'office', 'front')
      pose = 'wave'
      bubble = { kind: 'ask', text: '✋ ' + (inp.owner ? w.waitingFor(inp.owner) : w.needsYou) }
    } else if (failedError) {
      desk()
      pose = 'sad'
      bubble = { kind: 'err', text: '⚠️ ' + w.error }
    } else if (inp.status === 'starting') {
      desk()
      pose = 'type'
      bubble = { kind: 'small', text: '👋 ' + w.starting }
    } else if (inp.status === 'running') {
      const label = inp.label ? ' ' + inp.label : ''
      const lasting = this.T - a.actSince >= LINGER
      switch (inp.activity) {
        case 'run':
          spot = lasting ? take('rack') : null
          if (!spot) desk()
          pose = 'type'
          bubble = { kind: 'small', text: '▶️' + label }
          break
        case 'think':
          spot = lasting ? take('board') : null
          if (!spot) desk()
          pose = 'think'
          bubble = { kind: 'small', text: '💭' }
          break
        case 'read':
          desk()
          pose = 'read'
          bubble = { kind: 'small', text: '📖' + label }
          break
        default: {
          desk()
          pose = 'type'
          const icon: Record<string, string> = { edit: '✏️', web: '🌐', agent: '👥', write: '💬', tool: '🔧' }
          bubble = { kind: 'small', text: (icon[inp.activity || ''] || '⌨️') + label }
        }
      }
    } else if (inp.tasks > 0) {
      spot = this.pick(a, 'office', 'rack')
      if (!spot) desk()
      pose = 'look'
      bubble = { kind: 'small', text: '⏳ ' + w.background(inp.tasks) }
    } else {
      // At leisure: the lounge when it is open, else the office's couch and floor.
      ;({ room, spot, pose } = this.leisure(a))
      if (inp.failed === 'limit') {
        pose = 'sleep'
        bubble = { kind: 'small', text: '⏳ ' + w.limit }
      } else if (inp.unread && !inp.owner) {
        bubble = { kind: 'done', text: '✅ ' + w.done }
      } else if (Date.now() - inp.updatedAt > SLEEPY && (pose === 'sit' || pose === 'idle')) {
        pose = 'sleep'
        bubble = { kind: 'small', text: '💤' }
      }
    }
    a.pose = pose
    a.bubble = bubble
    if (hold && !spot) {
      // where it was going, for now (its face stays)
      return
    }
    if (!spot) spot = this.pick(a, 'office', 'floor') ?? ROOMS.office.spots.floor[0]
    a.face = spot.face
    const g = a.goal
    if (!g || g.room !== room || g.x !== spot.x || g.y !== spot.y) {
      a.goal = { room, x: spot.x, y: spot.y }
      a.goalAt = this.T
      if (this.opts.reduced) this.place(a, room, spot)
      else this.walk(a, room, spot)
    }
  }

  private leisure(a: Agent): { room: RoomId; spot: Spot | null; pose: Pose } {
    const held = a.claim.split(':')
    if (this.T < a.leisureUntil && a.leisure && held[1] && (held[0] === 'office' || this.lounge)) {
      const room = held[0] as RoomId
      const spot = held[1].startsWith('pair') ? ROOMS[room].pairs[Number(held[1][4])][Number(held[1][5])] : this.pick(a, room, held[1])
      if (spot) return { room, spot, pose: this.leisurePose(a, room, held[1]) }
    }
    a.leisureUntil = this.T + 18 + Math.random() * 30
    // Unread: sits where it is easily seen; asleep: stays seated.
    const options: [RoomId, string][] = this.lounge
      ? [
          ['lounge', 'couch'],
          ['lounge', 'couch'],
          ['lounge', 'beanbag'],
          ['lounge', 'coffee'],
          ['lounge', 'arcade'],
          ['lounge', 'shelf'],
          ['lounge', 'pair'],
          ['lounge', 'pair'],
          ['lounge', 'floor'],
        ]
      : [
          ['office', 'couch'],
          ['office', 'pair'],
          ['office', 'floor'],
        ]
    for (let tries = 0; tries < 6; tries++) {
      const [room, list] = rnd(options)
      const spot = list === 'pair' ? this.pickPair(a, room) : this.pick(a, room, list)
      if (spot) {
        a.leisure = list
        return { room, spot, pose: this.leisurePose(a, room, a.claim.split(':')[1]) }
      }
    }
    a.leisure = 'floor'
    const room: RoomId = this.lounge ? 'lounge' : 'office'
    return { room, spot: this.pick(a, room, 'floor'), pose: 'idle' }
  }

  /** A spot of a chat pair, the other half taken first if someone is there. */
  private pickPair(a: Agent, room: RoomId): Spot | null {
    const pairs = ROOMS[room].pairs
    const key = (p: number, h: number) => `${room}:pair${p}${h}:0`
    for (let p = 0; p < pairs.length; p++) {
      for (let h = 0; h < 2; h++) {
        if (!this.claims.has(key(p, h)) && this.claims.has(key(p, 1 - h))) return this.claimPair(a, room, p, h)
      }
    }
    const free: [number, number][] = []
    pairs.forEach((_, p) => [0, 1].forEach((h) => !this.claims.has(key(p, h)) && free.push([p, h])))
    if (!free.length) return null
    const [p, h] = rnd(free)
    return this.claimPair(a, room, p, h)
  }

  private claimPair(a: Agent, room: RoomId, p: number, h: number): Spot {
    this.release(a)
    a.claim = `${room}:pair${p}${h}:0`
    this.claims.set(a.claim, a.in.id)
    return ROOMS[room].pairs[p][h]
  }

  private leisurePose(a: Agent, room: RoomId, list: string): Pose {
    if (list.startsWith('pair')) {
      const other = `${room}:pair${list[4]}${1 - Number(list[5])}:0`
      const b = this.agents.get(this.claims.get(other) || '')
      return b && !b.moving && !a.moving ? 'talk' : 'idle'
    }
    return ({ couch: 'sit', beanbag: 'sit', coffee: 'drink', arcade: 'type', shelf: 'read' } as Record<string, Pose>)[list] || 'idle'
  }

  /** Sets off for spot g in room (through the door between the rooms if need be). */
  private walk(m: Mover, room: RoomId, g: Pt) {
    const here = { x: m.x, y: m.y }
    const legs: Way[] = []
    const add = (r: RoomId, pts: Pt[]) => pts.forEach((p) => legs.push({ room: r, x: p.x, y: p.y }))
    if (m.room === room) add(room, route(room, here, g))
    else if (m.room === 'office') {
      add('office', route('office', here, DOORS.officeEast.in))
      legs.push({ room: 'office', ...DOORS.officeEast.out })
      legs.push({ room: 'lounge', ...DOORS.loungeWest.out, jump: true })
      add('lounge', [DOORS.loungeWest.in, ...route('lounge', DOORS.loungeWest.in, g)])
    } else {
      add('lounge', route('lounge', here, DOORS.loungeWest.in))
      legs.push({ room: 'lounge', ...DOORS.loungeWest.out })
      legs.push({ room: 'office', ...DOORS.officeEast.out, jump: true })
      add('office', [DOORS.officeEast.in, ...route('office', DOORS.officeEast.in, g)])
    }
    m.path = legs
  }

  // ------------------------------------------------------------ Home

  private setHome(home: HomeIn | null) {
    this.home = home
    if (!home) {
      this.dog = null
      return
    }
    if (!this.dog) {
      const p = ROOMS.office.spots.floor[1]
      this.dog = { room: 'office', x: p.x, y: p.y, path: [], dir: 'south', moving: false, pops: [], mode: 'roam', target: null, wait: 2, rest: false, barkUntil: 0, bubble: null }
    }
    const d = this.dog
    d.bubble = home.waiting ? { kind: 'ask', text: '✋ ' + this.opts.words.needsYou } : home.busy ? { kind: 'small', text: '💭' } : null
    if (home.waiting && d.mode !== 'call') {
      d.mode = 'call'
      d.target = null
      d.rest = false
      this.walk(d, 'office', ROOMS.office.spots.front[3])
    } else if (!home.waiting && d.mode === 'call') {
      d.mode = 'roam'
      d.wait = 0
    }
  }

  private dogVisit(id: string) {
    const d = this.dog
    if (!d || d.mode === 'call') return
    d.mode = 'visit'
    d.target = id
    d.rest = false
    d.wait = 0
    d.path = []
  }

  private dogTick(dt: number) {
    const d = this.dog
    if (!d) return
    if (d.mode === 'visit') {
      const a = d.target ? this.agents.get(d.target) : undefined
      if (!a || a.leaving) {
        d.mode = 'roam'
      } else if (!d.path.length && !a.moving) {
        const near = { x: Math.max(20, Math.min(236, a.x + 16)), y: Math.max(96, Math.min(236, a.y + 4)) }
        if (d.room !== a.room || Math.hypot(d.x - near.x, d.y - near.y) > 4) {
          this.walk(d, a.room, near)
        } else {
          d.wait += dt
          if (d.wait > 0.4 && d.barkUntil < this.T - 3) {
            d.barkUntil = this.T + 1.2
            d.pops.push('♪')
          }
          if (d.wait > 5) {
            d.mode = 'roam'
            d.wait = 2
          }
        }
      }
    } else if (d.mode === 'roam' && !d.path.length) {
      d.wait -= dt
      if (d.wait <= 0) {
        const busy = this.home?.busy
        const mine = [...this.agents.values()].filter((a) => !a.in.owner && !a.leaving && a.in.status === 'running')
        if (busy && mine.length && Math.random() < 0.6) {
          this.dogVisit(rnd(mine).in.id)
        } else if (!busy && Math.random() < 0.35) {
          d.rest = true // lies down a while
          d.wait = 8 + Math.random() * 10
        } else {
          d.rest = false
          const room: RoomId = this.lounge && Math.random() < 0.5 ? 'lounge' : 'office'
          this.walk(d, room, rnd(ROOMS[room].spots.floor))
          d.wait = 3 + Math.random() * 5
        }
      }
    } else if (d.mode === 'call' && !d.path.length && d.barkUntil < this.T - 4) {
      d.barkUntil = this.T + 1.2
    }
    this.move(d, dt, d.mode === 'roam' ? WALK + 4 : 78)
  }

  // ------------------------------------------------------------ time

  private move(m: Mover, dt: number, speed: number) {
    if (!m.path.length) {
      m.moving = false
      return
    }
    const p = m.path[0]
    if (p.jump || p.room !== m.room) {
      // through the door: on the other side, the rest of the way still to go
      const rest = m.path.slice(1)
      this.place(m, p.room, p)
      m.path = rest
      m.moving = rest.length > 0
      return
    }
    const dx = p.x - m.x, dy = p.y - m.y, d = Math.hypot(dx, dy)
    if (d < 1) {
      m.x = p.x
      m.y = p.y
      m.path.shift()
      m.moving = m.path.length > 0
      return
    }
    const step = Math.min(d, speed * dt)
    m.x += (dx / d) * step
    m.y += (dy / d) * step
    m.moving = true
    m.dir = Math.abs(dx) > Math.abs(dy) ? (dx > 0 ? 'east' : 'west') : dy > 0 ? 'south' : 'north'
  }

  private tick(dt: number) {
    this.T += dt
    for (const a of this.agents.values()) {
      const want = a.leaving && !a.path.length ? 0 : 1
      a.alpha += (want - a.alpha) * Math.min(1, dt * (want ? 4 : 6))
      if (!a.leaving && !a.path.length && this.T > a.leisureUntil && a.leisureUntil > 0 && (a.in.status === 'idle' || a.in.status === 'stopped') && !a.in.tasks) {
        // Done with that: something else to do (unread ones stay put to be seen).
        if (a.in.unread && !a.in.owner) a.leisureUntil = this.T + 20
        else this.plan(a)
      }
      if (!a.path.length && (a.pose === 'talk' || a.pose === 'idle') && a.claim.includes(':pair')) {
        a.pose = this.leisurePose(a, a.room, a.claim.split(':')[1])
      }
      if (a.in.status === 'running' && !a.leaving && this.T >= a.replanAt) {
        // what it does goes on: off to the rack, say, or back once the hold is over
        a.replanAt = this.T + 1
        this.plan(a)
      }
      this.move(a, dt, a.in.status === 'waiting' ? HURRY : WALK)
      if (a.leaving && !a.path.length && a.alpha < 0.03) a.gone = true
    }
    for (const [id, a] of this.agents) {
      if (a.gone) {
        this.release(a)
        this.agents.delete(id)
        if (this.selected === id) this.opts.onSelect(null)
      }
    }
    this.dogTick(dt)
    if (Math.random() < dt * 0.25) this.chat()
    // smoke over agents that ended in an error
    for (const a of this.agents.values()) {
      const err = a.pose === 'sad' && !a.moving && !this.opts.reduced
      const has = this.fx.some((f) => f.owner === a.in.id)
      if (err && !has) this.fx.push({ name: 'smoke', room: a.room, x: a.x + 10, y: a.y - FOOT - 18, t0: this.T, loop: true, owner: a.in.id })
      if (!err && has) this.fx = this.fx.filter((f) => f.owner !== a.in.id)
    }
  }

  /** Two agents at leisure next to each other say something now and then. */
  private chat() {
    const idle = [...this.agents.values()].filter((a) => !a.moving && !a.leaving && (a.in.status === 'idle' || a.in.status === 'stopped') && a.pose !== 'sleep')
    for (const p of idle) {
      for (const q of idle) {
        if (p !== q && p.room === q.room && Math.hypot(p.x - q.x, p.y - q.y) < 50) {
          p.pops.push(rnd(['💬', '☕', '♪', '😆']))
          setTimeout(() => q.pops.push(rnd(['😄', '♪', '👍', '💬'])), 700)
          return
        }
      }
    }
  }

  // ------------------------------------------------------------ drawing

  private frame(sh: Sheet, anim: string, dir: string, fps: number, phase = 0): Frame | undefined {
    const list = framesOf(sh, anim, dir)
    if (!list?.length) return undefined
    if (this.opts.reduced) return list[0]
    return list[Math.floor((this.T + phase) * fps) % list.length]
  }

  private draw() {
    const ctx = this.ctx
    ctx.clearRect(0, 0, this.canvas.width, this.canvas.height)
    const off = this.offset('office')
    ctx.drawImage(this.art.office, off.x, off.y)
    if (this.lounge) {
      const lo = this.offset('lounge')
      ctx.drawImage(this.art.lounge, lo.x, lo.y)
    }
    const all: (Agent | Dog)[] = [...this.agents.values()]
    if (this.dog) all.push(this.dog)
    const wy = (m: Mover) => m.y + this.offset(m.room).y
    all.sort((p, q) => wy(p) - wy(q))
    for (const m of all) {
      const o = this.offset(m.room)
      const x = m.x + o.x, y = m.y + o.y
      if (!('in' in m)) {
        this.shadow(x, y, 1)
        const d = m as Dog
        const f = d.moving
          ? this.frame(this.art.dog, d.mode === 'roam' ? 'walk' : 'run', d.dir, d.mode === 'roam' ? 10 : 14)
          : this.T < d.barkUntil
            ? this.frame(this.art.dog, 'bark', 'south', 8)
            : d.rest
              ? this.frame(this.art.dog, 'lie', 'south', 3)
              : this.frame(this.art.dog, 'sit', 'south', 7)
        if (f) drawFrame(ctx, this.art.dog, f, x, y - FOOT)
        continue
      }
      const a = m as Agent
      if (a.alpha < 0.02) continue
      ctx.globalAlpha = a.alpha
      this.shadow(x, y, a.alpha)
      const sh = a.in.agent === 'codex' ? this.art.codex : this.art.claude
      const f = this.agentFrame(a, sh)
      if (f) drawFrame(ctx, sh, f, x, y - FOOT)
      ctx.globalAlpha = 1
    }
    for (const f of [...this.fx]) {
      const list = framesOf(this.art.fx, f.name, '0')
      if (!list) continue
      const fps = f.name === 'confetti' ? 15 : 12
      const i = Math.floor((this.T - f.t0) * fps)
      if (!f.loop && i >= list.length) {
        this.fx.splice(this.fx.indexOf(f), 1)
        continue
      }
      const o = this.offset(f.room)
      drawFrame(ctx, this.art.fx, list[i % list.length], f.x + o.x, f.y + o.y)
    }
    this.drawLayer()
  }

  private agentFrame(a: Agent, sh: Sheet): Frame | undefined {
    if (a.moving) return this.frame(sh, 'walk', a.dir, 9)
    if (this.T < a.cheerUntil) return this.frame(sh, 'cheer', 'south', 9)
    const still = () => framesOf(sh, 'rot', a.face)?.[0]
    switch (a.pose) {
      case 'type':
        return a.face === 'north' ? this.frame(sh, 'type', 'north', 8, a.phase) : still()
      case 'look':
        return still()
      case 'talk':
        return this.frame(sh, 'talk', a.face, 7, a.phase)
      case 'idle':
        return a.face === 'south' ? this.frame(sh, 'idle', 'south', 6, a.phase) : still()
      default:
        return this.frame(sh, a.pose, 'south', a.pose === 'sleep' ? 4 : 7, a.phase)
    }
  }

  private shadow(x: number, y: number, alpha: number) {
    const ctx = this.ctx
    ctx.fillStyle = `rgba(0,0,0,${0.28 * alpha})`
    ctx.beginPath()
    ctx.ellipse(Math.round(x), Math.round(y) - 1, 9, 3, 0, 0, Math.PI * 2)
    ctx.fill()
  }

  // ------------------------------------------------------------ HTML layer

  private el(key: string, cls: string): HTMLElement {
    let e = this.els.get(key)
    if (!e) {
      e = document.createElement('div')
      e.className = cls
      this.layer.appendChild(e)
      this.els.set(key, e)
    }
    e.dataset.seen = '1'
    return e
  }

  private at(e: HTMLElement, x: number, y: number) {
    e.style.left = (x / this.canvas.width) * 100 + '%'
    e.style.top = (y / this.canvas.height) * 100 + '%'
  }

  private pop(text: string, x: number, y: number) {
    if (this.opts.reduced) return
    const p = document.createElement('div')
    p.className = 'room-pop'
    p.textContent = text
    this.at(p, x, y)
    this.layer.appendChild(p)
    setTimeout(() => p.remove(), 1900)
  }

  private bubble(key: string, b: Bubble, x: number, y: number, alpha: number, id: string) {
    const e = this.el('b' + key, 'room-bub')
    const cls = 'room-bub ' + b.kind
    if (e.className !== cls || e.textContent !== b.text) {
      e.className = cls
      e.textContent = b.text
      delete e.dataset.w // measured again
    }
    e.style.opacity = String(alpha)
    e.onclick = () => this.opts.onSelect(id)
    this.bubbles.push({ e, x, y })
  }

  /** Puts this frame's bubbles where they don't cover each other: the
   *  front ones stay over their agents, one that would cover another goes
   *  up above it. */
  private placeBubbles() {
    const list = this.bubbles
    this.bubbles = []
    const k = this.canvas.width / (this.layer.clientWidth || this.canvas.width) // room pixels per CSS pixel
    const placed: number[][] = []
    list.sort((p, q) => q.y - p.y || p.x - q.x)
    for (const b of list) {
      if (!b.e.dataset.w) {
        b.e.dataset.w = String(b.e.offsetWidth)
        b.e.dataset.h = String(b.e.offsetHeight)
      }
      const hw = (Number(b.e.dataset.w) * k) / 2 + 1
      const hh = Number(b.e.dataset.h) * k + 1
      // inside the picture: one over an agent by a wall moves in a little
      b.x = Math.min(Math.max(b.x, hw), this.canvas.width - hw)
      let y = b.y
      for (let i = 0; i < 6; i++) {
        const hit = placed.find((r) => b.x - hw < r[2] && b.x + hw > r[0] && y - hh < r[3] && y > r[1])
        if (!hit) break
        y = hit[1]
      }
      placed.push([b.x - hw, y - hh, b.x + hw, y])
      this.at(b.e, b.x, y)
    }
  }

  private drawLayer() {
    for (const e of this.els.values()) delete e.dataset.seen
    for (const a of this.agents.values()) {
      if (a.alpha < 0.05) continue
      const o = this.offset(a.room)
      const x = a.x + o.x, y = a.y + o.y
      const head = y - FOOT - 20
      if (a.bubble && !(a.moving && a.bubble.kind === 'small')) this.bubble(a.in.id, a.bubble, x, head, a.alpha, a.in.id)
      if (a.in.owner) {
        const t = this.el('t' + a.in.id, 'room-tag')
        if (t.textContent !== a.in.owner) t.textContent = a.in.owner
        t.style.opacity = String(a.alpha)
        this.at(t, x, y + 1)
      }
      if (a.in.status === 'waiting' && !a.moving) this.at(this.el('r' + a.in.id, 'room-ring'), x, y - 1)
      if (this.selected === a.in.id) this.at(this.el('s' + a.in.id, 'room-sel'), x, y - 1)
      while (a.pops.length) this.pop(a.pops.shift()!, x, head - 2)
    }
    const d = this.dog
    if (d) {
      const o = this.offset(d.room)
      const x = d.x + o.x, y = d.y + o.y
      const t = this.el('tdog', 'room-tag home')
      t.textContent = this.opts.words.home
      this.at(t, x, y + 1)
      if (d.bubble && !(d.moving && d.bubble.kind === 'small')) this.bubble('dog', d.bubble, x, y - FOOT - 14, 1, 'home')
      if (this.selected === 'home') this.at(this.el('sdog', 'room-sel'), x, y - 1)
      while (d.pops.length) this.pop(d.pops.shift()!, x, y - FOOT - 14)
    }
    this.placeBubbles()
    for (const [k, e] of this.els) {
      if (!e.dataset.seen) {
        e.remove()
        this.els.delete(k)
      }
    }
  }

  private onClick = (ev: MouseEvent) => {
    const r = this.canvas.getBoundingClientRect()
    const x = ((ev.clientX - r.left) / r.width) * this.canvas.width
    const y = ((ev.clientY - r.top) / r.height) * this.canvas.height
    let best: string | null = null
    let bd = 20
    const near = (m: Mover, id: string) => {
      const o = this.offset(m.room)
      const d = Math.hypot(m.x + o.x - x, m.y + o.y - FOOT - y)
      if (d < bd) {
        bd = d
        best = id
      }
    }
    for (const a of this.agents.values()) if (!a.leaving) near(a, a.in.id)
    if (this.dog) near(this.dog, 'home')
    this.opts.onSelect(best)
  }
}
