import { Fragment } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { type LoginFields, type SSOFields, parseAWSConfig, parseAWSLoginConfig, regionPrefix } from '../awsConfig'
import { type Choices, accountIn, deleting } from '../claudeAccount'
import { t } from '../i18n'
import { claudeMissing, paddockById, paddocks, projectById, projects, toast, toastError } from '../store'
import type { Project } from '../types'
import { cls, copyText } from '../util'
import { ICheck, IPlus, ITrash, Spinner } from './icons'
import { Modal, Segmented, rich } from './ui'

export type Kind = 'subscription' | 'bedrock' | 'apikey' | 'custom'

export type { LoginFields, SSOFields } from '../awsConfig'

/** A Bedrock account's AWS sign-in settings and sign-in (never a token). */
export interface SSOView extends SSOFields, Partial<LoginFields> {
  method?: 'sso' | 'login'
  status: 'signed-in' | 'signed-out' | 'ended'
  signedInAt?: number
  endedAt?: number
  /** When the sign-in is expected to end, from how long the previous one lasted (none on a first sign-in). */
  endsAt?: number
  /** Who signed in (console sign-ins): an IAM user's or role session's ARN. */
  identity?: string
  /** What AWS said when it last refused the role ("Code: message"), and the role session name Collie sent then. */
  roleError?: string
  roleSession?: string
}

export interface ClaudeAccount {
  id: string
  name: string
  kind: Kind
  values?: Record<string, string>
  secrets?: Record<string, boolean>
  raw?: string
  sso?: SSOView
}
export type ClaudeAccounts = Choices<ClaudeAccount>

export const loadClaudeAccounts = () => api<ClaudeAccounts>('GET', '/api/me/claude/accounts')

/** My accounts and where I chose them (null until they are there), loaded
 *  again when they change: every change reaches the pages as a new
 *  claudeMissing. */
function useClaudeAccounts() {
  const [data, setData] = useState<ClaudeAccounts | null>(null)
  const load = () =>
    loadClaudeAccounts()
      .then(setData)
      .catch(() => {})
  useEffect(() => {
    load()
  }, [claudeMissing.value])
  return { data, setData, load }
}

export const kindLabel = (k: Kind) =>
  k === 'subscription' ? t('Claude subscription') : k === 'bedrock' ? 'Amazon Bedrock' : k === 'apikey' ? t('Anthropic API key') : t('Custom')

interface Login {
  id: string
  state: 'starting' | 'link' | 'saving' | 'done' | 'error'
  url: string
  /** The link's host: only Anthropic's are ever offered. */
  host?: string
  error: string
}

/** Runs `claude setup-token` on the server: show the link, forward the code, save the token. */
function SignInModal({ accountId, name, onDone, onClose }: { accountId?: string; name?: string; onDone: () => void; onClose: () => void }) {
  const [login, setLogin] = useState<Login | null>(null)
  const [err, setErr] = useState('')
  const [code, setCode] = useState('')
  const [sending, setSending] = useState(false)
  const idRef = useRef('')
  const doneRef = useRef(false)

  useEffect(() => {
    let alive = true
    let timer: number | undefined
    const poll = async () => {
      if (!alive || !idRef.current) return
      try {
        const l = await api<Login>('GET', `/api/me/claude/login/${idRef.current}`)
        if (!alive) return
        setLogin(l)
        if (l.state === 'done') {
          doneRef.current = true
          toast(t('Signed in — used by your agents from their next start'))
          onDone()
          return
        }
        if (l.state === 'error') return
      } catch (e) {
        if (alive) setErr(String((e as Error).message || e))
        return
      }
      timer = window.setTimeout(poll, 1200)
    }
    // Without an account: a new one, even when another plan is signed in already.
    api<Login>('POST', '/api/me/claude/login', { id: accountId || '', name: name || '', new: !accountId })
      .then((l) => {
        if (!alive) {
          api('DELETE', `/api/me/claude/login/${l.id}`).catch(() => {})
          return
        }
        idRef.current = l.id
        setLogin(l)
        poll()
      })
      .catch((e) => alive && setErr(String(e.message || e)))
    return () => {
      alive = false
      clearTimeout(timer)
      if (idRef.current && !doneRef.current) api('DELETE', `/api/me/claude/login/${idRef.current}`).catch(() => {})
    }
  }, [])

  const send = async () => {
    if (!code.trim() || !login) return
    setSending(true)
    try {
      await api('POST', `/api/me/claude/login/${login.id}/code`, { code })
      setCode('')
    } catch (e) {
      toastError(e)
    } finally {
      setSending(false)
    }
  }

  const failed = err || (login?.state === 'error' ? login.error : '')
  return (
    <Modal title={t('Sign in with Claude')} onClose={onClose}>
      {failed && <div class="error-box">{failed}</div>}
      {!failed && (!login || login.state === 'starting') && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Starting the sign-in…')}
        </p>
      )}
      {!failed && login && (login.state === 'link' || login.state === 'saving') && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open the link and sign in with your Claude account.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open sign-in page')}
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          {login.host && <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">{login.host}</b> })}</p>}
          <p>
            <b>2.</b> {t('Paste the code it shows here.')}
          </p>
          <div class="row gap">
            <input
              class="input mono grow"
              value={code}
              autofocus
              placeholder={t('Code')}
              disabled={login.state === 'saving'}
              onInput={(e) => setCode((e.target as HTMLInputElement).value)}
              onKeyDown={(e) => e.key === 'Enter' && send()}
            />
            <button class="btn primary" disabled={!code.trim() || sending || login.state === 'saving'} onClick={send}>
              {(sending || login.state === 'saving') && <Spinner size={12} />} {t('Continue')}
            </button>
          </div>
        </div>
      )}
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
      </div>
    </Modal>
  )
}

interface AWSLogin {
  id: string
  /** link: allow on AWS's page (IAM Identity Center); code: paste the code AWS's sign-in page shows (console credentials). */
  state: 'link' | 'code' | 'done' | 'error'
  /** AWS's verification page with the code filled in, or its sign-in page. */
  url: string
  host?: string
  userCode: string
  /**
   * Why it failed (or, when done, a warning; or, still at code, why the pasted text didn't do):
   * denied | expired | role | config | network | failed, and code | other | permission | refused.
   */
  reason: string
  /** role: what AWS said ("Code: message"), and the role session name Collie sent. */
  detail?: string
  sessionName?: string
}

/** The settings an AWS sign-in modal explains its failures with. */
type SignInSettings = Partial<SSOFields> & Partial<LoginFields> & { method?: 'sso' | 'login' }

