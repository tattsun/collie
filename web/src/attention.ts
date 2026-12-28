// Which sessions need me or have news for me: what the number in the
// tab's title counts (attention in store.ts), and what the lists mark as
// waiting or failed.
// No imports but types: scripts/attention-check.mjs loads it on its own.
import type { Session } from './types'

// A failure shows until I've seen it (the session is unread for me till
// then): after that the session looks as it is, ready for a message, and
// its timeline still says what went wrong.

/** How its last turn failed, while nothing new has started since and I haven't seen it. */
export const turnFailed = (s: Session) => (s.unread && (s.status === 'idle' || s.status === 'stopped') ? s.failed : undefined)
/** Stopped with an error I haven't seen: the agent itself, or its last turn (a usage limit…). */
export const failed = (s: Session) => (s.status === 'error' && !!s.unread) || !!turnFailed(s)

/** Waits for an answer: an approval or a question, or, in a Home conversation, its agent's request to mark issues Done. */
export const waitsForAnswer = (s: Session) => s.status === 'waiting' || (s.doneAsk || 0) > 0

/** Whether the title's number counts a session of mine: it waits for me,
 *  failed, or has news I haven't read. Not news my Home tells me
 *  (homeTells): that counts once, as the Home conversation it arrives in.
 *  A failure counts even so, as the list has it under Needs you.
 *  (NeedsYou in internal/session/bedtime.go goes by the same rule.) */
export const wantsMe = (s: Session) => !s.archived && (waitsForAnswer(s) || failed(s) || (!!s.unread && !s.homeTells))

/** At work, in a turn or in the background. */
export const busy = (s: Session) => s.status === 'running' || s.status === 'starting' || !!s.tasks?.length

/** What the list says of a session in a word:
 *  needs    it waits for me
 *  waiting  someone else's: it waits for them
 *  failed   it failed, and I haven't seen it
 *  working  its agent is at work, in a turn or in the background
 *  later    Collie goes on with it by itself, after a usage limit
 *  new      it has news I haven't read (not news my Home tells me: that
 *           is new in the Home conversation it arrives in)
 *  done     none of these: nothing goes on, and I have read what there is */
export type ListState = 'needs' | 'waiting' | 'failed' | 'working' | 'later' | 'new' | 'done'

export function listState(s: Session, mine: boolean): ListState {
  if (waitsForAnswer(s)) return mine ? 'needs' : 'waiting'
  if (failed(s)) return 'failed'
  if (busy(s)) return 'working'
  if (s.autoContinue) return 'later'
  return s.unread && !s.homeTells && !s.archived ? 'new' : 'done'
}
