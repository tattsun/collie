import { useEffect } from 'preact/hooks'
import { api } from './api'
import { farRuntime } from './store'
import type { Project, ProjectRuntime } from './types'

/** Asks how containers and agents stand on the server running a project
 *  shown from elsewhere (its settings and new sessions go by that). */
export async function loadRuntime(p: Project | null | undefined) {
  if (!p?.elsewhere) return
  await api<ProjectRuntime>('GET', `/api/projects/${p.id}/runtime`)
    .then((r) => (farRuntime.value = { ...farRuntime.value, [p.id]: r }))
    .catch(() => {})
}

/** loadRuntime when the project shows, and again every so often while it
 *  does (an image may be building there). */
export function useRuntime(p: Project | null | undefined, every = 0) {
  const id = p?.elsewhere ? p.id : ''
  useEffect(() => {
    if (!id) return
    loadRuntime(p)
    if (!every) return
    const timer = setInterval(() => loadRuntime(p), every)
    return () => clearInterval(timer)
  }, [id])
}
