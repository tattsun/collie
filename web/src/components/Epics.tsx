// Epics: issues grouped, often across projects (a server's and its
// client's), with the contract their work shares and the notes handed from
// one project's work to the next.
import { useMemo, useState } from 'preact/hooks'
import type { Epic, Issue } from '../types'
import { api } from '../api'
import { t } from '../i18n'
import { renderMarkdown } from '../markdown'
import { back, epicById, epics, go, groupById, groups, issues, me, projectById, putEpic, sessionById, toastError, userName } from '../store'
import { cls } from '../util'
import { Ago } from './Ago'
import { IBack, IEdit, IFolder, IMore, IPlus, ISend, IX } from './icons'
import { Menu, Modal } from './ui'
import { IssueRow, NewIssueModal, ProjectFilter, StatusIcon, Who, chosenProject, epicHasProject, epicProjects, isOpen, issueProjects, issuesProject, projectName, sameOwner, statusLabel } from './Issues'

const epicIssues = (e: Epic) => issues.value.filter((x) => x.epic === e.id)

/** done, working (in progress or review) and counted (not canceled). */
function progress(list: Issue[]) {
  const counted = list.filter((x) => x.status !== 'canceled')
  return {
    all: counted.length,
    done: counted.filter((x) => x.status === 'done').length,
    working: counted.filter((x) => x.status === 'in_progress' || x.status === 'in_review').length,
  }
}

function Progress({ list }: { list: Issue[] }) {
  const p = progress(list)
  const pct = (n: number) => (p.all ? (n / p.all) * 100 : 0) + '%'
  return (
    <div class="eprog" role="img" aria-label={t('{done} of {all} done', { done: p.done, all: p.all })}>
      <span class="eprog-done" style={{ width: pct(p.done) }} />
      <span class="eprog-work" style={{ width: pct(p.working) }} />
    </div>
  )
}

const ownerName = (e: Epic) => (e.ownerGroup ? groupById.value.get(e.ownerGroup)?.name || t('Group') : t('Personal'))

async function patchEpic(e: Epic, body: Record<string, unknown>) {
  try {
    putEpic(await api<Epic>('PATCH', `/api/epics/${e.id}`, body))
    return true
  } catch (err) {
    toastError(err)
    return false
  }
}

/** The project names of an epic for its card: up to three, else how many. */
function projectsLine(e: Epic): string {
  const { linked, through } = epicProjects(e)
  const ids = [...linked, ...through]
  return ids.length > 3 ? t('{n} projects', { n: ids.length }) : ids.map(projectName).join(', ')
}

export function EpicList() {
  const [closed, setClosed] = useState(false)
  // The project chosen here is the one of All issues too.
  const pid = chosenProject()
  const inProject = useMemo(() => epics.value.filter((e) => !pid || epicHasProject(e, pid)), [epics.value, issues.value, pid])
  const list = useMemo(() => inProject.filter((e) => closed || !e.closed).sort((a, b) => Number(!!a.closed) - Number(!!b.closed) || b.updatedAt - a.updatedAt), [inProject, closed])
  const anyClosed = inProject.some((e) => e.closed)
  return (
    <div class="page-pad elist">
      <p class="dim small">
        {t('An epic is a feature whose work spans issues, often in several projects: a server and its client, say. Its contract (an API’s shape, names, the order of rollout) goes to every agent working on one of its issues.')}
      </p>
      {(epics.value.length > 0 || pid) && (
        <div class="ebar">
          <ProjectFilter />
        </div>
      )}
      {list.length === 0 && <div class="iempty">{pid && !anyClosed ? t('No epics in this project yet.') : !anyClosed ? t('No epics yet.') : t('No open epics.')}</div>}
      <div class="plist">
        {list.map((e) => {
          const xs = epicIssues(e)
          const p = progress(xs)
          const projs = projectsLine(e)
          return (
            <a key={e.id} href={`#/epic/${e.id}`} class={cls('card ecard', e.closed && 'closed')}>
              <div class="row gap">
                <span class="epic-dot big" />
                <span class="b ellipsis grow">{e.name}</span>
                {e.closed && <span class="chip">{t('Closed')}</span>}
                <span class="dim small">{t('{done} of {all} done', { done: p.done, all: p.all })}</span>
              </div>
              <Progress list={xs} />
              <div class="dim small row gap wrap">
                <span>{ownerName(e)}</span>
                {projs && (
                  <span class="eprojs-line">
                    <IFolder size={11} />
                    <span class="ellipsis">{projs}</span>
                  </span>
                )}
                {e.target && <span>{t('Target {date}', { date: e.target })}</span>}
                {e.lead && <span>{t('Lead {name}', { name: userName(e.lead) })}</span>}
              </div>
            </a>
          )
        })}
      </div>
      {anyClosed && (
        <label class="small dim ishow-closed">
          <input type="checkbox" checked={closed} onChange={(ev) => setClosed((ev.target as HTMLInputElement).checked)} /> {t('Show closed epics')}
        </label>
      )}
    </div>
  )
}

