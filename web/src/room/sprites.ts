// The room's sprite sheets: the characters agents are drawn as (avatars.ts),
// the Home collie and a few effects, drawn with PixelLab and packed
// (trimmed) into one picture each. A frame is [x, y, w, h, ox, oy, cw, ch]:
// where it is on the sheet, and where that sits on the frame's own canvas
// (cw x ch), whose middle is the character's.
import dogUrl from './art/dog.png'
import dogFrames from './art/dog.json'
import fxUrl from './art/fx.png'
import fxFrames from './art/fx.json'
import officeUrl from './art/office.png'
import loungeUrl from './art/lounge.png'
import type { Topper } from './crew'
import { AVATARS, DEFAULT_AVATAR, avatarOf } from './avatars'

export type Frame = number[]

export interface Sheet {
  img: CanvasImageSource
  /** "anim/dir" → its frames, in order */
  anims: Map<string, Frame[]>
  /** where each frame's top is (an antenna's tip, ears, a head), on the
   *  frame's canvas: a topper sits there */
  tips: WeakMap<Frame, [number, number]>
}

export interface Art {
  dog: Sheet
  fx: Sheet
  office: HTMLImageElement
  lounge: HTMLImageElement
  /** the characters loaded so far, by avatar id */
  chars: Map<string, Sheet>
}

// The characters' sheets, each loaded when first asked for (the pictures'
// URLs are known at once; only the pictures are fetched then).
const charPng = import.meta.glob<string>('./art/chars/*.png', { query: '?url', import: 'default', eager: true })
const charJson = import.meta.glob<Record<string, number[]>>('./art/chars/*.json', { import: 'default' })
const file = (id: string, ext: string) => `./art/chars/${id}.${ext}`

/** The avatars there are pictures of. */
export const AVAILABLE = AVATARS.filter((a) => file(a.id, 'png') in charPng && file(a.id, 'json') in charJson)

function image(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('could not load ' + url))
    img.src = url
  })
}

function sheet(img: HTMLImageElement, frames: Record<string, number[]>, tips = false): Sheet {
  const anims = new Map<string, Frame[]>()
  const keys = Object.keys(frames).sort((a, b) => a.localeCompare(b, 'en', { numeric: true }))
  for (const k of keys) {
    const name = k.slice(0, k.lastIndexOf('/'))
    let list = anims.get(name)
    if (!list) anims.set(name, (list = []))
    list.push(frames[k])
  }
  const sh: Sheet = { img, anims, tips: new WeakMap() }
  if (tips) findTips(img, sh)
  return sh
}

/** Each frame's topmost point, on the frame's own canvas. */
function findTips(img: HTMLImageElement, sh: Sheet) {
  const c = document.createElement('canvas')
  c.width = img.width
  c.height = img.height
  const x = c.getContext('2d', { willReadFrequently: true })!
  x.drawImage(img, 0, 0)
  const d = x.getImageData(0, 0, c.width, c.height).data
  for (const list of sh.anims.values()) {
    for (const f of list) {
      const [sx, sy, w, h, ox, oy] = f
      // the top row with a few pixels, so a stray one doesn't count
      for (let j = 0; j < h; j++) {
        let n = 0, sum = 0
        for (let i = 0; i < w; i++) {
          if (d[((sy + j) * c.width + sx + i) * 4 + 3] > 128) {
            n++
            sum += i
          }
        }
        if (n) {
          sh.tips.set(f, [ox + Math.round(sum / n), oy + j])
          break
        }
      }
    }
  }
}

let loading: Promise<Art> | null = null

/** Loads the rooms, the collie, the effects and the default character, once. */
export function loadArt(): Promise<Art> {
  loading ??= Promise.all([image(dogUrl), image(fxUrl), image(officeUrl), image(loungeUrl)]).then(async ([dog, fx, office, lounge]) => {
    const art: Art = { dog: sheet(dog, dogFrames), fx: sheet(fx, fxFrames), office, lounge, chars: new Map() }
    await loadChar(art, DEFAULT_AVATAR)
    return art
  })
  loading.catch(() => (loading = null))
  return loading
}

const charLoads = new Map<string, Promise<void>>()

/** Loads a character's sheet; an unknown one, or one that fails, is drawn
 *  as the default. */
export function loadChar(art: Art, id: string): Promise<void> {
  const known = avatarOf(id).id
  let p = charLoads.get(known)
  if (!p) {
    p = (async () => {
      const url = charPng[file(known, 'png')], json = charJson[file(known, 'json')]
      if (!url || !json) return
      const [img, frames] = await Promise.all([image(url), json()])
      art.chars.set(known, sheet(img, frames, true))
    })()
    p.catch(() => charLoads.delete(known))
    charLoads.set(known, p)
  }
  return p.catch(() => {})
}

