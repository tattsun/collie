// Fuzzy matching of names, as in a file finder: the letters typed, in
// order, anywhere in the name ("tsci" finds "tshirts-ci"). Matches at the
// start of the name or of a word in it, and letters next to each other,
// count for more, so the name one most likely means comes first.

export interface Match {
  /** Higher is better. */
  score: number
  /** Where the typed letters are in the name (indexes into it), to highlight. */
  at: number[]
}

const fold = (s: string) => s.normalize('NFKC').toLowerCase()

/** Characters that start a word after them. */
const isSep = (c: string) => /[\s\-_./:@()[\]·]/.test(c)

/** Whether the name's character (code point) at i starts a word ("ci" in "tshirts-ci", "Ci" in "tshirtsCi", "2" in "app2"). */
function wordStart(name: string[], i: number): boolean {
  if (i === 0) return true
  const prev = name[i - 1]
  const cur = name[i]
  if (isSep(prev)) return true
  if (/[a-z]/.test(prev) && /[A-Z]/.test(cur)) return true
  return /\d/.test(cur) !== /\d/.test(prev) && /[\p{L}\p{N}]/u.test(prev)
}

/** How well query matches name, or null when its letters aren't all in it, in order. Spaces in the query are ignored. */
export function fuzzyMatch(query: string, name: string): Match | null {
  const q = Array.from(fold(query).replace(/\s+/g, ''))
  if (!q.length) return { score: 0, at: [] }
  // Folding can change a name's length (rare, e.g. ligatures): match on the
  // folded form only when it keeps it, otherwise on a plain lower-casing.
  const folded = fold(name)
  const n = Array.from(folded.length === name.length ? folded : name.toLowerCase())
  const orig = Array.from(name)
  if (q.length > n.length) return null
  let best: Match | null = null
  // Each place the first letter is could start the best match: try them all
  // (names are short), taking the letters after it as early as they come.
  for (let s = 0; s < n.length; s++) {
    if (n[s] !== q[0]) continue
    const at = [s]
    for (let i = s + 1, k = 1; k < q.length && i < n.length; i++) {
      if (n[i] === q[k]) {
        at.push(i)
        k++
      }
    }
    if (at.length < q.length) break // no later start can match all of it either
    const score = scoreOf(orig, at)
    if (!best || score > best.score) best = { score, at }
  }
  return best
}

function scoreOf(name: string[], at: number[]): number {
  let score = 0
  for (let k = 0; k < at.length; k++) {
    const i = at[k]
    score += 1
    if (i === 0) score += 8
    else if (wordStart(name, i)) score += 6
    if (k > 0) {
      const gap = i - at[k - 1] - 1
      score += gap === 0 ? 4 : -Math.min(gap, 4) * 0.5
    }
  }
  // The whole name typed, or its start: a little more.
  if (at.length === name.length) score += 10
  else if (at[at.length - 1] === at.length - 1) score += 3
  // Of two names that match as well, the shorter one.
  return score - name.length * 0.01
}

/** Name split into the parts to show plainly and the parts to highlight (the matched letters). */
export function highlightParts(name: string, at: number[]): { text: string; hit: boolean }[] {
  if (!at.length) return [{ text: name, hit: false }]
  const hits = new Set(at)
  const out: { text: string; hit: boolean }[] = []
  Array.from(name).forEach((c, i) => {
    const hit = hits.has(i)
    const last = out[out.length - 1]
    if (last && last.hit === hit) last.text += c
    else out.push({ text: c, hit })
  })
  return out
}

/**
 * The items whose name matches query, best first. recent ranks some ids
 * (most recent first): they come first when the query is empty, and get a
 * little extra otherwise, about what one more letter in a row is worth.
 */
export function rank<T>(items: T[], query: string, name: (x: T) => string, id: (x: T) => string, recent: string[] = []): { item: T; match: Match }[] {
  const order = new Map(recent.map((r, i) => [r, i]))
  const scored: { item: T; match: Match; key: number; pos: number }[] = []
  items.forEach((item, pos) => {
    const match = fuzzyMatch(query, name(item))
    if (!match) return
    const r = order.get(id(item))
    const bonus = r === undefined ? 0 : Math.max(0, 5 - r)
    scored.push({ item, match, key: match.score + bonus, pos })
  })
  scored.sort((a, b) => b.key - a.key || a.pos - b.pos)
  return scored.map(({ item, match }) => ({ item, match }))
}
