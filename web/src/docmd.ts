// Collie's own docs as HTML: the Help screen shows them with this, and the
// docs site (tools/site) is built with it. The Files tab shows Markdown
// files with it too. It imports nothing but marked, so that Node can run
// it as it is.
import { Lexer, Marked, type Token, type TokenizerAndRendererExtension, type Tokens } from 'marked'

export const esc = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')

/** The anchor GitHub gives a heading (as docs_test.go checks the links
 *  with): lower case, without punctuation and symbols (hyphens and
 *  underscores stay), spaces as hyphens. */
export function githubSlug(heading: string): string {
  const chars = Array.from(heading.toLowerCase())
  let out = ''
  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i]
    if (ch === '<' && chars[i + 1] !== '>') {
      // A tag's name and attributes aren't part of the heading's text.
      const end = chars.indexOf('>', i + 2)
      if (end > 0) {
        i = end
        continue
      }
    }
    if (ch === ' ') out += '-'
    else if (/[-_\p{L}\p{N}\p{M}\p{Pc}]/u.test(ch)) out += ch
  }
  return out
}

/** GitHub's alerts: > [!NOTE] … */
export type Callout = 'note' | 'tip' | 'important' | 'warning' | 'caution'

export interface DocOptions {
  /** Where a link leads: the address to put in, and whether it opens in a
   *  new tab. null leaves its text without a link. */
  link(href: string): { href: string; external?: boolean } | null
  /** An image's address, or null to leave the image out. */
  image(src: string): string | null
  /** Raw HTML in a page: kept as it is, or left out. */
  html: boolean
  /** The callouts' titles. */
  callouts: Record<Callout, string>
  /** The label of the code blocks' copy button (none without). */
  copy?: string
  /** The title of the page's contents, put before its first section
   *  when it has a few (none without). */
  toc?: string
  /** Put before the ids of headings and anchors, so that a page that
   *  isn't Collie's can't take the names of Collie's own elements. */
  idPrefix?: string
  /** More Markdown to understand (math). */
  extensions?: TokenizerAndRendererExtension[]
  /** A fenced block shown otherwise than as code (diagrams): its HTML, or
   *  null for the code. */
  fence?(lang: string, text: string): string | null
}

/** A page with at least this many sections gets its contents. */
const TOC_MIN = 3

/** A diagram (tools/diagrams): an SVG image. Help puts it into the page,
 *  so that it takes the theme's colors. */
