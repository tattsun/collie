import { useEffect, useRef, useState } from 'preact/hooks'
import type { Paddock, PaddockMembersGitHub, PaddockSecrets } from '../types'
import { api } from '../api'
import { toast, toastError, varsSaved } from '../store'
import { t } from '../i18n'
import { ICheck, Spinner } from './icons'

// What a paddock's owner sets for all its members (PaddockPage): its
// secrets, and which GitHub connections are used there, with how each
// member's fits.

/** The paddock's secrets: names for everyone, values for nobody. Its
 *  owner adds, replaces and removes them, each change on its own. */
export function PaddockSecretsCard({ pd, mine, group }: { pd: Paddock; mine: boolean; group: boolean }) {
  const keys = pd.secrets || []
  const [view, setView] = useState<PaddockSecrets | null>(null)
  const ignored = view?.ignored || []
  const notInHome = view?.notInHome || []
  const [name, setName] = useState('')
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState('')
  const valueRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (keys.length === 0) return
    api<PaddockSecrets>('GET', `/api/paddocks/${pd.id}/secrets`)
      .then(setView)
      .catch(() => {})
  }, [pd.id, keys.join(',')])
  const key = name.trim()
  const replacing = keys.includes(key)
  const put = async (body: { set?: Record<string, string>; remove?: string[] }, what: string) => {
    setBusy(what)
    try {
      await api('PUT', `/api/paddocks/${pd.id}/secrets`, body)
      varsSaved.value++
      toast(t('Saved — applies to agents and shells started from now on'))
      return true
    } catch (e) {
      toastError(e)
      return false
    } finally {
      setBusy('')
    }
  }
  const add = async (e: Event) => {
    e.preventDefault()
    if (!key || !value.trim()) return
    if (await put({ set: { [key]: value } }, 'add')) {
      setName('')
      setValue('')
    }
  }
  const remove = (k: string) => {
    if (!confirm(t('Remove {name} from the paddock’s secrets? Agents and shells started from now on won’t have it.', { name: k }))) return
    put({ remove: [k] }, k)
  }
  return (
    <section class={mine ? 'card col gap' : 'card col gap pd-ro'} data-at="secrets">
      <h3>{t('Paddock secrets (shared)')}</h3>
      <p class="dim small">
        {mine
          ? t('Variables for every member’s Home and sessions in this paddock: a project’s secrets, for the whole paddock. Collie shows no value again, you included: to change one, replace it. Every member’s agents and terminals here get them, so members can print them there. A project’s own secrets win over them.')
          : group
            ? t('Set by the group’s owners for every member’s Home and sessions here. Collie doesn’t show their values, but your agents and terminals here get them.')
            : t('Set for your Home and sessions here. Collie doesn’t show their values again.')}
      </p>
      {keys.length === 0 ? (
        <p class="dim small">{t('None yet.')}</p>
      ) : (
        <div class="pd-secrets">
          {keys.map((k) => (
            <div key={k} class="pd-secret">
              <div class="grow col pd-secret-name">
                <code class="ellipsis">{k}</code>
                {notInHome.includes(k) && <span class="dim small">{t('Projects only')}</span>}
              </div>
              <span class="dim mono" aria-label={t('hidden value')}>
                ••••
              </span>
              {mine && (
                <>
                  <button
                    type="button"
                    class="link-btn"
                    disabled={!!busy}
                    onClick={() => {
                      setName(k)
                      setValue('')
                      valueRef.current?.focus()
                    }}
                  >
                    {t('Replace')}
                  </button>
                  <button type="button" class="link-btn danger" disabled={!!busy} onClick={() => remove(k)}>
                    {busy === k ? <Spinner size={11} /> : t('Remove')}
                  </button>
                </>
              )}
            </div>
          ))}
        </div>
      )}
      <p class="dim small">
        {group
          ? t('Members’ Homes here get only those named like credentials: ending in _KEY, _TOKEN, _SECRET, _PASSWORD, _DSN or _ID. The others reach the paddock’s projects only.')
          : t('Your Home here gets only those named like credentials: ending in _KEY, _TOKEN, _SECRET, _PASSWORD, _DSN or _ID. The others reach the paddock’s projects only.')}
      </p>
      {mine && ignored.length > 0 && (
        <p class="warn small">
          {t('Ignored: {names}. A paddock’s secrets can’t set an agent’s account or keys, its proxy or certificates, or what makes tools run code.', { names: ignored.join(', ') })}{' '}
          <button type="button" class="link-btn" disabled={!!busy} onClick={() => put({ remove: ignored }, 'ignored')}>
            {t('Remove them')}
          </button>
        </p>
      )}
      {mine && (
        <form class="pd-secret-add" onSubmit={add}>
          <input class="input mono" aria-label={t('Name')} placeholder="ACME_API_KEY" autocomplete="off" spellcheck={false} maxLength={128} value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
          <input ref={valueRef} class="input mono" type="password" aria-label={t('Value')} placeholder={t('Value')} autocomplete="new-password" value={value} onInput={(e) => setValue((e.target as HTMLInputElement).value)} />
          <button type="submit" class="btn" disabled={!!busy || !key || !value.trim()}>
            {busy === 'add' && <Spinner size={12} />} {replacing ? t('Replace') : t('Add')}
          </button>
        </form>
      )}
      {mine && <p class="dim small">{t('Giving a value asks for your passkey, unless you confirmed it in the last 2 minutes. It reaches agents and shells started from then on.')}</p>}
    </section>
  )
}

