// Writes the docs' diagrams: each script in a folder of diagrams (a
// default export, see lib.mjs) becomes <name>.svg (English) and
// <name>.ja.svg (Japanese) in the images folder.
//
//   mise run diagrams                       # tools/diagrams/manual → docs/manual/images
//   node tools/diagrams/build.mjs [--check] [--only=a,b] [--preview=file.html] [scripts] [images]
//
// --check fails if an image isn't what its script draws (mise run test
// runs it). --preview also writes a page that shows every diagram in the
// light and dark themes, at a phone's width, to look them over.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { render } from './lib.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const args = process.argv.slice(2)
const check = args.includes('--check')
const preview = args.find((a) => a.startsWith('--preview='))?.slice('--preview='.length)
const only = args.find((a) => a.startsWith('--only='))?.slice('--only='.length).split(',')
const [src = path.join(here, 'manual'), out = path.join(here, '../../docs/manual/images')] = args.filter((a) => !a.startsWith('--'))

const scripts = fs
  .readdirSync(src)
  .filter((f) => f.endsWith('.mjs') && (!only || only.includes(f.replace(/\.mjs$/, ''))))
  .sort()
const problems = []
const warnings = []
const shown = []
for (const f of scripts) {
  const name = f.replace(/\.mjs$/, '')
  const def = (await import(pathToFileURL(path.join(src, f)).href)).default
  for (const lang of def.langs || ['en', 'ja']) {
    const file = path.join(out, name + (lang === 'ja' ? '.ja.svg' : '.svg'))
    const { svg, warnings: w } = render(name, def, lang)
    warnings.push(...w)
    shown.push({ name, lang, svg })
    if (check) {
      const have = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null
      if (have !== svg) problems.push(`${path.relative(process.cwd(), file)} is not what ${f} draws: run mise run diagrams`)
    } else {
      fs.mkdirSync(out, { recursive: true })
      fs.writeFileSync(file, svg)
    }
  }
}
// Images of scripts that are gone.
for (const f of !only && fs.existsSync(out) ? fs.readdirSync(out) : []) {
  const m = /^(.+?)(\.ja)?\.svg$/.exec(f)
  if (m && !scripts.includes(m[1] + '.mjs')) problems.push(`${path.relative(process.cwd(), path.join(out, f))} has no script in ${path.relative(process.cwd(), src)}`)
}

if (preview) {
  const theme = (dark) =>
    dark
      ? '--bg:#111214;--panel:#1a1b1f;--border:#2a2c32;--border2:#363940;--text:#e9e9eb;--dim:#a3a5ad;--faint:#888b94;--accent:#e3a857;--blue:#5aa2ff;--green:#3fb950;--amber:#f2a93b;--red:#f26d6d;--claude:#e08a68;--codex:#3cc6a0;--antigravity:#9fa8ff;--opencode:#d39af0;color-scheme:dark'
      : '--bg:#f7f7f5;--panel:#ffffff;--border:#e2e2de;--border2:#d3d3ce;--text:#1c1c1e;--dim:#52545b;--faint:#696b72;--accent:#956000;--blue:#095dca;--green:#057c27;--amber:#8d5704;--red:#b9272d;--claude:#a54523;--codex:#047055;--antigravity:#3846b8;--opencode:#8436a8;color-scheme:light'
  const cell = (s, dark) => `<div class="cell" style="${theme(dark)}">${s.svg.replace(/^<svg /, '<svg style="width:100%;height:auto" ')}</div>`
  const html = `<!doctype html><meta charset="utf-8"><title>Diagrams</title>
<style>body{margin:0;padding:16px;font:14px system-ui;background:#888}h2{margin:24px 0 8px;font-size:15px}.row{display:flex;gap:16px;flex-wrap:wrap}.cell{width:328px;padding:16px;background:var(--bg)}</style>
${shown.map((s) => `<h2 id="${s.name}-${s.lang}">${s.name} · ${s.lang}</h2><div class="row">${cell(s, false)}${cell(s, true)}</div>`).join('\n')}`
  fs.writeFileSync(preview, html)
}

for (const w of warnings) console.warn('warning: ' + w)
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
if (!check) console.log(`wrote ${shown.length} diagrams into ${path.relative(process.cwd(), out) || '.'}`)
