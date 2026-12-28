import { useEffect, useRef, useState } from 'preact/hooks'
import type { AnswerRule, Project } from '../types'
import { api } from '../api'
import { answerRules, projects, toast, toastError } from '../store'
import { lang, t } from '../i18n'
import { IX, Spinner } from './icons'

/** A rule as it is edited here (no id yet: a new one). */
interface Row {
  id: string
  text: string
  project: string
  key: string
}

const row = (r: AnswerRule): Row => ({ id: r.id, text: r.text, project: r.project || '', key: r.id })

/** Which questions my Home agent may answer for me (session/home_answers.go):
 *  all my rules for the Home of a paddock ('' the default one), or with
 *  `project` those that cover it (in its paddock). Only I change them,
 *  here; adding a rule or changing one asks for my passkey (the server says
 *  so, and api() asks). */
export function HomeAnswersCard({ project, paddock = '' }: { project?: Project; paddock?: string }) {
  const pd = project ? project.paddock || '' : paddock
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
  const inPaddock = (r: { paddock?: string }) => (r.paddock || '') === pd
  const shown = (r: { project?: string; paddock?: string }) => inPaddock(r) && (!project || !r.project || r.project === project.id)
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
    // Rules this page doesn't show (other projects') stay as they are;
    // those of other paddocks' Homes aren't sent at all.
    const edited = new Map(rows.filter((r) => r.id).map((r) => [r.id, r]))
    const list = [
      ...all.filter((r) => inPaddock(r) && (!shown(r) || edited.has(r.id))).map((r) => edited.get(r.id) || row(r)),
      ...rows.filter((r) => !r.id),
    ].map((r) => ({ id: r.id, text: r.text, project: r.project }))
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
            <option value="">{pd ? t('All projects in this paddock') : t('All my projects')}</option>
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
        <button type="button" class="btn" disabled={rows.length >= 20} onClick={() => setRows([...rows, { id: '', text: '', project: project?.id || '', key: 'new-' + Math.random() }])}>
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
