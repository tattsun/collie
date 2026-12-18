import { useEffect, useState } from 'preact/hooks'
import type { Paddock, PaddockMove, Project } from '../types'
import { api } from '../api'
import { go, groupById, groups, homeProject, me, paddockById, paddockHomes, paddocks, projectManager, projects, route, sandbox, sessionById, sessions, toast, toastError } from '../store'
import { ago, cls } from '../util'
import { t } from '../i18n'
import { IHome, ILock, Spinner } from './icons'
import { Modal, StatusDot } from './ui'
import { HomeAnswersCard } from './HomeAnswers'

// Paddocks (session/paddocks.go): walls between my Homes. A project is in
// exactly one; the Home of a paddock sees only its projects, has no
// internet of its own and no GitHub. People still see everything: lists
// only mark what is in a paddock, with a lock and its name.

/** A paddock's name ('' the default paddock). */
export function paddockName(id?: string): string {
  if (!id) return t('the default paddock')
  return paddockById.value.get(id)?.name || t('a paddock you no longer see')
}

/** The paddock a project (or a Home) is in, unless it is the default one. */
export const paddockOf = (p?: Project): string => p?.paddock || ''

/** Opens my Home in the paddock ('' the default one), made on first use. */
export async function openPaddockHome(id: string) {
  if (!id) {
    if (homeProject.value) go(`#/p/${homeProject.value.id}`)
    return
  }
  const h = paddockHomes.value.find((x) => x.paddock === id)
  if (h) {
    go(`#/p/${h.id}`)
    return
  }
  try {
    const p = await api<Project>('POST', `/api/paddocks/${id}/home`)
    if (!paddockHomes.value.some((x) => x.id === p.id)) paddockHomes.value = [...paddockHomes.value, p]
    go(`#/p/${p.id}`)
  } catch (e) {
    toastError(e)
  }
}

/** The lock and the paddock's name, for a project (or session) in a
 *  paddock other than the default one; with link, it opens that
 *  paddock's Home. */
export function PaddockMark({ project, link, size = 11 }: { project?: Project; link?: boolean; size?: number }) {
  const id = paddockOf(project)
  if (!id) return null
  const name = paddockName(id)
  if (link)
    return (
      <button type="button" class="pd-mark link" title={t('Open the Home of {name}', { name })} onClick={() => openPaddockHome(id)}>
        <ILock size={size} />
        {name}
      </button>
    )
  return (
    <span class="pd-mark" title={t('In the paddock {name}: only its Home sees it', { name })}>
      <ILock size={size} />
      {name}
    </span>
  )
}

/** Paddocks that hold a project I see, or my Home already: their Homes. */
function homesShown(): Paddock[] {
  return paddocks.value
    .filter((pd) => projects.value.some((p) => p.paddock === pd.id) || paddockHomes.value.some((h) => h.paddock === pd.id))
    .sort((a, b) => a.name.localeCompare(b.name))
}

/** In the list, under Home: my Home in each paddock. */
export function PaddockHomeRows() {
  const r = route.value
  const shown = homesShown()
  if (!shown.length) return null
  return (
    <>
      {shown.map((pd) => {
        const h = paddockHomes.value.find((x) => x.paddock === pd.id)
        const convs = h ? sessions.value.filter((s) => s.projectId === h.id && !s.archived) : []
        const waiting = convs.some((s) => s.status === 'waiting')
        const active = !!h && ((r.name === 'project' && r.id === h.id) || (r.name === 'session' && sessionById.value.get(r.id || '')?.projectId === h.id))
        return (
          <a
            key={pd.id}
            href={h ? `#/p/${h.id}` : undefined}
            role="link"
            tabIndex={0}
            class={cls('prow home-row pd-home-row', active && 'active')}
            onClick={(e) => {
              if (h) return
              e.preventDefault()
              openPaddockHome(pd.id)
            }}
            onKeyDown={(e) => {
              if (!h && e.key === 'Enter') openPaddockHome(pd.id)
            }}
          >
            <ILock size={15} />
            <div class="srow-main">
              <div class="srow-top">
                <span class="srow-title">{t('Home · {name}', { name: pd.name })}</span>
                {waiting && <StatusDot status="waiting" />}
              </div>
              <div class="srow-preview">{t('Sees only the projects in {name}', { name: pd.name })}</div>
            </div>
          </a>
        )
      })}
    </>
  )
}

