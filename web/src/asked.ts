// What an approval's or a question's card says of a request, so that what is
// read is all there is: which arguments it lists, how much of a long one it
// shows at first, and what stands for characters one can't see. Pure:
// AskDetail.tsx draws it (checks: scripts/asked-check.mjs).

/** What stands for a masked secret (internal/session/redact.go). */
export const MASK = '[redacted]'

// Control characters, those that turn the direction of the text and those
// without a width; the same as in internal/session/asking.go (seen).
const UNSEEN = /(?![\n\t])[\p{Cc}\p{Zl}\p{Zp}\p{DI}\ufff9-\ufffb]/gu
const EMOJI = /[\p{So}\p{Sk}\ufe0f]/u

export interface Bit {
  /** the text, or the code point of a character one can't see ('U+202E') */
  t: string
  k?: 'code' | 'mark'
}

/** Text in bits: as it is, characters one can't see, and what is in marks. */
export function bits(text: string, marks: readonly string[] = []): Bit[] {
  const out: Bit[] = []
  let at = 0
  for (;;) {
    let from = -1
    let hit = ''
    for (const m of marks) {
      const i = text.indexOf(m, at)
      if (i >= 0 && (from < 0 || i < from || (i === from && m.length > hit.length))) [from, hit] = [i, m]
    }
    if (from < 0) break
    unseen(text.slice(at, from), undefined, out)
    unseen(hit, 'mark', out)
    at = from + hit.length
  }
  unseen(text.slice(at), undefined, out)
  return out
}

function unseen(text: string, k: Bit['k'], out: Bit[]) {
  let at = 0
  for (const m of text.matchAll(UNSEEN)) {
    const c = m[0]
    const i = m.index
    const pair = i > 1 ? text.codePointAt(i - 2)! : 0
    const was = pair > 0xffff ? String.fromCodePoint(pair) : text.slice(Math.max(0, i - 1), i)
    const next = text.slice(i + c.length, i + c.length + 2)
    // Line ends as Windows writes them, and what emoji are put together with.
    if (c === '\r' && next[0] === '\n') continue
    if ((c === '\ufe0e' || c === '\ufe0f') && was && (next[0] === '\u20e3' || (was > '\x7f' && !was.match(UNSEEN)))) continue
    if (c === '\u200d' && EMOJI.test(was) && /^\p{So}/u.test(next)) continue
    if (i > at) out.push({ t: text.slice(at, i), k })
    out.push({ t: 'U+' + c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0'), k: 'code' })
    at = i + c.length
  }
  if (at < text.length) out.push({ t: text.slice(at), k })
}

/** The same as plain text, for a row without markup. */
export const seen = (text: string) =>
  bits(text)
    .map((b) => (b.k === 'code' ? `⟨${b.t}⟩` : b.t))
    .join('')

/** What is masked in shown, told from the same request as the agent wrote it. */
export function hiddenParts(shown: unknown, own: unknown, out: Set<string> = new Set()): string[] {
  if (typeof shown === 'string' && typeof own === 'string') {
    if (shown === own) return [...out]
    const [first, ...rest] = shown.split(MASK)
    if (!own.startsWith(first)) return [...out]
    let at = first.length
    rest.forEach((p, i) => {
      const next = i === rest.length - 1 ? own.length - p.length : own.indexOf(p, at)
      if (next < at) return
      const part = own.slice(at, next)
      at = next + p.length
      if (!part.trim()) return
      out.add(part)
      // (A diff shows a line at a time.)
      if (part.includes('\n')) for (const l of part.split('\n')) if (l.trim().length > 3) out.add(l)
    })
  } else if (shown && own && typeof shown === 'object' && typeof own === 'object') {
    for (const k of Object.keys(own)) hiddenParts((shown as any)[k], (own as any)[k], out)
  }
  return [...out]
}

export const FOLD_LINES = 14
const FOLD_CHARS = 1500

/** The start of a long text, and how much of it is left out. */
export function fold(text: string): { head: string; lines?: number; chars?: number } {
  const lines = text.replace(/\n$/, '').split('\n')
  const head = lines.length > FOLD_LINES + 6 ? lines.slice(0, FOLD_LINES).join('\n') : text
  if (head.length > FOLD_CHARS + 500) {
    const cut = head.slice(0, FOLD_CHARS).replace(/[\ud800-\udbff]$/, '')
    return { head: cut, chars: text.length - cut.length }
  }
  return head === text ? { head } : { head, lines: lines.length - FOLD_LINES }
}

// The arguments the card's heading says (describeTool), by tool.
const HEAD: Record<string, string[]> = {
  Read: ['file_path'],
  Write: ['file_path'],
  Edit: ['file_path'],
  MultiEdit: ['file_path'],
  NotebookEdit: ['notebook_path'],
  LS: ['path'],
  ViewImage: ['path'],
  Patch: ['files'],
  WebFetch: ['url'],
  WebSearch: ['query'],
  Grep: ['pattern'],
  Glob: ['pattern'],
  Skill: ['skill'],
}
const inLine = (v: unknown) => typeof v === 'string' && v.length <= 300 && !v.includes('\n')

/** Whether the heading says those arguments in full; if not, they are listed. */
export function headSays(tool: string, input: Record<string, unknown>): string[] {
  const keys = (HEAD[tool] || []).filter((k) => input[k] !== undefined)
  const whole = keys.length > 0 && keys.every((k) => (k === 'files' && Array.isArray(input[k]) ? (input[k] as unknown[]).length <= 5 && (input[k] as unknown[]).every(inLine) : inLine(input[k])))
  return whole ? keys : []
}

/** What the heading says of them ('' if they are listed): the paths as they
 *  are, from the session's folder where they are in it. */
export function headText(tool: string, input: Record<string, unknown>, cwd?: string): string {
  const from = (p: string) => (cwd && p.startsWith(cwd + '/') ? p.slice(cwd.length + 1) : p)
  return headSays(tool, input)
    .flatMap((k) => input[k] as string | string[])
    .map(from)
    .join(', ')
}

/** The arguments of a request the card doesn't show otherwise, in full.
 *  diff: it shows what changes in the file. purpose: what it is headed with. */
export function restArgs(tool: string, input: unknown, o: { cwd?: string; diff?: boolean; purpose?: string } = {}): [string, unknown][] {
  if (input === null || input === undefined) return []
  if (typeof input !== 'object' || Array.isArray(input)) return [['', input]]
  const i = input as Record<string, unknown>
  const said = new Set(headSays(tool, i))
  if (tool === 'Bash' && typeof i.command === 'string') said.add('command')
  if (tool === 'ExitPlanMode') said.add('plan')
  if (o.diff) {
    if (tool === 'Write') said.add('content')
    if (tool === 'Edit') said.add('old_string').add('new_string')
    if (tool === 'MultiEdit') said.add('edits')
  }
  return Object.entries(i).filter(([k, v]) => {
    if (said.has(k) || v === undefined) return false
    if (k === 'description' && typeof v === 'string' && v.trim() === o.purpose) return false
    if (k === 'cwd' && v === o.cwd) return false
    return !(tool === 'Edit' && k === 'replace_all' && v === false)
  })
}
