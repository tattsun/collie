// A passage someone selected in one of the agent's replies, as text that
// reads as the reply did: code keeps its lines, formulas are their TeX,
// lists and tables keep their rows. (What the browser itself gives for a
// selection has formulas twice, in pieces, and the buttons of code blocks.)
// Apart from the page: the check (scripts/reply-check.mjs) runs it on
// plain objects, so nodes are only read through the few names below.

/** What is selected, as a Range says it. */
export type Span = Pick<Range, 'startContainer' | 'startOffset' | 'endContainer' | 'endOffset' | 'commonAncestorContainer'>

const isText = (n: Node): n is Text => n.nodeType === 3
const attr = (n: Node, name: string) => (n as Element).getAttribute?.(name) ?? null
const has = (n: Node, cls: string) => ` ${attr(n, 'class') ?? ''} `.includes(` ${cls} `)
const kids = (n: Node) => Array.from(n.childNodes)
const all = (n: Node): string => (isText(n) ? n.data : kids(n).map(all).join(''))

function up(n: Node | null, is: (n: Node) => boolean): Node | null {
  while (n && !is(n)) n = n.parentNode
  return n
}

function down(n: Node, is: (n: Node) => boolean): Node | null {
  if (is(n)) return n
  for (const k of kids(n)) {
    const f = down(k, is)
    if (f) return f
  }
  return null
}

const isMath = (n: Node) => has(n, 'katex') || has(n, 'katex-display') || has(n, 'katex-error')
/** A formula's TeX, whole: half of one means nothing. */
function tex(n: Node): string {
  const src = all(down(n, (x) => x.nodeName.toLowerCase() === 'annotation') ?? n).trim()
  const d = has(n, 'katex-display') || !!up(n, (x) => has(x, 'math') || has(x, 'katex-display')) ? '$$' : '$'
  return d + src + d
}

