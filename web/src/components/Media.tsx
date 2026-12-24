// What agents show the user: images, screen recordings and HTML pages
// (show_media), and screenshots seen in tool results.
//
// HTML pages (and SVG) come from the agent and are untrusted. They are only
// ever loaded into a sandboxed iframe without allow-same-origin, and the
// server sends them with a CSP sandbox of its own (so they get an opaque
// origin even when opened directly): no access to Collie's cookies, storage
// or API, no forms, popups or navigation of the app, and nothing loaded
// from the network. Scripts are off unless the user turns them on for the
// page being viewed; even then they stay sandboxed and offline.
//
// On a wide screen, what is opened from a session's chat shows beside the
// chat, so the user can talk about it with the agent while looking at it;
// the full-screen viewer is a button away. Elsewhere it opens full screen.
import { signal } from '@preact/signals'
import { useEffect, useRef, useState } from 'preact/hooks'
import type { ComponentChildren } from 'preact'
import type { Item, Media } from '../types'
import { cls } from '../util'
import { closeOverlayBack, openOverlay, route, timeline } from '../store'
import { t } from '../i18n'
import { IBack, IChevron, ICode, IExpand, IExternal, ISide, IX } from './icons'
import { FileChips } from './attach'

const url = (id: string, js = false) => `/api/uploads/${encodeURIComponent(id)}${js ? '?js=1' : ''}`

type View = 'image' | 'video' | 'html'
const viewOf = (m: Media): View => (m.mime.startsWith('video/') ? 'video' : m.mime.startsWith('text/html') ? 'html' : 'image')

/** Images given by upload name (attachments, screenshots in tool results). */
export const imagesAsMedia = (ids: string[]): Media[] => ids.map((id) => ({ id, mime: 'image/' + (id.split('.').pop() || 'png') }))

/** Where files were opened from: a session's chat, and the item in it. */
type From = { sid: string; item: string }

const viewer = signal<{ list: Media[]; index: number; from?: From } | null>(null)

export function openViewer(list: Media[], index: number, from?: From) {
  viewer.value = { list, index, from }
  // A history entry of its own: a back swipe closes the viewer, not the screen under it.
  openOverlay(() => (viewer.value = null))
}

// ---------------------------------------------------------------- beside the chat

/** Room for the sidebar, the chat and a file side by side. */
const splitQuery = matchMedia('(min-width: 1100px)')
const canSplit = signal(splitQuery.matches)
splitQuery.addEventListener('change', () => (canSplit.value = splitQuery.matches))

/** follow: it was the latest file the agent showed, so a newer one takes its place. */
type Side = { list: Media[]; index: number; item: string; follow: boolean }

/** What each session shows beside its chat, by session id. */
const sides = signal<Record<string, Side>>({})

function setSide(sid: string, s: Side | null) {
  const next = { ...sides.value }
  if (s) next[sid] = s
  else delete next[sid]
  sides.value = next
}

/** The session whose chat is on screen (where the files are opened from). */
function chatOnScreen(): string {
  const r = route.value
  return r.name === 'session' && r.id && r.tab === 'chat' ? r.id : ''
}

const fromChat = (item: string): From | undefined => {
  const sid = chatOnScreen()
  return sid ? { sid, item } : undefined
}

/** The last files the agent showed in a session (show_media). */
const lastShown = (sid: string) => timeline(sid).items.value.findLast((it) => it.kind === 'media' && !!it.media?.length)

function besideChat(sid: string, list: Media[], index: number, item: string) {
  setSide(sid, { list, index, item, follow: lastShown(sid)?.id === item })
}

/** Opens files from the chat on screen: beside it when there is room, else full screen. */
export function openMedia(list: Media[], index: number, item: string) {
  const from = fromChat(item)
  if (from && canSplit.value) besideChat(from.sid, list, index, item)
  else openViewer(list, index, from)
}

/** The bit of the item's files shown beside the chat (-1: none). */
function shownBeside(item: string): number {
  const s = canSplit.value ? sides.value[chatOnScreen()] : undefined
  return s?.item === item ? s.index : -1
}

