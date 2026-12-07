// The room: one character per crew member in it (crew.ts), drawn as the
// avatar its owner picked (avatars.ts), going about
// what its session's agent does (status and activity), or, off duty, about
// what it likes; and the user's Home as a collie. The office is where they
// work, the lounge where they rest. Drawn on a canvas at the pictures' own
// size (CSS scales it up, pixelated), with the speech bubbles and name tags
// in an HTML layer over it.
import { DOORS, FOOT, ROOMS, SIZE, route, type Dir, type Pt, type RoomId, type Spot } from './world'
import { charSheet, drawFrame, drawTopper, framesOf, type Art, type Frame, type Sheet } from './sprites'
import type { Crewmate, Like } from './crew'
import type { Sfx } from './sound'
import type { Agent as AgentKind } from '../types'

export type AgentStatus = 'starting' | 'running' | 'waiting' | 'idle' | 'stopped' | 'error'

/** A crew member in the room, with the session it works on if it does. */
export interface AgentIn {
  /** the crew member's key (owner:n) */
  key: string
  /** its session; '' off duty */
  sid: string
  crew: Crewmate
  /** the character its owner picked (avatars.ts), and what it says when
   *  tapped (with the sound on) */
  avatar: string
  voice: Sfx
  agent: AgentKind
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
  /** no session of its own at the moment: it is at leisure */
  offDuty: boolean
}

/** The user's Home agent, drawn as a collie. */
export interface HomeIn {
  busy: boolean
  waiting: boolean
}

/** What the crew say, by occasion: one of each list is picked. */
export interface Lines {
  /** two at leisure, side by side: a line and its answer */
  chats: [string, string][]
  /** at what it likes best */
  likes: Record<Like, string[]>
  /** tapped: at leisure, at work, waiting for the user, done */
  tapIdle: string[]
  tapWork: string[]
  tapWaiting: string[]
  tapDone: string[]
  /** setting off to work */
  arrive: string[]
  /** its turn done */
  done: string[]
  /** another's turn done, next to it */
  cheer: string[]
  /** its turn failed */
  oops: string[]
  /** woken up */
  woken: string[]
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
  lines: Lines
}

export interface EngineOpts {
  words: Words
  /** a crew member (its key) or the collie ('home') was tapped; null: nothing */
  onSelect: (key: string | null) => void
  /** the world's size changed (pixels at scale 1) */
  onLayout: (w: number, h: number) => void
  /** a sound to play (sound.ts): pan from -1 (left) to 1, and whether it
   *  is one of my crew's */
  onSound?: (name: Sfx, pan: number, mine: boolean) => void
  reduced: boolean
}

