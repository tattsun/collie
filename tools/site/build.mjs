// Builds the docs site (GitHub Pages): the README and docs/, one HTML page
// per Markdown file at the same path (README.md → index.html), rendered as
// Collie's Help screen renders them (web/src/docmd.ts).
//
//   mise run site               # into _site/
//   node tools/site/build.mjs [out]
//
// It needs web/node_modules (npm ci in web/) and a Node that runs
// TypeScript as it is (the one mise pins).
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { dirOf, esc, joinPath, languageLine, renderDoc } from '../../web/src/docmd.ts'

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '../..')
const out = path.resolve(process.argv[2] || path.join(root, '_site'))
const REPO = 'https://github.com/tattsun/collie'

const words = {
  en: {
    manual: 'User manual',
    reference: 'Reference',
    setup: 'Setup',
    contents: 'Contents',
    onThisPage: 'On this page',
    other: '日本語',
    callouts: { note: 'Note', tip: 'Tip', important: 'Important', warning: 'Warning', caution: 'Caution' },
    copy: 'Copy',
    copied: 'Copied',
  },
  ja: {
    manual: 'ユーザーマニュアル',
    reference: 'リファレンス',
    setup: 'セットアップ',
    contents: '目次',
    onThisPage: 'このページの内容',
    other: 'English',
    callouts: { note: 'メモ', tip: 'ヒント', important: '重要', warning: '警告', caution: '注意' },
    copy: 'コピー',
    copied: 'コピーしました',
  },
}

const read = (p) => fs.readFileSync(path.join(root, p), 'utf8')
const exists = (p) => fs.existsSync(path.join(root, p))
const mdIn = (dir) =>
  fs
    .readdirSync(path.join(root, dir))
    .filter((f) => f.endsWith('.md'))
    .map((f) => joinPath(dir, f))
    .sort()

const pages = ['README.md', 'README.ja.md', ...mdIn('docs'), ...(exists('docs/manual') ? mdIn('docs/manual') : [])]
const langOf = (p) => (p.endsWith('.ja.md') ? 'ja' : 'en')
/** The other language's page of p, if there is one. */
const otherOf = (p) => {
  const q = p.endsWith('.ja.md') ? p.replace(/\.ja\.md$/, '.md') : p.replace(/\.md$/, '.ja.md')
  return pages.includes(q) ? q : null
}
/** Where a page goes in the site. */
const htmlOf = (p) => p.replace(/(^|\/)README(\.ja)?\.md$/, '$1index$2.html').replace(/\.md$/, '.html')
/** A path from the folder of `from` (a site path) to `to`. */
const rel = (from, to) => path.posix.relative(dirOf(from) || '.', to) || path.posix.basename(to)
const titleOf = (src, def) => /^#\s+(.+?)\s*#*\s*$/m.exec(src)?.[1].replace(/[*_`]/g, '') || def

/** The manual's chapters, in the order its contents page lists them. */
function chapters(lang) {
  const index = lang === 'ja' ? 'docs/manual/README.ja.md' : 'docs/manual/README.md'
  if (!pages.includes(index)) return []
  const seen = new Set()
  const list = []
  for (const m of read(index).matchAll(/\]\(([a-z0-9-]+(?:\.ja)?\.md)\)/g)) {
    const p = joinPath('docs/manual', m[1])
    if (seen.has(p) || !pages.includes(p) || langOf(p) !== lang) continue
    seen.add(p)
    list.push({ page: p, title: titleOf(read(p), p) })
  }
  return list
}

const problems = []
const copied = new Set()

function options(page) {
  const lang = langOf(page)
  const dir = dirOf(page)
  const site = htmlOf(page)
  const resolve = (href) => {
    const [f, frag] = href.split('#', 2)
    const hash = frag ? '#' + frag : ''
    if (!f) return hash
    const p = joinPath(dir, f)
    if (p.startsWith('..')) return null
    if (pages.includes(p)) return rel(site, htmlOf(p)) + hash
    if (p.endsWith('.md') && !exists(p)) problems.push(`${page}: no ${p}`)
    if (/\.(png|webp|gif|jpe?g|svg)$/i.test(p) && exists(p)) {
      copied.add(p)
      return rel(site, p)
    }
    // Another file of the repository: on GitHub.
    const kind = exists(p) && fs.statSync(path.join(root, p)).isDirectory() ? 'tree' : 'blob'
    return `${REPO}/${kind}/main/${p}${hash}`
  }
  return {
    html: true,
    copy: words[lang].copy,
    callouts: words[lang].callouts,
    // The READMEs are the front page and the manual's contents.
    toc: /(^|\/)README(\.ja)?\.md$/.test(page) ? undefined : words[lang].onThisPage,
    link(href) {
      if (/^[a-z][a-z0-9+.-]*:/i.test(href)) return /^(https?:|mailto:)/i.test(href) ? { href, external: !href.startsWith(REPO + '/') } : null
      const to = resolve(href)
      return to === null ? null : { href: to, external: to.startsWith('http') }
    },
    image(src) {
      if (/^https?:/i.test(src)) return src
      return resolve(src)
    },
  }
}