/** An untrusted HTML page. Never add allow-same-origin: with scripts it would let the page lift its own sandbox. */
function PageFrame({ m, js = false, class: c, lazy }: { m: Media; js?: boolean; class?: string; lazy?: boolean }) {
  return (
    <iframe
      // A fresh element per mode: a changed sandbox attribute only applies to later navigations.
      key={m.id + (js ? ':js' : '')}
      class={c}
      sandbox={js ? 'allow-scripts' : ''}
      src={url(m.id, js)}
      referrerpolicy="no-referrer"
      loading={lazy ? 'lazy' : undefined}
      title={m.caption || m.name || 'HTML'}
    />
  )
}

/** onFull: full screen (onOpen may show it beside the chat); on: shown there. */
function Tile({ m, onOpen, onFull, on, action }: { m: Media; onOpen: () => void; onFull: () => void; on?: boolean; action?: ComponentChildren }) {
  const v = viewOf(m)
  return (
    <figure class={cls('media-tile', v, on && 'on')}>
      {v === 'image' && (
        <button class="media-img" onClick={onOpen} aria-label={t('Open')}>
          {/* Its size keeps its room until it has loaded: the chat doesn't move then. */}
          <img src={url(m.id)} width={m.width} height={m.height} loading="lazy" alt={m.caption || m.name || ''} />
        </button>
      )}
      {v === 'video' && <video src={url(m.id)} controls playsInline preload="metadata" />}
      {v === 'html' && (
        <div class="media-page">
          <PageFrame m={m} lazy />
          <button class="media-page-open" onClick={onOpen}>
            <span class="pill">
              <ICode size={13} /> {t('Open preview')}
            </span>
          </button>
        </div>
      )}
      <figcaption>
        <span class="media-cap">
          {m.caption && <span>{m.caption}</span>}
          {m.name && <span class="dim mono">{m.name}</span>}
        </span>
        {action}
        <button class="icon-btn tiny" onClick={onFull} title={t('Full screen')} aria-label={t('Full screen')}>
          <IExpand size={13} />
        </button>
      </figcaption>
    </figure>
  )
}

/** Files the agent showed with show_media, or attached with attach_files
 *  (to download). action: shown with each tile (comments on the item, see
 *  Comments.tsx). */
export function MediaCard({ item, action }: { item: Item; action?: ComponentChildren }) {
  const list = item.media || []
  const on = shownBeside(item.id)
  return (
    <div class="media-card">
      {item.text && <div class="media-title">{item.text}</div>}
      {list.length > 0 && (
        <div class={cls('media-grid', list.length === 1 && 'one')}>
          {list.map((m, i) => (
            <Tile
              key={m.id}
              m={m}
              on={on === i}
              onOpen={() => openMedia(list, i, item.id)}
              onFull={() => openViewer(list, i, fromChat(item.id))}
              action={action}
            />
          ))}
        </div>
      )}
      {!!item.files?.length && <FileChips files={item.files} />}
    </div>
  )
}

/** Small thumbnails of a chat item's images (item: its id). */
export function Thumbstrip({ ids, item, class: c }: { ids: string[]; item: string; class?: string }) {
  const list = imagesAsMedia(ids)
  const on = shownBeside(item)
  return (
    <div class={cls('shots', c)}>
      {list.map((m, i) => (
        <button key={m.id} class={cls('shot', on === i && 'on')} onClick={() => openMedia(list, i, item)} aria-label={t('Open')}>
          <img src={url(m.id)} loading="lazy" alt="" />
        </button>
      ))}
    </div>
  )
}