/** On the default Home's page: the way to my other Homes (on a phone the
 *  list's rows aren't at hand). */
export function OtherHomes() {
  const shown = homesShown()
  if (!shown.length) return null
  return (
    <div class="pd-homes">
      <span class="dim small">{t('Your Homes in paddocks:')}</span>
      {shown.map((pd) => (
        <button key={pd.id} type="button" class="pd-mark link" onClick={() => openPaddockHome(pd.id)}>
          <ILock size={11} />
          {pd.name}
        </button>
      ))}
    </div>
  )
}

/** A paddock's Home, on its page: what it sees and reaches. */
export function PaddockHomeIntro({ p }: { p: Project }) {
  const name = paddockName(p.paddock)
  const pd = paddockById.value.get(p.paddock || '')
  const n = projects.value.filter((x) => x.paddock === p.paddock).length
  return (
    <div class="card home-intro pd-intro">
      <p>
        <ILock size={14} /> {t('This Home is behind the wall of {name}.', { name })}
      </p>
      <ul>
        <li>{t('It sees only the {n} project(s) in {name}, their sessions, issues, epics and schedules. Your other Homes can’t see in here, nor this one out.', { n, name })}</li>
        <li>{t('It has no internet of its own: only your agents’ services and the hosts allowed for {name} ({n}).', { name, n: pd?.netAllow?.length || 0 })}</li>
        <li>{t('It has no GitHub connection, and web search and fetch are off.')}</li>
      </ul>
      <p class="dim small">
        <a href="#/account/paddocks">{t('Paddocks')}</a> ·{' '}
        <button type="button" class="link-btn" onClick={() => openPaddockHome('')}>
          <IHome size={11} /> {t('Your Home in the default paddock')}
        </button>
      </p>
    </div>
  )
}

// ---- a project's paddock (its settings) ----

/** Where I may put a project: the paddocks of its owner (mine, or its
 *  group's), and the default one. */
function choicesFor(p: Project): Paddock[] {
  return paddocks.value.filter((pd) => (p.ownerGroup ? pd.ownerGroup === p.ownerGroup : !pd.ownerGroup && pd.ownerUser === p.ownerUser))
}

/** Project → Settings: its paddock, moved by those who manage it. */
export function PaddockCard({ p }: { p: Project }) {
  const [to, setTo] = useState<string | null>(null)
  if (p.home || p.elsewhere) return null
  const manager = projectManager(p)
  const choices = choicesFor(p)
  const cur = p.paddock || ''
  if (!cur && !choices.length && !manager) return null
  return (
    <section class="card col gap">
      <h3>
        <ILock size={16} /> {t('Paddock')}
      </h3>
      <p class="dim small">{t('Which of your Homes sees this project. The Home of a paddock sees only its projects, has no internet of its own (only your agents’ services and the hosts allowed for it) and no GitHub; the default paddock’s Home sees all the rest. People see everything as before.')}</p>
      {manager ? (
        <div class="row gap wrap">
          <select class="select grow" value={cur} aria-label={t('Paddock')} onChange={(e) => setTo((e.target as HTMLSelectElement).value)} disabled={!sandbox.value.available && !cur}>
            <option value="">{t('The default paddock')}</option>
            {choices.map((pd) => (
              <option key={pd.id} value={pd.id}>
                🔒 {pd.name}
              </option>
            ))}
            {cur && !choices.some((pd) => pd.id === cur) && <option value={cur}>{paddockName(cur)}</option>}
          </select>
          <a class="btn small" href="#/account/paddocks">
            {t('Manage paddocks')}
          </a>
        </div>
      ) : (
        <p class="small">
          {cur ? <PaddockMark project={p} /> : t('The default paddock')} <span class="dim">· {p.ownerGroup ? t('The group’s owners choose it.') : t('Its owner chooses it.')}</span>
        </p>
      )}
      {cur && (
        <div>
          <button type="button" class="btn small" onClick={() => openPaddockHome(cur)}>
            <ILock size={12} /> {t('Open Home · {name}', { name: paddockName(cur) })}
          </button>
        </div>
      )}
      {cur && p.runtime === 'container' && p.network !== 'allowlist' && (
        <div class="warn small">{t('Sessions in this project can still reach the whole internet: the paddock walls off Home, not them. For a customer’s work, put the project on an allowlist (Network, below).')}</div>
      )}
      {to !== null && to !== cur && <MoveDialog p={p} to={to} onClose={() => setTo(null)} />}
    </section>
  )
}

