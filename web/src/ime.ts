import { useRef } from 'preact/hooks'
import type { RefObject } from 'preact'

/** Text still being converted by the keyboard (the underlined part), and a
 *  way to end that before the page itself sets the field's text.
 *
 *  iOS's keyboard keeps its own copy of that text, and tapping a button
 *  doesn't end it. When the page then sets the field's value (Send empties
 *  it), WebKit and the keyboard fall out of step and the keyboard stops
 *  offering conversion candidates
 *  (https://bugs.webkit.org/show_bug.cgi?id=215736). Taking the focus off
 *  the field and giving it straight back ends the conversion and starts the
 *  keyboard afresh; iOS keeps the keyboard up as long as this happens within
 *  the tap. */
export function useComposition(ta: RefObject<HTMLTextAreaElement | null>) {
  const on = useRef(false)
  /** For the field: onCompositionStart/End. */
  const props = {
    onCompositionStart: () => {
      on.current = true
    },
    onCompositionEnd: () => {
      on.current = false
    },
  }
  /** Call it from the tap, before setting the field's text. */
  const settle = () => {
    const el = ta.current
    if (!on.current || !el || document.activeElement !== el) return
    on.current = false
    el.blur()
    el.focus({ preventScroll: true })
  }
  return { props, settle }
}
