// The room: the agents of the sessions I can see, drawn at work in a
// pixel-art office (engine.ts) as the crew their owners have (crew.ts),
// each drawn as the avatar its owner picked (avatars.ts); my crew members
// off duty rest in the lounge. On unless turned off (Settings → Look and
// language; an admin, there too, for everyone who hasn't chosen); loaded
// only when opened.
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { lang, t } from '../i18n'
import { back, clock, failed, go, groups, homeChat, homeProject, me, mine, projectById, projects, sessionPrefs, sessions, shownStatus, toastError, turnFailed, userById, userName } from '../store'
import type { Session } from '../types'
import { cls } from '../util'
import { Ago } from '../components/Ago'
import { IBack, IMute, ISound, IX, Spinner } from '../components/icons'
import { AgentBadge, Popover, Segmented, StatusDot, Toggle } from '../components/ui'
import { patchSessionPrefs } from '../components/SessionPrefs'
import { continuesText } from '../components/AutoContinue'
import { failedText } from '../components/AutoContinue'
import { RoomEngine, type AgentIn, type HomeIn, type Lines, type Words } from './engine'
import { AVAILABLE, drawAvatar, loadArt, loadChar, type Art } from './sprites'
import { crewmate, crewNumbers, level, records, type CrewRecord, type Crewmate, type Like, type Topper } from './crew'
import { avatarName, avatarOf } from './avatars'
import { musicNow, play, roomOpen, setSound, soundPrefs, tracks } from './sound'
import { addOwn, loadOwn, removeOwn } from './ownMusic'

/** Sessions that did nothing new for this long have gone home. */
const RESTING = 30 * 60_000
/** At most this many crew at work in the room; the busiest go in. */
const MAX = 14
/** My crew members off duty in the lounge: at most this many, and fewer
 *  when the room is full. */
const OFF_DUTY = 5
const CROWD = 10
/** Asleep after this long at leisure (as engine.ts draws them). */
const SLEEPY = 10 * 60_000
/** A session made this recently is news: its crew member is cheered. */
const NEWS = 2 * 60_000

const SCOPE_KEY = 'collie.room'

const atWork = (s: Session) => s.status === 'starting' || s.status === 'running' || s.status === 'waiting' || !!s.tasks?.length

/** Whether s's crew member is in the room: at work, or something new not long ago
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
  if (s.autoContinue && s.status !== 'running' && s.status !== 'starting') return continuesText(s)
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

function likesText(l: Like): string {
  switch (l) {
    case 'coffee':
      return t('Loves coffee')
    case 'games':
      return t('Loves the arcade')
    case 'books':
      return t('Loves books')
    case 'naps':
      return t('Loves naps')
    case 'chats':
      return t('Loves a chat')
    case 'dog':
      return t('Loves the dog')
  }
}

function lines(): Lines {
  return {
    chats: [
      [t('Coffee?'), t('Yes please!')],
      [t('Nice work today'), t('You too!')],
      [t('Tests all green?'), t('All green!')],
      [t('Any bugs?'), t('Not anymore')],
      [t('That diff was huge'), t('Ship it!')],
      [t('Who left a TODO?'), t('Not me!')],
      [t('Snack break?'), t('Always!')],
      [t('Read the docs?'), t('Skimmed them…')],
      [t('Tabs or spaces?'), t('Let’s not.')],
    ],
    likes: {
      coffee: [t('Perfect brew ☕'), t('One more cup…')],
      games: [t('New high score!'), t('One more round!')],
      books: [t('What a good book'), t('Just one more chapter')],
      naps: [t('So comfy…'), t('Five more minutes…')],
      chats: [t('Hey, guess what!'), t('Did you hear?')],
      dog: [t('Good dog!'), t('So fluffy…')],
    },
    tapIdle: [t('Hi!'), t('Got a task for me?'), t('Ready when you are!')],
    tapWork: [t('On it!'), t('Almost there…'), t('Working hard!')],
    tapWaiting: [t('Need your call!'), t('Over here!')],
    tapDone: [t('All done!'), t('Take a look!')],
    arrive: [t('I’m on it!'), t('Let’s go!'), t('My turn!')],
    done: [t('Done!'), t('Finished!'), t('Ta-da!')],
    cheer: [t('Nice!'), t('Well done!'), t('Great job!')],
    oops: [t('Oops…'), t('Uh-oh…')],
    woken: [t('Huh? I’m up!'), t('…five more minutes')],
  }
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
        <SoundMenu />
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

/** The character someone picked (mine as I just picked it). */
function avatarFor(owner: string): string {
  return avatarOf(owner === me.value?.id ? sessionPrefs.value.avatar : userById.value.get(owner)?.avatar).id
}

