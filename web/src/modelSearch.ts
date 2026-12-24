import type { ModelOpt } from './types'

// Finding a model among thousands, by words of its name, its provider or
// its ID in any order, whatever separates their parts: "deepinfra glm5.3"
// finds "GLM-5.3" of Deep Infra, "zai-org/GLM-5.3".

const SEP = /[\s\-_./:@()[\]·~]/

const fold = (s: string) => s.normalize('NFKC').toLowerCase()

/** The text without what separates its words, and where each of its characters is in it. */
function squash(text: string): { s: string; at: number[]; starts: Set<number> } {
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
    // (A digit after a letter starts a word too: "opus5".)
    if (start || (/\d/.test(c) && !/\d/.test(text[i - 1]))) starts.add(s.length)
    start = false
    for (const f of fold(c)) {
      s += f
      at.push(i)
    }
  }
  return { s, at, starts }
}

interface Prepared {
  label: ReturnType<typeof squash>
  id: string
  /** The ID's own name, after the provider and the maker. */
  tail: string
  provider: string
  all: string
}

const prepared = new WeakMap<ModelOpt, Prepared>()

function prepare(m: ModelOpt): Prepared {
  let p = prepared.get(m)
  if (!p) {
    const label = squash(m.label || m.id)
    const id = squash(m.id).s
    const provider = squash(m.provider || m.id.split('/')[0]).s
    // (Apart, so that no word is found across two of them.)
    p = { label, id, tail: squash(m.id.split('/').pop() || '').s, provider, all: [label.s, id, provider].join('\n') }
    prepared.set(m, p)
  }
  return p
}

const wordsOf = (query: string) =>
  query
    .trim()
    .split(/\s+/)
    .map((w) => squash(w).s)
    .filter(Boolean)

/** The first place the word is in the name, one where a word starts if there is one. */
function place(l: Prepared['label'], w: string): number {
  const first = l.s.indexOf(w)
  for (let i = first; i >= 0; i = l.s.indexOf(w, i + 1)) if (l.starts.has(i)) return i
  return first
}

/** The models that have all of the words, best first; recent (IDs, latest first) count for a little more. */
export function searchModels(models: ModelOpt[], query: string, recent: string[] = []): ModelOpt[] {
  const words = wordsOf(query)
  if (!words.length) return models
  const whole = words.join('')
  const order = new Map(recent.map((id, i) => [id, i]))
  const found: { m: ModelOpt; score: number; pos: number }[] = []
  models.forEach((m, pos) => {
    const p = prepare(m)
    let score = 0
    for (const w of words) {
      if (!p.all.includes(w)) return
      const i = place(p.label, w)
      if (i === 0) score += 40
      else if (i > 0) score += p.label.starts.has(i) ? 30 : 12
      else if (p.tail.includes(w)) score += p.tail.startsWith(w) ? 20 : 12
      else if (p.provider.startsWith(w)) score += 15
      else score += 5
    }
    if (p.id === whole) score += 200 // (pasted)
    else if (p.label.s === whole || p.tail === whole) score += 60
    else if (p.label.s.startsWith(whole)) score += 15
    const r = order.get(m.id)
    if (r !== undefined) score += Math.max(0, 10 - r)
    // Of two that match as well, the shorter name.
    found.push({ m, score: score - p.label.s.length * 0.2, pos })
  })
  found.sort((a, b) => b.score - a.score || a.pos - b.pos)
  return found.map((x) => x.m)
}

/** Which characters of the text the query's words are, to highlight (for fuzzy.ts's highlightParts). */
export function hitsIn(text: string, query: string): number[] {
  const words = wordsOf(query)
  if (!words.length) return []
  const l = squash(text)
  const hits = new Set<number>()
  for (const w of words) {
    const i = place(l, w)
    if (i >= 0) for (let k = i; k < i + w.length; k++) hits.add(l.at[k])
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

/** The models by provider, by its name; each one's stay in their order. */
export function byProvider(models: ModelOpt[]): { id: string; name: string; models: ModelOpt[] }[] {
  const out = new Map<string, { id: string; name: string; models: ModelOpt[] }>()
  for (const m of models) {
    const id = m.id.split('/')[0]
    let g = out.get(id)
    if (!g) out.set(id, (g = { id, name: m.provider || id, models: [] }))
    g.models.push(m)
  }
  return [...out.values()].sort((a, b) => a.name.localeCompare(b.name))
}

/** The models of the latest sessions, each once, that are still offered. */
export function recentModels(sessions: { agent: string; model?: string; createdAt: number }[], agent: string, models: ModelOpt[], most = 5): ModelOpt[] {
  const last = new Map<string, number>()
  for (const s of sessions) if (s.agent === agent && s.model) last.set(s.model, Math.max(last.get(s.model) || 0, s.createdAt))
  if (!last.size) return []
  const offered = new Map(models.map((m) => [m.id, m]))
  return [...last]
    .sort((a, b) => b[1] - a[1])
    .map(([id]) => offered.get(id))
    .filter((m): m is ModelOpt => !!m)
    .slice(0, most)
}

/** An ID typed for a model that isn't listed ("provider/model"), or ''. */
export function typedModel(query: string, models: ModelOpt[], slash: boolean): string {
  const id = query.trim()
  if (!/^[A-Za-z0-9][A-Za-z0-9._:@/+~[\]-]{0,99}$/.test(id) || (slash && !/^[^/]+\/./.test(id))) return ''
  return models.some((m) => m.id === id) ? '' : id
}

/** Tokens, short: 200K, 1M, 1.5M. */
export function tokens(n: number): string {
  if (n >= 1e6) return String(Math.round(n / 1e5) / 10) + 'M'
  if (n >= 1000) return Math.round(n / 1000) + 'K'
  return String(n)
}

/** A price per million tokens: $0.05, $2, $0.0375. */
export const usd = (n: number) => '$' + (n >= 1 ? String(Math.round(n * 100) / 100) : String(Number(n.toPrecision(3))))

/** What a model costs, input / output, or '' where it isn't known (0 is also what a provider without prices says). */
export const priceText = (m: ModelOpt) => (m.price && (m.price.in || m.price.out) ? `${usd(m.price.in)} / ${usd(m.price.out)}` : '')
