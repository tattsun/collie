import { useEffect } from 'preact/hooks'
import { signal } from '@preact/signals'
import { api } from './api'
import { agentCaps, homeProject, openCodeNews } from './store'
import type { Agent, ModelOpt } from './types'

// The models an agent offers. Most agents' come with the page's state.
// OpenCode's are those of my keys in a project, maybe thousands: asked for
// where they are chosen, by project (server: session/opencode_models.go).

/** My OpenCode's models in a project, as Collie knows them. */
export interface OpenCodeList {
  tag: string
  same?: boolean
  models: ModelOpt[]
  /** How many more OpenCode has than are listed. */
  cut?: number
  default?: string
  /** When it was so (ms). */
  listed?: number
  /** It is another project's of mine, until this one's is known. */
  stand?: boolean
  /** OpenCode is being asked. */
  asking?: boolean
  /** OpenCode 1: only a session lists its models. */
  v1?: boolean
  error?: string
}

const lists = signal<Record<string, OpenCodeList>>({})
/** How many projects' lists the page keeps. */
const KEPT = 4

type How = '' | 'ask' | 'refresh'
const under = new Map<string, Promise<void>>()

/** Fetches the list for a project: as Collie knows it, or asking OpenCode too if that may be old, or in any case (refresh). */
function load(pid: string, how: How): Promise<void> {
  const key = pid + how
  let p = under.get(key)
  if (!p) under.set(key, (p = fetchList(pid, how).finally(() => under.delete(key))))
  return p
}

async function fetchList(pid: string, how: How) {
  const get = (id: string, had?: OpenCodeList) =>
    api<OpenCodeList>('GET', `/api/projects/${id}/opencode/models?have=${encodeURIComponent(had?.tag || '')}${how && `&${how}=1`}`)
  const had = lists.value[pid]
  let got: OpenCodeList
  try {
    got = await get(pid, had)
    if (got.same && had) got = { ...got, models: had.models }
  } catch (e) {
    if (had) return
    // (A project on another server, of a version without this: my Home's.)
    const home = homeProject.value?.id
    got = home && home !== pid ? await get(home).then((l) => ({ ...l, stand: true }), () => ({ tag: '', models: [] })) : { tag: '', models: [], error: (e as Error).message }
  }
  if (!had || had.models !== got.models) for (const m of got.models) if (m.id === got.default) m.default = true
  const { [pid]: _, ...rest } = lists.value
  lists.value = { ...Object.fromEntries(Object.entries(rest).slice(1 - KEPT)), [pid]: got }
}

export interface AgentModels {
  /** Those it offers, maybe with one named "default" (the agent's own choice). */
  models: ModelOpt[]
  /** OpenCode's: how the list stands. Undefined while it is fetched. */
  list?: OpenCodeList
  openCode?: boolean
  /** Asks OpenCode again. */
  refresh: () => void
  /** Asks it if the list may be old. */
  ask: () => void
}

const CLAUDE = [{ id: 'opus', label: 'Opus' }, { id: 'sonnet', label: 'Sonnet' }, { id: 'haiku', label: 'Haiku' }]
const NONE: ModelOpt[] = []
/** (I have no project at all.) */
const NOWHERE: OpenCodeList = { tag: '', models: NONE }
const nothing = () => {}

/** The models of an agent whose list comes with the page's state. */
export function ownModels(agent: Agent): ModelOpt[] {
  const own = agentCaps.value[agent]?.models
  return own?.length ? own : agent === 'claude' ? CLAUDE : NONE
}

/** The models the agent offers me in the project (none: my Home). With ask, a list that may be old is asked for again now, not only when one chooses. */
export function useModels(agent: Agent, projectId = '', ask = false): AgentModels {
  const pid = agent === 'opencode' ? projectId || homeProject.value?.id || '' : ''
  const news = openCodeNews.value
  const list = pid ? lists.value[pid] : NOWHERE
  useEffect(() => {
    if (pid) void load(pid, ask ? 'ask' : '')
  }, [pid, ask])
  useEffect(() => {
    // ('': my keys changed, so the list may be old everywhere.)
    if (pid && news.n && (!news.project || news.project === pid)) void load(pid, ask && !news.project ? 'ask' : '')
  }, [news])
  // The news may be missed (the socket reconnects): look again meanwhile.
  useEffect(() => {
    if (!pid || !list?.asking) return
    const timer = setInterval(() => void load(pid, ''), 5000)
    return () => clearInterval(timer)
  }, [pid, list?.asking])
  if (agent === 'opencode') {
    return { models: list?.models || NONE, list, openCode: true, refresh: pid ? () => void load(pid, 'refresh') : nothing, ask: pid ? () => void load(pid, 'ask') : nothing }
  }
  return { models: ownModels(agent), refresh: nothing, ask: nothing }
}
