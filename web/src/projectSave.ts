// Changing a project's settings, each on its own. The server gets what was
// changed and nothing else of the project, with what that was on this page:
// what another device has saved meanwhile stays, and is shown.
import { effect } from '@preact/signals'
import { useState } from 'preact/hooks'
import { api, ApiError } from './api'
import { t } from './i18n'
import { draftOver, dropDrafts, hasDraft, same } from './settingsDrafts'
import { projects, toast, toastError } from './store'
import type { Project } from './types'

/** What can be changed of a project (session.PatchProjectReq). */
export interface ProjectSet {
  runtime?: 'host' | 'container'
  memory?: string
  cpus?: string
  pids?: number
  nested?: boolean
  gpu?: string
  network?: '' | 'allowlist'
  netAllow?: string[]
  image?: string
  checkCommand?: string
}

/** The key of what is typed for a project's setting. */
export const draftKey = (p: Project, what: string) => `projects/${p.id}/${what}`

/** What is set only for a project in containers. */
const WALLS = ['network', 'hosts', 'memory', 'cpus', 'pids', 'image', 'nested', 'gpu', 'plugins']
// One that is moved onto the server itself, here or on another device, has no
// rows for them any more: what was typed there goes with them.
effect(() => {
  for (const p of projects.value) if (p.runtime !== 'container' && hasDraft(`projects/${p.id}`)) for (const x of WALLS) if (hasDraft(draftKey(p, x))) dropDrafts(draftKey(p, x))
})

/** What the server says these are now, before its news of it comes. */
export function takeProject(id: string, keys: string[], now: Project) {
  const those = Object.fromEntries(keys.map((k) => [k, now[k as keyof Project]]))
  projects.value = projects.value.map((p) => (p.id === id ? { ...p, ...those } : p))
}

/** What came of it: failed also when I didn't confirm that it is me. */
export type Saved = 'saved' | 'changed' | 'failed'

export function useProjectSave(p: Project) {
  const [busy, setBusy] = useState(false)
  /** Saves these; was: what each was where it was changed. */
  const save = async (set: ProjectSet, was: ProjectSet, said: string): Promise<Saved> => {
    setBusy(true)
    try {
      takeProject(p.id, Object.keys(set), await api<Project>('PATCH', `/api/projects/${p.id}`, { ...set, was }))
      toast(said)
      return 'saved'
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.data?.now) {
        takeProject(p.id, Object.keys(was), e.data.now)
        return 'changed'
      }
      toastError(e)
      return 'failed'
    } finally {
      setBusy(false)
    }
  }
  return { busy, save }
}

type Choices = Pick<Required<ProjectSet>, 'runtime' | 'nested' | 'gpu' | 'network' | 'image'>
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

/** A choice of a few, of which some let agents do less than what is set
 *  (less). When it isn't saved, as after a question or a passkey check that
 *  was left, it is what is saved again. ask: the question before; also: what
 *  goes with it, and what that was. */
export function useChoice<K extends keyof Choices>(p: Project, key: K, saved: Choices[K], o: { less?: (v: Choices[K]) => boolean; ask?: string; said: string; also?: (v: Choices[K]) => [ProjectSet, ProjectSet] }): Choice<Choices[K]> {
  type T = Choices[K]
  const d = draftOver<T>(draftKey(p, key), saved)
  const { busy, save } = useProjectSave(p)
  /** The one being saved at once. */
  const [going, setGoing] = useState<{ v: T } | null>(null)
  const put = async (v: T, over: T): Promise<Saved> => {
    if (o.ask && !confirm(o.ask)) return 'failed'
    const [set, was] = o.also?.(v) || [{}, {}]
    return save({ [key]: v, ...set }, { [key]: over, ...was }, o.said)
  }
  const atOnce = async (v: T) => {
    d.drop()
    setGoing({ v })
    if ((await put(v, saved)) === 'changed') toast(t('This was changed on another device meanwhile. Here is what it is now.'), 'error')
    setGoing(null)
  }
  const asChosen = async (over: T) => {
    const v = d.value
    const came = await put(v, over)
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

export const RESTARTS = () => t('Saved — each container applies it when it next restarts')
export const WORKING = () => t('Agents in this project are working. Saving restarts them in the new environment. Continue?')
