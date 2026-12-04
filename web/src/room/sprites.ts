// The room's sprite sheets: the agents' robot, the Home collie and a few
// effects, drawn with PixelLab and packed (trimmed) into one picture each.
// A frame is [x, y, w, h, ox, oy, cw, ch]: where it is on the sheet, and
// where that sits on the frame's own canvas (cw x ch), whose middle is the
// character's.
import robotUrl from './art/robot.png'
import robotFrames from './art/robot.json'
import dogUrl from './art/dog.png'
import dogFrames from './art/dog.json'
import fxUrl from './art/fx.png'
import fxFrames from './art/fx.json'
import officeUrl from './art/office.png'
import loungeUrl from './art/lounge.png'

export type Frame = number[]

export interface Sheet {
  img: CanvasImageSource
  /** "anim/dir" → its frames, in order */
  anims: Map<string, Frame[]>
}

export interface Art {
  claude: Sheet
  codex: Sheet
  dog: Sheet
  fx: Sheet
  office: HTMLImageElement
  lounge: HTMLImageElement
}

function image(url: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = () => reject(new Error('could not load ' + url))
    img.src = url
  })
}

function sheet(img: CanvasImageSource, frames: Record<string, number[]>): Sheet {
  const anims = new Map<string, Frame[]>()
  const keys = Object.keys(frames).sort((a, b) => a.localeCompare(b, 'en', { numeric: true }))
  for (const k of keys) {
    const name = k.slice(0, k.lastIndexOf('/'))
    let list = anims.get(name)
    if (!list) anims.set(name, (list = []))
    list.push(frames[k])
  }
  return { img, anims }
}

/** The robot in another color: its coral parts turned to hue (degrees). */
function recolor(img: HTMLImageElement, hue: number): HTMLCanvasElement {
  const c = document.createElement('canvas')
  c.width = img.width
  c.height = img.height
  const x = c.getContext('2d')!
  x.drawImage(img, 0, 0)
  const d = x.getImageData(0, 0, c.width, c.height)
  const p = d.data
  for (let i = 0; i < p.length; i += 4) {
    if (!p[i + 3]) continue
    const r = p[i] / 255, g = p[i + 1] / 255, b = p[i + 2] / 255
    const mx = Math.max(r, g, b), mn = Math.min(r, g, b), l = (mx + mn) / 2, dd = mx - mn
    if (dd < 0.12) continue
    const sat = l > 0.5 ? dd / (2 - mx - mn) : dd / (mx + mn)
    let h = mx === r ? ((g - b) / dd) % 6 : mx === g ? (b - r) / dd + 2 : (r - g) / dd + 4
    h *= 60
    if (h < 0) h += 360
    if ((h >= 45 && h <= 330) || sat < 0.25) continue
    const nh = (hue + (h > 180 ? h - 360 : h) * 0.6) / 360
    const q = l < 0.5 ? l * (1 + sat) : l + sat - l * sat, pp = 2 * l - q
    const f = (t: number) => {
      t = (t + 1) % 1
      return t < 1 / 6 ? pp + (q - pp) * 6 * t : t < 1 / 2 ? q : t < 2 / 3 ? pp + (q - pp) * (2 / 3 - t) * 6 : pp
    }
    p[i] = f(nh + 1 / 3) * 255
    p[i + 1] = f(nh) * 255
    p[i + 2] = f(nh - 1 / 3) * 255
  }
  x.putImageData(d, 0, 0)
  return c
}

let loading: Promise<Art> | null = null

/** Loads the pictures once. */
export function loadArt(): Promise<Art> {
  loading ??= Promise.all([image(robotUrl), image(dogUrl), image(fxUrl), image(officeUrl), image(loungeUrl)]).then(([robot, dog, fx, office, lounge]) => ({
    claude: sheet(robot, robotFrames),
    // Codex's agents: the same robot in Codex's teal
    codex: sheet(recolor(robot, 168), robotFrames),
    dog: sheet(dog, dogFrames),
    fx: sheet(fx, fxFrames),
    office,
    lounge,
  }))
  loading.catch(() => (loading = null))
  return loading
}

/** The frames of an animation in a direction, else in any it has. */
export function framesOf(sh: Sheet, anim: string, dir: string): Frame[] | undefined {
  return sh.anims.get(anim + '/' + dir) ?? sh.anims.get(anim + '/south')
}

/** Draws a session's robot, facing the viewer, on a small canvas (the list's). */
export function drawAvatar(art: Art, c: HTMLCanvasElement, agent: 'claude' | 'codex') {
  const sh = agent === 'codex' ? art.codex : art.claude
  const f = framesOf(sh, 'rot', 'south')?.[0]
  const x = c.getContext('2d')
  if (!x || !f) return
  x.imageSmoothingEnabled = false
  x.clearRect(0, 0, c.width, c.height)
  drawFrame(x, sh, f, c.width / 2, c.height / 2)
}

/** Draws a frame with the character's middle at (x, y). */
export function drawFrame(ctx: CanvasRenderingContext2D, sh: Sheet, f: Frame, x: number, y: number) {
  const [sx, sy, w, h, ox, oy, cw, ch] = f
  ctx.drawImage(sh.img, sx, sy, w, h, Math.round(x - cw / 2 + ox), Math.round(y - ch / 2 + oy), w, h)
}
