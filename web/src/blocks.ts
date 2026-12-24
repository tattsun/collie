// Puts a reply into the page block by block (its paragraphs, lists, code):
// one that is as it was keeps its elements. While the agent writes, only the
// block it is at is made anew, not all of the reply for every word; and what
// comes later (formulas, diagrams, the colors of code) leaves alone what is
// selected, marked or scrolled in the other blocks.

/** Tells the blocks apart in the page. (Nothing else puts comments there.) */
const APART = '<!---->'

/** Shows the blocks `now` in root, which shows the blocks `was` (null: nothing yet). */
export function showBlocks(root: HTMLElement, now: string[], was: string[] | null) {
  const apart = was ? Array.from(root.childNodes).filter((n) => n.nodeType === 8) : []
  if (!was?.length || !now.length || apart.length !== was.length - 1) {
    root.innerHTML = now.join(APART)
    return
  }
  const both = Math.min(was.length, now.length)
  for (let i = 0; i < both; i++) {
    if (was[i] === now[i]) continue
    const to = apart[i] ?? null
    if (bare(was[i]) === bare(now[i])) {
      color(from(root, apart[i - 1], to), now[i])
      continue
    }
    const folds = (f: DocumentFragment) => Array.from(f.querySelectorAll('details'))
    const old = folds(take(root, apart[i - 1], to))
    const put = parsed(now[i])
    // Parts the reader unfolded stay so.
    if (folds(put).length === old.length) folds(put).forEach((d, k) => (d.open = old[k].open))
    root.insertBefore(put, to)
  }
  if (now.length > both) root.append(parsed(APART + now.slice(both).join(APART)))
  else if (was.length > both) {
    take(root, apart[both - 1], null)
    apart[both - 1].remove()
  }
}

/** A block's HTML without the colors of its code (codeColors.ts). */
const bare = (html: string) => (html.includes('hljs-') ? html.replace(/<span class="hljs-[^"]*">|<\/span>/g, '') : html.replaceAll('</span>', ''))

/** Gives the code in a block the colors it has in html. Only what is inside
 *  <code> is put in anew: its box stays scrolled as it was, and marked as
 *  what a reply was to. */
function color(block: ChildNode[], html: string) {
  const code = (n: Node) => (n instanceof Element ? Array.from(n.querySelectorAll('pre > code')) : [])
  const colored = Array.from(parsed(html).childNodes).flatMap(code)
  block.flatMap(code).forEach((el, k) => el.replaceChildren(...colored[k].childNodes))
}

function parsed(html: string): DocumentFragment {
  const box = document.createElement('div')
  box.innerHTML = html
  const out = document.createDocumentFragment()
  out.append(...box.childNodes)
  return out
}

/** What is between two of root's nodes (none: its start, its end). */
function from(root: HTMLElement, a: Node | undefined, b: Node | null): ChildNode[] {
  const out: ChildNode[] = []
  for (let n = a ? a.nextSibling : root.firstChild; n && n !== b; n = n.nextSibling) out.push(n)
  return out
}

/** Takes it out. */
function take(root: HTMLElement, a: Node | undefined, b: Node | null): DocumentFragment {
  const out = document.createDocumentFragment()
  out.append(...from(root, a, b))
  return out
}
