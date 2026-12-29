import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Agent, Schedule, ScheduleRun } from '../types'
import { api } from '../api'
import { agentAvail, back, clock, go, groupById, homeProject, modes, projectById, projects, reportConvs, reportsTo, route, scheduleById, schedules, sessionById, sessionPrefs, toast, toastError } from '../store'
import { cls, shortMode, spanOf } from '../util'
import { Ago } from './Ago'
import { ProjectPicker, noteProjectUsed, projectItems } from './ProjectPicker'
import { browserTZ, clockIn, defaultTiming, describeCron, describeTiming, fmtWhen, isDone, nextDate, onceAt, pausedPast, timeZones, timingOf, toCron, toOnce, weekday, type Freq, type Timing } from '../schedule'
import { t, ts } from '../i18n'
import { IAlert, IBack, IBell, IBranch, IChat, IChevron, IClock, IEdit, IHome, IPause, IPlay, IPlus, ITrash, Spinner } from './icons'
import { AgentBadge, Segmented, StatusDot, Toggle } from './ui'
import { AgentMissing, agentOptions, projectGroups, useStartChoices } from './NewSession'
import { EffortHint, ModelSelect, effortFor, effortOptions, modelOptions } from './SessionPrefs'
import { useModels } from '../openCodeModels'

/** Schedules: #/schedules (list), #/schedules/new, #/schedules/<id>. */
export function SchedulesPage({ id }: { id?: string }) {
  if (id === 'new') return <NewSchedule />
  if (id) return <ScheduleDetail id={id} />
  return <ScheduleList />
}

const projectName = (pid: string) => {
  const p = projectById.value.get(pid)
  return p ? (p.home ? t('Home') : p.name) : t('(project not available)')
}

const isRunning = (s: Schedule) => !!s.runs?.some((r) => r.status === 'running')

/** What comes next, or why nothing does. */
function nextLabel(s: Schedule): string {
  if (s.once) return onceLabel(s, fmtWhen(onceAt(s), s.tz))
  if (s.paused) return t('Paused')
  if (!s.nextAt) return t('No upcoming run')
  const when = fmtWhen(s.nextAt, s.tz)
  const left = timeLeft(s.nextAt)
  return left ? t('Next: {when} (in {left})', { when, left }) : t('Next: {when}', { when })
}

/** The same of one that runs once, with its time, or without it where that is right above. */
function onceLabel(s: Schedule, when?: string): string {
  if (pausedPast(s, clock.value)) return when ? t('Paused. Its time has passed: {when}', { when }) : t('Paused. Its time has passed.')
  if (s.paused) return when ? t('Paused. Its time: {when}', { when }) : t('Paused')
  if (s.notRun) return when ? t('Didn’t run at {when}', { when }) : t('Didn’t run')
  if (s.waits) return t('Starts when the run before it ends')
  if (!s.nextAt) return isDone(s) ? t('Already run') : t('Running')
  const left = timeLeft(s.nextAt)
  if (!when) return left ? t('Runs in {left}', { left }) : t('Still to run')
  return runsLabel(s.nextAt, s.tz)
}

/** "Runs Mon, 12/28, 12:05 (in 3h)" */
function runsLabel(ms: number, tz: string): string {
  const when = fmtWhen(ms, tz)
  const left = timeLeft(ms)
  return left ? t('Runs {when} (in {left})', { when, left }) : t('Runs {when}', { when })
}

/** "3h", '' from a week up (the date says it). */
const timeLeft = (ms: number) => spanOf(ms - clock.value)

/** A run's state: running runs show their session's. */
function RunDot({ run }: { run: ScheduleRun }) {
  const s = run.sessionId ? sessionById.value.get(run.sessionId) : undefined
  if (run.status === 'running') return <StatusDot status={s?.status || 'starting'} bg={!!s?.tasks?.length} />
  return <span class={cls('run-dot', run.status)} />
}

