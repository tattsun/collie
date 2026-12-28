// Settings → Agent accounts: my own plans and keys, which my agents run on,
// where which one is used, and how they go on after a usage limit. A
// sign-in goes on when its row is closed, and is here again after a reload
// (signIns.ts). Keys are typed into dialogs only, which forget them.
import { type ComponentChildren, Fragment } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { appOnWindows } from '../desktopapp'
import { t, ts } from '../i18n'
import { askClaudeUsed, askMyClaude, type ClaudeAccount, type ClaudeAccounts, type ClaudeUse, type ClaudeUsed, type Kind, myClaude } from '../myClaude'
import { beginSignIn, cancelSignIn, useSignIn } from '../signIns'
import type { What } from '../signInsBegun'
import { antigravityStatusIn, claudeMissing, clock, codexStatusIn, desktop, openCodeStatusIn, type OpenCodeStatus, paddocks, projects, sessionPrefs, toast, toastError, varsSaved } from '../store'
import type { Paddock } from '../types'
import { ago, cls } from '../util'
import { AntigravityKeyModal, antigravityLoginLabel, OpenCodeKeyModal, providerHow, ProviderNeeds, removeProvider, signAntigravityOut, useOpenCodeNow } from './AgentSignIns'
import { AccountForm, awsMethodLabel, claudeUseText, deleteText, endTime, kindLabel, newName, RoleRefused, ssoStatusText } from './ClaudeAccounts'
import { CodexKeyModal, signCodexOut } from './Codex'
import { IAlert, Spinner } from './icons'
import { providerName, useProviders } from './ProviderPicker'
import { patchSessionPrefs } from './SessionPrefs'
import { Needs, SettingBlock, SettingField, SettingFixed, SettingLink, SettingRow, SettingSwitch, SettingWay } from './SettingRow'
import { PlaceRows } from './SettingsTools'
import { codexLoginLabel, SignedInSaid, SignInRow, signInValue } from './SignInSteps'
import { rich } from './ui'

/** Its rows, once it is known what there is: none comes in between those one
 *  is looking at. Nothing here asks the agents' makers. */
export function AccountsTopic() {
  return desktop.value ? <OnThisComputer /> : <Accounts />
}

function Accounts() {
  const d = myClaude.value
  const [used, setUsed] = useState<ClaudeUsed | null>(null)
  const [failed, setFailed] = useState('')
  const load = () =>
    Promise.all([askMyClaude(), askClaudeUsed()])
      .then(([, u]) => {
        setUsed(u)
        setFailed('')
      })
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  // (Every change of my accounts reaches the pages as a new claudeMissing.)
  useEffect(() => void load(), [claudeMissing.value, varsSaved.value])
  if (d && used)
    return (
      <>
        <ClaudeRows d={d} used={used} load={load} />
        <WhichClaude d={d} used={used} load={load} />
        <CodexRows />
        <AntigravityRows />
        <OpenCodeRows />
        <UsageLimits />
      </>
    )
  if (!failed) return <Spinner />
  return (
    <p class="warn small" role="alert">
      <IAlert size={12} /> {failed}{' '}
      <button type="button" class="link-btn" onClick={load}>
        {t('Try again')}
      </button>
    </p>
  )
}

function UsageLimits() {
  return (
    <SettingBlock title={t('Usage limits')}>
      <SettingSwitch
        at="auto-continue"
        name={t('Continue automatically once the limit resets')}
        sub={t('When your plan’s usage limit stops one of your sessions and resets within hours, Collie then has its agent go on: up to 3 times in a row without a message from you. This uses your plan while you are away. In Home, and for a limit that is back only days later, such as the weekly one, choose it on the session.')}
        checked={!!sessionPrefs.value.autoContinue}
        onChange={(v) => patchSessionPrefs({ autoContinue: v }).catch(toastError)}
      />
    </SettingBlock>
  )
}

// ---- Claude Code

