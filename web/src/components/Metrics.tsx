// The server's metrics: how loaded the machine is and how much Collie is
// used. Right now (as top and htop show it: each CPU, memory, the GPUs,
// I/O, and for admins the busiest processes), and over time, from the
// last hour to the last 30 days. Admins see them under Admin → Metrics,
// with who is using what and the disks, and may let everyone see them;
// everyone else then sees them at #/metrics. When the server shows
// projects from other servers, a list of the servers comes first, and
// picking one shows its metrics.
import { Fragment } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { lang, t } from '../i18n'
import { back, me, metricsPublic, toastError, userById } from '../store'
import type { DiskUsage } from '../types'
import { clockTime, cls } from '../util'
import { bytes, DiskBar } from './Ops'
import { Segmented, Toggle } from './ui'
import { IBack, Spinner } from './icons'

type Range = '1h' | '24h' | '7d' | '30d'
type Mode = 'live' | 'history'
type Vals = Record<string, number | null | undefined>
type N = number | null

interface Host {
  cpus: number
  cores?: number
  model?: string
  mem?: number
  swap?: number
  gpus?: number
  gpuName?: string
  gpuMem?: number
  os?: string
  kernel?: string
  boot?: number
}

interface GPU {
  name: string
  util: N
  memUsed: number
  memTotal: number
  temp: N
  power: N
  powerLimit: N
}

/** The machine right now (metrics.LiveView). */
interface Live {
  at: number
  cpu: N
  user: N
  system: N
  iowait: N
  steal: N
  cores?: N[]
  load: N[]
  mem?: { total: number; used: number; cache: number; free: number; swapTotal: number; swapUsed: number }
  diskRead: N
  diskWrite: N
  netIn: N
  netOut: N
  procs: number
  running: number
  threads: number
  gpus?: GPU[]
}

interface Proc {
  pid: number
  user: string
  name: string
  cmd?: string
  state: string
  threads: number
  cpu: N
  mem: number
  gpuMem?: number
  time: number
  start?: number
  container?: string
  project?: string
  projectName?: string
  owner?: string
  ownerName?: string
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
  live?: Live
  procs?: Proc[]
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
const MODE_KEY = 'collie.metricsMode'

const num = (v: number | null | undefined): v is number => typeof v === 'number' && Number.isFinite(v)
const pct = (v: number) => (v < 10 && v > 0 ? v.toFixed(1) : String(Math.round(v))) + '%'
const count = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1))
const rate = (v: number) => bytes(Math.round(v)) + '/s'
const dash = '–'

/** The metrics of this server (server '') or another, kept fresh: right
 *  now every 3 seconds (with the list of servers every 15), the last hour
 *  every 10 seconds, longer ranges every minute. A server that is gone
 *  calls gone. */