/** Code as Markdown: fenced, or in the line where it is less than one. */
function fenced(code: string, lang = ''): string {
  code = code.replace(/^(?:[ \t]*\n)+/, '').trimEnd()
  if (!code.trim()) return ''
  if (!code.includes('\n') && !code.includes('`') && !lang) return '`' + code.trim() + '`'
  const f = '`'.repeat(Math.max(3, ...[...code.matchAll(/`+/g)].map((m) => m[0].length + 1)))
  return `${f}${lang}\n${code}\n${f}`
}

const indent = (s: string, by: string) => s.split('\n').join('\n' + by)

/** The selected part of root (all of it unless within says less), as text. */
export function passage(r: Span, within: Node): string {
  // The selected text nodes (how much of each), and the empty elements.
  const part = new Map<Node, string>()
  let on = false
  let over = false
  const mark = (n: Node) => {
    if (isText(n)) {
      if (n === r.startContainer) on = true
      const s = n.data.slice(n === r.startContainer ? r.startOffset : 0, n === r.endContainer ? r.endOffset : undefined)
      if (on && s) part.set(n, s)
      if (n === r.endContainer) over = true
      return
    }
    const list = kids(n)
    if (!list.length && on) part.set(n, '')
    for (let i = 0; i <= list.length; i++) {
      if (n === r.startContainer && i === r.startOffset) on = true
      if (n === r.endContainer && i === r.endOffset) over = true
      if (i < list.length && !over) mark(list[i])
      if (over) return
    }
  }
  mark(r.commonAncestorContainer)
  const touched = new Set<Node>()
  for (const leaf of part.keys()) for (let n: Node | null = leaf; n && !touched.has(n); n = n.parentNode) touched.add(n)

  const raw = (n: Node): string => (isText(n) ? (part.get(n) ?? '') : kids(n).map(raw).join(''))
  const some = (n: Node) => kids(n).filter((k) => touched.has(k))
  /** Whether what is selected takes in where n starts. */
  const fromStart = (n: Node) => {
    const first = down(n, (x) => isText(x) && !!x.data.trim())
    return !first || (part.has(first) && (first !== r.startContainer || !(first as Text).data.slice(0, r.startOffset).trim()))
  }

  const inline = (n: Node): string => {
    if (isText(n)) return (part.get(n) ?? '').replace(/\s+/g, ' ')
    if (isMath(n)) return tex(n)
    switch (n.nodeName.toLowerCase()) {
      case 'button':
      case 'svg':
      case 'style':
        return ''
      case 'br':
        return '\n'
      case 'input':
        return (n as HTMLInputElement).checked ? '[x] ' : '[ ] '
      case 'code': {
        const s = raw(n).trim()
        return s && !s.includes('`') ? '`' + s + '`' : s
      }
      case 'del':
        return '~~' + some(n).map(inline).join('') + '~~'
    }
    return some(n).map(inline).join('')
  }
  const block = (n: Node): string | null => {
    if (isText(n)) return null
    if (has(n, 'code')) {
      const pre = down(n, (x) => x.nodeName.toLowerCase() === 'pre')
      const bar = down(n, (x) => x.nodeName.toLowerCase() === 'span')
      // (A diagram shows as a picture: its source, whole, says what it is.)
      return pre ? fenced(has(n, 'md-diagram') ? all(pre) : raw(pre), (bar && all(bar)) || '') : ''
    }
    if (has(n, 'math')) return some(n).map(inline).join('').trim()
    switch (n.nodeName.toLowerCase()) {
      case 'pre':
        return fenced(raw(n))
      case 'ul':
      case 'ol': {
        const items = kids(n).filter((k) => k.nodeName.toLowerCase() === 'li')
        const from = Number(attr(n, 'start') ?? 1)
        return items
          .map((li, i) => {
            if (!touched.has(li)) return ''
            const m = !fromStart(li) ? '' : n.nodeName.toLowerCase() === 'ol' ? `${from + i}. ` : '- '
            return m + indent(flow(li, '\n'), ' '.repeat(m.length))
          })
          .filter((s) => s.trim())
          .join('\n')
      }
      case 'table':
      case 'thead':
      case 'tbody':
        return some(n).map(block).filter(Boolean).join('\n')
      case 'tr':
        return some(n)
          .filter((c) => !isText(c))
          .map((c) => flow(c, ' '))
          .join(' | ')
      case 'blockquote':
        return '> ' + indent(flow(n), '> ')
      case 'hr':
        return '---'
      case 'details': {
        // (Folded, only its summary is in sight.)
        const shown = some(n).filter((k) => attr(n, 'open') !== null || k.nodeName.toLowerCase() === 'summary')
        return join(shown)
      }
      case 'p':
      case 'div':
      case 'summary':
      case 'h1':
      case 'h2':
      case 'h3':
      case 'h4':
      case 'h5':
      case 'h6':
      case 'li':
      case 'td':
      case 'th':
        return flow(n)
    }
    return null
  }
  /** Nodes one after another: blocks apart, text between them as a line. */
  const join = (list: Node[], apart = '\n\n'): string => {
    const out: string[] = []
    let line = ''
    const end = () => {
      line = line.replace(/ *\n */g, '\n').replace(/ {2,}/g, ' ').trim()
      if (line) out.push(line)
      line = ''
    }
    for (const n of list) {
      const b = block(n)
      if (b === null) line += inline(n)
      else {
        end()
        if (b) out.push(b)
      }
    }
    end()
    return out.join(apart)
  }
  const flow = (n: Node, apart?: string) => join(some(n), apart)

  const at = r.commonAncestorContainer
  const math = up(at, isMath)
  if (math) return tex(up(math, (x) => has(x, 'katex-display')) ?? math)
  const pre = up(at, (x) => x.nodeName.toLowerCase() === 'pre')
  if (pre) return fenced(raw(pre))
  // From the innermost element all of it is in; of rows and items, their
  // list, which marks them. (More than the reply: only what is in it.)
  const el = up(at, (x) => x === within) ? (isText(at) ? at.parentNode! : at) : within
  return /^(ul|ol|table|thead|tbody|tr)$/i.test(el.nodeName) || has(el, 'code') || has(el, 'math') ? (block(el) ?? '') : flow(el)
}

/** A quote as the page shows it: its text without the marks of Markdown,
 *  and whether it is all code. */
export function shown(quote: string): { text: string; code: boolean } {
  let fence = ''
  let prose = false
  const out: string[] = []
  for (const l of quote.split('\n')) {
    const m = /^\s*(`{3,}|~{3,})/.exec(l)
    if (m && (!fence || (l.trim().startsWith(fence) && !l.trim().slice(m[1].length)))) {
      fence = fence ? '' : m[1]
      continue
    }
    if (fence) {
      out.push(l)
      continue
    }
    if (/^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(l) && l.includes('|')) continue // (under a table's head)
    if (l.trim()) prose = true
    out.push(
      l
        .replace(/^\s*\|(.*)\|\s*$/, (_, row: string) => row.trim())
        .replace(/^(\s*)#{1,6}\s+/, '$1')
        .replace(/\*\*(?=\S)(.+?)\*\*/g, '$1')
        .replace(/`([^`]+)`/g, '$1')
        .replace(/\[([^\]]+)\]\([^)\s]+\)/g, '$1'),
    )
  }
  const text = out.join('\n').replace(/\n{3,}/g, '\n\n').replace(/^\n+|\s+$/g, '')
  return { text, code: !!text && !prose }
}

/** The smallest part of a reply that has a quote's first words: where to
 *  go for it. None: they aren't there as they were. */
export function findPassage(root: Element, quote: string): Element | null {
  const plain = (s: string) => s.replace(/[\s`~]+/g, ' ').trim()
  // Not across formulas or cells, which the page writes otherwise.
  const runs = shown(quote)
    .text.split('\n')
    .flatMap((l) => l.replace(/^\s*(?:>\s*)*(?:[-*]|\d+\.)?\s+/, '').split(/\$[^$]*\$|\|/))
    .map((s) => plain(s).slice(0, 80).trim())
    .filter((s) => /[\p{L}\p{N}]/u.test(s))
  const want = runs.slice(0, 3).find((s) => s.length >= 6) ?? runs[0]
  if (!want) return null
  let best: Element | null = null
  for (const el of root.querySelectorAll('p, li, h1, h2, h3, h4, h5, h6, pre, tr, blockquote')) {
    if (best && !best.contains(el)) break
    if (plain(el.textContent || '').includes(want)) best = el
  }
  return best
}
