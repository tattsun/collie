import { signal } from '@preact/signals'
import { useEffect, useRef, useState } from 'preact/hooks'
import type { AnswerRule, Project } from '../types'
import { api, ApiError } from '../api'
import { answerRules, me, paddocks, projects, toast, toastError } from '../store'
import { lang, t } from '../i18n'
import { draftKeys, draftOver, dropDrafts, hasDraft } from '../settingsDrafts'
import { IAlert, IX, Spinner } from './icons'
import { ChangedElsewhere, SaveBar, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'

/** A rule as it is edited here (no id yet: a new one). */
interface Row {
  id: string
  text: string
  project: string
  key: string
}

/** What a rule for no project in particular covers, in words. */
const everyIn = (paddock: string) => (paddock ? t('All projects in this paddock') : paddocks.value.length ? t('All projects outside paddocks') : t('All my projects'))
/** One wrong choice in a list doesn't let Home answer everywhere. */
const mayWiden = (name: string | undefined, every: string) => confirm(t('This rule covers only {name} now. Let it cover this instead: {all}?', { name: name || t('one project'), all: every }))

const row = (r: AnswerRule): Row => ({ id: r.id, text: r.text, project: r.project || '', key: r.id })

// Which questions my Home agent may answer for me (session/home_answers.go).
// Only I change the rules; adding one or changing one asks for my passkey
// (the server says so, and api() asks).

/** On a paddock's page: the rules for the Home there. */
export function HomeAnswersCard({ paddock: pd }: { paddock: string }) {
  const [off, setOff] = useState('')
  const [rows, setRows] = useState<Row[] | null>(null)
  const [busy, setBusy] = useState(false)
  const all = answerRules.value
  useEffect(() => {
    api<{ rules: AnswerRule[]; off?: string }>('GET', '/api/me/home-answers')
      .then((r) => {
        answerRules.value = r.rules || []
        setOff(r.off || '')
      })
      .catch(toastError)
  }, [])
  const shown = (r: { paddock?: string }) => (r.paddock || '') === pd
  const saved = (all || []).filter(shown).map(row)
  const same = (a: Row[], b: Row[]) => JSON.stringify(a.map(({ key: _, ...r }) => r)) === JSON.stringify(b.map(({ key: _, ...r }) => r))
  const dirty = (list: Row[]) => !same(list, saved)
  // The saved rules the rows started from: saved again on another device,
  // they show here, unless this one has unsaved edits.
  const base = useRef<Row[] | null>(null)
  useEffect(() => {
    if (all === null) return
    if (rows === null || base.current === null || same(rows, base.current)) setRows(saved)
    base.current = saved
  }, [all])
  if (all === null || rows === null) return null
  const mine = projects.value.filter((p) => !p.home && (p.paddock || '') === pd)
  const nameOf = (id: string) => mine.find((p) => p.id === id)?.name
  const set = (i: number, v: Partial<Row>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...v } : r)))

  const save = async () => {
    for (const r of rows) {
      const only = !r.project && all.find((x) => x.id === r.id)?.project
      if (only && !mayWiden(nameOf(only), everyIn(pd))) return
    }
    // Those of other paddocks' Homes aren't sent at all.
    const edited = new Map(rows.filter((r) => r.id).map((r) => [r.id, r]))
    const list = [...all.flatMap((r) => (shown(r) && edited.get(r.id)) || []), ...rows.filter((r) => !r.id)].map((r) => ({ id: r.id, text: r.text, project: r.project }))
    setBusy(true)
    try {
      const res = await api<{ rules: AnswerRule[]; warnings?: { rule: string; word: string }[] }>('PUT', '/api/me/home-answers', { paddock: pd, rules: list })
      answerRules.value = res.rules || []
      setRows((res.rules || []).filter(shown).map(row))
      if (res.warnings?.length) {
        toast(t('Saved. Home never answers questions that mention “{word}”, whatever a rule says, so those still come to you.', { word: res.warnings[0].word }))
      } else toast(t('Saved'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <section class="card col gap" data-at="home-answers">
      <h3>{t('Questions Home may answer for you')}</h3>
      <p class="dim small">
        {t('When a session your Home agent watches asks a question one of these rules covers, Home may answer it for you, and tells you what it answered and under which rule. You can revoke its answer in the session and answer again.')}
        {lang.value === 'ja' ? '' : ' '}
        {t('Approvals always come to you, and so do questions about deleting, publishing or releasing, money, permissions or secrets, whatever a rule says.')}
      </p>
      {off && <div class="hint">{t('Off: your Home runs directly on the server, not in a container, so it could change these rules itself.')}</div>}
      {rows.length === 0 && <p class="dim small">{t('No rules yet: every question comes to you.')}</p>}
      {rows.map((r, i) => (
        <div key={r.key} class="col gap rule-row">
          <div class="row gap">
            <textarea
              class="input grow"
              rows={2}
              maxLength={300}
              value={r.text}
              aria-label={t('Rule')}
              placeholder={t('e.g. Assigning protocol numbers: take the next free one.')}
              onInput={(e) => set(i, { text: (e.target as HTMLTextAreaElement).value })}
            />
            <button type="button" class="icon-btn" title={t('Delete')} aria-label={t('Delete')} onClick={() => setRows(rows.filter((_, j) => j !== i))}>
              <IX size={14} />
            </button>
          </div>
          <select class="select" value={r.project} aria-label={t('Where it applies')} onChange={(e) => set(i, { project: (e.target as HTMLSelectElement).value })}>
            <option value="">{everyIn(pd)}</option>
            {mine.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
            {r.project && !nameOf(r.project) && <option value={r.project}>{t('(a project you no longer see)')}</option>}
          </select>
        </div>
      ))}
      <div class="modal-actions">
        <button type="button" class="btn" disabled={rows.length >= 20} onClick={() => setRows([...rows, { id: '', text: '', project: '', key: 'new-' + Math.random() }])}>
          {t('Add a rule')}
        </button>
        <button type="button" class="btn primary" disabled={busy || !dirty(rows) || rows.some((r) => !r.text.trim())} onClick={save}>
          {busy && <Spinner size={12} />} {t('Save')}
        </button>
      </div>
      <p class="dim small">{t('Adding a rule or changing one asks for your passkey; deleting one, or narrowing it to one project, doesn’t.')}</p>
    </section>
  )
}

// ---- A row for each rule: in Settings → How agents work, and on a project's page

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

/** The keys of what is typed: a rule's, wherever it is changed. Those of a
 *  paddock's Home are not on How agents work, whose drafts say so there. */
const keysOf = (project?: Project) => {
  const own = project && `projects/${project.id}/rule-`
  return { rule: own && project.paddock ? own : 'behavior/rule-', fresh: (own || 'behavior/rule-') + 'new' }
}
const isNew = (key: string) => key.endsWith('/rule-new')

/** The rules that cover the project: its paddock's, or without one mine for
 *  the Home outside paddocks. */
export const rulesFor = (p: Project) => (answerRules.value || []).filter((r) => (r.paddock || '') === (p.paddock || '') && (!r.project || r.project === p.id))
/** What was typed into a rule that another device has deleted meanwhile: that is still there. */
const goneOf = (project?: Project) => {
  const { rule } = keysOf(project)
  return draftKeys(rule.split('/').slice(0, -1).join('/')).filter((k) => k.startsWith(rule) && !isNew(k) && !answerRules.value?.some((r) => rule + r.id === k) && (!project || draftOver<Typed>(k, { text: '', project: '' }).was.project === project.id))
}
/** Whether something is typed into the project's rules. */
export const rulesUnsaved = (p: Project) => {
  const { rule, fresh } = keysOf(p)
  return hasDraft(fresh) || rulesFor(p).some((r) => hasDraft(rule + r.id)) || (answerRules.value !== null && goneOf(p).length > 0)
}

export const AnswersLead = () => (
  <>
    {t('When a session it watches asks something a rule covers, Home may answer, and tells you; you can revoke that. Approvals, and anything about deleting, publishing, money, permissions or secrets, always come to you.')}
    {off.value && <span class="warn sb-off">{t('Off: your Home runs directly on the server, not in a container, so it could change these rules itself.')}</span>}
  </>
)

/** Each saved on its own: what the others say, and what they cover, stays
 *  as it is on the server. project: those that cover it, else all those for
 *  the Home outside paddocks. */
export function AnswerRules({ project }: { project?: Project }) {
  const [failed, setFailed] = useState(false)
  const [round, setRound] = useState(0)
  const all = answerRules.value
  const load = () =>
    askAnswerRules().then(
      () => setFailed(false),
      () => setFailed(true),
    )
  useEffect(() => void load(), [])
  const pd = project?.paddock || ''
  const mine = projects.value.filter((p) => !p.home && (p.paddock || '') === pd)
  const every = everyIn(pd)
  const nameOf = (id: string) => mine.find((p) => p.id === id)?.name
  const covers = (id: string) => (!id ? every : nameOf(id) ? t('Only in {name}', { name: nameOf(id)! }) : t('(a project you no longer see)'))
  const its = (all || []).filter((r) => (r.paddock || '') === pd)
  const rules = project ? rulesFor(project) : its
  const { rule, fresh } = keysOf(project)
  const gone = all ? goneOf(project) : []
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
  const count = (pd: string) => (answerRules.value || []).filter((r) => r.paddock === pd).length
  return (
    <>
      <SettingBlock at="home-answers" title={t('Questions Home may answer for you')} lead={<AnswersLead />}>
        <AnswerRules />
      </SettingBlock>
      {answerRules.value !== null && paddocks.value.length > 0 && (
        <SettingBlock title={t('Inside a paddock')} lead={t('Each paddock’s Home has rules of its own. Those above don’t reach in.')}>
          {paddocks.value.map((pd) => {
            const n = count(pd.id)
            return <SettingLink key={pd.id} name={pd.name} value={rulesText(n)} href={`#/account/paddocks/${pd.id}?at=home-answers`} />
          })}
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
