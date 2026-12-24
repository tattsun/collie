// The room's two rooms (pictures made with PixelLab, art/office.png and
// art/lounge.png), each in its own 256x256 pixel coordinates: the
// furniture an agent's feet can't go through, and the spots agents go to.
// The office's east door opens into the lounge's west door: side by side
// they make one floor.

export type Dir = 'south' | 'east' | 'north' | 'west'
export type RoomId = 'office' | 'lounge'
export interface Pt {
  x: number
  y: number
}
export interface Spot extends Pt {
  face: Dir
}
export interface RoomDef {
  /** furniture: [x0, y0, x1, y1] */
  block: number[][]
  /** open floor to go round furniture by */
  hubs: Pt[]
  spots: Record<string, Spot[]>
  /** pairs of spots facing each other, for two agents to chat */
  pairs: [Spot, Spot][]
}

export const SIZE = 256
/** A sprite's middle is this far above its feet. */
export const FOOT = 17

const s = (x: number, y: number, face: Dir = 'south'): Spot => ({ x, y, face })
// Spots are at least a robot's width (about 26 px) apart, so two agents
// never stand in one another.

export const ROOMS: Record<RoomId, RoomDef> = {
  office: {
    block: [
      [20, 20, 54, 88], // server rack
      [74, 38, 196, 88], // back desks
      [204, 34, 240, 86], // plant
      [74, 108, 196, 152], // middle desks
      [14, 106, 52, 176], // couch
      [180, 182, 234, 240], // whiteboard
    ],
    hubs: [
      { x: 60, y: 186 },
      { x: 128, y: 190 },
      { x: 206, y: 170 },
      { x: 60, y: 98 },
      { x: 206, y: 98 },
    ],
    spots: {
      desk: [s(95, 96, 'north'), s(134, 96, 'north'), s(173, 96, 'north'), s(95, 168, 'north'), s(134, 168, 'north'), s(173, 168, 'north')],
      rack: [s(34, 98, 'north'), s(64, 102, 'north')],
      board: [s(172, 212), s(162, 238)],
      couch: [s(33, 130), s(33, 158)],
      front: [s(84, 216), s(56, 226), s(112, 226), s(30, 232)],
      floor: [s(110, 196), s(146, 196), s(214, 100)],
      door: [s(128, 226, 'north')],
    },
    pairs: [
      [s(36, 194, 'east'), s(68, 194, 'west')],
      [s(204, 124, 'east'), s(232, 124, 'west')],
    ],
  },
  lounge: {
    block: [
      [18, 20, 58, 92], // arcade
      [84, 40, 174, 92], // couch
      [188, 36, 242, 88], // coffee
      [206, 96, 240, 150], // plant
      [104, 112, 154, 142], // table
      [190, 156, 242, 242], // bookshelf
      [14, 200, 92, 242], // bean bags
    ],
    hubs: [
      { x: 70, y: 150 },
      { x: 128, y: 182 },
      { x: 180, y: 106 },
      { x: 70, y: 106 },
    ],
    spots: {
      couch: [s(106, 86), s(129, 86), s(152, 86)],
      arcade: [s(38, 106, 'north')],
      coffee: [s(176, 102), s(204, 104)],
      beanbag: [s(36, 224), s(72, 226)],
      shelf: [s(176, 198), s(176, 226)],
      floor: [s(60, 140), s(58, 190), s(120, 204), s(150, 226), s(86, 186)],
    },
    pairs: [
      [s(90, 128, 'east'), s(166, 128, 'west')],
      [s(110, 168, 'east'), s(142, 168, 'west')],
    ],
  },
}

/** Where the doors are: the office's south door to the outside, and the
 *  door between the rooms (in: just inside, out: in the doorway). */
export const DOORS = {
  outside: { in: { x: 128, y: 226 }, out: { x: 128, y: 252 } },
  officeEast: { in: { x: 226, y: 164 }, out: { x: 254, y: 164 } },
  loungeWest: { in: { x: 30, y: 164 }, out: { x: 2, y: 164 } },
}

const inside = (b: number[], p: Pt) => p.x > b[0] && p.x < b[2] && p.y > b[1] && p.y < b[3]

/** Whether the straight way from p to q stays off the furniture (the
 *  pieces p and q are on, a seat say, aside). */
function clear(room: RoomDef, p: Pt, q: Pt, skip: number[][]): boolean {
  const minx = Math.min(p.x, q.x), maxx = Math.max(p.x, q.x), miny = Math.min(p.y, q.y), maxy = Math.max(p.y, q.y)
  for (const b of room.block) {
    if (skip.includes(b)) continue
    if (maxx > b[0] && minx < b[2] && maxy > b[1] && miny < b[3]) return false
  }
  return true
}

function lpath(room: RoomDef, p: Pt, g: Pt, skip: number[][]): Pt[] | null {
  if (clear(room, p, g, skip) && (p.x === g.x || p.y === g.y)) return [g]
  for (const c of [
    { x: g.x, y: p.y },
    { x: p.x, y: g.y },
  ]) {
    if (clear(room, p, c, skip) && clear(room, c, g, skip)) return [c, g]
  }
  return null
}

/** A way from p to g within a room: one or two straight legs, or by one of
 *  the room's open spots when the furniture is in the way. */
export function route(id: RoomId, p: Pt, g: Pt): Pt[] {
  const room = ROOMS[id]
  const skip = room.block.filter((b) => inside(b, p) || inside(b, g))
  const direct = lpath(room, p, g, skip)
  if (direct) return direct
  let best: Pt[] | null = null
  for (const h of room.hubs) {
    const a = lpath(room, p, h, skip)
    const b = a && lpath(room, h, g, skip)
    if (a && b && (!best || a.length + b.length < best.length)) best = [...a, ...b]
  }
  if (best) return best
  for (const h1 of room.hubs) {
    for (const h2 of room.hubs) {
      const a = lpath(room, p, h1, skip)
      const m = a && lpath(room, h1, h2, skip)
      const b = m && lpath(room, h2, g, skip)
      if (a && m && b) return [...a, ...m, ...b]
    }
  }
  return [g]
}
