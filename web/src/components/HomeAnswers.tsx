import { signal } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import type { AnswerRule, Project } from '../types'
import { api, ApiError } from '../api'
import { answerRules, me, paddocks, projects, toast, toastError } from '../store'
import { t } from '../i18n'
import { draftKeys, draftOver, dropDrafts, hasDraft } from '../settingsDrafts'
import { IAlert, Spinner } from './icons'
import { ChangedElsewhere, SaveBar, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'

/** What a rule for no project in particular covers, in words. */
const everyIn = (paddock: string) => (paddock ? t('All projects in this paddock') : paddocks.value.length ? t('All projects outside paddocks') : t('All my projects'))
/** One wrong choice in a list doesn't let Home answer everywhere. */
const mayWiden = (name: string | undefined, every: string) => confirm(t('This rule covers only {name} now. Let it cover this instead: {all}?', { name: name || t('one project'), all: every }))

// Which questions my Home agent may answer for me (session/home_answers.go).
// Only I change the rules; adding one or changing one asks for my passkey
// (the server says so, and api() asks). A row for each of them: in Settings →
// How agents work, on a paddock's page, and on a project's.

/** A rule as it is typed. */
interface Typed {
  text: string
  /** By id; '' all of them. */
  project: string
}
/** Not chosen yet: a new rule covers all projects only where that is chosen. */
const NOT_CHOSEN = '?'
/** As the server has it (maxAnswerRules in internal/session/home_answers.go). */
const MOST = 20

interface Saved {
  rules: AnswerRule[]
  off?: string
  warnings?: { rule: string; word: string }[]
}

/** Why Home answers nothing, as the server last said. */
const off = signal('')
/** Asks which rules I have. */
export async function askAnswerRules() {
  const uid = me.peek()?.id
  const r = await api<Saved>('GET', '/api/me/home-answers')
  if (me.peek()?.id !== uid) return // (somebody else has signed in)
  answerRules.value = r.rules || []
  off.value = r.off || ''
}

/** Whose rules are shown: those that cover a project, all those for a
 *  paddock's Home, or without either mine for the Home outside paddocks. */
interface Of {
  project?: Project
  paddock?: string
}
/** The keys of what is typed: a rule's, wherever it is changed, is of the
 *  page that has all of them, which says so then. A new one is of the page
 *  it is typed on. */
const keysOf = ({ project, paddock = project?.paddock || '' }: Of) => {
  const rule = paddock ? `paddocks/${paddock}/rule-` : 'behavior/rule-'
  return { rule, fresh: project ? `projects/${project.id}/rule-new` : rule + 'new' }
}
const isNew = (key: string) => key.endsWith('/rule-new')

/** The rules that cover the project: its paddock's, or without one mine for
 *  the Home outside paddocks. */
export const rulesFor = (p: Project) => (answerRules.value || []).filter((r) => (r.paddock || '') === (p.paddock || '') && (!r.project || r.project === p.id))
/** What was typed into a rule that another device has deleted meanwhile: that is still there. */
const goneOf = (of: Of) => {
  const { rule } = keysOf(of)
  return draftKeys(rule.split('/').slice(0, -1).join('/')).filter((k) => k.startsWith(rule) && !isNew(k) && !answerRules.value?.some((r) => rule + r.id === k) && (!of.project || draftOver<Typed>(k, { text: '', project: '' }).was.project === of.project.id))
}
/** Those for a paddock's Home. */
export const paddockRules = (pd: string) => (answerRules.value || []).filter((r) => (r.paddock || '') === pd)
/** Whether something is typed into these rules. */
export const rulesUnsaved = (of: Of) => {
  const { rule, fresh } = keysOf(of)
  return hasDraft(fresh) || (of.project ? rulesFor(of.project) : paddockRules(of.paddock || '')).some((r) => hasDraft(rule + r.id)) || (answerRules.value !== null && goneOf(of).length > 0)
}

export const AnswersLead = () => (
  <>
    {t('When a session it watches asks something a rule covers, Home may answer, and tells you; you can revoke that. Approvals, and anything about deleting, publishing, money, permissions or secrets, always come to you.')}
    {off.value && <span class="warn sb-off">{t('Off: your Home runs directly on the server, not in a container, so it could change these rules itself.')}</span>}
  </>
)

/** Each saved on its own: what the others say, and what they cover, stays
 *  as it is on the server. */
export function AnswerRules({ project, paddock }: Of) {
  const [failed, setFailed] = useState(false)
  const [round, setRound] = useState(0)
  const all = answerRules.value
  const load = () =>
    askAnswerRules().then(
      () => setFailed(false),
      () => setFailed(true),
    )
  useEffect(() => void load(), [])
  const pd = project?.paddock || paddock || ''
  const mine = projects.value.filter((p) => !p.home && (p.paddock || '') === pd)
  const every = everyIn(pd)
  const nameOf = (id: string) => mine.find((p) => p.id === id)?.name
  const covers = (id: string) => (!id ? every : nameOf(id) ? t('Only in {name}', { name: nameOf(id)! }) : t('(a project you no longer see)'))
  const its = paddockRules(pd)
  const rules = project ? rulesFor(project) : its
  const { rule, fresh } = keysOf({ project, paddock: pd })
  const gone = all ? goneOf({ project, paddock: pd }) : []
  const form = { projects: mine, every, nameOf, load, paddock: pd, fresh: { text: '', project: project?.id || NOT_CHOSEN } }

  if (all === null)
    return (
      <p class="sr sr-wait">
        {failed ? (
          <span class="warn small" role="alert">
            <IAlert size={12} /> {t('This can’t be read right now.')}{' '}
            <button type="button" class="link-btn" onClick={load}>
              {t('Try again')}
            </button>
          </span>
        ) : (
          <Spinner />
        )}
      </p>
    )
  return (
    <>
      {rules.map((r) => (
        <SettingRow key={r.id} name={r.text} sub={covers(r.project || '')} unsaved={hasDraft(rule + r.id)}>
          {() => <RuleForm {...form} draft={rule + r.id} id={r.id} saved={{ text: r.text, project: r.project || '' }} />}
        </SettingRow>
      ))}
      {gone.map((k) => (
        <GoneRule key={k} draft={k} form={form} />
      ))}
      {!rules.length && !gone.length && <SettingFixed name={t('No rules yet')} sub={t('Every question comes to you')} value="" />}
      {its.length < MOST ? (
        // (Closed again once one is added.)
        <SettingRow key={round} name={t('Add a rule')} value="" unsaved={hasDraft(fresh)}>
          {() => <RuleForm {...form} draft={fresh} saved={form.fresh} onAdded={() => setRound((n) => n + 1)} />}
        </SettingRow>
      ) : (
        <SettingFixed name={t('Add a rule')} sub={t('There are {n}, which is as many as there may be', { n: MOST })} value="" />
      )}
    </>
  )
}

/** On How agents work: my rules for the Home outside paddocks. Those of a
 *  paddock's Home are on its page. */
export function HomeAnswerRules() {
  return (
    <>
      <SettingBlock at="home-answers" title={t('Questions Home may answer for you')} lead={<AnswersLead />}>
        <AnswerRules />
      </SettingBlock>
      {answerRules.value !== null && paddocks.value.length > 0 && (
        <SettingBlock title={t('Inside a paddock')} lead={t('Each paddock’s Home has rules of its own. Those above don’t reach in.')}>
          {paddocks.value.map((pd) => (
            <SettingLink key={pd.id} name={pd.name} value={rulesText(paddockRules(pd.id).length)} unsaved={rulesUnsaved({ paddock: pd.id })} href={`#/settings/paddocks/${pd.id}?at=home-answers`} />
          ))}
        </SettingBlock>
      )}
    </>
  )
}
export const rulesText = (n: number) => (!n ? t('None') : n === 1 ? t('1 rule') : t('{n} rules', { n }))

interface FormProps {
  projects: Project[]
  every: string
  nameOf: (id: string) => string | undefined
  load: () => void
  /** Whose Home they are for: a paddock's, or '' the one outside. */
  paddock: string
  /** A new one, before anything is typed. */
  fresh: Typed
}

/** What was typed into a rule that is gone meanwhile, to add it again or let it go. */
function GoneRule({ draft: key, form }: { draft: string; form: FormProps }) {
  const { text } = draftOver<Typed>(key, form.fresh).was
  return (
    <SettingRow name={text} sub={t('Deleted on another device')} unsaved>
      {() => <RuleForm {...form} draft={key} saved={form.fresh} />}
    </SettingRow>
  )
}

/** A rule's words and what it covers. Without id it is to be added, also one
 *  deleted meanwhile. */
function RuleForm({ id, draft: key, saved, projects: mine, every, nameOf, load, paddock, onAdded }: FormProps & { id?: string; draft: string; saved: Typed; onAdded?: () => void }) {
  const [busy, setBusy] = useState(false)
  const d = draftOver<Typed>(key, saved)
  const { text, project } = d.value
  const run = async (method: string, path: string, body: unknown, saved: () => void) => {
    setBusy(true)
    try {
      const had = new Set((answerRules.peek() || []).map((r) => r.id))
      const r = await api<Saved>(method, '/api/me/home-answers' + path, body)
      answerRules.value = r.rules || []
      const word = method === 'DELETE' ? undefined : r.warnings?.find((w) => (id ? w.rule === id : !had.has(w.rule)))?.word
      toast(method === 'DELETE' ? t('Deleted') : word ? t('Saved. Home never answers questions that mention “{word}”, whatever a rule says, so those still come to you.', { word }) : t('Saved'))
      saved()
    } catch (e) {
      // Changed or deleted on another device, which this page hadn't heard of yet.
      if (e instanceof ApiError && e.status === 409 && e.data?.now) answerRules.value = e.data.now
      else {
        toastError(e)
        if (e instanceof ApiError && e.status === 404) load()
      }
    } finally {
      setBusy(false)
    }
  }
  const save = async (was: Typed) => {
    const typed = d.value
    if (id && was.project && !typed.project && !mayWiden(nameOf(was.project), every)) return
    if (id) await run('PUT', '/' + id, { ...typed, was }, () => d.done(typed, { ...typed, text: typed.text.trim() }))
    else
      await run('POST', '', { ...typed, paddock }, () => {
        dropDrafts(key)
        onAdded?.()
      })
  }
  const remove = () => {
    if (confirm(t('Delete this rule? The questions it covers come to you again.'))) void run('DELETE', '/' + id, undefined, () => dropDrafts(key))
  }
  const ready = !!text.trim() && project !== NOT_CHOSEN
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready) save(d.was)
      }}
    >
      <label class="field">
        <span class="field-l">{t('Which questions, and how to answer')}</span>
        <textarea class="input sr-long" rows={3} maxLength={300} value={text} placeholder={t('e.g. Assigning protocol numbers: take the next free one.')} onInput={(e) => d.set({ text: (e.target as HTMLTextAreaElement).value, project })} />
      </label>
      <label class="field">
        <span class="field-l">{t('Where it applies')}</span>
        <select class="select" value={project} onChange={(e) => d.set({ text, project: (e.target as HTMLSelectElement).value })}>
          {project === NOT_CHOSEN && (
            <option value={NOT_CHOSEN} disabled>
              {t('Choose…')}
            </option>
          )}
          <option value="">{every}</option>
          {mine.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
          {project && project !== NOT_CHOSEN && !nameOf(project) && <option value={project}>{t('(a project you no longer see)')}</option>}
        </select>
      </label>
      {d.changed && !busy && id ? (
        <ChangedElsewhere now={`${saved.text} (${saved.project ? nameOf(saved.project) || t('(a project you no longer see)') : every})`} busy={busy} onTake={d.drop} onSave={() => save(saved)} />
      ) : (
        <SaveBar dirty={d.dirty} ready={ready} busy={busy} onDrop={() => dropDrafts(key)} />
      )}
      {id && (
        <div>
          <button type="button" class="btn small danger" disabled={busy} onClick={remove}>
            {t('Delete')}
          </button>
        </div>
      )}
    </form>
  )
}
