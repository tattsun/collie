// The docs' diagrams, drawn as SVG from small scripts: one script per
// diagram, both languages from it (tools/diagrams/build.mjs writes them).
//
// The colors are Collie's own theme tokens (--text, --panel, --blue …),
// with fallbacks for where the SVG is shown as an image (GitHub, the docs
// site): light, or dark with prefers-color-scheme. Help puts the SVG into
// the page, so a diagram there takes the colors of the theme the user
// chose. Everything is a class prefixed dg-, since a <style> in an SVG put
// into a page applies to the whole page; and there are no ids (arrowheads
// are drawn, not markers), so two diagrams on one page don't clash.
//
// Phone first: diagrams are about 360 wide, so that the text stays
// readable on a phone's screen without zooming.

const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

const FONT = `-apple-system, BlinkMacSystemFont, 'Segoe UI', 'Hiragino Sans', 'Hiragino Kaku Gothic ProN', 'Noto Sans JP', 'Noto Sans', system-ui, sans-serif`
const MONO = `ui-monospace, 'SF Mono', Menlo, Consolas, 'Noto Sans Mono CJK JP', monospace`

/** The theme tokens a diagram uses, with Light's and Dark's colors. */
const TOKENS = {
  panel: ['--panel', '#ffffff', '#1a1b1f'],
  border: ['--border', '#e2e2de', '#2a2c32'],
  line: ['--border2', '#d3d3ce', '#363940'],
  text: ['--text', '#1c1c1e', '#e9e9eb'],
  dim: ['--dim', '#52545b', '#a3a5ad'],
  faint: ['--faint', '#696b72', '#888b94'],
  accent: ['--accent', '#956000', '#e3a857'],
  blue: ['--blue', '#095dca', '#5aa2ff'],
  green: ['--green', '#057c27', '#3fb950'],
  amber: ['--amber', '#8d5704', '#f2a93b'],
  red: ['--red', '#b9272d', '#f26d6d'],
  claude: ['--claude', '#a54523', '#e08a68'],
  codex: ['--codex', '#047055', '#3cc6a0'],
  antigravity: ['--antigravity', '#3846b8', '#9fa8ff'],
  opencode: ['--opencode', '#8436a8', '#d39af0'],
}
export const TONES = ['accent', 'blue', 'green', 'amber', 'red', 'claude', 'codex', 'antigravity', 'opencode']

function style() {
  const vars = (i) =>
    Object.entries(TOKENS)
      .map(([k, [v, light, dark]]) => `--dg-${k}:var(${v},${i ? dark : light});`)
      .join('')
  const tones = TONES.map(
    (t) =>
      `.dg .dg-${t}{--dg-tone:var(--dg-${t})}` +
      `.dg .dg-box.dg-${t},.dg .dg-pill.dg-${t}{fill:color-mix(in srgb,var(--dg-${t}) 13%,var(--dg-panel));stroke:color-mix(in srgb,var(--dg-${t}) 60%,var(--dg-panel))}` +
      `.dg .dg-group.dg-${t}{fill:color-mix(in srgb,var(--dg-${t}) 5%,var(--dg-panel));stroke:color-mix(in srgb,var(--dg-${t}) 45%,var(--dg-panel))}`,
  ).join('')
  return (
    `.dg{${vars(0)}font-family:var(--font,${FONT})}` +
    `@media (prefers-color-scheme:dark){.dg{${vars(1)}}}` +
    `.dg .dg-canvas{fill:var(--dg-panel);stroke:var(--dg-border)}` +
    `.dg text{fill:var(--dg-text);font-size:13px}` +
    `.dg .dg-b{font-weight:600}` +
    `.dg .dg-dim{fill:var(--dg-dim)}` +
    `.dg .dg-s{font-size:11.5px}` +
    `.dg .dg-xs{font-size:10.5px}` +
    `.dg .dg-l{font-size:14.5px}` +
    `.dg .dg-mono{font-family:var(--mono,${MONO});font-size:11.5px}` +
    `.dg .dg-ink{fill:var(--dg-tone,var(--dg-text))}` +
    `.dg .dg-halo{paint-order:stroke;stroke:var(--dg-panel);stroke-width:4px;stroke-linejoin:round}` +
    `.dg .dg-box{fill:color-mix(in srgb,var(--dg-text) 4%,var(--dg-panel));stroke:var(--dg-line);stroke-width:1.2}` +
    `.dg .dg-box.dg-ghost{fill:none;stroke-dasharray:4 3}` +
    `.dg .dg-group{fill:color-mix(in srgb,var(--dg-text) 2.5%,var(--dg-panel));stroke:var(--dg-line);stroke-width:1.2;stroke-dasharray:5 4}` +
    `.dg .dg-pill{fill:color-mix(in srgb,var(--dg-text) 7%,var(--dg-panel));stroke:var(--dg-line);stroke-width:1}` +
    `.dg .dg-line{fill:none;stroke:var(--dg-tone,var(--dg-faint));stroke-width:1.6;stroke-linecap:round;stroke-linejoin:round}` +
    `.dg .dg-line.dg-dash{stroke-dasharray:5 4}` +
    `.dg .dg-head{fill:var(--dg-tone,var(--dg-faint))}` +
    `.dg .dg-icon{fill:none;stroke:var(--dg-tone,var(--dg-dim));stroke-width:1.6;stroke-linecap:round;stroke-linejoin:round}` +
    `.dg .dg-dot{fill:var(--dg-tone,var(--dg-dim))}` +
    `.dg .dg-num{fill:var(--dg-tone,var(--dg-accent))}` +
    `.dg .dg-num-t{fill:var(--dg-panel);font-weight:700;font-size:12px}` +
    tones
  )
}

