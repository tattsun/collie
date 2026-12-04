// The room's sounds: off unless turned on (on this device), then the crew
// at work (typing, beeps, a door, a cheer when a turn is done) and, if
// picked, music: what the build adds (modules.ts) or the person added on
// this device (ownMusic.ts). The files are fetched only once the sound is
// on, and nothing plays outside the room or while the page is hidden.
import { signal } from '@preact/signals'
import { music as buildMusic } from '../modules'
import { ownBlob, ownTracks } from './ownMusic'

export type Sfx = 'type' | 'beep' | 'page' | 'done' | 'ask' | 'oops' | 'door' | 'pop' | 'baa' | 'woof' | 'level'

export interface SoundPrefs {
  on: boolean
  /** the music picked (a Track's id); '' none; unset: the first there is */
  music?: string
  /** 0..1 */
  volume: number
}

/** A piece of music to pick from: the build's ("b:id") or one added on
 *  this device ("own:id"). */
export interface Track {
  id: string
  label: string
  own: boolean
}

export function tracks(): Track[] {
  return [
    ...buildMusic.value.map((m) => ({ id: 'b:' + m.id, label: m.label(), own: false })),
    ...ownTracks.value.map((m) => ({ id: 'own:' + m.id, label: m.name, own: true })),
  ]
}

/** The music to play: the one picked, if it is still there, else the first. */
export function musicNow(): string {
  const want = soundPrefs.value.music
  if (want === '') return ''
  const list = tracks()
  return list.find((x) => x.id === want)?.id ?? list[0]?.id ?? ''
}

const KEY = 'collie.room.sound'

function loadPrefs(): SoundPrefs {
  const p: SoundPrefs = { on: false, volume: 0.7 }
  try {
    const v = JSON.parse(localStorage.getItem(KEY) || '{}')
    if (typeof v.on === 'boolean') p.on = v.on
    if (typeof v.music === 'string') p.music = v.music
    if (typeof v.volume === 'number' && v.volume >= 0 && v.volume <= 1) p.volume = v.volume
  } catch {
    // keep the defaults
  }
  return p
}

/** This device's choice (sound is off until turned on here). */
export const soundPrefs = signal<SoundPrefs>(loadPrefs())

const files = import.meta.glob<string>('./sound/*.mp3', { query: '?url', import: 'default', eager: true })

/** How loud each sound is, before the volume. */
const LEVEL: Record<Sfx, number> = {
  type: 0.22,
  beep: 0.3,
  page: 0.3,
  done: 0.55,
  ask: 0.5,
  oops: 0.45,
  door: 0.35,
  pop: 0.45,
  baa: 0.55,
  woof: 0.5,
  level: 0.55,
}
const MUSIC_LEVEL = 0.32
/** Others' crew are heard, a bit further off. */
const OTHERS = 0.55
/** A sound is not played again sooner than this (seconds). */
const GAP: Partial<Record<Sfx, number>> = { type: 0.12, beep: 0.25, page: 0.25, door: 0.4 }

let ctx: AudioContext | null = null
let master: GainNode | null = null
const buffers = new Map<string, Promise<AudioBuffer | null>>()
const lastAt = new Map<Sfx, number>()
/** the music playing: which, and how to stop it */
let music: { id: string; gain: GainNode; stop: () => void } | null = null
let musicSeq = 0
/** whether the room is open (sounds play only then) */
let inRoom = false

/** A sound effect's, or the build's music's, decoded. */
function buffer(url: string | undefined): Promise<AudioBuffer | null> {
  if (!url) return Promise.resolve(null)
  let p = buffers.get(url)
  if (!p) {
    p = (async () => {
      if (!ctx) return null
      const r = await fetch(url)
      if (!r.ok) throw new Error(String(r.status))
      return await ctx.decodeAudioData(await r.arrayBuffer())
    })()
    p.catch(() => buffers.delete(url))
    buffers.set(url, p)
  }
  return p.catch(() => null)
}

const sfx = (name: Sfx) => buffer(files[`./sound/${name}.mp3`])

function context(): AudioContext | null {
  if (ctx) return ctx
  const AC = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
  if (!AC) return null
  ctx = new AC()
  master = ctx.createGain()
  master.gain.value = soundPrefs.value.volume
  master.connect(ctx.destination)
  return ctx
}

function audible(): boolean {
  return inRoom && soundPrefs.value.on && document.visibilityState === 'visible'
}

/** Where the sound in buf starts and ends (seconds), past up to 0.1 s of
 *  silence at either end. */
function trimmed(buf: AudioBuffer): [number, number] {
  const d = buf.getChannelData(0)
  const most = Math.min(d.length >> 2, Math.round(buf.sampleRate * 0.1))
  let i = 0, j = d.length - 1
  while (i < most && Math.abs(d[i]) < 1e-4) i++
  while (d.length - 1 - j < most && Math.abs(d[j]) < 1e-4) j--
  return [i / buf.sampleRate, (j + 1) / buf.sampleRate]
}

