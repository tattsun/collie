// Signing one of my agents in: what there is to do for a sign-in that is
// going on (signIns.ts), in a row of Settings or in a window elsewhere. It
// goes on when either is closed; only Cancel ends it.
import type { ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import type { LoginFields, SSOFields } from '../awsConfig'
import { t, ts } from '../i18n'
import { myClaude } from '../myClaude'
import { beginSignIn, cancelSignIn, sayDone, seen, sendCode, useSignIn, type SignIn } from '../signIns'
import type { Begun, What } from '../signInsBegun'
import { type CodexLogin, toast, toastError } from '../store'
import { cls, copyText } from '../util'
import { IAlert, ICheck, IExternal, Spinner } from './icons'
import { Needs, SettingSaid } from './SettingRow'
import { Modal, rich } from './ui'

const PLANS: Record<string, string> = {
  free: 'Free',
  go: 'Go',
  plus: 'Plus',
  pro: 'Pro',
  prolite: 'Pro Lite',
  promax: 'Pro Max',
  team: 'Team',
  business: 'Business',
  enterprise: 'Enterprise',
  edu: 'Edu',
}

/** A login in a few words: "ChatGPT Plus", "OpenAI API key". */
export function codexLoginLabel(l: CodexLogin): string {
  if (l.kind === 'apiKey') return t('OpenAI API key')
  if (l.kind === 'chatgpt') return l.plan && l.plan !== 'unknown' ? 'ChatGPT ' + (PLANS[l.plan] || l.plan) : 'ChatGPT'
  return t('Signed in')
}

/** A Bedrock account's settings, which its sign-in explains its failures with. */
export type SignInSettings = Partial<SSOFields> & Partial<LoginFields> & { method?: 'sso' | 'login' }

export const awsReasonText = (reason: string, sso?: SignInSettings) => {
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

/** Why one ended, as far as is known. (After a reload, not what the agent said.) */
function endedText(b: Begun, now: SignIn | undefined, sso?: SignInSettings): string {
  const { ended: why = '' } = b
  const detail = now?.detail || ''
  if (b.what === 'aws') return awsReasonText(why, sso)
  if (b.what === 'claude') return now?.error ? ts(now.error) : why === 'expired' ? t('The sign-in expired before you finished. Start again.') : t('The sign-in failed. Start again.')
  if (b.what === 'codex') {
    if (why === 'old') return t('The Codex in the agent image is too old to sign in from here. Ask an admin to rebuild the image (Settings → Containers and storage → Agent images → Collie standard → Rebuild (update agents)), or sign in from a terminal.')
    if (why === 'expired') return t('The code expired before you finished. Start again.')
    if (why === 'refused') return t('The sign-in didn’t go through. Start again, and enter the code shown here.') + (detail && ` (${detail})`)
    if (why === 'setup' && detail) return t('Collie couldn’t start Codex in your Home container: {detail}', { detail })
  } else {
    if (why === 'expired') return t('The sign-in expired before you finished. Start again.')
    if (why === 'refused') return t('Google didn’t take the code. Start again, and paste the whole code Google shows you.') + (detail && ` (${detail})`)
    if (why === 'setup' && detail) return t('Collie couldn’t start Antigravity in your Home container: {detail}', { detail })
  }
  return detail ? t('The sign-in failed: {detail}', { detail }) : t('The sign-in failed. Start again.')
}

/** What comes of one that is done. */
function doneText(what: What, of: string, l: SignIn): string {
  if (what === 'claude') return t('Signed in — used by your agents from their next start')
  if (what === 'aws') return l.reason ? awsReasonText(l.reason, awsSettings(of)) : t('Signed in to AWS — your agents get credentials for this role from now on')
  if (what === 'antigravity') return of ? t('Signed in. Your Antigravity agents in this paddock use it from their next message.') : t('Signed in. Your Antigravity agents use it from their next message, in all of your projects.')
  const who = l.codex?.login
  const as = who?.email ? { email: who.email, plan: codexLoginLabel(who) } : null
  if (of) return as ? t('Signed in as {email} ({plan}). Your Codex agents in this paddock use it from their next message.', as) : t('Signed in. Your Codex agents in this paddock use it from their next message.')
  return as ? t('Signed in as {email} ({plan}). Your Codex agents use it from their next message, in all of your projects.', as) : t('Signed in. Your Codex agents use it from their next message, in all of your projects.')
}
const awsSettings = (account: string) => myClaude.value?.accounts.find((a) => a.id === account)?.sso
sayDone((b, l) => toast(doneText(b.what, b.of, l), l.reason ? 'error' : undefined))

/** The maker's page, and the way there. */
function Page({ url, host, label }: { url: string; host?: string; label: string }) {
  return (
    <>
      <div class="row gap wrap">
        <a class="btn primary" href={url} target="_blank" rel="noopener noreferrer">
          {label} <IExternal size={12} />
        </a>
        <button type="button" class="btn" onClick={() => copyText(url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
          {t('Copy link')}
        </button>
      </div>
      {host && <p class="dim small">{rich(t('The page is on {host}.'), { host: <b class="mono">{host}</b> })}</p>}
    </>
  )
}

const Step = ({ n, children }: { n: number; children: ComponentChildren }) => (
  <p>
    <b>{n}.</b> {children}
  </p>
)
const Wait = ({ children }: { children: ComponentChildren }) => (
  <p class="dim small row gap">
    <Spinner size={12} /> {children}
  </p>
)

/** What the one going on asks for, with Cancel. foot: how the buttons at its
 *  end are laid out where it is. */
function Steps({ b, now, foot }: { b: Begun; now?: SignIn; foot: string }) {
  // (The code from the maker's page: in this field only.)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  // Begun with a button that is gone now, or in a dialog that closes: on
  // from here with the keyboard.
  const box = useRef<HTMLFormElement>(null)
  useEffect(() => {
    const id = setTimeout(() => (!document.activeElement || document.activeElement === document.body) && box.current?.focus(), 50)
    return () => clearTimeout(id)
  }, [])
  const send = async (e: Event) => {
    e.preventDefault()
    if (!code.trim() || busy) return
    setBusy(true)
    try {
      await sendCode(b, code.trim())
      setCode('')
      setSent(true)
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }
  const field = (label: string, long?: boolean) => {
    const props = {
      class: cls('input mono', long && 'env-edit'),
      value: code,
      autocomplete: 'off',
      autocapitalize: 'off' as const,
      spellcheck: false,
      'aria-label': label,
      placeholder: label,
      onInput: (e: Event) => setCode((e.target as HTMLInputElement).value),
    }
    return long ? <textarea rows={4} {...props} /> : <input type="text" {...props} />
  }
  const { state = 'starting', url = '', host, userCode } = now || {}
  let steps: ComponentChildren
  let finish = '' // the button that sends the code, where there is one to paste
  if (b.what === 'claude') {
    if (state === 'link' || state === 'saving') {
      finish = t('Continue')
      steps = (
        <>
          <Step n={1}>{t('Open the link and sign in with your Claude account.')}</Step>
          <Page url={url} host={host} label={t('Open sign-in page')} />
          <Step n={2}>{t('Paste the code it shows here.')}</Step>
          {field(t('Code'))}
          {sent && <Wait>{t('Checking the code… If nothing comes of it, copy all of it and paste it again.')}</Wait>}
        </>
      )
    } else steps = <Wait>{t('Starting the sign-in…')}</Wait>
  } else if (b.what === 'aws') {
    if (state === 'link' || state === 'code') {
      steps = (
        <>
          <Step n={1}>{t('Open the AWS sign-in page and sign in as usual.')}</Step>
          <Page url={url} host={host} label={t('Open AWS sign-in page')} />
        </>
      )
      if (state === 'link') {
        steps = (
          <>
            {steps}
            <Step n={2}>{t('Check that the page shows this code, then allow access.')}</Step>
            <div class="aws-code mono">{userCode}</div>
            <Wait>{t('Waiting for you to allow access…')}</Wait>
          </>
        )
      } else {
        finish = t('Finish sign-in')
        steps = (
          <>
            {steps}
            <Step n={2}>{t('AWS then shows a code. Copy all of it and paste it here.')}</Step>
            {field(t('Code from AWS'), true)}
            {now?.reason && (
              <div class="warn small" role="alert">
                {awsReasonText(now.reason, { method: 'login' })}
              </div>
            )}
          </>
        )
      }
    } else steps = <Wait>{t('Starting the sign-in…')}</Wait>
  } else if (b.what === 'codex') {
    steps =
      state !== 'code' ? (
        <Wait>{t('Starting Codex in your Home… The first time can take a minute.')}</Wait>
      ) : (
        <>
          <Step n={1}>{t('Open OpenAI’s sign-in page and sign in with your ChatGPT account.')}</Step>
          <Page url={url} host={host} label={t('Open sign-in page')} />
          <Step n={2}>{t('Enter this one-time code there.')}</Step>
          <div class="row gap wrap">
            <div class="aws-code mono">{userCode}</div>
            <button type="button" class="btn small" onClick={() => copyText(userCode || '').then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
              {t('Copy code')}
            </button>
          </div>
          <p class="dim small">{t('The code works for 15 minutes. Enter it only if you started this sign-in yourself.')}</p>
          <Wait>{t('Waiting for you to finish signing in…')}</Wait>
        </>
      )
  } else if (state === 'url') {
    finish = t('Sign in with this code')
    steps = (
      <>
        <Step n={1}>{t('Open Google’s sign-in page and sign in with your Google account.')}</Step>
        <Page url={url} host="accounts.google.com" label={t('Open sign-in page')} />
        <Step n={2}>{t('Google then shows a code. Copy it and paste it here. (If the page it leaves you on doesn’t open, paste that page’s whole address instead.)')}</Step>
        {field(t('Code from Google'))}
        <p class="dim small">{t('Paste a code only if you started this sign-in yourself. It works for this sign-in only.')}</p>
      </>
    )
  } else steps = <Wait>{state === 'checking' ? t('Checking the code…') : t('Starting Antigravity in your Home… The first time can take a minute.')}</Wait>
  return (
    <form ref={box} class="col gap signin" tabIndex={-1} aria-label={t('Sign-in')} onSubmit={send}>
      {steps}
      <div class={foot}>
        <button type="button" class="btn" onClick={() => cancelSignIn(b)}>
          {t('Cancel')}
        </button>
        {finish && (
          <button type="submit" class="btn primary" disabled={!code.trim() || busy || state === 'saving'}>
            {(busy || state === 'saving') && <Spinner size={12} />} {finish}
          </button>
        )}
      </div>
    </form>
  )
}

/** In an open row of Settings: the sign-in going on; or why the last one
 *  ended, and (children) how to begin one. */
export function SignInRow({ what, of = '', children }: { what: What; of?: string; children: ComponentChildren }) {
  const { begun: b, going, now } = useSignIn(what, of)
  if (b && going) return <Steps key={b.id} b={b} now={now} foot="sr-save" />
  return (
    <>
      {b && (
        <p class="warn small" role="alert">
          <IAlert size={12} /> {endedText(b, now, awsSettings(of))}
        </p>
      )}
      {children}
    </>
  )
}

/** For that row's value: that it is going on, or that it has ended without a sign-in. */
export function signInValue({ begun, going }: Pick<ReturnType<typeof useSignIn>, 'begun' | 'going'>): ComponentChildren {
  return going ? t('Signing in…') : begun ? <Needs>{t('Not finished')}</Needs> : null
}

/** Next to that row, once it is done: what comes of it. */
export function SignedInSaid({ what, of = '' }: { what: What; of?: string }) {
  const { done } = useSignIn(what, of, true)
  if (!done) return null
  return <SettingSaid onClose={() => seen(what, of)}>{done.reason ? <Needs>{doneText(what, of, done)}</Needs> : doneText(what, of, done)}</SettingSaid>
}

/** Signs an agent in from anywhere else than Settings, in a window: with
 *  the sign-in going on, if there is one. */
export function SignInModal({ what, of = '', title, onClose }: { what: 'codex' | 'antigravity'; of?: string; title: string; onClose: () => void }) {
  const { begun: b, going, now, done } = useSignIn(what, of, true)
  const [err, setErr] = useState('')
  const [starting, setStarting] = useState(!going)
  const start = () => {
    setErr('')
    setStarting(true)
    beginSignIn(what, of)
      .catch((e) => setErr(ts(String((e as Error).message || e))))
      .finally(() => setStarting(false))
  }
  useEffect(() => {
    if (!going) start()
  }, [])
  // Cancelled: here, or in another window of Collie's.
  const had = useRef(false)
  useEffect(() => {
    if (going) had.current = true
    else if (had.current && !b && !done && !starting) onClose()
  }, [going, b, done])
  const failed = starting ? '' : err || (b?.ended ? endedText(b, now) : '')
  return (
    <Modal title={title} onClose={onClose}>
      {done ? (
        <p class="row gap" role="status">
          <ICheck size={16} /> {doneText(what, of, done)}
        </p>
      ) : failed ? (
        <div class="error-box" role="alert">
          {failed}
        </div>
      ) : b && going ? (
        <>
          <Steps key={b.id} b={b} now={now} foot="modal-actions" />
          <p class="dim small">{t('You can close this window meanwhile: the sign-in goes on, and is here again when you come back.')}</p>
        </>
      ) : (
        <Wait>{t('Starting the sign-in…')}</Wait>
      )}
      {(done || failed) && (
        <div class="modal-actions">
          <button class={cls('btn', done && 'primary')} onClick={onClose}>
            {t('Close')}
          </button>
          {!done && (
            <button class="btn primary" onClick={start}>
              {t('Start again')}
            </button>
          )}
        </div>
      )}
    </Modal>
  )
}

/** A button that opens it. */
export function SignInButton({ what, of = '', label, title, primary, small }: { what: 'codex' | 'antigravity'; of?: string; label: string; title: string; primary?: boolean; small?: boolean }) {
  const [open, setOpen] = useState(false)
  const { going } = useSignIn(what, of)
  return (
    <>
      <button type="button" class={cls('btn', small && 'small', primary && 'primary')} onClick={() => setOpen(true)}>
        {going ? t('Go on signing in') : label}
      </button>
      {open && <SignInModal what={what} of={of} title={title} onClose={() => setOpen(false)} />}
    </>
  )
}