// ---------------------------------------------------------------- text

/** About how wide s is at size px: good enough to warn about text that
 *  doesn't fit (the fonts differ from one device to the next). */
export function textWidth(s, size = 13, bold = false) {
  let w = 0
  for (const ch of String(s)) {
    const c = ch.codePointAt(0)
    if (c >= 0x2e80 || (c >= 0x3000 && c <= 0x30ff) || (c >= 0xff00 && c <= 0xffef)) w += 1
    else if (ch === ' ') w += 0.28
    else if (/[il.,:;'|!]/.test(ch)) w += 0.27
    else if (/[A-Z0-9@#%&mwMW]/.test(ch)) w += /[mwMW@%]/.test(ch) ? 0.85 : 0.64
    else w += 0.52
  }
  return w * size * (bold ? 1.06 : 1)
}

const classOf = (...c) => c.filter(Boolean).join(' ')

// ---------------------------------------------------------------- icons

/** Icons, drawn in a 20×20 box. */
const ICONS = {
  phone: '<rect x="5.5" y="1.5" width="9" height="17" rx="2"/><path d="M9 15.5h2"/>',
  laptop: '<rect x="3" y="4" width="14" height="9.5" rx="1.5"/><path d="M1 16.5h18"/>',
  server: '<rect x="2.5" y="3" width="15" height="6" rx="1.5"/><rect x="2.5" y="11" width="15" height="6" rx="1.5"/><path d="M6 6h.01M6 14h.01"/>',
  box: '<path d="M10 1.8 17.5 6v8L10 18.2 2.5 14V6z"/><path d="M2.5 6 10 10.2 17.5 6M10 10.2v8"/>',
  folder: '<path d="M2 5.5a1.5 1.5 0 0 1 1.5-1.5h4l2 2h7A1.5 1.5 0 0 1 18 7.5v8a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 2 15.5z"/>',
  user: '<circle cx="10" cy="6.5" r="3.5"/><path d="M3 18c.8-3.6 3.6-5.5 7-5.5s6.2 1.9 7 5.5"/>',
  users: '<circle cx="7.5" cy="7" r="3"/><path d="M2 17.5c.6-3 2.7-4.6 5.5-4.6s4.9 1.6 5.5 4.6"/><path d="M13 4.3a3 3 0 0 1 0 5.4M15 12.9c1.6.5 2.7 2 3 4.6"/>',
  bell: '<path d="M5 8a5 5 0 0 1 10 0c0 5 2 6 2 6H3s2-1 2-6"/><path d="M8.5 17a1.6 1.6 0 0 0 3 0"/>',
  branch: '<circle cx="5.5" cy="4" r="2"/><circle cx="5.5" cy="16" r="2"/><circle cx="14.5" cy="6.5" r="2"/><path d="M5.5 6v8M14.5 8.5c0 3.5-9 2.5-9 5.5"/>',
  lock: '<rect x="4" y="9" width="12" height="9" rx="1.5"/><path d="M6.5 9V6.5a3.5 3.5 0 0 1 7 0V9"/>',
  globe: '<circle cx="10" cy="10" r="8"/><path d="M2 10h16M10 2c2.5 2.4 3.5 5 3.5 8s-1 5.6-3.5 8c-2.5-2.4-3.5-5-3.5-8s1-5.6 3.5-8"/>',
  home: '<path d="M3 9.5 10 3l7 6.5"/><path d="M5 8v9h10V8"/><path d="M8.5 17v-4.5h3V17"/>',
  clock: '<circle cx="10" cy="10" r="8"/><path d="M10 5.5V10l3 2"/>',
  spark: '<path d="M10 2.5c.6 3.8 2.3 6 6 7.5-3.7 1.5-5.4 3.7-6 7.5-.6-3.8-2.3-6-6-7.5 3.7-1.5 5.4-3.7 6-7.5z"/>',
  check: '<path d="m4 10.5 4 4 8-9"/>',
  x: '<path d="m5 5 10 10M15 5 5 15"/>',
  chat: '<path d="M3 4.5h14v9H8l-4 3.5v-3.5H3z"/>',
  key: '<circle cx="6.5" cy="13.5" r="3.5"/><path d="m9 11 7.5-7.5M14 6l2 2M12 8l1.5 1.5"/>',
  doc: '<path d="M5 2h7l4 4v12H5z"/><path d="M12 2v4h4M8 10h5M8 13.5h5"/>',
  gear: '<circle cx="10" cy="10" r="2.6"/><path d="M10 1.8v2.4M10 15.8v2.4M1.8 10h2.4M15.8 10h2.4M4.2 4.2l1.7 1.7M14.1 14.1l1.7 1.7M4.2 15.8l1.7-1.7M14.1 5.9l1.7-1.7"/>',
  play: '<path d="M6 3.5v13l10.5-6.5z"/>',
  eye: '<path d="M1.5 10S4.5 4 10 4s8.5 6 8.5 6-3 6-8.5 6S1.5 10 1.5 10z"/><circle cx="10" cy="10" r="2.5"/>',
  merge: '<circle cx="5" cy="4" r="2"/><circle cx="5" cy="16" r="2"/><circle cx="15" cy="16" r="2"/><path d="M5 6v8M5 6c0 5 10 3 10 8"/>',
  cloud: '<path d="M5.5 16h9a3.5 3.5 0 0 0 .3-7A5 5 0 0 0 5.2 8.2 3.9 3.9 0 0 0 5.5 16z"/>',
  shield: '<path d="M10 2 3.5 4.5V10c0 4 3 6.8 6.5 8 3.5-1.2 6.5-4 6.5-8V4.5z"/>',
  terminal: '<rect x="2" y="3.5" width="16" height="13" rx="1.5"/><path d="m5.5 8 3 2.5-3 2.5M10.5 13h4"/>',
  issue: '<circle cx="10" cy="10" r="7.5"/><circle cx="10" cy="10" r="1.5"/>',
  pr: '<circle cx="5" cy="4" r="2"/><circle cx="5" cy="16" r="2"/><circle cx="15" cy="16" r="2"/><path d="M5 6v8M15 14V8a2 2 0 0 0-2-2H9.5M11.5 4 9.5 6l2 2"/>',
}

// ---------------------------------------------------------------- drawing

/**
 * The drawing surface handed to a diagram's draw(). Coordinates are in the
 * diagram's own units (its width is about 360); every shape returns where
 * it is, with the points to connect arrows to.
 */
export class Drawing {
  constructor(name, width, height, lang) {
    this.name = name
    this.width = width
    this.height = height
    this.lang = lang
    this.parts = []
    this.warnings = []
  }

  /** The text for this diagram's language: L('English', '日本語'). */
  L = (en, ja) => (this.lang === 'ja' ? (ja ?? en) : (en ?? ja))

  warn(msg) {
    this.warnings.push(`${this.name} (${this.lang}): ${msg}`)
  }

  /** Lines of text: '\n' starts a new one. */
  text(x, y, s, o = {}) {
    const { size = 13, bold = false, dim = false, tone, anchor = 'start', lh = 1.32, cls = '', halo = false, maxWidth, baseline = 'top' } = o
    const lines = String(s).split('\n')
    const sizeCls = size >= 14.5 ? 'dg-l' : size <= 10.5 ? 'dg-xs' : size <= 11.5 ? 'dg-s' : ''
    const c = classOf(sizeCls, bold && 'dg-b', dim && 'dg-dim', tone && `dg-${tone} dg-ink`, halo && 'dg-halo', cls)
    const step = size * lh
    // y is the top of the first line (or, with baseline 'middle', the middle of the block).
    let y0 = baseline === 'middle' ? y - (step * (lines.length - 1)) / 2 + size * 0.36 : y + size * 0.9
    const out = []
    lines.forEach((line, i) => {
      if (maxWidth && textWidth(line, size, bold) > maxWidth + 1) this.warn(`"${line}" is wider than ${maxWidth}`)
      out.push(`<text x="${r(x)}" y="${r(y0 + i * step)}"${anchor !== 'start' ? ` text-anchor="${anchor}"` : ''}${c ? ` class="${c}"` : ''}>${esc(line)}</text>`)
    })
    this.parts.push(out.join(''))
    const w = Math.max(...lines.map((l) => textWidth(l, size, bold)))
    return { w, h: step * lines.length }
  }

  /** A box with a title and, under it, smaller dimmed text. */
  box(x, y, w, h, o = {}) {
    const { title = '', sub = '', tone, ghost = false, rx = 9, icon, align = 'center', size = 13, subSize = 11.5, mono = false } = o
    this.parts.push(`<rect x="${r(x)}" y="${r(y)}" width="${r(w)}" height="${r(h)}" rx="${rx}" class="${classOf('dg-box', tone && `dg-${tone}`, ghost && 'dg-ghost')}"/>`)
    const pad = icon ? 34 : 10
    const titleLines = title ? String(title).split('\n').length : 0
    const subLines = sub ? String(sub).split('\n').length : 0
    const block = titleLines * size * 1.3 + (subLines ? 3 + subLines * subSize * 1.32 : 0)
    let ty = y + (h - block) / 2
    const left = align === 'left'
    const tx = left ? x + pad : x + w / 2 + (icon ? 12 : 0)
    const room = w - (left ? pad + 8 : icon ? 2 * 34 : 16)
    if (icon) this.icon(icon, left ? x + 9 : x + w / 2 - (Math.max(textWidth(title, size, true), textWidth(sub, subSize)) / 2) - 14, y + h / 2 - 10, { tone })
    if (title) {
      this.text(tx, ty, title, { size, bold: true, anchor: left ? 'start' : 'middle', lh: 1.3, maxWidth: room, tone: undefined })
      ty += titleLines * size * 1.3 + 3
    }
    if (sub) this.text(tx, ty, sub, { size: subSize, dim: true, anchor: left ? 'start' : 'middle', maxWidth: room, cls: mono ? 'dg-mono' : '' })
    return anchors(x, y, w, h)
  }

  /** A dashed region around boxes, with its label at the top left. */
  group(x, y, w, h, o = {}) {
    const { label = '', tone, icon, rx = 12 } = o
    this.parts.push(`<rect x="${r(x)}" y="${r(y)}" width="${r(w)}" height="${r(h)}" rx="${rx}" class="${classOf('dg-group', tone && `dg-${tone}`)}"/>`)
    if (label) {
      let lx = x + 10
      if (icon) {
        this.icon(icon, x + 8, y + 7, { tone, size: 16 })
        lx += 20
      }
      this.text(lx, y + 8, label, { size: 11.5, bold: true, tone: tone || undefined, dim: !tone, maxWidth: w - (lx - x) - 8 })
    }
    return anchors(x, y, w, h)
  }

  /** A small rounded label; x is its center unless anchor says otherwise. */
  pill(x, y, s, o = {}) {
    const { tone, size = 11, anchor = 'middle', pad = 7, h = size + 9, icon } = o
    const iw = icon ? 15 : 0
    const w = textWidth(s, size, true) + 2 * pad + iw
    const left = anchor === 'middle' ? x - w / 2 : anchor === 'end' ? x - w : x
    this.parts.push(`<rect x="${r(left)}" y="${r(y)}" width="${r(w)}" height="${r(h)}" rx="${r(h / 2)}" class="${classOf('dg-pill', tone && `dg-${tone}`)}"/>`)
    if (icon) this.icon(icon, left + pad - 2, y + (h - 13) / 2, { tone, size: 13 })
    this.text(left + pad + iw + (w - 2 * pad - iw) / 2, y + h / 2, s, { size, bold: true, anchor: 'middle', baseline: 'middle', tone, cls: size <= 11 ? 'dg-s' : '' })
    return anchors(left, y, w, h)
  }

  /** A numbered circle. */
  num(cx, cy, n, o = {}) {
    const { tone, rad = 9 } = o
    this.parts.push(`<circle cx="${r(cx)}" cy="${r(cy)}" r="${rad}" class="${classOf('dg-num', tone && `dg-${tone}`)}"/>`)
    this.parts.push(`<text x="${r(cx)}" y="${r(cy + 4.2)}" text-anchor="middle" class="dg-num-t">${esc(n)}</text>`)
  }

  dot(cx, cy, o = {}) {
    const { tone, rad = 3.5 } = o
    this.parts.push(`<circle cx="${r(cx)}" cy="${r(cy)}" r="${rad}" class="${classOf('dg-dot', tone && `dg-${tone}`)}"/>`)
  }

  icon(name, x, y, o = {}) {
    const { tone, size = 20 } = o
    if (!ICONS[name]) throw new Error(`no icon ${name}`)
    const k = size / 20
    this.parts.push(`<g transform="translate(${r(x)} ${r(y)})${k !== 1 ? ` scale(${r(k, 1000)})` : ''}" class="${classOf('dg-icon', tone && `dg-${tone}`)}"${k !== 1 ? ` style="stroke-width:${r(1.6 / k, 100)}"` : ''}>${ICONS[name]}</g>`)
  }

  /**
   * An arrow along points ([x, y] pairs), with rounded corners. head: at
   * the 'end' (default), 'start', 'both' or 'none'. label: text at the
   * middle of segment labelAt (default the longest), on the side `side`.
   */
  arrow(points, o = {}) {
    const { tone, dash = false, head = 'end', label, labelAt, labelPos = 0.5, labelDx = 0, labelDy = 0, labelAnchor, corner = 7 } = o
    const pts = points.map(([x, y]) => [x, y])
    const HL = 7.5
    const shorten = (a, b) => {
      // Moves b towards a by the head's length.
      const dx = b[0] - a[0], dy = b[1] - a[1]
      const len = Math.hypot(dx, dy) || 1
      return [b[0] - (dx / len) * (HL - 1), b[1] - (dy / len) * (HL - 1)]
    }
    const heads = []
    if (head === 'end' || head === 'both') {
      const n = pts.length
      heads.push([pts[n - 2], pts[n - 1]])
      pts[n - 1] = shorten(pts[n - 2], pts[n - 1])
    }
    if (head === 'start' || head === 'both') {
      heads.push([points[1], points[0]])
      pts[0] = shorten(pts[1], pts[0])
    }
    this.parts.push(`<path d="${roundPath(pts, corner)}" class="${classOf('dg-line', dash && 'dg-dash', tone && `dg-${tone}`)}"/>`)
    for (const [a, b] of heads) {
      const dx = b[0] - a[0], dy = b[1] - a[1]
      const len = Math.hypot(dx, dy) || 1
      const ux = dx / len, uy = dy / len
      const bx = b[0] - ux * HL, by = b[1] - uy * HL
      const W = 4.6
      this.parts.push(`<path d="M${r(b[0])} ${r(b[1])}L${r(bx - uy * W)} ${r(by + ux * W)}L${r(bx + uy * W)} ${r(by - ux * W)}Z" class="${classOf('dg-head', tone && `dg-${tone}`)}"/>`)
    }
    if (label) {
      let seg = labelAt
      if (seg === undefined) {
        let best = -1
        for (let i = 0; i < points.length - 1; i++) {
          const l = Math.hypot(points[i + 1][0] - points[i][0], points[i + 1][1] - points[i][1])
          if (l > best) (best = l), (seg = i)
        }
      }
      const [a, b] = [points[seg], points[seg + 1]]
      const mx = a[0] + (b[0] - a[0]) * labelPos + labelDx
      const my = a[1] + (b[1] - a[1]) * labelPos + labelDy
      const vertical = Math.abs(b[0] - a[0]) < Math.abs(b[1] - a[1])
      this.text(vertical && !labelAnchor ? mx + 8 : mx, my, label, {
        size: 11.5,
        anchor: labelAnchor || (vertical ? 'start' : 'middle'),
        baseline: 'middle',
        dim: !tone,
        tone,
        halo: true,
      })
    }
  }

  /** An arrow from a to b that goes vertically first, then across, then down (or 'h': across first). */
  elbow(a, b, o = {}) {
    const { first = 'v', at = 0.5 } = o
    if (first === 'v') {
      const my = a[1] + (b[1] - a[1]) * at
      return this.arrow([a, [a[0], my], [b[0], my], b], o)
    }
    const mx = a[0] + (b[0] - a[0]) * at
    return this.arrow([a, [mx, a[1]], [mx, b[1]], b], o)
  }

  /** A plain line (no head). */
  line(points, o = {}) {
    return this.arrow(points, { ...o, head: 'none' })
  }

  raw(svg) {
    this.parts.push(svg)
  }

  svg(title) {
    const W = this.width, H = this.height
    return (
      `<svg xmlns="http://www.w3.org/2000/svg" class="dg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="${esc(title)}">` +
      `<title>${esc(title)}</title>` +
      `<style>${style()}</style>` +
      `<rect x="0.5" y="0.5" width="${W - 1}" height="${H - 1}" rx="14" class="dg-canvas"/>` +
      this.parts.join('\n') +
      `</svg>\n`
    )
  }
}

const r = (n, k = 10) => Math.round(n * k) / k

function anchors(x, y, w, h) {
  return {
    x, y, w, h,
    cx: x + w / 2,
    cy: y + h / 2,
    top: [x + w / 2, y],
    bottom: [x + w / 2, y + h],
    left: [x, y + h / 2],
    right: [x + w, y + h / 2],
    /** A point on the top or bottom edge, f of the way across. */
    at: (side, f = 0.5) =>
      side === 'top' ? [x + w * f, y] : side === 'bottom' ? [x + w * f, y + h] : side === 'left' ? [x, y + h * f] : [x + w, y + h * f],
  }
}

/** A path through pts with its corners rounded. */
function roundPath(pts, rad) {
  if (pts.length < 3 || !rad) return 'M' + pts.map(([x, y]) => `${r(x)} ${r(y)}`).join('L')
  let d = `M${r(pts[0][0])} ${r(pts[0][1])}`
  for (let i = 1; i < pts.length - 1; i++) {
    const [px, py] = pts[i - 1], [x, y] = pts[i], [nx, ny] = pts[i + 1]
    const l1 = Math.hypot(x - px, y - py), l2 = Math.hypot(nx - x, ny - y)
    const k = Math.min(rad, l1 / 2, l2 / 2)
    const ax = x - ((x - px) / (l1 || 1)) * k, ay = y - ((y - py) / (l1 || 1)) * k
    const bx = x + ((nx - x) / (l2 || 1)) * k, by = y + ((ny - y) / (l2 || 1)) * k
    d += `L${r(ax)} ${r(ay)}Q${r(x)} ${r(y)} ${r(bx)} ${r(by)}`
  }
  const [lx, ly] = pts[pts.length - 1]
  return d + `L${r(lx)} ${r(ly)}`
}

/**
 * Draws a diagram in a language. def is a diagram script's default export:
 * { width, height, title: L => string, draw(d, L) }.
 */
export function render(name, def, lang) {
  const d = new Drawing(name, def.width, def.height, lang)
  def.draw(d, d.L)
  const title = typeof def.title === 'function' ? def.title(d.L) : def.title || name
  return { svg: d.svg(title), warnings: d.warnings }
}
