// Checks the color themes: every theme sets the same color tokens, the
// theme lists in src/theme.ts and public/theme-init.js match the CSS, and
// the key color pairs meet WCAG contrast (AA: 4.5 for text, 3 for focus
// rings and other UI; the high-contrast theme AAA: 7 for text).
//   node scripts/theme-check.mjs   (run from web/; -v prints every pair)
import fs from 'fs'
import path from 'path'

const web = path.resolve(import.meta.dirname, '..')
const read = (p) => fs.readFileSync(path.join(web, p), 'utf8')
const verbose = process.argv.includes('-v')
const AAA = new Set(['contrast'])

// [data-theme='id'] { --token: value; … } in styles.css and themes.css
const themes = {}
for (const file of ['src/styles.css', 'src/themes.css']) {
  for (const m of read(file).matchAll(/\[data-theme='([a-z0-9-]+)'\]\s*\{([^}]*)\}/g)) {
    const vars = {}
    for (const d of m[2].matchAll(/(--[a-z0-9-]+|color-scheme)\s*:\s*([^;]+);/g)) vars[d[1]] = d[2].trim()
    themes[m[1]] = vars
  }
}

let problems = 0
const fail = (msg) => {
  problems++
  console.log('FAIL ' + msg)
}

// Every theme sets what Dark (the default on :root) sets.
const layout = /^--(radius|font|mono|sidebar|content)$/ // on the same rule as Dark's colors, not colors
const want = Object.keys(themes.dark || {}).filter((k) => !layout.test(k))
if (want.length < 40) fail(`found only ${want.length} tokens for the dark theme`)
for (const [id, vars] of Object.entries(themes)) {
  for (const k of want) if (!(k in vars)) fail(`${id}: missing ${k}`)
  for (const k of Object.keys(vars)) if (!want.includes(k) && !layout.test(k)) fail(`${id}: ${k} is not a token of the dark theme`)
}

