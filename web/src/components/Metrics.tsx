// The server's metrics: how loaded the machine is and how much Collie is
// used, over the last hour to the last 30 days. Admins see them under
// Admin → Metrics, with who is using what and the disks, and may let
// everyone see them; everyone else then sees them at #/metrics. When the
// server shows projects from other servers, a list of the servers comes
// first, and picking one shows its metrics.
import { Fragment } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { lang, t } from '../i18n'
import { back, me, metricsPublic, toastError, userById } from '../store'
import type { DiskUsage } from '../types'
import { cls } from '../util'
import { bytes, DiskBar } from './Ops'
import { Segmented, Toggle } from './ui'
import { IBack, Spinner } from './icons'

type Range = '1h' | '24h' | '7d' | '30d'
type Vals = Record<string, number | null | undefined>

interface Host {
  cpus: number
  mem?: number
  swap?: number
}

interface Columns {
  step: number
  t: number[]
  avg: Record<string, (number | null)[]>
  max: Record<string, (number | null)[]>
}

interface Person {
  id: string
  name?: string
  online?: boolean
  working?: number
  waiting?: number
  containers?: number
}

interface ServerLine {
  id: string
  name?: string
  at?: number
  host?: Host
  now?: Vals
  offline?: boolean
  error?: string
}

interface Metrics {
  range: string
  at?: number
  host?: Host
  now?: Vals
  series?: Columns
  people?: Person[]
  disks?: DiskUsage[]
  public?: boolean
  servers?: ServerLine[]
  server?: string
  offline?: boolean
  error?: string
}

const RANGES: Range[] = ['1h', '24h', '7d', '30d']
const SPAN: Record<Range, number> = { '1h': 3600e3, '24h': 86400e3, '7d': 7 * 86400e3, '30d': 30 * 86400e3 }
const rangeLabel = (r: Range) => ({ '1h': t('1 hour'), '24h': t('24 hours'), '7d': t('7 days'), '30d': t('30 days') })[r]
const RANGE_KEY = 'collie.metricsRange'

const num = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v)
const pct = (v: number) => (v < 10 && v > 0 ? v.toFixed(1) : String(Math.round(v))) + '%'
const count = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1))
const rate = (v: number) => bytes(Math.round(v)) + '/s'

/** The metrics of this server (server '') or another, kept fresh: every
 *  10 seconds over the last hour, every minute over longer ranges. A
 *  server that is gone calls gone. */
function useMetrics(range: Range, server: string, gone: () => void) {
  const [d, setD] = useState<Metrics | null>(null)
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let live = true
    let failing = false
    setLoading(true)
    const q = `/api/metrics?range=${range}${server ? '&server=' + encodeURIComponent(server) : ''}`
    const load = () => {
      if (document.hidden) return
      api<Metrics>('GET', q)
        .then((x) => {
          if (!live) return
          failing = false
          setD(x)
          setErr('')
          setLoading(false)
        })
        .catch((e) => {
          if (!live) return
          setLoading(false)
          if (e instanceof ApiError && e.status === 404 && server) gone()
          else if (e instanceof ApiError && (e.status === 403 || e.status === 404)) {
            // (no longer let see them: what was shown goes)
            setD(null)
            setErr(e.message)
          } else if (!failing) {
            // (once, not at every refresh while the server is away)
            failing = true
            toastError(e)
          }
        })
    }
    load()
    const iv = setInterval(load, range === '1h' ? 10_000 : 60_000)
    document.addEventListener('visibilitychange', load)
    return () => {
      live = false
      clearInterval(iv)
      document.removeEventListener('visibilitychange', load)
    }
  }, [range, server])
  return { d, err, loading }
}

/** #/metrics: the metrics for everyone an admin lets see them. */
export function MetricsPage() {
  return (
    <div class="page page-pad">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Server metrics')}</h1>
      </div>
      <MetricsView />
    </div>
  )
}

