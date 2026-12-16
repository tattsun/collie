// Mermaid diagrams in Markdown (```mermaid blocks), in the chat, issues
// and files. Mermaid builds a diagram in the page it runs in, and the text
// comes from agents and whoever wrote the file, so it runs in a frame of
// its own (public/diagram-frame.html): sandboxed, without access to
// Collie, and offline. The frame and Mermaid load with the first diagram
// shown; what it draws shows as an image, in the theme's colors.
import { signal } from '@preact/signals'
import mermaidCode from 'mermaid/dist/mermaid.min.js?url'
import { esc } from './docmd'
import { t } from './i18n'
import { shownTheme } from './theme'

/** A diagram as an SVG file (with its title, if it has one), or why it
 *  couldn't be drawn. */
export type Drawn = { svg: string; title: string } | { error: string }

/** Counts the diagrams drawn. Whatever shows diagrams reads it while
 *  rendering, so that a block shown as code draws again as the diagram. */
export const diagramsDrawn = signal(0)

const drawn = new Map<string, Drawn>()
/** Asked for, not drawn yet (by key). */
const drawing = new Set<string>()
let port: MessagePort | null = null
let frame: HTMLIFrameElement | null = null
/** Why Mermaid didn't load (then every diagram stays code). */
let broken = ''
/** Asked for before the frame took Mermaid. */
let waiting: { id: string; src: string }[] = []

/** The diagram src drawn in the theme on screen, or undefined while it is
 *  being drawn (it is asked for then). */
export function diagram(src: string): Drawn | undefined {
  const id = shownTheme.value + '\0' + src
  const d = drawn.get(id)
  if (d || drawing.has(id)) return d
  if (broken) return { error: broken }
  drawing.add(id)
  if (port) send(id, src)
  else {
    waiting.push({ id, src })
    if (!frame) start()
  }
  return undefined
}

/** A ```mermaid block as HTML: its diagram, with buttons that show it
 *  full screen (components/DiagramView.tsx), show its code instead and
 *  copy that. While it is being drawn (drawing), and if it can't be, its
 *  code shows. */
export function diagramBlock(src: string): { html: string; drawing: boolean } {
  const d = diagram(src)
  const code = `<pre><code class="language-mermaid">${esc(src.replace(/\n$/, ''))}</code></pre>`
  const copy = `<button type="button" class="copy" data-copy>${esc(t('Copy'))}</button>`
  const bar = (buttons: string) => `<div class="code-bar"><span>mermaid</span><span class="code-tools">${buttons}</span></div>`
  if (!d) return { html: `<div class="code md-diagram drawing">${bar(copy)}<div class="md-diagram-wait" role="status">${esc(t('Drawing the diagram…'))}</div>${code}</div>`, drawing: true }
  if ('error' in d) {
    const why = `<div class="md-diagram-error">${esc(t('This diagram couldn’t be drawn: {error}', { error: d.error }))}</div>`
    return { html: `<div class="code md-diagram failed">${bar(copy)}${why}${code}</div>`, drawing: false }
  }
  const img = `<img src="${esc('data:image/svg+xml;charset=utf-8,' + encodeURIComponent(d.svg))}" alt="${esc(d.title || t('Diagram'))}">`
  const buttons = `<button type="button" class="copy" data-diagram="open">${esc(t('Enlarge'))}</button><button type="button" class="copy" data-diagram="code">${esc(t('Code'))}</button>${copy}`
  return { html: `<div class="code md-diagram">${bar(buttons)}<button type="button" class="md-diagram-img" data-diagram="open" aria-label="${esc(t('Enlarge'))}">${img}</button>${code}</div>`, drawing: false }
}

function send(id: string, src: string) {
  port!.postMessage({ id, src, config: config() })
}

function done(id: string, d: Drawn) {
  if (!drawing.delete(id)) return
  if (drawn.size > 300) drawn.clear()
  drawn.set(id, d)
  diagramsDrawn.value++
}

function start() {
  const code = fetch(mermaidCode).then((r) => (r.ok ? r.text() : Promise.reject(new Error(`${r.status} ${r.statusText}`))))
  const f = document.createElement('iframe')
  frame = f
  // Never allow-same-origin: the frame must stay apart from Collie.
  f.setAttribute('sandbox', 'allow-scripts')
  f.setAttribute('aria-hidden', 'true')
  f.tabIndex = -1
  f.className = 'diagram-frame'
  f.src = '/diagram-frame.html'
  // Only the page loaded first gets the port: should the frame go to
  // another page, that page gets nothing.
  f.addEventListener(
    'load',
    () => {
      code.then(
        (text) => {
          const ch = new MessageChannel()
          // Mermaid runs in the frame within the time, or not at all.
          const late = setTimeout(() => fail(t('Mermaid didn’t load')), 30000)
          ch.port1.onmessage = (e: MessageEvent) => {
            clearTimeout(late)
            const m = e.data
            if (m?.failed) fail(t('Mermaid didn’t load'))
            else if (typeof m?.id === 'string') done(m.id, typeof m.svg === 'string' ? { svg: m.svg, title: String(m.title || '') } : { error: String(m.error) })
          }
          f.contentWindow?.postMessage({ code: text }, '*', [ch.port2])
          port = ch.port1
          for (const w of waiting) send(w.id, w.src)
          waiting = []
        },
        (e) => fail(String(e?.message || e)),
      )
    },
    { once: true },
  )
  document.body.append(f)
}

/** Mermaid didn't load: what was asked for stays code. */
function fail(error: string) {
  broken = error
  for (const id of drawing) done(id, { error })
  waiting = []
}

/** Mermaid's settings for the theme on screen: its colors and font. */
function config() {
  const css = getComputedStyle(document.documentElement)
  const v = (name: string) => css.getPropertyValue(name).trim()
  const font = v('--font')
  // What tells parts apart (a pie's slices, a mindmap's branches, a git
  // graph's branches): the theme's own colors, in this order.
  const series = ['--blue', '--green', '--amber', '--red', '--accent', '--codex', '--antigravity', '--opencode', '--claude'].map(v)
  const each = (name: string, from: number, n: number, color?: string) =>
    Object.fromEntries(Array.from({ length: n }, (_, i) => [name + (i + from), color ?? series[i % series.length]]))
  const dark = css.getPropertyValue('color-scheme').trim() === 'dark'
  // Text on those colors: Mermaid darkens them in a light theme.
  const onSeries = dark ? v('--bg') : '#ffffff'
  return {
    theme: 'base',
    fontFamily: font,
    themeVariables: {
      darkMode: dark,
      fontFamily: font,
      fontSize: '14px',
      background: v('--bg'),
      primaryColor: v('--elev'),
      primaryTextColor: v('--text'),
      primaryBorderColor: v('--border2'),
      secondaryColor: v('--panel'),
      tertiaryColor: v('--bg2'),
      lineColor: v('--dim'),
      textColor: v('--text'),
      noteBkgColor: v('--panel'),
      noteTextColor: v('--text'),
      noteBorderColor: v('--border2'),
      edgeLabelBackground: v('--bg'),
      ...each('pie', 1, 12),
      pieStrokeColor: v('--panel'),
      pieOuterStrokeColor: v('--border2'),
      pieOpacity: '0.85',
      ...each('git', 0, 8),
      ...each('gitBranchLabel', 0, 8, onSeries),
      ...each('cScale', 0, 12),
      ...each('cScaleLabel', 0, 12, onSeries),
      ...each('venn', 1, 8),
    },
  }
}
