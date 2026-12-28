import type { ComponentChildren } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import type { Paddock, PaddockMembersGitHub, PaddockOwners, PaddockSecrets } from '../types'
import { api, ApiError } from '../api'
import { t } from '../i18n'
import { atWorkIn, paddockKey, takePaddock, usePaddockChoice, usePaddockSave } from '../paddockSave'
import { draftOf, draftOver, hasDraft } from '../settingsDrafts'
import { type Saved, meanwhile } from '../settingsSave'
import { paddockById, paddocks, toast, toastError, varsSaved } from '../store'
import { Failed } from './PaddockBring'
import { IGlobe, ILock, Spinner } from './icons'
import { ChangedElsewhere, ChoiceSave, Needs, SaveBar, SettingFixed, SettingRow } from './SettingRow'
import { Segmented, Toggle } from './ui'

// On a paddock's page, what holds for all of it: its owner (a group's
// owners) decides, the others see what it is.

interface Props {
  pd: Paddock
  mine: boolean
}
const unsaved = (pd: Paddock, what: string) => hasDraft(paddockKey(pd, what))
const allowed = (on: boolean | undefined) => (on ? t('May come in') : t('Not allowed'))

// ---- the network ----

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
const text = (l?: string[]) => (l || []).join('\n')

/** What its Homes reach, in a word or two. */
export const homeNetText = (pd: Paddock) => (pd.homeNet === 'internet' ? t('Whole internet') : t('Allowlist only'))
const hostsText = (n: number) => (!n ? t('None') : n === 1 ? t('1 host') : t('{n} hosts', { n }))

export function HomeNetworkRow({ pd, mine }: Props) {
  const name = t('Home’s network')
  if (!mine) return <SettingFixed at="network" name={name} sub={pd.homeNet === 'internet' ? undefined : t('Web search and fetch are off there.')} value={homeNetText(pd)} />
  return (
    <SettingRow at="network" name={name} value={homeNetText(pd)} unsaved={unsaved(pd, 'homeNet')}>
      {() => <HomeNetwork pd={pd} />}
    </SettingRow>
  )
}

function HomeNetwork({ pd }: { pd: Paddock }) {
  const c = usePaddockChoice(pd, 'homeNet', pd.homeNet || '', {
    less: (v) => !v,
    ask: () => (atWorkIn(pd, 'homes') ? t('A Home of this paddock is at work. Saving stops it, to start again on the new network. Continue?') : undefined),
    said: () => t('Saved — its Homes start again on the new network'),
  })
  return (
    <>
      <Segmented<'' | 'internet'>
        value={c.value}
        onChange={c.pick}
        options={[
          { value: '', label: <><ILock size={12} /> {t('Allowlist (recommended)')}</> },
          { value: 'internet', label: <><IGlobe size={12} /> {t('Whole internet')}</> },
        ]}
      />
      <p class="dim small">
        {c.value === 'internet'
          ? t('The same way out as your Home in the default paddock: any host on the internet (not your LAN, tailnet or this server), web search and fetch, and Antigravity. It still sees only this paddock’s projects and gets only the GitHub connection and sign-ins chosen for it, and connectors only if allowed here, but what it reads and the keys it gets can go to any host.')
          : t('Only your agents’ services and the hosts below. Web search and fetch are off, and Antigravity doesn’t run there.')}
      </p>
      <ChoiceSave c={c} now={homeNetText(pd)} />
    </>
  )
}

export function HostsRow({ pd, mine }: Props) {
  const sub = pd.homeNet === 'internet' ? t('For the allowlists new projects here start with') : t('For its Home, and for the allowlists new projects here start with')
  const n = pd.netAllow?.length || 0
  if (!mine && !n) return <SettingFixed at="new-network" name={t('Allowed hosts')} sub={sub} value={hostsText(0)} />
  return (
    <SettingRow at="new-network" name={t('Allowed hosts')} sub={sub} value={hostsText(n)} unsaved={unsaved(pd, 'hosts')}>
      {() => (mine ? <Hosts pd={pd} /> : <p class="mono small pd-hosts">{text(pd.netAllow)}</p>)}
    </SettingRow>
  )
}