export function EpicPage({ id }: { id: string }) {
  const e = epicById.value.get(id)
  if (!e) {
    return (
      <div class="page center-page dim">
        <p>{t('Epic not found.')}</p>
        <button type="button" class="btn" onClick={() => back()}>
          {t('Back')}
        </button>
      </div>
    )
  }
  return <EpicBody key={e.id} e={e} />
}

function EpicBody({ e }: { e: Epic }) {
  // The project a new issue starts in ('' for the last one used), or null.
  const [adding, setAdding] = useState<string | null>(null)
  const [rename, setRename] = useState<string | null>(null)
  const xs = useMemo(() => epicIssues(e), [issues.value, e.id])
  // The projects of its issues, then those linked without issues yet.
  const byProject = useMemo(() => {
    const m = new Map<string, Issue[]>()
    for (const x of xs) m.set(x.projectId, [...(m.get(x.projectId) || []), x])
    for (const pid of epicProjects(e).linked) if (!m.has(pid)) m.set(pid, [])
    return [...m.entries()]
  }, [xs, e.projects, projectById.value])
  const p = progress(xs)
  const mayDelete = e.createdBy === me.value?.id || (!!e.ownerGroup && groupById.value.get(e.ownerGroup)?.myRole === 'owner')
  const people = e.ownerGroup ? Object.keys(groupById.value.get(e.ownerGroup)?.members || {}) : [me.value?.id || '']
  const remove = async () => {
    if (!confirm(t('Delete the epic “{name}”? Its issues stay, without it.', { name: e.name }))) return
    try {
      await api('DELETE', `/api/epics/${e.id}`)
      epics.value = epics.value.filter((o) => o.id !== e.id)
      back()
    } catch (err) {
      toastError(err)
    }
  }
  const saveName = async () => {
    if (rename !== null && rename.trim() && rename.trim() !== e.name) await patchEpic(e, { name: rename })
    setRename(null)
  }
  return (
    <div class="session epic-page">
      <header class="sess-head">
        <button type="button" class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <div class="sess-title-wrap">
          <div class="sess-title static">{t('Epic')}</div>
          <div class="sess-sub">
            <span class="sub-item">{ownerName(e)}</span>
          </div>
        </div>
        <button type="button" class="btn small" onClick={() => setAdding('')} disabled={e.closed}>
          <IPlus size={14} /> {t('Issue')}
        </button>
        <Menu
          align="right"
          label={t('More')}
          trigger={<IMore size={18} />}
          items={[
            { label: e.closed ? t('Reopen epic') : t('Close epic'), onClick: () => patchEpic(e, { closed: !e.closed }) },
            ...(mayDelete ? [{ label: t('Delete epic'), onClick: remove, danger: true }] : []),
          ]}
        />
      </header>
      <div class="tab-body">
        <div class="epic-top page-pad">
          {rename === null ? (
            <h1 class="ititle" onClick={() => setRename(e.name)} title={t('Click to edit')}>
              <span class="epic-dot big" /> {e.name} {e.closed && <span class="chip">{t('Closed')}</span>}
            </h1>
          ) : (
            <input class="input ititle-in" value={rename} autoFocus maxLength={120} onInput={(ev) => setRename((ev.target as HTMLInputElement).value)} onBlur={saveName} onKeyDown={(ev) => ev.key === 'Enter' && saveName()} />
          )}
          <EpicDescription e={e} />
          <div class="row gap wrap small emeta">
            <label class="row gap">
              <span class="dim">{t('Lead')}</span>
              <select class="select tiny" value={e.lead || ''} onChange={(ev) => patchEpic(e, { lead: (ev.target as HTMLSelectElement).value })}>
                <option value="">{t('Nobody')}</option>
                {people.map((u) => (
                  <option key={u} value={u}>
                    {userName(u)}
                  </option>
                ))}
              </select>
            </label>
            <label class="row gap">
              <span class="dim">{t('Target')}</span>
              <input type="date" class="input tiny" value={e.target || ''} onChange={(ev) => patchEpic(e, { target: (ev.target as HTMLInputElement).value })} />
            </label>
            <span class="dim">{t('{done} of {all} done', { done: p.done, all: p.all })}</span>
          </div>
          <EpicProjects e={e} />
          <Progress list={xs} />
        </div>
        <div class="epic-layout page-pad">
          <div class="epic-issues">
            {byProject.length === 0 && <p class="dim">{t('No issues in this epic yet. Add one in each project the feature touches.')}</p>}
            {byProject.map(([pid, list]) => {
              const pr = projectById.value.get(pid)
              const pp = progress(list)
              return (
                <section key={pid} class="ilist-group">
                  <h3 class="ilist-h">
                    <IFolder size={14} /> <a href={`#/p/${pid}/issues`}>{pr?.name || t('(project not available)')}</a>
                    <span class="grow" />
                    {list.length > 0 && (
                      <span class="dim small">
                        {pp.done}/{pp.all}
                      </span>
                    )}
                  </h3>
                  {list.length === 0 && (
                    <div class="row gap eproj-empty">
                      <span class="dim small">{t('No issues here yet.')}</span>
                      {!e.closed && (
                        <button type="button" class="link-btn small" onClick={() => setAdding(pid)}>
                          <IPlus size={12} /> {t('Add an issue')}
                        </button>
                      )}
                    </div>
                  )}
                  {list
                    .sort((a, b) => depth(a, xs) - depth(b, xs) || a.number - b.number)
                    .map((x) => (
                      <IssueRow key={x.id} x={x} noEpic />
                    ))}
                </section>
              )
            })}
          </div>
          <div class="epic-side">
            {xs.some((x) => x.blockedBy?.some((b) => xs.some((o) => o.id === b))) && (
              <section class="card esec">
                <h3 class="ish">{t('Order of work')}</h3>
                <DepGraph list={xs} />
              </section>
            )}
            <Contract e={e} />
            <Notes e={e} />
          </div>
        </div>
      </div>
      {adding !== null && <NewIssueModal epic={e.id} projectId={adding || undefined} onClose={() => setAdding(null)} />}
    </div>
  )
}

