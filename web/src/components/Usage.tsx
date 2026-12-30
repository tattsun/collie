// Plan usage (rate-limit windows of my agent accounts) and context fill,
// shown in the sidebar and next to the composer so they are always in view.
import { signal } from '@preact/signals'
import { Fragment } from 'preact'
import { useState } from 'preact/hooks'
import type { ModelSpend, Session, UsageWindow } from '../types'
import { clock, codexStatusIn, me, paddockById, paddockSignIns, projectPaddock, usage, userName } from '../store'
import { agentName, cls, money, spanOf, tokens, until } from '../util'
import { lang, t } from '../i18n'
import { accountTakenAt, isStale, pace, takenAt } from '../usagePace'
import { lineWindows, type Plan, plansOf, sessionPlan } from '../usagePlans'
import { IAlert, IDown, ILock } from './icons'
import { AgentBadge, Popover } from './ui'

const ORDER = ['five_hour', 'primary', 'seven_day', 'secondary', 'seven_day_opus', 'seven_day_sonnet', 'seven_day_overage_included']
const rank = (w: UsageWindow) => {
  const i = ORDER.indexOf(w.id)
  return i < 0 ? ORDER.length : i
}
const sortWindows = (ws: UsageWindow[]) => [...ws].sort((a, b) => rank(a) - rank(b) || a.id.localeCompare(b.id))

function spanName(mins: number): string {
  if (mins === 300) return t('5h')
  if (mins === 10080) return t('Week')
  if (mins % 1440 === 0) return t('{n}d', { n: mins / 1440 })
  if (mins % 60 === 0) return t('{n}h', { n: mins / 60 })
  return t('{n}m', { n: mins })
}

/** Short window name: "5h", "Week", "Opus"… */
function windowLabel(w: UsageWindow): string {
  switch (w.id) {
    case 'five_hour':
      return t('5h')
    case 'seven_day':
      return t('Week')
    // model-scoped weekly windows
    case 'seven_day_opus':
      return 'Opus'
    case 'seven_day_sonnet':
      return 'Sonnet'
    case 'seven_day_overage_included':
      return w.label || 'Fable'
  }
  const kind = w.id.split(':').pop()
  const base = w.mins ? spanName(w.mins) : kind === 'secondary' ? t('Week') : t('5h')
  return w.label ? `${w.label} ${base}` : base
}

/** Shorter yet, for a plan's one line: "5h", "Wk", "Opus"…, after the name
 * of what it is for where the agent gives one, which can be long. */
function lineLabel(w: UsageWindow): { of: string; span: string } {
  const label = windowLabel(w)
  const of = w.label && label.startsWith(w.label + ' ') ? w.label : ''
  const span = of ? label.slice(of.length + 1) : label
  return { of, span: span === t('5h') ? '5h' : span === t('Week') ? t('Wk') : span }
}

/** A window that has reset since it was reported starts over. */
const live = (w: UsageWindow, now: number) => (w.resetsAt && w.resetsAt <= now ? { ...w, pct: 0, resetsAt: undefined } : w)
const level = (pct: number) => (pct >= 90 ? 'hi' : pct >= 70 ? 'mid' : '')
const pctText = (pct: number) => `${Math.round(pct)}%`

/** "15:00", or "Sun, Nov 30 15:00" when not today. */
function at(ms: number): string {
  const d = new Date(ms)
  const loc = lang.value === 'ja' ? 'ja-JP' : undefined
  const time = d.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' })
  if (d.toDateString() === new Date().toDateString()) return time
  return `${d.toLocaleDateString(loc, { month: 'short', day: 'numeric', weekday: 'short' })} ${time}`
}

function describe(w: UsageWindow): string {
  const vars = { label: windowLabel(w), pct: Math.round(w.pct) }
  return w.resetsAt ? t('{label}: {pct}% used · resets {when}', { ...vars, when: at(w.resetsAt) }) : t('{label}: {pct}% used', vars)
}