/** A character's sheet: loaded, else the default's. */
export function charSheet(art: Art, id: string): Sheet {
  return art.chars.get(avatarOf(id).id) ?? art.chars.get(DEFAULT_AVATAR)!
}

/** The frames of an animation in a direction, else in any it has. */
export function framesOf(sh: Sheet, anim: string, dir: string): Frame[] | undefined {
  return sh.anims.get(anim + '/' + dir) ?? sh.anims.get(anim + '/south')
}

/** Draws a character facing the viewer, with a topper, on a small canvas
 *  (the lists', the picker's). */
export function drawAvatar(art: Art, c: HTMLCanvasElement, avatar: string, topper?: Topper) {
  const sh = charSheet(art, avatar)
  const f = framesOf(sh, 'rot', 'south')?.[0]
  const x = c.getContext('2d')
  if (!x || !f) return
  x.imageSmoothingEnabled = false
  x.clearRect(0, 0, c.width, c.height)
  const cy = c.height / 2 + 3
  drawFrame(x, sh, f, c.width / 2, cy)
  if (topper) drawTopper(x, sh, f, topper, c.width / 2, cy)
}

/** Draws a frame with the character's middle at (x, y); cut rows off its
 *  bottom (its feet, sunk in a seat). */
export function drawFrame(ctx: CanvasRenderingContext2D, sh: Sheet, f: Frame, x: number, y: number, cut = 0) {
  const [sx, sy, w, h, ox, oy, cw, ch] = f
  const hh = Math.max(1, h - cut)
  ctx.drawImage(sh.img, sx, sy, w, hh, Math.round(x - cw / 2 + ox), Math.round(y - ch / 2 + oy), w, hh)
}

// ------------------------------------------------------------ toppers

const INK = '#2b1d2f'
const COLORS: Record<string, string> = {
  P: '#ff86bd', p: '#d9508f', Y: '#ffd84a', y: '#d99a1c', R: '#ec4452', r: '#a52a3a',
  G: '#63c95b', g: '#2f8a3c', W: '#ffffff', B: '#58b4ff', L: '#fff7c2',
}
/** Each topper, a row a string: a letter is a color, '.' nothing. The
 *  bottom row sits on the character's top. */
const TOPPERS: Record<Topper, string[]> = {
  flower: ['.P.P.', 'PPYPP', '.PpP.', '..g..'],
  star: ['..Y..', '.YYY.', 'YYYYY', '.YyY.', '.y.y.'],
  heart: ['RR.RR', 'RRRRR', 'rRRRr', '.rRr.', '..r..'],
  sprout: ['GG.GG', 'GGgGG', '..g..', '..g..'],
  bow: ['PP.PP', 'PPpPP', 'PP.PP', 'p...p'],
  crown: ['Y.Y.Y', 'YYYYY', 'YRYBY', 'yyyyy'],
  bulb: ['.LLL.', 'LLYLL', '.LYL.', '..W..', '..y..'],
  cherry: ['..gg.', '.g..g', 'RR.RR', 'Rr.Rr'],
}
const topperCanvas = new Map<Topper, HTMLCanvasElement>()

/** A topper drawn with a dark outline, once. */
function topperImage(t: Topper): HTMLCanvasElement {
  let c = topperCanvas.get(t)
  if (c) return c
  const rows = TOPPERS[t]
  const w = rows[0].length + 2, h = rows.length + 2
  c = document.createElement('canvas')
  c.width = w
  c.height = h
  const x = c.getContext('2d')!
  const on = (i: number, j: number) => j >= 0 && j < rows.length && i >= 0 && i < rows[j].length && rows[j][i] !== '.'
  x.fillStyle = INK
  for (let j = -1; j <= rows.length; j++) {
    for (let i = -1; i <= rows[0].length; i++) {
      if (!on(i, j) && (on(i - 1, j) || on(i + 1, j) || on(i, j - 1) || on(i, j + 1))) x.fillRect(i + 1, j + 1, 1, 1)
    }
  }
  rows.forEach((row, j) =>
    [...row].forEach((ch, i) => {
      if (ch === '.') return
      x.fillStyle = COLORS[ch]
      x.fillRect(i + 1, j + 1, 1, 1)
    }),
  )
  topperCanvas.set(t, c)
  return c
}

/** Draws a topper on top of frame f, drawn with its middle at (x, y). */
export function drawTopper(ctx: CanvasRenderingContext2D, sh: Sheet, f: Frame, t: Topper, x: number, y: number) {
  const tip = sh.tips.get(f)
  if (!tip) return
  const img = topperImage(t)
  const cw = f[6], ch = f[7]
  const tx = Math.round(x - cw / 2) + tip[0]
  const ty = Math.round(y - ch / 2) + tip[1]
  ctx.drawImage(img, tx - Math.floor(img.width / 2), ty - img.height + 3)
}
