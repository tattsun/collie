// Saving a setting on its own. What lets agents do less is saved as it is
// tapped; what lets them do more takes Save, and the questions and the
// passkey check that go with it. When it isn't saved, as after one of those
// was left, it is what is saved again, but for what was typed. The server is
// told what each was here: what another device has saved meanwhile stays.
import { useState } from 'preact/hooks'
import { t } from './i18n'
import { draftOf, draftOver, same } from './settingsDrafts'
import { toast } from './store'

/** What came of it: failed also when I didn't confirm that it is me. */
export type Saved = 'saved' | 'changed' | 'failed'

export const meanwhile = () => toast(t('This was changed on another device meanwhile. Here is what it is now.'), 'error')
/** The question before a change, if it takes one. */
const asked = (ask: string | undefined) => !ask || confirm(ask)

export interface Choice<T> {
  /** What is chosen, or else what is saved. */
  value: T
  busy: boolean
  /** Chosen: saved at once if that lets agents do less, else once Save is tapped (waits). */
  pick: (v: T) => void
  waits: boolean
  save: () => void
  drop: () => void
  /** Another device has saved something else since it was chosen. */
  changed: boolean
  saveOver: () => void
}

/** A choice of a few. key: its draft's; less: lets agents do less than what
 *  is set; ask: the question before; put: saves v over what it was. */
export function useChosen<T>(key: string, saved: T, o: { less?: (v: T) => boolean; ask?: (v: T) => string | undefined; put: (v: T, was: T) => Promise<Saved> }): Choice<T> {
  const d = draftOver<T>(key, saved)
  const [busy, setBusy] = useState(false)
  /** The one being saved at once. */
  const [going, setGoing] = useState<{ v: T } | null>(null)
  const put = async (v: T, was: T): Promise<Saved> => {
    if (!asked(o.ask?.(v))) return 'failed'
    setBusy(true)
    try {
      return await o.put(v, was)
    } finally {
      setBusy(false)
    }
  }
  const atOnce = async (v: T) => {
    d.drop()
    setGoing({ v })
    if ((await put(v, saved)) === 'changed') meanwhile()
    setGoing(null)
  }
  const asChosen = async (was: T) => {
    const v = d.value
    const came = await put(v, was)
    if (came === 'saved') d.done(v)
    // (Changed meanwhile: what it is now is shown next to it.)
    else if (came === 'failed') d.drop()
  }
  return {
    value: going ? going.v : d.value,
    busy,
    pick: (v) => {
      if (busy) return
      if (!same(v, saved) && o.less?.(v)) void atOnce(v)
      else d.set(v)
    },
    waits: d.dirty,
    save: () => void asChosen(d.was),
    drop: d.drop,
    changed: d.changed && !busy,
    saveOver: () => void asChosen(saved),
  }
}

export interface Switches {
  on: (x: string) => boolean
  busy: boolean
  /** Off is saved at once, on once Save is tapped (waits). */
  flip: (x: string, on: boolean) => void
  waits: boolean
  save: () => void
  drop: () => void
}

/** Things of a list of which some are on, saved as the list of those. What
 *  is turned on and not saved yet adds to whatever is on by then, also on
 *  another device. saved: those that are on; there: all there are, once that is known. */
export function useSwitches(key: string, saved: string[], there: string[] | null, o: { ask?: () => string | undefined; put: (now: string[], was: string[]) => Promise<Saved> }): Switches {
  const d = draftOf<string[]>(key, [])
  const adds = d.value.filter((x) => !saved.includes(x) && (!there || there.includes(x)))
  // (On already, or gone, meanwhile: nothing is left to save of it.)
  if (adds.length < d.value.length) queueMicrotask(() => d.set(adds))
  const [busy, setBusy] = useState(false)
  const [going, setGoing] = useState('')
  const put = async (now: string[]): Promise<Saved> => {
    if (!asked(o.ask?.())) return 'failed'
    setBusy(true)
    try {
      const came = await o.put(now, saved)
      if (came === 'changed') meanwhile()
      return came
    } finally {
      setBusy(false)
    }
  }
  return {
    on: (x) => (saved.includes(x) && x !== going) || adds.includes(x),
    busy,
    flip: (x, on) => {
      if (busy) return
      if (on) d.set([...adds, x])
      else if (adds.includes(x)) d.set(adds.filter((y) => y !== x))
      else {
        setGoing(x)
        void put(saved.filter((y) => y !== x)).then(() => setGoing(''))
      }
    },
    waits: adds.length > 0,
    save: () =>
      void put([...saved, ...adds]).then((came) => {
        if (came !== 'changed') d.drop()
      }),
    drop: d.drop,
  }
}
