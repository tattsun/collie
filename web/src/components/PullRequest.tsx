import { useState } from 'preact/hooks'
import type { PullCheck, PullRequest, Session } from '../types'
import { api } from '../api'
import { toast, toastError } from '../store'
import { clockTime, cls } from '../util'
import { t } from '../i18n'
import { IAlert, ICheck, IChevron, IClock, IMerge, IPull, IStop, IX, Spinner } from './icons'

// The pull request of a session's branch on GitHub (server:
// session/pulls.go): a line under the tabs, and a mark in the session list.
// Only the session's owner is sent it, as it was read with their access.
// Its title and its checks' names are other people's words.

/** The pull request to show. One that is still open isn't followed once
 *  the session is archived or its worktree gone: nothing old is shown. */
const shownPull = (s: Session): PullRequest | undefined => (s.pr && (s.pr.state !== 'open' || (!s.archived && !s.worktreeRemoved)) ? s.pr : undefined)

/** What matters most about it, for its mark in the list. */
type Standing = 'merged' | 'closed' | 'failed' | 'conflict' | 'changes' | 'running' | 'passed' | 'open'
function standing(pr: PullRequest): Standing {
  if (pr.state !== 'open') return pr.state
  if (pr.failed) return 'failed'
  if (pr.conflict) return 'conflict'
  if (pr.review === 'changes') return 'changes'
  if (pr.running) return 'running'
  return pr.passed && !pr.stopped ? 'passed' : 'open'
}

/** Everything the line says, in words, for the list's mark. */
function inWords(pr: PullRequest): string {
  const facts = [
    pr.state === 'merged' ? t('Merged') : pr.state === 'closed' ? t('Closed without merging') : pr.draft ? t('Draft') : '',
    pr.failed ? t('{n} failed', { n: pr.failed }) : '',
    pr.running ? t('{n} running', { n: pr.running }) : '',
    pr.stopped ? t('{n} stopped', { n: pr.stopped }) : '',
    pr.passed ? t('{n} passed', { n: pr.passed }) : '',
    pr.conflict ? t('Conflicts') : '',
    reviewText(pr),
  ].filter(Boolean)
  return t('Pull request #{n}', { n: pr.number }) + (facts.length ? ': ' + facts.join(', ') : '')
}

function reviewText(pr: PullRequest): string {
  if (pr.review === 'changes') return t('Changes requested')
  if (pr.review === 'approved') return t('Review approved')
  return pr.review === 'required' ? t('Review required') : ''
}

/** In a list row: that it has a pull request, and how that stands. */
export function PullMark({ s }: { s: Session }) {
  const pr = shownPull(s)
  if (!pr) return null
  const is = standing(pr)
  const words = inWords(pr)
  return (
    <span class={cls('srow-pull', 'is-' + is)} role="img" title={words} aria-label={words}>
      {is === 'merged' ? <IMerge size={12} /> : <IPull size={12} />}
      {is === 'failed' ? (
        <IX size={10} />
      ) : is === 'closed' ? (
        <IStop size={10} />
      ) : is === 'conflict' || is === 'changes' ? (
        <IAlert size={10} />
      ) : is === 'running' ? (
        <IClock size={10} />
      ) : is === 'passed' ? (
        <ICheck size={10} />
      ) : null}
    </span>
  )
}

function CheckLine({ c }: { c: PullCheck }) {
  return (
    <li class={'pull-check is-' + c.state}>
      <span class="pull-check-mark" aria-hidden="true">
        {c.state === 'failed' ? <IX size={12} /> : c.state === 'running' ? <Spinner size={11} /> : <IStop size={11} />}
      </span>
      {c.url ? (
        <a href={c.url} target="_blank" rel="noopener noreferrer">
          {c.name}
        </a>
      ) : (
        <span>{c.name}</span>
      )}
      <span class="dim small">{c.state === 'failed' ? t('Failed') : c.state === 'running' ? t('Running') : t('Stopped')}</span>
    </li>
  )
}

/** Why nothing can be sent while the session waits for its owner: the
 *  agents take a message then as a no to what they asked. */
function AnswerFirst() {
  return (
    <span id="pull-waits" class="pull-waits">
      {t('Answer its request first: a message now would decline it.')}
    </span>
  )
}