type Pose = 'type' | 'idle' | 'wave' | 'sad' | 'sit' | 'sleep' | 'drink' | 'read' | 'think' | 'talk' | 'look'
/** the animations a pose is drawn with, the first a character has */
const POSE_ANIMS: Partial<Record<Pose, string[]>> = { sad: ['sad', 'rot'], sit: ['sit', 'idle'], think: ['think', 'idle'] }
type BubbleKind = 'small' | 'ask' | 'done' | 'err' | 'say'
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
  /** what it says, until when */
  say: Bubble | null
  sayUntil: number
  alpha: number
  leaving: boolean
  gone: boolean
  cheerUntil: number
  hopUntil: number
  /** awake (tapped) until then, whatever the hour */
  awakeUntil: number
  /** what it does at leisure, and until when */
  leisure: string
  leisureUntil: number
  /** last work pop, and the next spark off its screen */
  popAt: number
  sparkAt: number
  /** its next work sound */
  noiseAt: number
  phase: number
}
interface Dog extends Mover {
  mode: 'roam' | 'visit' | 'call' | 'come'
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
/** a bit of light off a screen at work */
interface Spark {
  room: RoomId
  x: number
  y: number
  vx: number
  vy: number
  life: number
  color: string
}

const WALK = 34
const HURRY = 54
/** A command or thinking that goes on this long (s) takes it from its desk
 *  to the rack or the whiteboard; shorter ones it does at the desk. */
const LINGER = 4
/** The sound of each activity at a desk, and about how often (seconds). */
const NOISE: Record<string, [Sfx | '', number]> = {
  edit: ['type', 1.4],
  write: ['type', 1.4],
  run: ['beep', 4],
  tool: ['beep', 5],
  agent: ['beep', 4],
  read: ['page', 4],
  web: ['page', 5],
  think: ['', 3],
}
const SLEEPY = 10 * 60_000 // a session idle this long: its crew member asleep
/** Seated, its feet sink this far into the seat; lying down, its middle is
 *  this far above where its feet were. */
const SINK = 5
const LIE = 9

/** The desks' screens in the office picture, [x, y] of a 13x9 screen, by desk. */
const SCREENS: [number, number][] = [
  [89, 48],
  [128, 48],
  [167, 48],
  [89, 120],
  [128, 120],
  [167, 120],
]
/** The server rack's lights. */
const LEDS: [number, number][] = [
  [27, 44],
  [44, 44],
  [27, 49],
  [44, 49],
  [27, 54],
  [44, 54],
]
/** What a screen shows, by activity: background, then its lines' colors. */
const SCREEN: Record<string, [string, string[]]> = {
  edit: ['#16233b', ['#7ee787', '#79c0ff', '#ffa657', '#d2a8ff']],
  run: ['#0b140d', ['#5df27a', '#5df27a', '#b6f5c3']],
  read: ['#e7ecf2', ['#8794a6', '#a9b4c4']],
  web: ['#2a64c8', ['#ffffff', '#bfe0ff', '#ffd84a']],
  think: ['#33264f', ['#c9a7ff', '#e2d2ff']],
  write: ['#1f2b35', ['#e6edf3', '#b8c4cf']],
  agent: ['#103a37', ['#5eead4', '#99f6e4']],
  tool: ['#38260f', ['#ffb86b', '#ffd9a8']],
  waiting: ['#5a3b00', ['#ffcc4d']],
  error: ['#5a1620', ['#ff7b86']],
}

const rnd = <T>(a: T[]): T => a[Math.floor(Math.random() * a.length)]
const ease = (k: number) => k * k * (3 - 2 * k)

/** The light at an hour of the day (0-24): the color the room is
 *  multiplied by, and how much screens and the arcade glow. */
function lightAt(h: number): { tint: number[]; glow: number } {
  const keys: [number, number[], number][] = [
    [0, [92, 104, 170], 1],
    [5, [92, 104, 170], 1],
    [6.5, [236, 214, 240], 0.25],
    [8, [255, 255, 255], 0],
    [16, [255, 255, 255], 0],
    [17.5, [255, 214, 168], 0.2],
    [19, [150, 130, 190], 0.7],
    [20.5, [92, 104, 170], 1],
    [24, [92, 104, 170], 1],
  ]
  let i = 0
  while (i < keys.length - 2 && h >= keys[i + 1][0]) i++
  const [h0, c0, g0] = keys[i], [h1, c1, g1] = keys[i + 1]
  const k = ease(Math.min(1, Math.max(0, (h - h0) / (h1 - h0))))
  return { tint: c0.map((v, j) => v + (c1[j] - v) * k), glow: g0 + (g1 - g0) * k }
}

export class RoomEngine {
  private ctx: CanvasRenderingContext2D
  private agents = new Map<string, Agent>()
  private dog: Dog | null = null
  private home: HomeIn | null = null
  private claims = new Map<string, string>()
  /** desk index → the agent whose desk it is */
  private desks = new Map<number, string>()
  private fx: Fx[] = []
  private sparks: Spark[] = []
  /** z's over those asleep */
  private zs: Spark[] = []
  private els = new Map<string, HTMLElement>()
  /** this frame's bubbles, placed once all are known (placeBubbles) */
  private bubbles: { e: HTMLElement; x: number; y: number }[] = []
  private T = 0
  private raf = 0
  private last = 0
  private first = true
  private light = lightAt(12)
  private lightT = -1
  horizontal = true
  private width = 0
  selected: string | null = null
  /** the hour of the day, for tests and screenshots; null: the clock's */
  hour: number | null = null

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

  /** The crew in the room now (and the Home), from the page. */
  update(list: AgentIn[], home: HomeIn | null) {
    const seen = new Set<string>()
    for (const inp of list) {
      seen.add(inp.key)
      const a = this.agents.get(inp.key)
      if (!a) this.arrive(inp)
      else this.change(a, inp)
    }
    for (const a of this.agents.values()) {
      if (!seen.has(a.in.key) && !a.leaving) this.leave(a)
    }
    this.setHome(home)
    for (const a of this.agents.values()) this.plan(a)
    this.first = false
  }

  /** Something to cheer about for a crew member (a new level, say): it
   *  says so, with a sparkle. */
  announce(key: string, text: string) {
    const a = this.agents.get(key)
    if (!a || a.leaving) return
    a.cheerUntil = this.T + 2.4
    this.talk(a, text, 4)
    this.sound('level', a)
    if (!this.opts.reduced) this.fx.push({ name: 'sparkle', room: a.room, x: a.x, y: a.y - FOOT, t0: this.T, loop: false })
  }

  /** The stage's width in CSS pixels: wide enough, the rooms go side by side. */
  setWidth(w: number) {
    if (Math.abs(w - this.width) < 1) return
    this.width = w
    for (const e of this.els.values()) delete e.dataset.w // their sizes follow the stage's
    this.layout()
  }

  select(key: string | null) {
    this.selected = key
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
    if (room === 'office') return { x: 0, y: 0 }
    return this.horizontal ? { x: SIZE, y: 0 } : { x: 0, y: SIZE }
  }

  private layout() {
    const horizontal = this.width === 0 || this.width >= 600
    this.horizontal = horizontal
    const w = horizontal ? 2 * SIZE : SIZE
    const h = horizontal ? SIZE : 2 * SIZE
    if (this.canvas.width !== w || this.canvas.height !== h) {
      this.canvas.width = w
      this.canvas.height = h
      this.ctx.imageSmoothingEnabled = false
    }
    this.opts.onLayout(w, h)
  }