/** "As of 3h ago", or of a date from a week up. */
function ageText(ms: number, now: number): string {
  const span = spanOf(now - ms)
  return span ? t('As of {span} ago', { span }) : t('As of {time}', { time: at(ms) })
}

/** Under an account's bars when its figures are old (Collie hears of usage
 * only when an agent replies): how old, and on a tap or under the pointer
 * when they came in. */
function Age({ ms, now }: { ms: number; now: number }) {
  const [open, setOpen] = useState(false)
  if (!isStale(ms, now)) return null
  const when = t('Updated {time}', { time: at(ms) })
  return (
    <button type="button" class="u-age" title={when} aria-expanded={open} onClick={() => setOpen(!open)}>
      {ageText(ms, now)}
      {open && <span class="u-age-at"> · {when}</span>}
    </button>
  )
}

/** "15:00", or "Sun 12/20 15:00" when not today: short enough for a line
 * under the bar. */
function atShort(ms: number): string {
  const d = new Date(ms)
  const loc = lang.value === 'ja' ? 'ja-JP' : undefined
  const time = d.toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' })
  if (d.toDateString() === new Date().toDateString()) return time
  return `${d.toLocaleDateString(loc, { month: 'numeric', day: 'numeric', weekday: 'short' })} ${time}`
}

/** "At this pace, the limit is reached Sun 12/20 8:00 (2d before it resets)",
 * the part in brackets kept on one line. */
function PaceLine({ w, full }: { w: UsageWindow; full: number }) {
  const left = spanOf((w.resetsAt || full) - full)
  return (
    <span class="u-pace">
      {t('At this pace, the limit is reached {when}', { when: atShort(full) })}
      {left && <span class="u-pace-left">{t('({left} before it resets)', { left })}</span>}
    </span>
  )
}

/** The same as plain text, for a tooltip and screen readers. */
function paceText(w: UsageWindow, full: number): string {
  const left = spanOf((w.resetsAt || full) - full)
  return [t('At this pace, the limit is reached {when}', { when: atShort(full) }), left && t('({left} before it resets)', { left })].filter(Boolean).join(lang.value === 'ja' ? '' : ' ')
}

function Bar({ pct, mark }: { pct: number; mark?: number }) {
  return (
    <span class={cls('ubar', level(pct), mark !== undefined && 'marked')}>
      <i style={{ width: `${Math.min(100, Math.max(0, pct))}%` }} />
      {mark !== undefined && <b class="ubar-mark" style={{ left: `${Math.min(100, Math.max(0, mark))}%` }} />}
    </span>
  )
}

function Ring({ pct }: { pct: number }) {
  const r = 5.5
  const c = 2 * Math.PI * r
  return (
    <svg class="ring" width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
      <circle cx="7" cy="7" r={r} class="ring-bg" />
      <circle cx="7" cy="7" r={r} class="ring-fg" stroke-dasharray={`${(c * Math.min(100, pct)) / 100} ${c}`} transform="rotate(-90 7 7)" />
    </svg>
  )
}

/** My plans with usage to show. An API key has none, so where Codex runs on
 * one doesn't count as another plan. */
const plans = (): Plan[] =>
  plansOf(
    usage.value,
    ['', ...Object.keys(paddockSignIns.value)].filter((pd) => {
      const l = codexStatusIn(pd)?.login
      return !!l && l.kind !== 'apiKey'
    }),
    (pd) => (pd ? paddockById.value.get(pd)?.name : t('The default paddock')),
  )

/** The plan usage of the account a session of mine runs on. */
export const sessionUsage = (s: Session): Plan | undefined => sessionPlan(plans(), s, projectPaddock(s.projectId))

/** Whether there is any plan usage to show. */
export const hasUsage = () => plans().length > 0

/** Sidebar: my accounts' plan usage, one row per window; under the
 * account's name when I have more than one Claude plan, and the paddock's
 * when Codex is signed in to a plan in more than one. */