/** My accounts, a row each, and one to add another. */
function ClaudeRows({ d, used, load }: { d: ClaudeAccounts; used: ClaudeUsed; load: () => void }) {
  const [form, setForm] = useState<{ account?: ClaudeAccount; kind: Kind } | null>(null)
  // The row to add one is closed again once one is there.
  const [added, setAdded] = useState(0)
  const { done } = useSignIn('claude', '', true)
  useEffect(() => void (done && setAdded((n) => n + 1)), [done])
  const names = d.accounts.map((a) => a.name)
  return (
    <>
      <SettingBlock at="claude" title="Claude Code">
        {d.accounts.map((a) => (
          <Fragment key={a.id}>
            <ClaudeRow a={a} d={d} byDefault={used.default.from === 'account' && used.default.account === a.id} onEdit={() => setForm({ account: a, kind: a.kind })} onChanged={load} />
            <SignedInSaid what={a.sso ? 'aws' : 'claude'} of={a.id} />
          </Fragment>
        ))}
        <SignedInSaid what="claude" />
        <AddClaude key={added} names={names} onForm={(kind) => setForm({ kind })} />
      </SettingBlock>
      {form && (
        <AccountForm
          account={form.account}
          kind={form.kind}
          names={names}
          onClose={(saved) => {
            setForm(null)
            if (!saved) return
            if (!form.account) setAdded((n) => n + 1)
            load()
          }}
        />
      )}
    </>
  )
}

/** byDefault: that is what the agents get, and no key from elsewhere instead. */
function ClaudeRow({ a, d, byDefault, onEdit, onChanged }: { a: ClaudeAccount; d: ClaudeAccounts; byDefault: boolean; onEdit: () => void; onChanged: () => void }) {
  const { sso } = a
  const s = useSignIn(sso ? 'aws' : 'claude', a.id)
  const signedIn = sso?.status === 'signed-in'
  const ends = signedIn && sso.endsAt ? t('until about {time}', { time: endTime(sso.endsAt) }) : ''
  const value =
    signInValue(s) ||
    (sso && !signedIn ? (
      <Needs>{t('Sign-in needed')}</Needs>
    ) : sso?.roleError ? (
      <Needs>{t('Role refused')}</Needs>
    ) : ends && sso!.endsAt! - clock.value < 3600_000 ? (
      <Needs>{ends}</Needs>
    ) : (
      byDefault && t('Used by default')
    ))
  return (
    <SettingRow name={a.name} sub={[kindLabel(a.kind), a.values?.AWS_REGION, sso && awsMethodLabel(sso), ends].filter(Boolean).join(' · ')} value={value} open={!!s.begun}>
      {() => (
        <SignInRow what={sso ? 'aws' : 'claude'} of={a.id}>
          <ClaudeBody a={a} d={d} onEdit={onEdit} onChanged={onChanged} />
        </SignInRow>
      )}
    </SettingRow>
  )
}

