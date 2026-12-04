// Reactions: whoever can see a session reacts with an emoji to one of its
// timeline items (a message, a reply, files the agent showed) or to a
// comment, as in a chat app. Like comments they never reach the agent, and
// they notify nobody. See the server's session/reactions.go.
import { signal } from '@preact/signals'
import { useEffect, useRef } from 'preact/hooks'
import type { Reaction, Session, Thread } from '../types'
import { api } from '../api'
import { me, setItemReactions, toastError, userName } from '../store'
import { cls } from '../util'
import { lang, t } from '../i18n'
import { upsertThread } from './Comments'
import { IReact } from './icons'

/** What a reaction goes on: a timeline item or a comment. */
export type ReactTarget = { item: string } | { comment: string }

const GROUPS: { label: () => string; emoji: string[] }[] = [
  {
    label: () => t('Smileys'),
    emoji: '😀 😄 😂 🤣 😊 🙂 😉 😍 🥰 😘 😎 🤩 🥳 😇 😌 🤗 🤔 🤨 😐 🙄 😅 😬 😮 😲 😳 🥺 😢 😭 😤 😡 🤯 😱 🤫 😴 🤒 🤮'.split(' '),
  },
  {
    label: () => t('Gestures'),
    emoji: '👍 👎 👏 🙌 🙏 🤝 💪 👀 👋 ✌️ 🤞 👌 👉 👆 ☝️ ✋ 🤷 🙋 🙇 🧠'.split(' '),
  },
  {
    label: () => t('Symbols'),
    emoji: '❤️ 🧡 💛 💚 💙 💜 🖤 🤍 💯 🔥 ✨ ⭐ 🌟 ⚡ 💥 💡 ✅ ☑️ ✔️ ❌ ❗ ❓ ⚠️ 🚫 🆗 🆕 🔴 🟡 🟢 🔵'.split(' '),
  },
  {
    label: () => t('Objects'),
    emoji: '🎉 🎊 🚀 🏆 🥇 🎯 📌 📎 📝 📊 📈 📉 🐛 🔧 🛠️ 🔒 🔑 💻 📱 ⏰ ⏳ ☕ 🍣 🍺 🍕 🌈 ☀️ 🌙 🐶 🐱 🦊 🐢'.split(' '),
  },
]
const QUICK = ['👍', '❤️', '😂', '🎉', '👀', '🙏', '✅', '🔥']
const RECENT_KEY = 'collie.emoji.recent'

/** The emoji to offer first: the ones used last, then the usual ones. */
function quick(): string[] {
  let recent: string[] = []
  try {
    recent = JSON.parse(localStorage.getItem(RECENT_KEY) || '[]')
  } catch {}
  return [...new Set([...recent.filter((e) => typeof e === 'string'), ...QUICK])].slice(0, QUICK.length)
}

function used(emoji: string) {
  const list = [emoji, ...quick().filter((e) => e !== emoji)].slice(0, QUICK.length)
  localStorage.setItem(RECENT_KEY, JSON.stringify(list))
}

/** Adds my reaction with emoji, or takes it back (on false). */
export async function react(s: Session, target: ReactTarget, emoji: string, on: boolean) {
  try {
    const res = await api<{ thread?: Thread; item?: string; reactions: Reaction[] }>('POST', `/api/sessions/${s.id}/reactions`, { ...target, emoji, on })
    if (res.thread) upsertThread(s.id, res.thread)
    else if (res.item) setItemReactions(s.id, res.item, res.reactions)
  } catch (e) {
    toastError(e)
  }
}

/** Who reacted, in words: "Bob and you". */
function whoReacted(r: Reaction): string {
  const meId = me.value?.id
  const names = r.by.map((id) => (id === meId ? t('you') : userName(id)))
  try {
    return new Intl.ListFormat(lang.value, { type: 'conjunction' }).format(names)
  } catch {
    return names.join(', ')
  }
}

// ---------------------------------------------------------------- picking an emoji

const picking = signal<{ s: Session; target: ReactTarget; mine: string[]; rect: DOMRect } | null>(null)
/** Who reacted with an emoji, shown on a long press of its chip. */
const showing = signal<{ text: string; rect: DOMRect } | null>(null)

function openPicker(e: Event, s: Session, target: ReactTarget, list: Reaction[] | undefined) {
  e.stopPropagation()
  const meId = me.value?.id || ''
  const mine = (list || []).filter((r) => r.by.includes(meId)).map((r) => r.emoji)
  picking.value = { s, target, mine, rect: (e.currentTarget as HTMLElement).getBoundingClientRect() }
}

