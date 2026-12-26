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
import { doubleTaps, fits, fitScale, imageMax, imageTap, swipe } from '../zoom'
import { closeOverlayBack, openOverlay, route, timeline } from '../store'
import { t } from '../i18n'
import { IBack, IChevron, ICode, IExpand, IExternal, ISide, IX } from './icons'
import { FileChips } from './attach'
import { useZoom } from './useZoom'

const url = (id: string, js = false) => `/api/uploads/${encodeURIComponent(id)}${js ? '?js=1' : ''}`

/** What the viewer shows: a file of the chat's, or an image at an address of
 *  its own (src), such as a project's file. */
export type Viewed = Media & { src?: string }
const srcOf = (m: Viewed) => m.src ?? url(m.id)

type View = 'image' | 'video' | 'html'
const viewOf = (m: Media): View => (m.mime.startsWith('video/') ? 'video' : m.mime.startsWith('text/html') ? 'html' : 'image')

/** Images given by upload name (attachments, screenshots in tool results). */
export const imagesAsMedia = (ids: string[]): Media[] => ids.map((id) => ({ id, mime: 'image/' + (id.split('.').pop() || 'png') }))

/** Where files were opened from: a session's chat, and the item in it. */
type From = { sid: string; item: string }

const viewer = signal<{ list: Viewed[]; index: number; from?: From } | null>(null)

export function openViewer(list: Viewed[], index: number, from?: From) {
  viewer.value = { list, index, from }
  // A history entry of its own: a back swipe closes the viewer, not the screen under it.
  openOverlay(() => (viewer.value = null))
}

/** A tap in a page of Markdown (a file, the manual): opens the image under it,
 *  with the page's others next to it. Not one that is a link or a button. */