export function UsagePanel() {
  const now = clock.value
  const shown = plans()
  if (!shown.length) return null
  return (
    <div class="usage-panel" aria-label={t('Usage')}>
      {shown.map(({ key, agent, u, name, paddock }) => (
        <Fragment key={key}>
          {name && (
            <span class="u-acct">
              <AgentBadge agent={agent} small />
              {paddock && <ILock size={12} />}
              <span class="u-acct-name" title={name}>
                {name}
              </span>
            </span>
          )}
          {sortWindows(u.windows).map((raw, i) => {
            const w = live(raw, now)
            const taken = takenAt(w, u)
            const p = pace(w, taken, now)
            const passed = { pct: Math.round(p?.mark || 0) }
            const tip = [
              describe(w),
              p && (isStale(taken, now) ? t('{pct}% of the period had passed then (the line on the bar)', passed) : t('{pct}% of the period has passed (the line on the bar)', passed)),
              t('Updated {time}', { time: at(taken) }),
            ]
              .filter(Boolean)
              .join('\n')
            return (
              <Fragment key={w.id}>
                <span class="u-agent">{i === 0 && !name && <AgentBadge agent={agent} small />}</span>
                <span class="u-label" title={tip}>
                  {windowLabel(w)}
                </span>
                <span class="u-bar" title={tip}>
                  <Bar pct={w.pct} mark={p?.mark} />
                </span>
                <span class={cls('u-pct', level(w.pct))}>{pctText(w.pct)}</span>
                <span class="u-reset" title={w.resetsAt ? at(w.resetsAt) : undefined}>
                  {w.resetsAt ? t('in {time}', { time: until(w.resetsAt) }) : ''}
                </span>
                {p?.full && <PaceLine w={w} full={p.full} />}
              </Fragment>
            )
          })}
          <Age ms={accountTakenAt(u)} now={now} />
        </Fragment>
      ))}
    </div>
  )
}

const SHORT_KEY = 'collie.usage'
/** Whether the sidebar has each plan on one line (each device remembers it). */
const usageShort = signal(localStorage.getItem(SHORT_KEY) === 'short')

/** The mark of a plan, or a window of it, that will be used up before it
 * resets at the pace so far. */
function PaceMark({ text }: { text: string }) {
  return (
    <span class="ul-warn" role="img" aria-label={text} title={text}>
      <IAlert size={12} />
    </span>
  )
}

/** My accounts' plan usage in short, a line for each: its name and a small
 * gauge for each window, with its name and its figure on it. What else the
 * bars say is under the pointer. */
function UsageLines() {
  const now = clock.value
  return (
    <div class="usage-lines" role="list" aria-label={t('Usage')}>
      {plans().map(({ key, agent, u, name, paddock }) => {
        const all = sortWindows(u.windows).map((raw) => {
          const w = live(raw, now)
          const taken = takenAt(w, u)
          return { w, taken, p: pace(w, taken, now) }
        })
        const shown = new Set(lineWindows(all.map((x) => x.w)))
        // A window that isn't on the line and will run out: marked by the name.
        const others = all.flatMap(({ w, p }) => (p?.full && !shown.has(w) ? [`${windowLabel(w)}: ${paceText(w, p.full)}`] : []))
        const taken = accountTakenAt(u)
        const whose = agentName(agent, true)
        const age = isStale(taken, now) && `${ageText(taken, now)} · ${t('Updated {time}', { time: at(taken) })}`
        return (
          <div key={key} class="ul-row" role="listitem" title={[name ? `${whose} · ${name}` : whose, age].filter(Boolean).join('\n')}>
            <span class="ul-who">
              {name ? (
                <>
                  <span class="sr-only">{whose} </span>
                  {paddock && <ILock size={12} />}
                  <span class="u-acct-name">{name}</span>
                </>
              ) : (
                <AgentBadge agent={agent} small />
              )}
              {others.length > 0 && <PaceMark text={others.join('\n')} />}
            </span>
            <span class="ul-figs">
              {all.map(({ w, taken, p }) => {
                if (!shown.has(w)) return null
                const old = isStale(taken, now)
                const { of, span } = lineLabel(w)
                const full = p?.full && paceText(w, p.full)
                const tip = [full, describe(w), old && ageText(taken, now), t('Updated {time}', { time: at(taken) })].filter(Boolean).join('\n')
                return (
                  <span key={w.id} class={cls('ul-fig', level(w.pct), old && 'old')} title={tip}>
                    <i style={{ width: `${Math.min(100, Math.max(0, w.pct))}%` }} />
                    {p && <b style={{ left: `clamp(3px, ${p.mark}%, 100% - 3px)` }} />}
                    {of && <span class="ul-label">{of}</span>}
                    <span class={cls('ul-label', !!of && 'ul-span')}>{span}</span>
                    <span class="ul-pct">{pctText(w.pct)}</span>
                    {full && <PaceMark text={full} />}
                  </span>
                )
              })}
            </span>
            {age && <span class="sr-only">{age}</span>}
          </div>
        )
      })}
    </div>
  )
}

