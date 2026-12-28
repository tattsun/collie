// Changing a paddock's settings, each on its own, as a project's
// (projectSave.ts): the server gets what was changed and nothing else of the
// paddock, with what that was on this page.
import { effect } from '@preact/signals'
import { useState } from 'preact/hooks'
import { api, ApiError } from './api'
import { draftKeys, dropDrafts } from './settingsDrafts'
import { type Choice, type Saved, useChosen } from './settingsSave'
import { groupById, me, paddockHomes, paddocks, projects, sessions, stateLoaded, toast, toastError } from './store'
import type { Paddock } from './types'

/** What its owners set of a paddock (session.PaddockReq). */
export type PaddockSet = Partial<Pick<Required<Paddock>, 'name' | 'netAllow' | 'homeNet' | 'githubFitOnly' | 'allowOwn' | 'allowConnectors' | 'groupPlugins'>>

/** The paddock is mine to manage: my own, or a group's I own. */
export const paddockMine = (pd: Paddock) => (pd.ownerGroup ? groupById.value.get(pd.ownerGroup)?.myRole === 'owner' : pd.ownerUser === me.value?.id)

/** The key of what is typed for a paddock's setting. */
export const paddockKey = (pd: Paddock, what: string) => `paddocks/${pd.id}/${what}`

/** What only its owners have a field for. */
const OWNERS = /\/(name|hosts|homeNet|githubFitOnly|allowOwn|allowConnectors|groupPlugins|secret-.*)$/
// What has no row any more goes with what was typed there: a paddock that is
// gone, what I don't manage any more, and what may not be brought in now.
effect(() => {
  if (!stateLoaded.value) return
  for (const k of draftKeys('paddocks')) {
    const [, id, what] = k.split('/')
    if (id === 'new') continue
    const pd = paddocks.value.find((x) => x.id === id)
    if (!pd || (OWNERS.test(k) && !paddockMine(pd)) || (what === 'bring' && !pd.allowOwn) || (what === 'connectors' && !pd.allowConnectors)) dropDrafts(k)
  }
})

/** What the server says these are now, before its news of it comes. */
export function takePaddock(id: string, keys: string[], now: Paddock) {
  const those = Object.fromEntries(keys.map((k) => [k, now[k as keyof Paddock]]))
  paddocks.value = paddocks.value.map((x) => (x.id === id ? { ...x, ...those } : x))
}

export function usePaddockSave(pd: Paddock) {
  const [busy, setBusy] = useState(false)
  /** Saves these; was: what each was where it was changed. */
  const save = async (set: PaddockSet, was: PaddockSet, said: string): Promise<Saved> => {
    setBusy(true)
    try {
      takePaddock(pd.id, Object.keys(set), await api<Paddock>('PATCH', `/api/paddocks/${pd.id}`, { ...set, was }))
      toast(said)
      return 'saved'
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.data?.now) {
        takePaddock(pd.id, Object.keys(was), e.data.now)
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

type Choices = Pick<Required<Paddock>, 'homeNet' | 'githubFitOnly' | 'allowOwn' | 'allowConnectors'>
/** One of its settings with a few choices; less: lets agents there do less. */
export function usePaddockChoice<K extends keyof Choices>(pd: Paddock, key: K, saved: Choices[K], o: { less: (v: Choices[K]) => boolean; ask?: (v: Choices[K]) => string | undefined; said: (v: Choices[K]) => string }): Choice<Choices[K]> {
  const { save } = usePaddockSave(pd)
  return useChosen(paddockKey(pd, key), saved, { less: o.less, ask: o.ask, put: (v, was) => save({ [key]: v }, { [key]: was }, o.said(v)) })
}

/** Agents are at work there: in its projects, in its Homes, or in either. */
export function atWorkIn(pd: Paddock, where: 'projects' | 'homes' | 'all'): boolean {
  const ids = new Set([...(where === 'homes' ? [] : projects.value), ...(where === 'projects' ? [] : paddockHomes.value)].filter((p) => p.paddock === pd.id && (where !== 'projects' || !p.home)).map((p) => p.id))
  return sessions.value.some((s) => !s.archived && ids.has(s.projectId) && (s.status === 'running' || s.status === 'starting' || !!s.tasks?.length))
}