function ScheduleList() {
  // Those that didn't run first: they wait for me. Those that ran once last, the latest first.
  const [list, done] = useMemo(() => {
    const rank = (s: Schedule) => (s.notRun ? 0 : s.paused ? 2 : 1)
    const ranAt = (s: Schedule) => s.runs?.[0]?.at || s.updatedAt
    return [
      schedules.value.filter((s) => !isDone(s)).sort((a, b) => rank(a) - rank(b) || (a.nextAt || 0) - (b.nextAt || 0)),
      schedules.value.filter(isDone).sort((a, b) => ranAt(b) - ranAt(a)),
    ]
  }, [schedules.value])
  return (
    <div class="page page-pad narrow">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Schedules')}</h1>
        <span class="grow" />
        <button class="btn primary small" onClick={() => go('#/schedules/new')} disabled={!projects.value.length && !homeProject.value}>
          <IPlus size={15} /> {t('New schedule')}
        </button>
      </div>
      <p class="dim small sched-intro">{t('Start an agent with the same instructions at set times, or once at a time you choose. Each run is a new session; a run never starts while the previous one is still going.')}</p>
      <div class="plist">
        {list.map((s) => {
          const last = s.runs?.[0]
          return (
            <a key={s.id} href={`#/schedules/${s.id}`} class={cls('card prow-card sched-card', s.paused && 'paused', s.notRun && 'not-run')}>
              <TimingIcon s={s} size={18} />
              <div class="grow minw0">
                <div class="b ellipsis">{s.title || s.prompt}</div>
                <div class="dim small ellipsis">
                  {s.once ? t('Once') : describeCron(s.cron)} · {projectName(s.projectId)}
                </div>
                <div class={cls('small sched-next', !s.once && 'ellipsis')}>{nextLabel(s)}</div>
                {s.notRun && <div class="small dim sched-why">{ts(s.notRun)}</div>}
              </div>
              {last && !s.notRun && (
                <span class="sched-last" title={runLabel(last)}>
                  <RunDot run={last} />
                </span>
              )}
              <IChevron size={16} />
            </a>
          )
        })}
      </div>
      {done.length > 0 && (
        <>
          <h2 class="sched-h sched-done-h">{t('Already run')}</h2>
          <div class="card run-list">
            {done.map((s) => (
              <DoneRow key={s.id} s={s} />
            ))}
          </div>
        </>
      )}
      {list.length + done.length === 0 && (
        <div class="card sched-empty">
          <p>{t('For example:')}</p>
          <ul>
            <li>{t('Every morning at 9:00, check for dependency updates and open a PR if needed')}</li>
            <li>{t('Every Friday at 18:00, sum up what was merged this week')}</li>
            <li>{t('Tomorrow at 7:00, once, check last night’s deploy')}</li>
          </ul>
          <p class="dim small">{t('You can also ask your Home agent: “every Friday at 6pm, summarize the week”.')}</p>
        </div>
      )}
    </div>
  )
}

const TimingIcon = ({ s, size }: { s: Schedule; size: number }) => (s.notRun ? <IAlert size={size} /> : s.paused ? <IPause size={size} /> : <IClock size={size} />)

/** One that ran, once: how it went, and the way to its session. */
function DoneRow({ s }: { s: Schedule }) {
  const run = s.runs?.[0]
  const session = run?.sessionId ? sessionById.value.get(run.sessionId) : undefined
  return (
    <div class="run-row done-row">
      <a class="done-go" href={`#/schedules/${s.id}`}>
        {run && <RunDot run={run} />}
        <span class="grow minw0">
          <span class="b ellipsis">{s.title || s.prompt}</span>
          <span class="dim small ellipsis">
            {run && (
              <>
                <span class={cls(run.status === 'error' && 'err')}>{runLabel(run)}</span> · {fmtWhen(run.at, s.tz)} ·{' '}
              </>
            )}
            {projectName(s.projectId)}
          </span>
        </span>
      </a>
      {session && (
        <a class="icon-btn" href={`#/s/${session.id}`} title={t('Open session')} aria-label={t('Open the session of “{name}”', { name: s.title || s.prompt.slice(0, 40) })}>
          <IChat size={17} />
        </a>
      )}
    </div>
  )
}