export function HostsField({ value, onInput }: { value: string; onInput: (v: string) => void }) {
  return (
    <textarea
      class="input mono env-edit"
      rows={4}
      spellcheck={false}
      autocomplete="off"
      autocapitalize="off"
      autocorrect="off"
      aria-label={t('Allowed hosts')}
      value={value}
      placeholder={'api.acme.example'}
      onInput={(e) => onInput((e.target as HTMLTextAreaElement).value)}
    />
  )
}

function Hosts({ pd }: { pd: Paddock }) {
  const saved = text(pd.netAllow)
  const d = draftOver(paddockKey(pd, 'hosts'), saved)
  const { busy, save } = usePaddockSave(pd)
  const dirty = d.dirty && text(lines(d.value)) !== saved
  const put = async (over: string) => {
    const typed = d.value
    if ((await save({ netAllow: lines(typed) }, { netAllow: lines(over) }, t('Saved'))) === 'saved') d.done(typed, text(paddockById.value.get(pd.id)?.netAllow))
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty) void put(d.was)
      }}
    >
      <HostsField value={d.value} onInput={d.set} />
      <p class="dim small">{t('One host to a line; *.example.com for its subdomains. Agents’ own services are always reached. Each project’s own list can be changed later, in its Settings.')}</p>
      {d.changed && !busy ? <ChangedElsewhere now={saved || t('Empty')} busy={busy} onTake={d.drop} onSave={() => void put(saved)} /> : <SaveBar dirty={dirty} busy={busy} onDrop={d.drop} />}
    </form>
  )
}

// ---- GitHub ----

/** Whose repositories its projects are from: what a connection used here should reach. */
export function OwnersRow({ pd, mine }: Props) {
  const sub = t('A GitHub connection used here should reach only theirs')
  const value = pd.githubOwners?.join(', ') || t('None')
  if (!mine) return <SettingFixed at="github-owners" name={t('Owners of its repositories')} sub={sub} value={value} />
  return (
    <SettingRow at="github-owners" name={t('Owners of its repositories')} sub={sub} value={value}>
      {() => <Owners pd={pd} />}
    </SettingRow>
  )
}

