import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { toast, toastError } from '../store'
import { clockTime } from '../util'
import { Needs, SettingBlock, SettingFailed, SettingRow, SettingWay } from './SettingRow'

/** A Home Collie keeps for the admins since its user left the group whose
 *  paddock it is in (session/paddock_leave.go). */
interface HeldHome {
  id: string
  user: string
  userName?: string
  paddockName: string
  paddockGone?: boolean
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

/** Settings → Users: the Homes of people who left a group, if there are any.
 *  Only admins see, download, give back or delete them, each with a passkey
 *  check. names: everyone's, by their id. */
export function HeldHomes({ names }: { names: Record<string, string> }) {
  const [list, setList] = useState<HeldHome[]>([])
  const [failed, setFailed] = useState('')
  const load = () =>
    api<{ homes: HeldHome[] }>('GET', '/api/admin/held-homes')
      .then((r) => {
        setList(r.homes)
        setFailed('')
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  useEffect(() => void load(), [])
  return (
    <>
      {failed && <SettingFailed onRetry={load}>{failed}</SettingFailed>}
      {list.length > 0 && (
        <SettingBlock at="held-homes" title={t('Homes kept after leaving a group')} lead={t('When someone leaves a group, Collie keeps the Homes they had in its paddocks, with their conversations, files and memory. They no longer see them, also if they join again.')}>
          {list.map((h) => (
            <Held key={h.id} h={h} who={names[h.user] || h.userName || h.user} load={load} />
          ))}
        </SettingBlock>
      )}
    </>
  )
}

function Held({ h, who, load }: { h: HeldHome; who: string; load: () => Promise<void> }) {
  const [busy, setBusy] = useState('')
  const run = async (what: string, fn: () => Promise<unknown>) => {
    setBusy(what)
    try {
      await fn()
    } catch (e) {
      toastError(e)
    }
    await load()
    setBusy('')
  }
  const giveBack = () => {
    const ask = t('Give {user} back their Home in {paddock}? They see its conversations, files and memory again.', { user: who, paddock: h.paddockName })
    if (!confirm(h.hasHome ? ask + ' ' + t('The Home they have there now is kept here in its place.') : ask)) return
    void run('give back', async () => {
      await api('POST', `/api/admin/held-homes/${h.id}/give-back`)
      toast(t('Given back'))
    })
  }
  const remove = () => {
    if (!confirm(t('Delete {user}’s Home in {paddock} for good, with its conversations, files and memory? Download it first if you may need it.', { user: who, paddock: h.paddockName }))) return
    void run('delete', async () => {
      await api('DELETE', `/api/admin/held-homes/${h.id}`)
      toast(t('Deleted'))
    })
  }
  return (
    <SettingRow
      name={`${who} · ${h.groupName ? `${h.paddockName} (${h.groupName})` : h.paddockName}`}
      sub={`${t('left {time}', { time: clockTime(h.leftAt) })} · ${t('{n} conversation(s)', { n: h.sessions })}`}
      value={h.notMoved ? <Needs>{t('Needs a look')}</Needs> : h.paddockGone ? t('paddock deleted') : h.member ? t('in the group again') : ''}
    >
      {() => (
        <>
          {h.notMoved && <p class="warn small">{t('Collie couldn’t move its files away from their folder (the server’s log says why), and tries again at each change of groups. Until then they can’t open a new Home there.')}</p>}
          <SettingWay
            busy={busy === 'download'}
            disabled={!!busy}
            label={t('Download')}
            hint={t('A ZIP file with its conversations, files and memory.')}
            onClick={() => void run('download', async () => download((await api<{ url: string }>('POST', `/api/admin/held-homes/${h.id}/export`)).url))}
          />
          {h.member && <SettingWay busy={busy === 'give back'} disabled={!!busy} label={t('Give back')} hint={t('They see its conversations, files and memory again.')} onClick={giveBack} />}
          <SettingWay danger busy={busy === 'delete'} disabled={!!busy} label={t('Delete')} hint={t('For good. Download it first if you may need it.')} onClick={remove} />
        </>
      )}
    </SettingRow>
  )
}