const awsReasonText = (reason: string, sso?: SignInSettings) => {
  const login = sso?.method === 'login'
  switch (reason) {
    case 'denied':
      return t('The request was denied on the AWS page. Start again to retry.')
    case 'expired':
      return login ? t('The code expired or was used already. Start again.') : t('The code expired before the request was allowed. Start again.')
    case 'role':
      return login
        ? t('Signed in, but AWS refused role {role}.', { role: sso?.roleArn || '?' })
        : t('Signed in, but AWS refused role {role} in account {account}. Check the account ID and the role (permission set) name.', {
            role: sso?.roleName || '?',
            account: sso?.accountId || '?',
          })
    case 'config':
      return t('AWS did not accept the start URL or the SSO region. The SSO region is the one your access portal is in.')
    case 'code':
      return t('That isn’t the code from AWS’s page. Copy all of it (it is long) and paste it again.')
    case 'other':
      return t('That code is from another sign-in. Paste the one from the page you opened here, or start again.')
    case 'permission':
      return t('AWS won’t let this identity sign in to developer tools. An administrator has to allow it (the SignInLocalDevelopmentAccess policy).')
    case 'refused':
      return t(
        'AWS turned the sign-in down. If you pasted a code from an earlier try, start again. If it keeps happening, AWS may no longer accept this sign-in from tools other than its own: use AWS SSO or a Bedrock API key meanwhile.',
      )
    case 'network':
      return login ? t('Collie could not reach AWS. Try again in a moment.') : t('Collie could not reach AWS IAM Identity Center. Try again in a moment.')
  }
  return t('The sign-in failed. Try again.')
}

/**
 * Why AWS refused the role: what it said, as it said it, and for an
 * AccessDenied with console credentials, what to check.
 */
function RoleRefused({ detail, session, sso, said }: { detail?: string; session?: string; sso?: SignInSettings; said?: boolean }) {
  const login = sso?.method === 'login'
  const denied = !detail || detail.startsWith('AccessDenied')
  return (
    <div class="col gap">
      <div class="warn small">{said ? t('AWS refused the role.') : awsReasonText('role', sso)}</div>
      {detail && <pre class="aws-said mono small">{detail}</pre>}
      {login && denied && (
        <div class="dim small">
          {/explicit deny/i.test(detail || '')
            ? t('An explicit deny is a policy that refuses it, such as one that requires MFA: Collie can’t send an MFA code when it assumes the role.')
            : t('Check the role’s trust policy: whom it trusts, the external ID, and conditions on the role session name (sts:RoleSessionName).')}
        </div>
      )}
      {login && session && (
        <div class="dim small">
          {rich(t('Collie sent the role session name {name}. You can set it under More role settings.'), { name: <b class="mono">{session}</b> })}
        </div>
      )}
    </div>
  )
}

/**
 * Signs a Bedrock account in to AWS. With IAM Identity Center, Collie runs the device authorization and the person allows it on
 * AWS's page; with console credentials, the person signs in on AWS's page and pastes back the code it shows.
 */
