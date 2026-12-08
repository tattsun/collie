// First steps for a new member: what to set up before the first session,
// at the top of the list until done or put away (Account menu → Getting
// started brings it back).
import { signal } from '@preact/signals'
import { useEffect, useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { inMacApp } from '../macapp'
import { pushBlock, setNotify } from '../notify'
import { claudeMissing, desktop, go, groups, homeProject, me, notifyEnabled, passkeyCount, pushID, sandbox, sessions, toastError } from '../store'
import { cls } from '../util'
import { IAlert, ICheck, IChevron, IX } from './icons'

const key = () => 'collie.start.' + (me.value?.id || '')
/** 'hidden': put away; 'closed': folded to its title line; 'open'; '':
 *  not chosen (open, or folded for someone who has sessions already). */
export const checklistState = signal<string>('')
function load() {
  checklistState.value = localStorage.getItem(key()) || ''
}
function save(v: string) {
  checklistState.value = v
  if (v) localStorage.setItem(key(), v)
  else localStorage.removeItem(key())
}
/** Shows the checklist again (Account menu). */
export function showChecklist() {
  save('open')
  go('#/')
}

interface Step {
  key: string
  done: boolean
  label: string
  hint?: string
  href?: string
  action?: { label: string; run: () => Promise<unknown> | void }
}

export function Checklist() {
  const [accounts, setAccounts] = useState<number | null>(null)
  // Only offered when this Collie has "Connect GitHub" (and an admin set it up).
  const [github, setGithub] = useState<{ connected: boolean } | null>(null)
  const [busy, setBusy] = useState(false)
  const uid = me.value?.id
  useEffect(load, [uid])
  // Account changes reach the page as a new claudeMissing: count again.
  useEffect(() => {
    if (checklistState.value === 'hidden') return
    api<{ claudeAccounts: number }>('GET', '/api/me')
      .then((d) => setAccounts(d.claudeAccounts || 0))
      .catch(() => {})
  }, [uid, claudeMissing.value, checklistState.value === 'hidden'])
  useEffect(() => {
    if (checklistState.value === 'hidden') return
    api<{ app?: unknown; conn?: { broken?: boolean } }>('GET', '/api/me/github')
      .then((g) => setGithub(g.app ? { connected: !!g.conn && !g.conn.broken } : null))
      .catch(() => setGithub(null))
  }, [uid, checklistState.value === 'hidden'])

  if (!me.value || checklistState.value === 'hidden') return null
  const home = homeProject.value
  // Set up for me some other way (a key in the server's environment…).
  const claudeElsewhere = sandbox.value.available ? !!home && !claudeMissing.value.includes(home.id) : !!me.value.admin
  const block = pushBlock()
  const myGroups = groups.value.filter((g) => g.myRole)
  const steps: Step[] = [
    // (The desktop app signs its one user in by itself.)
    ...(desktop.value ? [] : [{ key: 'passkey', done: passkeyCount.value > 0, label: t('Create a passkey'), href: '#/account' }]),
    {
      key: 'claude',
      done: (accounts || 0) > 0 || claudeElsewhere,
      label: t('Connect your Claude account'),
      hint: t('Your agents work on your own account: a paid Claude plan (Pro, Max, Ultra, Team or Enterprise), or an API key or Bedrock from your company.'),
      href: '#/account/agents',
    },
    ...(github
      ? [{ key: 'github', done: github.connected, label: t('Connect GitHub'), hint: t('So agents can push branches and open pull requests as you.'), href: '#/account/agents' }]
      : []),
    {
      key: 'notify',
      done: notifyEnabled.value && (inMacApp || !!pushID.value || !!block),
      label: t('Turn on notifications'),
      hint:
        block === 'ios-install'
          ? t('On iPhone, add Collie to the Home Screen first (Share → Add to Home Screen) and open it from there. Then turn notifications on.')
          : inMacApp
            ? t('Hear when an agent needs you or finishes, also while the window is closed.')
            : t('Hear when an agent needs you or finishes, also while Collie is closed.'),
      ...(block === 'ios-install' || block === 'ios-old' ? { href: '#/account' } : { action: { label: t('Turn on'), run: () => setNotify(true) } }),
    },
    ...(desktop.value
      ? []
      : [
          {
            key: 'groups',
            done: myGroups.length > 0,
            label: t('Check your groups'),
            hint: myGroups.length
              ? t('You are in {names}. Their projects and shared sessions are in your lists.', { names: myGroups.map((g) => g.name).join(', ') })
              : t('You are not in a group yet. Ask an admin to add you to your team’s group.'),
            href: '#/groups',
          },
        ]),
    ...(home
      ? [
          {
            key: 'home',
            done: sessions.value.some((s) => s.projectId === home.id),
            label: t('Try Home'),
            hint: t('Ask it anything, such as “What is everyone working on?”'),
            href: `#/new?project=${home.id}`,
          },
        ]
      : []),
  ]
  const left = steps.filter((s) => !s.done).length
  if (accounts === null) return null
  if (!left) return null
  // Someone who already works here sees it folded until they open it.
  const veteran = sessions.value.some((s) => s.owner === me.value?.id && s.projectId !== home?.id)
  const closed = checklistState.value === 'closed' || (veteran && checklistState.value !== 'open')
  const run = async (s: Step) => {
    setBusy(true)
    try {
      await s.action!.run()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class={cls('checklist', closed && 'closed')} aria-label={t('Getting started')}>
      <div class="cl-head">
        <button class="cl-toggle" onClick={() => save(closed ? 'open' : 'closed')} aria-expanded={!closed}>
          <IChevron size={12} class="chev" />
          <b>{t('Getting started')}</b>
          <span class="dim small">{t('{done} of {n} done', { done: steps.length - left, n: steps.length })}</span>
        </button>
        <button class="icon-btn" onClick={() => save('hidden')} aria-label={t('Hide')} title={t('Hide (Account menu → Getting started shows it again)')}>
          <IX size={14} />
        </button>
      </div>
      {!closed && (
        <ol class="cl-steps">
          {steps.map((s) => (
            <li key={s.key} class={cls('cl-step', s.done && 'done')}>
              <span class="cl-mark">{s.done && <ICheck size={11} />}</span>
              <div class="cl-main">
                {s.href && !s.done ? (
                  <a href={s.href} class="cl-label">
                    {s.label}
                  </a>
                ) : (
                  <span class="cl-label">{s.label}</span>
                )}
                {!s.done && s.hint && <span class="cl-hint">{s.hint}</span>}
                {!s.done && s.action && (
                  <button class="btn small" disabled={busy} onClick={() => run(s)}>
                    {s.action.label}
                  </button>
                )}
              </div>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

/** In place of sending, where my Claude agents would find no account (see
 *  claudeMissing): a link to set one up. sendAnyway is for accounts made
 *  some way Collie can't see (a key built into the agent image…). */
export function ClaudeAccountNeeded({ sendAnyway }: { sendAnyway?: () => void }) {
  return (
    <div class="need-account" role="alert">
      <IAlert size={16} />
      <div class="na-main">
        <b>{t('Connect your Claude account first')}</b>
        <span>{t('Agents run on your own Claude account. None is set up for this project yet, so a message would only fail.')}</span>
        <div class="row gap wrap">
          <a class="btn primary small" href="#/account/agents">
            {t('Set up an account')}
          </a>
          {sendAnyway && (
            <button class="link-btn small" onClick={sendAnyway}>
              {t('Set up some other way? Send anyway')}
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