/** The bottom of the sidebar: the bars, or, at the press of the button in
 * their corner, a line for each plan. A click anywhere on the lines brings
 * the bars back too. */
export function SideUsage() {
  if (!hasUsage()) return null
  const short = usageShort.value
  const toggle = () => {
    usageShort.value = !short
    localStorage.setItem(SHORT_KEY, short ? 'full' : 'short')
  }
  return (
    <div class="side-usage">
      <button type="button" class="icon-btn u-toggle" aria-label={t('Usage details')} aria-expanded={!short} aria-controls="side-usage" title={short ? t('Show the usage in full') : t('Show the usage in short')} onClick={toggle}>
        <IDown size={14} />
      </button>
      <div id="side-usage" onClick={short ? toggle : undefined}>
        {short ? <UsageLines /> : <UsagePanel />}
      </div>
    </div>
  )
}

/** "in 12k · cache read 1.2M · cache write 40k · out 8k" */
function spendTokens(l: ModelSpend) {
  const parts: string[] = []
  if (l.input) parts.push(t('in {n}', { n: tokens(l.input) }))
  if (l.cacheRead) parts.push(t('cache read {n}', { n: tokens(l.cacheRead) }))
  if (l.cacheWrite) parts.push(t('cache write {n}', { n: tokens(l.cacheWrite) }))
  if (l.output) parts.push(t('out {n}', { n: tokens(l.output) }))
  return parts.join(' · ')
}

/** What a session spent by model, the most first, with the tokens behind it. */
function SpendLines({ s }: { s: Session }) {
  const ls = [...(s.spend || [])].sort((a, b) => (b.costUsd || 0) - (a.costUsd || 0) || a.model.localeCompare(b.model))
  if (!ls.length) return null
  // What the session counted before it kept its cost by model.
  const before = (s.costUsd || 0) - ls.reduce((n, l) => n + (l.costUsd || 0), 0)
  return (
    <div class="mp-spend">
      {ls.map((l) => (
        <Fragment key={l.model + '/' + l.by}>
          <span class="mp-sm">{l.model || t('Default model')}</span>
          <span class="mp-sc">{l.by === 'unpriced' ? t('price unknown') : money(l.costUsd) || '$0.00'}</span>
          <span class="mp-st">
            {spendTokens(l)}
            {l.by === 'collie' && ' · ' + t('priced by Collie at the model’s list prices')}
          </span>
        </Fragment>
      ))}
      {before >= 0.005 && (
        <>
          <span class="mp-sm">{t('Before it was kept by model')}</span>
          <span class="mp-sc">{money(before)}</span>
        </>
      )}
    </div>
  )
}