/** The epic's projects: those linked to it, which can be unlinked here,
 *  and those of its issues, which count as long as they have issues in it. */
function EpicProjects({ e }: { e: Epic }) {
  const { linked, through } = epicProjects(e)
  const more = issueProjects.value.filter((p) => sameOwner(e, p) && !linked.includes(p.id) && !through.includes(p.id))
  const save = (ids: string[]) => patchEpic(e, { projects: ids })
  return (
    <div class="row gap wrap small eprojs">
      <span class="dim">{t('Projects')}</span>
      {linked.map((id) => (
        <span key={id} class="ichip eproj">
          <IFolder size={11} />
          <a href={`#/p/${id}/issues`}>{projectName(id)}</a>
          <button type="button" class="ichip-x" onClick={() => save(linked.filter((o) => o !== id))} aria-label={t('Unlink {name}', { name: projectName(id) })} title={t('Unlink')}>
            <IX size={10} />
          </button>
        </span>
      ))}
      {through.map((id) => (
        <span key={id} class="ichip eproj" title={t('Has issues in this epic: it counts without being linked')}>
          <IFolder size={11} />
          <a href={`#/p/${id}/issues`}>{projectName(id)}</a>
        </span>
      ))}
      {more.length > 0 && (
        <select
          class="select tiny"
          value=""
          aria-label={t('Link a project')}
          onChange={(ev) => {
            const sel = ev.target as HTMLSelectElement
            const v = sel.value
            sel.value = ''
            if (v) save([...linked, v])
          }}
        >
          <option value="">{t('Link a project…')}</option>
          {more.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
      )}
      {!linked.length && !through.length && !more.length && <span class="dim">{t('None yet')}</span>}
    </div>
  )
}

function EpicDescription({ e }: { e: Epic }) {
  const [edit, setEdit] = useState<string | null>(null)
  if (edit !== null)
    return (
      <div class="isection">
        <textarea class="input" rows={4} value={edit} autoFocus onInput={(ev) => setEdit((ev.target as HTMLTextAreaElement).value)} />
        <div class="row gap inew-actions">
          <button type="button" class="btn small" onClick={() => setEdit(null)}>
            {t('Cancel')}
          </button>
          <button type="button" class="btn primary small" onClick={() => patchEpic(e, { description: edit }).then((ok) => ok && setEdit(null))}>
            {t('Save')}
          </button>
        </div>
      </div>
    )
  return (
    <div class="edesc">
      {e.description ? <div class="md" dangerouslySetInnerHTML={{ __html: renderMarkdown(e.description) }} /> : null}
      <button type="button" class="link-btn small" onClick={() => setEdit(e.description || '')}>
        <IEdit size={12} /> {e.description ? t('Edit description') : t('Add a description')}
      </button>
    </div>
  )
}

function Contract({ e }: { e: Epic }) {
  const [edit, setEdit] = useState<string | null>(null)
  return (
    <section class="card esec">
      <h3 class="ish">
        {t('Contract')} {!!e.version && <span class="dim">v{e.version}</span>}
        <span class="grow" />
        {edit === null && (
          <button type="button" class="link-btn small" onClick={() => setEdit(e.contract || '')}>
            <IEdit size={12} /> {t('Edit')}
          </button>
        )}
      </h3>
      {edit !== null ? (
        <>
          <textarea class="input mono econtract-in" rows={12} value={edit} autoFocus onInput={(ev) => setEdit((ev.target as HTMLTextAreaElement).value)} placeholder={t('What the projects’ work must agree on: endpoints and their fields, names, which part ships first.')} />
          <p class="dim small">{t('Saving makes a new version. Sessions already working see it when they next read their issue: tell them it changed.')}</p>
          <div class="row gap inew-actions">
            <button type="button" class="btn small" onClick={() => setEdit(null)}>
              {t('Cancel')}
            </button>
            <button type="button" class="btn primary small" onClick={() => patchEpic(e, { contract: edit }).then((ok) => ok && setEdit(null))}>
              {t('Save')}
            </button>
          </div>
        </>
      ) : e.contract ? (
        <>
          <div class="md econtract" dangerouslySetInnerHTML={{ __html: renderMarkdown(e.contract) }} />
          <p class="dim small">
            {t('Agents of its issues get this.')} {!!e.contractAt && <Ago at={e.contractAt} says={(when) => t('Changed {when} by {name}.', { when, name: userName(e.contractBy) })} />}
          </p>
        </>
      ) : (
        <p class="dim small">{t('No contract yet. Write down what the work in each project must agree on, so each agent builds to the same shape.')}</p>
      )}
    </section>
  )
}

function Notes({ e }: { e: Epic }) {
  const [text, setText] = useState('')
  const notes = [...(e.notes || [])].reverse()
  const send = async (ev: Event) => {
    ev.preventDefault()
    if (text.trim() && (await patchEpic(e, { note: text }))) setText('')
  }
  return (
    <section class="card esec">
      <h3 class="ish">{t('Notes')}</h3>
      <p class="dim small">{t('Handed on from one project’s work to the next. Agents add theirs with epic_note; every issue’s agent reads them.')}</p>
      <form class="icomment" onSubmit={send}>
        <textarea class="input" rows={2} value={text} placeholder={t('Add a note…')} onInput={(ev) => setText((ev.target as HTMLTextAreaElement).value)} />
        <button type="submit" class="btn small" disabled={!text.trim()}>
          <ISend size={13} /> {t('Add')}
        </button>
      </form>
      <ol class="iactivity">
        {notes.map((n) => {
          const x = n.issue ? issues.value.find((o) => o.id === n.issue) : undefined
          const s = n.session ? sessionById.value.get(n.session) : undefined
          return (
            <li key={n.id} class={cls('iev comment', n.via === 'agent' && 'agent')}>
              <div class="iev-head">
                <Who by={n.by} via={n.via} />
                {x && (
                  <a class="ichip" href={`#/i/${x.id}`}>
                    {x.key}
                  </a>
                )}
                {s && (
                  <a class="dim small" href={`#/s/${s.id}`}>
                    {s.title}
                  </a>
                )}
                <span class="dim small">
                  <Ago at={n.at} />
                </span>
              </div>
              <div class="md" dangerouslySetInnerHTML={{ __html: renderMarkdown(n.text) }} />
            </li>
          )
        })}
      </ol>
    </section>
  )
}

/** How many of the epic's issues come before x, by what it waits for. */
function depth(x: Issue, list: Issue[], seen = new Set<string>()): number {
  if (seen.has(x.id)) return 0
  seen.add(x.id)
  let d = 0
  for (const b of x.blockedBy || []) {
    const o = list.find((y) => y.id === b)
    if (o) d = Math.max(d, depth(o, list, seen) + 1)
  }
  seen.delete(x.id)
  return d
}

/** The epic's issues in columns by what they wait for, with arrows. */
function DepGraph({ list }: { list: Issue[] }) {
  const W = 124
  const H = 40
  const GX = 24
  const GY = 12
  const cols = new Map<number, Issue[]>()
  for (const x of list) {
    const d = depth(x, list)
    cols.set(d, [...(cols.get(d) || []), x])
  }
  const pos = new Map<string, { x: number; y: number }>()
  let rows = 0
  for (const [d, xs] of [...cols.entries()].sort((a, b) => a[0] - b[0])) {
    xs.sort((a, b) => a.projectId.localeCompare(b.projectId) || a.number - b.number)
    xs.forEach((x, i) => pos.set(x.id, { x: d * (W + GX), y: i * (H + GY) }))
    rows = Math.max(rows, xs.length)
  }
  const width = cols.size * (W + GX) - GX + 2
  const height = rows * (H + GY) - GY + 2
  return (
    <div class="egraph">
      {/* Shrinks a little to fit the panel; wider graphs scroll. */}
      <svg width={width} height={height} viewBox={`-1 -1 ${width} ${height}`} style={{ minWidth: Math.round(width * 0.8) }}>
        <defs>
          <marker id="earrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
            <path d="M0 0L8 4L0 8z" fill="currentColor" />
          </marker>
        </defs>
        {list.flatMap((x) =>
          (x.blockedBy || []).map((b) => {
            const from = pos.get(b)
            const to = pos.get(x.id)
            if (!from || !to) return null
            const x1 = from.x + W
            const y1 = from.y + H / 2
            const x2 = to.x - 2
            const y2 = to.y + H / 2
            const mid = (x1 + x2) / 2
            return <path key={b + x.id} class="eedge" d={`M${x1} ${y1} C${mid} ${y1} ${mid} ${y2} ${x2} ${y2}`} marker-end="url(#earrow)" />
          }),
        )}
        {list.map((x) => {
          const p = pos.get(x.id)!
          return (
            <a key={x.id} href={`#/i/${x.id}`} class={cls('enode', 'st-' + x.status, !isOpen(x) && 'closed')}>
              <rect x={p.x} y={p.y} width={W} height={H} rx="7" />
              <text x={p.x + 9} y={p.y + 16} class="enode-key">
                {x.key}
              </text>
              <text x={p.x + 9} y={p.y + 31} class="enode-title">
                {x.title.length > 16 ? x.title.slice(0, 15) + '…' : x.title}
              </text>
            </a>
          )
        })}
      </svg>
      <div class="dim small egraph-legend">
        <StatusIcon status="done" size={11} /> {statusLabel('done')} · <StatusIcon status="in_progress" size={11} /> {statusLabel('in_progress')} · {t('Arrows point to the issue that waits.')}
      </div>
    </div>
  )
}

export function NewEpicModal({ onClose }: { onClose: () => void }) {
  const mine = groups.value.filter((g) => g.myRole)
  // Starts with the project chosen in the filter, and its owner.
  const pre = projectById.value.get(issuesProject.value)
  const usable = pre && issueProjects.value.includes(pre) && (!pre.ownerGroup || mine.some((g) => g.id === pre.ownerGroup)) ? pre : undefined
  const [name, setName] = useState('')
  const [desc, setDesc] = useState('')
  const [owner, setOwner] = useState(usable?.ownerGroup || '')
  const [projs, setProjs] = useState<string[]>(usable ? [usable.id] : [])
  const [target, setTarget] = useState('')
  const [contract, setContract] = useState('')
  const [busy, setBusy] = useState(false)
  const choices = issueProjects.value.filter((p) => sameOwner({ ownerGroup: owner || undefined, ownerUser: owner ? undefined : me.value?.id }, p))
  const chosen = projs.filter((id) => choices.some((p) => p.id === id))
  const create = async (ev: Event) => {
    ev.preventDefault()
    if (!name.trim()) return
    setBusy(true)
    try {
      const e = await api<Epic>('POST', '/api/epics', { name, description: desc, group: owner || undefined, projects: chosen, target, contract })
      putEpic(e)
      onClose()
      go(`#/epic/${e.id}`)
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('New epic')} onClose={onClose} wide>
      <form class="col gap inew" onSubmit={create}>
        <label class="field">
          <span class="field-l">{t('Name')}</span>
          <input class="input" value={name} onInput={(ev) => setName((ev.target as HTMLInputElement).value)} maxLength={120} required autoFocus />
        </label>
        <label class="field">
          <span class="field-l">{t('Description')}</span>
          <textarea class="input" rows={3} value={desc} onInput={(ev) => setDesc((ev.target as HTMLTextAreaElement).value)} />
        </label>
        <div class="irow-fields">
          <label class="field">
            <span class="field-l">{t('Whose')}</span>
            <select class="select" value={owner} onChange={(ev) => setOwner((ev.target as HTMLSelectElement).value)}>
              <option value="">{t('Personal')}</option>
              {mine.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                </option>
              ))}
            </select>
            <span class="field-h">{t('Its issues are in projects of the same owner.')}</span>
          </label>
          <label class="field">
            <span class="field-l">{t('Target')}</span>
            <input type="date" class="input" value={target} onInput={(ev) => setTarget((ev.target as HTMLInputElement).value)} />
          </label>
        </div>
        <fieldset class="field eproj-pick">
          <legend class="field-l">{t('Projects')}</legend>
          {choices.length > 0 ? (
            <div class="eproj-opts">
              {choices.map((p) => (
                <label key={p.id} class={cls('eproj-opt', chosen.includes(p.id) && 'on')}>
                  <input type="checkbox" checked={chosen.includes(p.id)} onChange={(ev) => setProjs((ev.target as HTMLInputElement).checked ? [...chosen, p.id] : chosen.filter((o) => o !== p.id))} />
                  {p.name}
                </label>
              ))}
            </div>
          ) : (
            <span class="field-h">{t('No projects of this owner yet.')}</span>
          )}
          <span class="field-h">{t('The projects it touches, even before they have issues in it. Projects of its issues count too.')}</span>
        </fieldset>
        <label class="field">
          <span class="field-l">{t('Contract')}</span>
          <textarea class="input mono" rows={5} value={contract} onInput={(ev) => setContract((ev.target as HTMLTextAreaElement).value)} placeholder={t('What the projects’ work must agree on: endpoints and their fields, names, which part ships first.')} />
        </label>
        <div class="row gap inew-actions">
          <button type="button" class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
          <button type="submit" class="btn primary" disabled={busy || !name.trim()}>
            {t('Create epic')}
          </button>
        </div>
      </form>
    </Modal>
  )
}
