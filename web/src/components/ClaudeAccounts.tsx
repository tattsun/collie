import { type ComponentChildren, Fragment } from 'preact'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { type LoginFields, type SSOFields, parseAWSConfig, parseAWSLoginConfig, regionPrefix } from '../awsConfig'
import { accountIn, deleting } from '../claudeAccount'
import { t } from '../i18n'
import { askClaudeUsed, askMyClaude, type ClaudeAccount, type ClaudeAccounts, type ClaudeUse, type Kind, myClaude, type SSOView } from '../myClaude'
import { beginSignIn } from '../signIns'
import { claudeMissing, onlyChosen, paddockById, projectById, projects, toast, toastError, varsSaved } from '../store'
import type { Project } from '../types'
import { cls } from '../util'
import { Spinner } from './icons'
import { Levels, Needs } from './SettingRow'
import { awsReasonText, type SignInSettings } from './SignInSteps'
import { Modal, Segmented, rich, useSomebodyElse } from './ui'

/** My accounts and where I chose them (null until they are there), asked for
 *  again when they change: every change reaches the pages as a new
 *  claudeMissing. */
export function useMyClaude(): ClaudeAccounts | null {
  useEffect(() => {
    askMyClaude().catch(() => {})
  }, [claudeMissing.value])
  return myClaude.value
}

export const kindLabel = (k: Kind) =>
  k === 'subscription' ? t('Claude subscription') : k === 'bedrock' ? 'Amazon Bedrock' : k === 'apikey' ? t('Anthropic API key') : t('Custom')

/**
 * Why AWS refused the role: what it said, as it said it, and for an
 * AccessDenied with console credentials, what to check.
 */
