// Checks the text a passage selected in a reply is quoted as, and how a
// quote is shown (src/passage.ts): code keeps its lines, formulas are
// their TeX, lists and tables keep their rows, and only what is selected
// is in it. On plain objects in place of the page's nodes
// (Vite strips the types, as not every Node can).
//   node scripts/reply-check.mjs   (run from web/)
import assert from 'assert/strict'
import fs from 'fs'
import path from 'path'
import { transformWithOxc } from 'vite'

const file = path.resolve(import.meta.dirname, '../src/passage.ts')
const { code } = await transformWithOxc(fs.readFileSync(file, 'utf8'), file, { lang: 'ts' })
const { passage, shown } = await import('data:text/javascript,' + encodeURIComponent(code))

const cases = []
const check = (name, fn) => cases.push([name, fn])

/** A node: h('p.some-class', { attr }, ...children), a string for text. */
const h = (tag, attrs, ...children) => {
  const [name, ...cls] = tag.split('.')
  const el = { nodeType: 1, nodeName: name.toUpperCase(), childNodes: [], parentNode: null, checked: !!attrs?.checked }
  const a = { ...attrs, ...(cls.length && { class: cls.join(' ') }) }
  el.getAttribute = (k) => (k in a ? String(a[k]) : null)
  for (const c of children) {
    const n = typeof c === 'string' ? { nodeType: 3, nodeName: '#text', data: c, childNodes: [], parentNode: null } : c
    n.parentNode = el
    el.childNodes.push(n)
  }
  return el
}
const md = (...children) => h('div.md.msg-text', null, ...children)
const texts = (n) => (n.nodeType === 3 ? [n] : n.childNodes.flatMap(texts))
const parents = (n) => (n ? [n, ...parents(n.parentNode)] : [])
const range = (startContainer, startOffset, endContainer, endOffset) => {
  const up = parents(startContainer)
  return { startContainer, startOffset, endContainer, endOffset, commonAncestorContainer: parents(endContainer).find((n) => up.includes(n)) }
}
/** What is quoted when the text from `from` to the end of `to` is selected. */
const from = (root, a, b = a) => {
  const list = texts(root)
  const s = list.find((t) => t.data.includes(a))
  const e = list.slice(list.indexOf(s)).find((t) => t.data.includes(b))
  assert.ok(s && e, `no ${a} … ${b}`)
  return passage(range(s, s.data.indexOf(a), e, e.data.lastIndexOf(b) + b.length), root)
}
const whole = (root) => passage(range(root, 0, root, root.childNodes.length), root)

const codeBlock = (lang, src) => h('div.code', null, h('div.code-bar', null, h('span', null, lang), h('button.copy', null, 'Copy')), h('pre', null, h('code', null, src)))
// As KaTeX writes it: for screen readers (with the TeX), then for the eye.
const katex = (tex, eye) =>
  h('span.katex', null, h('span.katex-mathml', null, h('math', null, h('semantics', null, h('mrow', null, eye), h('annotation', { encoding: 'application/x-tex' }, tex)))), h('span.katex-html', null, eye))

const reply = md(
  h('h2', null, 'Plan'),
  h('p', null, 'Use ', h('strong', null, 'one'), ' queue, call ', h('code', null, 'run()'), ' and\nwait.', h('br'), 'Then stop.'),
  codeBlock('go', 'func a() {\n\tb()\n\n\tc()\n}\n'),
  h('ul', null, '\n', h('li', null, 'A: tabs'), '\n', h('li', null, 'B: one page', h('ul', null, h('li', null, 'long'), h('li', null, 'simple'))), '\n'),
  h('ol', { start: 3 }, h('li', null, 'third'), h('li', null, h('p', null, 'fourth'))),
  h('p', null, 'The area is ', katex('\\pi r^2', 'πr2'), ' here.'),
  h('div.math', null, h('span.katex-display', null, katex('E = mc^2', 'E=mc2'))),
  h('table', null, h('thead', null, h('tr', null, h('th', null, 'Name'), h('th', null, 'Cost'))), h('tbody', null, h('tr', null, h('td', null, 'A'), h('td', null, h('code', null, '1'))), h('tr', null, h('td', null, 'B'), h('td', null, '2')))),
  h('blockquote', null, h('p', null, 'said'), h('p', null, 'before')),
  h('p', null, 'The end.'),
)

check('all of a reply', () => {
  assert.equal(
    whole(reply),
    [
      'Plan',
      'Use one queue, call `run()` and wait.\nThen stop.',
      '```go\nfunc a() {\n\tb()\n\n\tc()\n}\n```',
      '- A: tabs\n- B: one page\n  - long\n  - simple',
      '3. third\n4. fourth',
      'The area is $\\pi r^2$ here.',
      '$$E = mc^2$$',
      'Name | Cost\nA | `1`\nB | 2',
      '> said\n> \n> before',
      'The end.',
    ].join('\n\n'),
  )
})

check('some words of a paragraph, and across styles', () => {
  assert.equal(from(reply, 'queue, call'), 'queue, call')
  assert.equal(from(reply, 'one', 'run()'), 'one queue, call `run()`')
  assert.equal(from(reply, 'run'), 'run')
})

