import { useEffect, useRef, useState } from 'preact/hooks'
import type { Agent, AgentDefaults, ModelOpt, ProjectPrefs, SessionPrefs } from '../types'
import { api } from '../api'
import { efforts, sessionPrefs, toast, toastError } from '../store'
import { useModels, type AgentModels } from '../openCodeModels'
import { t } from '../i18n'
import { AGENTS, agentName } from '../util'
import { ModelPicker, type Lead } from './ModelPicker'
import { Spinner } from './icons'

/** Changes my preferences for new sessions (the server tells my other devices). */
export async function patchSessionPrefs(patch: {
  agents?: Partial<Record<Agent, AgentDefaults>>
  instructions?: string
  theme?: string
  timezone?: string
  noCommentPush?: boolean
  room?: boolean
  avatar?: string
  bedtime?: { on?: boolean; start?: string; end?: string }
  autoContinue?: boolean
  /** (a mode of '' is the agent's default) */
  projects?: Record<string, ProjectPrefs>
}) {
  sessionPrefs.value = await api<SessionPrefs>('PATCH', '/api/me/session-prefs', patch)
}

/** The models to choose from (not the agent's "default" entry, which is the Default choice), keeping `current` even when it is not listed. */
export function modelOptions(models: ModelOpt[], current: string) {
  const opts = models.filter((m) => m.id !== 'default').map((m) => ({ id: m.id, label: m.label || m.id }))
  if (current && !opts.some((o) => o.id === current)) opts.push({ id: current, label: current })
  return opts
}

const OTHER = '\u0000other'
/** From this many models, they are chosen in a list to search (ModelPicker) also where the agent isn't OpenCode. */
const SEARCH_FROM = 30

/** What to type for a model of an agent the list doesn't have: its own form of model id. */
function modelPlaceholder(agent: Agent, listed: { id: string }[]) {
  if (agent === 'claude') return t('Model id, e.g. claude-opus-5-5')
  const eg = listed[0]?.id || ''
  return eg ? t('Model id, e.g. {id}', { id: eg }) : t('Model id')
}

/** A model picker that also takes a model id the agent doesn't list (one
 *  newer than its list, say): a select with Other…, or, for OpenCode and
 *  long lists, one to search. `lead` are the choices before the agent's
 *  models (Default…); `from` is what the agent offers (useModels). With
 *  `lazy`, an id typed in the box is passed on when it loses focus or on
 *  Enter, not at each key (where each change is saved at once). */
export function ModelSelect(p: { agent: Agent; value: string; onChange: (v: string) => void; lead: Lead[]; from: AgentModels; lazy?: boolean; label?: string }) {
  const listed = p.from.models.filter((m) => m.id !== 'default').map((m) => ({ id: m.id, label: m.label || m.id }))
  const known = p.lead.some((l) => l.value === p.value) || listed.some((m) => m.id === p.value)
  // Other… picked (the box stays while what is typed is a listed id).
  const [picked, setPicked] = useState(false)
  const [draft, setDraft] = useState(p.value)
  const box = useRef<HTMLInputElement>(null)
  useEffect(() => setPicked(false), [p.agent])
  // Changed from outside (another agent, the defaults): shown as it is.
  useEffect(() => {
    if (p.value !== draft.trim()) setDraft(p.value)
  }, [p.value])
  if (p.from.openCode || listed.length >= SEARCH_FROM) return <ModelPicker agent={p.agent} value={p.value} onChange={p.onChange} lead={p.lead} from={p.from} label={p.label} />
  const typing = picked || !known
  const commit = () => {
    const v = draft.trim()
    if (v !== p.value) p.onChange(v)
  }
  return (
    <>
      <select
        class="select"
        aria-label={p.label || t('Model')}
        value={typing ? OTHER : p.value}
        onChange={(e) => {
          const v = (e.target as HTMLSelectElement).value
          if (v === OTHER) {
            setPicked(true)
            setDraft(p.value)
            // (after the box shows: what was chosen is selected, typing replaces it)
            setTimeout(() => {
              box.current?.focus()
              box.current?.select()
            })
            return
          }
          setPicked(false)
          setDraft(v)
          p.onChange(v)
        }}
      >
        {p.lead.map((l) => (
          <option key={l.value} value={l.value}>
            {l.label}
          </option>
        ))}
        {listed.map((m) => (
          <option key={m.id} value={m.id}>
            {m.label}
          </option>
        ))}
        <option value={OTHER}>{t('Other…')}</option>
      </select>
      {typing && (
        <input
          ref={box}
          class="input mono"
          value={draft}
          aria-label={t('Model id')}
          placeholder={modelPlaceholder(p.agent, listed)}
          autocomplete="off"
          autocapitalize="off"
          spellcheck={false}
          onInput={(e) => {
            const v = (e.target as HTMLInputElement).value
            setDraft(v)
            if (!p.lazy) p.onChange(v.trim())
          }}
          onBlur={() => p.lazy && commit()}
          onKeyDown={(e) => {
            if (p.lazy && e.key === 'Enter') {
              e.preventDefault()
              commit()
            }
          }}
        />
      )}
      {typing && p.agent === 'antigravity' && <span class="field-h">{t('{agent} uses it only if it offers that model; otherwise it starts with its own default.', { agent: agentName(p.agent) })}</span>}
    </>
  )
}

