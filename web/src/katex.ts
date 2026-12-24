// KaTeX and its styles: a chunk of its own, loaded with the first formula
// shown in Markdown (see markdown.ts).
import katex from 'katex'
import 'katex/dist/katex.min.css'

/** The TeX source tex typeset as HTML (display: a formula of its own,
 *  centred; else in the line). Formulas come from agents and anyone who
 *  writes an issue: no links, no HTML, no sizes beyond the screen. */
export function typeset(tex: string, display: boolean): string {
  return katex.renderToString(tex, {
    displayMode: display,
    throwOnError: false,
    errorColor: 'var(--red)',
    trust: false,
    strict: false,
    maxSize: 10,
    maxExpand: 1000,
  })
}