function AWSSignInModal({ accountId, sso, onDone, onClose }: { accountId: string; sso?: SignInSettings; onDone: () => void; onClose: () => void }) {
  const [login, setLogin] = useState<AWSLogin | null>(null)
  const [err, setErr] = useState('')
  const [code, setCode] = useState('')
  const [sending, setSending] = useState(false)
  const idRef = useRef('')
  const doneRef = useRef(false)
  const signedIn = () => {
    toast(t('Signed in to AWS — your agents get credentials for this role from now on'))
    onDone()
  }
  const finish = async () => {
    setSending(true)
    try {
      const l = await api<AWSLogin>('POST', `/api/me/claude/aws-login/${login!.id}/code`, { code })
      setLogin(l)
      if (l.state === 'done') {
        doneRef.current = true
        if (!l.reason) signedIn()
      }
    } catch (e) {
      setErr(String((e as Error).message || e))
    } finally {
      setSending(false)
    }
  }

  useEffect(() => {
    let alive = true
    let timer: number | undefined
    const settle = (l: AWSLogin) => {
      if (l.state !== 'done') return false
      doneRef.current = true
      if (!l.reason) signedIn()
      return true
    }
    const poll = async () => {
      if (!alive || !idRef.current) return
      try {
        const l = await api<AWSLogin>('GET', `/api/me/claude/aws-login/${idRef.current}`)
        if (!alive) return
        setLogin(l)
        if (settle(l) || l.state === 'error') return
      } catch (e) {
        if (alive) setErr(String((e as Error).message || e))
        return
      }
      timer = window.setTimeout(poll, 2000)
    }
    api<AWSLogin>('POST', `/api/me/claude/accounts/${accountId}/aws-login`)
      .then((l) => {
        if (!alive) {
          if (l.state === 'link' || l.state === 'code') api('DELETE', `/api/me/claude/aws-login/${l.id}`).catch(() => {})
          return
        }
        setLogin(l)
        if (l.state === 'code') idRef.current = l.id // nothing to wait for: the person pastes the code
        if (l.state !== 'link') return
        idRef.current = l.id
        timer = window.setTimeout(poll, 2000)
      })
      .catch((e) => alive && setErr(String(e.message || e)))
    return () => {
      alive = false
      clearTimeout(timer)
      if (idRef.current && !doneRef.current) api('DELETE', `/api/me/claude/aws-login/${idRef.current}`).catch(() => {})
    }
  }, [])

  const failed = err || (login?.state === 'error' ? awsReasonText(login.reason, sso) : '')
  return (
    <Modal title={t('Sign in with AWS')} onClose={login?.state === 'done' ? onDone : onClose}>
      {failed && <div class="error-box">{failed}</div>}
      {!failed && !login && (
        <p class="dim row gap">
          <Spinner size={14} /> {t('Starting the sign-in…')}
        </p>
      )}
      {!failed && login?.state === 'link' && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open the AWS sign-in page and sign in as usual.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open AWS sign-in page')}
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          {login.host && <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">{login.host}</b> })}</p>}
          <p>
            <b>2.</b> {t('Check that the page shows this code, then allow access.')}
          </p>
          <div class="aws-code mono">{login.userCode}</div>
          <p class="dim small row gap">
            <Spinner size={12} /> {t('Waiting for you to allow access…')}
          </p>
        </div>
      )}
      {!failed && login?.state === 'code' && (
        <div class="col gap">
          <p>
            <b>1.</b> {t('Open the AWS sign-in page and sign in as usual.')}
          </p>
          <div class="row gap wrap">
            <a class="btn primary" href={login.url} target="_blank" rel="noopener noreferrer">
              {t('Open AWS sign-in page')}
            </a>
            <button class="btn" onClick={() => copyText(login.url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy link')}
            </button>
          </div>
          {login.host && <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">{login.host}</b> })}</p>}
          <p>
            <b>2.</b> {t('AWS then shows a code. Copy all of it and paste it here.')}
          </p>
          <textarea
            class="input mono env-edit"
            rows={4}
            spellcheck={false}
            autocomplete="off"
            value={code}
            aria-label={t('Code from AWS')}
            placeholder={t('Code from AWS')}
            onInput={(e) => setCode((e.target as HTMLTextAreaElement).value)}
          />
          {login.reason && <div class="warn small">{awsReasonText(login.reason, sso)}</div>}
        </div>
      )}
      {!failed && login?.state === 'done' && login.reason === 'role' && <RoleRefused detail={login.detail} session={login.sessionName} sso={sso} />}
      {!failed && login?.state === 'done' && login.reason && login.reason !== 'role' && <div class="warn small">{awsReasonText(login.reason, sso)}</div>}
      <div class="modal-actions">
        {login?.state === 'done' ? (
          <button class="btn primary" onClick={onDone}>
            {t('Close')}
          </button>
        ) : (
          <button class="btn" onClick={onClose}>
            {t('Cancel')}
          </button>
        )}
        {!failed && login?.state === 'code' && (
          <button class="btn primary" disabled={sending || !code.trim()} onClick={finish}>
            {sending && <Spinner size={12} />} {t('Finish sign-in')}
          </button>
        )}
      </div>
    </Modal>
  )
}

const BEDROCK_AUTH = ['bearer', 'keys', 'sso', 'login'] as const
const KEY_VARS = ['AWS_BEARER_TOKEN_BEDROCK', 'AWS_ACCESS_KEY_ID', 'AWS_SECRET_ACCESS_KEY', 'AWS_SESSION_TOKEN']
const ssoReady = (f: SSOFields) => !!(f.startUrl.trim() && f.region.trim() && f.accountId.trim() && f.roleName.trim())
const loginReady = (f: LoginFields) => !!(f.signInRegion.trim() && f.roleArn.trim())

/** What Claude Code's model aliases (opus, sonnet, haiku, fable) resolve to; sessions pick models by alias. */
const ALIAS_VARS = ['ANTHROPIC_DEFAULT_OPUS_MODEL', 'ANTHROPIC_DEFAULT_SONNET_MODEL', 'ANTHROPIC_DEFAULT_HAIKU_MODEL', 'ANTHROPIC_DEFAULT_FABLE_MODEL'] as const
/** Examples for them: current Bedrock inference profile IDs (global. exists for each). */
const ALIAS_EXAMPLES = ['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5', 'claude-fable-5-2']
/** The cross-region inference profile prefixes Claude Code takes in ANTHROPIC_BEDROCK_REGION_PREFIX. */
const PROFILE_PREFIXES = ['global', 'us', 'eu', 'apac', 'jp', 'au']

/** A time a sign-in ends: the hour, with the day when it isn't today. */
const endTime = (ms: number) => {
  const d = new Date(ms)
  const today = d.toDateString() === new Date().toDateString()
  return d.toLocaleString(undefined, today ? { hour: '2-digit', minute: '2-digit' } : { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

/** A Bedrock account's AWS sign-in, in a few words. */
const ssoStatusText = (s: SSOView) =>
  s.status === 'signed-in'
    ? [
        s.identity ? t('Signed in to AWS as {who}.', { who: s.identity }) : s.endsAt ? t('Signed in to AWS.') : t('Signed in to AWS'),
        s.endsAt ? t('Expected to end around {time}.', { time: endTime(s.endsAt) }) : '',
      ]
        .filter(Boolean)
        .join(' ')
    : s.status === 'ended'
      ? t('AWS sign-in ended — sign in again')
      : t('Not signed in to AWS yet')

/** The user name in an IAM user's ARN: the role session name Collie sends when none is set (as the server's iamUserName). */
const iamUserName = (arn?: string) => {
  const m = /^arn:[^:]+:iam::\d*:user\/(?:.*\/)?([A-Za-z0-9_+=,.@-]{2,64})$/.exec(arn || '')
  return m ? m[1] : ''
}

/** How a Bedrock account signs in, for the list. */
const awsMethodLabel = (s: SSOView) => (s.method === 'login' ? 'aws login' : 'AWS SSO')

function Field({ label, children, hint }: { label: string; children: any; hint?: any }) {
  return (
    <label class="field">
      <span class="field-l">{label}</span>
      {children}
      {hint && <span class="field-h">{hint}</span>}
    </label>
  )
}

/** base, or “base 2”, “base 3”… when another account has that name. */
const freeName = (base: string, names: string[]) => {
  const taken = new Set(names.map((n) => n.toLowerCase()))
  let n = base
  for (let i = 2; taken.has(n.toLowerCase()); i++) n = `${base} ${i}`
  return n
}

/** Add or edit an account. names: the user's accounts' names. */
function AccountForm({ account, names, onSaved, onClose }: { account?: ClaudeAccount; names: string[]; onSaved: () => void; onClose: () => void }) {
  const editing = !!account
  // Set once the account exists (an AWS sign-in saves a new one first).
  const [savedId, setSavedId] = useState(account?.id || '')
  const [kind, setKind] = useState<Kind>(account?.kind || 'subscription')
  const [name, setName] = useState(account?.name || '')
  const [vals, setVals] = useState<Record<string, string>>({ ...(account?.values || {}) })
  const [auth, setAuth] = useState<(typeof BEDROCK_AUTH)[number]>(
    account?.sso
      ? account.sso.method === 'login'
        ? 'login'
        : 'sso'
      : account?.secrets?.AWS_SECRET_ACCESS_KEY || account?.values?.AWS_ACCESS_KEY_ID
        ? 'keys'
        : 'bearer',
  )
  const [sso, setSSO] = useState<SSOFields>({
    startUrl: account?.sso?.startUrl || '',
    region: account?.sso?.region || '',
    accountId: account?.sso?.accountId || '',
    roleName: account?.sso?.roleName || '',
  })
  const [lg, setLg] = useState<LoginFields>({
    signInRegion: account?.sso?.signInRegion || 'us-east-1',
    roleArn: account?.sso?.roleArn || '',
    externalId: account?.sso?.externalId || '',
    sessionName: account?.sso?.sessionName || '',
  })
  const [mfa, setMfa] = useState(false)
  const [awsSignIn, setAwsSignIn] = useState('')
  const [pasted, setPasted] = useState('')
  const [raw, setRaw] = useState(account?.raw || '')
  const [busy, setBusy] = useState(false)
  const [signIn, setSignIn] = useState(false)
  const [manual, setManual] = useState(false)
  const set = (k: string, v: string) => setVals((x) => ({ ...x, [k]: v }))
  const input = (k: string, ph?: string, secret?: boolean) => (
    <input
      class="input mono"
      type={(secret ? 'password' : 'text') as 'text'}
      value={vals[k] || ''}
      autocomplete="off"
      spellcheck={false}
      placeholder={secret && account?.secrets?.[k] ? t('(saved — leave empty to keep)') : ph}
      onInput={(e) => set(k, (e.target as HTMLInputElement).value)}
    />
  )
  const baseName = kind === 'bedrock' ? 'Bedrock' : kind === 'apikey' ? 'API key' : kind === 'custom' ? 'Custom' : 'Claude subscription'
  const defaultName = editing ? baseName : freeName(baseName, names)
  const token = (vals.CLAUDE_CODE_OAUTH_TOKEN || '').trim()
  // An existing subscription account saves a new name on its own, keeping its token.
  const renamed = editing && (name.trim() || defaultName) !== account?.name
  // Where Claude Code calls Bedrock, and the inference profile prefix it then uses.
  const bedrockRegion = (vals.AWS_REGION || '').trim() || (auth === 'login' ? lg.signInRegion.trim() : '') || 'us-east-1'
  const profilePrefix = vals.ANTHROPIC_BEDROCK_REGION_PREFIX || regionPrefix(bedrockRegion)

  const fillFromConfig = (text: string) => {
    setPasted(text)
    if (auth === 'login') {
      const c = parseAWSLoginConfig(text)
      setLg((x) => ({
        signInRegion: c.signInRegion || x.signInRegion,
        roleArn: c.roleArn || x.roleArn,
        externalId: c.externalId || x.externalId,
        sessionName: c.sessionName || x.sessionName,
      }))
      setMfa(!!c.mfa)
      if (c.awsRegion) set('AWS_REGION', c.awsRegion)
      return
    }
    const c = parseAWSConfig(text)
    setSSO((x) => ({
      startUrl: c.startUrl || x.startUrl,
      region: c.region || x.region,
      accountId: c.accountId || x.accountId,
      roleName: c.roleName || x.roleName,
    }))
    if (c.awsRegion) set('AWS_REGION', c.awsRegion)
  }

  /** Saves the account; then: close the form, or sign in with AWS. */
  const save = async (extra?: { token?: string; awsSignIn?: boolean }) => {
    setBusy(true)
    try {
      const nm = name.trim() || defaultName
      if (kind === 'subscription') {
        await api('POST', '/api/me/claude/token', { token: extra?.token || '', id: account?.id || '', name: nm, new: !account })
        if (!extra?.token) {
          toast(t('Saved — applies right away'))
          onSaved()
          return
        }
      } else {
        const values: Record<string, string> = { ...vals }
        const clear: string[] = []
        if (kind === 'bedrock') {
          const drop = auth === 'bearer' ? KEY_VARS.slice(1) : auth === 'keys' ? KEY_VARS.slice(0, 1) : KEY_VARS
          drop.forEach((k) => {
            delete values[k]
            clear.push(k)
          })
        }
        if (kind === 'bedrock' && auth === 'login' && !values.AWS_REGION?.trim()) values.AWS_REGION = lg.signInRegion.trim()
        const signIn = kind !== 'bedrock' ? undefined : auth === 'sso' ? { ...sso, method: 'sso' } : auth === 'login' ? { ...lg, method: 'login' } : undefined
        const body = { name: nm, kind, values, clear, raw, sso: signIn }
        const r = savedId
          ? await api<{ id: string }>('PUT', `/api/me/claude/accounts/${savedId}`, body)
          : await api<{ id: string }>('POST', '/api/me/claude/accounts', body)
        setSavedId(r.id)
        if (extra?.awsSignIn) {
          setAwsSignIn(r.id)
          return
        }
      }
      toast(t('Saved — used by your agents from their next start'))
      onSaved()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  if (signIn)
    return <SignInModal accountId={account?.id} name={name.trim() || defaultName} onDone={onSaved} onClose={() => setSignIn(false)} />
  if (awsSignIn)
    return (
      <AWSSignInModal
        accountId={awsSignIn}
        sso={auth === 'login' ? { ...lg, method: 'login' } : { ...sso, method: 'sso' }}
        onDone={onSaved}
        onClose={() => setAwsSignIn('')}
      />
    )

  return (
    <Modal title={editing ? t('Edit account') : t('Add a Claude account')} onClose={onClose}>
      <div class="col gap">
        {!editing && (
          <Segmented
            value={kind}
            onChange={setKind}
            options={[
              { value: 'subscription', label: t('Subscription') },
              { value: 'bedrock', label: 'Bedrock' },
              { value: 'apikey', label: t('API key') },
              { value: 'custom', label: t('Custom') },
            ]}
          />
        )}
        <Field label={t('Name')} hint={t('Shown when you pick an account for a project, e.g. “Personal” or “Work Bedrock”.')}>
          <input class="input" value={name} placeholder={defaultName} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
        </Field>

        {kind === 'subscription' && (
          <>
            <p class="dim small">{t('Uses a paid Claude plan: Pro, Max, Ultra, Team or Enterprise (on older Enterprise plans, a seat that includes Claude Code). The free plan can’t be used; without a paid plan, use an API key or Bedrock from your company. Collie runs the sign-in for you — no terminal needed.')}</p>
            <div class="row gap wrap">
              <button class={cls('btn', !editing && 'primary')} disabled={busy} onClick={() => setSignIn(true)}>
                {editing ? t('Sign in again') : t('Sign in with Claude')}
              </button>
              <button class="btn" onClick={() => setManual(!manual)}>
                {t('Paste a token instead')}
              </button>
            </div>
            {manual && (
              <div class="col gap">
                <p class="dim small">{rich(t('Run {cmd} anywhere you are signed in to Claude and paste the token.'), { cmd: <code>claude setup-token</code> })}</p>
                <div class="row gap">
                  <input class="input mono grow" type="password" placeholder="sk-ant-oat01-…" value={vals.CLAUDE_CODE_OAUTH_TOKEN || ''} onInput={(e) => set('CLAUDE_CODE_OAUTH_TOKEN', (e.target as HTMLInputElement).value)} />
                  {/* Editing: the form's Save takes the token with the name. */}
                  {!editing && (
                    <button class="btn" disabled={busy || !token} onClick={() => save({ token })}>
                      {t('Save')}
                    </button>
                  )}
                </div>
              </div>
            )}
          </>
        )}

        {kind === 'bedrock' && (
          <>
            <p class="dim small">{t('Runs Claude Code on Amazon Bedrock with your AWS credentials. Billing goes to your AWS account.')}</p>
            <Field
              label={t('AWS region')}
              hint={
                auth === 'login'
                  ? t('Where Claude Code calls Bedrock (the profile’s region). Empty: the sign-in region.')
                  : auth === 'sso'
                    ? t('Where Claude Code calls Bedrock (the profile’s region).')
                    : undefined
              }
            >
              {input('AWS_REGION', auth === 'login' ? lg.signInRegion.trim() || 'us-east-1' : 'us-east-1')}
            </Field>
            <Field
              label={t('Inference profile')}
              hint={
                <span>
                  {rich(t('Which cross-region inference profiles Claude Code calls its models through: Opus becomes {example}. The role or key must allow them. Models pinned under Models are used as written.'), {
                    example: <span class="mono">{profilePrefix}.anthropic.claude-opus-5-5</span>,
                  })}
                </span>
              }
            >
              <select class="select" value={vals.ANTHROPIC_BEDROCK_REGION_PREFIX || ''} onChange={(e) => set('ANTHROPIC_BEDROCK_REGION_PREFIX', (e.target as HTMLSelectElement).value)}>
                <option value="">{t('Default: {prefix}. (from {region})', { prefix: regionPrefix(bedrockRegion), region: bedrockRegion })}</option>
                {PROFILE_PREFIXES.map((p) => (
                  <option key={p} value={p}>
                    {p}.
                  </option>
                ))}
              </select>
            </Field>
            {profilePrefix === 'apac' && <p class="warn small">{t('Current Claude models have no apac. inference profiles. In Asia Pacific, choose jp, au or global.')}</p>}
            <Segmented
              value={auth}
              onChange={setAuth}
              options={[
                { value: 'bearer', label: t('Bedrock API key') },
                { value: 'keys', label: t('Access keys') },
                { value: 'sso', label: 'AWS SSO' },
                { value: 'login', label: 'aws login' },
              ]}
            />
            {auth === 'login' ? (
              <>
                <p class="dim small">
                  {t('Sign in with your AWS console credentials, as with aws login, then use a role. Collie keeps the sign-in on the server and uses it only to assume the role below; agents only get the role’s short-lived credentials.')}
                </p>
                {account?.sso?.method === 'login' && <p class={cls('small', account.sso.status === 'signed-in' ? 'ok' : 'warn')}>{ssoStatusText(account.sso)}</p>}
                {account?.sso?.method === 'login' && account.sso.roleError && <RoleRefused said detail={account.sso.roleError} session={account.sso.roleSession} sso={account.sso} />}
                <details>
                  <summary class="dim small">{t('Fill in from ~/.aws/config')}</summary>
                  <textarea
                    class="input mono env-edit"
                    rows={6}
                    spellcheck={false}
                    value={pasted}
                    placeholder={'[profile me]\nlogin_session = arn:aws:iam::123456789012:user/me\nregion = us-east-1\n\n[profile bedrock]\nrole_arn = arn:aws:iam::123456789012:role/BedrockUser\nsource_profile = me\nregion = us-east-1'}
                    onInput={(e) => fillFromConfig((e.target as HTMLTextAreaElement).value)}
                  />
                </details>
                {mfa && (
                  <p class="warn small">
                    {t('This profile asks for an MFA code (mfa_serial). Collie can’t assume roles that require MFA: if the role’s trust policy requires it, use AWS SSO or a Bedrock API key.')}
                  </p>
                )}
                <Field label={t('Role ARN')} hint={t('The role your agents use (role_arn). Its trust policy must let the identity you sign in as assume it.')}>
                  <input
                    class="input mono"
                    value={lg.roleArn}
                    autocomplete="off"
                    spellcheck={false}
                    placeholder="arn:aws:iam::123456789012:role/BedrockUser"
                    onInput={(e) => setLg({ ...lg, roleArn: (e.target as HTMLInputElement).value })}
                  />
                </Field>
                <Field label={t('Sign-in region')} hint={t('The region you sign in to: the region of the profile you run aws login with.')}>
                  <input class="input mono" value={lg.signInRegion} autocomplete="off" spellcheck={false} placeholder="us-east-1" onInput={(e) => setLg({ ...lg, signInRegion: (e.target as HTMLInputElement).value })} />
                </Field>
                <details open={!!(lg.externalId || lg.sessionName || account?.sso?.roleError)}>
                  <summary class="dim small">{t('More role settings (optional)')}</summary>
                  <div class="col gap">
                    <Field label={t('External ID')} hint={t('Only if the role’s trust policy asks for one (external_id).')}>
                      <input class="input mono" value={lg.externalId} autocomplete="off" spellcheck={false} onInput={(e) => setLg({ ...lg, externalId: (e.target as HTMLInputElement).value })} />
                    </Field>
                    <Field
                      label={t('Role session name')}
                      hint={t('CloudTrail shows it, and trust policies can require a value (sts:RoleSessionName). Leave empty for your IAM user name, or collie- and your login name if you sign in as a role (role_session_name).')}
                    >
                      <input
                        class="input mono"
                        value={lg.sessionName}
                        autocomplete="off"
                        spellcheck={false}
                        placeholder={iamUserName(account?.sso?.identity)}
                        onInput={(e) => setLg({ ...lg, sessionName: (e.target as HTMLInputElement).value })}
                      />
                    </Field>
                  </div>
                </details>
              </>
            ) : auth === 'sso' ? (
              <>
                <p class="dim small">
                  {t('Sign in with AWS IAM Identity Center, as with aws sso login. Collie keeps the sign-in on the server; agents only get short-lived credentials for the account and role below.')}
                </p>
                {account?.sso && account.sso.method !== 'login' && <p class={cls('small', account.sso.status === 'signed-in' ? 'ok' : 'warn')}>{ssoStatusText(account.sso)}</p>}
                {account?.sso && account.sso.method !== 'login' && account.sso.roleError && <RoleRefused said detail={account.sso.roleError} sso={account.sso} />}
                <details>
                  <summary class="dim small">{t('Fill in from ~/.aws/config')}</summary>
                  <textarea
                    class="input mono env-edit"
                    rows={6}
                    spellcheck={false}
                    value={pasted}
                    placeholder={'[profile bedrock]\nsso_session = my-sso\nsso_account_id = 123456789012\nsso_role_name = BedrockUser\nregion = us-east-1\n\n[sso-session my-sso]\nsso_start_url = https://…\nsso_region = us-east-1'}
                    onInput={(e) => fillFromConfig((e.target as HTMLTextAreaElement).value)}
                  />
                </details>
                <Field label={t('SSO start URL')} hint={t('Your AWS access portal (sso_start_url).')}>
                  <input
                    class="input mono"
                    type="url"
                    value={sso.startUrl}
                    autocomplete="off"
                    spellcheck={false}
                    placeholder="https://my-company.awsapps.com/start"
                    onInput={(e) => setSSO({ ...sso, startUrl: (e.target as HTMLInputElement).value })}
                  />
                </Field>
                <Field label={t('SSO region')} hint={t('Where your IAM Identity Center is (sso_region).')}>
                  <input class="input mono" value={sso.region} autocomplete="off" spellcheck={false} placeholder="us-east-1" onInput={(e) => setSSO({ ...sso, region: (e.target as HTMLInputElement).value })} />
                </Field>
                <Field label={t('AWS account ID')}>
                  <input
                    class="input mono"
                    inputMode="numeric"
                    value={sso.accountId}
                    autocomplete="off"
                    placeholder="123456789012"
                    onInput={(e) => setSSO({ ...sso, accountId: (e.target as HTMLInputElement).value })}
                  />
                </Field>
                <Field label={t('Role (permission set)')}>
                  <input class="input mono" value={sso.roleName} autocomplete="off" spellcheck={false} placeholder="BedrockUser" onInput={(e) => setSSO({ ...sso, roleName: (e.target as HTMLInputElement).value })} />
                </Field>
              </>
            ) : auth === 'bearer' ? (
              <Field label={t('Bedrock API key')}>{input('AWS_BEARER_TOKEN_BEDROCK', '', true)}</Field>
            ) : (
              <>
                <Field label="AWS_ACCESS_KEY_ID">{input('AWS_ACCESS_KEY_ID', 'AKIA…')}</Field>
                <Field label="AWS_SECRET_ACCESS_KEY">{input('AWS_SECRET_ACCESS_KEY', '', true)}</Field>
                <Field label="AWS_SESSION_TOKEN" hint={t('Only for temporary credentials.')}>
                  {input('AWS_SESSION_TOKEN', '', true)}
                </Field>
              </>
            )}
            <details open={[...ALIAS_VARS, 'ANTHROPIC_MODEL'].some((k) => vals[k])}>
              <summary class="dim small">{t('Models (optional)')}</summary>
              <div class="col gap">
                <p class="dim small">
                  {t('Sessions pick a model by name (Opus, Sonnet, Haiku, Fable). To run something else for a name, give a Bedrock inference profile ID or ARN. Empty: Claude Code’s own model, through the inference profile above.')}
                </p>
                {ALIAS_VARS.map((k, i) => (
                  <Field key={k} label={k}>
                    {input(k, 'global.anthropic.' + ALIAS_EXAMPLES[i])}
                  </Field>
                ))}
                <Field label="ANTHROPIC_MODEL" hint={t('Only for sessions whose model is Default. A Bedrock inference profile ID or ARN.')}>
                  {input('ANTHROPIC_MODEL', 'global.anthropic.claude-opus-5-5')}
                </Field>
              </div>
            </details>
          </>
        )}

        {kind === 'apikey' && (
          <>
            <p class="dim small">{t('Pay-as-you-go with an Anthropic API key (or any compatible endpoint).')}</p>
            <Field label="ANTHROPIC_API_KEY">{input('ANTHROPIC_API_KEY', 'sk-ant-api03-…', true)}</Field>
            <Field label={t('Base URL (optional)')}>{input('ANTHROPIC_BASE_URL', 'https://…')}</Field>
            <details open={[...ALIAS_VARS, 'ANTHROPIC_MODEL'].some((k) => vals[k])}>
              <summary class="dim small">{t('Models (optional)')}</summary>
              <div class="col gap">
                <p class="dim small">{t('Only if the endpoint names models its own way, such as a gateway: the model each name (Opus, Sonnet, Haiku, Fable) runs.')}</p>
                {ALIAS_VARS.map((k, i) => (
                  <Field key={k} label={k}>
                    {input(k, ALIAS_EXAMPLES[i])}
                  </Field>
                ))}
                <Field label="ANTHROPIC_MODEL" hint={t('Only for sessions whose model is Default.')}>
                  {input('ANTHROPIC_MODEL', 'claude-opus-5-5')}
                </Field>
              </div>
            </details>
          </>
        )}

        {kind === 'custom' && (
          <>
            <p class="dim small">{t('Any KEY=VALUE lines, e.g. for Vertex AI or a gateway.')}</p>
            <textarea class="input mono env-edit" rows={6} spellcheck={false} value={raw} placeholder={'CLAUDE_CODE_USE_VERTEX=1\nANTHROPIC_VERTEX_PROJECT_ID=…'} onInput={(e) => setRaw((e.target as HTMLTextAreaElement).value)} />
          </>
        )}
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={onClose}>
          {t('Cancel')}
        </button>
        {kind === 'bedrock' && (auth === 'sso' || auth === 'login') ? (
          <>
            <button class="btn" disabled={busy || !(auth === 'sso' ? ssoReady(sso) : loginReady(lg))} onClick={() => save()}>
              {t('Save')}
            </button>
            <button class="btn primary" disabled={busy || !(auth === 'sso' ? ssoReady(sso) : loginReady(lg))} onClick={() => save({ awsSignIn: true })}>
              {busy && <Spinner size={12} />} {account?.sso?.status === 'signed-in' ? t('Sign in again') : t('Sign in with AWS')}
            </button>
          </>
        ) : kind === 'subscription' ? (
          editing && (
            <button class="btn primary" disabled={busy || !(renamed || (manual && token))} onClick={() => save({ token: manual ? token : '' })}>
              {busy && <Spinner size={12} />} {t('Save')}
            </button>
          )
        ) : (
          <button class="btn primary" disabled={busy} onClick={() => save()}>
            {busy && <Spinner size={12} />} {t('Save')}
          </button>
        )}
      </div>
    </Modal>
  )
}

/** Asks before deleting an account, with what that changes where I chose it. */
function deleteText(data: ClaudeAccounts, a: ClaudeAccount): string {
  const d = deleting(data, a.id, (p) => (projectById.value.has(p) ? projectById.value.get(p)!.paddock || '' : undefined))
  const project = (p: string) => projectById.value.get(p)!.name
  const waits = [...d.paddocks.filter((pd) => paddockById.value.has(pd)).map((pd) => t('the paddock {name}', { name: paddockById.value.get(pd)!.name })), ...d.waiting.map(project)]
  return [
    t('Delete account “{name}”?', { name: a.name }),
    waits.length ? t('You chose it for: {list}. Claude Code won’t start there until you choose another account: it doesn’t go on with one by itself.', { list: waits.join(', ') }) : '',
    d.back.length ? t('These projects go back to your default account: {list}.', { list: d.back.map(project).join(', ') }) : '',
    d.next ? t('Your default becomes {name}.', { name: d.next.name }) : '',
  ]
    .filter(Boolean)
    .join('\n\n')
}

/** The Claude accounts list (Account → Agent accounts). */
export function ClaudeAccountsCard() {
  const [data, setData] = useState<ClaudeAccounts | null>(null)
  const [form, setForm] = useState<ClaudeAccount | 'new' | null>(null)
  const [awsSignIn, setAwsSignIn] = useState<ClaudeAccount | null>(null)
  const load = () =>
    loadClaudeAccounts()
      .then(setData)
      .catch(toastError)
  useEffect(() => {
    load()
  }, [])
  const act = (fn: () => Promise<unknown>) => async () => {
    try {
      await fn()
      load()
    } catch (e) {
      toastError(e)
    }
  }
  const saved = () => {
    setForm(null)
    load()
  }
  return (
    <section class="card col gap" data-at="claude">
      <h3>Claude Code</h3>
      <p class="dim small">
        {paddocks.value.length > 0
          ? t('Your agents use these accounts. The default applies everywhere; you can pick a different one per paddock on the paddock’s page, and per project in the project’s Settings.')
          : t('Your agents use these accounts. The default applies everywhere; you can pick a different one per project in the project’s Settings.')}
      </p>
      {!data && <Spinner />}
      {data && data.accounts.length === 0 && <p class="warn small">{t('No Claude account yet — add one to start agents.')}</p>}
      {data?.accounts.map((a) => (
        <div key={a.id} class="row gap list-row">
          <span class="grow">
            <b>{a.name}</b> <span class="chip">{kindLabel(a.kind)}</span>
            {data.default === a.id && (
              <span class="chip ok-chip">
                <ICheck size={11} /> {t('default')}
              </span>
            )}
            {a.values?.AWS_REGION && <span class="dim small"> · {a.values.AWS_REGION}</span>}
            {a.sso && a.sso.status === 'signed-in' && (
              <span class={cls('small', a.sso.endsAt && a.sso.endsAt - Date.now() < 3600_000 ? 'warn' : 'dim')}>
                {' '}
                · {awsMethodLabel(a.sso)}
                {a.sso.endsAt ? ` · ${t('until about {time}', { time: endTime(a.sso.endsAt) })}` : ''}
              </span>
            )}
            {a.sso && a.sso.status !== 'signed-in' && <span class="chip warn-chip">{t('Sign-in needed')}</span>}
            {a.sso?.status === 'signed-in' && a.sso.roleError && <span class="chip warn-chip">{t('Role refused')}</span>}
          </span>
          {a.sso && a.sso.status !== 'signed-in' && (
            <button class="btn small primary" onClick={() => setAwsSignIn(a)}>
              {a.sso.status === 'ended' ? t('Sign in again') : t('Sign in with AWS')}
            </button>
          )}
          {data.default !== a.id && (
            <button class="btn small" onClick={act(() => api('PUT', '/api/me/claude/default', { id: a.id }))}>
              {t('Make default')}
            </button>
          )}
          <button class="icon-btn" aria-label={t('Edit')} onClick={() => setForm(a)}>
            ✎
          </button>
          <button
            class="icon-btn"
            aria-label={t('Delete')}
            onClick={() => confirm(deleteText(data, a)) && act(() => api('DELETE', `/api/me/claude/accounts/${a.id}`))()}
          >
            <ITrash size={14} />
          </button>
        </div>
      ))}
      <div class="row gap">
        <button class={cls('btn', data && data.accounts.length === 0 && 'primary')} onClick={() => setForm('new')}>
          <IPlus size={14} /> {t('Add account')}
        </button>
      </div>
      {form && <AccountForm account={form === 'new' ? undefined : form} names={data?.accounts.map((a) => a.name) || []} onSaved={saved} onClose={saved} />}
      {awsSignIn && (
        <AWSSignInModal
          accountId={awsSignIn.id}
          sso={awsSignIn.sso}
          onDone={() => {
            setAwsSignIn(null)
            load()
          }}
          onClose={() => setAwsSignIn(null)}
        />
      )}
    </section>
  )
}

/** One of my accounts to choose, or '' for what applies without a choice. */
function AccountSelect({ data, value, none, onPick }: { data: ClaudeAccounts; value: string; none: string; onPick: (id: string) => void }) {
  return (
    <select class="select" value={value} aria-label={t('Claude account')} onChange={(e) => onPick((e.target as HTMLSelectElement).value)}>
      <option value="">{none}</option>
      {data.accounts.map((a) => (
        <option key={a.id} value={a.id}>
          {a.name} — {kindLabel(a.kind)}
          {a.sso && a.sso.status !== 'signed-in' ? ` (${t('Sign-in needed')})` : ''}
        </option>
      ))}
      {value && !data.accounts.some((a) => a.id === value) && (
        <option value={value} disabled>
          {t('(deleted account)')}
        </option>
      )}
    </select>
  )
}

const defaultLabel = (data: ClaudeAccounts) => {
  const def = data.accounts.find((a) => a.id === data.default)
  return t('Default') + (def ? ` (${def.name})` : '')
}

const paddockLabel = (id: string) => paddockById.value.get(id)?.name || t('the paddock')

/** Which of my accounts my agents use in a paddock: what is used, and with
 *  more than one, choosing it. onPicked hears once a choice is saved. */
export function PaddockClaudeAccount({ paddock, onPicked }: { paddock: string; onPicked?: () => void }) {
  const { data, setData, load } = useClaudeAccounts()
  if (!data) return <Spinner />
  const name = paddockLabel(paddock)
  const chosen = data.paddocks[paddock] || ''
  const { account, by } = accountIn(data, paddock)
  const accounts = <a href="#/account/agents">{t('Agent accounts')}</a>
  if (!chosen && !data.accounts.length)
    return (
      <p class="warn small">
        {t('No Claude account yet.')} <a href="#/account/agents">{t('Add one')}</a>
      </p>
    )
  if (!chosen && data.accounts.length === 1)
    return (
      <>
        <p class="small">{rich(t('Runs here on your Claude account {account}, as everywhere.'), { account: <b>{account?.name}</b> })}</p>
        <p class="dim small">{rich(t('To use another one in this paddock, add it on {where}; you can then choose it here.'), { where: accounts })}</p>
      </>
    )
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/claude/paddocks/${paddock}`, { id })
      const { [paddock]: _, ...rest } = data.paddocks
      setData({ ...data, paddocks: id ? { ...rest, [paddock]: id } : rest })
      toast(t('Saved — applies to agents and shells started from now on'))
      onPicked?.()
    } catch (e) {
      toastError(e)
      load()
    }
  }
  const apart = projects.value
    .filter((p) => !p.home && p.paddock === paddock && !p.elsewhere)
    .map((p) => ({ p, own: accountIn(data, paddock, p.id) }))
    .filter((x) => x.own.by === 'project')
  return (
    <>
      <p class="dim small">
        {t('Which of your Claude accounts Claude Code runs on in your Home here and in this paddock’s projects. Its usage counts on that account.')}
        {!!paddockById.value.get(paddock)?.ownerGroup && ' ' + t('The other members choose their own; nobody sees yours.')}
      </p>
      <AccountSelect data={data} value={chosen} none={defaultLabel(data)} onPick={pick} />
      {by === 'lost' && <p class="warn small">{t('The account you chose for {name} was deleted. Claude Code doesn’t start here until you choose another: it doesn’t go on with your default by itself.', { name })}</p>}
      {apart.length > 0 && (
        <p class="dim small">
          {t('Projects with an account of their own, chosen in their Settings, keep it:')}{' '}
          {apart.map(({ p, own }, i) => (
            <Fragment key={p.id}>
              {i > 0 && ', '}
              <a href={`#/p/${p.id}/settings`}>{p.name}</a> ({own.account!.name})
            </Fragment>
          ))}
        </p>
      )}
      <p class="dim small">{t('Your choice applies from the next start: agents and terminals already running keep the account they started with.')}</p>
    </>
  )
}

/** Choosing my account for a paddock from elsewhere than its page. */
export function PaddockClaudeModal({ paddock, onClose }: { paddock: string; onClose: () => void }) {
  return (
    <Modal title={t('Claude account · {name}', { name: paddockLabel(paddock) })} onClose={onClose}>
      <div class="col gap">
        <PaddockClaudeAccount paddock={paddock} onPicked={onClose} />
      </div>
    </Modal>
  )
}

/** On a Home's page, the account Claude Code runs on there, with the way to
 *  change it: nothing to tell with only one. (A list item in the intro of
 *  a paddock's Home.) */
export function HomeClaudeAccount({ p }: { p: Project }) {
  const { data } = useClaudeAccounts()
  const [open, setOpen] = useState(false)
  if (!data) return null
  const pd = p.paddock || ''
  const { account, by } = accountIn(data, pd, p.id)
  if (by !== 'lost' && (!account || data.accounts.length < 2)) return null
  const said =
    by === 'lost' ? (
      <span class="warn">{t('The Claude account you chose here was deleted: Claude Code doesn’t start until you choose another.')}</span>
    ) : (
      rich(by === 'default' ? t('Claude Code runs here on your default Claude account, {account}.') : t('Claude Code runs here on your Claude account {account}.'), { account: <b>{account!.name}</b> })
    )
  if (!pd)
    return (
      <p class="dim small">
        {said} <a href="#/account/agents">{t('Agent accounts')}</a>
      </p>
    )
  return (
    <li>
      {said}{' '}
      <button type="button" class="link-btn" onClick={() => setOpen(true)}>
        {by === 'lost' ? t('Choose an account') : t('Change')}
      </button>
      {open && <PaddockClaudeModal paddock={pd} onClose={() => setOpen(false)} />}
    </li>
  )
}

/** Before a project moves: the account my agents will use where it goes. */
export function MoveClaudeAccount({ p, to, name }: { p: Project; to: string; name: string }) {
  const { data } = useClaudeAccounts()
  if (!data) return null
  const { account, by } = accountIn(data, to, p.id)
  if (by !== 'lost' && (!account || data.accounts.length < 2)) return null
  const vars = { name, account: account?.name || '' }
  return (
    <p class="small">
      {by === 'lost'
        ? t('Claude Code: the account you chose was deleted, so it won’t start there until you choose another.')
        : by === 'project'
          ? t('Claude Code: your agents keep running on your account {account}. You chose it for this project alone, and it goes along.', vars)
          : by === 'paddock'
            ? t('Claude Code: your agents there run on your account {account}, the one you chose for {name}.', vars)
            : to
              ? t('Claude Code: you chose no account for {name}, so your agents there run on your default, {account}. You can choose one on its page.', vars)
              : t('Claude Code: your agents there run on your default account, {account}.', vars)}
    </p>
  )
}

/** Per-project account choice (Project → Settings). */
export function ProjectClaudeAccount({ projectId }: { projectId: string }) {
  const { data, setData, load } = useClaudeAccounts()
  const [forPaddock, setForPaddock] = useState(false)
  if (!data) return null
  const p = projectById.value.get(projectId)
  const paddock = p?.elsewhere ? '' : p?.paddock || ''
  const name = paddockLabel(paddock)
  const chosen = data.projects[projectId] || ''
  // What applies without a choice for this project.
  const up = accountIn(data, paddock)
  const none = up.by === 'paddock' ? t('The paddock’s ({name})', { name: up.account!.name }) : up.by === 'lost' ? t('The paddock’s ({name})', { name: t('deleted account') }) : defaultLabel(data)
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/claude/projects/${projectId}`, { id })
      setData({ ...data, projects: { ...data.projects, [projectId]: id } })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
      load()
    }
  }
  return (
    <section class="card col gap" data-at="claude">
      <h3>{t('Claude account')}</h3>
      <p class="dim small">{t('Which of your Claude accounts agents use in this project. Other members of a group project use their own.')}</p>
      {data.accounts.length === 0 && !chosen && up.by !== 'lost' ? (
        <p class="warn small">
          {t('No Claude account yet.')} <a href="#/account/agents">{t('Add one')}</a>
        </p>
      ) : (
        <AccountSelect data={data} value={chosen} none={none} onPick={pick} />
      )}
      {accountIn(data, paddock, projectId).by === 'lost' && (
        <p class="warn small">
          {chosen
            ? t('The Claude account you chose here was deleted: Claude Code doesn’t start until you choose another.')
            : t('The account you chose for {name} was deleted. Claude Code doesn’t start here until you choose another: it doesn’t go on with your default by itself.', { name })}
        </p>
      )}
      {paddock && (data.accounts.length > 1 || up.by !== 'default') && (
        <p class="dim small">
          {up.by === 'default' ? t('You chose no account for the paddock {name}: its Home and projects use your default.', { name }) : t('The paddock’s is the one you chose for {name}, for its Home and its projects.', { name })}{' '}
          <button type="button" class="link-btn" onClick={() => setForPaddock(true)}>
            {t('Choose the paddock’s')}
          </button>
        </p>
      )}
      {forPaddock && <PaddockClaudeModal paddock={paddock} onClose={() => setForPaddock(false)} />}
    </section>
  )
}
