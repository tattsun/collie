// The conversations I have left stay in the page's memory for a while
// (store.ts), so that one I come back to shows at once, before the server
// has sent it again. Only so many, and only so much: a phone closes a page
// that takes too much memory. Nowhere on the device: a reload has none.
//
// This file imports nothing, so scripts/kept-check.mjs can run it as it is.

/** At most so many conversations … */
export const MOST = 20
/** … and so much text in all of them (characters: twice as many bytes). */
export const MOST_TEXT = 8_000_000

/** How much text there is in something, in all of its parts. */
export function textIn(x: unknown): number {
  if (typeof x === 'string') return x.length
  if (!x || typeof x !== 'object') return 0
  let n = 0
  for (const v of Object.values(x)) n += textIn(v)
  return n
}

/** Which of them to let go: the ones left longest ago (the first), until
 *  the rest is within bounds. */
export function tooMany(kept: { sid: string; text: number }[]): string[] {
  let text = kept.reduce((n, x) => n + x.text, 0)
  const out: string[] = []
  for (const x of kept) {
    if (kept.length - out.length <= MOST && text <= MOST_TEXT) break
    out.push(x.sid)
    text -= x.text
  }
  return out
}
