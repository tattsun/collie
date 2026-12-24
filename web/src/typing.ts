// Whether the phone's on-screen keyboard is up, for which the tab bar steps
// aside, apart from the page (scripts/typing-check.mjs has one of its own).

export interface Page {
  doc: EventTarget
  /** what says that the view's height changed */
  view: EventTarget
  height: () => number
  /** a text field has the focus */
  inText: () => boolean
}

/** How long a finger is waited for, should its end never be told, and how
 *  long its click once it is up (iOS may first wait for a second tap). */
const HELD = 3000
const CLICK = 500

/** Tells set when the on-screen keyboard is (probably) up: a text field has
 *  the focus on a touch screen.
 *
 *  That it went is told only once no tap is under way. The tab bar comes back
 *  then and moves the page up, and a tap takes the focus from the field
 *  before its click (and after its pointerup): moved in between, the button
 *  was gone from under the finger, and the tap did nothing. */
export function watchTyping(page: Page, set: (up: boolean) => void) {
  let tap: ReturnType<typeof setTimeout> | undefined
  let down = false // to be told after the tap
  const tell = (up: boolean) => {
    down = !up && tap !== undefined
    if (!down) set(up)
  }
  const tapFor = (ms: number) => () => {
    clearTimeout(tap)
    tap = setTimeout(() => {
      tap = undefined
      if (down) tell(false)
    }, ms)
  }
  page.doc.addEventListener('pointerdown', tapFor(HELD), true)
  page.doc.addEventListener('pointerup', tapFor(CLICK), true)
  page.doc.addEventListener('pointercancel', tapFor(0), true) // (it scrolls)
  page.doc.addEventListener('click', tapFor(0), true)

  // The view's height without the keyboard: measured while no field has the
  // focus, but not lowered as the focus leaves one (the keyboard is still up).
  let full = page.height()
  const check = (focused: boolean, resized?: boolean) => {
    const h = page.height()
    if (!page.inText()) {
      full = resized ? h : Math.max(full, h)
      tell(false)
      return
    }
    // A field just got the focus: the keyboard is on its way. Later, the
    // view's height tells: Android's back button hides the keyboard and
    // leaves the field focused.
    tell(focused || h < full - 120)
  }
  page.doc.addEventListener('focusin', () => check(true))
  // Focus moving between two fields passes through the body: look once it has landed.
  page.doc.addEventListener('focusout', () => setTimeout(() => check(false), 0))
  page.view.addEventListener('resize', () => check(false, true))
}
