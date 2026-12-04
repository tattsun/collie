// The room: the agents of the sessions I can see, drawn at work in a
// pixel-art office (engine.ts). On unless turned off (Account → Appearance,
// or an admin for everyone who hasn't chosen: Admin → Users); loaded only
// when opened.
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { t } from '../i18n'
import { back, clock, failed, go, groups, homeChat, homeProject, mine, projectById, projects, sessions, shownStatus, turnFailed, userName } from '../store'
import type { Session } from '../types'
import { ago, cls } from '../util'
import { IBack, Spinner } from '../components/icons'
import { AgentBadge, Segmented, StatusDot } from '../components/ui'
import { failedText } from '../components/Sidebar'
import { RoomEngine, type AgentIn, type HomeIn, type Words } from './engine'
import { drawAvatar, loadArt, type Art } from './sprites'

/** Sessions that did nothing new for this long have gone home. */
const RESTING = 30 * 60_000
/** At most this many robots in the room; the busiest go in. */
const MAX = 14
/** Asleep after this long at leisure (as engine.ts draws them). */
const SLEEPY = 10 * 60_000

const SCOPE_KEY = 'collie.room'

const atWork = (s: Session) => s.status === 'starting' || s.status === 'running' || s.status === 'waiting' || !!s.tasks?.length

/** Whether s's robot is in the room: at work, or something new not long ago
 *  (mine also while it is unread: done, waiting or failed). */
function inRoom(s: Session, now: number): boolean {
  if (s.archived || homeChat(s)) return false
  if (atWork(s)) return true
  if (mine(s) && s.unread) return true // a failure is unread until seen
  return now - s.updatedAt < RESTING
}

/** Who needs looking at first: mine waiting, failed, at work, done, the rest. */
function rank(s: Session): number {
  if (s.status === 'waiting') return mine(s) ? 0 : 2
  if (failed(s)) return 1
  if (atWork(s)) return 2
  if (s.unread) return 3
  return 4
}

/** What a session's agent does, in a few words. */
export function doing(s: Session): string {
  if (s.status === 'waiting') return mine(s) ? t('Needs your input') : t('Waiting for {name}', { name: userName(s.owner) })
  if (turnFailed(s)) return failedText(s)
  if (failed(s)) return t('Ended with an error')
  if (s.status === 'starting') return t('Starting')
  if (s.status === 'running') {
    const what = s.activityLabel || ''
    switch (s.activity) {
      case 'edit':
        return what ? t('Editing {what}', { what }) : t('Editing')
      case 'run':
        return what ? t('Running {what}', { what }) : t('Running a command')
      case 'read':
        return what ? t('Reading {what}', { what }) : t('Reading')
      case 'web':
        return what ? t('On the web: {what}', { what }) : t('On the web')
      case 'think':
        return t('Thinking')
      case 'write':
        return t('Writing')
      case 'agent':
        return t('Working with sub-agents')
      case 'tool':
        return what ? t('Using {what}', { what }) : t('Working')
    }
    return t('Working')
  }
  if (s.tasks?.length) return t('{n} in background', { n: s.tasks.length })
  if (s.unread) return t('Done · unread')
  return Date.now() - s.updatedAt > SLEEPY ? t('Asleep') : t('Taking a break')
}

function scopeOf(param: string | undefined): string {
  const want = param || localStorage.getItem(SCOPE_KEY) || 'me'
  return want === 'me' || groups.value.some((g) => g.id === want) ? want : 'me'
}

export function RoomPage({ scope: param }: { scope?: string }) {
  const scope = scopeOf(param)
  const [art, setArt] = useState<Art | null>(null)
  const [artFailed, setArtFailed] = useState(false)
  useEffect(() => {
    loadArt().then(setArt, () => setArtFailed(true))
  }, [])
  useEffect(() => localStorage.setItem(SCOPE_KEY, scope), [scope])
  // The groups whose sessions I can see: theirs is a room each.
  const mineGroups = groups.value.filter((g) => g.myRole || projects.value.some((p) => p.ownerGroup === g.id))
  return (
    <div class="page page-pad room-page">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Room')}</h1>
        <span class="grow" />
        {mineGroups.length > 0 && (
          <Segmented
            value={scope}
            options={[{ value: 'me', label: t('Mine') }, ...mineGroups.map((g) => ({ value: g.id, label: g.name }))]}
            onChange={(v) => go('#/room/' + v, { replace: true })}
          />
        )}
      </div>
      {artFailed ? (
        <p class="dim">{t('The room’s pictures could not be loaded.')}</p>
      ) : !art ? (
        <div class="center pad">
          <Spinner />
        </div>
      ) : (
        <RoomView key={scope} art={art} scope={scope} />
      )}
    </div>
  )
}

