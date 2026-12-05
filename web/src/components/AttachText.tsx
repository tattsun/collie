// Markdown text that holds images and files: an issue's description and
// comments. Pasted, dropped or picked, each is uploaded and written into
// the text where the cursor is, as an image or a link to the file; shown,
// the images open in the viewer and the files download. The server makes
// them the issue's when the text is saved.
import { useRef } from 'preact/hooks'
import type { ComponentChildren, TextareaHTMLAttributes } from 'preact'
import { t } from '../i18n'
import { uploadFile, uploadImage } from '../api'
import { toastError } from '../store'
import { renderAttachedMarkdown } from '../markdown'
import { IClip } from './icons'
import { pastedFiles } from './attach'
import { imagesAsMedia, openViewer } from './Media'

/** The server's limit for an attached file (images are shrunk instead). */
const MAX_FILE = 25 << 20
/** Images shown in place; anything else becomes a link to the file. */
const inlineImage = (f: File) => /^image\/(png|jpeg|gif|webp)$/.test(f.type)
const PENDING = /\]\(#uploading-[a-z0-9]+\)/

/** Whether text still waits for an upload to finish. */
export const uploadingIn = (text: string | null | undefined) => !!text && PENDING.test(text)

/** A name as Markdown link text. */
const mdText = (s: string) => s.replace(/[[\]\\]/g, '\\$&')

type TextareaProps = Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'value' | 'onInput' | 'ref'>

/** children: buttons at the end of the bar under the text (Send, Save). */
export function AttachTextarea({
  value,
  setValue,
  children,
  ...rest
}: { value: string; setValue: (f: (v: string) => string) => void; children?: ComponentChildren } & TextareaProps) {
  const ta = useRef<HTMLTextAreaElement>(null)
  const pick = useRef<HTMLInputElement>(null)
  const add = (files: File[]) => {
    let text = ta.current ? ta.current.value : value
    let at = ta.current ? ta.current.selectionEnd : text.length
    for (const f of files) {
      const image = inlineImage(f)
      if (!image && f.size > MAX_FILE) {
        toastError(new Error(t('{name} is larger than 25 MB', { name: f.name })))
        continue
      }
      const name = mdText(f.name || (image ? 'image' : 'file'))
      const holder = `${image ? '!' : ''}[${t('Uploading {name}…', { name })}](#uploading-${Math.random().toString(36).slice(2, 10)})`
      // An image is a paragraph of its own (not part of a list above it);
      // a file is a link within the line.
      const pre = text.slice(0, at)
      const lead = image ? (pre === '' || pre.endsWith('\n\n') ? '' : pre.endsWith('\n') ? '\n' : '\n\n') : pre === '' || /\s$/.test(pre) ? '' : ' '
      const piece = lead + holder + (image ? '\n\n' : ' ')
      text = pre + piece + text.slice(at)
      at += piece.length
      const done = (md: string) => setValue((v) => v.replace(holder, md))
      ;(image ? uploadImage(f).then((r) => `![${name}](${r.url})`) : uploadFile(f).then((r) => `[${mdText(r.name)}](/api/files/${r.id})`))
        .then(done)
        .catch((e) => {
          toastError(e)
          done('')
        })
    }
    const next = text
    setValue(() => next)
    requestAnimationFrame(() => {
      const el = ta.current
      if (el) {
        el.focus()
        el.selectionStart = el.selectionEnd = Math.min(at, el.value.length)
      }
    })
  }
  return (
    <div class="attach-text">
      <textarea
        {...rest}
        ref={ta}
        value={value}
        onInput={(e) => {
          const v = (e.target as HTMLTextAreaElement).value
          setValue(() => v)
        }}
        onPaste={(e) => {
          const files = pastedFiles(e)
          if (files.length) {
            e.preventDefault()
            add(files)
          }
        }}
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          const files = Array.from(e.dataTransfer?.files || [])
          if (files.length) {
            e.preventDefault()
            add(files)
          }
        }}
      />
      <div class="attach-text-bar">
        <button type="button" class="link-btn small" onClick={() => pick.current?.click()}>
          <IClip size={13} /> {t('Attach images or files')}
        </button>
        <input
          ref={pick}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            const el = e.target as HTMLInputElement
            if (el.files) add(Array.from(el.files))
            el.value = ''
          }}
        />
        {children && <span class="attach-text-end">{children}</span>}
      </div>
    </div>
  )
}

/** Markdown with the images and files of an issue: images open in the viewer. */
export function AttachedMarkdown({ src, class: c }: { src: string; class?: string }) {
  return (
    <div
      class={c ? 'md ' + c : 'md'}
      dangerouslySetInnerHTML={{ __html: renderAttachedMarkdown(src) }}
      onClick={(e) => {
        const a = (e.target as HTMLElement).closest('a.md-img')
        if (!a) return
        e.preventDefault()
        const links = Array.from((e.currentTarget as HTMLElement).querySelectorAll('a.md-img'))
        const ids = links.map((l) => (l.getAttribute('href') || '').split('/').pop() || '')
        openViewer(imagesAsMedia(ids), Math.max(0, links.indexOf(a)))
      }}
    />
  )
}
