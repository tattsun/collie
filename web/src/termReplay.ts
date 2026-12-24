import type { Terminal } from '@xterm/xterm'

// On connecting, the server first sends the scrollback some terminal has
// already shown (internal/term, Term.Attach). Programs leave queries to the
// terminal in it: what it is (DA), where its cursor is (DSR), a mode's
// state (DECRQM), a setting (DECRQSS), its colors (OSC 4, 10, 11, 12 with
// `?`). xterm.js answers whatever it reads, and its answers go to the
// shell as if typed: TUIs such as opencode left `rgb:…` and `$y` at the
// prompt each time the terminal was opened again. Those queries
// were answered when they were printed, so while the terminal reads the
// replay it skips them; the rest of the scrollback is drawn as usual.
// Turning focus reports on (DECSET 1004) reports the focus at once: that
// report is held back too.
//
// Only the parsing of the replay is affected. The user's keys and mouse
// come from the page's events, before or after it (xterm.js parses one
// write in one go), and the focus they report is off until the replay
// turns it on (the terminal is reset before it). What's written after the
// replay (what no terminal has seen yet, then new output) is answered as
// always.

const FOCUS = /^\x1b\[[IO]$/

export type ReplayGuard = {
  /** Writes a replayed scrollback. */
  replay(data: Uint8Array | string, done?: () => void): void
  /** Whether what the terminal sends (onData) goes to the shell. */
  passes(data: string): boolean
}

export function replayGuard(term: Terminal): ReplayGuard {
  let reading = 0 // replays written and not parsed yet
  const skip = () => reading > 0
  // A color is set or queried by the same sequence: skip only queries.
  const skipQuery = (data: string) => skip() && data.split(';').includes('?')
  // (Called before xterm.js's own handlers, and true stops there. They go
  // with the terminal.)
  const p = term.parser
  p.registerCsiHandler({ final: 'c' }, skip) // DA1
  p.registerCsiHandler({ prefix: '>', final: 'c' }, skip) // DA2
  p.registerCsiHandler({ final: 'n' }, skip) // DSR, CPR
  p.registerCsiHandler({ prefix: '?', final: 'n' }, skip) // DECDSR
  p.registerCsiHandler({ intermediates: '$', final: 'p' }, skip) // DECRQM
  p.registerCsiHandler({ prefix: '?', intermediates: '$', final: 'p' }, skip) // DECRQM, private modes
  p.registerDcsHandler({ intermediates: '$', final: 'q' }, skip) // DECRQSS
  for (const id of [4, 10, 11, 12]) p.registerOscHandler(id, skipQuery) // colors
  return {
    replay(data, done) {
      reading++
      // (Called once it has been parsed, before anything written after it.)
      term.write(data, () => {
        reading--
        done?.()
      })
    },
    passes: (data) => !(reading > 0 && FOCUS.test(data)),
  }
}
