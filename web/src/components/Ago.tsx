import { computed } from '@preact/signals'
import { memo } from 'preact/compat'
import { useMemo } from 'preact/hooks'
import { clock } from '../store'
import { ago } from '../util'

/** How long ago that was ("5m"), and it goes on by itself while the page
 *  stays open. In a long list, each tick draws only the times that say
 *  something else now, not the rows they are in. */
export const Ago = memo(function Ago({ at }: { at: number }) {
  const says = useMemo(() => computed(() => (void clock.value, ago(at))), [at])
  return <>{says.value}</>
})
