// Syntax highlighting for the files shown in the Files tab and for code
// blocks (codeColors.ts). highlight.js marks code up as HTML, which is taken
// apart here into lines of text runs: nothing it returns is ever set as HTML.

/** A run of text and its highlight.js classes (none: plain). */
export type Run = { text: string; cls?: string }
export type Line = Run[]

/** Beyond this, a file stays plain: highlighting would hold up the page. */
const MAX_CHARS = 100_000

/** File extensions (and whole names, lower case) by language. */
const files: [string, string][] = [
  ['bash', 'sh bash zsh ksh bats .bashrc .zshrc .profile .bash_profile'],
  ['c', 'c h'],
  ['cpp', 'cc cpp cxx hpp hh hxx ino'],
  ['csharp', 'cs'],
  ['css', 'css'],
  ['dart', 'dart'],
  ['diff', 'diff patch'],
  ['dockerfile', 'dockerfile containerfile'],
  ['elixir', 'ex exs'],
  ['go', 'go'],
  ['graphql', 'graphql gql'],
  ['haskell', 'hs'],
  ['ini', 'ini toml cfg conf .editorconfig .gitconfig .npmrc'],
  ['java', 'java'],
  ['javascript', 'js mjs cjs jsx'],
  ['json', 'json jsonc json5 webmanifest ipynb'],
  ['kotlin', 'kt kts'],
  ['lua', 'lua'],
  ['makefile', 'mk makefile gnumakefile'],
  ['markdown', 'md markdown mdx'],
  ['php', 'php'],
  ['powershell', 'ps1 psm1'],
  ['properties', 'properties'],
  ['protobuf', 'proto'],
  ['python', 'py pyi'],
  ['r', 'r'],
  ['ruby', 'rb rake gemspec gemfile rakefile'],
  ['rust', 'rs'],
  ['scala', 'scala sc'],
  ['scss', 'scss'],
  ['sql', 'sql'],
  ['swift', 'swift'],
  ['typescript', 'ts tsx mts cts'],
  ['xml', 'html htm xhtml xml svg plist xsd xsl vue svelte'],
  ['yaml', 'yml yaml'],
]
const byExt: Record<string, string> = Object.fromEntries(files.flatMap(([lang, list]) => list.split(' ').map((e) => [e, lang])))

/** Interpreters named on a script's #! line. */
const byInterpreter: Record<string, string> = {
  sh: 'bash',
  bash: 'bash',
  zsh: 'bash',
  dash: 'bash',
  ksh: 'bash',
  python: 'python',
  python3: 'python',
  node: 'javascript',
  deno: 'typescript',
  bun: 'typescript',
  ruby: 'ruby',
  php: 'php',
  pwsh: 'powershell',
}

/** The language a file is highlighted as, by its name, else its #! line (null: none). */
export function languageOf(name: string, text: string): string | null {
  const lower = name.toLowerCase()
  if (byExt[lower]) return byExt[lower]
  if (lower.startsWith('dockerfile') || lower.startsWith('containerfile') || lower.endsWith('.dockerfile')) return 'dockerfile'
  if (lower.startsWith('.env')) return 'properties'
  const dot = lower.lastIndexOf('.')
  if (dot > 0 && byExt[lower.slice(dot + 1)]) return byExt[lower.slice(dot + 1)]
  if (!text.startsWith('#!')) return null
  const words = text
    .slice(2, text.indexOf('\n') >>> 0)
    .trim()
    .split(/\s+/)
  let cmd = words[0]?.split('/').pop() || ''
  if (cmd === 'env') cmd = words.slice(1).find((w) => !w.startsWith('-')) || ''
  return byInterpreter[cmd.replace(/[\d.]+$/, '')] || byInterpreter[cmd] || null
}

/** What code blocks call the languages, besides their names and their files' extensions. */
const fences: [string, string][] = [
  ['bash', 'shell shellscript'],
  ['cpp', 'c++ h++'],
  ['csharp', 'c#'],
  ['diff', 'udiff'],
  ['dockerfile', 'docker'],
  ['go', 'golang'],
  ['javascript', 'node nodejs'],
  ['json', 'jsonl ndjson'],
  ['makefile', 'make'],
  ['powershell', 'pwsh'],
  ['properties', 'env dotenv'],
  ['python', 'python3 py3'],
  // Commands after a prompt, with what they printed.
  ['shell', 'console shellsession shell-session sh-session'],
  ['sql', 'mysql postgres postgresql pgsql plsql sqlite'],
]
const byFence = new Map([...files.map(([lang]) => [lang, lang] as const), ...[...files, ...fences].flatMap(([lang, list]) => list.split(' ').map((n) => [n, lang] as const))])

/** The language of a fenced code block, by what follows its opening fence:
 *  "go", "Go", "go title=\"main.go\"", "ts{1,3}", "rust,no_run" (null: none
 *  named, or one Collie doesn't know). */
export function languageNamed(info: string): string | null {
  const name = /^[^\s,:;={([]+/.exec(info.trim().toLowerCase())?.[0]
  return (name && byFence.get(name)) || null
}

const named: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" }
const unescape = (s: string) =>
  s.replace(/&(#x[0-9a-f]+|#\d+|amp|lt|gt|quot|apos);/gi, (_, e: string) =>
    e[0] === '#' ? String.fromCodePoint(parseInt(e[1] === 'x' || e[1] === 'X' ? e.slice(2) : e.slice(1), e[1] === 'x' || e[1] === 'X' ? 16 : 10)) : named[e.toLowerCase()],
  )

/** Takes highlight.js's HTML (escaped text in <span class="…"> only) apart into lines. */
export function linesOf(html: string): Line[] {
  const lines: Line[] = [[]]
  const stack: string[] = []
  for (const m of html.matchAll(/<span class="([^"<>]*)">|<\/span>|([^<]+)/g)) {
    if (m[1] !== undefined) stack.push(m[1])
    else if (m[2] === undefined) stack.pop()
    else {
      const cls = stack[stack.length - 1]
      unescape(m[2])
        .split('\n')
        .forEach((text, i) => {
          if (i) lines.push([])
          if (text) lines[lines.length - 1].push({ text, cls })
        })
    }
  }
  return lines
}

/** Loads highlight.js: what highlights text as lang, line by line. */
export async function loadHighlighter(): Promise<(text: string, lang: string) => Line[]> {
  const { default: hljs } = await import('./hljs')
  return (text, lang) => linesOf(hljs.highlight(text, { language: lang, ignoreIllegals: true }).value)
}

/** text highlighted as lang, line by line (null: too long to highlight). */
export async function highlightLines(text: string, lang: string): Promise<Line[] | null> {
  if (text.length > MAX_CHARS) return null
  return (await loadHighlighter())(text, lang)
}
