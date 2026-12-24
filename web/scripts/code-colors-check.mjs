// Checks the colors of code blocks in Markdown (src/markdown.ts,
// src/codeColors.ts, src/highlight.ts): which languages get them, that code
// is never taken for HTML and keeps its text, that a block still being
// written waits for its end, and that a growing reply keeps the blocks it
// has. In Node, with the little of a page these files ask for.
//   node scripts/code-colors-check.mjs   (run from web/)
import assert from 'assert/strict'
import path from 'path'
import { createServer } from 'vite'

globalThis.matchMedia = () => ({ matches: false, addEventListener() {} })
globalThis.getComputedStyle = () => ({ getPropertyValue: () => '' })
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} }
globalThis.document = { hidden: false, documentElement: { dataset: {} }, querySelectorAll: () => [], addEventListener() {} }
globalThis.requestAnimationFrame = (fn) => setTimeout(fn)

const root = path.resolve(import.meta.dirname, '..')
const vite = await createServer({ root, configFile: false, logLevel: 'error', appType: 'custom', server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true, include: [] } })
const load = (f) => vite.ssrLoadModule(`/src/${f}`)
const { renderBlocks, renderMarkdown } = await load('markdown.ts')
const { languageNamed } = await load('highlight.ts')
const { effect } = await vite.ssrLoadModule('@preact/signals')

