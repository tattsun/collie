import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import type { Check, Project, Session } from '../types'
import { api } from '../api'
import { projectManager, sandbox, toast, toastError } from '../store'
import { cls, duration } from '../util'
import { t, ts } from '../i18n'
import { draftKey, useProjectSave } from '../projectSave'
import { draftOver } from '../settingsDrafts'
import { Ago } from './Ago'
import { ICheck, IDownload, IPlay, IX, Spinner } from './icons'
import { ChangedElsewhere, SaveBar } from './SettingRow'

// Clean check: the project's check command, run on a session's committed
// work in a new container (server: session/checks.go). Shown on the
// session's Changes tab; the command is set in the project's settings.

interface Log {
  text: string
  more?: boolean
}

const short = (commit?: string) => (commit ? commit.slice(0, 7) : '')

/** What a check printed (the end of it), kept up to date while it runs. */
function CheckLog({ sid, c }: { sid: string; c: Check }) {
  const [out, setOut] = useState<Log | null>(null)
  const [err, setErr] = useState('')
  const pre = useRef<HTMLPreElement>(null)
  const stick = useRef(true)
  const running = c.status === 'running'
  useEffect(() => {
    let alive = true
    let timer = 0
    const load = async () => {
      try {
        const o = await api<Log>('GET', `/api/sessions/${sid}/checks/${c.id}/log`)
        if (alive) {
          setOut((prev) => (prev && prev.text === o.text && !!prev.more === !!o.more ? prev : o))
          setErr('')
        }
      } catch (e) {
        if (alive) setErr(ts(e instanceof Error ? e.message : String(e)))
      }
      if (alive && running) timer = window.setTimeout(load, document.hidden ? 6000 : 2000)
    }
    load()
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [sid, c.id, running])
  useLayoutEffect(() => {
    const el = pre.current
    if (el && stick.current) el.scrollTop = el.scrollHeight
  }, [out])
  const onScroll = () => {
    const el = pre.current
    if (el) stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
  }
  return (
    <div class="task-out check-out">
      {out === null && !err ? (
        <div class="task-out-note">{t('Loading…')}</div>
      ) : out && out.text.trim() ? (
        <pre ref={pre} class="task-out-text" onScroll={onScroll}>
          {out.text}
        </pre>
      ) : (
        !err && <div class="task-out-note">{running ? t('No output yet') : t('It printed nothing.')}</div>
      )}
      {err && <div class="task-out-note err">{err}</div>}
      <div class="task-out-foot">
        {out?.more && <span>{t('Only the last 64 KB')}</span>}
        <span class="grow" />
        {!running && out?.text.trim() && (
          <a class="link-btn" href={`/api/sessions/${sid}/checks/${c.id}/log?download=1`} download>
            <IDownload size={12} /> {t('Download the log')}
          </a>
        )}
      </div>
    </div>
  )
}

function useTick(on: boolean) {
  const [, tick] = useState(0)
  useEffect(() => {
    if (!on) return
    const h = setInterval(() => tick((x) => x + 1), 1000)
    return () => clearInterval(h)
  }, [on])
}

/** How a check went, in a few words. */
function outcome(c: Check): string {
  switch (c.status) {
    case 'running':
      return t('Running')
    case 'passed':
      return t('Passed')
    case 'failed':
      return t('Failed (exit code {code})', { code: c.exit ?? '' })
    default:
      // (the server's words for these: session/checks.go)
      if (c.error === 'stopped') return t('Stopped')
      if (c.error === 'it took longer than 30 minutes') return t('Timed out')
      if (c.error === 'Collie restarted while it ran') return t('Interrupted')
      return t('Could not run')
  }
}

function CheckRow({ s, c, latest, own, command }: { s: Session; c: Check; latest: boolean; own: boolean; command: string }) {
  const [open, setOpen] = useState(latest && c.status !== 'passed')
  const [stopping, setStopping] = useState(false)
  // A newer run takes the place of this one's log.
  useEffect(() => {
    if (!latest) setOpen(false)
  }, [latest])
  const running = c.status === 'running'
  useTick(running)
  const took = running ? Math.max(1000, Date.now() - c.startedAt) : c.endedAt ? c.endedAt - c.startedAt : 0
  const stop = async () => {
    setStopping(true)
    try {
      await api('POST', `/api/sessions/${s.id}/checks/${c.id}/stop`)
    } catch (e) {
      toastError(e)
    } finally {
      setStopping(false)
    }
  }
  return (
    <div class={cls('check', 'check-' + c.status, latest && 'latest')}>
      <div class="check-line">
        <span class="check-mark" aria-hidden="true">
          {running ? <Spinner size={12} /> : c.status === 'passed' ? <ICheck size={13} /> : <IX size={13} />}
        </span>
        <span class="check-outcome">{outcome(c)}</span>
        <span class="dim small check-meta">
          <Ago at={c.endedAt || c.startedAt} says={(ago) => [short(c.commit), duration(took), !running && ago].filter(Boolean).join(' · ')} />
        </span>
        <span class="grow" />
        {running && own && (
          <button class="btn small" onClick={stop} disabled={stopping}>
            {stopping && <Spinner size={12} />} {t('Stop')}
          </button>
        )}
        <button class="link-btn" onClick={() => setOpen(!open)} aria-expanded={open}>
          {open ? t('Hide log') : t('Show log')}
        </button>
      </div>
      {c.status === 'error' && c.error !== 'stopped' && c.error && <div class="check-err small">{ts(c.error)}</div>}
      {c.command !== command && <div class="dim small mono check-cmd">{c.command}</div>}
      {open && <CheckLog sid={s.id} c={c} />}
    </div>
  )
}

/** The Changes tab's clean check: run the project's check command on the
 *  session's committed work, and how its latest runs went. */
export function CheckPanel({ s, p, own }: { s: Session; p?: Project; own: boolean }) {
  const [busy, setBusy] = useState(false)
  if (!p || !p.git || p.home) return null
  const checks = s.checks || []
  const command = p.checkCommand || ''
  const podman = sandbox.value.available
  if (!checks.length && (!podman || !command)) {
    if (!podman || !projectManager(p)) return null
    return (
      <div class="check-hint dim small">
        {t('To check this session’s committed work in a clean container, set a check command in the project’s settings.')}{' '}
        <a href={`#/p/${p.id}/settings`}>{t('Project settings')}</a>
      </div>
    )
  }
  const running = checks.some((c) => c.status === 'running')
  const run = async () => {
    setBusy(true)
    try {
      await api('POST', `/api/sessions/${s.id}/checks`)
      toast(t('Check started'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="check-panel">
      <div class="check-head">
        <div class="grow check-title">
          <strong>{t('Clean check')}</strong>
          {command && <code class="check-command">{command}</code>}
        </div>
        {own && command && podman && (
          <button class="btn small primary" onClick={run} disabled={busy || running}>
            {busy ? <Spinner size={12} /> : <IPlay size={12} />} {checks.length ? t('Run again') : t('Run check')}
          </button>
        )}
      </div>
      {!checks.length && (
        <p class="dim small check-about">
          {t('Runs the command on this session’s committed work in a new container: a fresh clone with the project’s image and limits, without the agent’s files, its accounts or the project’s secrets. Uncommitted changes are not included.')}
        </p>
      )}
      {checks.map((c, i) => (
        <CheckRow key={c.id} s={s} c={c} latest={i === 0} own={own} command={command} />
      ))}
    </section>
  )
}

/** On a project's Settings: the command that checks a session's committed
 *  work, set by those who manage it. */
export function ProjectCheck({ p }: { p: Project }) {
  const saved = p.checkCommand || ''
  const d = draftOver(draftKey(p, 'check'), saved)
  const { busy, save } = useProjectSave(p)
  const dirty = d.value.trim() !== saved
  const put = async (was: string) => {
    const typed = d.value
    if ((await save({ checkCommand: typed.trim() }, { checkCommand: was }, t('Saved'))) === 'saved') d.done(typed, typed.trim())
  }
  return (
    <>
      <p class="dim small">
        {t('A shell command that checks a session’s committed work, such as its tests. Run it from a session’s Changes tab. It runs in a new container: a fresh clone of the session’s branch, with the project’s image and limits, without the agents’ files, anyone’s accounts or the project’s secrets.')}{' '}
        {p.network === 'allowlist' ? t('This project’s containers reach only allowed hosts, so the check has no network.') : t('It can reach the internet, as the project’s containers do.')}
      </p>
      {projectManager(p) ? (
        <form
          class="col gap"
          onSubmit={(e) => {
            e.preventDefault()
            if (dirty) void put(d.was)
          }}
        >
          <label class="field">
            <span class="field-l">{t('Check command')}</span>
            <input class="input mono" value={d.value} placeholder="npm ci && npm test" maxLength={2000} autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck={false} onInput={(e) => d.set((e.target as HTMLInputElement).value)} />
          </label>
          {d.changed && !busy ? <ChangedElsewhere now={saved || t('Empty')} busy={busy} onTake={d.drop} onSave={() => void put(saved)} /> : <SaveBar dirty={dirty} busy={busy} onDrop={d.drop} />}
        </form>
      ) : saved ? (
        <p class="small">
          <code>{saved}</code>
        </p>
      ) : (
        <p class="dim small">{t('None set. The project’s owner can set one.')}</p>
      )}
    </>
  )
}
