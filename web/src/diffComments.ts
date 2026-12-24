// Comments on a diff's lines, apart from the page: which lines a comment is
// about, where those are once the diff has moved on, and the text the agent
// gets (which the chat reads back to show it). See components/DiffComments.
import type { DiffLine } from './diff'

/** A line of a diff, without its sign. n: see DiffLine. */
export interface Line {
  k: 'add' | 'del' | 'ctx'
  n: number
  t: string
}

/** The lines a comment is about, as the diff last showed them. */
export interface Anchor {
  lines: Line[]
  /** the lines around them, nearest last / first */
  before: Line[]
  after: Line[]
  /** how much of what is around them (see likeness) was also around the most
   *  similar other place with the same lines; unset when there was none */
  twin?: number
}

export interface DiffComment extends Anchor {
  id: string
  path: string
  /** '' for one never added yet */
  text: string
  /** being written (or changed), and what is in the box */
  edit?: string
  /** the diff no longer has its lines (or has them in several places) */
  gone?: boolean
}

/** The most lines one comment can be about. */
export const MAX_RANGE = 100
/** How long a line is kept and sent (minified files). */
const MAX_LINE = 1000
/** Lines kept on each side; of them, those compared to find the place again, and those sent. */
const KEPT = 8
const NEAR = 5
const SENT = 2

/** A line of the diff that has a number: i is its place in the diff's lines, h its hunk. */
export interface Row extends Line {
  i: number
  h: number
}

/** The lines of a diff that can be commented on. */
export function rowsOf(lines: DiffLine[]): Row[] {
  const out: Row[] = []
  let h = 0
  lines.forEach((l, i) => {
    if (l.n === undefined) {
      if (l.k === 'hunk' || l.k === 'file') h++
      return
    }
    const t = l.t.slice(1)
    out.push({ k: l.k as Line['k'], n: l.n, t: t.length > MAX_LINE ? t.slice(0, MAX_LINE) + '…' : t, i, h })
  })
  return out
}

const bare = ({ k, n, t }: Line): Line => ({ k, n, t })
/** The same line of the same version of the file. (An added line is an
 *  unchanged one once the comparison starts after it.) */
const same = (a: Line, b: Line) => a.t === b.t && (a.k === 'del') === (b.k === 'del')

/** Every place (index in rows) that has exactly these lines, within a hunk. */
function places(rows: Row[], lines: Line[]): number[] {
  const out: number[] = []
  for (let a = 0; a + lines.length <= rows.length; a++) {
    if (rows[a].h === rows[a + lines.length - 1].h && lines.every((l, j) => same(l, rows[a + j]))) out.push(a)
  }
  return out
}

/** The version of the file a comment's numbers are of: the old one only
 *  when all its lines were removed. */
const ofOld = (lines: Line[]) => lines.every((l) => l.k === 'del')

/** The numbers of a comment's first and last line. */
export function span(lines: Line[]): [number, number] {
  const l = ofOld(lines) ? lines : lines.filter((x) => x.k !== 'del')
  return [l[0].n, l[l.length - 1].n]
}

/** Compares what is around places in rows with what is around c: how many
 *  of the nearest lines on each side are the same, and out of how many.
 *  Only lines of the same version of the file count. */
function likeness(c: Anchor, rows: Row[]) {
  const old = ofOld(c.lines)
  const counts = (l: Line) => (old ? l.k !== 'add' : l.k !== 'del')
  const before = c.before.filter(counts).slice(-NEAR).reverse()
  const after = c.after.filter(counts).slice(0, NEAR)
  const side = (want: Line[], i: number, step: number, h: number) => {
    let got = 0
    for (; got < want.length && rows[i]?.h === h; i += step) {
      if (!counts(rows[i])) continue
      if (rows[i].t !== want[got].t) break
      got++
    }
    return got
  }
  return {
    all: before.length + after.length,
    at: (a: number) => side(before, a - 1, -1, rows[a].h) + side(after, a + c.lines.length, 1, rows[a].h),
  }
}

/** rows[a..b] (of one hunk) as what a comment is about. */
export function anchorAt(rows: Row[], a: number, b: number): Anchor {
  const inHunk = (r: Row) => r.h === rows[a].h
  const c: Anchor = {
    lines: rows.slice(a, b + 1).map(bare),
    before: rows.slice(Math.max(0, a - KEPT), a).filter(inHunk).map(bare),
    after: rows.slice(b + 1, b + 1 + KEPT).filter(inHunk).map(bare),
  }
  const others = places(rows, c.lines).filter((x) => x !== a)
  if (others.length) c.twin = Math.max(...others.map(likeness(c, rows).at))
  return c
}

/** Where the comment's lines are in rows now, or -1 when that can't be
 *  told for sure: never a guess, which would put it on another line. */
export function locate(c: Anchor, rows: Row[]): number {
  const at = places(rows, c.lines)
  if (!at.length) return -1
  const like = likeness(c, rows)
  const found = at.map((a) => ({ a, s: like.at(a) }))
  const enough = (s: number) => s * 2 >= like.all
  const top = Math.max(...found.map((x) => x.s))
  const best = found.filter((x) => x.s === top)
  // More like it than any other place was: it, wherever it is now.
  if (best.length === 1 && enough(top) && top > (c.twin ?? -1)) return best[0].a
  // As much like another place: only where it was.
  const there = found.find((x) => rows[x.a].n === c.lines[0].n && enough(x.s))
  if (there) return there.a
  // All around it changed: only lines there was and is one of, and that say
  // enough not to be just another "}".
  const letters = c.lines.reduce((sum, l) => sum + l.t.replace(/[^\p{L}\p{N}]/gu, '').length, 0)
  return c.twin === undefined && at.length === 1 && letters >= 8 ? at[0] : -1
}

