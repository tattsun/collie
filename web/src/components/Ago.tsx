import { computed } from '@preact/signals'
import { memo } from 'preact/compat'
import { useMemo } from 'preact/hooks'
import { clock } from '../store'
import { ago, until } from '../util'

interface At {
  at: number
  /** The sentence the time is in, if it is in one: "updated 5m". */
  says?: (time: string) => string
}

/** How long ago that was ("5m"), and it goes on by itself while the page
 *  stays open. In a long list, each tick draws only the times that say
 *  something else now, not the rows they are in. ago-check.mjs fails for a
 *  time that is written without it. */
export const Ago = memo(function Ago({ at, says }: At) {
  return <>{useGoing(ago, at, says)}</>
})

/** The same for the time that is left until then. */
export const Until = memo(function Until({ at, says }: At) {
  return <>{useGoing(until, at, says)}</>
})

function useGoing(words: (ms: number) => string, at: number, says?: At['says']) {
  const text = useMemo(() => computed(() => (void clock.value, says ? says(words(at)) : words(at))), [at, says])
  return text.value
}
