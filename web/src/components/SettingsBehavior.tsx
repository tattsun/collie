// Settings → How agents work: what my new sessions start with, what every
// agent of mine is told, which questions Home may answer for me, and Home's
// GPU.
import { useState } from 'preact/hooks'
import { ApiError } from '../api'
import { t } from '../i18n'
import { ownModels, useModels } from '../openCodeModels'
import { draftOver, hasDraft } from '../settingsDrafts'
import { sessionPrefs, toast, toastError } from '../store'
import type { Agent, AgentDefaults } from '../types'
import { AGENTS, agentName } from '../util'
import { HomeAnswerRules } from './HomeAnswers'
import { HomeContainer } from './HomeGpu'
import { ModelEffortFields, patchSessionPrefs } from './SessionPrefs'
import { ChangedElsewhere, SaveBar, SettingBlock, SettingRow } from './SettingRow'

const INSTRUCTIONS = 'behavior/instructions'

export function BehaviorTopic() {
  const told = [...(sessionPrefs.value.instructions || '')].length
  return (
    <>
      <SettingBlock at="new-sessions" title={t('Model and effort of new sessions')} lead={t('For the sessions you start, unless something else is chosen for one. Default leaves it to the agent.')}>
        {AGENTS.map((a) => {
          const d = sessionPrefs.value.agents[a] || {}
          return (
            <SettingRow key={a} name={agentName(a)} value={startsWith(a, d)}>
              {() => <Defaults agent={a} d={d} />}
            </SettingRow>
          )
        })}
      </SettingBlock>
      <SettingBlock title={t('Instructions for all sessions')}>
        <SettingRow
          at="instructions"
          name={t('You')}
          sub={t('Every agent you start')}
          value={!told ? t('None') : told === 1 ? t('1 character') : t('{n} characters', { n: told })}
          unsaved={hasDraft(INSTRUCTIONS)}
        >
          {() => <Instructions />}
        </SettingRow>
      </SettingBlock>
      <HomeAnswerRules />
      <HomeContainer />
    </>
  )
}

/** What a new session starts with, for its row. (OpenCode's models have
 *  their names only once the list is there, which is asked for when its row
 *  is opened: maybe thousands.) */
function startsWith(agent: Agent, d: AgentDefaults): string {
  const model = d.model && (ownModels(agent).find((m) => m.id === d.model)?.label || d.model)
  return [model || t('Default'), d.effort].filter(Boolean).join(' · ')
}

function Defaults({ agent, d }: { agent: Agent; d: AgentDefaults }) {
  const from = useModels(agent)
  const [, refused] = useState(0)
  const save = (model: string, effort: string) =>
    patchSessionPrefs({ agents: { [agent]: { model, effort } } }).then(
      () => toast(t('Saved')),
      (e) => {
        toastError(e)
        refused((n) => n + 1) // (drawn again: the fields show what is saved)
      },
    )
  return <ModelEffortFields agent={agent} from={from} model={d.model || ''} effort={d.effort || ''} lazy onChange={save} />
}

function Instructions() {
  const saved = sessionPrefs.value.instructions || ''
  const text = draftOver(INSTRUCTIONS, saved)
  const [busy, setBusy] = useState(false)
  const save = async (was: string) => {
    const typed = text.value
    setBusy(true)
    try {
      await patchSessionPrefs({ instructions: typed, instructionsWas: was })
      // (Kept without the space around it.)
      text.done(typed, sessionPrefs.value.instructions || '')
      toast(t('Saved — applies to sessions started from now on'))
    } catch (e) {
      // Changed on another device, which this page hadn't heard of yet.
      if (e instanceof ApiError && e.status === 409 && e.data?.now) sessionPrefs.value = e.data.now
      else toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        save(text.was)
      }}
    >
      <textarea
        class="input env-edit sr-long"
        rows={6}
        aria-label={t('Instructions for all sessions')}
        value={text.value}
        placeholder={t('e.g. Write pull request titles in English and descriptions in Japanese.')}
        onInput={(e) => text.set((e.target as HTMLTextAreaElement).value)}
      />
      {/* (While it is being saved, what is saved may come back before the answer.) */}
      {text.changed && !busy ? (
        <ChangedElsewhere now={saved || t('Empty')} busy={busy} onTake={text.drop} onSave={() => save(saved)} />
      ) : (
        <SaveBar dirty={text.dirty} busy={busy} onDrop={text.drop} />
      )}
      <p class="dim small">{t('Added to the system prompt of every agent you start, in all your projects and Home, from the next session on. Your messages and the repository’s files (CLAUDE.md, AGENTS.md) stay as they are.')}</p>
    </form>
  )
}
