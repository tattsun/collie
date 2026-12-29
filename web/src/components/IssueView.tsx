// One issue on its page: what it is, its checklist and sessions, what it
// waits for, its history; its fields at the side (below, on a phone).
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Issue, IssueEvent, IssueStatus } from '../types'
import { api } from '../api'
import { t } from '../i18n'
import { hasDetails } from '../issueDetails'
import { renderMarkdown } from '../markdown'
import { Ago } from './Ago'
import { AttachTextarea, AttachedMarkdown, uploadingIn } from './AttachText'
import { back, conn, epicById, getDetails, go, issueById, issues, me, projectById, projectManager, putIssue, sessionById, toastError, userName } from '../store'
import { cls } from '../util'
import { IBack, IEdit, IExternal, IMore, IPlay, IPlus, ISend, IX, Spinner } from './icons'
import { Menu } from './ui'
import { Avatar, BranchChip, EpicChip, PriorityIcon, STATUSES, SessionLine, StatusIcon, Who, epicsFor, patchIssue, priorityLabel, projectPeople, statusLabel, waitingFor } from './Issues'

export function IssuePage({ id }: { id: string }) {
  const x = issueById.value.get(id)
  if (!x) {
    return (
      <div class="page center-page dim">
        <p>{t('Issue not found.')}</p>
        <button type="button" class="btn" onClick={() => back()}>
          {t('Back')}
        </button>
      </div>
    )
  }
  return <IssueBody key={x.id} x={x} />
}

/** Gets the issue's details (issueDetails.ts) when the page has it in brief,
 *  again when it changed, and once a lost connection is back. Says whether
 *  they are there to show, what to say of them, and whether what is below the
 *  description shows: it waits for it, not to be pushed down by it just as it
 *  is tapped, but shows (and stays) when the description can't be had now. */
export function useDetails(x: Issue) {
  const [failed, setFailed] = useState(false)
  const [tries, setTries] = useState(0)
  // Until it is online again, not only until it tries to be.
  const lost = useRef(false)
  if (conn.value !== 'connecting') lost.current = conn.value === 'offline'
  useEffect(() => {
    if (!x.brief || lost.current) return
    let current = true
    setFailed(false)
    getDetails(x.id).catch(() => current && setFailed(true))
    return () => {
      current = false
    }
  }, [x.id, x.brief, x.updatedAt, lost.current, tries])
  const here = hasDetails(x)
  const state = !x.brief ? '' : lost.current ? 'lost' : failed ? 'failed' : 'loading'
  const rest = useRef(false)
  if (here || state !== 'loading') rest.current = true
  // (What there is shows while it is asked for again.)
  return { here, note: here && state === 'loading' ? '' : state, rest: rest.current, again: () => setTries((n) => n + 1) }
}

function IssueBody({ x }: { x: Issue }) {
  const details = useDetails(x)
  const p = projectById.value.get(x.projectId)
  const mayDelete = x.createdBy === me.value?.id || (p && projectManager(p))
  const remove = async () => {
    if (!confirm(t('Delete {key} “{title}”? Its sessions stay.', { key: x.key, title: x.title }))) return
    try {
      await api('DELETE', `/api/issues/${x.id}`)
      issues.value = issues.value.filter((o) => o.id !== x.id)
      back()
    } catch (e) {
      toastError(e)
    }
  }
  return (
    <div class="session issue-page">
      <header class="sess-head">
        <button type="button" class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <div class="sess-title-wrap">
          <div class="sess-title static">
            <span class="ikey">{x.key}</span>
          </div>
          <div class="sess-sub">
            <a class="sub-item" href={`#/p/${x.projectId}/issues`}>
              {p?.name || t('(project not available)')}
            </a>
          </div>
        </div>
        <button type="button" class="btn primary small" onClick={() => go(`#/new?project=${x.projectId}&issue=${x.id}`)} disabled={x.status === 'triage' || !p || !!p.status}>
          <IPlay size={14} /> {t('Start session')}
        </button>
        {mayDelete && (
          <Menu
            align="right"
            label={t('More')}
            trigger={<IMore size={18} />}
            items={[{ label: t('Delete issue'), onClick: remove, danger: true }]}
          />
        )}
      </header>
      <div class="tab-body">
        <div class="issue-top">
          {x.status === 'triage' && <TriageBanner x={x} />}
          <TitleEdit x={x} />
        </div>
        <div class="issue-layout">
          <div class="issue-main">
            {details.here && <Description x={x} />}
            {details.note && <DetailsNote note={details.note} again={details.again} />}
            {details.rest && (
              <>
                <Checklist x={x} />
                <Sessions x={x} />
                <EpicPart x={x} />
                <Activity x={x} />
              </>
            )}
          </div>
          <aside class="issue-side">
            <Fields x={x} />
          </aside>
        </div>
      </div>
    </div>
  )
}