/** Raw HTML in the README and docs (<picture>, <img>) points at images too. */
function copyHTMLImages(page, src) {
  for (const m of src.matchAll(/(?:src|srcset)="([^":]+)"/g)) {
    const p = joinPath(dirOf(page), m[1])
    if (exists(p)) copied.add(p)
    else problems.push(`${page}: no ${p}`)
  }
}

function layout(page, title, body) {
  const lang = langOf(page)
  const w = words[lang]
  const site = htmlOf(page)
  const href = (p) => rel(site, htmlOf(p))
  const pick = (en) => (lang === 'ja' && pages.includes(en.replace(/\.md$/, '.ja.md')) ? en.replace(/\.md$/, '.ja.md') : en)
  const other = otherOf(page)
  const chs = page.startsWith('docs/manual/') ? chapters(lang) : []
  const nav = chs.length
    ? `<nav class="toc" aria-label="${esc(w.contents)}"><details open><summary>${esc(w.contents)}</summary><ol>${chs
        .map((c) => `<li${c.page === page ? ' class="on"' : ''}><a href="${esc(href(c.page))}">${esc(c.title)}</a></li>`)
        .join('')}</ol></details></nav>`
    : ''
  return `<!doctype html>
<html lang="${lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(title)}${title.startsWith('Collie') ? '' : ' · Collie'}</title>
<link rel="stylesheet" href="${esc(rel(site, 'site.css'))}">
</head>
<body>
<header class="top">
  <a class="brand" href="${esc(href(pick('README.md')))}">Collie</a>
  <nav>
    <a href="${esc(href(pick('docs/manual/README.md')))}">${esc(w.manual)}</a>
    <a href="${esc(href(pick('docs/setup.md')))}">${esc(w.setup)}</a>
    <a href="${REPO}">GitHub</a>
    ${other ? `<a class="lang" href="${esc(href(other))}" hreflang="${langOf(other)}">${esc(w.other)}</a>` : ''}
  </nav>
</header>
<div class="wrap${nav ? ' with-toc' : ''}">
${nav}
<main class="doc">
${body}
</main>
</div>
<script>
// On a phone the contents start folded, so the page comes first.
if (matchMedia('(max-width: 860px)').matches) document.querySelector('.toc details')?.removeAttribute('open')
document.addEventListener('click', (e) => {
  const b = e.target.closest('[data-copy]')
  if (!b) return
  navigator.clipboard.writeText(b.closest('.code').querySelector('code').textContent).then(() => {
    b.textContent = ${JSON.stringify(w.copied)}
    setTimeout(() => (b.textContent = ${JSON.stringify(w.copy)}), 1200)
  })
})
</script>
</body>
</html>
`
}

fs.rmSync(out, { recursive: true, force: true })
fs.mkdirSync(out, { recursive: true })
for (const page of pages) {
  const src = read(page)
  copyHTMLImages(page, src)
  const body = renderDoc(src.replace(languageLine, ''), options(page))
  const file = path.join(out, htmlOf(page))
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, layout(page, titleOf(src, 'Collie'), body))
}
for (const p of copied) {
  fs.mkdirSync(path.dirname(path.join(out, p)), { recursive: true })
  fs.copyFileSync(path.join(root, p), path.join(out, p))
}
fs.copyFileSync(path.join(here, 'site.css'), path.join(out, 'site.css'))
fs.writeFileSync(path.join(out, '.nojekyll'), '')
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
console.log(`built ${pages.length} pages and ${copied.size} images into ${path.relative(process.cwd(), out) || '.'}`)