  private place(m: Mover, room: RoomId, p: Pt) {
    m.room = room
    m.x = p.x
    m.y = p.y
    m.path = []
    m.moving = false
  }

  private hourNow(): number {
    if (this.hour !== null) return this.hour
    const d = new Date()
    return d.getHours() + d.getMinutes() / 60
  }

  /** Late at night: those at leisure sleep. */
  private night(): boolean {
    const h = this.hourNow()
    return h >= 23 || h < 6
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
      say: null,
      sayUntil: 0,
      alpha: this.first ? 1 : 0,
      leaving: false,
      gone: false,
      cheerUntil: 0,
      hopUntil: 0,
      awakeUntil: -1,
      leisure: '',
      leisureUntil: 0,
      popAt: 0,
      sparkAt: 0,
      noiseAt: 0,
      phase: Math.random() * 10,
    }
    this.agents.set(inp.key, a)
    if (this.first) {
      // Already here when the room opened: at its place, no walking in.
      this.plan(a)
      if (a.goal) this.place(a, a.goal.room, a.goal)
    } else {
      if (!this.opts.reduced) this.fx.push({ name: 'sparkle', room: 'office', x: DOORS.outside.in.x, y: DOORS.outside.in.y - FOOT, t0: this.T, loop: false })
      if (!inp.offDuty) this.talk(a, rnd(this.opts.words.lines.arrive))
      this.sound('door', a)
    }
  }

  private change(a: Agent, inp: AgentIn) {
    const was = a.in
    a.in = inp
    const lines = this.opts.words.lines
    if (was.offDuty && !inp.offDuty) {
      // called to work: up and off to its desk
      a.hopUntil = this.T + 0.5
      a.leisureUntil = 0
      a.awakeUntil = this.T + 5
      this.talk(a, rnd(lines.arrive))
    }
    if (inp.activity !== was.activity || inp.label !== was.label || inp.status !== was.status) {
      a.actSince = this.T
      if (inp.status === 'running' && inp.activity && this.T - a.popAt > 1.2 && !this.opts.reduced) {
        a.popAt = this.T
        a.pops.push(ICONS[inp.activity] || '⌨️')
      }
    }
    const turnEnded = (was.status === 'running' || was.status === 'waiting' || was.status === 'starting') && (inp.status === 'idle' || inp.status === 'stopped')
    if (turnEnded && inp.unread && !inp.failed) this.celebrate(a)
    if (inp.status === 'waiting' && was.status !== 'waiting') {
      if (!inp.owner) this.dogVisit(a.in.key)
      this.sound('ask', a)
    }
    if ((inp.status === 'error' || inp.failed === 'error') && was.status !== 'error' && was.failed !== 'error') {
      a.pops.push('💥')
      this.talk(a, rnd(lines.oops))
      this.sound('oops', a)
    }
    if (inp.commentAt && was.commentAt && inp.commentAt > was.commentAt) {
      a.pops.push('💬')
      this.sound('pop', a)
    }
    if (inp.status !== was.status) a.leisureUntil = 0
  }

  private leave(a: Agent) {
    a.leaving = true
    this.sound('door', a)
    this.release(a)
    if (a.desk >= 0 && this.desks.get(a.desk) === a.in.key) this.desks.delete(a.desk)
    a.desk = -1
    a.goal = null
  }

  private celebrate(a: Agent) {
    const lines = this.opts.words.lines
    a.cheerUntil = this.T + 2.4
    a.hopUntil = this.T + 0.5
    if (!this.opts.reduced) this.fx.push({ name: 'confetti', room: a.room, x: a.x, y: a.y - FOOT - 10, t0: this.T, loop: false })
    a.pops.push('🎉')
    this.talk(a, rnd(lines.done))
    this.sound('done', a)
    let said = false
    for (const b of this.agents.values()) {
      if (b === a || b.leaving || !this.atLeisure(b) || b.room !== a.room || b.pose === 'sleep') continue
      if (Math.random() < 0.7) {
        const delay = 0.6 + Math.random() * 1.2
        const say = !said
        said = true
        setTimeout(() => {
          b.cheerUntil = this.T + 1.6
          if (say) this.talk(b, rnd(lines.cheer))
          else b.pops.push(rnd(['👏', '✨', '🎉']))
        }, delay * 1000)
      }
    }
    if (!a.in.owner) this.dogVisit(a.in.key)
  }

  /** Plays a sound where m is. */
  private sound(name: Sfx, m: Mover) {
    if (!this.opts.onSound || this.first) return
    const o = this.offset(m.room)
    const pan = ((m.x + o.x) / this.canvas.width) * 2 - 1
    this.opts.onSound(name, pan, !('in' in m) || !(m as Agent).in.owner)
  }

  /** a says text for a few seconds. */
  private talk(a: Agent, text: string | undefined, secs = 2.8) {
    if (!text) return
    a.say = { kind: 'say', text }
    a.sayUntil = this.T + secs
  }