/** What is to be said of the description and the activity (useDetails). */
function DetailsNote({ note, again }: { note: string; again: () => void }) {
  if (note === 'loading')
    return (
      <p class="iwait on dim" role="status">
        <Spinner /> {t('Loading…')}
      </p>
    )
  return (
    <p class="iwait dim" role="status">
      {note === 'lost' ? t('No connection: the description and the activity show once it is back.') : t('The description and the activity couldn’t be loaded.')}{' '}
      {note === 'failed' && (
        <button type="button" class="link-btn" onClick={again}>
          {t('Try again')}
        </button>
      )}
    </p>
  )
}

function TriageBanner({ x }: { x: Issue }) {
  const s = x.proposedBy ? sessionById.value.get(x.proposedBy) : undefined
  // Its agent may suggest where it goes: that is the first choice.
  const suggested = x.suggested && x.suggested !== 'triage' && x.suggested !== 'done' && x.suggested !== 'canceled' ? x.suggested : undefined
  const first: IssueStatus = suggested || 'todo'
  const others = (['todo', 'backlog'] as IssueStatus[]).filter((st) => st !== first)
  return (
    <div class="card itriage">
      <div>
        <b>{t('Proposed by an agent')}</b>{' '}
        {s ? (
          <span class="dim">
            {t('in')} <a href={`#/s/${s.id}`}>{s.title}</a>
          </span>
        ) : null}
      </div>
      <p class="dim small">{t('It waits here until a person accepts it. Agents never start work on what they propose.')}</p>
      {suggested && <p class="small">{t('Its agent suggests {status}.', { status: statusLabel(suggested) })}</p>}
      <div class="row gap wrap">
        <button type="button" class="btn primary small" onClick={() => patchIssue(x, { status: first })}>
          {t('Accept into {status}', { status: statusLabel(first) })}
        </button>
        {others.map((st) => (
          <button key={st} type="button" class="btn small" onClick={() => patchIssue(x, { status: st })}>
            {t('Accept into {status}', { status: statusLabel(st) })}
          </button>
        ))}
        <button type="button" class="btn ghost small" onClick={() => patchIssue(x, { status: 'canceled' })}>
          {t('Decline')}
        </button>
      </div>
    </div>
  )
}

function TitleEdit({ x }: { x: Issue }) {
  const [edit, setEdit] = useState<string | null>(null)
  if (edit === null)
    return (
      <h1 class="ititle" onClick={() => setEdit(x.title)} title={t('Click to edit')}>
        {x.title}
      </h1>
    )
  const save = async () => {
    if (edit.trim() && edit.trim() !== x.title) await patchIssue(x, { title: edit })
    setEdit(null)
  }
  return (
    <input
      class="input ititle-in"
      value={edit}
      autoFocus
      maxLength={200}
      onInput={(e) => setEdit((e.target as HTMLInputElement).value)}
      onBlur={save}
      onKeyDown={(e) => {
        if (e.key === 'Enter') save()
        if (e.key === 'Escape') setEdit(null)
      }}
    />
  )
}

function Description({ x }: { x: Issue }) {
  const [edit, setEdit] = useState<string | null>(null)
  if (edit !== null) {
    const save = async () => {
      if (await patchIssue(x, { description: edit })) setEdit(null)
    }
    return (
      <div class="isection">
        <AttachTextarea class="input idesc-in" rows={8} value={edit} setValue={(f) => setEdit((v) => f(v ?? ''))} autoFocus>
          <button type="button" class="btn small" onClick={() => setEdit(null)}>
            {t('Cancel')}
          </button>
          <button type="button" class="btn primary small" onClick={save} disabled={uploadingIn(edit)}>
            {t('Save')}
          </button>
        </AttachTextarea>
      </div>
    )
  }
  return (
    <div class="isection">
      {x.description ? (
        <AttachedMarkdown class="idesc" src={x.description} />
      ) : (
        <p class="dim">{t('No description.')}</p>
      )}
      <button type="button" class="link-btn small" onClick={() => setEdit(x.description || '')} disabled={x.brief}>
        <IEdit size={12} /> {t('Edit description')}
      </button>
    </div>
  )
}

