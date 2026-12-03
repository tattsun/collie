import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { toast, toastError } from '../store'
import { cls, copyText } from '../util'
import { ICheck, IPlus, ITrash, Spinner } from './icons'
import { Modal, Segmented, rich } from './ui'

export type Kind = 'subscription' | 'bedrock' | 'apikey' | 'custom'

/** Where a Bedrock account signs in with AWS IAM Identity Center. */
export interface SSOFields {
  startUrl: string
  region: string
  accountId: string
  roleName: string
}

/** A Bedrock account that signs in with console credentials (as aws login does), then assumes a role. */
export interface LoginFields {
  signInRegion: string
  roleArn: string
  externalId: string
  sessionName: string
}

/** A Bedrock account's AWS sign-in settings and sign-in (never a token). */
export interface SSOView extends SSOFields, Partial<LoginFields> {
  method?: 'sso' | 'login'
  status: 'signed-in' | 'signed-out' | 'ended'
  signedInAt?: number
  endedAt?: number
  /** When the sign-in is expected to end, if Collie knows. */
  endsAt?: number
  /** Who signed in (console sign-ins): an IAM user's or role session's ARN. */
  identity?: string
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
export interface ClaudeAccounts {
  accounts: ClaudeAccount[]
  default: string
  projects: Record<string, string>
}

export const loadClaudeAccounts = () => api<ClaudeAccounts>('GET', '/api/me/claude/accounts')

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
    api<Login>('POST', '/api/me/claude/login', { id: accountId || '', name: name || '' })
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
        ? t('Signed in, but AWS refused role {role}. Check the role’s trust policy and the external ID. Roles that require MFA can’t be used.', { role: sso?.roleArn || '?' })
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
      {!failed && login?.state === 'done' && login.reason && <div class="warn small">{awsReasonText(login.reason, sso)}</div>}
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

/** The sections of a pasted ~/.aws/config, by name ("profile x", "sso-session y", "default"), in order. */
function parseINI(text: string) {
  const sections: Record<string, Record<string, string>> = {}
  const order: string[] = []
  let cur: Record<string, string> | null = null
  for (const raw of text.split(/\r?\n/)) {
    // Comments: whole lines, or after a space (a start URL may end in "#").
    const l = raw.replace(/\s[#;].*$/, '').trim()
    if (!l || l.startsWith('#') || l.startsWith(';')) continue
    const h = /^\[\s*(.+?)\s*\]$/.exec(l)
    if (h) {
      const name = h[1].replace(/\s+/g, ' ')
      cur = sections[name] ??= {}
      order.push(name)
      continue
    }
    const kv = /^([A-Za-z0-9_.-]+)\s*=\s*(.*)$/.exec(l)
    if (!kv) continue
    if (!cur) {
      cur = sections.default ??= {}
      order.push('default')
    }
    cur[kv[1].toLowerCase()] = kv[2].trim()
  }
  return { sections, order }
}

/**
 * Reads SSO settings from a pasted ~/.aws/config: the first profile with an
 * account (and the [sso-session] it names), or just an [sso-session] block.
 */
export function parseAWSConfig(text: string): Partial<SSOFields> & { awsRegion?: string } {
  const { sections, order } = parseINI(text)
  const isSession = (n: string) => n.startsWith('sso-session ')
  const profiles = order.filter((n) => !isSession(n))
  const pname = profiles.find((n) => sections[n].sso_account_id) ?? profiles[0]
  const p = (pname && sections[pname]) || {}
  const sess = (p.sso_session && sections['sso-session ' + p.sso_session]) || sections[order.find(isSession) || ''] || {}
  const out: Partial<SSOFields> & { awsRegion?: string } = {}
  const put = (k: keyof typeof out, v?: string) => v && (out[k] = v)
  put('startUrl', sess.sso_start_url || p.sso_start_url)
  put('region', sess.sso_region || p.sso_region)
  put('accountId', p.sso_account_id)
  put('roleName', p.sso_role_name)
  put('awsRegion', p.region)
  return out
}

/**
 * Reads a role on top of aws login from a pasted ~/.aws/config: the first
 * profile with role_arn whose source_profile was signed in with aws login
 * (it has login_session), else the first with role_arn. mfa: the role
 * profile asks for an MFA code, which Collie can't give.
 */
export function parseAWSLoginConfig(text: string): Partial<LoginFields> & { awsRegion?: string; mfa?: boolean } {
  const { sections, order } = parseINI(text)
  const profile = (name?: string) => (name ? sections['profile ' + name] || (name === 'default' ? sections.default : undefined) : undefined)
  const roles = order.filter((n) => !n.startsWith('sso-session ') && sections[n].role_arn)
  const rname = roles.find((n) => profile(sections[n].source_profile)?.login_session) ?? roles[0]
  const r = (rname && sections[rname]) || {}
  const src = profile(r.source_profile) || sections[order.find((n) => sections[n].login_session) || ''] || {}
  const out: Partial<LoginFields> & { awsRegion?: string; mfa?: boolean } = {}
  const put = (k: Exclude<keyof typeof out, 'mfa'>, v?: string) => v && (out[k] = v)
  put('roleArn', r.role_arn)
  put('externalId', r.external_id)
  put('sessionName', r.role_session_name)
  put('signInRegion', src.region)
  put('awsRegion', r.region || src.region)
  if (r.mfa_serial) out.mfa = true
  return out
}

const BEDROCK_AUTH = ['bearer', 'keys', 'sso', 'login'] as const
const KEY_VARS = ['AWS_BEARER_TOKEN_BEDROCK', 'AWS_ACCESS_KEY_ID', 'AWS_SECRET_ACCESS_KEY', 'AWS_SESSION_TOKEN']
const ssoReady = (f: SSOFields) => !!(f.startUrl.trim() && f.region.trim() && f.accountId.trim() && f.roleName.trim())
const loginReady = (f: LoginFields) => !!(f.signInRegion.trim() && f.roleArn.trim())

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

/** Add or edit an account. */
function AccountForm({ account, onSaved, onClose }: { account?: ClaudeAccount; onSaved: () => void; onClose: () => void }) {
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
  const defaultName = kind === 'bedrock' ? 'Bedrock' : kind === 'apikey' ? 'API key' : kind === 'custom' ? 'Custom' : 'Claude subscription'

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
      if (c.awsRegion && !vals.AWS_REGION) set('AWS_REGION', c.awsRegion)
      return
    }
    const c = parseAWSConfig(text)
    setSSO((x) => ({
      startUrl: c.startUrl || x.startUrl,
      region: c.region || x.region,
      accountId: c.accountId || x.accountId,
      roleName: c.roleName || x.roleName,
    }))
    if (c.awsRegion && !vals.AWS_REGION) set('AWS_REGION', c.awsRegion)
  }

  /** Saves the account; then: close the form, or sign in with AWS. */
  const save = async (extra?: { token?: string; awsSignIn?: boolean }) => {
    setBusy(true)
    try {
      const nm = name.trim() || defaultName
      if (kind === 'subscription') {
        await api('POST', '/api/me/claude/token', { token: extra?.token || '', id: account?.id || '', name: nm })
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
              <button class="btn primary" disabled={busy} onClick={() => setSignIn(true)}>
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
                  <button class="btn" disabled={busy || !(vals.CLAUDE_CODE_OAUTH_TOKEN || '').trim()} onClick={() => save({ token: vals.CLAUDE_CODE_OAUTH_TOKEN })}>
                    {t('Save')}
                  </button>
                </div>
              </div>
            )}
          </>
        )}