export function openImageOf(e: MouseEvent) {
  const own = (i: Element) => !i.closest('a, button')
  const img = e.target as HTMLImageElement
  if (img.tagName !== 'IMG' || !img.naturalWidth || !own(img)) return
  const all = Array.from((e.currentTarget as HTMLElement).querySelectorAll('img')).filter(own)
  openViewer(
    all.map((i) => ({ id: i.src, src: i.src, mime: 'image/*', caption: i.alt })),
    all.indexOf(img),
  )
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

/** Safari's own events for a trackpad's pinch (iOS sends them for fingers too). */
type GestureEvent = UIEvent & { scale: number; clientX: number; clientY: number }

/** An image in the viewer: fits the screen, and zooms by itself, with a
 *  pinch or a double tap where the fingers are. Zoomed, it is moved about
 *  by scrolling. onZoom: whether it is zoomed; onAside: a click next to it. */
function ZoomImage({ m, onZoom, onAside }: { m: Viewed; onZoom: (on: boolean) => void; onAside: () => void }) {
  const taps = useRef(doubleTaps())
  const wasZoomed = useRef(false)
  /** The scale that fits it to the stage, as the CSS does until it is zoomed. */
  const fit = () => {
    const [el, im] = [z.stage.current, z.img.current]
    return el && im?.naturalWidth ? fitScale({ w: el.offsetWidth, h: el.offsetHeight }, im.naturalWidth, im.naturalHeight, 1) : 0
  }
  const zoomed = () => !!z.stage.current?.hasAttribute('data-zoomed')
  const z = useZoom({
    limits: () => [fit(), imageMax(fit())],
    // (As it is on screen: until it is zoomed, that follows the screen as it turns.)
    scale: () => (z.img.current?.naturalWidth ? z.img.current.getBoundingClientRect().width / z.img.current.naturalWidth : 0),
    show(im, scale) {
      const on = !fits(scale, fit())
      z.stage.current!.toggleAttribute('data-zoomed', on)
      im.style.width = on ? `${im.naturalWidth * scale}px` : ''
      im.style.height = on ? `${im.naturalHeight * scale}px` : ''
      onZoom(on)
    },
    follow: true,
  })

  useEffect(() => {
    onZoom(false)
    const onKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey && !e.metaKey) z.key(e, fit())
    }
    window.addEventListener('keydown', onKey)
    // Safari on a Mac sends these for a trackpad's pinch, and no wheel. On
    // iOS they come along with the touches, which do the work there.
    let from = 0
    const onGesture = (e: Event) => {
      const g = e as GestureEvent
      g.preventDefault()
      if (z.pinching()) return
      if (g.type === 'gesturestart') {
        from = z.scale()
        return
      }
      const r = z.stage.current!.getBoundingClientRect()
      z.zoom(from * g.scale, g.clientX - r.left, g.clientY - r.top)
    }
    const el = z.stage.current!
    el.addEventListener('gesturestart', onGesture)
    el.addEventListener('gesturechange', onGesture)
    return () => {
      window.removeEventListener('keydown', onKey)
      el.removeEventListener('gesturestart', onGesture)
      el.removeEventListener('gesturechange', onGesture)
    }
  }, [])

  return (
    <div
      class="viewer-zoom"
      ref={z.stage}
      {...z.touch}
      onTouchStart={(e) => {
        if (e.touches.length > 1) taps.current.drop()
        z.touch.onTouchStart(e)
      }}
      onPointerDown={(e) => {
        wasZoomed.current = zoomed()
        // (Not on the stage's own scrollbars.)
        if (e.isPrimary && e.button === 0 && e.target !== e.currentTarget) taps.current.down(e.clientX, e.clientY, e.timeStamp)
        else taps.current.drop()
      }}
      onPointerCancel={() => taps.current.drop()}
      onPointerUp={(e) => {
        if (!e.isPrimary || !taps.current.up(e.clientX, e.clientY, e.timeStamp)) return
        const r = z.stage.current!.getBoundingClientRect()
        z.zoom(zoomed() ? fit() : imageTap(fit()), e.clientX - r.left, e.clientY - r.top)
      }}
      // (A double click would select the image. A long press still offers to save it.)
      onMouseDown={(e) => e.detail > 1 && e.preventDefault()}
      onClick={(e) => e.target !== z.img.current && !wasZoomed.current && onAside()}
    >
      <div class="viewer-canvas">
        <img ref={z.img} class={m.src && 'checker'} src={srcOf(m)} alt={m.caption || m.name || ''} />
      </div>
    </div>
  )
}

/** Full-screen viewer; mounted once at the app's root. */
export function Viewer() {
  const v = viewer.value
  const [js, setJs] = useState(false)
  /** Where a finger went down, for a swipe: one finger, on what isn't zoomed. */
  const touch = useRef<{ x: number; y: number } | null>(null)
  const zoomed = useRef(false)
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
        <a class="icon-btn" href={srcOf(cur)} target="_blank" rel="noopener noreferrer" title={t('Open in a new tab')} aria-label={t('Open in a new tab')}>
          <IExternal size={17} />
        </a>
        <button class="icon-btn" onClick={close} title={t('Close')} aria-label={t('Close')}>
          <IX size={18} />
        </button>
      </div>
      <div
        class="viewer-stage"
        onClick={(e) => e.target === e.currentTarget && close()}
        onTouchStart={(e) => {
          const [a, b] = [e.touches[0], e.touches[1]]
          touch.current = b || (view === 'image' && zoomed.current) ? null : { x: a.clientX, y: a.clientY }
        }}
        onTouchEnd={(e) => {
          const s = touch.current
          touch.current = null
          if (!s || view === 'html') return
          const to = swipe(e.changedTouches[0].clientX - s.x, e.changedTouches[0].clientY - s.y)
          if (to) go(to)
        }}
      >
        {view === 'image' && <ZoomImage key={`${v.index} ${cur.id}`} m={cur} onZoom={(on) => (zoomed.current = on)} onAside={close} />}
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