// The picker (src/theme.ts) and the pre-paint script list the same themes.
const listed = [...read('src/theme.ts').matchAll(/\{\s*id:\s*'([a-z0-9-]+)'/g)].map((m) => m[1])
const ids = Object.keys(themes)
for (const id of ids) if (!listed.includes(id)) fail(`theme ${id} is not offered in src/theme.ts`)
for (const id of listed) if (id !== 'system' && !ids.includes(id)) fail(`src/theme.ts offers ${id}, which has no CSS`)
const initColors = Object.fromEntries([...read('public/theme-init.js').matchAll(/'?([a-z0-9-]+)'?:\s*'(#[0-9a-f]{6})'/g)].map((m) => [m[1], m[2]]))
for (const id of ids) {
  if (initColors[id] !== themes[id]['--bg']) fail(`public/theme-init.js: ${id} is ${initColors[id]}, its --bg is ${themes[id]['--bg']}`)
}

// ---- color math
function parse(s) {
  s = s.trim()
  let m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(s)
  if (m) {
    const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join('') : m[1]
    return { r: parseInt(h.slice(0, 2), 16), g: parseInt(h.slice(2, 4), 16), b: parseInt(h.slice(4, 6), 16), a: 1 }
  }
  m = /^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)\s*(?:,\s*([\d.]+)\s*)?\)$/.exec(s)
  if (m) return { r: +m[1], g: +m[2], b: +m[3], a: m[4] === undefined ? 1 : +m[4] }
  throw new Error(`cannot read the color ${JSON.stringify(s)}`)
}
const over = (fg, bg) => ({ r: fg.r * fg.a + bg.r * (1 - fg.a), g: fg.g * fg.a + bg.g * (1 - fg.a), b: fg.b * fg.a + bg.b * (1 - fg.a), a: 1 })
const withAlpha = (c, a) => ({ ...c, a })
const channel = (v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
const lum = (c) => 0.2126 * channel(c.r) + 0.7152 * channel(c.g) + 0.0722 * channel(c.b)
const ratio = (a, b) => {
  const x = lum(a)
  const y = lum(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

// ---- the pairs
/** How strong the usage gauges' fills are: in all themes, and in the high-contrast one. */
const gaugeCSS = read('src/styles.css').match(/[^}]*\{[^}]*--gauge-low:[^}]*\}/g) || []
if (gaugeCSS.length !== 2) fail(`found ${gaugeCSS.length} rules for how strong the usage gauges are, not 2`)
for (const [id, v] of Object.entries(themes)) {
  if (want.some((k) => !(k in v))) continue
  const c = (k) => parse(v['--' + k])
  const text = AAA.has(id) ? 7 : 4.5
  const rows = []
  const check = (what, fg, bg, min) => {
    const r = ratio(fg, bg)
    rows.push([what, r, min])
    if (r < min) fail(`${id}: ${what} is ${r.toFixed(2)}:1, needs ${min}:1`)
  }
  const surfaces = ['bg', 'bg2', 'panel', 'elev', 'sel']
  // text on every surface: body, secondary, hints, links, status labels, agent names
  for (const k of ['text', 'dim', 'faint', 'accent', 'blue', 'green', 'amber', 'red', 'claude', 'codex', 'antigravity', 'opencode']) {
    for (const s of surfaces) check(`${k} on ${s}`, c(k), c(s), text)
  }
  // status pills and agent chips: text on its own tint (color-mix … 13–14%)
  for (const [k, a] of [['amber', 0.13], ['blue', 0.13], ['red', 0.13], ['claude', 0.14], ['codex', 0.14], ['antigravity', 0.14], ['opencode', 0.14]]) {
    for (const s of ['bg', 'panel']) check(`${k} on its tint over ${s}`, c(k), over(withAlpha(c(k), a), c(s)), text)
  }
  // what is open in the lists: its surface apart from the list's (--bg2),
  // and the mark at its side (accent), which must stand out by itself
  check('sel (what is open) on bg2', c('sel'), c('bg2'), 1.1)
  check('mark of what is open (accent) on sel', c('accent'), c('sel'), 3)
  // what needs me, in a list with Home's conversations (.srow.asks)
  for (const k of ['text', 'dim', 'faint', 'amber', 'red', 'blue', 'claude', 'codex', 'antigravity', 'opencode']) check(`${k} on what needs me`, c(k), over(withAlpha(c('amber'), 0.06), c('panel')), text)
  // the usage gauges at the bottom of the sidebar (.ul-fig): text over their
  // fill, as strong as styles.css has it, and over the rest; old ones are half
  // as strong, with softer text
  const gauge = over(withAlpha(c('text'), 0.1), c('bg2'))
  const strength = (k) => Number((id === 'contrast' ? gaugeCSS[1] : gaugeCSS[0]).match(new RegExp(`--gauge-${k}: (\\d+)%`))[1]) / 100
  const soft = over(withAlpha(c('dim'), 0.5), c('text'))
  const mark = over(withAlpha(c('red'), 0.3), c('text'))
  check('text on a usage gauge', c('text'), gauge, text)
  check('text on an old usage gauge', soft, gauge, text)
  for (const [k, l] of [['green', 'low'], ['amber', 'mid'], ['red', 'hi']]) {
    const fill = (a) => over(withAlpha(c(k), a), gauge)
    check(`text on a usage gauge’s ${k}`, c('text'), fill(strength(l)), text)
    check(`text on an old usage gauge’s ${k}`, soft, fill(strength(l) / 2), text)
    check(`the warning mark on a usage gauge’s ${k}`, mark, fill(strength(l)), 3)
  }
  // diff lines (on --bg in the timeline and Changes, --panel in Files)
  for (const s of ['bg', 'panel']) {
    check(`diff + on ${s}`, c('add'), over(c('add-bg'), c(s)), text)
    check(`diff - on ${s}`, c('del'), over(c('del-bg'), c(s)), text)
    check(`diff hunk on ${s}`, c('blue'), over(withAlpha(c('blue'), 0.07), c(s)), text)
  }
  // text on filled controls
  check('accent-ink on accent (primary buttons)', c('accent-ink'), c('accent'), text)
  check('amber-ink on amber (badges)', c('amber-ink'), c('amber'), text)
  check('swipe-ink on swipe', c('swipe-ink'), c('swipe'), text)
  check('swipe-ink on swipe-armed', c('swipe-ink'), c('swipe-armed'), text)
  // focus rings, toggles and status dots: non-text contrast
  for (const s of surfaces) check(`focus ring (accent) on ${s}`, c('accent'), c(s), 3)
  check('check mark (bg) on green', c('bg'), c('green'), 3)
  // syntax highlighting (files on --panel, code blocks on --bg)
  for (const s of ['panel', 'bg']) for (const k of Object.keys(v).filter((k) => k.startsWith('--hl-'))) check(`${k.slice(2)} on ${s}`, c(k.slice(2)), c(s), text)
  // terminal
  const ansi = [...v['--ansi'].split(/\s+/), ...v['--ansi-bright'].split(/\s+/)].map(parse)
  if (ansi.length !== 16) fail(`${id}: --ansi and --ansi-bright need 8 colors each`)
  check('terminal text', c('term-fg'), c('term-bg'), text)
  check('terminal selected text', c('term-fg'), c('term-sel'), text)
  check('terminal cursor', c('term-cursor'), c('term-bg'), 3)
  // black, white and bright white are meant for the other kind of background
  ansi.forEach((a, i) => [0, 7, 15].includes(i) || check(`ANSI ${i} on terminal`, a, c('term-bg'), i === 8 ? 3 : text))
  const minContrast = Number(v['--term-min-contrast'])
  if (!(minContrast >= text)) fail(`${id}: --term-min-contrast is ${v['--term-min-contrast']}, needs at least ${text}`)
  // media viewer chrome
  check('viewer text', c('viewer-fg'), c('viewer-bg'), text)
  check('viewer secondary text', c('viewer-dim'), c('viewer-bg'), text)
  check('viewer buttons', c('viewer-fg'), over(c('viewer-nav'), c('viewer-bg')), text)

  const worst = rows.reduce((a, b) => (b[1] / b[2] < a[1] / a[2] ? b : a))
  console.log(`${id.padEnd(9)} ${rows.length} pairs, closest: ${worst[0]} ${worst[1].toFixed(2)}:1 (needs ${worst[2]})`)
  if (verbose) for (const [w, r, m] of rows) console.log(`    ${r >= m ? 'ok  ' : 'FAIL'} ${r.toFixed(2).padStart(5)}  ${w}`)
}

if (problems) {
  console.log(`themes: ${problems} problem(s)`)
  process.exit(1)
}
console.log(`themes: ${ids.length} themes, all pairs meet their contrast`)