/** Plays the music picked, or none: fades the one playing out. */
async function playMusic() {
  const want = audible() ? musicNow() : ''
  if ((music?.id ?? '') === want) return
  const seq = ++musicSeq
  if (music && ctx) {
    const old = music
    old.gain.gain.setTargetAtTime(0, ctx.currentTime, 0.4)
    setTimeout(old.stop, 2500)
  }
  music = null
  if (!want || !ctx || !master) return
  const gain = ctx.createGain()
  gain.gain.value = 0
  let stop: () => void
  if (want.startsWith('own:')) {
    // played as it streams: a file of one's own may be long
    const blob = await ownBlob(want.slice(4)).catch(() => null)
    if (!blob || seq !== musicSeq || !ctx || !master) return
    const url = URL.createObjectURL(blob)
    const el = new Audio(url)
    el.loop = true
    const src = ctx.createMediaElementSource(el)
    src.connect(gain).connect(master)
    stop = () => {
      el.pause()
      src.disconnect()
      URL.revokeObjectURL(url)
    }
    el.play().catch(stop)
  } else {
    // the build's: loops with no gap
    const buf = await buffer(buildMusic.value.find((m) => 'b:' + m.id === want)?.url)
    if (!buf || seq !== musicSeq || !ctx || !master) return
    const src = ctx.createBufferSource()
    src.buffer = buf
    src.loop = true
    // round without the bit of silence a decoder may add at either end
    const [start, end] = trimmed(buf)
    src.loopStart = start
    src.loopEnd = end
    src.connect(gain).connect(master)
    src.start()
    stop = () => src.stop()
  }
  gain.gain.setTargetAtTime(MUSIC_LEVEL, ctx.currentTime, 0.8)
  music = { id: want, gain, stop }
}

function apply() {
  if (!ctx) return
  master?.gain.setTargetAtTime(soundPrefs.value.volume, ctx.currentTime, 0.05)
  if (audible()) void ctx.resume()
  void playMusic().then(() => {
    // nothing to hear: let the device sleep
    if (ctx && !audible()) setTimeout(() => !audible() && ctx?.state === 'running' && void ctx.suspend(), 3000)
  })
}

/** Changes this device's choice. Call it from a tap (a browser lets a page
 *  start sound only then). */
export function setSound(p: Partial<SoundPrefs>) {
  soundPrefs.value = { ...soundPrefs.value, ...p }
  localStorage.setItem(KEY, JSON.stringify(soundPrefs.value))
  if (soundPrefs.value.on) {
    context()
    // fetch the work sounds now, to have them when they happen
    for (const n of Object.keys(LEVEL)) void sfx(n as Sfx)
  }
  apply()
}

// A browser starts a page's sound only from a tap or a key: the sound,
// turned on earlier, starts with the first in the room.
const GESTURES = ['pointerdown', 'pointerup', 'keydown'] as const
function unlock() {
  if (audible() && context()?.state === 'suspended') void ctx!.resume()
}

/** The room is open (true) or closed: sounds only play while it is. */
export function roomOpen(open: boolean) {
  inRoom = open
  for (const g of GESTURES) {
    if (open) document.addEventListener(g, unlock, true)
    else document.removeEventListener(g, unlock, true)
  }
  if (open && soundPrefs.value.on && context()) for (const n of Object.keys(LEVEL)) void sfx(n as Sfx)
  apply()
}

document.addEventListener('visibilitychange', apply)
// the music to play changes as tracks come (the build's) and go (one's own)
buildMusic.subscribe(() => apply())
ownTracks.subscribe(() => apply())

/** Plays a sound of the room's. pan: -1 (left) .. 1 (right); mine: one of
 *  my crew (others' are quieter). */
export function play(name: Sfx, pan = 0, mine = true) {
  if (!ctx || !master || !audible() || ctx.state !== 'running') return
  const now = ctx.currentTime
  const gap = GAP[name]
  if (gap && now - (lastAt.get(name) ?? -1) < gap) return
  lastAt.set(name, now)
  void sfx(name).then((buf) => {
    if (!buf || !ctx || !master) return
    const src = ctx.createBufferSource()
    src.buffer = buf
    // a little different every time
    src.playbackRate.value = name === 'type' || name === 'beep' || name === 'pop' ? 0.92 + Math.random() * 0.16 : 1
    const gain = ctx.createGain()
    gain.gain.value = LEVEL[name] * (mine ? 1 : OTHERS)
    let out: AudioNode = gain
    if (ctx.createStereoPanner) {
      const p = ctx.createStereoPanner()
      p.pan.value = Math.max(-1, Math.min(1, pan)) * 0.7
      gain.connect(p)
      out = p
    }
    out.connect(master)
    src.connect(gain)
    src.start()
  })
}
