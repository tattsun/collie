import { signal } from '@preact/signals'
import { t as tr } from './i18n'
import { Marked, type RendererObject, type TokenizerExtension, type RendererExtension, type Tokens } from 'marked'
import { coloredCode } from './codeColors'
import { diagramBlock, diagramsDrawn } from './diagram'
import { shownTheme } from './theme'

const esc = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')

// Links from agents may only go to web pages, mail, this page's anchors or
// Collie's own paths. Browsers drop control characters and whitespace inside
// a URL ("java\tscript:"), so any of them refuses the link.
function safeHref(href: string): string | null {
  const h = href.trim()
  if (/[\x00-\x20\x7f]/.test(h)) return null
  if (/^(https?:|mailto:)/i.test(h) || h.startsWith('#')) return h
  let u: URL
  try {
    u = new URL(h, location.origin)
  } catch {
    return null
  }
  if (u.origin !== location.origin || (u.protocol !== 'https:' && u.protocol !== 'http:')) return null
  return h
}

// Images and files pasted into an issue live at Collie's own URLs; only
// those are shown in place (the server sends them only to who may see
// them). Anything else stays a link, so text never loads from elsewhere.
const ATTACHED_IMAGE = /^\/api\/uploads\/[0-9a-f]{16,32}\.(png|jpe?g|gif|webp|svg)$/
const ATTACHED_VIDEO = /^\/api\/uploads\/[0-9a-f]{16,32}\.(mp4|webm)$/
const ATTACHED_FILE = /^\/api\/files\/[0-9a-f]{32}$/

// Math as GitHub writes it: $…$ in a line, a formula of its own between
// $$ and $$ or in a ```math block. KaTeX typesets it, loaded with the
// first formula shown; until then (or if it can't load) a formula shows
// as its TeX.
let typeset: ((tex: string, display: boolean) => string) | null = null
let loading = false
/** Whether KaTeX has loaded. Every render of Markdown reads it, so that
 *  what showed its formulas as TeX draws again with them typeset. */
export const mathReady = signal(false)
/** Whether the Markdown being rendered has a formula still waiting for
 *  KaTeX, a diagram being drawn or code to be colored (then it isn't kept
 *  in the cache). */
let waiting = false

function math(tex: string, display: boolean): string {
  if (typeset) {
    try {
      return typeset(tex, display)
    } catch {
      return `<code>${esc(tex)}</code>`
    }
  }
  waiting = true
  if (!loading) {
    loading = true
    import('./katex').then(
      (m) => {
        typeset = m.typeset
        mathReady.value = true
      },
      () => (loading = false),
    )
  }
  return `<code>${esc(tex)}</code>`
}

type Ext = TokenizerExtension & RendererExtension

const mathBlock: Ext = {
  name: 'mathBlock',
  level: 'block',
  // A paragraph ends where a line starts with $$.
  start(src) {
    const m = /\n {0,3}\$\$/.exec(src)
    return m ? m.index + 1 : undefined
  },
  // TeX has no blank lines in a formula: one ends the search for its $$.
  tokenizer(src) {
    const m = /^ {0,3}\$\$((?:[^\n]|\n(?![ \t]*\n))+?)\$\$[ \t]*(?:\n+|$)/.exec(src)
    if (m && m[1].trim()) return { type: 'mathBlock', raw: m[0], text: m[1].trim() }
  },
  renderer(t) {
    return `<div class="math">${math(t.text, true)}</div>`
  },
}

const mathInline: Ext = {
  name: 'math',
  level: 'inline',
  start(src) {
    const i = src.indexOf('$')
    return i < 0 ? undefined : i
  },
  // Not prices or a shell's $VAR: no letter or digit just before the
  // opening $ or after the closing one, and no space just inside a $…$.
  tokenizer(src, tokens) {
    if (/[\w\\$]$/.test(tokens.at(-1)?.raw ?? '')) return
    let m = /^\$\$((?:\\[\s\S]|[^\\$])+?)\$\$(?![\w$])/.exec(src)
    if (m && m[1].trim()) return { type: 'math', raw: m[0], text: m[1].trim(), display: true }
    m = /^\$(?![\s$])((?:\\[\s\S]|[^\\$\n])+?)(?<!\s)\$(?![\w$])/.exec(src)
    if (m) return { type: 'math', raw: m[0], text: m[1], display: false }
  },
  renderer(t) {
    return math(t.text, t.display)
  },
}

/** Math in Markdown, for others that render it (docmd.ts, for files).
 *  Read mathReady while rendering, as render does. */
export const mathExtensions = [mathBlock, mathInline]

// Folded parts, written as GitHub does: <details> (open or not) and
// <summary> are kept as HTML; any other tag still shows as text. That is
// safe: no attribute but `open` is kept (no handlers, styles or links),
// and the page puts the HTML in with innerHTML, which parses it as a
// fragment of its own, so a tag left open or closed too often can't reach
// outside it.
const FOLD_TAG = /^<(\/?)(details|summary)(\s+open(?:\s*=\s*(?:"open"|'open'|open|""|''))?)?\s*>$/i

/** The HTML with its fold tags kept and the text between escaped, or null
 *  if it has any other tag. */