const fitLabel: Record<string, () => string> = {
  ok: () => t('✓ Reaches only this paddock’s repositories'),
  warn: () => t('⚠ Reaches other repositories too'),
  unknown: () => t('Not checked yet'),
  none: () => t('No connection'),
}

/** Which GitHub connections are used in the paddock: everyone's choice,
 *  or only those that fit. Its owner sees how each member's fits (never
 *  which connection it is or where it reaches). */
export function PaddockGitHubRule({ pd, mine, group, fitOnly, setFitOnly }: { pd: Paddock; mine: boolean; group: boolean; fitOnly: boolean; setFitOnly: (v: boolean) => void }) {
  // undefined while it loads, null when it couldn't (no GitHub here, say).
  const [list, setList] = useState<PaddockMembersGitHub | null | undefined>(undefined)
  const showMembers = mine && group
  useEffect(() => {
    if (!showMembers) return
    api<PaddockMembersGitHub>('GET', `/api/paddocks/${pd.id}/github/members`)
      .then(setList)
      .catch(() => setList(null))
  }, [pd.id, showMembers, !!pd.githubFitOnly, (pd.githubOwners || []).join(','), (pd.secrets || []).join(',')])
  return (
    <section class={mine ? 'card col gap' : 'card col gap pd-ro'} data-at="github-rule">
      <h3>{t('GitHub connections used here')}</h3>
      {mine ? (
        <label class="row gap-s pd-check">
          <input type="checkbox" checked={fitOnly} onChange={(e) => setFitOnly((e.target as HTMLInputElement).checked)} />
          <span>{t('Only connections that reach just this paddock’s repositories')}</span>
        </label>
      ) : (
        <p class="small">
          {pd.githubFitOnly ? (
            <>
              <ICheck size={12} /> {t('Only connections that reach just this paddock’s repositories')}
            </>
          ) : (
            t('Each member’s chosen connection')
          )}
        </p>
      )}
      <p class="dim small">
        {(mine ? fitOnly : pd.githubFitOnly)
          ? t('A connection that also reaches other repositories (⚠), or that Collie hasn’t checked yet, isn’t used here: that member’s agents get no GitHub token. Nor is a GitHub token from a member’s variables for this paddock, their Claude account or a project’s secrets; one in the paddock’s secrets is. Owners of repositories are added only from projects the paddock’s owner makes, clones or moves in here, or when they look at the remotes again.')
          : t('Each member’s chosen connection is used, also one that reaches other customers’ repositories (⚠).')}
      </p>
      {showMembers && list !== null && (
        <>
          <h3>{t('Members’ connections')}</h3>
          {!list ? (
            <Spinner />
          ) : (
            <>
              <div class="pd-members">
                {list.members.map((x) => (
                  <div key={x.user} class="pd-member">
                    <span class="grow ellipsis">{x.name}</span>
                    <span class={x.state === 'ok' ? 'pd-badge ok-badge' : x.state === 'warn' ? 'pd-badge warn-badge' : 'pd-badge'}>{(fitLabel[x.state] || fitLabel.unknown)()}</span>
                    {x.state !== 'none' && !x.used && <span class="dim small">{t('not used')}</span>}
                  </div>
                ))}
              </div>
              <p class="dim small">{t('You see how each fits, not which connection it is or where it reaches.')}</p>
              {list.secretToken && <p class="small">{t('The paddock’s secrets have a GitHub token: agents here use it instead of each member’s connection.')}</p>}
            </>
          )}
        </>
      )}
    </section>
  )
}