const cases = []
const check = (name, fn) => cases.push([name, fn])
const fence = (lang, code, f = '```') => `${f}${lang}\n${code}\n${f}`
const inside = (html) => /<pre><code>([\s\S]*)<\/code><\/pre>/.exec(html)[1]
/** Whether nothing in it waits for colors any more: it is kept from then on. (Longer texts never are.) */
const settled = (src) => src.length >= 20000 || renderBlocks(src) === renderBlocks(src)
/** The HTML once it has its colors, however long highlight.js takes to load. */
const colored = async (src) => {
  let html
  const stop = effect(() => void (html = renderMarkdown(src)))
  for (let i = 0; !settled(src); i++) {
    assert.ok(i < 3000, 'its colors never came')
    await new Promise((r) => setTimeout(r, 10))
  }
  stop()
  return html
}
const names = { amp: '&', lt: '<', gt: '>', quot: '"', '#39': "'" }
/** The text a browser shows for it; fails on any tag but the colors'. */
const text = (html) => {
  const rest = html.replace(/<span class="hljs-[\w -]+">|<\/span>/g, '')
  assert.ok(!/[<>"']/.test(rest), `only the colors' tags: ${rest.match(/.{0,30}[<>"'].{0,30}/)?.[0]}`)
  return rest.replace(/&(amp|lt|gt|quot|#39);/g, (_, n) => names[n])
}

check('languages by the names agents write', () => {
  const want = {
    bash: 'sh bash zsh shell Shell',
    shell: 'console shell-session',
    javascript: 'js jsx mjs javascript JavaScript node',
    typescript: 'ts tsx typescript TS',
    python: 'py python python3 Python',
    yaml: 'yml yaml YAML',
    go: 'go golang Go',
    rust: 'rs rust',
    ruby: 'rb ruby',
    cpp: 'cpp c++ C++ cc',
    csharp: 'cs c# csharp',
    xml: 'html xml svg vue',
    ini: 'toml ini',
    json: 'json jsonc json5 jsonl',
    diff: 'diff patch',
    dockerfile: 'dockerfile docker Dockerfile',
    makefile: 'make makefile',
    kotlin: 'kt kotlin',
    sql: 'sql postgresql',
  }
  for (const [lang, list] of Object.entries(want)) for (const n of list.split(' ')) assert.equal(languageNamed(n), lang, n)
})

check('… also with more after the name', () => {
  for (const s of ['go title="main.go"', 'go {1,3-5}', 'go{1,3}', 'go:main.go', 'go,ignore', 'go=', ' go ']) assert.equal(languageNamed(s), 'go', s)
})

check('no language, or one Collie doesn’t know: none guessed', () => {
  for (const s of ['', 'text', 'txt', 'plaintext', 'brainf', 'output', 'constructor', '__proto__', '{.go}', '12:15:src/a.go']) assert.equal(languageNamed(s), null, s)
})

check('known languages get colors, others stay as they were', async () => {
  assert.match(await colored(fence('go', 'func main() { return 1 }')), /<span class="hljs-keyword">func<\/span>/)
  for (const lang of ['', 'nosuch']) {
    const html = await colored(fence(lang, 'func main() { return "a" }'))
    assert.equal(inside(html), 'func main() { return &quot;a&quot; }')
    assert.ok(html.includes(`<div class="code-bar"><span>${lang}</span>`))
  }
  assert.ok((await colored(fence('Go title="main.go"', 'func a() {}'))).includes('<span>Go</span>'))
})

check('code is never HTML, and keeps its text', async () => {
  const nasty = [
    '</code></pre><img src=x onerror="alert(1)">',
    '// </span><script>alert("1")</script> \'x\' &lt;b&gt; &amp;lt; &#39; &quot;',
    '"<img onerror=\'alert(1)\'>" `</code>` \'<b>\'',
    '/* <span class="hljs-keyword" onclick="x"> */ x = `${"</pre>"}` ',
    '# <a href="javascript:alert(1)">x</a>',
    '+ <img onerror=a>',
    '- </code>',
    '<div onclick="a(\'b\')" class="hljs-x">日本語 &nbsp; 🐕</div><script>let a = "</script>"</script>',
    '\tif (a < b && c > d) {}   ',
    '',
    '$ echo "<b>" > /tmp/x',
  ].join('\n')
  const langs = 'bash c cpp csharp css dart diff dockerfile elixir go graphql haskell ini java javascript json kotlin lua makefile markdown php powershell properties protobuf python r ruby rust scala scss console sql swift typescript xml yaml'.split(' ')
  let spans = 0
  for (const lang of langs) {
    const html = await colored(fence(lang, nasty, '`````'))
    assert.equal(text(inside(html)), nasty, lang)
    spans += html.split('<span class="hljs-').length - 1
  }
  assert.ok(spans > 200, `colored (${spans})`)
})

check('a diff tells added lines from removed ones', async () => {
  const html = inside(await colored(fence('diff', '--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n same\n-old <b>\n+new <b>')))
  assert.ok(html.includes('<span class="hljs-deletion">-old &lt;b&gt;</span>'))
  assert.ok(html.includes('<span class="hljs-addition">+new &lt;b&gt;</span>'))
  assert.ok(html.includes('\n same\n'))
})

check('a block gets its colors once it is closed', async () => {
  const has = async (src) => (await colored(src)).includes('hljs-')
  assert.ok(!(await has('```go\nfunc a() {}')))
  assert.ok(!(await has('```go\nfunc a() {}\n``')))
  assert.ok(await has('```go\nfunc a() {}\n```'))
  assert.ok(await has('~~~go\nfunc a() {}\n~~~'))
  // A fence inside a longer one doesn't end it.
  assert.ok(!(await has('````go\nfunc a() {}\n```\n')))
  assert.ok(await has('````go\nfunc a() {}\n```\n````'))
  assert.ok(await has('1. One:\n\n   ```go\n   func a() {}\n   ```\n2. Two'))
  assert.ok(await has('> ```go\n> func a() {}\n> ```'))
})

check('long code stays in one color', async () => {
  const line = 'func a() { return 1 }\n'
  assert.ok((await colored(fence('go', line.repeat(900)))).includes('hljs-'))
  assert.ok(!(await colored(fence('go', line.repeat(1000)))).includes('hljs-'))
})

check('only what waits for its colors is drawn again', async () => {
  const runs = [0, 0, 0]
  const srcs = [`${fence('go', 'func a1() {}')}\n\n${fence('ts', 'const a1 = 1')}`, fence('go', 'func b1() {}'), 'No code.']
  const stops = srcs.map((s, i) => effect(() => (renderBlocks(s), void runs[i]++)))
  await colored(srcs[0])
  // (Its two blocks may get theirs one after the other.)
  const [two, one, none] = runs
  assert.ok(two >= 2 && two <= 3 && one === 2 && none === 1, String(runs))
  await colored(fence('go', 'func later() {}'))
  assert.deepEqual(runs, [two, one, none])
  stops.forEach((stop) => stop())
})

check('a reply that grows keeps the blocks it has', async () => {
  const start = `Intro.\n\n- a\n- b\n\n${fence('go', 'func g() {}')}\n\n`
  await colored(start)
  const a = renderBlocks(start + 'Some')
  const b = renderBlocks(start + 'Some more')
  assert.equal(a.length, 4)
  assert.deepEqual(a.slice(0, 3), b.slice(0, 3))
  assert.ok(a[2].includes('hljs-keyword'))
  assert.notEqual(a[3], b[3])
  assert.equal(b.join(''), renderMarkdown(start + 'Some more'))
})

check('from a folded part on, all is one block', () => {
  assert.equal(renderBlocks('A.\n\n<details><summary>More</summary>\n\nInside.\n\n</details>\n\nB.').length, 2)
  assert.equal(renderBlocks('A.\n\nIn a line <details> too.\n\nB.').length, 2)
  // (Any other tag shows as text.)
  assert.equal(renderBlocks('A.\n\n<div>\n\nB.').length, 3)
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    await fn()
  } catch (e) {
    failed++
    console.error(`✗ ${name}\n${e.message}\n`)
  }
}
await vite.close()
if (failed) process.exit(1)
console.log(`code colors: ${cases.length} checks passed`)
