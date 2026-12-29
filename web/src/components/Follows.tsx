import { useState } from 'preact/hooks'
import type { Schedule, Session } from '../types'
import { api } from '../api'
import { projectById, reportsTo, schedules, sessionById, shownStatus, toastError } from '../store'
import { describeTiming } from '../schedule'
import { t } from '../i18n'
import { IBell, IClock } from './icons'
import { Modal, StatusDot } from './ui'

/** What Collie tells the Home conversation about: the sessions its agent
 *  watches, and the schedules that report to it. */
export function follows(s: Session): { watched: Session[]; reporting: Schedule[] } {
  return {
    watched: (s.watching || []).map((id) => sessionById.value.get(id)).filter((x) => !!x && !x.archived) as Session[],
    reporting: schedules.value.filter((sc) => sc.tell === s.id && !!reportsTo(sc)),
  }
}

export const unwatch = (conv: string, id: string) => api('DELETE', `/api/sessions/${conv}/watching/${id}`).catch(toastError)
export const stopReports = (id: string) => api('PATCH', `/api/schedules/${id}`, { tell: '' }).catch(toastError)

/** The bell in a Home conversation's header, with how many of them there are. */
export function FollowsButton({ s }: { s: Session }) {
  const [open, setOpen] = useState(false)
  const { watched, reporting } = follows(s)
  const n = watched.length + reporting.length
  if (!n && !open) return null
  const label = t('What Collie tells Home about')
  return (
    <>
      <button type="button" class="icon-btn follows-btn" onClick={() => setOpen(true)} title={label} aria-label={`${label} (${n})`}>
        <IBell size={17} />
        <span class="follows-n">{n}</span>
      </button>
      {open && <FollowsList s={s} watched={watched} reporting={reporting} onClose={() => setOpen(false)} />}
    </>
  )
}

function FollowsList({ s, watched, reporting, onClose }: { s: Session; watched: Session[]; reporting: Schedule[]; onClose: () => void }) {
  return (
    <Modal title={t('What Collie tells Home about')} onClose={onClose}>
      <p class="dim small follows-note">{t('Collie writes to this conversation when there is news of these, and Home takes a turn on it.')}</p>
      {reporting.length > 0 && (
        <section class="follows">
          <h3>{t('Schedules that report here')}</h3>
          {reporting.map((sc) => (
            <div key={sc.id} class="follows-row">
              <IClock size={15} />
              <a class="grow minw0" href={`#/schedules/${sc.id}`} onClick={onClose}>
                <span class="b ellipsis">{sc.title || sc.prompt}</span>
                <span class="dim small ellipsis">
                  {describeTiming(sc)} · {projectLabel(sc.projectId)}
                </span>
              </a>
              <button type="button" class="btn small" onClick={() => stopReports(sc.id)} aria-label={t('Stop reports of “{name}”', { name: sc.title || sc.prompt.slice(0, 40) })}>
                {t('Stop reports')}
              </button>
            </div>
          ))}
        </section>
      )}
      {watched.length > 0 && (
        <section class="follows">
          <h3>{t('Sessions Home watches')}</h3>
          {watched.map((x) => (
            <div key={x.id} class="follows-row">
              <StatusDot status={shownStatus(x)} bg={!!x.tasks?.length} />
              <a class="grow minw0" href={`#/s/${x.id}`} onClick={onClose}>
                <span class="b ellipsis">{x.title}</span>
                <span class="dim small ellipsis">{projectLabel(x.projectId)}</span>
              </a>
              <button type="button" class="btn small" onClick={() => unwatch(s.id, x.id)} aria-label={t('Stop watching “{name}”', { name: x.title })}>
                {t('Stop watching')}
              </button>
            </div>
          ))}
        </section>
      )}
      {watched.length + reporting.length === 0 && <p class="dim">{t('Nothing any more.')}</p>}
    </Modal>
  )
}

const projectLabel = (id: string) => {
  const p = projectById.value.get(id)
  return p?.home ? t('Home') : p?.name || t('(project not available)')
}