function Checklist({ x }: { x: Issue }) {
  const [adding, setAdding] = useState('')
  const list = x.checklist || []
  const done = list.filter((c) => c.done).length
  const toggle = (i: number) => patchIssue(x, { check: i, checked: !list[i].done })
  const removeAt = (i: number) => patchIssue(x, { checklist: list.filter((_, j) => j !== i) })
  const add = async (e: Event) => {
    e.preventDefault()
    if (!adding.trim()) return
    if (await patchIssue(x, { checklist: [...list, { text: adding }] })) setAdding('')
  }
  return (
    <section class="isection">
      <h3 class="ish">
        {t('Checklist')} {list.length > 0 && <span class="dim">{t('{done} of {all}', { done, all: list.length })}</span>}
      </h3>
      {list.length > 0 && (
        <ul class="ichecklist">
          {list.map((c, i) => (
            <li key={i} class={cls(c.done && 'done')}>
              <label>
                <input type="checkbox" checked={!!c.done} onChange={() => toggle(i)} />
                <span>{c.text}</span>
              </label>
              {c.done && c.by && <span class="dim small">{c.by === 'agent' ? t('agent') : userName(c.by)}</span>}
              <button type="button" class="icon-btn tiny" onClick={() => removeAt(i)} aria-label={t('Remove')}>
                <IX size={12} />
              </button>
            </li>
          ))}
        </ul>
      )}
      <form class="iadd" onSubmit={add}>
        <input class="input" value={adding} placeholder={t('Add a line: what done means')} onInput={(e) => setAdding((e.target as HTMLInputElement).value)} maxLength={300} />
        <button type="submit" class="icon-btn" disabled={!adding.trim()} aria-label={t('Add')}>
          <IPlus size={16} />
        </button>
      </form>
    </section>
  )
}

function Sessions({ x }: { x: Issue }) {
  const list = (x.sessions || []).map((id) => sessionById.value.get(id)).filter(Boolean)
  return (
    <section class="isection">
      <h3 class="ish">{t('Sessions')}</h3>
      {list.length === 0 ? (
        <p class="dim small">
          {x.status === 'triage'
            ? t('Accept the issue to start sessions from it.')
            : t('Start a session from the issue: it works on a branch named after it, the issue moves to In Progress, and its agent can read the issue and report on it.')}
        </p>
      ) : (
        <div class="isessions">
          {list.map((s) => (
            <a key={s!.id} class="card isess-card" href={`#/s/${s!.id}`}>
              <div class="grow minw0">
                <div class="b ellipsis">{s!.title}</div>
                <div class="row gap small dim wrap">
                  <SessionLine s={s!} />
                  <BranchChip s={s!} />
                  {s!.owner !== me.value?.id && <span>{userName(s!.owner)}</span>}
                  <span>
                    <Ago at={s!.updatedAt} />
                  </span>
                </div>
              </div>
            </a>
          ))}
        </div>
      )}
      {x.status === 'in_review' && list.length > 0 && (
        <p class="dim small">
          {t('Collie marks it Done once the branches of its sessions are merged into the default branch, or a commit there says “Closes {key}”. Merged another way (squash, rebase) without it? Mark it Done yourself.', { key: x.key || '' })}
        </p>
      )}
    </section>
  )
}

function EpicPart({ x }: { x: Issue }) {
  const e = x.epic ? epicById.value.get(x.epic) : undefined
  if (!e) return null
  const others = issues.value.filter((o) => o.epic === e.id && o.id !== x.id)
  return (
    <section class="isection">
      <h3 class="ish">
        {t('Epic')} <EpicChip id={e.id} link />
      </h3>
      {e.contract ? (
        <details class="icontract">
          <summary>
            {t('Contract')} <span class="dim">v{e.version || 1}</span> <span class="dim small">{t('agents of its issues get this')}</span>
          </summary>
          <div class="md" dangerouslySetInnerHTML={{ __html: renderMarkdown(e.contract) }} />
        </details>
      ) : null}
      {others.length > 0 && (
        <div class="row gap wrap small">
          {others.map((o) => (
            <a key={o.id} href={`#/i/${o.id}`} class="ichip">
              <StatusIcon status={o.status} size={12} /> {o.key}
            </a>
          ))}
        </div>
      )}
    </section>
  )
}