/** Moving a project to another paddock: what it takes along, what may
 *  have read it on the side it leaves (to archive), and why it can't, if
 *  it can't. The move itself asks for my passkey. */
function MoveDialog({ p, to, onClose }: { p: Project; to: string; onClose: () => void }) {
  const [mv, setMv] = useState<PaddockMove | null>(null)
  // The conversations ticked, and what becomes of them: archived, Home
  // still reads them, so deleting is what takes them away from it.
  const [chosen, setChosen] = useState<Set<string>>(new Set())
  const [del, setDel] = useState(true)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<PaddockMove>('GET', `/api/projects/${p.id}/paddock?to=${encodeURIComponent(to)}`)
      .then((m) => {
        setMv(m)
        setChosen(new Set(m.conversations.map((c) => c.id)))
      })
      .catch((e) => {
        toastError(e)
        onClose()
      })
  }, [p.id, to])
  const from = paddockName(p.paddock)
  const target = paddockName(to)
  const move = async () => {
    setBusy(true)
    try {
      const ids = [...chosen]
      const done = await api<PaddockMove>('POST', `/api/projects/${p.id}/paddock`, del ? { to, delete: ids } : { to, archive: ids })
      toast(
        done.deleted
          ? t('Moved to {name}; {n} Home conversation(s) deleted', { name: target, n: done.deleted })
          : done.archived
            ? t('Moved to {name}; {n} Home conversation(s) archived', { name: target, n: done.archived })
            : t('Moved to {name}', { name: target }),
      )
      onClose()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={t('Move {project} to {name}', { project: p.name, name: target })} onClose={onClose}>
      {!mv ? (
        <Spinner />
      ) : (
        <div class="col gap pd-move">
          {!!mv.blocked?.length && (
            <div class="warn small">
              <p>{t('It can’t move yet:')}</p>
              <ul>
                {mv.blocked.map((b) => (
                  <li key={b}>{b}</li>
                ))}
              </ul>
            </div>
          )}
          <p class="small">{t('From now on only the Home of {name} sees it. The Home of {from} can’t any more, but what it already read stays with it.', { name: target, from })}</p>
          <h4>{t('Home conversations in {from} that may have read it', { from })}</h4>
          {mv.conversations.length === 0 ? (
            <p class="dim small">{t('None of yours.')}</p>
          ) : (
            <>
              <p class="small">{t('They still hold what they read. Archiving alone keeps them readable to that Home: delete the ones it must not keep.')}</p>
              <div class="tidy-list card">
              {mv.conversations.map((c) => (
                <label key={c.id} class={cls('tidy-row', chosen.has(c.id) && 'on')}>
                  <input
                    type="checkbox"
                    checked={chosen.has(c.id)}
                    onChange={(e) => {
                      const next = new Set(chosen)
                      if ((e.target as HTMLInputElement).checked) next.add(c.id)
                      else next.delete(c.id)
                      setChosen(next)
                    }}
                  />
                  <span class="tidy-main">
                    <span class="tidy-title">{c.title || t('(untitled)')}</span>
                    {!!c.updatedAt && <span class="dim small">{ago(c.updatedAt)}</span>}
                  </span>
                </label>
              ))}
              </div>
              <div class="seg" role="group" aria-label={t('What becomes of the ones you tick')}>
                <button type="button" class={cls('seg-btn', del && 'on')} aria-pressed={del} onClick={() => setDel(true)}>
                  {t('Delete them')}
                </button>
                <button type="button" class={cls('seg-btn', !del && 'on')} aria-pressed={!del} onClick={() => setDel(false)}>
                  {t('Archive them')}
                </button>
              </div>
              <p class="dim small">
                {del
                  ? t('Deleted, they are gone for good, for that Home too.')
                  : t('Archived, they leave your list, but that Home can still read them and what they read.')}
              </p>
            </>
          )}
          {mv.memory && <p class="small">{t('That Home’s workspace and memory may hold notes about it too: look through them in its Terminal (CLAUDE.md and AGENTS.md are Collie’s; NOTES.md and the agents’ memory are its own).')}</p>}
          {!!mv.others && <p class="small">{t('{n} other member(s) have a Home in {from} that may have read it: tell them.', { n: mv.others, from })}</p>}
          {!!mv.schedules?.length && <p class="small">{t('These schedules your Home made in it pause, as their instructions were written in {from}: {list}', { from, list: mv.schedules.join(', ') })}</p>}
          {!!mv.rules && <p class="small">{t('{n} of your answer rules for it are deleted: they were for the Home of {from}.', { n: mv.rules, from })}</p>}
          {!!mv.epics?.length && <p class="small">{t('These epics move along with it: {list}', { list: mv.epics.join(', ') })}</p>}
          <p class="dim small">{t('Moving asks for your passkey, and is recorded in the activity log.')}</p>
          <div class="modal-actions">
            <button type="button" class="btn" onClick={onClose}>
              {t('Cancel')}
            </button>
            <button type="button" class={cls('btn', del && chosen.size ? 'danger' : 'primary')} disabled={busy || !!mv.blocked?.length} onClick={move}>
              {busy && <Spinner size={12} />}{' '}
              {!chosen.size
                ? t('Move it')
                : del
                  ? t('Move it and delete {n}', { n: chosen.size })
                  : t('Move it and archive {n}', { n: chosen.size })}
            </button>
          </div>
        </div>
      )}
    </Modal>
  )
}