/** A crew member in the room: on duty (with its session) or off. */
interface Member {
  who: Crewmate
  owner: string
  s?: Session
  rec?: CrewRecord
}

function RoomView({ art, scope }: { art: Art; scope: string }) {
  const stage = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const layer = useRef<HTMLDivElement>(null)
  const engine = useRef<RoomEngine | null>(null)
  const [size, setSize] = useState({ w: 512, h: 256 })
  const [selected, setSelected] = useState<string | null>(null)
  const now = clock.value // re-read every 30 s: who has gone to sleep, or home
  const meId = me.value?.id || ''
  const ownerOf = (s: Session) => s.owner || meId
  void lang.value // names follow the language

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

  // My crew's records, from all my sessions (archived ones too).
  const recs = useMemo(() => records(sessions.value, meId, ownerOf), [sessions.value, meId])

  const members = useMemo(() => {
    const nums = crewNumbers(inside, ownerOf)
    const on: Member[] = inside.map((s) => {
      const owner = ownerOf(s)
      const n = nums.get(s.id)!
      return { who: crewmate(owner, n), owner, s, rec: owner === meId ? recs.get(n) : undefined }
    })
    const busy = new Set(on.filter((m) => m.owner === meId).map((m) => m.who.n))
    const off: Member[] =
      scope !== 'me'
        ? []
        : [...recs.entries()]
            .filter(([n]) => !busy.has(n))
            .sort((a, b) => b[1].last.updatedAt - a[1].last.updatedAt)
            .slice(0, Math.max(0, Math.min(OFF_DUTY, CROWD - on.length)))
            .map(([n, rec]) => ({ who: crewmate(meId, n), owner: meId, rec }))
    return { on, off }
  }, [inside, recs, scope, meId, lang.value])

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
      lines: lines(),
    }
    const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches
    const e = new RoomEngine(art, canvas.current!, layer.current!, {
      words,
      reduced,
      onSound: play,
      onSelect: (key) => setSelected(key),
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
  }, [art, lang.value])

  // The sound plays while the room is open.
  useEffect(() => {
    roomOpen(true)
    return () => roomOpen(false)
  }, [])

  // The characters drawn: each loaded once someone in the room has it.
  const avatars = [...new Set([...members.on, ...members.off].map((m) => avatarFor(m.owner)))].sort().join(' ')
  useEffect(() => {
    for (const id of avatars.split(' ')) void loadChar(art, id)
  }, [art, avatars])

  useEffect(() => {
    const input = (m: Member): AgentIn => {
      const s = m.s
      const avatar = avatarFor(m.owner)
      return {
        key: m.who.key,
        sid: s?.id || '',
        crew: m.who,
        avatar,
        voice: avatarOf(avatar).voice ?? 'pop',
        agent: s?.agent || ('claude' as const),
        owner: m.owner === meId ? '' : userName(m.owner),
        status: s ? shownStatus(s) : 'idle',
        activity: s?.activity,
        label: s?.activityLabel,
        unread: !!s?.unread,
        failed: s ? turnFailed(s) : undefined,
        tasks: s?.tasks?.length || 0,
        updatedAt: s?.updatedAt || 0,
        commentAt: s?.commentAt,
        offDuty: !s,
      }
    }
    engine.current?.update([...members.on, ...members.off].map(input), home)
  }, [members, home, avatars])

  // A new member, or a member's new level, is cheered: a session made in the
  // last couple of minutes did it.
  const cheered = useRef(new Set<string>())
  useEffect(() => {
    const fresh = Date.now() - NEWS
    for (const [n, rec] of recs) {
      const who = crewmate(meId, n)
      const lv = level(rec.sessions)
      let text = ''
      if (rec.since > fresh) text = t('{name} joined the crew!', { name: who.name })
      else if (rec.last.createdAt > fresh && lv > level(rec.sessions - 1)) text = t('Level up! Lv {n}', { n: lv })
      const id = who.key + ':' + rec.sessions
      if (!text || cheered.current.has(id)) continue
      cheered.current.add(id)
      // once it is in the room
      setTimeout(() => engine.current?.announce(who.key, text), 1500)
    }
  }, [recs])

  useEffect(() => engine.current?.select(selected), [selected])

  const all = [...members.on, ...members.off]
  const sel = selected && selected !== 'home' ? (all.find((m) => m.who.key === selected) ?? crewOnly(selected)) : null
  function crewOnly(key: string): Member | null {
    const [owner, n] = [key.slice(0, key.lastIndexOf(':')), Number(key.slice(key.lastIndexOf(':') + 1))]
    if (owner !== meId || !recs.has(n)) return null
    return { who: crewmate(owner, n), owner, rec: recs.get(n) }
  }
  const h = homeProject.value
  const wide = size.w > size.h
  return (
    <div class={cls('room-wrap', wide && 'wide')}>
      <div class="room-main">
        <div ref={stage} class={cls('room-stage', wide && 'wide')} style={{ aspectRatio: `${size.w} / ${size.h}`, '--room-max': (size.w / 256) * 720 + 'px', '--room-ratio': size.w / size.h }}>
          <canvas ref={canvas} width={512} height={256} aria-hidden="true" />
          <div ref={layer} class="room-layer" aria-hidden="true" />
          {sel && <CrewCard art={art} m={sel} onClose={() => setSelected(null)} />}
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
        {!all.length && <p class="dim small room-empty">{t('No agents here right now. When an agent of yours starts working, it comes in through the door.')}</p>}
      </div>
      <div class="room-side">
        <section class="card room-list">
          <h3>{t('At the moment')}</h3>
          {members.on.map((m) => {
            const s = m.s!
            return (
              <button key={s.id} type="button" class={cls('room-row', selected === m.who.key && 'on')} onClick={() => setSelected(selected === m.who.key ? null : m.who.key)}>
                <Avatar art={art} avatar={avatarFor(m.owner)} topper={m.who.topper} />
                <span class="room-row-main">
                  <span class="room-row-t">
                    <span class="ellipsis">{s.title}</span>
                    {!mine(s) && <span class="room-row-who">{userName(s.owner)}</span>}
                  </span>
                  <span class="room-row-s">
                    <StatusDot status={shownStatus(s)} unread={s.unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
                    <span class="ellipsis">
                      <b class="room-row-name">{m.who.name}</b> · {doing(s)}
                    </span>
                  </span>
                </span>
                <span class="room-row-time">
                  <Ago at={s.updatedAt} />
                </span>
              </button>
            )
          })}
          {!members.on.length && <p class="dim small">{t('Nobody is at work.')}</p>}
          {resting > 0 && <p class="dim small room-resting">{t('{n} more sessions have gone home: nothing new in the last 30 minutes.', { n: resting })}</p>}
        </section>
        <AvatarPicker art={art} />
        {scope === 'me' && recs.size > 0 && (
          <section class="card room-crew">
            <h3>{t('Your crew')}</h3>
            <div class="room-crew-grid">
              {[...recs.entries()]
                .sort((a, b) => a[0] - b[0])
                .map(([n, rec]) => {
                  const who = crewmate(meId, n)
                  return (
                    <button key={n} type="button" class={cls('room-mate', selected === who.key && 'on')} onClick={() => setSelected(selected === who.key ? null : who.key)}>
                      <Avatar art={art} avatar={avatarFor(meId)} topper={who.topper} />
                      <span class="room-mate-n">{who.name}</span>
                      <span class="room-mate-lv">{t('Lv {n}', { n: level(rec.sessions) })}</span>
                    </button>
                  )
                })}
            </div>
          </section>
        )}
      </div>
    </div>
  )
}