// ---------------------------------------------------------------- fields

function Fields({ x }: { x: Issue }) {
  const p = projectById.value.get(x.projectId)
  const people = projectPeople(p)
  const epicOpts = epicsFor(p)
  const curEpic = x.epic ? epicById.value.get(x.epic) : undefined
  const waits = waitingFor(x)
  const waitingOn = useMemo(() => issues.value.filter((o) => o.blockedBy?.includes(x.id)), [issues.value, x.id])
  const [labelIn, setLabelIn] = useState('')
  const [blockIn, setBlockIn] = useState('')
  const candidates = useMemo(
    () =>
      issues.value
        .filter((o) => o.id !== x.id && !x.blockedBy?.includes(o.id) && o.status !== 'canceled' && (o.projectId === x.projectId || (x.epic && o.epic === x.epic)))
        .sort((a, b) => a.key.localeCompare(b.key, undefined, { numeric: true })),
    [issues.value, x],
  )
  const addLabel = (e: Event) => {
    e.preventDefault()
    const l = labelIn.trim()
    if (!l) return
    patchIssue(x, { labels: [...(x.labels || []), l] }).then((ok) => ok && setLabelIn(''))
  }
  return (
    <div class="ifields">
      <label class="ifield">
        <span class="ifield-l">{t('Status')}</span>
        <span class="ifield-v">
          <StatusIcon status={x.status} />
          <select class="select tiny" value={x.status} onChange={(e) => patchIssue(x, { status: (e.target as HTMLSelectElement).value as IssueStatus })}>
            {STATUSES.filter((s) => s !== 'triage' || x.status === 'triage').map((s) => (
              <option key={s} value={s}>
                {statusLabel(s)}
              </option>
            ))}
          </select>
        </span>
      </label>
      <label class="ifield">
        <span class="ifield-l">{t('Priority')}</span>
        <span class="ifield-v">
          <PriorityIcon p={x.priority} />
          <select class="select tiny" value={x.priority || 0} onChange={(e) => patchIssue(x, { priority: Number((e.target as HTMLSelectElement).value) })}>
            {[0, 1, 2, 3, 4].map((n) => (
              <option key={n} value={n}>
                {priorityLabel(n)}
              </option>
            ))}
          </select>
        </span>
      </label>
      <label class="ifield">
        <span class="ifield-l">{t('Assignee')}</span>
        <span class="ifield-v">
          <Avatar uid={x.assignee} size={18} />
          <select class="select tiny" value={x.assignee || ''} onChange={(e) => patchIssue(x, { assignee: (e.target as HTMLSelectElement).value })}>
            <option value="">{t('Unassigned')}</option>
            {people.map((u) => (
              <option key={u} value={u}>
                {userName(u)}
              </option>
            ))}
            {x.assignee && !people.includes(x.assignee) && <option value={x.assignee}>{userName(x.assignee)}</option>}
          </select>
        </span>
      </label>
      <label class="ifield">
        <span class="ifield-l">{t('Epic')}</span>
        <span class="ifield-v">
          <select class="select tiny" value={x.epic || ''} onChange={(e) => patchIssue(x, { epic: (e.target as HTMLSelectElement).value })}>
            <option value="">{t('No epic')}</option>
            {epicOpts.map((e) => (
              <option key={e.id} value={e.id}>
                {e.name}
              </option>
            ))}
            {curEpic && !epicOpts.some((e) => e.id === curEpic.id) && <option value={curEpic.id}>{curEpic.name}</option>}
          </select>
        </span>
      </label>
      <div class="ifield">
        <span class="ifield-l">{t('Labels')}</span>
        <div class="ifield-v wrap">
          {(x.labels || []).map((l) => (
            <span key={l} class="ichip label">
              {l}
              <button type="button" class="ichip-x" onClick={() => patchIssue(x, { labels: (x.labels || []).filter((o) => o !== l) })} aria-label={t('Remove {label}', { label: l })}>
                <IX size={10} />
              </button>
            </span>
          ))}
          <form onSubmit={addLabel} class="ilabel-add">
            <input class="input tiny" value={labelIn} placeholder={t('Add label')} maxLength={32} onInput={(e) => setLabelIn((e.target as HTMLInputElement).value)} />
          </form>
        </div>
      </div>
      <div class="ifield">
        <span class="ifield-l">{t('Waits for')}</span>
        <div class="ifield-v col-v">
          {(x.blockedBy || []).map((id) => {
            const b = issueById.value.get(id)
            if (!b) return null
            return (
              <span key={id} class="iwait-row">
                <a href={`#/i/${b.id}`} class={cls('ichip', waits.includes(b) && 'wait')}>
                  <StatusIcon status={b.status} size={12} /> {b.key}
                </a>
                <span class="ellipsis small">{b.title}</span>
                <button type="button" class="icon-btn tiny" onClick={() => patchIssue(x, { blockedBy: (x.blockedBy || []).filter((o) => o !== id) })} aria-label={t('Remove')}>
                  <IX size={11} />
                </button>
              </span>
            )
          })}
          {candidates.length > 0 && (
            <select
              class="select tiny"
              value={blockIn}
              aria-label={t('Add an issue it waits for')}
              onChange={(e) => {
                const v = (e.target as HTMLSelectElement).value
                setBlockIn('')
                if (v) patchIssue(x, { blockedBy: [...(x.blockedBy || []), v] })
              }}
            >
              <option value="">{t('Add…')}</option>
              {candidates.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.key} {o.title}
                </option>
              ))}
            </select>
          )}
        </div>
      </div>
      {waitingOn.length > 0 && (
        <div class="ifield">
          <span class="ifield-l">{t('Waiting for it')}</span>
          <div class="ifield-v wrap">
            {waitingOn.map((o) => (
              <a key={o.id} href={`#/i/${o.id}`} class="ichip">
                <StatusIcon status={o.status} size={12} /> {o.key}
              </a>
            ))}
          </div>
        </div>
      )}
      {(x.externalKey || x.externalUrl) && (
        <div class="ifield">
          <span class="ifield-l">{t('Source issue')}</span>
          <span class="ifield-v">
            <SourceChip x={x} />
            <button
              type="button"
              class="icon-btn tiny"
              onClick={() => confirm(t('Forget that {key} came from {source}?', { key: x.key, source: sourceLabel(x) })) && patchIssue(x, { externalKey: '', externalUrl: '' })}
              aria-label={t('Remove the source')}
            >
              <IX size={11} />
            </button>
          </span>
        </div>
      )}
      <div class="ifield dim small">
        <span class="ifield-l">{t('Created')}</span>
        <span class="ifield-v">
          {userName(x.createdBy)} · <Ago at={x.createdAt} />
        </span>
      </div>
    </div>
  )
}

