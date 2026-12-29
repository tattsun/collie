// Changing a project's settings, each on its own. The server gets what was
// changed and nothing else of the project, with what that was on this page:
// what another device has saved meanwhile stays, and is shown.
import { effect } from '@preact/signals'
import { useState } from 'preact/hooks'
import { api, ApiError } from './api'
import { t } from './i18n'
import { dropDrafts, hasDraft } from './settingsDrafts'
import { type Choice, type Saved, useChosen } from './settingsSave'
import { homeProject, paddockHomes, projects, toast, toastError } from './store'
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

/** What the server says these are now, before its news of it comes: of a
 *  project, or of a Home of mine. */
export function takeProject(id: string, keys: string[], now: Project) {
  const those = Object.fromEntries(keys.map((k) => [k, now[k as keyof Project]]))
  const take = (p: Project) => (p.id === id ? { ...p, ...those } : p)
  if (homeProject.value?.id === id) homeProject.value = take(homeProject.value)
  else if (paddockHomes.value.some((h) => h.id === id)) paddockHomes.value = paddockHomes.value.map(take)
  else projects.value = projects.value.map(take)
}

/** Saves these; was: what each was where it was changed. */
export async function saveProject(id: string, set: ProjectSet, was: ProjectSet, said: string): Promise<Saved> {
  try {
    takeProject(id, Object.keys(set), await api<Project>('PATCH', `/api/projects/${id}`, { ...set, was }))
    toast(said)
    return 'saved'
  } catch (e) {
    if (e instanceof ApiError && e.status === 409 && e.data?.now) {
      takeProject(id, Object.keys(was), e.data.now)
      return 'changed'
    }
    toastError(e)
    return 'failed'
  }
}

export function useProjectSave(p: Project) {
  const [busy, setBusy] = useState(false)
  const save = async (set: ProjectSet, was: ProjectSet, said: string): Promise<Saved> => {
    setBusy(true)
    try {
      return await saveProject(p.id, set, was, said)
    } finally {
      setBusy(false)
    }
  }
  return { busy, save }
}

type Choices = Pick<Required<ProjectSet>, 'runtime' | 'nested' | 'gpu' | 'network' | 'image'>

/** A choice of a few, of which some let agents do less than what is set
 *  (less). ask: the question before; also: what goes with it, and what that
 *  was. */
export function useChoice<K extends keyof Choices>(p: Project, key: K, saved: Choices[K], o: { less?: (v: Choices[K]) => boolean; ask?: string; said: string; also?: (v: Choices[K]) => [ProjectSet, ProjectSet] }): Choice<Choices[K]> {
  const { save } = useProjectSave(p)
  return useChosen(draftKey(p, key), saved, {
    less: o.less,
    ask: () => o.ask,
    put: (v, over) => {
      const [set, was] = o.also?.(v) || [{}, {}]
      return save({ [key]: v, ...set }, { [key]: over, ...was }, o.said)
    },
  })
}

export const RESTARTS = () => t('Saved — each container applies it when it next restarts')
export const WORKING = () => t('Agents in this project are working. Saving restarts them in the new environment. Continue?')