function since(ms: number): string {
  return new Intl.DateTimeFormat(lang.value === 'ja' ? 'ja-JP' : 'en', { month: 'short', day: 'numeric' }).format(new Date(ms))
}

function CrewCard({ art, m, onClose }: { art: Art; m: Member; onClose: () => void }) {
  const s = m.s
  const rec = m.rec
  const last = !s && rec?.last
  return (
    <div class="room-card">
      <div class="room-card-who">
        <Avatar art={art} avatar={avatarFor(m.owner)} topper={m.who.topper} big />
        <div class="room-card-id">
          <div class="room-card-name">
            <b>{m.who.name}</b>
            {rec && <span class="room-lv">{t('Lv {n}', { n: level(rec.sessions) })}</span>}
            {m.owner !== me.value?.id && <span class="dim small">{userName(m.owner)}</span>}
          </div>
          <div class="dim small">
            {likesText(m.who.likes)}
            {rec && ' · ' + t('{n} sessions so far', { n: rec.sessions })}
            {rec && ' · ' + t('since {date}', { date: since(rec.since) })}
          </div>
        </div>
      </div>
      {s ? (
        <>
          <div class="room-card-t">
            <StatusDot status={shownStatus(s)} unread={s.unread} bg={!!s.tasks?.length} failed={turnFailed(s)} />
            <span class="grow ellipsis">{s.title}</span>
            <AgentBadge agent={s.agent} small />
          </div>
          <div class="dim small">{doing(s)}</div>
          {s.preview && <div class="room-card-p">{s.preview}</div>}
        </>
      ) : (
        <div class="dim small">{last ? t('Off duty · last on “{title}”', { title: last.title }) : t('Off duty')}</div>
      )}
      <div class="row gap room-card-b">
        <button class="btn small" onClick={onClose}>
          {t('Close')}
        </button>
        {s ? (
          <button class="btn primary small" onClick={() => go('#/s/' + s.id)}>
            {t('Open session')}
          </button>
        ) : (
          last && (
            <button class="btn small" onClick={() => go('#/s/' + last.id)}>
              {t('Open last session')}
            </button>
          )
        )}
      </div>
    </div>
  )
}