  private atLeisure(a: Agent): boolean {
    return a.in.offDuty || ((a.in.status === 'idle' || a.in.status === 'stopped') && !a.in.tasks)
  }

  private release(a: Agent) {
    if (a.claim && this.claims.get(a.claim) === a.in.key) this.claims.delete(a.claim)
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
    this.claims.set(key(i), a.in.key)
    a.claim = key(i)
    return spots[i]
  }

  /** a's own desk; one that is free, or one whose agent is at leisure, if it has none. */
  private deskOf(a: Agent): Spot | null {
    const desks = ROOMS.office.spots.desk
    if (a.desk < 0 || this.desks.get(a.desk) !== a.in.key) {
      a.desk = -1
      const atWork = (key: string) => {
        const b = this.agents.get(key)
        return !!b && !b.leaving && !this.atLeisure(b)
      }
      let i = desks.findIndex((_, i) => !this.desks.has(i))
      if (i < 0) i = desks.findIndex((_, i) => !atWork(this.desks.get(i)!))
      if (i < 0) return null
      const was = this.agents.get(this.desks.get(i) || '')
      if (was) was.desk = -1
      this.desks.set(i, a.in.key)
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
    const hold = inp.status === 'running' && !inp.offDuty && !!a.goal && a.goal.room === 'office' && this.T - a.goalAt < 6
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
    if (a.desk >= 0 && this.atLeisure(a)) {
      // off work: its desk is free for another
      if (this.desks.get(a.desk) === inp.key) this.desks.delete(a.desk)
      a.desk = -1
    }
    const failedError = inp.status === 'error' || (inp.failed === 'error' && inp.status !== 'running' && inp.status !== 'starting')
    if (inp.offDuty) {
      ;({ room, spot, pose } = this.leisure(a))
    } else if (inp.status === 'waiting') {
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
          bubble = { kind: 'small', text: (ICONS[inp.activity || ''] || '⌨️') + label }
        }
      }
    } else if (inp.tasks > 0) {
      spot = this.pick(a, 'office', 'rack')
      if (!spot) desk()
      pose = 'look'
      bubble = { kind: 'small', text: '⏳ ' + w.background(inp.tasks) }
    } else {
      // At leisure: in the lounge, at what it likes.
      ;({ room, spot, pose } = this.leisure(a))
      if (inp.failed === 'limit') {
        pose = 'sleep'
        bubble = { kind: 'small', text: '⏳ ' + w.limit }
      } else if (inp.unread && !inp.owner) {
        bubble = { kind: 'done', text: '✅ ' + w.done }
      } else if (Date.now() - inp.updatedAt > SLEEPY && (pose === 'sit' || pose === 'idle') && this.T > a.awakeUntil) {
        pose = 'sleep'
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

  /** What a does at leisure: what it likes most of the time, else something
   *  else; late at night, it sleeps. */
  private leisure(a: Agent): { room: RoomId; spot: Spot | null; pose: Pose } {
    const night = this.night() && this.T > a.awakeUntil
    const posed = (room: RoomId, list: string): Pose => (night && !list.startsWith('pair') ? 'sleep' : this.leisurePose(a, room, list))
    const held = a.claim.split(':')
    if (this.T < a.leisureUntil && a.leisure && held[1]) {
      const room = held[0] as RoomId
      const spot = held[1].startsWith('pair') ? ROOMS[room].pairs[Number(held[1][4])][Number(held[1][5])] : this.pick(a, room, held[1])
      if (spot) return { room, spot, pose: posed(room, held[1]) }
    }
    if (a.leisure === 'dog' && this.T < a.leisureUntil && this.dog) {
      return { room: this.dog.room, spot: this.byDog(), pose: 'idle' }
    }
    a.leisureUntil = this.T + (a.in.offDuty ? 25 + Math.random() * 40 : 18 + Math.random() * 30)
    const likes = a.in.crew.likes
    const options: [RoomId, string, number][] = night
      ? [
          ['lounge', 'couch', 3],
          ['lounge', 'beanbag', 3],
          ['office', 'couch', 2],
          ['lounge', 'floor', 1],
        ]
      : [
          ['lounge', 'couch', likes === 'naps' ? 4 : 2],
          ['lounge', 'beanbag', likes === 'naps' ? 4 : 1],
          ['lounge', 'coffee', likes === 'coffee' ? 6 : 1],
          ['lounge', 'arcade', likes === 'games' ? 6 : 1],
          ['lounge', 'shelf', likes === 'books' ? 6 : 1],
          ['lounge', 'pair', likes === 'chats' ? 6 : 2],
          ['lounge', 'floor', 1],
          ['office', 'couch', 0.5],
          ['office', 'pair', 0.5],
          ['lounge', 'dog', this.dog ? (likes === 'dog' ? 6 : 0.5) : 0],
        ]
    const total = options.reduce((n, o) => n + o[2], 0)
    for (let tries = 0; tries < 6; tries++) {
      let r = Math.random() * total
      const [room, list] = options.find((o) => (r -= o[2]) < 0) ?? options[0]
      if (list === 'dog') {
        this.release(a)
        a.leisure = 'dog'
        return { room: this.dog!.room, spot: this.byDog(), pose: 'idle' }
      }
      const spot = list === 'pair' ? this.pickPair(a, room) : this.pick(a, room, list)
      if (spot) {
        a.leisure = list
        return { room, spot, pose: posed(room, a.claim.split(':')[1]) }
      }
    }
    a.leisure = 'floor'
    return { room: 'lounge', spot: this.pick(a, 'lounge', 'floor'), pose: night ? 'sleep' : 'idle' }
  }

  /** A spot by the dog, facing it. */
  private byDog(): Spot {
    const d = this.dog!
    const left = d.x > 128
    return { x: Math.max(24, Math.min(232, d.x + (left ? -20 : 20))), y: Math.max(100, Math.min(236, d.y)), face: left ? 'east' : 'west' }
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
    this.claims.set(a.claim, a.in.key)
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

  /** Tapped: it hops, and says something. */
  private react(a: Agent) {
    const lines = this.opts.words.lines
    a.hopUntil = this.T + 0.5
    a.pops.push('💖')
    this.sound(a.in.voice, a)
    const inp = a.in
    if (a.pose === 'sleep' && !inp.failed) {
      a.awakeUntil = this.T + 20
      a.leisureUntil = 0
      this.talk(a, rnd(lines.woken))
      this.plan(a)
      return
    }
    const list = inp.offDuty
      ? lines.tapIdle
      : inp.status === 'waiting'
        ? lines.tapWaiting
        : inp.status === 'running' || inp.status === 'starting' || inp.tasks
          ? lines.tapWork
          : inp.status === 'error' || inp.failed
            ? lines.oops
            : inp.unread
              ? lines.tapDone
              : lines.tapIdle
    this.talk(a, rnd(list))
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

  private dogVisit(key: string) {
    const d = this.dog
    if (!d || d.mode === 'call') return
    d.mode = 'visit'
    d.target = key
    d.rest = false
    d.wait = 0
    d.path = []
  }

  /** The dog comes to where the user tapped. */
  private dogCome(room: RoomId, p: Pt) {
    const d = this.dog
    if (!d || d.mode === 'call') return
    d.mode = 'come'
    d.rest = false
    d.wait = 0
    this.walk(d, room, p)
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
    } else if (d.mode === 'come') {
      if (!d.path.length) {
        d.wait += dt
        if (d.wait > 0.2 && d.barkUntil < this.T - 3) {
          d.barkUntil = this.T + 1.2
          d.pops.push('💕')
        }
        if (d.wait > 7) {
          d.mode = 'roam'
          d.wait = 3
        }
      }
    } else if (d.mode === 'roam' && !d.path.length) {
      d.wait -= dt
      if (d.wait <= 0) {
        const busy = this.home?.busy
        const mine = [...this.agents.values()].filter((a) => !a.in.owner && !a.leaving && a.in.status === 'running' && !a.in.offDuty)
        // those who like it best
        const fans = [...this.agents.values()].filter((a) => !a.leaving && a.in.crew.likes === 'dog' && this.atLeisure(a) && a.pose !== 'sleep')
        if (busy && mine.length && Math.random() < 0.6) {
          this.dogVisit(rnd(mine).in.key)
        } else if (fans.length && Math.random() < 0.3) {
          this.dogVisit(rnd(fans).in.key)
        } else if ((!busy && Math.random() < 0.35) || this.night()) {
          d.rest = true // lies down a while
          d.wait = 8 + Math.random() * 10
        } else {
          d.rest = false
          const room: RoomId = Math.random() < 0.5 ? 'lounge' : 'office'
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
      if (!a.leaving && !a.path.length && this.T > a.leisureUntil && a.leisureUntil > 0 && this.atLeisure(a)) {
        // Done with that: something else to do (unread ones stay put to be seen).
        if (a.in.unread && !a.in.owner && !a.in.offDuty) a.leisureUntil = this.T + 20
        else this.plan(a)
      }
      if (!a.path.length && (a.pose === 'talk' || a.pose === 'idle') && a.claim.includes(':pair')) {
        a.pose = this.leisurePose(a, a.room, a.claim.split(':')[1])
      }
      if (a.in.status === 'running' && !a.in.offDuty && !a.leaving && this.T >= a.replanAt) {
        // what it does goes on: off to the rack, say, or back once the hold is over
        a.replanAt = this.T + 1
        this.plan(a)
      }
      if (a.say && this.T > a.sayUntil) a.say = null
      this.move(a, dt, a.in.status === 'waiting' && !a.in.offDuty ? HURRY : WALK)
      if (a.leaving && !a.path.length && a.alpha < 0.03) a.gone = true
      if (!this.opts.reduced && this.working(a) && this.T > a.sparkAt) {
        // bits of light off its screen
        a.sparkAt = this.T + 0.25 + Math.random() * 0.5
        const [sx, sy] = SCREENS[a.desk]
        const colors = (SCREEN[a.in.activity || ''] ?? SCREEN.edit)[1]
        this.sparks.push({ room: 'office', x: sx + 2 + Math.random() * 9, y: sy + 1, vx: (Math.random() - 0.5) * 6, vy: -10 - Math.random() * 8, life: 0.9 + Math.random() * 0.6, color: rnd(colors) })
      }
      if (this.opts.onSound && this.working(a) && this.T > a.noiseAt) {
        // the sound of what it does: keys, beeps, pages
        const [name, every] = NOISE[a.in.activity || ''] ?? NOISE.edit
        a.noiseAt = this.T + every * (0.6 + Math.random() * 0.8)
        if (name) this.sound(name, a)
      }
    }
    for (const [key, a] of this.agents) {
      if (a.gone) {
        this.release(a)
        this.agents.delete(key)
        if (this.selected === key) this.opts.onSelect(null)
      }
    }
    for (const s of this.sparks) {
      s.x += s.vx * dt
      s.y += s.vy * dt
      s.life -= dt
    }
    this.sparks = this.sparks.filter((s) => s.life > 0)
    for (const z of this.zs) {
      z.x += z.vx * dt + Math.sin(z.life * 4) * 0.15
      z.y += z.vy * dt
      z.life -= dt
    }
    this.zs = this.zs.filter((z) => z.life > 0)
    if (!this.opts.reduced) {
      for (const a of this.agents.values()) {
        if (a.pose !== 'sleep' || a.moving || a.leaving || this.T < a.sparkAt) continue
        a.sparkAt = this.T + 1.4 + Math.random()
        const head = a.phase % 2 < 1 ? -11 : 7 // which way it lies
        this.zs.push({ room: a.room, x: a.x + head, y: a.y - LIE - 10, vx: 3, vy: -7, life: 2.2, color: '#eef3ff' })
      }
    }
    this.dogTick(dt)
    if (Math.random() < dt * 0.22) this.chat()
    // smoke over agents that ended in an error
    for (const a of this.agents.values()) {
      const err = a.pose === 'sad' && !a.moving && !this.opts.reduced
      const has = this.fx.some((f) => f.owner === a.in.key)
      if (err && !has) this.fx.push({ name: 'smoke', room: a.room, x: a.x + 10, y: a.y - FOOT - 18, t0: this.T, loop: true, owner: a.in.key })
      if (!err && has) this.fx = this.fx.filter((f) => f.owner !== a.in.key)
    }
  }

  /** Whether a sits at its desk at work: its screen is on. */
  private working(a: Agent): boolean {
    if (a.desk < 0 || a.moving || a.leaving || a.in.offDuty || this.desks.get(a.desk) !== a.in.key) return false
    const d = ROOMS.office.spots.desk[a.desk]
    if (a.room !== 'office' || Math.abs(a.x - d.x) > 1 || Math.abs(a.y - d.y) > 1) return false
    return a.in.status === 'running' || a.in.status === 'starting'
  }

  /** Those at leisure say something now and then: two side by side to each
   *  other, or one at what it likes. */
  private chat() {
    const lines = this.opts.words.lines
    const idle = [...this.agents.values()].filter((a) => !a.moving && !a.leaving && this.atLeisure(a) && a.pose !== 'sleep' && !a.say)
    for (const p of idle) {
      for (const q of idle) {
        if (p !== q && p.room === q.room && Math.hypot(p.x - q.x, p.y - q.y) < 50 && Math.random() < 0.6) {
          const [l1, l2] = rnd(lines.chats)
          this.talk(p, l1)
          setTimeout(() => this.talk(q, l2), 1400)
          return
        }
      }
    }
    const fav: Record<string, Like> = { coffee: 'coffee', arcade: 'games', shelf: 'books', couch: 'naps', beanbag: 'naps', dog: 'dog' }
    const happy = idle.filter((a) => fav[a.leisure] === a.in.crew.likes)
    if (happy.length) {
      const a = rnd(happy)
      this.talk(a, rnd(lines.likes[a.in.crew.likes]))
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
    if (this.T - this.lightT > 1 || this.lightT < 0) {
      this.light = lightAt(this.hourNow())
      this.lightT = this.T
    }
    ctx.globalCompositeOperation = 'source-over'
    ctx.clearRect(0, 0, this.canvas.width, this.canvas.height)
    const off = this.offset('office')
    ctx.drawImage(this.art.office, off.x, off.y)
    const lo = this.offset('lounge')
    ctx.drawImage(this.art.lounge, lo.x, lo.y)
    // the light of the hour: the rooms take all of it, the crew some
    const tint = this.light.tint
    const dim = tint.some((v) => v < 254)
    const part = tint.map((v) => 255 - (255 - v) * 0.45)
    if (dim) this.multiply(tint.map((v, i) => Math.min(255, (v / part[i]) * 255)))
    this.drawScreens()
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
      const sh = charSheet(this.art, a.in.avatar)
      const f = this.agentFrame(a, sh)
      const hop = this.T < a.hopUntil && !this.opts.reduced ? Math.round(Math.sin(((a.hopUntil - this.T) / 0.5) * Math.PI) * 5) : 0
      const still = !a.moving && this.T >= a.cheerUntil && !hop
      if (f && still && a.pose === 'sleep') {
        // lying down on its side
        ctx.save()
        ctx.translate(Math.round(x), Math.round(y - LIE))
        ctx.rotate(a.phase % 2 < 1 ? -Math.PI / 2 : Math.PI / 2)
        drawFrame(ctx, sh, f, 0, 0)
        drawTopper(ctx, sh, f, a.in.crew.topper, 0, 0)
        ctx.restore()
      } else if (f && still && a.pose === 'sit') {
        // sunk in its seat
        drawFrame(ctx, sh, f, x, y - FOOT + SINK, SINK)
        drawTopper(ctx, sh, f, a.in.crew.topper, x, y - FOOT + SINK)
      } else if (f) {
        this.shadow(x, y, a.alpha)
        drawFrame(ctx, sh, f, x, y - FOOT - hop)
        drawTopper(ctx, sh, f, a.in.crew.topper, x, y - FOOT - hop)
      }
      if (a.in.activity === 'agent' && a.in.status === 'running' && !a.in.offDuty) this.drones(a, x, y - FOOT - hop)
      ctx.globalAlpha = 1
    }
    if (dim) this.multiply(part)
    this.glow()
    for (const s of this.sparks) {
      const o = this.offset(s.room)
      ctx.globalAlpha = Math.min(1, s.life * 1.5)
      ctx.fillStyle = s.color
      ctx.fillRect(Math.round(s.x + o.x), Math.round(s.y + o.y), 1, 1)
    }
    for (const z of this.zs) {
      const o = this.offset(z.room)
      ctx.globalAlpha = Math.min(1, z.life)
      const zx = Math.round(z.x + o.x), zy = Math.round(z.y + o.y)
      ctx.fillStyle = '#2b1d2f'
      ctx.fillRect(zx - 1, zy - 1, 6, 6)
      ctx.fillStyle = z.color
      ctx.fillRect(zx, zy, 4, 1)
      ctx.fillRect(zx + 2, zy + 1, 1, 1)
      ctx.fillRect(zx + 1, zy + 2, 1, 1)
      ctx.fillRect(zx, zy + 3, 4, 1)
    }
    ctx.globalAlpha = 1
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

  private multiply(c: number[]) {
    const ctx = this.ctx
    ctx.globalCompositeOperation = 'multiply'
    ctx.fillStyle = `rgb(${c.map((v) => Math.round(v)).join(',')})`
    ctx.fillRect(0, 0, this.canvas.width, this.canvas.height)
    ctx.globalCompositeOperation = 'source-over'
  }

  /** The screens of the desks at work, and the rack's lights when commands run. */
  private drawScreens() {
    const ctx = this.ctx
    const o = this.offset('office')
    let running = false
    for (const a of this.agents.values()) {
      if ((a.in.activity === 'run' && a.in.status === 'running') || (a.in.tasks > 0 && !a.in.offDuty)) running = true
      if (!this.working(a)) continue
      const [sx, sy] = SCREENS[a.desk]
      const [bg, colors] = SCREEN[a.in.activity || ''] ?? SCREEN.edit
      const x = sx + o.x, y = sy + o.y
      ctx.fillStyle = bg
      ctx.fillRect(x + 1, y + 1, 11, 7)
      const scroll = this.opts.reduced ? 0 : Math.floor((this.T + a.phase) * (a.in.activity === 'read' ? 1.5 : 4))
      for (let r = 0; r < 3; r++) {
        const n = scroll + r + a.desk * 7
        const len = 3 + ((n * 7919) % 7)
        const indent = (n * 31) % 3
        ctx.fillStyle = colors[n % colors.length]
        ctx.fillRect(x + 2 + indent, y + 2 + r * 2, Math.min(len, 9 - indent), 1)
      }
      if (Math.floor(this.T * 2) % 2 === 0) {
        ctx.fillStyle = colors[0]
        ctx.fillRect(x + 10, y + 6, 1, 1)
      }
    }
    if (running) {
      LEDS.forEach(([lx, ly], i) => {
        const on = this.opts.reduced || Math.sin(this.T * (5 + i * 1.7) + i) > -0.2
        ctx.fillStyle = on ? (i % 2 ? '#7dff8a' : '#ffcc4d') : '#2c3a2e'
        ctx.fillRect(lx + o.x, ly + o.y, 2, 1)
      })
    }
  }

  /** At night, the screens at work and the arcade light up around them. */
  private glow() {
    const g = this.light.glow
    if (g < 0.05) return
    const ctx = this.ctx
    ctx.globalCompositeOperation = 'lighter'
    const spot = (x: number, y: number, r: number, color: string, k: number) => {
      const grad = ctx.createRadialGradient(x, y, 1, x, y, r)
      grad.addColorStop(0, color.replace('A', String(0.32 * k)))
      grad.addColorStop(1, color.replace('A', '0'))
      ctx.fillStyle = grad
      ctx.fillRect(x - r, y - r, 2 * r, 2 * r)
    }
    const o = this.offset('office')
    for (const a of this.agents.values()) {
      if (!this.working(a)) continue
      const [sx, sy] = SCREENS[a.desk]
      spot(sx + 6 + o.x, sy + 8 + o.y, 26, 'rgba(120,190,255,A)', g)
    }
    const lo = this.offset('lounge')
    spot(38 + lo.x, 44 + lo.y, 30, 'rgba(255,120,220,A)', g * 0.8)
    spot(214 + lo.x, 52 + lo.y, 22, 'rgba(255,190,120,A)', g * 0.6)
    ctx.globalCompositeOperation = 'source-over'
  }

  /** Sub-agents: little drones round their crew member. */
  private drones(a: Agent, x: number, y: number) {
    const ctx = this.ctx
    const T = this.opts.reduced ? 0 : this.T
    for (let i = 0; i < 2; i++) {
      const t = T * 1.6 + i * Math.PI + a.phase
      const dx = Math.round(x + Math.cos(t) * 17)
      const dy = Math.round(y - 14 + Math.sin(t) * 4 + Math.sin(T * 5 + i) * 1.5)
      // outline, body, eye in its crew member's color, rotors
      ctx.fillStyle = '#2b1d2f'
      ctx.fillRect(dx - 4, dy - 2, 8, 6)
      ctx.fillRect(dx - 1, dy - 4, 2, 2)
      ctx.fillStyle = '#eef3f8'
      ctx.fillRect(dx - 3, dy - 1, 6, 4)
      ctx.fillStyle = '#b9c6d4'
      ctx.fillRect(dx - 3, dy + 2, 6, 1)
      ctx.fillStyle = Math.floor(T * 3 + i) % 4 ? `hsl(${a.in.crew.hue} 85% 55%)` : '#2b1d2f'
      ctx.fillRect(dx - 2, dy, 4, 1)
      const spin = Math.floor(T * 16) % 2
      ctx.fillStyle = '#5d6b7a'
      ctx.fillRect(dx - 4 + spin, dy - 5, 3, 1)
      ctx.fillRect(dx + 1 + spin, dy - 5, 3, 1)
    }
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
        // a character without the pose's animation does the nearest it has
        for (const anim of POSE_ANIMS[a.pose] ?? [a.pose]) {
          const f = this.frame(sh, anim, 'south', a.pose === 'sleep' ? 4 : 7, a.phase)
          if (f) return f
        }
        return framesOf(sh, 'rot', 'south')?.[0]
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
      const head = y - FOOT - 22
      const b = a.say ?? a.bubble
      if (b && !(a.moving && b.kind === 'small')) this.bubble(a.in.key, b, x, head, a.alpha, a.in.key)
      const t = this.el('t' + a.in.key, 'room-tag' + (a.in.offDuty ? ' off' : ''))
      const name = a.in.owner ? a.in.crew.name + ' · ' + a.in.owner : a.in.crew.name
      if (t.textContent !== name) t.textContent = name
      t.className = 'room-tag' + (a.in.offDuty ? ' off' : '')
      t.style.setProperty('--hue', String(a.in.crew.hue))
      t.style.opacity = String(a.alpha)
      this.at(t, x, y + 1)
      if (a.in.status === 'waiting' && !a.in.offDuty && !a.moving) this.at(this.el('r' + a.in.key, 'room-ring'), x, y - 1)
      if (this.selected === a.in.key) this.at(this.el('s' + a.in.key, 'room-sel'), x, y - 1)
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
    for (const a of this.agents.values()) if (!a.leaving) near(a, a.in.key)
    if (this.dog) near(this.dog, 'home')
    if (best === 'home' && this.dog) {
      this.dog.barkUntil = this.T + 1.2
      this.dog.pops.push('💕')
      this.sound('woof', this.dog)
    } else if (best) {
      this.react(this.agents.get(best)!)
    } else {
      // the floor: the dog comes over
      const room: RoomId = this.horizontal ? (x < SIZE ? 'office' : 'lounge') : y < SIZE ? 'office' : 'lounge'
      const o = this.offset(room)
      const p = { x: Math.round(x - o.x), y: Math.round(y - o.y + 6) }
      const inside = (b: number[]) => p.x > b[0] - 4 && p.x < b[2] + 4 && p.y > b[1] - 2 && p.y < b[3] + 4
      if (p.x > 16 && p.x < 240 && p.y > 96 && p.y < 244 && !ROOMS[room].block.some(inside)) this.dogCome(room, p)
    }
    this.opts.onSelect(best)
  }
}

/** What an activity pops up as, and its bubble's icon. */
const ICONS: Record<string, string> = { edit: '✏️', run: '▶️', read: '📖', web: '🌐', think: '💭', write: '💬', agent: '👥', tool: '🔧' }