/** The metrics; with admin, also the setting of who sees them. */
export function MetricsView({ admin }: { admin?: boolean }) {
  const [range, setRange] = useState<Range>(() => {
    const r = localStorage.getItem(RANGE_KEY) as Range
    return RANGES.includes(r) ? r : '24h'
  })
  const [server, setServer] = useState('')
  const { d, err, loading } = useMetrics(range, server, () => setServer(''))
  const pick = (r: Range) => {
    setRange(r)
    localStorage.setItem(RANGE_KEY, r)
  }
  if (err) return <div class="card dim">{err}</div>
  if (!d) return <Spinner />
  // While another range or server loads, the last one stays, faded.
  const stale = loading || d.range !== range || (d.server || '') !== server
  const servers = d.servers || []
  const name = server ? servers.find((s) => s.id === server)?.name || server : ''
  return (
    <div class="col gap-l metrics">
      <div class="row gap wrap">
        <Segmented<Range> class="m-range" value={range} onChange={pick} options={RANGES.map((r) => ({ value: r, label: rangeLabel(r) }))} />
        {stale && <Spinner size={14} />}
      </div>
      {servers.length > 0 && <ServerList list={servers} picked={server} onPick={setServer} />}
      {servers.length > 0 && <h3 class="m-server-name">{name || t('This server')}</h3>}
      {d.offline || d.error ? (
        <div class="card dim">{d.offline ? t('{name} is offline. Its metrics show once it is back.', { name }) : t('{name} didn’t answer: {error}', { name, error: d.error || '' })}</div>
      ) : (
        <div class={cls('col gap-l', stale && 'm-stale')}>
          <Charts d={d} range={RANGES.find((r) => r === d.range) || range} />
          {d.people && <People list={d.people} />}
          {d.disks && d.disks.length > 0 && <Disks list={d.disks} />}
        </div>
      )}
      {admin && <WhoSees />}
    </div>
  )
}

/** The servers, each with its latest numbers: pick one to see its metrics. */
function ServerList({ list, picked, onPick }: { list: ServerLine[]; picked: string; onPick: (id: string) => void }) {
  return (
    <section class="card col gap-s">
      <h3>{t('Servers')}</h3>
      <div class="m-servers">
        {list.map((s) => {
          const n = s.now || {}
          const mem = num(n.mem) && s.host?.mem ? (n.mem / s.host.mem) * 100 : null
          return (
            <button key={s.id} type="button" class={cls('m-srow', s.id === picked && 'on')} aria-pressed={s.id === picked} onClick={() => onPick(s.id)}>
              <span class="m-sname">
                {s.id ? s.name || s.id : t('This server')}
                {s.offline && <span class="dim small">{' · ' + t('offline')}</span>}
                {!s.offline && s.error && <span class="warn small">{' · ' + t('no answer')}</span>}
              </span>
              {!s.offline && !s.error && (
                <>
                  <Meter label={t('CPU')} v={n.cpu} />
                  <Meter label={t('Memory')} v={mem} />
                  <Meter label={t('Disk')} v={n.disk} />
                  <span class="m-sagents small">{num(n.working) ? t('{n} at work', { n: n.working }) : ''}</span>
                </>
              )}
            </button>
          )
        })}
      </div>
    </section>
  )
}

function Meter({ label, v }: { label: string; v: number | null | undefined }) {
  if (!num(v)) return <span class="m-meter dim small">{label} –</span>
  return (
    <span class="m-meter small">
      <span class="m-meter-l">
        {label} <b>{pct(v)}</b>
      </span>
      <span class={cls('ubar', v >= 90 ? 'hi' : v >= 75 && 'mid')}>
        <i style={{ width: `${Math.min(100, v)}%` }} />
      </span>
    </span>
  )
}

interface ChartDef {
  key: string
  title: string
  /** The number in the card's head, and what goes under it. */
  value: string
  sub?: string
  series: { key: string; label: string; color: string }[]
  fmt: (v: number) => string
  /** The top of the scale (unset: from the data). */
  top?: number
  /** Round the scale to whole numbers. */
  whole?: boolean
}