/** Noting them again: first what that would add and drop, then only that is noted. */
function Owners({ pd }: { pd: Paddock }) {
  const [view, setView] = useState<PaddockOwners | null>(null)
  const [busy, setBusy] = useState(false)
  const run = async (f: () => Promise<void>) => {
    setBusy(true)
    try {
      await f()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const look = () => run(async () => setView(await api<PaddockOwners>('GET', `/api/paddocks/${pd.id}/owners`)))
  const note = () =>
    run(async () => {
      takePaddock(pd.id, ['githubOwners'], await api<Paddock>('POST', `/api/paddocks/${pd.id}/owners`, { owners: view!.now }))
      toast(t('Noted again'))
      setView(null)
    })
  return (
    <>
      <p class="dim small">{pd.githubOwners?.length ? t('Noted when a project is made, cloned or moved in here. A remote added later isn’t, until you look again.') : t('No project here has a GitHub remote yet.')}</p>
      {!view ? (
        <div>
          <button type="button" class="btn small" disabled={busy} onClick={look}>
            {busy && <Spinner size={12} />} {t('Look at their remotes again')}
          </button>
        </div>
      ) : !view.added.length && !view.removed.length ? (
        <p class="small" role="status">
          {t('Their remotes say the same as noted.')}{' '}
          <button type="button" class="link-btn" onClick={() => setView(null)}>
            {t('Close')}
          </button>
        </p>
      ) : (
        <div class="pd-owners small col gap-s" role="status">
          {!!view.added.length && <p>{t('Their remotes now also belong to: {list}', { list: view.added.join(', ') })}</p>}
          {!!view.removed.length && <p>{t('No remote belongs to these any more: {list}', { list: view.removed.join(', ') })}</p>}
          {!!view.added.length && <p class="dim">{t('More owners make more GitHub connections fit this paddock. Note them only if they are this customer’s: an agent can add a remote.')}</p>}
          <div class="sr-save">
            <button type="button" class="btn" disabled={busy} onClick={() => setView(null)}>
              {t('Cancel')}
            </button>
            <button type="button" class="btn primary" disabled={busy} onClick={note}>
              {busy && <Spinner size={12} />} {t('Note them')}
            </button>
          </div>
        </div>
      )}
    </>
  )
}

const fitLabel: Record<string, () => string> = {
  ok: () => t('Reaches only this paddock’s repositories'),
  warn: () => t('Reaches other repositories too'),
  unknown: () => t('Not checked yet'),
  none: () => t('No connection'),
}

const ruleText = (fitOnly: boolean | undefined) => (fitOnly ? t('Only those that fit') : t('Any'))

/** Which GitHub connections are used in it: everyone's choice, or only those that fit. */
export function GitHubRuleRow({ pd, mine }: Props) {
  const value = ruleText(pd.githubFitOnly)
  if (!mine) return <SettingFixed at="github-rule" name={t('GitHub connections allowed')} value={value} sub={pd.githubFitOnly ? t('One that also reaches other repositories isn’t used here') : t('Also those that reach other repositories')} />
  return (
    <SettingRow at="github-rule" name={t('GitHub connections allowed')} value={value} unsaved={unsaved(pd, 'githubFitOnly')}>
      {() => <GitHubRule pd={pd} />}
    </SettingRow>
  )
}

function GitHubRule({ pd }: { pd: Paddock }) {
  const c = usePaddockChoice(pd, 'githubFitOnly', !!pd.githubFitOnly, { less: (v) => v, said: () => t('Saved') })
  return (
    <>
      <Toggle
        checked={c.value}
        disabled={c.busy}
        onChange={c.pick}
        label={t('Only connections that reach just this paddock’s repositories')}
        hint={
          c.value
            ? t('A connection that also reaches other repositories, or that Collie hasn’t checked yet, isn’t used here: that member’s agents get no GitHub token. Nor is a GitHub token from a member’s variables for this paddock, their Claude account or a project’s secrets; one in the paddock’s secrets is.')
            : t('Each member’s chosen connection is used, also one that reaches other customers’ repositories.')
        }
      />
      <ChoiceSave c={c} now={ruleText(pd.githubFitOnly)} />
      {pd.ownerGroup && <MembersGitHub pd={pd} />}
    </>
  )
}

/** How each member's connection fits: never which one it is, or where it reaches. */
function MembersGitHub({ pd }: { pd: Paddock }) {
  // undefined while it loads, null when it couldn't (no GitHub here, say).
  const [list, setList] = useState<PaddockMembersGitHub | null | undefined>(undefined)
  useEffect(() => {
    api<PaddockMembersGitHub>('GET', `/api/paddocks/${pd.id}/github/members`)
      .then(setList)
      .catch(() => setList(null))
  }, [pd.id, !!pd.githubFitOnly, text(pd.githubOwners), text(pd.secrets)])
  if (list === null) return null
  return (
    <section class="col gap">
      <h3 class="group-h">{t('Members’ connections')}</h3>
      {!list ? (
        <Spinner />
      ) : (
        <>
          <div class="sb-rows">
            {list.members.map((x) => {
              const fits = (fitLabel[x.state] || fitLabel.unknown)()
              return (
                <SettingFixed
                  key={x.user}
                  name={x.name}
                  sub={x.state === 'warn' && x.used ? <Needs>{fits}</Needs> : fits + (x.state !== 'none' && !x.used ? ` (${t('not used')})` : '')}
                  value=""
                />
              )
            })}
          </div>
          {list.secretToken && <p class="small">{t('The paddock’s secrets have a GitHub token: agents here use it instead of each member’s connection.')}</p>}
          <p class="dim small">{t('You see how each fits, not which connection it is or where it reaches.')}</p>
        </>
      )}
    </section>
  )
}

// ---- what may come in ----

/** Turned off, what each member had turned on goes off too. */
function Allow({ pd, field, label, hint }: { pd: Paddock; field: 'allowOwn' | 'allowConnectors'; label: string; hint: string }) {
  const c = usePaddockChoice(pd, field, !!pd[field], {
    less: (v) => !v,
    ask: (v) => (!v && atWorkIn(pd, 'all') ? t('Agents are at work in this paddock. Saving stops those it changes what comes in for, to start again with what comes in then. Continue?') : undefined),
    said: (v) => (v ? t('Saved') : t('Saved — agents at work here start again with what comes in now')),
  })
  return (
    <>
      <Toggle checked={c.value} disabled={c.busy} onChange={c.pick} label={label} hint={hint} />
      <ChoiceSave c={c} now={allowed(pd[field])} />
      {c.value && (
        <p class="dim small">
          {pd.ownerGroup
            ? t('Turned off, what each member had turned on goes off too: allowed again, nothing comes in until they turn it on again.')
            : t('Turned off, what you had turned on goes off too: allowed again, nothing comes in until you turn it on again.')}
        </p>
      )}
    </>
  )
}

export function AllowOwnRow({ pd, mine }: Props) {
  const group = !!pd.ownerGroup
  const name = group ? t('Members’ own MCP servers and plugins') : t('Your own MCP servers and plugins')
  const value = allowed(pd.allowOwn)
  if (!mine) return <SettingFixed at="allow" name={name} value={value} />
  return (
    <SettingRow at="allow" name={group ? t('Members’ own MCP servers and plugins') : t('Your own MCP servers and plugins')} value={value} unsaved={unsaved(pd, 'allowOwn')}>
      {() => <Allow pd={pd} field="allowOwn" label={group ? t('Members may bring in their own') : t('You may bring in your own')} hint={group ? t('Each member then turns on those of theirs that come in here.') : t('You then turn on those of yours that come in here.')} />}
    </SettingRow>
  )
}

export function AllowConnectorsRow({ pd, mine }: Props) {
  const value = allowed(pd.allowConnectors)
  if (!mine) return <SettingFixed at="allow-connectors" name={t('Connectors and Codex apps')} value={value} />
  return (
    <SettingRow at="allow-connectors" name={t('Connectors and Codex apps')} value={value} unsaved={unsaved(pd, 'allowConnectors')}>
      {() => <Allow pd={pd} field="allowConnectors" label={pd.ownerGroup ? t('Members may use theirs here') : t('You may use yours here')} hint={t('They reach the data of the whole account they belong to (Gmail, Drive, Linear…), through Anthropic’s and OpenAI’s servers.')} />}
    </SettingRow>
  )
}

// ---- its secrets ----

const variables = (n: number) => (!n ? t('None') : n === 1 ? t('1 variable') : t('{n} variables', { n }))

/** Names for everyone in it, values for nobody. */
export function SecretsRow({ pd, mine }: Props) {
  const keys = pd.secrets || []
  return (
    <SettingRow at="secrets" name={t('Paddock secrets (shared)')} sub={pd.ownerGroup ? t('For every member’s agents and terminals here') : t('For your agents and terminals here')} value={variables(keys.length)} unsaved={secretsUnsaved(pd)}>
      {() => <Secrets pd={pd} mine={mine} />}
    </SettingRow>
  )
}
export const secretsUnsaved = (pd: Paddock) => ['', ...(pd.secrets || [])].some((k) => unsaved(pd, 'secret-' + k))

type SecretsBody = { set?: Record<string, string>; remove?: string[]; was?: Record<string, string> }

/** A secret that is being typed; rev: which one it was then (its value is never shown). */
interface Typed {
  value: string
  rev: string
}

function Secrets({ pd, mine }: Props) {
  const keys = pd.secrets || []
  const [view, setView] = useState<PaddockSecrets | null>(null)
  const [failed, setFailed] = useState(false)
  const load = () =>
    api<PaddockSecrets>('GET', `/api/paddocks/${pd.id}/secrets`).then(
      (v) => {
        setView(v)
        setFailed(false)
      },
      () => setFailed(true),
    )
  useEffect(() => void load(), [pd.id, keys.join(','), pd.updatedAt])
  // The row to add one is closed again once one is there.
  const [added, setAdded] = useState(0)
  const put = async (body: SecretsBody): Promise<Saved> => {
    try {
      takePaddock(pd.id, ['secrets', 'updatedAt'], await api<Paddock>('PUT', `/api/paddocks/${pd.id}/secrets`, body))
      varsSaved.value++
      toast(t('Saved — applies to agents and shells started from now on'))
      await load()
      return 'saved'
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.data?.now) {
        const now: PaddockSecrets = e.data.now
        setView(now)
        paddocks.value = paddocks.value.map((x) => (x.id === pd.id ? { ...x, secrets: now.keys } : x))
        return 'changed'
      }
      toastError(e)
      return 'failed'
    }
  }
  if (!view) return failed ? <Failed /> : <Spinner />
  const ignored = view.ignored || []
  return (
    <>
      <p class="dim small">
        {mine
          ? t('Every member’s agents and terminals here get them, so members can print them there. Collie shows no value again, you included: to change one, replace it. A project’s own secrets win over them.')
          : t('Collie doesn’t show their values, but your agents and terminals here get them.')}
      </p>
      <div class="sb-rows">
        {keys.map((k) => {
          const sub = view.notInHome.includes(k) ? t('For its projects only, not for the Homes here') : undefined
          return mine ? (
            <SettingRow key={k} name={k} sub={sub} value={HIDDEN} unsaved={unsaved(pd, 'secret-' + k)}>
              {() => <Secret pd={pd} k={k} rev={view.revs?.[k] || ''} put={put} />}
            </SettingRow>
          ) : (
            <SettingFixed key={k} name={k} sub={sub} value={HIDDEN} />
          )
        })}
        {!mine && !keys.length && <SettingFixed name={t('None yet.')} value="" />}
        {mine && (
          <SettingRow key={added} name={t('Add a secret')} value="" unsaved={unsaved(pd, 'secret-')} open={!keys.length}>
            {() => <NewSecret pd={pd} keys={keys} put={put} onAdded={() => setAdded((n) => n + 1)} />}
          </SettingRow>
        )}
      </div>
      {mine && ignored.length > 0 && (
        <p class="warn small">
          {t('Ignored: {names}. A paddock’s secrets can’t set an agent’s account or keys, its proxy or certificates, or what makes tools run code.', { names: ignored.join(', ') })}{' '}
          <button type="button" class="link-btn" onClick={() => void put({ remove: ignored })}>
            {t('Remove them')}
          </button>
        </p>
      )}
      <p class="dim small">{t('The Homes here get only those named like credentials: ending in _KEY, _TOKEN, _SECRET, _PASSWORD, _DSN or _ID.')}</p>
    </>
  )
}
const HIDDEN: ComponentChildren = (
  <span class="mono" aria-hidden="true">
    ••••
  </span>
)

const ValueField = ({ label, value, onInput }: { label: string; value: string; onInput: (v: string) => void }) => (
  <label class="field">
    <span class="field-l">{label}</span>
    <input class="input mono" type="password" autocomplete="new-password" value={value} onInput={(e) => onInput((e.target as HTMLInputElement).value)} />
  </label>
)

/** Replaced or removed, as it is known here: not one put there meanwhile on another device. */
function Secret({ pd, k, rev, put }: { pd: Paddock; k: string; rev: string; put: (body: SecretsBody) => Promise<Saved> }) {
  const [busy, setBusy] = useState(false)
  const d = draftOver<Typed>(paddockKey(pd, 'secret-' + k), { value: '', rev })
  const { value } = d.value
  const replace = async (over: string) => {
    const typed = d.value
    setBusy(true)
    if ((await put({ set: { [k]: value }, was: { [k]: over } })) === 'saved') d.done(typed, { value: '', rev: '' })
    setBusy(false)
  }
  const remove = async () => {
    if (!confirm(t('Remove {name} from the paddock’s secrets? Agents and shells started from now on won’t have it.', { name: k }))) return
    setBusy(true)
    const came = await put({ remove: [k], was: { [k]: rev } })
    if (came === 'saved') d.drop()
    else if (came === 'changed') meanwhile()
    setBusy(false)
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (value.trim()) void replace(d.was.rev)
      }}
    >
      <ValueField label={t('New value')} value={value} onInput={(v) => (v ? d.set({ value: v, rev: d.was.rev }) : d.drop())} />
      {d.changed && !busy ? (
        <ChangedElsewhere now={t('Another value, which Collie doesn’t show')} busy={busy} onTake={d.drop} onSave={() => void replace(rev)} />
      ) : (
        <SaveBar dirty={d.dirty} ready={!!value.trim()} busy={busy} onDrop={d.drop} />
      )}
      <div>
        <button type="button" class="btn small danger" disabled={busy} onClick={remove}>
          {t('Remove')}
        </button>
      </div>
    </form>
  )
}

