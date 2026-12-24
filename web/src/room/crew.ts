// The crew: who the room draws. Each of a person's sessions in the room has
// one of their crew (Session.crew, numbered from 1; see
// internal/session/crew.go), drawn as the avatar the person picked
// (avatars.ts), and a member is someone of their own: a name, a color (its
// name tag's), a topper on its head and a thing it likes to do at leisure.
// All of it follows from the owner and the number, so every device draws
// the same one.
import { lang } from '../i18n'
import type { Session } from '../types'

export type Topper = 'flower' | 'star' | 'heart' | 'sprout' | 'bow' | 'crown' | 'bulb' | 'cherry'
export type Like = 'coffee' | 'games' | 'books' | 'naps' | 'chats' | 'dog'

export interface Crewmate {
  /** owner + number: the room's key for it */
  key: string
  n: number
  name: string
  /** its color, a hue (degrees): its name tag's dot */
  hue: number
  topper: Topper
  likes: Like
}

const NAMES: [string, string][] = [
  ['Pico', 'ピコ'],
  ['Mochi', 'モチ'],
  ['Fuku', 'フク'],
  ['Kiwi', 'キウイ'],
  ['Nori', 'ノリ'],
  ['Sora', 'ソラ'],
  ['Tofu', 'トーフ'],
  ['Momo', 'モモ'],
  ['Pip', 'ピップ'],
  ['Coco', 'ココ'],
  ['Rin', 'リン'],
  ['Mugi', 'ムギ'],
  ['Pon', 'ポン'],
  ['Yuzu', 'ユズ'],
  ['Hana', 'ハナ'],
  ['Kuri', 'クリ'],
]
/** red, orange, yellow, green, teal, blue, purple, pink */
export const HUES = [8, 28, 50, 115, 168, 205, 262, 322]
const TOPPERS: Topper[] = ['flower', 'star', 'heart', 'sprout', 'bow', 'crown', 'bulb', 'cherry']
const LIKES: Like[] = ['coffee', 'games', 'books', 'naps', 'chats', 'dog']

function seed(owner: string): number {
  let h = 2166136261
  for (let i = 0; i < owner.length; i++) h = Math.imul(h ^ owner.charCodeAt(i), 16777619)
  return (h >>> 0) % 997
}

/** Member n of owner's crew. */
export function crewmate(owner: string, n: number): Crewmate {
  const k = seed(owner) + n - 1
  const [en, ja] = NAMES[k % NAMES.length]
  const lap = Math.floor((n - 1) / NAMES.length) // more than there are names
  const name = (lang.value === 'ja' ? ja : en) + (lap ? ' ' + (lap + 1) : '')
  return {
    key: owner + ':' + n,
    n,
    name,
    hue: HUES[k % HUES.length],
    topper: TOPPERS[(k + Math.floor(k / TOPPERS.length)) % TOPPERS.length],
    likes: LIKES[(k * 5 + 1) % LIKES.length],
  }
}

/** The crew number each session is drawn with: its own, or, for one from
 *  before crews (0), the first its owner's other ones leave free. A server
 *  numbers the sessions it runs, so one of a project elsewhere may have the
 *  number of another of its owner's: the older keeps it, and the newer is
 *  drawn as the first one free. */
export function crewNumbers(list: Session[], ownerOf: (s: Session) => string): Map<string, number> {
  const out = new Map<string, number>()
  const taken = new Map<string, Set<number>>()
  const takenBy = (s: Session) => {
    let t = taken.get(ownerOf(s))
    if (!t) taken.set(ownerOf(s), (t = new Set()))
    return t
  }
  const byAge = [...list].sort((a, b) => a.createdAt - b.createdAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
  for (const s of byAge) {
    if (!s.crew || takenBy(s).has(s.crew)) continue
    out.set(s.id, s.crew)
    takenBy(s).add(s.crew)
  }
  for (const s of byAge) {
    if (out.has(s.id)) continue
    const t = takenBy(s)
    let n = 1
    while (t.has(n)) n++
    t.add(n)
    out.set(s.id, n)
  }
  return out
}

/** A member's record: the sessions it worked on (archived ones too). */
export interface CrewRecord {
  sessions: number
  since: number
  last: Session
}

/** The records of owner's crew, by number. */
export function records(list: Session[], owner: string, ownerOf: (s: Session) => string): Map<number, CrewRecord> {
  const out = new Map<number, CrewRecord>()
  for (const s of list) {
    if (!s.crew || ownerOf(s) !== owner) continue
    const r = out.get(s.crew)
    if (!r) {
      out.set(s.crew, { sessions: 1, since: s.createdAt, last: s })
      continue
    }
    r.sessions++
    r.since = Math.min(r.since, s.createdAt)
    if (s.updatedAt > r.last.updatedAt) r.last = s
  }
  return out
}

/** A member's level: 1 session for level 1, then 3, 6, 10, 15... */
export function level(sessions: number): number {
  return Math.max(1, Math.floor((Math.sqrt(8 * sessions + 1) - 1) / 2))
}