function Charts({ d, range }: { d: Metrics; range: Range }) {
  const n = d.now || {}
  const host = d.host || { cpus: 0 }
  const dash = '–'
  const defs: ChartDef[] = [
    {
      key: 'cpu',
      title: t('CPU'),
      value: num(n.cpu) ? pct(n.cpu) : dash,
      sub: num(n.load) ? t('load {load} on {n} cores', { load: n.load.toFixed(2), n: host.cpus }) : t('{n} cores', { n: host.cpus }),
      series: [{ key: 'cpu', label: t('CPU'), color: 'var(--blue)' }],
      fmt: pct,
      top: 100,
    },
    {
      key: 'mem',
      title: t('Memory'),
      value: num(n.mem) && host.mem ? pct((n.mem / host.mem) * 100) : dash,
      sub: num(n.mem) && host.mem ? t('{used} of {total}', { used: bytes(n.mem), total: bytes(host.mem) }) + (host.swap && num(n.swap) && n.swap > 0 ? ' · ' + t('swap {used}', { used: bytes(n.swap) }) : '') : undefined,
      series: [{ key: 'mem', label: t('In use'), color: 'var(--blue)' }],
      fmt: (v) => bytes(Math.round(v)),
      top: host.mem,
    },
    {
      key: 'disk',
      title: t('Disk'),
      value: num(n.disk) ? pct(n.disk) : dash,
      sub: t('the fullest disk Collie uses'),
      series: [{ key: 'disk', label: t('Used'), color: 'var(--blue)' }],
      fmt: pct,
      top: 100,
    },
    {
      key: 'net',
      title: t('Network'),
      value: num(n.netIn) ? '↓ ' + rate(n.netIn) : dash,
      sub: num(n.netOut) ? '↑ ' + rate(n.netOut) : undefined,
      series: [
        { key: 'netIn', label: t('Received'), color: 'var(--blue)' },
        { key: 'netOut', label: t('Sent'), color: 'var(--amber)' },
      ],
      fmt: rate,
    },
    {
      key: 'agents',
      title: t('Agents'),
      value: num(n.working) ? t('{n} at work', { n: n.working }) : dash,
      sub: num(n.waiting) ? t('{n} waiting for an answer', { n: n.waiting }) : undefined,
      series: [
        { key: 'working', label: t('At work'), color: 'var(--blue)' },
        { key: 'waiting', label: t('Waiting for an answer'), color: 'var(--amber)' },
      ],
      fmt: count,
      whole: true,
    },
    {
      key: 'people',
      title: t('People'),
      value: num(n.people) ? String(n.people) : dash,
      sub: t('with Collie open'),
      series: [{ key: 'people', label: t('With Collie open'), color: 'var(--blue)' }],
      fmt: count,
      whole: true,
    },
    {
      key: 'containers',
      title: t('Containers'),
      value: num(n.containers) ? String(n.containers) : dash,
      sub: t('project containers running'),
      series: [{ key: 'containers', label: t('Running'), color: 'var(--blue)' }],
      fmt: count,
      whole: true,
    },
  ]
  // What this server can't measure (another system than Linux, no containers) isn't shown.
  const shown = defs.filter((c) => c.series.some((s) => num(n[s.key]) || d.series?.avg[s.key]?.some(num)))
  return (
    <div class="m-grid">
      {shown.map((c) => (
        <section key={c.key} class="card m-card">
          <div class="m-head">
            <span class="m-title">{c.title}</span>
            <span class="m-value">{c.value}</span>
          </div>
          {c.sub && <div class="m-sub dim small">{c.sub}</div>}
          {d.series && <TimeChart def={c} cols={d.series} at={d.at} range={range} />}
        </section>
      ))}
    </div>
  )
}

const H = 132
const PAD = { r: 8, t: 8, b: 20 }

/** 1, 2, 2.5 or 5 times a power of ten, at least v. */
function niceTop(v: number, whole: boolean): number {
  if (!(v > 0)) return whole ? 2 : 1
  const p = Math.pow(10, Math.floor(Math.log10(v)))
  for (const m of [1, 2, 2.5, 5, 10]) {
    const top = m * p
    if (top >= v && (!whole || Number.isInteger(top / 2))) return top
  }
  return 10 * p
}

const MIN = 60e3
const DAY = 86400e3
const TICK_STEPS = [10 * MIN, 15 * MIN, 30 * MIN, 60 * MIN, 3 * 60 * MIN, 6 * 60 * MIN, 12 * 60 * MIN, DAY, 2 * DAY, 7 * DAY]

/** Times for the axis between start and end: about four, on round
 *  times of the day here (on the hour, at midnight…). */
function timeTicks(start: number, end: number): number[] {
  const iv = TICK_STEPS.find((s) => (end - start) / s <= 5) || 7 * DAY
  const off = -new Date(start).getTimezoneOffset() * MIN
  const out: number[] = []
  for (let tm = Math.ceil((start + off) / iv) * iv - off; tm < end; tm += iv) out.push(tm)
  return out
}

function timeLabel(ms: number, range: Range, full = false): string {
  const d = new Date(ms)
  const loc = lang.value === 'ja' ? 'ja-JP' : undefined
  const time = d.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' })
  const day = d.toLocaleDateString(loc, { month: 'short', day: 'numeric' })
  if (full) return range === '1h' || range === '24h' ? (d.toDateString() === new Date().toDateString() ? time : `${day} ${time}`) : `${day} ${time}`
  return range === '1h' || range === '24h' ? time : day
}

/** One measure (or two) over the range: the average of each step as a
 *  line, its peak as a faint band above it. Hovering, tapping or the
 *  arrow keys show the values at a time. */