/** A character facing the viewer (with a crew member's topper). */
function Avatar({ art, avatar, topper, big }: { art: Art; avatar: string; topper?: Topper; big?: boolean }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    let live = true
    const draw = () => live && ref.current && drawAvatar(art, ref.current, avatar, topper)
    draw()
    void loadChar(art, avatar).then(draw)
    return () => {
      live = false
    }
  }, [art, avatar, topper])
  return <canvas ref={ref} class={cls('room-avatar', big && 'big')} width={40} height={44} aria-hidden="true" />
}

/** My character: what all my agents are drawn as, for everyone. */
function AvatarPicker({ art }: { art: Art }) {
  const [open, setOpen] = useState(false)
  const mine = avatarFor(me.value?.id || '')
  async function pick(id: string) {
    const was = sessionPrefs.value
    sessionPrefs.value = { ...was, avatar: id } // at once; the server confirms
    try {
      await patchSessionPrefs({ avatar: id })
    } catch (e) {
      sessionPrefs.value = was
      toastError(e)
    }
  }
  return (
    <section class="card room-me">
      <div class="room-me-row">
        <Avatar art={art} avatar={mine} big />
        <div class="grow">
          <b>{t('Your character')}</b>
          <div class="dim small">{t('{name}: your agents look like this, to everyone in your rooms.', { name: avatarName(avatarOf(mine)) })}</div>
        </div>
        <button class="btn small" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? t('Done') : t('Change')}
        </button>
      </div>
      {open && (
        <div class="room-pick-grid" role="radiogroup" aria-label={t('Your character')}>
          {AVAILABLE.map((a) => (
            <button key={a.id} type="button" role="radio" aria-checked={a.id === mine} class={cls('room-mate', a.id === mine && 'on')} onClick={() => void pick(a.id)}>
              <Avatar art={art} avatar={a.id} />
              <span class="room-mate-n">{avatarName(a)}</span>
            </button>
          ))}
        </div>
      )}
    </section>
  )
}