function ClaudeBody({ a, d, onEdit, onChanged }: { a: ClaudeAccount; d: ClaudeAccounts; onEdit: () => void; onChanged: () => void }) {
  const { sso } = a
  const [busy, setBusy] = useState(false)
  const { begun } = useSignIn(sso ? 'aws' : 'claude', a.id)
  const signIn = () => {
    setBusy(true)
    beginSignIn(sso ? 'aws' : 'claude', a.id, { name: a.name })
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  const remove = async () => {
    if (!confirm(deleteText(d, a))) return
    try {
      await api('DELETE', `/api/me/claude/accounts/${a.id}`)
      if (begun) cancelSignIn(begun)
      toast(t('Deleted'))
    } catch (e) {
      toastError(e)
    }
    onChanged()
  }
  return (
    <>
      {sso && <p class={cls('small', sso.status === 'signed-in' ? 'dim' : 'warn')}>{ssoStatusText(sso)}</p>}
      {sso?.status === 'signed-in' && sso.roleError && <RoleRefused said detail={sso.roleError} session={sso.roleSession} sso={sso} />}
      <div class="row gap wrap">
        {(sso || a.kind === 'subscription') && (
          <button type="button" class={cls('btn small', sso && sso.status !== 'signed-in' && 'primary')} disabled={busy} onClick={signIn}>
            {busy && <Spinner size={12} />} {sso?.status === 'signed-out' ? t('Sign in with AWS') : t('Sign in again')}
          </button>
        )}
        <button type="button" class="btn small" aria-haspopup="dialog" onClick={onEdit}>
          {t('Edit')}
        </button>
        <button type="button" class="btn small danger" onClick={remove}>
          {t('Delete')}
        </button>
      </div>
    </>
  )
}

function AddClaude({ names, onForm }: { names: string[]; onForm: (kind: Kind) => void }) {
  const [busy, setBusy] = useState(false)
  const s = useSignIn('claude', '')
  const signIn = () => {
    setBusy(true)
    beginSignIn('claude', '', { name: newName('subscription', names) })
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  return (
    <SettingRow name={names.length ? t('Add another account') : t('Add a Claude account')} value={signInValue(s)} open={!!s.begun || !names.length}>
      {() => (
        <SignInRow what="claude">
          <SettingWay
            primary={!names.length}
            busy={busy}
            disabled={busy}
            label={t('Sign in with Claude')}
            hint={t('With a paid plan: Pro, Max, Ultra, Team or Enterprise (on older Enterprise plans, a seat that includes Claude Code). Not with the free one.')}
            onClick={signIn}
          />
          <SettingWay label={t('Use an API key')} hint={t('Pay-as-you-go with an Anthropic API key (or any compatible endpoint).')} onClick={() => onForm('apikey')} />
          <SettingWay label={t('Use Amazon Bedrock')} hint={t('Runs Claude Code on Amazon Bedrock with your AWS credentials. Billing goes to your AWS account.')} onClick={() => onForm('bedrock')} />
          <SettingWay label={t('Use other variables')} hint={t('Any KEY=VALUE lines, e.g. for Vertex AI or a gateway.')} onClick={() => onForm('custom')} />
          <SettingWay label={t('Paste a token')} hint={rich(t('For a paid plan, signed in on another computer: what {cmd} prints there.'), { cmd: <code>claude setup-token</code> })} onClick={() => onForm('subscription')} />
        </SignInRow>
      )}
    </SettingRow>
  )
}

const same = (a: ClaudeUse, b: ClaudeUse) => a.from === b.from && a.account === b.account && !!a.lost === !!b.lost

/** Which of them is used where: what the agents get there, also when that
 *  is a key from elsewhere. */
function WhichClaude({ d, used, load }: { d: ClaudeAccounts; used: ClaudeUsed; load: () => void }) {
  const setDefault = async (id: string) => {
    try {
      await api('PUT', '/api/me/claude/default', { id })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
    load()
  }
  const byDefault = claudeUseText(used.default, d.accounts)
  const defaultFor = (
    <>
      {t('For projects without an account of their own, and Home.')}
      {byDefault.why && (
        <>
          <br />
          {t('Now: {what}', { what: byDefault.why })}
        </>
      )}
    </>
  )
  return (
    <SettingBlock title={t('Which Claude account is used')} lead={t('A project without a choice of its own uses the default one, in a paddock the one chosen for that. A key in your variables or secrets may be used instead: the row says so then.')}>
      {d.accounts.length > 0 ? (
        <SettingField at="claude-default" name={t('By default')} sub={defaultFor}>
          <select class="select" value={d.default} onChange={(e) => setDefault((e.target as HTMLSelectElement).value)}>
            {d.accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
        </SettingField>
      ) : (
        <SettingFixed at="claude-default" name={t('By default')} sub={defaultFor} value={byDefault.value} />
      )}
      {paddocks.value.map((pd) => {
        const u = claudeUseText(used.paddocks[pd.id], d.accounts)
        return <SettingLink key={pd.id} name={pd.name} sub={u.why || (d.paddocks[pd.id] ? t('Chosen for the paddock’s projects, and your Home there') : t('The paddock’s projects, and your Home there: as by default'))} value={u.value} href={`#/settings/paddocks/${pd.id}?at=claude`} />
      })}
      <PlaceRows
        kind="project"
        places={projects.value.filter((p) => !p.home && !p.elsewhere)}
        mine={() => d.accounts.length > 0}
        own={(p) => !!d.projects[p.id] || (!!used.projects[p.id] && !same(used.projects[p.id], (p.paddock && used.paddocks[p.paddock]) || used.default))}
        value={(p) => claudeUseText(used.projects[p.id], d.accounts).value}
        why={(p) => claudeUseText(used.projects[p.id], d.accounts).why}
        href={(p) => `#/p/${p.id}/settings?at=claude`}
        chip={t('This project only')}
      />
    </SettingBlock>
  )
}

// ---- Codex, Antigravity and OpenCode: one sign-in of each, and another one for each paddock

/** Whom those rows are for. */
const outside = () => (paddocks.value.length ? t('For your projects outside paddocks, and your Home') : t('For all of your projects, and your Home'))

/** The same for each paddock, which is changed on its page. */
function PaddockRows({ at, what, value }: { at: 'codex' | 'antigravity' | 'opencode'; what?: What; value: (pd: string) => ComponentChildren }) {
  return (
    <>
      {paddocks.value.map((pd) => (
        <PaddockRow key={pd.id} pd={pd} at={at} what={what} value={value(pd.id)} />
      ))}
    </>
  )
}
function PaddockRow({ pd, at, what, value }: { pd: Paddock; at: string; what?: What; value: ComponentChildren }) {
  const s = useSignIn(what || 'codex', pd.id)
  return <SettingLink name={pd.name} sub={t('The paddock’s projects, and your Home there')} value={(what && signInValue(s)) || value} href={`#/settings/paddocks/${pd.id}?at=${at}`} />
}

/** In an open row, one way more: in a terminal. */
const InTerminal = ({ title, children }: { title: string; children: ComponentChildren }) => (
  <details class="small">
    <summary class="dim">{title}</summary>
    <p class="dim">{children}</p>
  </details>
)

function codexText(pd?: string): ComponentChildren {
  const st = codexStatusIn(pd)
  if (!st) return undefined
  if (st.login) return st.login.refused ? <Needs>{t('Sign-in needed')}</Needs> : codexLoginLabel(st.login)
  return t('not signed in')
}

function CodexRows() {
  return (
    <SettingBlock title="Codex">
      <CodexRow name={codexStatusIn() ? t('Your sign-in') : t('The server’s own sign-in')} />
      <PaddockRows at="codex" what="codex" value={codexText} />
    </SettingBlock>
  )
}

/** My Codex sign-in outside paddocks, or for one of them. */
function CodexRow({ pd = '', name }: { pd?: string; name: string }) {
  const s = useSignIn('codex', pd)
  const [key, setKey] = useState(false)
  if (!codexStatusIn(pd)) return <SettingFixed at="codex" name={name} sub={rich(t('Codex runs on this server with the server user’s own login: run {cmd} there.'), { cmd: <code>codex login --device-auth</code> })} value="" />
  return (
    <>
      <SettingRow at="codex" name={name} sub={pd ? undefined : outside()} value={signInValue(s) || codexText(pd)} open={!!s.begun}>
        {() => (
          <SignInRow what="codex" of={pd}>
            <CodexBody pd={pd} onKey={() => setKey(true)} />
          </SignInRow>
        )}
      </SettingRow>
      <SignedInSaid what="codex" of={pd} />
      {key && <CodexKeyModal paddock={pd} onClose={() => setKey(false)} />}
    </>
  )
}

/** Begins a sign-in, for its button. */
function useBegin(what: 'codex' | 'antigravity', pd: string) {
  const [busy, setBusy] = useState(false)
  const begin = () => {
    setBusy(true)
    beginSignIn(what, pd)
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  return { busy, begin }
}

function CodexBody({ pd, onKey }: { pd: string; onKey: () => void }) {
  const st = codexStatusIn(pd)
  const login = st?.login
  const { busy, begin } = useBegin('codex', pd)
  return (
    <>
      {login && (login.email || login.at > 0) && <p class="dim small">{[login.email, login.at > 0 && t('updated {ago}', { ago: ago(login.at) })].filter(Boolean).join(' · ')}</p>}
      {login?.refused && <p class="warn small">{t('OpenAI refused this sign-in to one of your agents: it may have ended or been signed out, or the key may be wrong. Sign in again.')}</p>}
      {!login && st?.elsewise && <p class="dim small">{t('Not signed in, but your environment or Codex config may give Codex a key of its own.')}</p>}
      <SettingWay
        primary={!login || login.refused}
        busy={busy}
        disabled={busy}
        label={login ? t('Sign in again with ChatGPT') : t('Sign in with ChatGPT')}
        hint={t('With a ChatGPT plan: Plus, Pro, Business…')}
        onClick={begin}
      />
      <SettingWay label={t('Use an API key')} hint={t('You pay OpenAI for what your agents use, instead of using a ChatGPT plan.')} onClick={onKey} />
      {login && (
        <div>
          <button type="button" class="btn small danger" onClick={() => signCodexOut(pd)}>
            {t('Sign out of Codex')}
          </button>
        </div>
      )}
      <InTerminal title={t('Sign in from a terminal instead')}>
        {rich(
          pd ? t('Open one of this paddock’s projects → Terminal, run {cmd} and follow the link. The login is kept for this paddock.') : t('Open any of your isolated projects → Terminal, run {cmd} and follow the link. The login is kept for all of your projects.'),
          { cmd: <code>codex login --device-auth</code> },
        )}
      </InTerminal>
    </>
  )
}

function antigravityText(pd?: string): ComponentChildren {
  const st = antigravityStatusIn(pd)
  if (!st) return undefined
  return st.login ? antigravityLoginLabel(st.login) : st.elsewise ? t('A variable’s key') : t('not signed in')
}

function AntigravityRows() {
  return (
    <SettingBlock title="Antigravity">
      <AntigravityRow name={antigravityStatusIn() ? t('Your sign-in') : t('The server’s own sign-in')} />
      <PaddockRows at="antigravity" what="antigravity" value={antigravityText} />
    </SettingBlock>
  )
}

function AntigravityRow({ pd = '', name }: { pd?: string; name: string }) {
  const s = useSignIn('antigravity', pd)
  const [key, setKey] = useState(false)
  if (!antigravityStatusIn(pd)) return <SettingFixed at="antigravity" name={name} sub={rich(t('Antigravity runs on this server with the server user’s own sign-in: run {cmd} there.'), { cmd: <code>agy acp --login</code> })} value="" />
  return (
    <>
      <SettingRow at="antigravity" name={name} sub={pd ? undefined : outside()} value={signInValue(s) || antigravityText(pd)} open={!!s.begun}>
        {() => (
          <SignInRow what="antigravity" of={pd}>
            <AntigravityBody pd={pd} onKey={() => setKey(true)} />
          </SignInRow>
        )}
      </SettingRow>
      <SignedInSaid what="antigravity" of={pd} />
      {key && <AntigravityKeyModal paddock={pd} onClose={() => setKey(false)} />}
    </>
  )
}

function AntigravityBody({ pd, onKey }: { pd: string; onKey: () => void }) {
  const st = antigravityStatusIn(pd)
  const login = st?.login
  const { busy, begin } = useBegin('antigravity', pd)
  return (
    <>
      {!!login?.at && <p class="dim small">{t('updated {ago}', { ago: ago(login.at) })}</p>}
      {!login && st?.elsewise && <p class="dim small">{rich(t('Not signed in, but your environment gives Gemini an API key ({var}): your Antigravity agents use that.'), { var: <code>GEMINI_API_KEY</code> })}</p>}
      <SettingWay
        primary={!login}
        busy={busy}
        disabled={busy}
        label={login ? t('Sign in again with Google') : t('Sign in with Google')}
        hint={t('With your Google account')}
        onClick={begin}
      />
      <SettingWay label={t('Use an API key')} hint={t('You pay Google for what your agents use, through the Gemini API key’s project.')} onClick={onKey} />
      {login && (
        <div>
          <button type="button" class="btn small danger" onClick={() => signAntigravityOut(pd)}>
            {t('Sign out of Antigravity')}
          </button>
        </div>
      )}
      <InTerminal title={t('Sign in from a terminal instead')}>
        {rich(
          pd
            ? t('Open one of this paddock’s projects → Terminal, run {cmd} and follow the link. While you have no sign-in for this paddock, Collie takes that one for it.')
            : t('Open any of your isolated projects → Terminal, run {cmd} and follow the link. While you have no sign-in here, Collie takes that one for all of your projects.'),
          { cmd: <code>agy acp --login</code> },
        )}
      </InTerminal>
    </>
  )
}

function providersText(st: OpenCodeStatus | null): ComponentChildren {
  if (!st) return undefined
  const n = new Set([...st.providers.map((p) => p.id), ...st.env]).size
  return !n ? t('no provider') : n === 1 ? t('1 provider') : t('{n} providers', { n })
}

const ServersOpenCode = ({ at, name }: { at?: string; name: string }) => (
  <SettingFixed at={at} name={name} sub={rich(t('OpenCode runs on this server with the server user’s own providers: run {cmd} there.'), { cmd: <code>opencode auth login</code> })} value="" />
)

function OpenCodeRows() {
  if (!openCodeStatusIn())
    return (
      <SettingBlock at="opencode" title="OpenCode">
        <ServersOpenCode name={t('The server’s own providers')} />
      </SettingBlock>
    )
  return (
    <SettingBlock at="opencode" title="OpenCode" lead={paddocks.value.length ? t('A key for each model provider you use, for your projects outside paddocks and your Home.') : t('A key for each model provider you use, for all of your projects and your Home.')}>
      <Providers />
      <PaddockRows at="opencode" value={(pd) => providersText(openCodeStatusIn(pd))} />
    </SettingBlock>
  )
}

/** A row for each of my OpenCode's providers, outside paddocks or for one
 *  of them, and one to add another. */
function Providers({ pd = '' }: { pd?: string }) {
  const st = openCodeStatusIn(pd)
  const providers = useProviders(!!st)
  // The provider to give a key ('': one to choose).
  const [adding, setAdding] = useState<string | null>(null)
  useOpenCodeNow(pd)
  if (!st) return null
  const has = st.providers.map((p) => p.id)
  const env = st.env.filter((id) => !has.includes(id))
  const none = !has.length && !env.length
  return (
    <>
      {st.providers.map((p) => {
        const name = providerName(p.id, providers)
        const needs = st.needs?.[p.id]
        const info = providers.find((x) => x.id === p.id)
        return (
          <SettingRow key={p.id} name={name} sub={providerHow(p.type)} value={!!needs?.length && <Needs>{t('Needs more')}</Needs>}>
            {() => (
              <>
                {/* (What it takes with the key, or in my environment.) */}
                <ProviderNeeds needs={needs} onGive={info?.fields?.length ? () => setAdding(p.id) : undefined} paddock={pd} />
                <div class="row gap wrap">
                  {p.type === 'api' && (
                    <button type="button" class="btn small" aria-haspopup="dialog" onClick={() => setAdding(p.id)}>
                      {t('Replace the key')}
                    </button>
                  )}
                  <button type="button" class="btn small danger" onClick={() => removeProvider(p.id, name, pd)}>
                    {t('Remove')}
                  </button>
                </div>
              </>
            )}
          </SettingRow>
        )
      })}
      {env.map((id) => (
        <SettingFixed key={id} name={providerName(id, providers)} sub={st.needs?.[id]?.length ? <ProviderNeeds needs={st.needs[id]} paddock={pd} /> : t('With the key in your variables')} value={t('A variable’s key')} />
      ))}
      <SettingRow key={none ? 'first' : 'more'} name={none ? t('Add a provider') : t('Add another provider')} value={none && t('no provider')} open={none}>
        {() => (
          <>
            <SettingWay primary={none} label={t('Add an API key')} hint={t('You pay the provider for what your agents use.')} onClick={() => setAdding('')} />
            <InTerminal title={t('Sign in to a provider from a terminal')}>
              {rich(
                pd
                  ? t('For providers you sign in to instead of giving a key (GitHub Copilot, a ChatGPT plan…): open one of this paddock’s projects → Terminal and run {cmd}.')
                  : t('For providers you sign in to instead of giving a key (GitHub Copilot, a ChatGPT plan…): open any of your isolated projects → Terminal and run {cmd}.'),
                { cmd: <code>opencode auth login</code> },
              )}
            </InTerminal>
          </>
        )}
      </SettingRow>
      {adding !== null && <OpenCodeKeyModal paddock={pd} first={adding} has={has} onClose={() => setAdding(null)} />}
    </>
  )
}

/** On a paddock's page: my sign-ins for it, which are used nowhere else. */
export function PaddockSignInRows({ pd }: { pd: string }) {
  const opencode = openCodeStatusIn(pd)
  const n = opencode?.providers.length || 0
  return (
    <>
      <CodexRow pd={pd} name="Codex" />
      <AntigravityRow pd={pd} name="Antigravity" />
      {opencode ? (
        <SettingRow at="opencode" name="OpenCode" value={opencode.providers.some((p) => opencode.needs?.[p.id]?.length) ? <Needs>{t('Needs more')}</Needs> : providersText(opencode)}>
          {() => (
            <>
              <p class="dim small">{n ? t('Used in this paddock only.') : t('A key for each model provider you use, for this paddock only.')}</p>
              <div class="sb-rows">
                <Providers pd={pd} />
              </div>
            </>
          )}
        </SettingRow>
      ) : (
        <ServersOpenCode at="opencode" name="OpenCode" />
      )}
    </>
  )
}

// ---- the desktop app

/** There the agents use their own sign-ins on the computer (on Windows, in
 *  the WSL distribution Collie runs in), as in a terminal: what to run. */
function OnThisComputer() {
  return (
    <>
      <SettingBlock
        at="desktop-sign-ins"
        title={t('Agents’ sign-ins')}
        lead={
          appOnWindows
            ? rich(t('In the desktop app, agents use their own sign-ins in the WSL distribution Collie runs in, as in a terminal there. To sign one in, open that distribution ({cmd} and its name, in PowerShell or Command Prompt) and run:'), { cmd: <code>wsl -d</code> })
            : t('In the desktop app, agents use their own sign-ins on this Mac, as in a terminal. To sign one in, run in Terminal:')
        }
      >
        <SettingFixed name="Claude Code" sub={t('It signs in when it starts: then leave it with /exit')} value={<code>claude</code>} />
        <SettingFixed name="Codex" value={<code>codex login</code>} />
        <SettingFixed name="Antigravity" value={<code>agy acp --login</code>} />
        <SettingFixed name="OpenCode" value={<code>opencode auth login</code>} />
      </SettingBlock>
      <p class="sb-lead">{t('If you installed an agent just now, choose Restart Collie in the menu of Collie’s icon, so that Collie finds it.')}</p>
      <UsageLimits />
    </>
  )
}