/** Moves the comments along to a new diff (rows: a file's, undefined for a
 *  file not in it). One whose lines aren't found keeps them, marked gone. */
export function settle(list: DiffComment[], rows: (path: string) => Row[] | undefined): DiffComment[] {
  return list.map((c) => {
    const r = rows(c.path)
    const a = r ? locate(c, r) : -1
    if (!r || a < 0) return c.gone ? c : { ...c, gone: true }
    const { gone, ...rest } = c
    const now = { ...rest, ...anchorAt(r, a, a + c.lines.length - 1) }
    return !gone && JSON.stringify(now) === JSON.stringify(rest) ? c : now
  })
}

/** The rows a comment is on, first and last: undefined when the diff shown
 *  doesn't have them where the comment says (see settle). */
export function placeOf(c: DiffComment, rows: Row[]): [number, number] | undefined {
  if (c.gone) return
  const a = rows.findIndex((r) => r.n === c.lines[0].n && same(r, c.lines[0]))
  if (a < 0 || !c.lines.every((l, j) => rows[a + j] && rows[a + j].h === rows[a].h && same(l, rows[a + j]))) return
  return [a, a + c.lines.length - 1]
}

/** Those that are written, in the order of the files and lines. */
export function ready(list: DiffComment[]): DiffComment[] {
  return list
    .filter((c) => c.text && c.edit === undefined)
    .sort((a, b) => (a.path === b.path ? span(a.lines)[0] - span(b.lines)[0] : a.path < b.path ? -1 : 1))
}

// ---------------------------------------------------------------- the message

const SIGN = { add: '+', del: '-', ctx: ' ' } as const
const KIND = { add: 'added', del: 'removed', ctx: 'unchanged' } as const
const START = 'My comments on the changes ('
const HEAD = /^My comments on the changes \((\d+)\)\. /
const GONE = ', which the changes no longer show there'

function kinds(lines: Line[]): string {
  const n = { del: 0, add: 0, ctx: 0 }
  for (const l of lines) n[l.k]++
  const has = (['del', 'add', 'ctx'] as const).filter((k) => n[k])
  return has.length === 1 ? KIND[has[0]] : has.map((k) => `${n[k]} ${KIND[k]}`).join(', ')
}

/** A message to the agent: its text (first, so that a /command stays one),
 *  then the comments, each with the lines it is about. Numbers go out of
 *  date as the agent works, so the lines themselves go along. */
export function withComments(text: string, list: DiffComment[]): string {
  if (!list.length) return text
  const parts = list.map((c, i) => {
    const [from, to] = span(c.lines)
    const rows = [...c.before.slice(-SENT).map((l) => ({ l, m: ' ' })), ...c.lines.map((l) => ({ l, m: '>' })), ...c.after.slice(0, SENT).map((l) => ({ l, m: ' ' }))]
    const w = Math.max(...rows.map((r) => String(r.l.n).length))
    return [
      `[${i + 1}] ${c.path.replace(/[\r\n]/g, '?')}, ${from === to ? `line ${from}` : `lines ${from}-${to}`} (${kinds(c.lines)})${c.gone ? GONE : ''}:`,
      ...rows.map(({ l, m }) => `${m} ${String(l.n).padStart(w)} ${SIGN[l.k]} | ${l.t.replace(/\r$/, '')}`),
      'Comment: ' + c.text.replace(/\r\n?/g, '\n').split('\n').join('\n  '),
    ].join('\n')
  })
  const head = `${START}${list.length}). Each is about the lines marked ">", as the diff showed them ("+" added, "-" removed, with the number it had before). Lines may have moved or changed since: go by what they say, not by the numbers alone.`
  return [...(text.trim() ? [text.trimEnd()] : []), head, ...parts].join('\n\n')
}

/** A comment as read back from a message. */
export interface SentComment {
  path: string
  from: number
  to: number
  lines: Line[]
  gone: boolean
  text: string
}

const TITLE = /^\[\d+\] (.*), lines? (\d+)(?:-(\d+))? \([a-z0-9, ]+\)(.*):$/s
const ROW = /^([> ]) +(\d+) ([-+ ]) \| ?(.*)$/s

/** A message that withComments made, taken apart. Any other, or one that
 *  isn't exactly in its form, comes back as it is, with no comments. */
export function readComments(message: string): { text: string; comments: SentComment[] } {
  const none = { text: message, comments: [] }
  const at = message.startsWith(START) ? 0 : message.lastIndexOf('\n\n' + START) + 2
  if (at === 1) return none
  const l = message.slice(at).split('\n')
  const count = Number(HEAD.exec(l[0])?.[1])
  const comments: SentComment[] = []
  let i = 1
  while (i < l.length) {
    const title = l[i] === '' && TITLE.exec(l[i + 1] ?? '')
    if (!title || (title[4] && title[4] !== GONE)) return none
    const c: SentComment = { path: title[1], from: Number(title[2]), to: Number(title[3] ?? title[2]), lines: [], gone: !!title[4], text: '' }
    i += 2
    for (let m; (m = ROW.exec(l[i] ?? '')); i++) {
      if (m[1] === '>') c.lines.push({ k: m[3] === '+' ? 'add' : m[3] === '-' ? 'del' : 'ctx', n: Number(m[2]), t: m[4] })
    }
    if (!c.lines.length || !l[i]?.startsWith('Comment: ')) return none
    const said = [l[i++].slice(9)]
    while (l[i]?.startsWith('  ')) said.push(l[i++].slice(2))
    c.text = said.join('\n')
    comments.push(c)
  }
  if (comments.length !== count) return none
  return { text: at ? message.slice(0, at - 2) : '', comments }
}
