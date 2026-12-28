import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { toast, toastError } from '../store'
import { clockTime } from '../util'
import { IDownload, ITrash } from './icons'

/** A Home Collie keeps for the admins since its user left the group whose
 *  paddock it is in (session/paddock_leave.go). */
export interface HeldHome {
  id: string
  user: string
  userName?: string
  paddock: string
  paddockName: string
  paddockGone?: boolean
  group?: string
  groupName?: string
  leftAt: number
  sessions: number
  member?: boolean
  hasHome?: boolean
  /** Its files are still in the user's folder: Collie couldn't move them away. */
  notMoved?: boolean
}

function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** Admin → Users: the Homes of people who left a group. Only admins see,
 *  download, give back or delete them, each with a passkey check. */
export function HeldHomes({ names }: { names: Record<string, string> }) {
  const [list, setList] = useState<HeldHome[] | null>(null)
  const [busy, setBusy] = useState('')
  const load = () =>
    api<{ homes: HeldHome[] }>('GET', '/api/admin/held-homes')
      .then(r => setList(r.homes))
      .catch(toastError)
  useEffect(() => {
    load()
  }, [])
  if (!list || list.length === 0) return null
  const run = (key: string, fn: () => Promise<unknown>) => async () => {
    setBusy(key)
    try {
      await fn()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
      load()
    }
  }
  return (
    <section class="card col gap" data-at="held-homes">
      <h3>{t('Homes kept after leaving a group')}</h3>
      <p class="dim small">
        {t(
          'When someone leaves a group, or is removed from it, Collie keeps their Home in each of its paddocks: its conversations, files and memory. They no longer see it, also if they join again. Only admins can download it, give it back or delete it, each with your passkey; all of it is in the activity log.',
        )}
      </p>
      {list.map(h => {
        const who = names[h.user] || h.userName || h.user
        const where = h.groupName ? `${h.paddockName} (${h.groupName})` : h.paddockName
        return (
          <div key={h.id} class="col gap-s list-row held-home">
            <div class="small">
              <b>{who}</b> · 🔒 {where}
              {h.paddockGone && <span class="chip">{t('paddock deleted')}</span>}
              {h.member && <span class="chip">{t('in the group again')}</span>}
              <div class="dim">
                {t('left {time}', { time: clockTime(h.leftAt) })}
                {' · ' + t('{n} conversation(s)', { n: h.sessions })}
              </div>
              {h.notMoved && (
                <div class="warn">
                  {t('Collie couldn’t move its files away from their folder (the server’s log says why), and tries again at each change of groups. Until then they can’t open a new Home there.')}
                </div>
              )}
            </div>
            <div class="row gap wrap">
              <button
                class="btn small"
                disabled={!!busy}
                onClick={run('dl' + h.id, async () => {
                  const r = await api<{ url: string }>('POST', `/api/admin/held-homes/${h.id}/export`)
                  download(r.url)
                })}
              >
                <IDownload size={14} /> {t('Download')}
              </button>
              {h.member && (
                <button
                  class="btn small"
                  disabled={!!busy}
                  onClick={() => {
                    const ask = t('Give {user} back their Home in {paddock}? They see its conversations, files and memory again.', {
                      user: who,
                      paddock: h.paddockName,
                    })
                    if (!confirm(h.hasHome ? ask + ' ' + t('The Home they have there now is kept here in its place.') : ask)) return
                    run('gb' + h.id, async () => {
                      await api('POST', `/api/admin/held-homes/${h.id}/give-back`)
                      toast(t('Given back'))
                    })()
                  }}
                >
                  {t('Give back')}
                </button>
              )}
              <button
                class="btn small danger"
                disabled={!!busy}
                aria-label={t('Delete')}
                onClick={() => {
                  if (
                    !confirm(
                      t('Delete {user}’s Home in {paddock} for good, with its conversations, files and memory? Download it first if you may need it.', {
                        user: who,
                        paddock: h.paddockName,
                      }),
                    )
                  )
                    return
                  run('rm' + h.id, () => api('DELETE', `/api/admin/held-homes/${h.id}`))()
                }}
              >
                <ITrash size={14} />
              </button>
            </div>
          </div>
        )
      })}
    </section>
  )
}
