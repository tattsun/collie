// Colors for the code blocks of Markdown: replies, issues, and Markdown
// files in the Files tab. Code shows in one color first and gets its colors
// after that frame, a little at a time, so that opening a long conversation
// and writing a reply never wait for them. They change nothing but colors:
// the code keeps its text and its size.
import { batch, signal, type Signal } from '@preact/signals'
import { esc } from './docmd'
import { languageNamed, loadHighlighter, type Line } from './highlight'

/** Longer code stays in one color: a phone would stop for a moment. */
const MAX_CHARS = 20_000
/** How long a frame may be held up by coloring, in ms. */
const SLICE = 6
/** How much colored HTML is kept, in characters. */
const KEEP = 4_000_000

type Job = { key: string; text: string; lang: string; done: Signal<boolean> }
const kept = new Map<string, string>()
let size = 0
const jobs = new Map<string, Job>()
const queue: Job[] = []
let highlight: Awaited<ReturnType<typeof loadHighlighter>> | null = null
let loading = false
let scheduled = false

/** Code as HTML in colors, for a block with this after its opening fence.
 *  null: it stays in one color. undefined: its colors are still to come, and
 *  the component, computed or effect that asked runs again once they are
 *  there. */
export function coloredCode(text: string, info: string): string | null | undefined {
  const lang = text.length > MAX_CHARS ? null : languageNamed(info)
  if (!lang) return null
  const key = lang + '\0' + text
  const html = kept.get(key)
  if (html !== undefined) return html
  let job = jobs.get(key)
  if (!job) {
    // (Never while some wait: a text of several blocks, drawn again as one
    // gets its colors, must find those of the others.)
    if (!jobs.size && size > KEEP) {
      kept.clear()
      size = 0
    }
    job = { key, text, lang, done: signal(false) }
    jobs.set(key, job)
    queue.push(job)
  }
  void job.done.value
  start()
  return undefined
}

function start() {
  if (scheduled || !queue.length) return
  if (!highlight) {
    if (loading) return
    loading = true
    loadHighlighter().then(
      (h) => {
        highlight = h
        start()
      },
      // (Asked for again with the next code shown.)
      () => (loading = false),
    )
    return
  }
  scheduled = true
  // Once the frame is drawn that shows it in one color.
  if (document.hidden) setTimeout(run)
  else requestAnimationFrame(() => setTimeout(run))
}

function run() {
  scheduled = false
  const until = performance.now() + SLICE
  batch(() => {
    do {
      // The latest first: a conversation opens at its end.
      const job = queue.pop()!
      const html = color(job)
      kept.set(job.key, html)
      size += job.key.length + html.length
      jobs.delete(job.key)
      job.done.value = true
    } while (queue.length && performance.now() < until)
  })
  start()
}

function color({ text, lang }: Job): string {
  let lines: Line[] = []
  try {
    lines = highlight!(text, lang)
  } catch {
    /* in one color */
  }
  // What is shown, copied and quoted is the code itself, whatever
  // highlight.js made of it.
  if (lines.map((l) => l.map((r) => r.text).join('')).join('\n') !== text) return esc(text)
  return lines.map((l) => l.map((r) => (r.cls?.startsWith('hljs-') ? `<span class="${esc(r.cls)}">${esc(r.text)}</span>` : esc(r.text))).join('')).join('\n')
}
