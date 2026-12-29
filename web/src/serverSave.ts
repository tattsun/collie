// The server's settings, the admins': reading them, and saving some of them.
// The server is told what each was on this page: with something else there by
// now, saved by another admin or on another device, it changes nothing.
import { effect } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import { api, ApiError } from './api'
import { t, ts } from './i18n'
import { dropDrafts, hasDraft } from './settingsDrafts'
import type { Saved } from './settingsSave'
import { me, stateLoaded, toast, toastError } from './store'

/** What admins read and change of the server (ops.go, settingsView). */
export interface ServerSettings {
  /** how many runs of a schedule keep their sessions (0: all) */
  keepScheduleRuns: number
  /** days after which archived sessions are deleted (0: never) */
  archiveDays: number
  /** running containers a person may have (0: no limit) */
  maxContainers: number
  metricsPublic: boolean
  containerMemory: string
  containerCpus: string
  containerPids: number
  /** the server's own limits: what an empty one means (none where there are no containers) */
  serverLimits?: { memory?: string; cpus?: string; pids?: number }
  machine?: { memory: number; cpus: number }
}

// (Not an admin any more: nothing of this is theirs to send.)
effect(() => {
  if (stateLoaded.value && !me.value?.admin && hasDraft('resources')) dropDrafts('resources')
})

export interface ServerSaving {
  /** null: not read yet. */
  now: ServerSettings | null
  /** Why they couldn't be read. */
  failed: string
  load: () => void
  save: (set: Partial<ServerSettings>, was: Partial<ServerSettings>, said?: string) => Promise<Saved>
}

export function useServerSettings(): ServerSaving {
  const [now, setNow] = useState<ServerSettings | null>(null)
  const [failed, setFailed] = useState('')
  const load = () => {
    setFailed('')
    void api<ServerSettings>('GET', '/api/admin/settings')
      .then(setNow)
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  }
  useEffect(load, [])
  return {
    now,
    failed,
    load,
    save: async (set, was, said = t('Saved')) => {
      try {
        setNow(await api<ServerSettings>('PATCH', '/api/admin/settings', { ...set, was }))
        toast(said)
        return 'saved'
      } catch (e) {
        if (e instanceof ApiError && e.status === 409 && e.data?.now) {
          setNow(e.data.now)
          return 'changed'
        }
        toastError(e)
        return 'failed'
      }
    },
  }
}