// ---- managing paddocks (Account → Paddocks) ----

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)

/** My paddocks and my groups': made, renamed, given hosts and deleted by
 *  their owner (me, or the group's owners). */
export function PaddocksTab() {
  const owned = groups.value.filter((g) => g.myRole === 'owner')
  const [name, setName] = useState('')
  const [owner, setOwner] = useState('')
  const [hosts, setHosts] = useState('')
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState('')
  const create = async () => {
    setBusy(true)
    try {
      const pd = await api<Paddock>('POST', '/api/paddocks', { name, group: owner, netAllow: lines(hosts) })
      if (!paddocks.value.some((x) => x.id === pd.id)) paddocks.value = [...paddocks.value, pd]
      setName('')
      setHosts('')
      setOpen(pd.id)
      toast(t('Paddock {name} made', { name: pd.name }))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const sorted = [...paddocks.value].sort((a, b) => (a.ownerGroup || '').localeCompare(b.ownerGroup || '') || a.name.localeCompare(b.name))
  return (
    <div class="col gap-l">
      <section class="card col gap">
        <h3>
          <ILock size={16} /> {t('Paddocks')}
        </h3>
        <p class="dim small">{t('A paddock keeps a customer’s projects apart from the rest. You get a Home of its own there, which sees only its projects, has no internet of its own (only your agents’ services and the hosts you allow) and no GitHub. Your other Homes don’t see its projects. You still see everything in Collie.')}</p>
        <p class="dim small">{t('Put a project in a paddock in its Settings. A group’s projects go in the group’s paddocks, which its owners make.')}</p>
        {!sandbox.value.available && <div class="warn small">{t('Paddocks need containers (Podman) on the server.')}</div>}
      </section>
      {sorted.map((pd) => (
        <PaddockRow key={pd.id} pd={pd} open={open === pd.id} onToggle={() => setOpen(open === pd.id ? '' : pd.id)} />
      ))}
      {sandbox.value.available && (
        <section class="card col gap">
          <h3>{t('New paddock')}</h3>
          <input class="input" maxLength={60} placeholder={t('e.g. Acme')} aria-label={t('Name')} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
          {owned.length > 0 && (
            <select class="select" value={owner} aria-label={t('Whose')} onChange={(e) => setOwner((e.target as HTMLSelectElement).value)}>
              <option value="">{t('Mine')}</option>
              {owned.map((g) => (
                <option key={g.id} value={g.id}>
                  {t('Group {name}', { name: g.name })}
                </option>
              ))}
            </select>
          )}
          <label class="col gap-s">
            <span class="small">{t('Hosts its Home may reach, besides your agents’ services (one per line, *.example.com for subdomains)')}</span>
            <textarea class="input mono" rows={3} value={hosts} placeholder={'api.acme.example'} onInput={(e) => setHosts((e.target as HTMLTextAreaElement).value)} />
          </label>
          <div class="modal-actions">
            <button type="button" class="btn primary" disabled={busy || !name.trim()} onClick={create}>
              {busy && <Spinner size={12} />} {t('Make the paddock')}
            </button>
          </div>
        </section>
      )}
    </div>
  )
}

function PaddockRow({ pd, open, onToggle }: { pd: Paddock; open: boolean; onToggle: () => void }) {
  const mine = pd.ownerGroup ? groupById.value.get(pd.ownerGroup)?.myRole === 'owner' : pd.ownerUser === me.value?.id
  const inIt = projects.value.filter((p) => p.paddock === pd.id)
  const [name, setName] = useState(pd.name)
  const [hosts, setHosts] = useState((pd.netAllow || []).join('\n'))
  const [busy, setBusy] = useState('')
  useEffect(() => setName(pd.name), [pd.name])
  useEffect(() => setHosts((pd.netAllow || []).join('\n')), [(pd.netAllow || []).join('\n')])
  const changed = name.trim() !== pd.name || lines(hosts).join('\n') !== (pd.netAllow || []).join('\n')
  const save = async () => {
    setBusy('save')
    try {
      const body: Record<string, unknown> = {}
      if (name.trim() !== pd.name) body.name = name
      if (lines(hosts).join('\n') !== (pd.netAllow || []).join('\n')) body.netAllow = lines(hosts)
      await api('PATCH', `/api/paddocks/${pd.id}`, body)
      toast(t('Saved'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const remove = async () => {
    if (!confirm(t('Delete the paddock {name}?\n\nIts Homes are deleted with it: every member’s conversations there, its workspace and its memory. Its epics stay, for people.', { name: pd.name }))) return
    setBusy('delete')
    try {
      await api('DELETE', `/api/paddocks/${pd.id}`)
      toast(t('Paddock {name} deleted', { name: pd.name }))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return (
    <section class="card col gap">
      <button type="button" class="row gap pd-head" onClick={onToggle} aria-expanded={open}>
        <ILock size={15} />
        <b class="grow ellipsis">{pd.name}</b>
        <span class="dim small">
          {pd.ownerGroup ? t('Group {name}', { name: groupById.value.get(pd.ownerGroup)?.name || '' }) : t('Mine')} · {t('{n} project(s)', { n: inIt.length })}
        </span>
      </button>
      {open && (
        <div class="col gap">
          {inIt.length > 0 && <p class="small">{inIt.map((p) => p.name).join(', ')}</p>}
          <div class="row gap wrap">
            <button type="button" class="btn small" onClick={() => openPaddockHome(pd.id)}>
              <IHome size={13} /> {t('Open its Home')}
            </button>
          </div>
          {mine ? (
            <>
              <input class="input" maxLength={60} aria-label={t('Name')} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
              <label class="col gap-s">
                <span class="small">{t('Hosts its Home may reach, besides your agents’ services (one per line, *.example.com for subdomains)')}</span>
                <textarea class="input mono" rows={3} value={hosts} placeholder={'api.acme.example'} onInput={(e) => setHosts((e.target as HTMLTextAreaElement).value)} />
              </label>
              <p class="dim small">{t('Changing the hosts asks for your passkey. It applies at once, to every member’s Home there.')}</p>
              <div class="modal-actions">
                <button type="button" class="btn ghost danger small" disabled={!!busy || inIt.length > 0} title={inIt.length ? t('Move its projects out first') : undefined} onClick={remove}>
                  {t('Delete')}
                </button>
                <span class="grow" />
                <button type="button" class="btn primary" disabled={!!busy || !changed || !name.trim()} onClick={save}>
                  {busy === 'save' && <Spinner size={12} />} {t('Save')}
                </button>
              </div>
            </>
          ) : (
            <p class="dim small">
              {t('Its Home may reach: {hosts}', { hosts: (pd.netAllow || []).join(', ') || t('only your agents’ services') })} · {t('The group’s owners manage it.')}
            </p>
          )}
          <HomeAnswersCard paddock={pd.id} />
        </div>
      )}
    </section>
  )
}