export const isDiagram = (src: string) => /\.svg$/i.test(src.split(/[?#]/)[0])

const calloutMark = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(?:\n|$)/i

/** The page src as HTML. */
export function renderDoc(src: string, o: DocOptions): string {
  const seen = new Map<string, number>()
  const sections: { depth: number; id: string; html: string }[] = []
  const md = new Marked({ gfm: true, breaks: false })
  const prefix = o.idPrefix || ''
  if (o.extensions) md.use({ extensions: o.extensions })
  md.use({
    walkTokens(t: Token) {
      if (t.type !== 'blockquote') return
      const q = t as Tokens.Blockquote & { callout?: Callout }
      const first = q.tokens[0]
      if (first?.type !== 'paragraph') return
      const p = first as Tokens.Paragraph
      const m = calloutMark.exec(p.text)
      if (!m) return
      q.callout = m[1].toLowerCase() as Callout
      const rest = p.text.slice(m[0].length)
      if (rest.trim()) {
        p.text = rest
        p.raw = rest
        p.tokens = Lexer.lexInline(rest, { gfm: true })
      } else q.tokens.shift()
    },
    renderer: {
      heading(t: Tokens.Heading) {
        let id = githubSlug(t.text)
        const n = seen.get(id) || 0
        seen.set(id, n + 1)
        if (n) id += `-${n}`
        id = prefix + id
        const html = this.parser.parseInline(t.tokens)
        if (t.depth === 2 || t.depth === 3) sections.push({ depth: t.depth, id, html })
        return `<h${t.depth} id="${esc(id)}">${html}</h${t.depth}>\n`
      },
      blockquote(t: Tokens.Blockquote & { callout?: Callout }) {
        const body = this.parser.parse(t.tokens)
        if (!t.callout) return `<blockquote>\n${body}</blockquote>\n`
        return `<div class="callout callout-${t.callout}"><p class="callout-title">${esc(o.callouts[t.callout])}</p>\n${body}</div>\n`
      },
      html(t: Tokens.HTML | Tokens.Tag) {
        if (o.html) return t.text
        // An anchor of its own (<a id="…"></a>) still leads somewhere.
        const a = /^\s*<a\s+(?:id|name)="([\w-]+)"\s*>\s*(?:<\/a>)?\s*$/i.exec(t.text)
        return a ? `<span id="${esc(prefix + a[1])}"></span>` : ''
      },
      link(t: Tokens.Link) {
        const text = this.parser.parseInline(t.tokens)
        const to = o.link(t.href)
        if (!to) return text
        const title = t.title ? ` title="${esc(t.title)}"` : ''
        const ext = to.external ? ' target="_blank" rel="noopener noreferrer"' : ''
        return `<a href="${esc(to.href)}"${title}${ext}>${text}</a>`
      },
      image(t: Tokens.Image) {
        const src = o.image(t.href)
        if (!src) return esc(t.text)
        const diagram = isDiagram(src) ? ' class="diagram"' : ''
        return `<img${diagram} src="${esc(src)}" alt="${esc(t.text)}" loading="lazy">`
      },
      code(t: Tokens.Code) {
        const lang = (t.lang || '').split(/\s/)[0]
        const own = o.fence?.(lang, t.text)
        if (own != null) return own + '\n'
        const code = `<pre><code${lang ? ` class="language-${esc(lang)}"` : ''}>${esc(t.text.replace(/\n$/, ''))}</code></pre>`
        if (!o.copy) return code + '\n'
        return `<div class="code"><div class="code-bar"><span>${esc(lang)}</span><button class="copy" data-copy>${esc(o.copy)}</button></div>${code}</div>\n`
      },
    },
  })
  const html = md.parse(src, { async: false }) as string
  return o.toc ? withContents(html, sections, o) : html
}

/** html with its contents before its first section: the sections (## …),
 *  each with its subsections (### …) on a line under it. */
function withContents(html: string, sections: { depth: number; id: string; html: string }[], o: DocOptions): string {
  const top = sections.filter((s) => s.depth === 2)
  const at = html.indexOf('<h2 ')
  if (top.length < TOC_MIN || at < 0) return html
  // A heading's text, without the links and images in it.
  const text = (h: string) => h.replace(/<(?!\/?code>)[^>]*>/g, '')
  const link = (s: { id: string; html: string }) => {
    const to = o.link('#' + s.id)
    return to ? `<a href="${esc(to.href)}">${text(s.html)}</a>` : text(s.html)
  }
  let items = ''
  for (let i = 0; i < sections.length; i++) {
    const s = sections[i]
    if (s.depth !== 2) continue
    const subs: string[] = []
    for (let j = i + 1; j < sections.length && sections[j].depth === 3; j++) subs.push(link(sections[j]))
    items += `<li>${link(s)}${subs.length ? `<span class="doc-toc-sub">${subs.join('')}</span>` : ''}</li>`
  }
  const nav = `<nav class="doc-toc" aria-label="${esc(o.toc!)}"><p class="doc-toc-title">${esc(o.toc!)}</p><ol>${items}</ol></nav>\n`
  return html.slice(0, at) + nav + html.slice(at)
}

/** The folder of a path ("" at the top). */
export const dirOf = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '')

/** p from the folder dir, with . and .. resolved; a path that leaves the
 *  top keeps its leading ../ */
export function joinPath(dir: string, p: string): string {
  const out: string[] = []
  for (const part of [...(dir ? dir.split('/') : []), ...p.split('/')]) {
    if (part === '' || part === '.') continue
    if (part === '..' && out.length && out[out.length - 1] !== '..') out.pop()
    else out.push(part)
  }
  return out.join('/')
}

/** A docs page's language line ("**English** | [日本語](x.ja.md) · …"),
 *  which a reader that picks the language itself leaves out. */
export const languageLine = /^(?:\*\*English\*\*|\[English\]\([^)]*\)) \| (?:\[日本語\]\([^)]*\)|\*\*日本語\*\*).*\n?/m