export function RoleRefused({ detail, session, sso, said }: { detail?: string; session?: string; sso?: SignInSettings; said?: boolean }) {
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
export const endTime = (ms: number) => {
  const d = new Date(ms)
  const today = d.toDateString() === new Date().toDateString()
  return d.toLocaleString(undefined, today ? { hour: '2-digit', minute: '2-digit' } : { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

/** A Bedrock account's AWS sign-in, in a few words. */
export const ssoStatusText = (s: SSOView) =>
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
export const awsMethodLabel = (s: SSOView) => (s.method === 'login' ? 'aws login' : 'AWS SSO')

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
export const freeName = (base: string, names: string[]) => {
  const taken = new Set(names.map((n) => n.toLowerCase()))
  let n = base
  for (let i = 2; taken.has(n.toLowerCase()); i++) n = `${base} ${i}`
  return n
}

const BASE_NAMES: Record<Kind, string> = { subscription: 'Claude subscription', bedrock: 'Bedrock', apikey: 'API key', custom: 'Custom' }
/** What a new account of a kind is called until it is given a name. */
export const newName = (kind: Kind, names: string[]) => freeName(BASE_NAMES[kind], names)

const FORM_TITLES: Record<Kind, () => string> = {
  subscription: () => t('Paste a Claude token'),
  bedrock: () => t('Use Claude on Amazon Bedrock'),
  apikey: () => t('Use an Anthropic API key'),
  custom: () => t('Use other variables'),
}

/** Adds an account of a kind, or changes one of mine: its name, and the keys
 *  or variables it is made of (a plan's, which signs in: its token). What is
 *  typed is in this dialog only: closed, or left with its screen, it is gone.
 *  names: my accounts' names. */
export function AccountForm({ account, kind, names, onClose }: { account?: ClaudeAccount; kind: Kind; names: string[]; onClose: (saved?: boolean) => void }) {
  const editing = !!account
  // Set once the account exists (an AWS sign-in saves a new one first).
  const [savedId, setSavedId] = useState(account?.id || '')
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
  const [pasted, setPasted] = useState('')
  const [raw, setRaw] = useState(account?.raw || '')
  const [busy, setBusy] = useState(false)
  const drop = () => onClose()
  const gone = useSomebodyElse(drop)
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
  const defaultName = editing ? BASE_NAMES[kind] : newName(kind, names)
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

  /** Saves the account, and begins its AWS sign-in if so asked: the account's
   *  row shows what there is to do for it. */
  const save = async (awsSignIn?: boolean) => {
    setBusy(true)
    try {
      const nm = name.trim() || defaultName
      if (kind === 'subscription') {
        await api('POST', '/api/me/claude/token', { token, id: account?.id || '', name: nm, new: !account })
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
        if (awsSignIn) await beginSignIn('aws', r.id)
      }
      if (!awsSignIn) toast(kind === 'subscription' && !token ? t('Saved — applies right away') : t('Saved — used by your agents from their next start'))
      onClose(true)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  if (gone) return null
  return (
    <Modal title={editing ? t('Edit account') : FORM_TITLES[kind]()} onClose={drop}>
      <div class="col gap">
        <Field label={t('Name')} hint={t('Shown when you pick an account for a project, e.g. “Personal” or “Work Bedrock”.')}>
          <input class="input" value={name} placeholder={defaultName} onInput={(e) => setName((e.target as HTMLInputElement).value)} />
        </Field>

        {kind === 'subscription' && (
          <Field label={editing ? t('New token (optional)') : t('Token')} hint={rich(t('Run {cmd} anywhere you are signed in to Claude and paste the token.'), { cmd: <code>claude setup-token</code> })}>
            <input
              class="input mono"
              type="password"
              autocomplete="off"
              spellcheck={false}
              placeholder="sk-ant-oat01-…"
              value={vals.CLAUDE_CODE_OAUTH_TOKEN || ''}
              onInput={(e) => set('CLAUDE_CODE_OAUTH_TOKEN', (e.target as HTMLInputElement).value)}
            />
          </Field>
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
            <textarea class="input mono env-edit" rows={6} aria-label={t('Environment variables')} autocomplete="off" spellcheck={false} value={raw} placeholder={'CLAUDE_CODE_USE_VERTEX=1\nANTHROPIC_VERTEX_PROJECT_ID=…'} onInput={(e) => setRaw((e.target as HTMLTextAreaElement).value)} />
          </>
        )}
      </div>
      <div class="modal-actions">
        <button class="btn" onClick={drop}>
          {t('Cancel')}
        </button>
        {kind === 'bedrock' && (auth === 'sso' || auth === 'login') ? (
          <>
            <button class="btn" disabled={busy || !(auth === 'sso' ? ssoReady(sso) : loginReady(lg))} onClick={() => save()}>
              {t('Save')}
            </button>
            <button class="btn primary" disabled={busy || !(auth === 'sso' ? ssoReady(sso) : loginReady(lg))} onClick={() => save(true)}>
              {busy && <Spinner size={12} />} {account?.sso?.status === 'signed-in' ? t('Sign in again') : t('Sign in with AWS')}
            </button>
          </>
        ) : (
          <button class="btn primary" disabled={busy || (kind === 'subscription' && !token && !renamed)} onClick={() => save()}>
            {busy && <Spinner size={12} />} {t('Save')}
          </button>
        )}
      </div>
    </Modal>
  )
}

/** Asks before deleting an account, with what that changes where I chose it. */
export function deleteText(data: ClaudeAccounts, a: ClaudeAccount): string {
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

/** What my Claude agents run on somewhere, for a row: in a word or two, and
 *  why it isn't simply the account chosen. */
export function claudeUseText(u: ClaudeUse | undefined, accounts: ClaudeAccount[]): { value?: ComponentChildren; why?: string } {
  if (!u) return {}
  if (u.lost) return { value: <Needs>{t('Choose an account')}</Needs>, why: t('The account you chose was deleted: Claude Code doesn’t start until you choose another') }
  const a = accounts.find((x) => x.id === u.account)
  const key = t('A variable’s key')
  switch (u.from) {
    case 'account':
      return a?.sso && a.sso.status !== 'signed-in' ? { value: <Needs>{a.name}</Needs>, why: t('Sign in to AWS again for it') } : { value: a?.name }
    case '':
      return { value: t('None') }
    case 'server':
      return { value: key, why: a ? t('The whole server’s variables have one, which is used instead of an account') : t('The whole server’s variables have one, for want of an account') }
    case 'mine':
      return { value: key, why: t('Your variables have one, which is used instead of an account') }
    case 'my-variables':
      return { value: key, why: t('Your variables for the paddock have one, which is used instead of an account') }
    case 'paddock':
      return { value: key, why: t('The paddock’s secrets have one, which is used instead of an account') }
    case 'project':
      return { value: key, why: t('Its secrets have one, which is used instead of an account') }
    case 'settings':
      return { value: t('A key in the settings'), why: t('Claude Code’s settings.json has one, which is used instead of an account') }
    case 'login':
      return { value: t('A sign-in in a terminal'), why: t('Claude Code was signed in there with /login') }
    case 'host':
      return { value: t('The server’s own'), why: t('It runs on the server itself, with what Claude Code is signed in with there') }
  }
}

/** What a project's row says of it. used: what its agents get. What those of
 *  a project that another server runs get isn't known here, only the choice. */
export function claudeText(p: Project, used: ClaudeUse | null | undefined, d: ClaudeAccounts): { value?: ComponentChildren; why?: string } {
  if (used || !p.elsewhere) return claudeUseText(used || undefined, d.accounts)
  const { account, by } = accountIn(d, '', p.id)
  const { value, why } = claudeUseText({ from: account ? 'account' : '', account: account?.id, lost: by === 'lost' }, d.accounts)
  return { value, why: why || onlyChosen(p.elsewhere.name) }
}

/** What my Claude agents run on in a project or a paddock, for its page: null
 *  is none, or that it can't be read, undefined that it isn't known yet. It
 *  is asked for once my accounts are known, and again when they, what is
 *  chosen, variables or set (where the project is) change. */
export function useClaudeUse(of: 'projects' | 'paddocks', id: string, set = ''): ClaudeUse | null | undefined {
  const [u, setU] = useState<ClaudeUse | null>()
  useEffect(() => {
    if (!myClaude.value) return
    let alive = true
    askClaudeUsed()
      .then((x) => alive && setU(x[of][id] || null))
      .catch(() => alive && setU(null))
    return () => void (alive = false)
    // (A key among my variables that comes or goes, on any device, is told as a new claudeMissing.)
  }, [of, id, set, myClaude.value, claudeMissing.value, varsSaved.value])
  return u
}

/** Says what is used there instead of an account of mine. */
function InsteadOfAccount({ u, accounts }: { u: ClaudeUse | null | undefined; accounts: ClaudeAccount[] }) {
  if (!u || u.lost || !u.from || u.from === 'account') return null
  return <p class="gh-note small">{t('Now: {what}', { what: claudeUseText(u, accounts).why || '' })}</p>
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
  const data = useMyClaude()
  const used = useClaudeUse('paddocks', paddock)
  if (!data) return <Spinner />
  const name = paddockLabel(paddock)
  const chosen = data.paddocks[paddock] || ''
  const { account, by } = accountIn(data, paddock)
  const accounts = <a href="#/settings/accounts?at=claude">{t('Agent accounts')}</a>
  if (!chosen && !data.accounts.length)
    return (
      <p class="warn small">
        {t('No Claude account yet.')} <a href="#/settings/accounts?at=claude">{t('Add one')}</a>
      </p>
    )
  if (!chosen && data.accounts.length === 1)
    return (
      <>
        <p class="small">{rich(t('Runs here on your Claude account {account}, as everywhere.'), { account: <b>{account?.name}</b> })}</p>
        <InsteadOfAccount u={used} accounts={data.accounts} />
        <p class="dim small">{rich(t('To use another one in this paddock, add it on {where}; you can then choose it here.'), { where: accounts })}</p>
      </>
    )
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/claude/paddocks/${paddock}`, { id })
      toast(t('Saved — applies to agents and shells started from now on'))
      onPicked?.()
    } catch (e) {
      toastError(e)
    }
    void askMyClaude().catch(() => {})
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
      <InsteadOfAccount u={used} accounts={data.accounts} />
      {apart.length > 0 && (
        <p class="dim small">
          {t('Projects with an account of their own, chosen in their Settings, keep it:')}{' '}
          {apart.map(({ p, own }, i) => (
            <Fragment key={p.id}>
              {i > 0 && ', '}
              <a href={`#/p/${p.id}/settings?at=claude`}>{p.name}</a> ({own.account!.name})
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
  const data = useMyClaude()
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
        {said} <a href="#/settings/accounts?at=claude">{t('Agent accounts')}</a>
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
  const data = useMyClaude()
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

/** The choices of an account that count in a project, for its page: its
 *  own, its paddock's and the default, and which of them is used. */
export function claudeLevels(data: ClaudeAccounts, p: Project) {
  const pd = p.elsewhere ? '' : p.paddock || ''
  const name = (id: string | undefined) => (id ? (data.accounts.find((a) => a.id === id)?.name ?? t('(deleted account)')) : undefined)
  const { account, by } = accountIn(data, pd, p.id)
  return {
    account,
    by,
    list: [
      { name: t('This project only'), value: name(data.projects[p.id]), used: by === 'project' },
      ...(pd ? [{ name: t('For the paddock {name}', { name: paddockLabel(pd) }), value: name(data.paddocks[pd]), used: by === 'paddock' }] : []),
      { name: t('By default'), value: name(data.default), used: by === 'default' && !!account },
    ],
  }
}

/** On a project's Settings: which of my accounts my agents use there. used: what they get. */
export function ProjectClaudeAccount({ p, data, used }: { p: Project; data: ClaudeAccounts; used: ClaudeUse | null | undefined }) {
  const [forPaddock, setForPaddock] = useState(false)
  const paddock = p.elsewhere ? '' : p.paddock || ''
  const name = paddockLabel(paddock)
  const chosen = data.projects[p.id] || ''
  // What applies without a choice for this project.
  const up = accountIn(data, paddock)
  const none = up.by === 'paddock' ? t('The paddock’s ({name})', { name: up.account!.name }) : up.by === 'lost' ? t('The paddock’s ({name})', { name: t('deleted account') }) : defaultLabel(data)
  const pick = async (id: string) => {
    try {
      await api('PUT', `/api/me/claude/projects/${p.id}`, { id })
      toast(t('Saved — applies to agents and shells started from now on'))
    } catch (e) {
      toastError(e)
    }
    void askMyClaude().catch(() => {})
  }
  const { by, list } = claudeLevels(data, p)
  // (A key somewhere is used instead of all of these.)
  const instead = !!used && used.from !== '' && used.from !== 'account'
  return (
    <>
      <p class="dim small">{t('Which of your Claude accounts agents use in this project. Other members of a group project use their own.')}</p>
      {data.accounts.length === 0 && !chosen && up.by !== 'lost' ? (
        <p class="warn small">
          {t('No Claude account yet.')} <a href="#/settings/accounts?at=claude">{t('Add one')}</a>
        </p>
      ) : (
        <>
          <AccountSelect data={data} value={chosen} none={none} onPick={pick} />
          <Levels list={list.map((l) => ({ ...l, used: l.used && !instead }))} />
        </>
      )}
      {by === 'lost' && (
        <p class="warn small">
          {chosen
            ? t('The Claude account you chose here was deleted: Claude Code doesn’t start until you choose another.')
            : t('The account you chose for {name} was deleted. Claude Code doesn’t start here until you choose another: it doesn’t go on with your default by itself.', { name })}
        </p>
      )}
      <InsteadOfAccount u={used} accounts={data.accounts} />
      {paddock && (data.accounts.length > 1 || up.by !== 'default') && (
        <p class="dim small">
          {up.by === 'default' ? t('You chose no account for the paddock {name}: its Home and projects use your default.', { name }) : t('The paddock’s is the one you chose for {name}, for its Home and its projects.', { name })}{' '}
          <button type="button" class="link-btn" onClick={() => setForPaddock(true)}>
            {t('Choose the paddock’s')}
          </button>
        </p>
      )}
      {forPaddock && <PaddockClaudeModal paddock={paddock} onClose={() => setForPaddock(false)} />}
    </>
  )
}