function NewSecret({ pd, keys, put, onAdded }: { pd: Paddock; keys: string[]; put: (body: SecretsBody) => Promise<Saved>; onAdded: () => void }) {
  const [busy, setBusy] = useState(false)
  const d = draftOf(paddockKey(pd, 'secret-'), { key: '', value: '' })
  const { key, value } = d.value
  const there = keys.includes(key.trim())
  const add = async () => {
    setBusy(true)
    const came = await put({ set: { [key.trim()]: value }, was: { [key.trim()]: '' } })
    setBusy(false)
    if (came !== 'saved') return
    d.drop()
    onAdded()
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        void add()
      }}
    >
      <label class="field">
        <span class="field-l">{t('Name')}</span>
        <input class="input mono" placeholder="ACME_API_KEY" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck={false} maxLength={128} value={key} onInput={(e) => d.set({ key: (e.target as HTMLInputElement).value, value })} />
      </label>
      {there && <p class="warn small">{t('There is one with this name already: open its row to replace it.')}</p>}
      <ValueField label={t('Value')} value={value} onInput={(v) => d.set({ key, value: v })} />
      <SaveBar dirty={d.dirty} ready={!!key.trim() && !!value.trim() && !there} busy={busy} onDrop={d.drop} />
    </form>
  )
}

// ---- its name ----

export function NameRow({ pd, mine }: Props) {
  if (!mine) return null
  return (
    <SettingRow at="name" name={t('Name')} value={pd.name} unsaved={unsaved(pd, 'name')}>
      {() => <Name pd={pd} />}
    </SettingRow>
  )
}

function Name({ pd }: { pd: Paddock }) {
  const d = draftOver(paddockKey(pd, 'name'), pd.name)
  const { busy, save } = usePaddockSave(pd)
  const put = async (was: string) => {
    const typed = d.value
    if ((await save({ name: typed.trim() }, { name: was }, t('Saved'))) === 'saved') d.done(typed, typed.trim())
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (d.value.trim()) void put(d.was)
      }}
    >
      <input class="input" maxLength={60} aria-label={t('Name')} value={d.value} onInput={(e) => d.set((e.target as HTMLInputElement).value)} />
      {d.changed && !busy ? <ChangedElsewhere now={pd.name} busy={busy} onTake={d.drop} onSave={() => void put(pd.name)} /> : <SaveBar dirty={d.dirty} ready={!!d.value.trim()} busy={busy} onDrop={d.drop} />}
    </form>
  )
}