/** What the line has no room for. */
function PullAbout({ pr, send, waits }: { pr: PullRequest; send?: () => void; waits: boolean }) {
  const open = pr.state === 'open'
  const checks = pr.checks || []
  const more = (pr.failed || 0) + (pr.running || 0) + (pr.stopped || 0) - checks.length
  return (
    <div class="pull-about">
      {pr.title && <p class="pull-title">{pr.title}</p>}
      {pr.conflict && <p>{t('It conflicts with {base} and can’t be merged as it is.', { base: pr.base || '' })}</p>}
      {checks.length > 0 && (
        <ul class="pull-checks">
          {checks.map((c, i) => (
            <CheckLine key={i} c={c} />
          ))}
          {more > 0 && <li class="dim small">{t('and {n} more', { n: more })}</li>}
        </ul>
      )}
      {open && pr.noChecks && (
        <p class="dim small">{t('The GitHub token used in this project can’t read its checks. It needs read access to Checks and Commit statuses, or to Actions.')}</p>
      )}
      {open && !pr.noChecks && !(pr.passed || pr.failed || pr.running || pr.stopped) && <p class="dim small">{t('Its latest commit has no checks.')}</p>}
      {!!pr.uncounted && <p class="dim small">{t('It has {n} more checks, which Collie doesn’t count.', { n: pr.uncounted })}</p>}
      {!!pr.others && <p class="dim small">{t('This branch has {n} more open pull requests.', { n: pr.others })}</p>}
      {pr.stale && (
        <p class="dim small">
          {pr.stale === 'limit'
            ? t('Collie stopped asking GitHub for now: the rest of this hour’s API requests is left to your agents.')
            : t('GitHub can’t be reached for now. Collie keeps trying.')}
        </p>
      )}
      {!!pr.failed && (
        <p class="dim small">
          {t('“Send to agent” sends the failed checks’ names and links, and the last lines of their logs, as your message.')}{' '}
          {pr.sent && send && (
            <>
              <button type="button" class="link-btn" onClick={send} disabled={waits} aria-describedby={waits ? 'pull-waits' : undefined}>
                {t('Send again')}
              </button>{' '}
              {waits && <AnswerFirst />}
            </>
          )}
        </p>
      )}
    </div>
  )
}

/** Under a session's tabs: its pull request in a line, which opens. */
export function PullBar({ s }: { s: Session }) {
  const [open, setOpen] = useState(false)
  const [sending, setSending] = useState(false)
  const pr = shownPull(s)
  if (!pr) return null
  const review = reviewText(pr)
  const waits = s.status === 'waiting'
  const send = async () => {
    setSending(true)
    try {
      await api('POST', `/api/sessions/${s.id}/pr/send-failed`)
      toast(t('Sent to the agent'))
    } catch (e) {
      toastError(e)
    } finally {
      setSending(false)
    }
  }
  const counts = (
    <>
      {!!pr.running && (
        <span>
          <Spinner size={11} /> {t('{n} running', { n: pr.running })}
        </span>
      )}
      {!!pr.stopped && <span>{t('{n} stopped', { n: pr.stopped })}</span>}
      {!!pr.passed && (
        <span class={cls(!pr.failed && !pr.running && !pr.stopped && 'pull-passed')}>
          <ICheck size={12} /> {t('{n} passed', { n: pr.passed })}
        </span>
      )}
    </>
  )
  return (
    <section class="pull" aria-label={t('Pull request #{n}', { n: pr.number })}>
      <div class="pull-line">
        <a class="pull-num" href={pr.url} target="_blank" rel="noopener noreferrer" title={t('Open on GitHub')}>
          {pr.state === 'merged' ? <IMerge size={14} /> : <IPull size={14} />}#{pr.number}
        </a>
        <span class="pull-facts">
          {pr.state === 'merged' && <span>{pr.base ? t('Merged into {base}', { base: pr.base }) : t('Merged')}</span>}
          {pr.state === 'closed' && <span>{t('Closed without merging')}</span>}
          {pr.draft && pr.state === 'open' && <span>{t('Draft')}</span>}
          {!!pr.failed && (
            <span class="pull-failed">
              <IX size={12} /> {t('{n} failed', { n: pr.failed })}
            </span>
          )}
          {!pr.failed && counts}
          {pr.conflict && (
            <span class="pull-warn">
              <IAlert size={12} /> {t('Conflicts')}
            </span>
          )}
          {review && <span class={cls(pr.review === 'changes' && 'pull-warn', pr.review === 'approved' && 'pull-passed')}>{review}</span>}
          {pr.stale && !!pr.asOf && <span>{t('as of {time}', { time: clockTime(pr.asOf) })}</span>}
        </span>
        {!!pr.failed && (
          // On a phone, a line of its own.
          <div class="pull-send">
            <span class="pull-facts">{counts}</span>
            {pr.sent && !sending ? (
              <span class="pull-sent">
                <ICheck size={12} /> {t('Sent to agent')}
              </span>
            ) : (
              <button type="button" class="btn small" onClick={send} disabled={sending || waits} aria-describedby={waits ? 'pull-waits' : undefined}>
                {sending && <Spinner size={12} />} {t('Send to agent')}
              </button>
            )}
            {!pr.sent && waits && <AnswerFirst />}
          </div>
        )}
        <button type="button" class="icon-btn pull-more" aria-expanded={open} aria-label={open ? t('Hide details') : t('Show details')} onClick={() => setOpen(!open)}>
          <IChevron size={14} class="chev" />
        </button>
      </div>
      {open && <PullAbout pr={pr} send={sending ? undefined : send} waits={waits} />}
    </section>
  )
}
