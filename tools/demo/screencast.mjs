// Records a walkthrough from Chromium's screencast and encodes it with
// ffmpeg. Unlike Playwright's recordVideo it keeps the full device pixels,
// and it can follow the walkthrough into another tab (a preview opens in
// one) and back.
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'

// Frames go to dir as JPEGs, each with the time it arrived; what the
// video shows at a moment is the last frame of the tab shown then.
export function recorder(dir, { width, height }) {
  fs.rmSync(dir, { recursive: true, force: true })
  fs.mkdirSync(dir, { recursive: true })
  const shots = [] // { t, file } in the video, in order
  const marks = []
  const tabs = new Map() // page -> { cdp, last }
  let shown = null
  let n = 0
  let start = 0
  let end = 0

  async function follow(page) {
    const tab = { cdp: await page.context().newCDPSession(page), last: null }
    tabs.set(page, tab)
    page.on('close', () => tabs.delete(page))
    tab.cdp.on('Page.screencastFrame', ({ data, sessionId }) => {
      tab.cdp.send('Page.screencastFrameAck', { sessionId }).catch(() => {})
      const file = path.join(dir, `${String(++n).padStart(6, '0')}.jpg`)
      fs.writeFileSync(file, Buffer.from(data, 'base64'))
      tab.last = file
      if (shown === tab && start && !end) shots.push({ t: Date.now(), file })
    })
    await tab.cdp.send('Page.startScreencast', { format: 'jpeg', quality: 95, maxWidth: width, maxHeight: height })
    return tab
  }
  const now = (tab) => tab?.last && shots.push({ t: Date.now(), file: tab.last })

  return {
    // Shows this tab from now on (it is followed from its first frame).
    async show(page) {
      shown = tabs.get(page) || (await follow(page))
      if (start) now(shown)
    },
    start() {
      start = Date.now()
      now(shown)
    },
    // Names this moment, for a still of it (see stills).
    mark(name) {
      marks.push({ name, t: Date.now() })
    },
    async stop() {
      end = Date.now()
      for (const tab of tabs.values()) {
        await tab.cdp.send('Page.stopScreencast').catch(() => {})
        await tab.cdp.detach().catch(() => {})
      }
    },
    // The ffconcat list of the frames with how long each shows.
    list() {
      const lines = ['ffconcat version 1.0']
      shots.forEach((s, i) => {
        const next = i + 1 < shots.length ? shots[i + 1].t : end
        lines.push(`file '${s.file}'`, `duration ${((next - s.t) / 1000).toFixed(4)}`)
      })
      // ffmpeg only keeps the last frame's duration if it is listed again.
      lines.push(`file '${shots.at(-1).file}'`)
      const f = path.join(dir, 'frames.ffconcat')
      fs.writeFileSync(f, lines.join('\n') + '\n')
      return f
    },
    // The frame on screen at each mark.
    stills() {
      return marks.map(({ name, t }) => ({ name, file: shots.findLast((s) => s.t <= t)?.file || shots[0].file }))
    },
    duration: () => (end - start) / 1000,
  }
}

// Writes base.mp4 (H.264, plays on phones and uploads to X), base.webm
// (VP9) and, given a gif size, base.gif.
export function encode(rec, base, { ffmpeg = 'ffmpeg', fps = 30, gifWidth = 0 } = {}) {
  const list = rec.list()
  const ff = (...args) => execFileSync(ffmpeg, ['-hide_banner', '-loglevel', 'error', '-y', ...args], { stdio: 'inherit' })
  const input = ['-f', 'concat', '-safe', '0', '-i', list]
  // The JPEGs are full-range BT.601; players expect limited-range BT.709.
  const vf = `fps=${fps},scale=in_range=full:in_color_matrix=bt601:out_range=limited:out_color_matrix=bt709,format=yuv420p`
  const color = ['-color_range', 'tv', '-colorspace', 'bt709', '-color_primaries', 'bt709', '-color_trc', 'bt709']
  ff(...input, '-vf', vf, ...color, '-c:v', 'libx264', '-preset', 'slow', '-crf', '18', '-profile:v', 'high', '-movflags', '+faststart', base + '.mp4')
  ff(...input, '-vf', vf, ...color, '-c:v', 'libvpx-vp9', '-crf', '30', '-b:v', '0', '-row-mt', '1', '-deadline', 'good', '-cpu-used', '2', base + '.webm')
  if (gifWidth) {
    ff(...input, '-vf', `fps=12,scale=${gifWidth}:-2:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle`, base + '.gif')
  }
  for (const [i, s] of rec.stills().entries()) ff('-i', s.file, `${base}-frame-${i + 1}.png`)
}