check('code: its lines and their indent, without the block’s buttons', () => {
  assert.equal(from(reply, '\tb()\n\n\tc()'), '```\n\tb()\n\n\tc()\n```')
  assert.equal(from(reply, 'func a'), '`func a`')
  assert.equal(from(reply, 'Then stop', 'b()'), 'Then stop.\n\n```go\nfunc a() {\n\tb()\n```')
  assert.equal(from(md(codeBlock('md', 'a\n```\nb\n```\n')), 'a', 'b\n```'), '````\na\n```\nb\n```\n````')
})

check('code in colors is quoted as code in one color', () => {
  // As codeColors.ts writes it: runs of a line, a comment of two lines as two.
  const run = (cls, s) => h('span.hljs-' + cls, null, s)
  const block = h('div.code', null, h('div.code-bar', null, h('span', null, 'go'), h('button.copy', null, 'Copy')), h('pre', null, h('code', null, run('keyword', 'func'), ' ', run('title', 'a'), '() {\n\t', run('comment', '/* one'), '\n', run('comment', '\ttwo */'), '\n\tb(', run('string', '"x"'), ')\n}')))
  const r = md(h('p', null, 'Then stop.'), block)
  assert.equal(whole(r), 'Then stop.\n\n```go\nfunc a() {\n\t/* one\n\ttwo */\n\tb("x")\n}\n```')
  assert.equal(from(r, '/* one', 'b('), '```\n/* one\n\ttwo */\n\tb(\n```')
  assert.equal(from(r, 'func', '() {'), '`func a() {`')
  assert.equal(from(r, 'stop', 'func'), 'stop.\n\n```go\nfunc\n```')
})

check('a list’s items are marked where their start is selected', () => {
  assert.equal(from(reply, 'one page'), 'one page')
  assert.equal(from(reply, 'tabs', 'one page'), 'tabs\n- B: one page')
  assert.equal(from(reply, 'fourth'), 'fourth')
  assert.equal(from(reply, 'third', 'fourth'), '3. third\n4. fourth')
  const tasks = md(h('ul', null, h('li', null, h('input', { checked: true }), ' done'), h('li', null, h('input', null), ' open')))
  assert.equal(whole(tasks), '- [x] done\n- [ ] open')
})

check('a formula is whole, and once', () => {
  assert.equal(from(reply, 'area is', 'πr2'), 'area is $\\pi r^2$')
  const inside = texts(reply).filter((t) => t.data === 'πr2')[1]
  assert.equal(passage(range(inside, 1, inside, 2), reply), '$\\pi r^2$')
  const display = texts(reply).filter((t) => t.data === 'E=mc2')[1]
  assert.equal(passage(range(display, 0, display, 1), reply), '$$E = mc^2$$')
})

check('a table’s rows', () => {
  assert.equal(from(reply, 'Cost', 'B'), 'Cost\nA | `1`\nB')
  const [row] = reply.childNodes[7].childNodes[1].childNodes
  assert.equal(passage(range(row, 0, row, 2), reply), 'A | `1`')
})

check('only what is in the reply, and what is in sight', () => {
  const item = h('div.it', null, reply, h('div.item-threads', null, h('p', null, 'Bob: no')))
  const [end] = texts(reply).filter((t) => t.data === 'The end.')
  const [bob] = texts(item).filter((t) => t.data === 'Bob: no')
  assert.equal(passage(range(end, 4, bob, 3), reply), 'end.')
  assert.equal(passage(range(bob, 0, bob, 3), reply), '')
  const fold = (attrs) => md(h('details', attrs, h('summary', null, 'More'), h('p', null, 'inside')))
  assert.equal(whole(fold(null)), 'More')
  assert.equal(whole(fold({ open: '' })), 'More\n\ninside')
})

check('a drawn diagram is its source', () => {
  const d = md(h('div.code.md-diagram', null, h('div.code-bar', null, h('span', null, 'mermaid'), h('span.code-tools', null, h('button', null, 'Copy'))), h('button', null, h('img')), h('pre', null, h('code', null, 'graph TD\nA --> B'))))
  assert.equal(whole(d), '```mermaid\ngraph TD\nA --> B\n```')
})

check('a quote is shown without the marks of Markdown', () => {
  assert.deepEqual(shown('## Plan\n\nUse **one** queue, call `run()`, see [docs](https://x.y/z)'), { text: 'Plan\n\nUse one queue, call run(), see docs', code: false })
  assert.deepEqual(shown('| Name | Cost |\n| --- | ---: |\n| A | 1 |'), { text: 'Name | Cost\nA | 1', code: false })
  assert.deepEqual(shown('---\n- a'), { text: '---\n- a', code: false })
  // Code as it is, comments and all; also when its end was cut off.
  assert.deepEqual(shown('```py\n# not a heading\nx = a ** b ** c\n```'), { text: '# not a heading\nx = a ** b ** c', code: true })
  assert.deepEqual(shown('```\n  if x {'), { text: '  if x {', code: true })
  assert.deepEqual(shown('````\n```\nb\n```\n````'), { text: '```\nb\n```', code: true })
})

let failed = 0
for (const [name, fn] of cases) {
  try {
    fn()
  } catch (e) {
    failed++
    console.error(`✗ ${name}\n${e.message}\n`)
  }
}
if (failed) process.exit(1)
console.log(`replies: ${cases.length} checks passed`)
