// Finding a setting by what one calls it: by its name, by other words for it
// or by the line under it, in English and in Japanese whatever the UI's
// language is ("dark" finds テーマ). Full and half width, capitals, and
// katakana and hiragana are the same here. Only what settingsIndex.ts says is
// searched, never what a setting is set to, and here in the browser: what is
// typed goes nowhere.

export interface Findable {
  /** Its name, as shown first, then in the other language. */
  names: string[]
  /** Other words for it. */
  words: string
  /** The line under its name, in each language. */
  hints: string[]
}

const SEP = /[\s\-_./:,;'’“”"()[\]{}（）「」『』・、。，．]/

/** A text as it is compared. */
export const fold = (s: string) =>
  s
    .normalize('NFKC')
    .toLowerCase()
    .replace(/[ァ-ヶ]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0x60))

interface Text {
  /** Folded, without what separates its words. */
  s: string
  /** Where each of its characters is in the text. */
  at: number[]
  /** Where its words start. */
  starts: Set<number>
}

function squash(text: string): Text {
  let s = ''
  const at: number[] = []
  const starts = new Set<number>()
  let start = true
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (SEP.test(c)) {
      start = true
      continue
    }
    // (GitHub: Hub starts a word too.)
    if (start || (/[A-Z]/.test(c) && /[a-z]/.test(text[i - 1]))) starts.add(s.length)
    start = false
    // (A mark of its own for ﾊﾟ and ﾊﾞ goes with the letter before it.)
    if (/[\u3099\u309a\uff9e\uff9f]/.test(c)) continue
    const mark = /[\u3099\u309a\uff9e\uff9f]/.test(text[i + 1] || '') ? text[i + 1] : ''
    for (const f of fold(c + mark)) {
      s += f
      at.push(i)
    }
  }
  return { s, at, starts }
}

const latin = (w: string) => /^[\x21-\x7e]+$/.test(w)

/** Where the word is in the text, at the start of one of its words if it can
 *  be, or -1. Japanese doesn't part its words, so there anywhere will do;
 *  letters inside another word ("ai" in "email") only count where inside. */
function find(x: Text, w: string, inside = false): number {
  const first = x.s.indexOf(w)
  for (let i = first; i >= 0; i = x.s.indexOf(w, i + 1)) if (x.starts.has(i)) return i
  return !latin(w) || (inside && w.length > 2) ? first : -1
}

const prepared = new WeakMap<Findable, { names: Text[]; words: Text[]; hints: Text[] }>()
function prepare(x: Findable) {
  let p = prepared.get(x)
  if (!p) {
    p = { names: x.names.map(squash), words: x.words.split(/\s+/).filter(Boolean).map(squash), hints: x.hints.map(squash) }
    prepared.set(x, p)
  }
  return p
}

/** How well the word finds the setting: 0 at the start of its name or of a
 *  word in it, 1 elsewhere in it, 2 as another word for it, 3 in the line
 *  under it. */
function rank(x: Findable, w: string): number | undefined {
  const p = prepare(x)
  const inName = p.names.map((n) => ({ n, i: find(n, w, true) })).filter(({ i }) => i >= 0)
  if (inName.length) return inName.some(({ n, i }) => n.starts.has(i)) ? 0 : 1
  if (p.words.some((y) => find(y, w) >= 0)) return 2
  return p.hints.some((h) => find(h, w) >= 0) ? 3 : undefined
}

const wordsOf = (query: string) =>
  query
    .trim()
    .split(/\s+/)
    .map((w) => squash(w).s)
    .filter(Boolean)

/** The words of what is typed as one, without what only joins them: 通知を止める → 通知, 止める. */
function parted(query: string): string[] {
  if (latin(fold(query).replace(/\s/g, '')) || !('Segmenter' in Intl)) return []
  const out: string[] = []
  for (const { segment, isWordLike } of new Intl.Segmenter('ja', { granularity: 'word' }).segment(query)) {
    if (isWordLike && !/^[ぁ-ん]{1,2}$/.test(segment)) out.push(squash(segment).s)
  }
  return out.filter(Boolean)
}

function having<T extends Findable>(list: T[], words: string[]): T[] {
  const found: { x: T; worst: number; sum: number; pos: number }[] = []
  list.forEach((x, pos) => {
    let worst = 0
    let sum = 0
    for (const w of words) {
      const r = rank(x, w)
      if (r === undefined) return
      worst = Math.max(worst, r)
      sum += r
    }
    found.push({ x, worst, sum, pos })
  })
  return found.sort((a, b) => a.worst - b.worst || a.sum - b.sum || a.pos - b.pos).map((f) => f.x)
}

/** The settings that have all of the words typed, those with them in their
 *  name first, else in the order they have in Settings; and the words, as
 *  they were looked for (hitsIn). */
export function searchSettings<T extends Findable>(list: T[], query: string): { found: T[]; words: string[] } {
  const words = wordsOf(query)
  if (!words.length) return { found: [], words }
  const found = having(list, words)
  if (found.length) return { found, words }
  const parts = parted(query)
  return { found: parts.length ? having(list, parts) : [], words: parts }
}

/** Which characters of the text these words are, to highlight (for fuzzy.ts's highlightParts). */
export function hitsIn(text: string, words: string[]): number[] {
  const x = squash(text)
  const hits = new Set<number>()
  for (const w of words) {
    const i = find(x, w, true)
    if (i >= 0) for (let k = i; k < i + w.length; k++) hits.add(x.at[k])
  }
  // (By code point, as highlightParts counts.)
  const out: number[] = []
  let unit = 0
  Array.from(text).forEach((c, i) => {
    if (hits.has(unit)) out.push(i)
    unit += c.length
  })
  return out
}