/** What the agent says of a model ('' is the one it uses when none is chosen), if it does (Codex, OpenCode). */
const modelInfo = (models: ModelOpt[], model: string) => (model ? models.find((m) => m.id === model) : models.find((m) => m.default))

/** The reasoning efforts offered for a model ('' is the agent's own): the model's own where the agent lists them, keeping `current` even when it is not listed. */
export function effortOptions(agent: Agent, models: ModelOpt[], model: string, current: string) {
  const list = modelInfo(models, model)?.efforts || efforts.value[agent] || []
  return current && !list.includes(current) ? [...list, current] : list
}

/** The effort to keep when the model changes: none where the new model is known not to take it. */
export function effortFor(models: ModelOpt[], model: string, effort: string) {
  const own = modelInfo(models, model)?.efforts
  return !own || own.includes(effort) ? effort : ''
}

/** Says what becomes of an effort chosen for a model whose efforts aren't
 *  known: OpenCode's are each model's own. */
export function EffortHint(p: { agent: Agent; models: ModelOpt[]; model: string; effort: string }) {
  if (p.agent !== 'opencode' || !p.effort || modelInfo(p.models, p.model)?.efforts?.includes(p.effort)) return null
  return <span class="field-h">{t('If the model doesn’t take this effort, the session runs with the model’s own default.')}</span>
}

/** "Default", with the effort the model then uses where the agent says (Codex). */
export function defaultEffortLabel(models: ModelOpt[], model: string) {
  const d = modelInfo(models, model)?.defaultEffort
  return d ? t('Default ({name})', { name: d }) : t('Default')
}

/** Model and reasoning effort pickers; '' is the agent's own default. from:
 *  what the agent offers where the session will run (useModels). */
export function ModelEffortFields(p: { agent: Agent; from: AgentModels; model: string; effort: string; onChange: (model: string, effort: string) => void; lazy?: boolean }) {
  const { models } = p.from
  const opts = effortOptions(p.agent, models, p.model, p.effort)
  return (
    <div class="row gap wrap model-effort">
      <div class="field grow">
        <span class="field-l">{t('Model')}</span>
        <ModelSelect agent={p.agent} from={p.from} value={p.model} onChange={(m) => p.onChange(m, effortFor(models, m, p.effort))} lead={[{ value: '', label: t('Default') }]} lazy={p.lazy} />
      </div>
      <label class="field">
        <span class="field-l">{t('Effort')}</span>
        <select class="select" value={p.effort} disabled={!opts.length} onChange={(e) => p.onChange(p.model, (e.target as HTMLSelectElement).value)}>
          <option value="">{defaultEffortLabel(models, p.model)}</option>
          {opts.map((x) => (
            <option key={x} value={x}>
              {x}
            </option>
          ))}
        </select>
      </label>
      <EffortHint agent={p.agent} models={models} model={p.model} effort={p.effort} />
    </div>
  )
}

/** An agent's default model and effort. */
function AgentDefaultFields({ agent, d, onChange }: { agent: Agent; d: AgentDefaults; onChange: (d: AgentDefaults) => void }) {
  const from = useModels(agent)
  return (
    <div class="col gap">
      <b class="small">{agentName(agent)}</b>
      <ModelEffortFields agent={agent} from={from} model={d.model || ''} effort={d.effort || ''} lazy onChange={(model, effort) => onChange({ model, effort })} />
    </div>
  )
}

/** Settings: what the sessions I start get unless I choose otherwise. */
export function SessionPrefsCard() {
  const prefs = sessionPrefs.value
  const saved = prefs.instructions || ''
  const [text, setText] = useState(saved)
  const [busy, setBusy] = useState(false)
  // Saved on another device: show it, unless this one has unsaved edits.
  const [base, setBase] = useState(saved)
  useEffect(() => {
    if (text === base) setText(saved)
    setBase(saved)
  }, [saved])

  const run = async (fn: () => Promise<void>, done: string) => {
    setBusy(true)
    try {
      await fn()
      toast(done)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const setDefaults = (agent: Agent, d: AgentDefaults) => run(() => patchSessionPrefs({ agents: { [agent]: d } }), t('Saved'))

  return (
    <section class="card col gap" data-at="new-sessions">
      <h3>{t('New sessions')}</h3>
      <p class="dim small">{t('What the sessions you start get unless you choose otherwise, from New session or through your Home agent. Default leaves the choice to the agent.')}</p>
      {AGENTS.map((a) => (
        <AgentDefaultFields key={a} agent={a} d={prefs.agents[a] || {}} onChange={(d) => setDefaults(a, d)} />
      ))}
      <label class="field" data-at="instructions">
        <span class="field-l">{t('Instructions for all sessions')}</span>
        <textarea
          class="input env-edit"
          rows={5}
          value={text}
          placeholder={t('e.g. Write pull request titles in English and descriptions in Japanese.')}
          onInput={(e) => setText((e.target as HTMLTextAreaElement).value)}
        />
        <span class="field-h">
          {t('Given to every agent you start, in all of your projects and Home, as an addition to its system prompt. Your messages and the repository’s files (CLAUDE.md, AGENTS.md) are left as they are. Applies to sessions started from now on.')}
        </span>
      </label>
      <div class="modal-actions">
        <button class="btn" disabled={busy || text.trim() === saved} onClick={() => run(() => patchSessionPrefs({ instructions: text }), t('Saved — applies to sessions started from now on'))}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
    </section>
  )
}