        {kind === 'bedrock' && (
          <>
            <p class="dim small">{t('Runs Claude Code on Amazon Bedrock with your AWS credentials. Billing goes to your AWS account.')}</p>
            <Field label={t('AWS region')} hint={auth === 'sso' || auth === 'login' ? t('Where Claude Code calls Bedrock (the profile’s region).') : undefined}>
              {input('AWS_REGION', 'us-east-1')}
            </Field>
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
                <details open={!!(lg.externalId || lg.sessionName)}>
                  <summary class="dim small">{t('More role settings (optional)')}</summary>
                  <div class="col gap">
                    <Field label={t('External ID')} hint={t('Only if the role’s trust policy asks for one (external_id).')}>
                      <input class="input mono" value={lg.externalId} autocomplete="off" spellcheck={false} onInput={(e) => setLg({ ...lg, externalId: (e.target as HTMLInputElement).value })} />
                    </Field>
                    <Field label={t('Role session name')} hint={t('What CloudTrail shows (role_session_name). Leave empty for collie- and your login name.')}>
                      <input class="input mono" value={lg.sessionName} autocomplete="off" spellcheck={false} onInput={(e) => setLg({ ...lg, sessionName: (e.target as HTMLInputElement).value })} />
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
            <details>
              <summary class="dim small">{t('Model overrides (optional)')}</summary>
              <div class="col gap">
                <Field label="ANTHROPIC_MODEL" hint={t('A Bedrock model ID or inference profile ARN. Leave empty for Claude Code’s default.')}>
                  {input('ANTHROPIC_MODEL', 'us.anthropic.claude-…')}
                </Field>
                <Field label="ANTHROPIC_DEFAULT_HAIKU_MODEL">{input('ANTHROPIC_DEFAULT_HAIKU_MODEL', 'us.anthropic.claude-…')}</Field>
              </div>
            </details>
          </>
        )}