function foldTags(html: string): string | null {
  const parts = html.split(/(<[^>]*>)/)
  let out = ''
  for (let i = 0; i < parts.length; i++) {
    if (i % 2 === 0) {
      out += esc(parts[i])
      continue
    }
    const m = FOLD_TAG.exec(parts[i])
    if (!m) return null
    const name = m[2].toLowerCase()
    if (m[3] && (m[1] || name !== 'details')) return null
    out += m[1] ? `</${name}>` : `<${name}${m[3] ? ' open' : ''}>`
  }
  return out
}

/** Whether a fenced block has its end: an agent may still be writing it. */
function closed(raw: string): boolean {
  const fence = /^ {0,3}(`{3,}|~{3,})/.exec(raw)?.[1]
  return !!fence && new RegExp(`\\n {0,3}${fence}${fence[0]}*[ \\t]*\\n*$`).test(raw)
}

const md = new Marked({ gfm: true, breaks: true })
const mdAttach = new Marked({ gfm: true, breaks: true })
const renderer: RendererObject = {
  // Raw HTML from the model is shown as text, never interpreted, but for
  // folded parts (foldTags).
  html(t: Tokens.HTML | Tokens.Tag) {
    return foldTags(t.text) ?? esc(t.text)
  },
  link(t: Tokens.Link) {
    const text = this.parser.parseInline(t.tokens)
    const href = safeHref(t.href)
    if (!href) return text
    const title = t.title ? ` title="${esc(t.title)}"` : ''
    // A screen of Collie's own (Home links pages of Help) opens in place.
    if (href.startsWith('#/')) return `<a href="${esc(href)}"${title}>${text}</a>`
    return `<a href="${esc(href)}"${title} target="_blank" rel="noopener noreferrer">${text}</a>`
  },
  image(t: Tokens.Image) {
    const href = safeHref(t.href)
    if (!href || !/^https?:/i.test(href)) return esc(t.text)
    return `<a href="${esc(href)}" target="_blank" rel="noopener noreferrer">${esc(t.text || href)}</a>`
  },
  code(t: Tokens.Code) {
    const lang = (t.lang || '').split(/\s/)[0]
    if (lang === 'math') return `<div class="math">${math(t.text, true)}</div>`
    // A diagram, and colors, once the block is closed: while an agent is
    // still writing it, each new line would be drawn (or fail) in turn, and
    // all of the code colored again for every word.
    const whole = closed(t.raw)
    if (lang === 'mermaid' && whole) {
      const d = diagramBlock(t.text)
      if (d.drawing) waiting = true
      return d.html
    }
    const colored = whole ? coloredCode(t.text, t.lang || '') : null
    if (colored === undefined) waiting = true
    return `<div class="code"><div class="code-bar"><span>${esc(lang)}</span><button class="copy" data-copy>${tr('Copy')}</button></div><pre><code>${colored ?? esc(t.text)}</code></pre></div>`
  },
}
md.use({ renderer, extensions: [mathBlock, mathInline] })
mdAttach.use({
  extensions: [mathBlock, mathInline],
  renderer: {
    ...renderer,
    link(t: Tokens.Link) {
      if (!ATTACHED_FILE.test(t.href)) return renderer.link!.call(this, t)
      const text = this.parser.parseInline(t.tokens)
      return `<a class="md-file" href="${esc(t.href)}" download>${text}</a>`
    },
    image(t: Tokens.Image) {
      const alt = esc(t.text || '')
      if (ATTACHED_IMAGE.test(t.href)) {
        return `<a class="md-img" href="${esc(t.href)}" target="_blank" rel="noopener"><img src="${esc(t.href)}" alt="${alt}" loading="lazy"></a>`
      }
      if (ATTACHED_VIDEO.test(t.href)) return `<video class="md-video" src="${esc(t.href)}" controls preload="metadata"></video>`
      return renderer.image!.call(this, t)
    },
  },
})

const cache = new Map<string, string[]>()

export function renderMarkdown(src: string): string {
  return render(md, '', src).join('')
}

/** renderMarkdown block by block (its paragraphs, lists, code), for
 *  showBlocks. */
export function renderBlocks(src: string): string[] {
  return render(md, '', src)
}

/** renderMarkdown for an issue's text: the images pasted into it are shown,
 *  and its files download. */
export function renderAttachedMarkdown(src: string): string {
  return render(mdAttach, '\0a', src).join('')
}

function render(m: Marked, tag: string, src: string): string[] {
  void mathReady.value
  void diagramsDrawn.value
  // Diagrams are drawn in the theme's colors.
  const key = tag + shownTheme.value + '\0' + src
  const hit = cache.get(key)
  if (hit) return hit
  waiting = false
  const out: string[] = []
  let fold = false
  for (const t of m.lexer(src)) {
    const html = m.parser([t])
    if (!html) continue
    // A folded part may go on over the blocks after it: from the first one
    // on, all is one block.
    if (fold) out[out.length - 1] += html
    else out.push(html)
    fold ||= /<(details|summary)/.test(html)
  }
  if (src.length < 20000 && !waiting) {
    if (cache.size > 400) cache.clear()
    cache.set(key, out)
  }
  return out
}