/** The button that opens the emoji picker. */
export function ReactButton({ s, target, list, class: c }: { s: Session; target: ReactTarget; list?: Reaction[]; class?: string }) {
  return (
    <button type="button" class={cls('rx-add', c)} onClick={(e) => openPicker(e, s, target, list)} title={t('Add reaction')} aria-label={t('Add reaction')}>
      <IReact size={15} />
    </button>
  )
}

/** The reactions to something: a chip per emoji (tap to join in or take
 *  yours back; long-press or hover for who), and a button to add one. */
export function ReactionRow({ s, target, list }: { s: Session; target: ReactTarget; list?: Reaction[] }) {
  if (!list?.length) return null
  const meId = me.value?.id || ''
  return (
    <div class="rx-row">
      {list.map((r) => (
        <Chip key={r.emoji} r={r} mine={r.by.includes(meId)} onToggle={(on) => react(s, target, r.emoji, on)} />
      ))}
      <ReactButton s={s} target={target} list={list} />
    </div>
  )
}

function Chip({ r, mine, onToggle }: { r: Reaction; mine: boolean; onToggle: (on: boolean) => void }) {
  const timer = useRef<number>(0)
  const longPressed = useRef(false)
  const who = whoReacted(r)
  const show = (el: HTMLElement) => (showing.value = { text: `${r.emoji} ${who}`, rect: el.getBoundingClientRect() })
  const stop = () => clearTimeout(timer.current)
  useEffect(() => stop, [])
  return (
    <button
      type="button"
      class={cls('rx', mine && 'me')}
      title={who}
      aria-pressed={mine}
      aria-label={`${r.emoji} ${r.by.length}: ${who}`}
      onPointerDown={(e) => {
        longPressed.current = false
        const el = e.currentTarget as HTMLElement
        stop()
        timer.current = window.setTimeout(() => {
          longPressed.current = true
          show(el)
        }, 450)
      }}
      onPointerUp={stop}
      onPointerLeave={stop}
      onPointerCancel={stop}
      onContextMenu={(e) => {
        e.preventDefault()
        longPressed.current = true
        show(e.currentTarget as HTMLElement)
      }}
      onClick={(e) => {
        e.stopPropagation()
        if (longPressed.current) {
          longPressed.current = false
          return
        }
        onToggle(!mine)
      }}
    >
      <span class="rx-e">{r.emoji}</span>
      <span class="rx-n">{r.by.length}</span>
    </button>
  )
}

/** The emoji picker and the "who reacted" label, once per page. */
export function ReactionLayer() {
  const p = picking.value
  const w = showing.value
  useEffect(() => {
    if (!p && !w) return
    const close = (e: KeyboardEvent) => e.key === 'Escape' && ((picking.value = null), (showing.value = null))
    const away = () => (showing.value = null)
    document.addEventListener('keydown', close)
    if (w) setTimeout(() => document.addEventListener('pointerdown', away, { once: true }), 0)
    return () => {
      document.removeEventListener('keydown', close)
      document.removeEventListener('pointerdown', away)
    }
  }, [p, w])
  return (
    <>
      {w && (
        <div class="rx-who" role="status" style={place(w.rect, 260, 40)}>
          {w.text}
        </div>
      )}
      {p && <Picker p={p} />}
    </>
  )
}

/** Where a floating box of about w×h goes next to rect: below it, else
 *  above, kept on the screen. */
function place(rect: DOMRect, w: number, h: number): Record<string, string> {
  const left = Math.max(8, Math.min(rect.left, window.innerWidth - w - 8))
  const below = rect.bottom + 6 + h < window.innerHeight
  return below ? { left: `${left}px`, top: `${rect.bottom + 6}px` } : { left: `${left}px`, bottom: `${window.innerHeight - rect.top + 6}px` }
}

function Picker({ p }: { p: NonNullable<typeof picking.value> }) {
  const close = () => (picking.value = null)
  const pick = (emoji: string) => {
    const on = !p.mine.includes(emoji)
    if (on) used(emoji)
    close()
    react(p.s, p.target, emoji, on)
  }
  const sheet = window.innerWidth < 600
  const cell = (e: string) => (
    <button type="button" key={e} class={cls('rx-cell', p.mine.includes(e) && 'me')} onClick={() => pick(e)} aria-label={e}>
      {e}
    </button>
  )
  return (
    <div class={cls('rx-scrim', sheet && 'sheet')} onClick={close}>
      <div class="rx-pick" role="dialog" aria-label={t('Add reaction')} style={sheet ? undefined : place(p.rect, 320, 340)} onClick={(e) => e.stopPropagation()}>
        <div class="rx-quick">{quick().map(cell)}</div>
        <div class="rx-groups">
          {GROUPS.map((g) => (
            <section key={g.emoji[0]}>
              <h4>{g.label()}</h4>
              <div class="rx-grid">{g.emoji.map(cell)}</div>
            </section>
          ))}
        </div>
      </div>
    </div>
  )
}
