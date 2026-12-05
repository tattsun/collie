import { t as tr } from './i18n'
import { Marked, type RendererObject, type Tokens } from 'marked'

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

const md = new Marked({ gfm: true, breaks: true })
const mdAttach = new Marked({ gfm: true, breaks: true })
const renderer: RendererObject = {
  // Raw HTML from the model is shown as text, never interpreted.
  html(t: Tokens.HTML | Tokens.Tag) {
    return esc(t.text)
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
    return `<div class="code"><div class="code-bar"><span>${esc(lang)}</span><button class="copy" data-copy>${tr('Copy')}</button></div><pre><code>${esc(t.text)}</code></pre></div>`
  },
}
md.use({ renderer })
mdAttach.use({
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

const cache = new Map<string, string>()

export function renderMarkdown(src: string): string {
  return render(md, '', src)
}

/** renderMarkdown for an issue's text: the images pasted into it are shown,
 *  and its files download. */
export function renderAttachedMarkdown(src: string): string {
  return render(mdAttach, '\0a', src)
}

function render(m: Marked, tag: string, src: string): string {
  const key = tag + src
  const hit = cache.get(key)
  if (hit !== undefined) return hit
  const out = m.parse(src, { async: false }) as string
  if (src.length < 20000) {
    if (cache.size > 400) cache.clear()
    cache.set(key, out)
  }
  return out
}