function NewSchedule() {
  return (
    <div class="page page-pad narrow">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('New schedule')}</h1>
      </div>
      <ScheduleForm onDone={(s) => go(`#/schedules/${s.id}`, { replace: true })} />
    </div>
  )
}

function runLabel(r: ScheduleRun): string {
  switch (r.status) {
    case 'running':
      return t('Running')
    case 'ok':
      return t('Succeeded')
    case 'error':
      return t('Failed')
  }
  return t('Skipped')
}

/** Later than this, it wasn't on time (the server's catchUpAfter). */
const LATE = 2 * 60_000

function triggerLabel(r: ScheduleRun, once: boolean): string {
  if (once && r.planned && r.status === 'skipped') return t('Didn’t run')
  if (r.status === 'skipped') return r.count && r.count > 1 ? t('Skipped {n} times', { n: r.count }) : t('Skipped')
  if (r.trigger === 'manual') return t('Run now')
  if (r.trigger === 'catchup') return t('Late run')
  return t('On schedule')
}

function RunRow({ r, tz, once }: { r: ScheduleRun; tz: string; once: boolean }) {
  const s = r.sessionId ? sessionById.value.get(r.sessionId) : undefined
  const note =
    r.trigger === 'catchup' && r.planned
      ? r.missed && r.missed > 1
        ? t('Collie was not running at {when}; {n} planned runs were made up with this one.', { when: fmtWhen(r.planned, tz), n: r.missed })
        : t('Collie was not running at {when}.', { when: fmtWhen(r.planned, tz) })
      : once && r.trigger === 'schedule' && r.sessionId && r.planned && r.at - r.planned > LATE
        ? t('Planned for {when}. It started when the run before it had ended.', { when: fmtWhen(r.planned, tz) })
        : ''
  const body = (
    <>
      <RunDot run={r} />
      <div class="grow minw0">
        <div class="run-top">
          <span class="b">{triggerLabel(r, once)}</span>
          <span class="dim small">{fmtWhen(r.at)}</span>
          <span class="run-ago small">
            <Ago at={r.at} />
          </span>
        </div>
        {r.status !== 'skipped' && <div class={cls('small', r.status === 'error' ? 'err' : 'dim')}>{runLabel(r)}{s && r.status === 'running' && s.status === 'waiting' ? ' · ' + t('Needs your input') : ''}</div>}
        {r.error && <div class="small dim run-err">{ts(r.error)}</div>}
        {note && <div class="small dim">{note}</div>}
        {r.sessionId && !s && <div class="small dim">{t('The session was deleted.')}</div>}
      </div>
      {s && <IChevron size={16} />}
    </>
  )
  return s ? (
    <a class="run-row link" href={`#/s/${s.id}`} title={t('Open session')}>
      {body}
    </a>
  ) : (
    <div class="run-row">{body}</div>
  )
}