function TimeChart({ def, cols, at, range }: { def: ChartDef; cols: Columns; at?: number; range: Range }) {
  const box = useRef<HTMLDivElement>(null)
  const [W, setW] = useState(360)
  const [hover, setHover] = useState<number | null>(null)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const fit = () => setW(Math.max(220, Math.round(el.clientWidth)))
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const ts = cols.t
  const step = cols.step
  const end = Math.max(at || 0, ts.length ? ts[ts.length - 1] + step : Date.now())
  const start = end - SPAN[range]
  const peaks = range !== '1h'
  let hi = 0
  for (const s of def.series) {
    for (const v of (peaks ? cols.max[s.key] : cols.avg[s.key]) || []) if (num(v) && v > hi) hi = v
  }
  const top = def.top && def.top > 0 ? def.top : niceTop(hi * 1.1, !!def.whole)
  const yTicks = [0, top / 2, top]
  const yLabels = yTicks.map((v) => def.fmt(v))
  // Room on the left for the longest of the scale's numbers.
  const left = 10 + 6.5 * Math.max(...yLabels.map((l) => l.length))
  const x = (ms: number) => left + ((ms - start) / (end - start)) * (W - left - PAD.r)
  const y = (v: number) => PAD.t + (1 - Math.min(v, top) / top) * (H - PAD.t - PAD.b)
  const mid = (i: number) => ts[i] + step / 2
  // Runs of steps with values, broken where a value or a step is missing.
  const runs = (key: string): number[][] => {
    const a = cols.avg[key] || []
    const out: number[][] = []
    let cur: number[] = []
    ts.forEach((tm, i) => {
      if (!num(a[i]) || (cur.length && tm - ts[cur[cur.length - 1]] > step * 1.5)) {
        if (cur.length) out.push(cur)
        cur = []
      }
      if (num(a[i])) cur.push(i)
    })
    if (cur.length) out.push(cur)
    return out
  }
  // (not at the very ends, where a label would stick out)
  const xTicks = timeTicks(start, end).filter((ms) => x(ms) > left + 16 && x(ms) < W - PAD.r - 16)
  const nearest = (px: number) => {
    if (!ts.length) return null
    const ms = start + ((px - left) / (W - left - PAD.r)) * (end - start)
    let best = 0
    for (let i = 1; i < ts.length; i++) if (Math.abs(mid(i) - ms) < Math.abs(mid(best) - ms)) best = i
    return best
  }
  const move = (ev: PointerEvent) => {
    const r = box.current?.getBoundingClientRect()
    if (!r) return
    setHover(nearest(((ev.clientX - r.left) / r.width) * W))
  }
  const key = (ev: KeyboardEvent) => {
    if (!ts.length) return
    if (ev.key === 'ArrowLeft' || ev.key === 'ArrowRight') {
      ev.preventDefault()
      const d = ev.key === 'ArrowLeft' ? -1 : 1
      setHover((h) => Math.max(0, Math.min(ts.length - 1, (h ?? ts.length - 1) + (h === null ? 0 : d))))
    } else if (ev.key === 'Escape') setHover(null)
  }
  const hx = hover !== null && hover < ts.length ? x(mid(hover)) : null
  const label = `${def.title}: ${def.value}${def.sub ? ', ' + def.sub : ''}`
  return (
    <div class="m-chart" ref={box}>
      {def.series.length > 1 && (
        <div class="m-legend small dim">
          {def.series.map((s) => (
            <span key={s.key} class="m-key">
              <i style={{ background: s.color }} />
              {s.label}
            </span>
          ))}
        </div>
      )}
      <svg
        width={W}
        height={H}
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={label}
        tabIndex={0}
        onPointerMove={move}
        onPointerDown={move}
        onPointerLeave={(ev) => ev.pointerType === 'mouse' && setHover(null)}
        onKeyDown={key}
        onBlur={() => setHover(null)}
      >
        {yTicks.map((v, i) => (
          <g key={v}>
            <line class="m-grid-line" x1={left} x2={W - PAD.r} y1={y(v)} y2={y(v)} />
            <text class="m-tick" x={left - 6} y={y(v) + 4} text-anchor="end">
              {yLabels[i]}
            </text>
          </g>
        ))}
        {xTicks.map((ms) => (
          <text key={ms} class="m-tick" x={x(ms)} y={H - 4} text-anchor="middle">
            {timeLabel(ms, range)}
          </text>
        ))}
        {def.series.map((s) => {
          const a = cols.avg[s.key] || []
          const m = cols.max[s.key] || []
          return (
            <g key={s.key}>
              {runs(s.key).map((run) => {
                const line = run.map((i, j) => `${j ? 'L' : 'M'}${x(mid(i)).toFixed(1)},${y(a[i] as number).toFixed(1)}`).join('')
                const band =
                  peaks && run.length > 1
                    ? line + [...run].reverse().map((i) => `L${x(mid(i)).toFixed(1)},${y(num(m[i]) ? (m[i] as number) : (a[i] as number)).toFixed(1)}`).join('') + 'Z'
                    : ''
                return (
                  <g key={run[0]}>
                    {band && <path d={band} fill={s.color} opacity={0.12} stroke="none" />}
                    {run.length > 1 ? (
                      <path d={line} fill="none" stroke={s.color} stroke-width={2} stroke-linejoin="round" stroke-linecap="round" />
                    ) : (
                      <circle cx={x(mid(run[0]))} cy={y(a[run[0]] as number)} r={2} fill={s.color} />
                    )}
                  </g>
                )
              })}
            </g>
          )
        })}
        {hx !== null && (
          <g>
            <line class="m-cross" x1={hx} x2={hx} y1={PAD.t} y2={H - PAD.b} />
            {def.series.map((s) => {
              const v = cols.avg[s.key]?.[hover!]
              return num(v) ? <circle key={s.key} class="m-dot" cx={hx} cy={y(v)} r={4} fill={s.color} /> : null
            })}
          </g>
        )}
      </svg>
      {hover !== null && hover < ts.length && (
        <div class={cls('m-tip', hx! > W / 2 && 'left')} style={{ left: `${(hx! / W) * 100}%` }}>
          <div class="m-tip-t dim">
            {timeLabel(ts[hover], range, true)}
            {step > 10_000 ? '–' + timeLabel(ts[hover] + step, '1h') : ''}
          </div>
          {def.series.map((s) => {
            const v = cols.avg[s.key]?.[hover]
            const m = cols.max[s.key]?.[hover]
            return (
              <div key={s.key} class="m-tip-row">
                <i class="m-tip-key" style={{ background: s.color }} />
                <b>{num(v) ? def.fmt(v) : '–'}</b>
                <span class="dim">{def.series.length > 1 ? s.label : ''}</span>
                {peaks && num(m) && <span class="dim">{t('peak {v}', { v: def.fmt(m) })}</span>}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

/** Who is using the server now (admins). */
function People({ list }: { list: Person[] }) {
  const busy = list.filter((p) => p.online || p.working || p.waiting || p.containers)
  return (
    <section class="card col gap-s">
      <h3>{t('Who is using it now')}</h3>
      {busy.length === 0 && <div class="dim small">{t('No one right now.')}</div>}
      {busy.length > 0 && (
        <div class="m-people">
          <span class="dim small">{t('Person')}</span>
          <span class="dim small">{t('Agents at work')}</span>
          <span class="dim small">{t('Waiting')}</span>
          <span class="dim small">{t('Containers')}</span>
          {busy.map((p) => (
            <Fragment key={p.id}>
              <span class="m-person">
                <span class={cls('m-online', p.online && 'on')} title={p.online ? t('Collie is open') : undefined} />
                {userById.value.get(p.id)?.displayName || p.name || p.id}
              </span>
              <span>{p.working || 0}</span>
              <span>{p.waiting || 0}</span>
              <span>{p.containers || 0}</span>
            </Fragment>
          ))}
        </div>
      )}
      <p class="dim small">{t('Only admins see who is using the server.')}</p>
    </section>
  )
}

function Disks({ list }: { list: DiskUsage[] }) {
  return (
    <section class="card col gap">
      <h3>{t('Disks')}</h3>
      {list.map((d) => (
        <DiskBar key={d.paths[0]} d={d} />
      ))}
    </section>
  )
}

/** Admins: whether everyone sees the metrics. */
function WhoSees() {
  const [busy, setBusy] = useState(false)
  const set = async (v: boolean) => {
    setBusy(true)
    try {
      await api('PATCH', '/api/admin/settings', { metricsPublic: v })
      metricsPublic.value = v
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section class="card col gap">
      <h3>{t('Who sees these')}</h3>
      <Toggle
        checked={metricsPublic.value}
        disabled={busy || !me.value?.admin}
        onChange={set}
        label={t('Let everyone see the server’s metrics')}
        hint={t('They see how loaded the server is and how much Collie is used (Server metrics, in the account menu or under More), but not who is using it or the disks’ paths.')}
      />
    </section>
  )
}