/** Session: context fill and the account's tightest window, details on tap. */
export function SessionMeter({ s, up, align = 'right', compact }: { s: Session; up?: boolean; align?: 'left' | 'right'; compact?: boolean }) {
  const now = clock.value
  // The agent runs on its owner's account: only they see that plan.
  const mine = !s.owner || s.owner === me.value?.id
  const plan = mine ? sessionUsage(s) : undefined
  const u = plan?.u
  const ws = u ? sortWindows(u.windows || []).map((w) => live(w, now)) : []
  const top = ws.reduce<UsageWindow | null>((m, w) => (!m || w.pct > m.pct ? w : m), null)
  const paces = u ? ws.map((w) => pace(w, takenAt(w, u), now)) : []
  const taken = u ? accountTakenAt(u) : 0
  const old = isStale(taken, now)
  const ctx = s.ctxMax ? Math.min(100, ((s.ctxUsed || 0) / s.ctxMax) * 100) : null
  const spent = mine && (!!s.costUsd || !!s.spend?.length)
  if (ctx === null && !top && !spent) return null
  const ctxText = ctx !== null ? t('Context {used} / {max}', { used: tokens(s.ctxUsed), max: tokens(s.ctxMax) }) : ''
  const title = [ctxText, top && describe(top)].filter(Boolean).join('\n')
  return (
    <Popover
      up={up}
      align={align}
      label={t('Usage')}
      title={title}
      trigger={
        <span class="meter">
          {ctx !== null && (
            <span class={cls('m-ctx', level(ctx))}>
              <Ring pct={ctx} />
              {!compact && <span class="m-ctx-l">{t('Context')}</span>}
              {pctText(ctx)}
            </span>
          )}
          {top && !(compact && ctx !== null && top.pct < 90) && (
            <span class={cls('m-plan', level(top.pct))}>
              {windowLabel(top)} {pctText(top.pct)}
            </span>
          )}
        </span>
      }
    >
      <div class="meter-pop">
        {(ctx !== null || ws.length > 0) && (
          <div class="mp-grid">
            {ctx !== null && (
              <>
                <span class="mp-l">{t('Context')}</span>
                <Bar pct={ctx} />
                <span class={cls('mp-pct', level(ctx))}>{pctText(ctx)}</span>
                <span class="mp-r">
                  {tokens(s.ctxUsed)} / {tokens(s.ctxMax)}
                </span>
                <span class="mp-help">
                  {t('How much of the model’s context window this conversation fills. Near 100%, the agent compacts it: it summarizes the older part and carries on.')}
                </span>
              </>
            )}
            {ws.length > 0 && <div class="mp-h">{t('{agent} plan usage', { agent: plan?.name ? `${agentName(s.agent, true)} · ${plan.name}` : agentName(s.agent, true) })}</div>}
            {ws.map((w, i) => {
              const p = paces[i]
              return (
                <Fragment key={w.id}>
                  <span class="mp-l">{windowLabel(w)}</span>
                  <Bar pct={w.pct} mark={p?.mark} />
                  <span class={cls('mp-pct', level(w.pct))}>{pctText(w.pct)}</span>
                  <span class="mp-r" title={w.resetsAt ? at(w.resetsAt) : undefined}>
                    {w.resetsAt ? t('resets in {time}', { time: until(w.resetsAt) }) : ''}
                  </span>
                  {p?.full && <PaceLine w={w} full={p.full} />}
                </Fragment>
              )
            })}
            {paces.some(Boolean) && (
              <span class="mp-help">
                {old
                  ? t('The line on a bar is how much of the period had passed when these figures came in: a bar past it was being used faster than the period went by.')
                  : t('The line on a bar is how much of the period has passed: a bar past it is being used faster than the period goes by.')}
              </span>
            )}
          </div>
        )}
        {u && ws.length > 0 && (
          <div class="mp-note">
            {old && ageText(taken, now) + ' · '}
            {t('Updated {time}', { time: at(taken) })}
          </div>
        )}
        {!mine && <div class="mp-note">{t('Runs on {name}’s account', { name: userName(s.owner) })}</div>}
        {spent && (
          <div class="mp-cost">
            <span>{t('Estimate at API prices (not billed on a subscription)')}</span>
            <span>{money(s.costUsd) || '$0.00'}</span>
          </div>
        )}
        {spent && <SpendLines s={s} />}
      </div>
    </Popover>
  )
}