/** The source's address, if it is a web page's. */
const sourceHref = (x: Issue) => (x.externalUrl && /^https?:\/\//i.test(x.externalUrl.trim()) ? x.externalUrl.trim() : '')

/** The issue's source as shown: its key there, else its address's host. */
function sourceLabel(x: Issue): string {
  if (x.externalKey) return x.externalKey
  try {
    return new URL(sourceHref(x)).host
  } catch {
    return x.externalUrl || ''
  }
}

/** The issue it came from in another tracker, linked when it has an address. */
function SourceChip({ x }: { x: Issue }) {
  const href = sourceHref(x)
  if (!href) return <span class="ichip isource">{sourceLabel(x)}</span>
  return (
    <a class="ichip isource" href={href} target="_blank" rel="noopener noreferrer" title={href}>
      {sourceLabel(x)} <IExternal size={11} />
    </a>
  )
}

// ---------------------------------------------------------------- activity

function eventText(ev: IssueEvent): string {
  switch (ev.kind) {
    case 'created':
      return t('created the issue')
    case 'proposed':
      return t('proposed the issue')
    case 'accepted':
      return t('accepted it into {status}', { status: statusLabel(ev.to as IssueStatus) })
    case 'status':
      if (ev.text === 'merged') return t('moved it to {status}: its branch was merged', { status: statusLabel(ev.to as IssueStatus) })
      if (ev.text === 'commit' && ev.commit)
        return t('moved it to {status}: commit {hash} by {author} on the default branch closes it', {
          status: statusLabel(ev.to as IssueStatus),
          hash: ev.commit.hash.slice(0, 7),
          author: ev.commit.author || '?',
        })
      if (ev.text === 'home') return t('moved it from {from} to {to}, confirming their Home’s proposal', { from: statusLabel(ev.from as IssueStatus), to: statusLabel(ev.to as IssueStatus) })
      return t('moved it from {from} to {to}', { from: statusLabel(ev.from as IssueStatus), to: statusLabel(ev.to as IssueStatus) })
    case 'assignee':
      return ev.to ? t('assigned it to {name}', { name: userName(ev.to) }) : t('unassigned it')
    case 'priority':
      return t('set the priority to {p}', { p: priorityLabel(Number(ev.to)) })
    case 'epic': {
      const e = ev.to ? epicById.value.get(ev.to) : undefined
      return ev.to ? t('put it in the epic {name}', { name: e?.name || '' }) : t('took it out of its epic')
    }
    case 'title':
      return t('renamed it')
    case 'description':
      return t('changed the description')
    case 'labels':
      return ev.to ? t('set the labels: {labels}', { labels: ev.to }) : t('removed the labels')
    case 'blocked':
      return ev.to ? t('made it wait for {keys}', { keys: ev.to }) : t('made it wait for nothing')
    case 'check':
      return ev.to === 'done' ? t('ticked “{line}”', { line: ev.text || '' }) : t('unticked “{line}”', { line: ev.text || '' })
    case 'session':
      return t('started a session')
    case 'unblocked':
      return t('{key} is done: it waits for nothing now', { key: ev.text || '' })
    case 'external':
      return ev.to || ev.text ? t('set its source to {key}', { key: ev.to || ev.text || '' }) : t('removed its source')
  }
  return ev.kind
}

function Activity({ x }: { x: Issue }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const events = x.events || []
  const send = async (e: Event) => {
    e.preventDefault()
    if (!text.trim()) return
    setBusy(true)
    try {
      putIssue(await api<Issue>('PATCH', `/api/issues/${x.id}`, { comment: text }))
      setText('')
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="isection">
      <h3 class="ish">{t('Activity')}</h3>
      {!hasDetails(x) && <p class="dim small">{t('Not loaded yet.')}</p>}
      <ol class="iactivity">
        {events.map((ev, i) =>
          ev.kind === 'comment' || ev.kind === 'summary' ? (
            <li key={i} class={cls('iev comment', ev.via === 'agent' && 'agent')}>
              <div class="iev-head">
                {ev.via === 'agent' || ev.via === 'home' ? <span class="iev-bot">{ev.via === 'agent' ? 'AI' : '⌂'}</span> : <Avatar uid={ev.by} size={18} />}
                <Who by={ev.by} via={ev.via} />
                {ev.session && sessionById.value.has(ev.session) && (
                  <a class="dim small" href={`#/s/${ev.session}`}>
                    {sessionById.value.get(ev.session)!.title}
                  </a>
                )}
                <span class="dim small">
                  <Ago at={ev.at} />
                </span>
              </div>
              <AttachedMarkdown src={ev.text || ''} />
            </li>
          ) : (
            <li key={i} class="iev">
              <span class="iev-dot" />
              <span>
                <Who by={ev.by} via={ev.via} /> {eventText(ev)}
                {ev.kind === 'status' && ev.text === 'commit' && ev.commit?.subject && <span class="dim"> · {ev.commit.subject}</span>}
                {ev.kind === 'session' && ev.session && sessionById.value.has(ev.session) && (
                  <>
                    {' '}
                    <a href={`#/s/${ev.session}`}>{sessionById.value.get(ev.session)!.title}</a>
                  </>
                )}
              </span>
              <span class="dim small">
                <Ago at={ev.at} />
              </span>
            </li>
          ),
        )}
      </ol>
      <form class="icomment" onSubmit={send}>
        <AttachTextarea
          class="input"
          rows={2}
          value={text}
          setValue={setText}
          placeholder={t('Write a comment…')}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !uploadingIn(text)) send(e)
          }}
        >
          <button type="submit" class="btn primary small" disabled={busy || !text.trim() || uploadingIn(text)}>
            <ISend size={14} /> {t('Comment')}
          </button>
        </AttachTextarea>
      </form>
    </section>
  )
}