/** Sound on this device: off unless turned on; then the crew at work and
 *  music (the build's, or added here from the device). */
function SoundMenu() {
  const p = soundPrefs.value
  const list = tracks()
  const now = musicNow()
  const file = useRef<HTMLInputElement>(null)
  const [adding, setAdding] = useState(false)
  useEffect(() => void loadOwn(), [])
  async function add(files: FileList | null) {
    if (!files?.length) return
    setAdding(true)
    let last = ''
    for (const f of [...files]) {
      try {
        last = await addOwn(f)
      } catch (e) {
        toastError(e)
      }
    }
    setAdding(false)
    if (last) setSound({ music: 'own:' + last })
  }
  async function remove(id: string) {
    try {
      await removeOwn(id.slice(4))
    } catch (e) {
      toastError(e)
    }
  }
  const row = (id: string, label: string, own: boolean) => (
    <div key={id} class={cls('room-track', now === id && 'on')}>
      <button type="button" role="radio" aria-checked={now === id} class="room-track-pick" onClick={() => setSound({ music: id })}>
        <span class="room-track-dot" aria-hidden="true" />
        <span class="ellipsis">{label}</span>
      </button>
      {own && (
        <button type="button" class="icon-btn small" aria-label={t('Remove {name}', { name: label })} title={t('Remove')} onClick={() => void remove(id)}>
          <IX size={14} />
        </button>
      )}
    </div>
  )
  return (
    <Popover align="right" label={t('Sound')} title={t('Sound')} trigger={<span class="icon-btn">{p.on ? <ISound size={18} /> : <IMute size={18} />}</span>}>
      <div class="room-sound">
        <Toggle checked={p.on} onChange={(on) => setSound({ on })} label={t('Sound')} hint={t('On this device: the crew at work, and music if you pick some.')} />
        <div class="room-sound-l dim small">{t('Music')}</div>
        <div class="room-sound-music" role="radiogroup" aria-label={t('Music')}>
          {row('', t('No music'), false)}
          {list.map((x) => row(x.id, x.label, x.own))}
        </div>
        <button type="button" class="btn small room-sound-add" disabled={adding} onClick={() => file.current?.click()}>
          {adding ? <Spinner /> : t('Add music from this device…')}
        </button>
        <input ref={file} type="file" accept="audio/*" multiple hidden onChange={(e) => {
          const el = e.target as HTMLInputElement
          void add(el.files).then(() => (el.value = ''))
        }} />
        <div class="dim small">{t('What you add stays on this device. It isn’t uploaded to Collie.')}</div>
        <label class="room-sound-vol">
          <span class="dim small">{t('Volume')}</span>
          <input type="range" min={0} max={1} step={0.05} value={p.volume} onInput={(e) => setSound({ volume: Number((e.target as HTMLInputElement).value) })} />
        </label>
      </div>
    </Popover>
  )
}