function ScheduleDetail({ id }: { id: string }) {
  const s = scheduleById.value.get(id)
  // (Opened at a field: a new time, of one that runs once, or whom it reports to.)
  const [editing, setEditing] = useState<boolean | At>(route.value.query.get('edit') === '1')
  const [busy, setBusy] = useState('')
  if (!s) {
    return (
      <div class="page center-page dim">
        <p>{t('This schedule no longer exists.')}</p>
        <button class="btn" onClick={() => back()}>
          {t('Back')}
        </button>
      </div>
    )
  }
  const act = async (what: string, fn: () => Promise<unknown>) => {
    setBusy(what)
    try {
      await fn()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const runNow = () =>
    act('run', async () => {
      const run = await api<ScheduleRun>('POST', `/api/schedules/${id}/run`)
      toast(s.once && s.nextAt ? t('Started. It still runs at its time too: {when}', { when: fmtWhen(s.nextAt, s.tz) }) : t('Started'))
      if (run.sessionId) go(`#/s/${run.sessionId}`)
    })
  const togglePause = () => act('pause', () => api('PATCH', `/api/schedules/${id}`, { paused: !s.paused }))
  const remove = () => {
    if (!confirm(t('Delete the schedule “{name}”? The sessions it started are kept.', { name: s.title || s.prompt.slice(0, 40) }))) return
    act('delete', async () => {
      await api('DELETE', `/api/schedules/${id}`)
      back()
    })
  }
  const running = isRunning(s)
  // Its one time is over, by a run or without one: another run takes a new time.
  const over = !!s.once && (s.paused ? pausedPast(s, clock.value) : !s.nextAt)
  const p = projectById.value.get(s.projectId)
  const conv = reportsTo(s)
  return (
    <div class="page page-pad narrow">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => (editing ? setEditing(false) : back())} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1 class="ellipsis grow">{editing ? t('Edit schedule') : s.title || t('Schedule')}</h1>
      </div>
      {editing ? (
        <ScheduleForm sc={s} at={editing === true ? undefined : editing} onDone={() => setEditing(false)} />
      ) : (
        <>
          <div class="card sched-summary">
            <div class="sched-when">
              <TimingIcon s={s} size={16} />
              <span class="b">{describeTiming(s)}</span>
              <span class="dim small">{s.tz}</span>
            </div>
            <div class={cls('small', s.paused || s.notRun ? 'warn' : 'dim')}>{s.once ? onceLabel(s) : nextLabel(s)}</div>
            {s.notRun && <div class="small warn">{ts(s.notRun)}</div>}
            {s.paused && s.pausedWhy && <div class="small warn">{ts(s.pausedWhy)}</div>}
            <div class="sched-meta">
              {p?.home && <IHome size={12} />}
              <span>{projectName(s.projectId)}</span>
              <AgentBadge agent={s.agent} small />
              <span class="chip">{shortMode(s.mode)}</span>
              {s.model && <span class="chip">{s.model}</span>}
              {s.effort && <span class="chip">{s.effort === 'default' ? t("Agent's default") : t('Effort {level}', { level: s.effort })}</span>}
              {s.worktree && (
                <span class="chip">
                  <IBranch size={11} /> {t('worktree')}
                </span>
              )}
            </div>
            {conv && (
              <a class="sched-tell" href={`#/s/${conv.id}`}>
                <IBell size={13} />
                <span>{t('Reports to “{title}” in Home', { title: conv.title })}</span>
              </a>
            )}
            {s.tell && !conv && (
              <div class="sched-tell warn">
                <IAlert size={13} />
                <span>{t('Nobody to report to: that Home conversation is archived or gone, or this project is behind another paddock’s wall.')}</span>
                <button class="btn small" onClick={() => setEditing('tell')}>
                  {t('Choose another')}
                </button>
              </div>
            )}
            <div class="sched-prompt">{s.prompt}</div>
          </div>
          <div class="sched-actions">
            <button class="btn primary" onClick={runNow} disabled={!!busy || running} title={running ? t('The previous run is still running') : undefined}>
              {busy === 'run' ? <Spinner size={12} /> : <IPlay size={14} />} {t('Run now')}
            </button>
            {over ? (
              <button class="btn" onClick={() => setEditing('time')} disabled={!!busy}>
                <IClock size={14} /> {t('New time')}
              </button>
            ) : (
              <button class="btn" onClick={togglePause} disabled={!!busy}>
                {s.paused ? <IPlay size={14} /> : <IPause size={14} />} {s.paused ? t('Resume') : t('Pause')}
              </button>
            )}
            <button class="btn" onClick={() => setEditing(true)} disabled={!!busy}>
              <IEdit size={14} /> {t('Edit')}
            </button>
            <button class="btn ghost danger" onClick={remove} disabled={!!busy} aria-label={t('Delete schedule')}>
              <ITrash size={14} />
            </button>
          </div>
          {s.once && (s.nextAt || over) && !isDone(s) && !running && (
            <p class="dim small sched-hint">{over ? t('Run it now, or choose a new time.') : t('Run now starts an extra run: this one still runs at its time.')}</p>
          )}
          <h2 class="sched-h">{t('History')}</h2>
          {s.runs?.length ? (
            <div class="card run-list">
              {s.runs.map((r) => (
                <RunRow key={r.id} r={r} tz={s.tz} once={!!s.once} />
              ))}
            </div>
          ) : (
            <div class="dim small pad">{t('No runs yet.')}</div>
          )}
        </>
      )}
    </div>
  )
}

const FREQS: { value: Freq; label: string }[] = [
  { value: 'once', label: 'Once' },
  { value: 'daily', label: 'Every day' },
  { value: 'weekdays', label: 'Weekdays' },
  { value: 'weekly', label: 'Weekly' },
  { value: 'monthly', label: 'Monthly' },
  { value: 'hourly', label: 'Hourly' },
  { value: 'custom', label: 'Custom (cron)' },
]

// Modes that run without stopping to ask (the rest may wait for the user).
const UNATTENDED = new Set(['auto', 'bypassPermissions', 'dontAsk', 'full'])

/** (So that the time after it still shows.) */
const clipTitle = (s: string) => (s.length > 40 ? s.slice(0, 39) + '…' : s)

const pref = (k: string, d = '') => localStorage.getItem('collie.new.' + k) ?? d

type At = 'time' | 'tell'

/** at: the field it opens at ('time': for one that runs once to run again). */
function ScheduleForm({ sc, at, onDone }: { sc?: Schedule; at?: At; onDone: (s: Schedule) => void }) {
  const newTime = at === 'time'
  const q = route.value.query
  const [projectId, setProjectId] = useState(() => {
    if (sc) return sc.projectId
    const want = q.get('project') || pref('project')
    return projectById.value.has(want) ? want : projects.value[0]?.id || homeProject.value?.id || ''
  })
  const [title, setTitle] = useState(sc?.title || '')
  const [prompt, setPrompt] = useState(sc?.prompt || '')
  const [tz, setTz] = useState(sc?.tz || browserTZ())
  const [timing, setTiming] = useState<Timing>(() => {
    const x = sc ? timingOf(sc) : defaultTiming()
    return newTime ? { ...x, date: nextDate(x.time, tz) } : x
  })
  // A new one starts with the agent a new session in its project would; one
  // being changed keeps its own, whatever its project is changed to.
  const start = useStartChoices(projectId, !!prompt.trim())
  const [own, setOwn] = useState(sc?.agent)
  const agent = own || start.agent
  const [mode, setMode] = useState(sc?.mode || '')
  const [model, setModel] = useState(sc?.model || '')
  const [effort, setEffort] = useState(sc?.effort || '')
  // New schedules work in a copy of their own, as new sessions do.
  const [worktree, setWorktree] = useState(sc ? !!sc.worktree : true)
  const [shared, setShared] = useState(sc ? !!sc.shared : true)
  const [tell, setTell] = useState(sc?.tell || '')
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState<{ times?: number[]; error?: string }>({})
  const ta = useRef<HTMLTextAreaElement>(null)
  const timeAt = useRef<HTMLDivElement>(null)
  const tellAt = useRef<HTMLSelectElement>(null)

  const project = projectById.value.get(projectId)
  // Whom it reports to: nobody in a project they can't be told of. One that
  // is gone stays shown until another is chosen.
  const convs = reportConvs(projectId, sc)
  const lost = !!sc?.tell && tell === sc.tell && projectId === sc.projectId && !convs.some((h) => h.id === tell)
  const conv = lost || convs.some((h) => h.id === tell) ? tell : ''
  const cron = toCron(timing)
  const once = toOnce(timing)
  // The time it had, now over: other changes leave it as it is.
  const spent = !!sc?.once && once === sc.once && tz === sc.tz && !sc.nextAt && (!sc.paused || pausedPast(sc, clock.value))
  const resumes = !!sc?.paused && !!once && (once !== sc.once || tz !== sc.tz)
  const modeList = modes.value[agent] || []
  const effMode = modeList.some((m) => m.id === mode) ? mode : modeList[0]?.id || ''
  // '' follows my defaults at each run; 'default' is the agent's own.
  const mine = sessionPrefs.value.agents[agent] || {}
  const from = useModels(agent, projectId)
  const runs = (m: string) => (m === '' ? mine.model || '' : m === 'default' ? '' : m)
  const yours = (v?: string) => t('Your default ({value})', { value: v || t('Default') })
  const zones = useMemo(() => timeZones(tz), [])

  // When it would run, as the server reads it.
  useEffect(() => {
    if ((!cron && !once) || spent) return setPreview({})
    let stale = false
    const h = setTimeout(() => {
      api<{ times: number[] }>('GET', `/api/schedules/times?${once ? 'once' : 'cron'}=${encodeURIComponent(once || cron)}&tz=${encodeURIComponent(tz)}`)
        .then((r) => !stale && setPreview({ times: r.times }))
        .catch((e) => !stale && setPreview({ error: ts(e instanceof Error ? e.message : String(e)) }))
    }, 250)
    return () => {
      stale = true
      clearTimeout(h)
    }
  }, [cron, once, tz, spent])

  useEffect(() => {
    if (at === 'tell') {
      tellAt.current?.scrollIntoView({ block: 'center' })
      tellAt.current?.focus({ preventScroll: true })
    }
    if (!newTime) return
    timeAt.current?.scrollIntoView({ block: 'center' })
    timeAt.current?.querySelector<HTMLInputElement>('input[type=date]')?.focus({ preventScroll: true })
  }, [])

  useEffect(() => {
    const el = ta.current
    if (el) {
      el.style.height = 'auto'
      el.style.height = Math.min(el.scrollHeight, window.innerHeight * 0.4) + 'px'
    }
  }, [prompt])

  // These were chosen for the agent there was.
  const was = useRef(agent)
  useEffect(() => {
    if (was.current === agent) return
    was.current = agent
    setMode('')
    setModel('')
    setEffort('')
  }, [agent])

  const set = (patch: Partial<Timing>) => setTiming({ ...timing, ...patch })
  const pickFreq = (freq: Freq) =>
    set({
      freq,
      cron: timing.freq === 'custom' ? timing.cron : cron || timing.cron,
      date: timing.date || nextDate(timing.time, tz),
    })
  const canSave = !!project && !!prompt.trim() && !!(cron || once) && !preview.error && !busy

  const save = async (e: Event) => {
    e.preventDefault()
    if (!canSave) return
    setBusy(true)
    try {
      const body = {
        projectId,
        title: title.trim(),
        prompt,
        agent,
        mode: effMode,
        model,
        effort,
        worktree: worktree && !!project?.git,
        shared: project?.ownerGroup ? shared : undefined,
        cron,
        once,
        tz,
        paused: resumes ? false : undefined,
        tell: conv === (sc?.tell || '') ? undefined : conv,
      }
      const out = sc ? await api<Schedule>('PATCH', `/api/schedules/${sc.id}`, body) : await api<Schedule>('POST', '/api/schedules', body)
      noteProjectUsed(projectId)
      onDone(out)
    } catch (err) {
      toastError(err)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form class="card form sched-form" onSubmit={save}>
      <label class="field">
        <span class="field-l">{t('Instructions')}</span>
        <textarea
          ref={ta}
          class="input"
          rows={4}
          value={prompt}
          placeholder={t('e.g. Check for outdated dependencies; if any can be updated safely, update them, run the tests and open a PR.')}
          onInput={(e) => setPrompt((e.target as HTMLTextAreaElement).value)}
        />
        <span class="field-h">{t('Each run starts a new session with these instructions; it does not see earlier runs.')}</span>
      </label>

      <div class="field">
        <span class="field-l" id="sched-project-l">
          {t('Project')}
        </span>
        <ProjectPicker
          items={projectItems({ home: homeProject.value, groups: projectGroups(projects.value) })}
          value={projectId}
          onChange={setProjectId}
          labelledBy="sched-project-l"
          missing={t('(project not available)')}
        />
      </div>

      <div class="field" ref={timeAt}>
        <span class="field-l">{t('When')}</span>
        <div class="chips" role="radiogroup">
          {FREQS.map((f) => (
            <button
              type="button"
              key={f.value}
              role="radio"
              aria-checked={timing.freq === f.value}
              class={cls('chip-opt', timing.freq === f.value && 'on')}
              onClick={() => pickFreq(f.value)}
            >
              {t(f.label)}
            </button>
          ))}
        </div>
        {timing.freq === 'weekly' && (
          <div class="days" role="group" aria-label={t('Days')}>
            {[1, 2, 3, 4, 5, 6, 0].map((d) => {
              const on = timing.days.includes(d)
              return (
                <button
                  type="button"
                  key={d}
                  aria-pressed={on}
                  class={cls('day', on && 'on')}
                  onClick={() => set({ days: on ? timing.days.filter((x) => x !== d) : [...timing.days, d] })}
                >
                  {weekday(d)}
                </button>
              )
            })}
          </div>
        )}
        <div class="row gap wrap sched-time">
          {timing.freq === 'once' && (
            <input
              class="input date"
              type="date"
              required
              min={spent ? undefined : clockIn(clock.value, tz).slice(0, 10)}
              value={timing.date}
              onInput={(e) => set({ date: (e.target as HTMLInputElement).value })}
              aria-label={t('Date')}
            />
          )}
          {timing.freq === 'monthly' && (
            <label class="row gap">
              <span class="dim small">{t('Day')}</span>
              <select class="select" value={timing.dom} onChange={(e) => set({ dom: +(e.target as HTMLSelectElement).value })}>
                {Array.from({ length: 31 }, (_, i) => i + 1).map((d) => (
                  <option key={d} value={d}>
                    {d}
                  </option>
                ))}
              </select>
            </label>
          )}
          {timing.freq !== 'hourly' && timing.freq !== 'custom' && (
            <input class="input time" type="time" required value={timing.time} onInput={(e) => set({ time: (e.target as HTMLInputElement).value })} aria-label={t('Time')} />
          )}
          {timing.freq === 'hourly' && (
            <label class="row gap">
              <span class="dim small">{t('Minutes past the hour')}</span>
              <input class="input num" type="number" min={0} max={59} value={timing.minute} onInput={(e) => set({ minute: Math.min(59, Math.max(0, parseInt((e.target as HTMLInputElement).value, 10) || 0)) })} />
            </label>
          )}
          {timing.freq === 'custom' && (
            <input
              class="input mono grow"
              value={timing.cron}
              placeholder="0 9 * * 1-5"
              autoCapitalize="off"
              autoCorrect="off"
              spellcheck={false}
              onInput={(e) => set({ cron: (e.target as HTMLInputElement).value })}
              aria-label={t('Cron expression')}
            />
          )}
        </div>
        {timing.freq === 'custom' && <span class="field-h">{t('minute hour day-of-month month day-of-week, e.g. “30 8 * * 1-5” for weekdays at 8:30.')}</span>}
        {timing.freq === 'monthly' && timing.dom > 28 && <span class="field-h">{t('Months without that day are skipped.')}</span>}
        <select class="select" value={tz} onChange={(e) => setTz((e.target as HTMLSelectElement).value)} aria-label={t('Time zone')}>
          {zones.map((z) => (
            <option key={z} value={z}>
              {z}
            </option>
          ))}
        </select>
        <div class={cls('sched-preview small', preview.error ? 'err' : 'dim')}>
          {preview.error
            ? preview.error
            : spent
              ? t('This time has passed. Choose a new one to have it run again.')
              : timing.freq === 'once' && !once
                ? t('Choose a date and a time.')
                : !preview.times?.length
                  ? ' '
                  : timing.freq === 'once'
                    ? runsLabel(preview.times[0], tz)
                    : t('Next runs: {times}', { times: preview.times.map((x) => fmtWhen(x, tz)).join(' · ') })}
        </div>
        {resumes && <span class="field-h">{t('It is paused. Saving the new time turns it on again.')}</span>}
      </div>

      <label class="field">
        <span class="field-l">
          {t('Name')} <span class="dim">{t('(optional)')}</span>
        </span>
        <input class="input" value={title} maxLength={100} placeholder={t('Also the title of its sessions')} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
      </label>

      <div class="field">
        <span class="field-l">{t('Agent')}</span>
        <Segmented<Agent>
          class="agents"
          value={agent}
          onChange={sc ? setOwn : start.setAgent}
          options={agentOptions(project)}
        />
        {project && !agentAvail(project, agent) && <AgentMissing project={project} agent={agent} />}
      </div>

      <label class="field">
        <span class="field-l">{t('Permissions')}</span>
        <select class="select" value={effMode} onChange={(e) => setMode((e.target as HTMLSelectElement).value)}>
          {modeList.map((m) => (
            <option key={m.id} value={m.id}>
              {ts(m.label)}
            </option>
          ))}
        </select>
        {effMode && !UNATTENDED.has(effMode) && <span class="field-h warn">{t('Runs start while you may be away; in this mode the agent may stop and wait for your approval.')}</span>}
      </label>

      <div class="field">
        <div class="row gap wrap sched-me">
          <div class="field">
            <span class="field-l">{t('Model')}</span>
            <ModelSelect
              agent={agent}
              value={model}
              onChange={(m) => {
                setModel(m)
                if (effort && effort !== 'default') setEffort(effortFor(from.models, runs(m), effort) || 'default')
              }}
              from={from}
              lead={[
                { value: '', label: yours(modelOptions(from.models, mine.model || '').find((m) => m.id === mine.model)?.label || mine.model) },
                { value: 'default', label: t("Agent's default") },
              ]}
            />
          </div>
          <label class="field">
            <span class="field-l">{t('Effort')}</span>
            <select class="select" value={effort} onChange={(e) => setEffort((e.target as HTMLSelectElement).value)}>
              <option value="">{yours(mine.effort)}</option>
              <option value="default">{t("Agent's default")}</option>
              {effortOptions(agent, from.models, runs(model), effort === 'default' ? '' : effort).map((x) => (
                <option key={x} value={x}>
                  {x}
                </option>
              ))}
            </select>
          </label>
          <EffortHint agent={agent} models={from.models} model={runs(model)} effort={effort === 'default' ? '' : effort} />
        </div>
        <span class="field-h sched-me-h">
          {t('Your default follows what you set for new sessions, at each run.')} <a href="#/settings/behavior?at=new-sessions">{t('Change defaults')}</a>
        </span>
      </div>

      <div class={cls('field', !project?.git && 'muted')}>
        <Toggle
          checked={worktree && !!project?.git}
          disabled={!project?.git}
          onChange={setWorktree}
          label={t('Worktree')}
          hint={project?.git ? t('Each run works on a new branch in its own checkout.') : t('Requires a git repository.')}
        />
      </div>
      {project?.ownerGroup && (
        <div class="field">
          <Toggle
            checked={shared}
            onChange={setShared}
            label={groupById.value.get(project.ownerGroup)?.name ? t('Members of {name} can view', { name: groupById.value.get(project.ownerGroup)!.name }) : t('Members of the group can view')}
            hint={t('Members can view its sessions; only you instruct them. The schedule itself stays yours.')}
          />
        </div>
      )}

      <label class="field">
        <span class="field-l as-is">{t('Home conversation to report to')}</span>
        <select ref={tellAt} class="select" value={conv} onChange={(e) => setTell((e.target as HTMLSelectElement).value)}>
          <option value="">{t('Don’t report')}</option>
          {lost && <option value={tell}>{t('(archived or gone)')}</option>}
          {convs.map((h) => (
            <option key={h.id} value={h.id}>
              {t('{title} · {when}', { title: clipTitle(h.title), when: fmtWhen(h.updatedAt) })}
            </option>
          ))}
        </select>
        {lost ? (
          <span class="field-h warn">{t('Nobody hears how its runs go: choose another conversation.')}</span>
        ) : (
          <span class="field-h">
            {convs.length ? t('Collie tells it how each run went, or that one didn’t start. Home takes one turn for each, which uses your plan.') : t('You have no conversation in Home to choose yet.')}
          </span>
        )}
      </label>

      <div class="modal-actions">
        {sc && (
          <button type="button" class="btn" onClick={() => onDone(sc)}>
            {t('Cancel')}
          </button>
        )}
        <button class="btn primary" type="submit" disabled={!canSave}>
          {busy && <Spinner size={12} />}
          {sc ? t('Save') : t('Create schedule')}
        </button>
      </div>
    </form>
  )
}