/** Full-screen viewer; mounted once at the app's root. */
export function Viewer() {
  const v = viewer.value
  const [js, setJs] = useState(false)
  const touch = useRef<{ x: number; y: number } | null>(null)
  const cur = v ? v.list[v.index] : null
  const n = v ? v.list.length : 0

  const close = () => closeOverlayBack()
  const go = (d: number) => {
    const s = viewer.value
    if (s && s.list.length > 1) viewer.value = { ...s, index: (s.index + d + s.list.length) % s.list.length }
  }

  // Scripts are allowed for one page at a time, never carried over.
  useEffect(() => setJs(false), [cur?.id])
  useEffect(() => {
    if (!v) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
      else if (e.key === 'ArrowLeft') go(-1)
      else if (e.key === 'ArrowRight') go(1)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [!!v])

  if (!v || !cur) return null
  const view = viewOf(cur)
  return (
    <div class={cls('viewer', view)} role="dialog" aria-modal="true" aria-label={cur.caption || cur.name || t('Preview')}>
      <div class="viewer-bar">
        {n > 1 && <span class="viewer-count">{`${v.index + 1} / ${n}`}</span>}
        <span class="viewer-name">
          {cur.caption && <span>{cur.caption}</span>}
          {cur.name && <span class="dim mono">{cur.name}</span>}
        </span>
        {view === 'html' && (
          <button class={cls('btn small', js ? 'danger' : 'ghost')} onClick={() => setJs(!js)} title={t('Scripts run sandboxed and offline, without access to Collie.')}>
            <ICode size={13} /> {js ? t('Stop scripts') : t('Run scripts')}
          </button>
        )}
        {v.from && canSplit.value && (
          <button
            class="icon-btn"
            onClick={() => {
              besideChat(v.from!.sid, v.list, v.index, v.from!.item)
              close()
            }}
            title={t('Show beside the chat')}
            aria-label={t('Show beside the chat')}
          >
            <ISide size={17} />
          </button>
        )}
        {/* Never with scripts: a page of its own could navigate away with what it read. */}
        <a class="icon-btn" href={url(cur.id)} target="_blank" rel="noopener noreferrer" title={t('Open in a new tab')} aria-label={t('Open in a new tab')}>
          <IExternal size={17} />
        </a>
        <button class="icon-btn" onClick={close} title={t('Close')} aria-label={t('Close')}>
          <IX size={18} />
        </button>
      </div>
      <div
        class="viewer-stage"
        onClick={(e) => e.target === e.currentTarget && close()}
        onTouchStart={(e) => (touch.current = { x: e.touches[0].clientX, y: e.touches[0].clientY })}
        onTouchEnd={(e) => {
          const s = touch.current
          touch.current = null
          if (!s || view === 'html') return
          const dx = e.changedTouches[0].clientX - s.x
          const dy = e.changedTouches[0].clientY - s.y
          if (Math.abs(dx) > 60 && Math.abs(dx) > 2 * Math.abs(dy)) go(dx < 0 ? 1 : -1)
        }}
      >
        {view === 'image' && <img key={cur.id} src={url(cur.id)} alt={cur.caption || cur.name || ''} />}
        {view === 'video' && <video key={cur.id} src={url(cur.id)} controls autoPlay playsInline />}
        {view === 'html' && <PageFrame m={cur} js={js} class="viewer-page" />}
        {n > 1 && (
          <>
            <button class="viewer-nav prev" onClick={() => go(-1)} aria-label={t('Previous')}>
              <IBack size={22} />
            </button>
            <button class="viewer-nav next" onClick={() => go(1)} aria-label={t('Next')}>
              <IChevron size={22} />
            </button>
          </>
        )}
      </div>
      {view === 'html' && (
        <div class={cls('viewer-note', js && 'on')}>
          {js ? t('Scripts are running — sandboxed, offline and without access to Collie.') : t('Scripts are off and nothing is loaded from the network.')}
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------- the panel

const WIDTH_KEY = 'collie.side.width'
/** The panel's share of the width beside the chat, as the user left it. */
const sideWidth = signal(Number(localStorage.getItem(WIDTH_KEY)) || 0.5)
const setWidth = (w: number) => (sideWidth.value = Math.min(0.8, Math.max(0.2, w)))
const keepWidth = () => localStorage.setItem(WIDTH_KEY, String(sideWidth.value))

/** A session's chat, with the file it shows beside it (see openMedia). */
export function BesideChat({ sid, children }: { sid: string; children: ComponentChildren }) {
  const s = canSplit.value ? sides.value[sid] : undefined
  const box = useRef<HTMLDivElement>(null)
  const [drag, setDrag] = useState(false)

  // A newer file shown by the agent (its next version, say) takes the place of the latest one.
  const last = s?.follow ? lastShown(sid) : undefined
  useEffect(() => {
    if (s && last && last.id !== s.item) setSide(sid, { list: last.media!, index: 0, item: last.id, follow: true })
  }, [last?.id, s?.item])

  const dragTo = (x: number) => {
    const r = box.current!.getBoundingClientRect()
    setWidth((r.right - x) / r.width)
  }
  return (
    <div class={cls('chat-split', drag && 'dragging')} ref={box} style={s ? { '--side-w': `${sideWidth.value * 100}%` } : undefined}>
      <div class="chat-col">{children}</div>
      {s && (
        <>
          <div
            class="split-handle"
            role="separator"
            aria-orientation="vertical"
            aria-label={t('Resize')}
            aria-valuenow={Math.round(sideWidth.value * 100)}
            aria-valuemin={20}
            aria-valuemax={80}
            tabIndex={0}
            onPointerDown={(e) => {
              e.preventDefault()
              ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
              setDrag(true)
            }}
            onPointerMove={(e) => drag && dragTo(e.clientX)}
            onPointerUp={() => {
              setDrag(false)
              keepWidth()
            }}
            onPointerCancel={() => setDrag(false)}
            onDblClick={() => {
              setWidth(0.5)
              keepWidth()
            }}
            onKeyDown={(e) => {
              const d = e.key === 'ArrowLeft' ? 0.05 : e.key === 'ArrowRight' ? -0.05 : 0
              if (!d) return
              e.preventDefault()
              setWidth(sideWidth.value + d)
              keepWidth()
            }}
          />
          <SidePanel sid={sid} s={s} />
        </>
      )}
    </div>
  )
}

function SidePanel({ sid, s }: { sid: string; s: Side }) {
  const [js, setJs] = useState(false)
  const n = s.list.length
  const cur = s.list[Math.min(s.index, n - 1)]
  // Scripts are allowed for one page at a time, never carried over.
  useEffect(() => setJs(false), [cur?.id])
  if (!cur) return null
  const view = viewOf(cur)
  const go = (d: number) => setSide(sid, { ...s, index: (s.index + d + n) % n })
  const full = () => openViewer(s.list, s.index, { sid, item: s.item })
  return (
    <aside class={cls('side', view)} aria-label={cur.caption || cur.name || t('Preview')}>
      <div class="side-bar">
        {n > 1 && (
          <span class="side-steps">
            <button class="icon-btn tiny" onClick={() => go(-1)} title={t('Previous')} aria-label={t('Previous')}>
              <IBack size={15} />
            </button>
            <span class="side-count">{`${s.index + 1} / ${n}`}</span>
            <button class="icon-btn tiny" onClick={() => go(1)} title={t('Next')} aria-label={t('Next')}>
              <IChevron size={15} />
            </button>
          </span>
        )}
        <span class="side-name">
          {cur.caption && <span>{cur.caption}</span>}
          {cur.name && <span class="dim mono">{cur.name}</span>}
        </span>
        {view === 'html' && (
          <button class={cls('btn small', js ? 'danger' : 'ghost')} onClick={() => setJs(!js)} title={t('Scripts run sandboxed and offline, without access to Collie.')}>
            <ICode size={13} /> {js ? t('Stop scripts') : t('Run scripts')}
          </button>
        )}
        <button class="icon-btn" onClick={full} title={t('Full screen')} aria-label={t('Full screen')}>
          <IExpand size={16} />
        </button>
        {/* Never with scripts, as in the viewer. */}
        <a class="icon-btn" href={url(cur.id)} target="_blank" rel="noopener noreferrer" title={t('Open in a new tab')} aria-label={t('Open in a new tab')}>
          <IExternal size={16} />
        </a>
        <button class="icon-btn" onClick={() => setSide(sid, null)} title={t('Close')} aria-label={t('Close')}>
          <IX size={17} />
        </button>
      </div>
      <div class="side-stage">
        {view === 'image' && <img key={cur.id} src={url(cur.id)} alt={cur.caption || cur.name || ''} onClick={full} />}
        {view === 'video' && <video key={cur.id} src={url(cur.id)} controls playsInline />}
        {view === 'html' && <PageFrame m={cur} js={js} class="side-page" />}
      </div>
      {view === 'html' && (
        <div class={cls('side-note', js && 'on')}>
          {js ? t('Scripts are running — sandboxed, offline and without access to Collie.') : t('Scripts are off and nothing is loaded from the network.')}
        </div>
      )}
    </aside>
  )
}