function RoomView({ art, scope }: { art: Art; scope: string }) {
  const stage = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const layer = useRef<HTMLDivElement>(null)
  const engine = useRef<RoomEngine | null>(null)
  const [size, setSize] = useState({ w: 256, h: 256 })
  const [selected, setSelected] = useState<string | null>(null)
  const now = clock.value // re-read every 30 s: who has gone to sleep, or home

  const { inside, resting } = useMemo(() => {
    const pmap = projectById.value
    const scoped = sessions.value.filter((s) => (scope === 'me' ? mine(s) : pmap.get(s.projectId)?.ownerGroup === scope))
    const t0 = Date.now()
    const inside = scoped
      .filter((s) => inRoom(s, t0))
      .sort((a, b) => rank(a) - rank(b) || b.updatedAt - a.updatedAt)
      .slice(0, MAX)
    const resting = scoped.filter((s) => !s.archived && !homeChat(s)).length - inside.length
    return { inside, resting }
  }, [sessions.value, projectById.value, scope, now])

  const home = useMemo<HomeIn | null>(() => {
    const h = homeProject.value
    if (!h) return null
    const chats = sessions.value.filter((s) => s.projectId === h.id && !s.archived)
    return { busy: chats.some((s) => s.status === 'running' || s.status === 'starting'), waiting: chats.some((s) => s.status === 'waiting') }
  }, [sessions.value, homeProject.value])

  useEffect(() => {
    const words: Words = {
      needsYou: t('Needs you'),
      waitingFor: (name) => t('Waiting for {name}', { name }),
      done: t('Done'),
      error: t('Error'),
      limit: t('Usage limit'),
      starting: t('Starting'),
      background: (n) => t('{n} in background', { n }),
      home: t('Home'),
    }
    const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
    const e = new RoomEngine(art, canvas.current!, layer.current!, {
      words,
      reduced,
      onSelect: (id) => setSelected((cur) => (id && cur !== id ? id : null)),
      onLayout: (w, h) => setSize({ w, h }),
    })
    engine.current = e
    const ro = new ResizeObserver(([entry]) => e.setWidth(entry.contentRect.width))
    ro.observe(stage.current!.parentElement!)
    e.start()
    return () => {
      ro.disconnect()
      e.destroy()
      engine.current = null
    }
  }, [art])

  useEffect(() => {
    engine.current?.update(
      inside.map(
        (s): AgentIn => ({
          id: s.id,
          agent: s.agent === 'codex' ? 'codex' : 'claude',
          owner: mine(s) ? '' : userName(s.owner),
          status: shownStatus(s),
          activity: s.activity,
          label: s.activityLabel,
          unread: !!s.unread,
          failed: turnFailed(s),
          tasks: s.tasks?.length || 0,
          updatedAt: s.updatedAt,
          commentAt: s.commentAt,
        }),
      ),
      home,
    )
  }, [inside, home])

  useEffect(() => engine.current?.select(selected), [selected])

  const sel = selected === 'home' ? null : inside.find((s) => s.id === selected)
  const h = homeProject.value
  return (
    <div class={cls('room-wrap', size.w > size.h && 'wide')}>
      <div class="room-main">
        <div ref={stage} class={cls('room-stage', size.w > size.h && 'wide')} style={{ aspectRatio: `${size.w} / ${size.h}`, '--room-max': (size.w / 256) * 720 + 'px', '--room-ratio': size.w / size.h }}>
          <canvas ref={canvas} width={256} height={256} aria-hidden="true" />
          <div ref={layer} class="room-layer" aria-hidden="true" />
          {sel && (
            <div class="room-card">
              <div class="room-card-t">
                <StatusDot status={shownStatus(sel)} unread={sel.unread} bg={!!sel.tasks?.length} failed={turnFailed(sel)} />
                <span class="grow ellipsis">{sel.title}</span>
                <AgentBadge agent={sel.agent} small />
              </div>
              <div class="dim small">
                {mine(sel) ? '' : userName(sel.owner) + ' · '}
                {doing(sel)}
              </div>
              {sel.preview && <div class="room-card-p">{sel.preview}</div>}
              <div class="row gap room-card-b">
                <button class="btn small" onClick={() => setSelected(null)}>
                  {t('Close')}
                </button>
                <button class="btn primary small" onClick={() => go('#/s/' + sel.id)}>
                  {t('Open session')}
                </button>
              </div>
            </div>
          )}
          {selected === 'home' && h && (
            <div class="room-card">
              <div class="room-card-t">
                <span class="grow">{t('Home')}</span>
              </div>
              <div class="dim small">{home?.waiting ? t('Needs your input') : home?.busy ? t('Working') : t('Taking a break')}</div>
              <div class="row gap room-card-b">
                <button class="btn small" onClick={() => setSelected(null)}>
                  {t('Close')}
                </button>
                <button class="btn primary small" onClick={() => go('#/p/' + h.id)}>
                  {t('Open Home')}
                </button>
              </div>
            </div>
          )}
        </div>
        {!inside.length && <p class="dim small room-empty">{t('No agents here right now. When an agent of yours starts working, it comes in through the door.')}</p>}
      </div>
      <div class="room-side">
        <section class="card room-list">
          <h3>{t('At the moment')}</h3>
          {inside.map((s) => (
            <button key={s.id} type="button" class={cls('room-row', selected === s.id && 'on')} onClick={() => setSelected(selected === s.id ? null : s.id)}>
              <Avatar art={art} agent={s.agent === 'codex' ? 'codex' : 'claude'} />
              <span class="room-row-main">
                <span class="room-row-t">
                  <span class="ellipsis">{s.title}</span>
                  {!mine(s) && <span class="room-row-who">{userName(s.owner)}</span>}
                </span>
                <span class="room-row-s">
                  <StatusDot status={shownStatus(s)} unread={s.unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
                  <span class="ellipsis">{doing(s)}</span>
                </span>
              </span>
              <span class="room-row-time">{ago(s.updatedAt)}</span>
            </button>
          ))}
          {!inside.length && <p class="dim small">{t('Nobody is in the room.')}</p>}
          {resting > 0 && <p class="dim small room-resting">{t('{n} more sessions have gone home: nothing new in the last 30 minutes.', { n: resting })}</p>}
        </section>
      </div>
    </div>
  )
}

function Avatar({ art, agent }: { art: Art; agent: 'claude' | 'codex' }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (ref.current) drawAvatar(art, ref.current, agent)
  }, [art, agent])
  return <canvas ref={ref} class="room-avatar" width={40} height={40} aria-hidden="true" />
}