        {kind === 'apikey' && (
          <>
            <p class="dim small">{t('Pay-as-you-go with an Anthropic API key (or any compatible endpoint).')}</p>
            <Field label="ANTHROPIC_API_KEY">{input('ANTHROPIC_API_KEY', 'sk-ant-api03-…', true)}</Field>
            <Field label={t('Base URL (optional)')}>{input('ANTHROPIC_BASE_URL', 'https://…')}</Field>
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
        ) : (
          kind !== 'subscription' && (
            <button class="btn primary" disabled={busy} onClick={() => save()}>
              {busy && <Spinner size={12} />} {t('Save')}
            </button>
          )
        )}
      </div>
    </Modal>
  )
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
    <section class="card col gap">
      <h3>Claude Code</h3>
      <p class="dim small">
        {t('Your agents use these accounts. The default applies everywhere; you can pick a different one per project in the project’s Settings.')}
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
                {a.sso.endsAt ? ` · ${t('until {time}', { time: endTime(a.sso.endsAt) })}` : ''}
              </span>
            )}
            {a.sso && a.sso.status !== 'signed-in' && <span class="chip warn-chip">{t('Sign-in needed')}</span>}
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
            onClick={() => confirm(t('Delete account “{name}”?', { name: a.name })) && act(() => api('DELETE', `/api/me/claude/accounts/${a.id}`))()}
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
      {form && <AccountForm account={form === 'new' ? undefined : form} onSaved={saved} onClose={saved} />}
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

/** Per-project account choice (Project → Settings). */
export function ProjectClaudeAccount({ projectId }: { projectId: string }) {
  const [data, setData] = useState<ClaudeAccounts | null>(null)
  useEffect(() => {
    loadClaudeAccounts().then(setData).catch(() => {})
  }, [projectId])
  if (!data) return null
  const def = data.accounts.find((a) => a.id === data.default)
  const chosen = data.projects[projectId] || ''
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/claude/projects/${projectId}`, { id })
      setData({ ...data, projects: { ...data.projects, [projectId]: id } })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
  }
  return (
    <section class="card col gap">
      <h3>{t('Claude account')}</h3>
      <p class="dim small">{t('Which of your Claude accounts agents use in this project. Other members of a group project use their own.')}</p>
      {data.accounts.length === 0 ? (
        <p class="warn small">
          {t('No Claude account yet.')} <a href="#/account/agents">{t('Add one')}</a>
        </p>
      ) : (
        <select class="select" value={chosen} onChange={(e) => pick((e.target as HTMLSelectElement).value)}>
          <option value="">{t('Default')}{def ? ` (${def.name})` : ''}</option>
          {data.accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name} — {kindLabel(a.kind)}
              {a.sso && a.sso.status !== 'signed-in' ? ` (${t('Sign-in needed')})` : ''}
            </option>
          ))}
        </select>
      )}
    </section>
  )
}