function useMetrics(what: Range | 'live', server: string, gone: () => void) {
  const [d, setD] = useState<Metrics | null>(null)
  const [servers, setServers] = useState<ServerLine[]>([])
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let alive = true
    let failing = false
    let busy = false
    let n = 0
    setLoading(true)
    const live = what === 'live'
    const load = () => {
      if (document.hidden || busy) return
      const list = !live || n++ % 5 === 0
      const q = `/api/metrics?range=${what}${server ? '&server=' + encodeURIComponent(server) : ''}${live && list ? '&list=1' : ''}`
      busy = true
      api<Metrics>('GET', q)
        .then((x) => {
          if (!alive) return
          failing = false
          setD(x)
          if (list) setServers(x.servers || [])
          setErr('')
          setLoading(false)
        })
        .catch((e) => {
          if (!alive) return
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
        .finally(() => (busy = false))
    }
    load()
    const iv = setInterval(load, live ? 3_000 : what === '1h' ? 10_000 : 60_000)
    document.addEventListener('visibilitychange', load)
    return () => {
      alive = false
      clearInterval(iv)
      document.removeEventListener('visibilitychange', load)
    }
  }, [what, server])
  return { d, servers, err, loading }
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
  const [mode, setMode] = useState<Mode>(() => (localStorage.getItem(MODE_KEY) === 'history' ? 'history' : 'live'))
  const [range, setRange] = useState<Range>(() => {
    const r = localStorage.getItem(RANGE_KEY) as Range
    return RANGES.includes(r) ? r : '24h'
  })
  const [server, setServer] = useState('')
  const want = mode === 'live' ? 'live' : range
  const { d, servers, err, loading } = useMetrics(want, server, () => setServer(''))
  const pickMode = (m: Mode) => {
    setMode(m)
    localStorage.setItem(MODE_KEY, m)
  }
  const pick = (r: Range) => {
    setRange(r)
    localStorage.setItem(RANGE_KEY, r)
  }
  if (err) return <div class="card dim">{err}</div>
  if (!d) return <Spinner />
  // While another range or server loads, the last one stays, faded.
  const stale = loading || d.range !== want || (d.server || '') !== server
  const name = server ? servers.find((s) => s.id === server)?.name || server : ''
  const shown = RANGES.find((r) => r === d.range)
  return (
    <div class="col gap-l metrics" data-at="metrics">
      <div class="row gap wrap">
        <Segmented<Mode>
          class="m-range"
          value={mode}
          onChange={pickMode}
          options={[
            { value: 'live', label: t('Right now') },
            { value: 'history', label: t('Over time') },
          ]}
        />
        {mode === 'history' && <Segmented<Range> class="m-range" value={range} onChange={pick} options={RANGES.map((r) => ({ value: r, label: rangeLabel(r) }))} />}
        {stale && <Spinner size={14} />}
      </div>
      {servers.length > 0 && <ServerList list={servers} picked={server} onPick={setServer} />}
      {servers.length > 0 && <h3 class="m-server-name">{name || t('This server')}</h3>}
      {d.offline || d.error ? (
        <div class="card dim">{d.offline ? t('{name} is offline. Its metrics show once it is back.', { name }) : t('{name} didn’t answer: {error}', { name, error: d.error || '' })}</div>
      ) : (
        <div class={cls('col gap-l', stale && 'm-stale')}>
          {d.host && <HostCard host={d.host} />}
          {d.live ? <LivePanel live={d.live} /> : shown && <Charts d={d} range={shown} />}
          {d.live && d.procs && <Processes list={d.procs} total={d.live.procs} />}
          {d.live && d.people && <People list={d.people} />}
          {d.live && d.disks && d.disks.length > 0 && <Disks list={d.disks} />}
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
                {s.host && <span class="m-sspec dim small">{specs(s.host)}</span>}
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
  const defs: ChartDef[] = [
    {
      key: 'cpu',
      title: t('CPU'),
      value: num(n.cpu) ? pct(n.cpu) : dash,
      sub: num(n.iowait) ? t('I/O wait {pct}', { pct: pct(n.iowait) }) : undefined,
      series: [
        { key: 'cpu', label: t('In use'), color: 'var(--blue)' },
        { key: 'iowait', label: t('I/O wait'), color: 'var(--amber)' },
      ],
      fmt: pct,
      top: 100,
    },
    {
      key: 'load',
      title: t('Load average'),
      value: num(n.load) ? n.load.toFixed(2) : dash,
      sub: t('over a minute, on {n} CPUs', { n: host.cpus }),
      series: [{ key: 'load', label: t('Load average'), color: 'var(--blue)' }],
      fmt: (v) => (v < 10 ? v.toFixed(v < 1 && v > 0 ? 2 : 1) : String(Math.round(v))),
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
      key: 'gpu',
      title: t('GPU'),
      value: num(n.gpu) ? pct(n.gpu) : dash,
      sub: host.gpus ? gpuLabel(host) : undefined,
      series: [{ key: 'gpu', label: t('In use'), color: 'var(--blue)' }],
      fmt: pct,
      top: 100,
    },
    {
      key: 'gpuMem',
      title: t('GPU memory'),
      value: num(n.gpuMem) && host.gpuMem ? pct((n.gpuMem / host.gpuMem) * 100) : dash,
      sub: num(n.gpuMem) && host.gpuMem ? t('{used} of {total}', { used: bytes(n.gpuMem), total: bytes(host.gpuMem) }) : undefined,
      series: [{ key: 'gpuMem', label: t('In use'), color: 'var(--blue)' }],
      fmt: (v) => bytes(Math.round(v)),
      top: host.gpuMem,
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
      key: 'diskio',
      title: t('Disk I/O'),
      value: num(n.diskRead) ? t('read {rate}', { rate: rate(n.diskRead) }) : dash,
      sub: num(n.diskWrite) ? t('written {rate}', { rate: rate(n.diskWrite) }) : undefined,
      series: [
        { key: 'diskRead', label: t('Read'), color: 'var(--blue)' },
        { key: 'diskWrite', label: t('Written'), color: 'var(--amber)' },
      ],
      fmt: rate,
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
  // What this server can't measure (another system than Linux, no containers, no GPU) isn't shown.
  const has = (key: string) => num(n[key]) || !!d.series?.avg[key]?.some(num)
  const shown = defs.map((c) => ({ ...c, series: c.series.filter((s) => has(s.key)) })).filter((c) => c.series.length > 0)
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

/** A machine in a few words: its CPUs, memory and GPUs. */
function specs(h: Host): string {
  const out = [h.cores ? t('{cores} cores, {threads} threads', { cores: h.cores, threads: h.cpus }) : t('{n} CPUs', { n: h.cpus })]
  if (h.mem) out.push(bytes(h.mem))
  if (h.gpus) out.push(t('{n} GPU(s)', { n: h.gpus }))
  return out.join(' · ')
}

const gpuLabel = (h: Host) => (h.gpus && h.gpus > 1 ? `${h.gpus} × ` : '') + (h.gpuName || t('GPU')) + (h.gpuMem ? ' · ' + bytes(h.gpuMem) : '')

/** How long the machine has been up: "12 d 3 h", "3 h 5 min". */
function upFor(ms: number): string {
  const m = Math.floor(ms / 60e3)
  const h = Math.floor(m / 60)
  const days = Math.floor(h / 24)
  if (days > 0) return t('{d} d {h} h', { d: days, h: h % 24 })
  if (h > 0) return t('{h} h {m} min', { h, m: m % 60 })
  return t('{m} min', { m })
}

/** What the machine is: its CPU, memory, GPUs and system. */
function HostCard({ host }: { host: Host }) {
  const rows: [string, string][] = []
  if (host.model) rows.push([t('CPU'), host.model])
  rows.push([t('Cores'), host.cores ? t('{cores} cores, {threads} threads', { cores: host.cores, threads: host.cpus }) : t('{n} CPUs', { n: host.cpus })])
  if (host.mem) rows.push([t('Memory'), bytes(host.mem) + (host.swap ? ' · ' + t('swap {used}', { used: bytes(host.swap) }) : '')])
  if (host.gpus) rows.push([t('GPU'), gpuLabel(host)])
  if (host.os) rows.push([t('OS'), host.os])
  if (host.kernel) rows.push([t('Kernel'), host.kernel])
  if (host.boot) rows.push([t('Up for'), upFor(Date.now() - host.boot)])
  return (
    <section class="card">
      <dl class="m-specs">
        {rows.map(([k, v]) => (
          <div key={k} class={cls(k === t('CPU') && 'wide')}>
            <dt class="dim small">{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

/** The machine right now: CPUs, memory, GPUs, I/O. */
function LivePanel({ live }: { live: Live }) {
  const split = (
    [
      [t('user'), live.user],
      [t('system'), live.system],
      [t('I/O wait'), live.iowait],
      [t('steal'), live.steal],
    ] as [string, N][]
  ).filter(([, v]) => num(v))
  const m = live.mem
  const load = live.load || []
  const gpus = live.gpus || []
  return (
    <div class="m-grid">
      <section class="card m-card">
        <div class="m-head">
          <span class="m-title">{t('CPU')}</span>
          <span class="m-value">{num(live.cpu) ? pct(live.cpu) : dash}</span>
        </div>
        <div class="m-sub dim small">{split.map(([k, v]) => `${k} ${pct(v as number)}`).join(' · ')}</div>
        {live.cores && live.cores.length > 0 && <CoreBars cores={live.cores} />}
        <div class="m-kv">
          <span class="dim small">{t('Load average')}</span>
          <span class="m-num">
            {load.map((v, i) => (
              <span key={i} class={cls(i > 0 && 'dim')}>
                {num(v) ? v.toFixed(2) : dash}
              </span>
            ))}
          </span>
        </div>
        <div class="dim small m-right">{t('over 1, 5 and 15 minutes')}</div>
      </section>
      {m && (
        <section class="card m-card">
          <div class="m-head">
            <span class="m-title">{t('Memory')}</span>
            <span class="m-value">{pct((m.used / m.total) * 100)}</span>
          </div>
          <div class="m-sub dim small">{t('{used} of {total}', { used: bytes(m.used), total: bytes(m.total) })}</div>
          <StackBar
            total={m.total}
            parts={[
              { label: t('In use'), v: m.used, color: 'var(--blue)' },
              { label: t('Cache'), v: m.cache, color: 'var(--amber)' },
            ]}
            rest={{ label: t('Free'), v: m.free }}
          />
          {m.swapTotal > 0 && (
            <div class="m-kv">
              <span class="dim small">{t('Swap')}</span>
              <span class="m-num">{t('{used} of {total}', { used: bytes(m.swapUsed), total: bytes(m.swapTotal) })}</span>
            </div>
          )}
          <div class="dim small">{t('Cache holds files read lately; it is given back when programs need the memory.')}</div>
        </section>
      )}
      {gpus.map((g, i) => (
        <GPUCard key={i} g={g} title={gpus.length > 1 ? t('GPU {n}', { n: i }) : t('GPU')} />
      ))}
      <section class="card m-card">
        <div class="m-head">
          <span class="m-title">{t('I/O and processes')}</span>
        </div>
        <div class="m-kv">
          <span class="dim small">{t('Disk')}</span>
          <span class="m-num">{num(live.diskRead) && num(live.diskWrite) ? t('read {rate}', { rate: rate(live.diskRead) }) + ' · ' + t('written {rate}', { rate: rate(live.diskWrite) }) : dash}</span>
        </div>
        <div class="m-kv">
          <span class="dim small">{t('Network')}</span>
          <span class="m-num">{num(live.netIn) && num(live.netOut) ? `↓ ${rate(live.netIn)} · ↑ ${rate(live.netOut)}` : dash}</span>
        </div>
        <div class="m-kv">
          <span class="dim small">{t('Processes')}</span>
          <span class="m-num">{t('{n} · {running} running · {threads} threads', { n: live.procs.toLocaleString(), running: live.running, threads: live.threads.toLocaleString() })}</span>
        </div>
      </section>
    </div>
  )
}

/** Parts of a whole as one bar (each part's own color, what is left the
 *  track's), with a key under it. */
function StackBar({ parts, rest, total }: { parts: { label: string; v: number; color: string }[]; rest: { label: string; v: number }; total: number }) {
  return (
    <div class="col gap-s m-stack-box">
      <div class="m-stack" role="img" aria-label={[...parts, rest].map((p) => `${p.label} ${bytes(p.v)}`).join(', ')}>
        {parts.map((p) => (p.v > 0 ? <i key={p.label} style={{ width: `${(p.v / total) * 100}%`, background: p.color }} /> : null))}
      </div>
      <div class="m-legend small">
        {parts.map((p) => (
          <span key={p.label} class="m-key">
            <i class="sq" style={{ background: p.color }} />
            {p.label} <b>{bytes(p.v)}</b>
          </span>
        ))}
        <span class="m-key">
          <i class="sq track" />
          {rest.label} <b>{bytes(rest.v)}</b>
        </span>
      </div>
    </div>
  )
}

function GPUCard({ g, title }: { g: GPU; title: string }) {
  const mem = g.memTotal ? (g.memUsed / g.memTotal) * 100 : null
  return (
    <section class="card m-card">
      <div class="m-head">
        <span class="m-title">{title}</span>
        <span class="m-value">{num(g.util) ? pct(g.util) : dash}</span>
      </div>
      <div class="m-sub dim small">{g.name}</div>
      <div class="col gap-s">
        <Meter label={t('In use')} v={g.util} />
        <div class="m-kv">
          <span class="dim small">{t('GPU memory')}</span>
          <span class="m-num">{t('{used} of {total}', { used: bytes(g.memUsed), total: bytes(g.memTotal) })}</span>
        </div>
        {num(mem) && (
          <span class={cls('ubar', mem >= 90 ? 'hi' : mem >= 75 && 'mid')}>
            <i style={{ width: `${Math.min(100, mem)}%` }} />
          </span>
        )}
        <div class="m-kv">
          <span class="dim small">{t('Temperature')}</span>
          <span class="m-num">{num(g.temp) ? `${Math.round(g.temp)} °C` : dash}</span>
        </div>
        <div class="m-kv">
          <span class="dim small">{t('Power')}</span>
          <span class="m-num">{num(g.power) ? `${Math.round(g.power)} W` + (num(g.powerLimit) ? ` / ${Math.round(g.powerLimit)} W` : '') : dash}</span>
        </div>
      </div>
    </section>
  )
}

const PER_ROW = 64
const CORE_H = 48

/** Each CPU's use now, a column each (in rows of 64 on machines with
 *  more). Hovering or tapping a column shows its number. */
function CoreBars({ cores }: { cores: N[] }) {
  const box = useRef<HTMLDivElement>(null)
  const [W, setW] = useState(300)
  const [hover, setHover] = useState<number | null>(null)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const fit = () => setW(Math.max(160, Math.round(el.clientWidth)))
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const rows = Math.ceil(cores.length / PER_ROW)
  const cols = Math.min(PER_ROW, cores.length)
  const pitch = W / cols
  const gap = pitch >= 8 ? 2 : pitch >= 4 ? 1 : 0
  const bw = Math.max(1, pitch - gap)
  const rowH = CORE_H + 8
  const H = rows * rowH - 8
  const at = (i: number) => ({ x: (i % PER_ROW) * pitch + gap / 2, y: Math.floor(i / PER_ROW) * rowH })
  const move = (ev: PointerEvent) => {
    const r = box.current?.getBoundingClientRect()
    if (!r) return
    const px = ((ev.clientX - r.left) / r.width) * W
    const py = ev.clientY - r.top
    const i = Math.floor(py / rowH) * PER_ROW + Math.min(cols - 1, Math.max(0, Math.floor(px / pitch)))
    setHover(i < cores.length ? i : null)
  }
  const busiest = Math.max(0, ...cores.filter(num))
  const h = hover !== null ? at(hover) : null
  return (
    <div class="m-chart m-cores" ref={box}>
      <svg
        width={W}
        height={H}
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={t('{n} CPUs, the busiest at {pct}', { n: cores.length, pct: pct(busiest) })}
        onPointerMove={move}
        onPointerDown={move}
        onPointerLeave={(ev) => ev.pointerType === 'mouse' && setHover(null)}
      >
        {cores.map((v, i) => {
          const { x, y } = at(i)
          const bh = num(v) ? Math.max(1, (Math.min(v, 100) / 100) * CORE_H) : 0
          const r = Math.min(2, bw / 2, bh)
          return (
            <g key={i} opacity={hover === null || hover === i ? 1 : 0.55}>
              <rect class="m-core-track" x={x} y={y} width={bw} height={CORE_H} />
              {bh > 0 && <path d={`M${x},${y + CORE_H}V${y + CORE_H - bh + r}a${r},${r} 0 0 1 ${r},${-r}h${bw - 2 * r}a${r},${r} 0 0 1 ${r},${r}V${y + CORE_H}Z`} fill="var(--blue)" />}
            </g>
          )
        })}
      </svg>
      {hover !== null && h && (
        <div class={cls('m-tip', h.x > W / 2 && 'left')} style={{ left: `${((h.x + bw / 2) / W) * 100}%`, top: `${h.y}px` }}>
          <div class="m-tip-row">
            <span class="dim">{t('CPU {n}', { n: hover })}</span>
            <b>{num(cores[hover]) ? pct(cores[hover] as number) : dash}</b>
          </div>
        </div>
      )}
    </div>
  )
}

type ProcSort = 'cpu' | 'mem' | 'gpuMem'
const PROCS_SHOWN = 15

const stateName = (s: string) => ({ R: t('running'), S: t('sleeping'), D: t('waiting for I/O'), Z: t('zombie'), T: t('stopped'), t: t('stopped'), I: t('idle') })[s] || s
const pad2 = (n: number) => String(n).padStart(2, '0')

/** CPU time as top shows it: "1:23:45", or "12:34.56" under an hour. */
function cpuTime(s: number): string {
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (h > 0) return `${h}:${pad2(m)}:${pad2(Math.floor(s % 60))}`
  return `${m}:${pad2(Math.floor(s % 60))}.${pad2(Math.floor((s % 1) * 100))}`
}

/** The busiest processes (admins), sorted by CPU, memory or GPU memory;
 *  tap one for its whole command line. */
function Processes({ list, total }: { list: Proc[]; total: number }) {
  const [sort, setSort] = useState<ProcSort>('cpu')
  const [open, setOpen] = useState<number | null>(null)
  const [all, setAll] = useState(false)
  const gpu = list.some((p) => p.gpuMem)
  const sorted = [...list].sort((a, b) => (b[sort] || 0) - (a[sort] || 0) || (b.cpu || 0) - (a.cpu || 0) || a.pid - b.pid)
  const shown = all ? sorted : sorted.slice(0, PROCS_SHOWN)
  const head = (k: ProcSort, label: string) => (
    <button type="button" class={cls('m-psort', sort === k && 'on')} aria-pressed={sort === k} onClick={() => setSort(k)}>
      {label}
      {sort === k ? ' ▾' : ''}
    </button>
  )
  return (
    <section class="card col gap-s">
      <div class="row gap">
        <h3 class="grow">{t('Top processes')}</h3>
        <span class="dim small">{t('{n} of {total}', { n: list.length, total: total.toLocaleString() })}</span>
      </div>
      <div class={cls('m-procs', gpu && 'gpu')}>
        <div class="m-prow m-phead small">
          <span class="dim">{t('Name · PID · user · CPU time')}</span>
          {head('cpu', t('CPU'))}
          {head('mem', t('Memory'))}
          {gpu && head('gpuMem', t('GPU memory'))}
        </div>
        {shown.map((p) => {
          const where = p.project ? (p.projectName || p.project) + (p.owner ? ' · ' + (userById.value.get(p.owner)?.displayName || p.ownerName || p.owner) : '') : p.container ? t('container {id}', { id: p.container.slice(0, 12) }) : ''
          const isOpen = open === p.pid
          return (
            <div key={p.pid} class={cls('m-prow', isOpen && 'open')}>
              <button type="button" class="m-pname" aria-expanded={isOpen} onClick={() => setOpen(isOpen ? null : p.pid)}>
                <span class="m-pline">
                  <b>{p.name}</b>
                  {where && <span class="m-pwhere small">{where}</span>}
                </span>
                <span class="m-pmeta dim small">
                  {p.pid} · {p.user} · {cpuTime(p.time)}
                  {p.state !== 'S' && p.state !== 'I' ? ' · ' + stateName(p.state) : ''}
                </span>
              </button>
              <span class="m-pnum">{num(p.cpu) ? pct(p.cpu) : dash}</span>
              <span class="m-pnum">{bytes(p.mem)}</span>
              {gpu && <span class="m-pnum">{p.gpuMem ? bytes(p.gpuMem) : dash}</span>}
              {isOpen && (
                <div class="m-pmore small">
                  <code class="m-pcmd">{p.cmd || `[${p.name}]`}</code>
                  <span class="dim">
                    {stateName(p.state)} · {t('{n} threads', { n: p.threads })}
                    {p.start ? ' · ' + t('started {time}', { time: clockTime(p.start) }) : ''}
                    {p.container ? ' · ' + t('container {id}', { id: p.container.slice(0, 12) }) : ''}
                  </span>
                </div>
              )}
            </div>
          )
        })}
      </div>
      {sorted.length > PROCS_SHOWN && (
        <button type="button" class="btn ghost small m-more" onClick={() => setAll(!all)}>
          {all ? t('Show fewer') : t('Show all {n}', { n: sorted.length })}
        </button>
      )}
      <p class="dim small">{t('CPU is the share of one CPU: a process busy on 4 CPUs shows 400%. Only admins see the processes.')}</p>
    </section>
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
    <section class="card col gap" data-at="metrics-public">
      <h3>{t('Who sees these')}</h3>
      <Toggle
        checked={metricsPublic.value}
        disabled={busy || !me.value?.admin}
        onChange={set}
        label={t('Let everyone see the server’s metrics')}
        hint={t('They see how loaded the server is and how much Collie is used (Server metrics, in the account menu or under More), but not who is using it, the processes or the disks’ paths.')}
      />
    </section>
  )
}
