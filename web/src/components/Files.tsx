import { effect, signal } from '@preact/signals'
import { Fragment } from 'preact'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { XHR, frontDoorExpired, uploadError } from '../frontdoor'
import { authed, back, go, route, toast, toastError } from '../store'
import { lang, t, ts } from '../i18n'
import { ago, cls, copyText, isTouch } from '../util'
import { Ago } from './Ago'
import { fileSize } from './attach'
import { highlightLines, languageOf, type Line } from '../highlight'
import { joinPath, renderDoc, type DocOptions } from '../docmd'
import { mathExtensions, mathReady } from '../markdown'
import { diagramBlock, diagramsDrawn } from '../diagram'
import { coloredCode } from '../codeColors'
import { shownTheme } from '../theme'
import { Menu, type MenuItem } from './ui'
import { openImageOf, openViewer } from './Media'
import { PdfView } from './PdfView'
import {
  IBack,
  IChevron,
  ICode,
  ICopy,
  IDownload,
  IEdit,
  IEye,
  IFile,
  IFilePlus,
  IFolder,
  IFolderPlus,
  IImage,
  ILink,
  IMore,
  IRefresh,
  IRename,
  ITrash,
  IUpload,
  Spinner,
} from './icons'

/** The Files tab: the folder a session works in (or a project's folder),
 *  to look around in, download from, upload to, and change: edit text
 *  files, rename and delete. A tree whose folders open in place; a file
 *  (?file=) shows beside it on a wide screen, and as a screen of its own
 *  on a phone. Markdown shows as a page and PDFs as their pages. */

type Entry = { name: string; kind: 'dir' | 'file' | 'other'; link?: boolean; size: number; mtime: number }
type Listing = { name: string; path: string; entries: Entry[]; truncated?: boolean; writable: boolean; readOnly?: string }

/** The server's limit for one uploaded file. */
const MAX_UPLOAD = 2 * 1024 ** 3
/** How much of a text file the preview shows. */
const PREVIEW_BYTES = 256 * 1024
/** The largest file that can be edited here. */
const EDIT_BYTES = 1024 * 1024

const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name)
const parentDir = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '')
const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1)
/** Whether p is dir or in it. */
const within = (p: string, dir: string) => p === dir || p.startsWith(dir + '/')
const q = encodeURIComponent

function ext(name: string) {
  const i = name.lastIndexOf('.')
  return i > 0 ? name.slice(i + 1).toLowerCase() : ''
}
const IMAGE = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'ico', 'svg'])
const VIDEO = new Set(['mp4', 'webm'])
const MARKDOWN = new Set(['md', 'markdown', 'mdown', 'mkd'])
/** Files not worth reading as text. */
const BINARY = new Set(
  [
    'zip gz tgz bz2 xz zst 7z rar tar jar war whl doc docx xls xlsx ppt pptx odt ods odp key numbers pages mov avi mkv mp3 m4a wav flac ogg aac heic',
    'avif tif tiff psd exe dll so dylib o a class pyc wasm bin iso dmg woff woff2 ttf otf sqlite db',
  ]
    .join(' ')
    .split(' '),
)

// ---------------------------------------------------------------- uploads

type Job = { file: File; rel: string }
/** An upload batch under way; stop cancels it. */
type Upload = { n: number; i: number; name: string; sent: number; total: number; stop: AbortController }

/** Uploads under way, by folder API: they carry on when the tab is left. */
const uploads = signal<ReadonlyMap<string, Upload>>(new Map())
/** Bumped when files were changed from here (an upload batch ended, a
 *  file was made, saved, renamed or deleted), to list the folders again. */
const changed = signal(0)

class UploadError extends ApiError {
  constructor(
    message: string,
    status: number,
    public code?: string,
  ) {
    super(message, status)
  }
}

function put(url: string, file: File, onProgress: (n: number) => void, setAbort: (f: () => void) => void): Promise<void> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    x.open('PUT', url)
    x.setRequestHeader('Content-Type', 'application/octet-stream')
    x.setRequestHeader(XHR, 'XMLHttpRequest')
    x.upload.onprogress = (e) => onProgress(e.loaded)
    x.onload = () => {
      if (x.status >= 200 && x.status < 300) return resolve()
      if (x.status === 401 && !frontDoorExpired(x.status, x.getResponseHeader('Content-Type'))) authed.value = false
      let data: { error?: string; code?: string } = {}
      try {
        data = JSON.parse(x.responseText)
      } catch {
        /* not JSON */
      }
      const why = data.error || uploadError(x.status, x.getResponseHeader('Content-Type')) || x.statusText || t('Upload failed')
      reject(new UploadError(why, x.status, data.code))
    }
    // (A proxy that refuses a large file may cut the connection instead
    // of answering.)
    x.onerror = () => reject(new UploadError(file.size > 100e6 ? uploadError(413, null) : t('Upload failed'), 0))
    x.onabort = () => reject(new UploadError('aborted', 0, 'aborted'))
    setAbort(() => x.abort())
    x.send(file)
  })
}

async function startUpload(base: string, dir: string, jobs: Job[]) {
  if (uploads.value.has(base)) {
    toast(t('Wait for the current upload to finish.'), 'error')
    return
  }
  const tooBig = jobs.filter((j) => j.file.size > MAX_UPLOAD)
  jobs = jobs.filter((j) => j.file.size <= MAX_UPLOAD)
  const failed = tooBig.map((j) => t('{name} is larger than 2 GB', { name: j.rel }))
  let cancelled = false
  let abort = () => {}
  const stop = new AbortController()
  stop.signal.addEventListener('abort', () => {
    cancelled = true
    abort()
  })
  const set = (u: Upload | null) => {
    const next = new Map(uploads.value)
    if (u) next.set(base, u)
    else next.delete(base)
    uploads.value = next
  }
  let ok = 0
  const exists: Job[] = []
  const run = async (list: Job[], replace: boolean) => {
    const total = list.reduce((a, j) => a + j.file.size, 0)
    let sent = 0
    for (const [i, j] of list.entries()) {
      if (cancelled) return
      set({ n: list.length, i: i + 1, name: j.rel, sent, total, stop })
      const before = sent
      try {
        await put(
          `${base}?path=${q(join(dir, j.rel))}${replace ? '&replace=1' : ''}`,
          j.file,
          (loaded) => set({ n: list.length, i: i + 1, name: j.rel, total, sent: before + loaded, stop }),
          (f) => (abort = f),
        )
        ok++
      } catch (e) {
        const err = e as UploadError
        if (err.code === 'aborted') return
        if (err.code === 'exists' && !replace) exists.push(j)
        else failed.push(`${j.rel}: ${ts(err.message)}`)
        if (err.status === 401) cancelled = true
      }
      sent = before + j.file.size
    }
  }
  const leave = (e: BeforeUnloadEvent) => e.preventDefault()
  addEventListener('beforeunload', leave)
  try {
    await run(jobs, false)
    if (!cancelled && exists.length) {
      const names =
        exists
          .slice(0, 5)
          .map((j) => j.rel)
          .join('\n') + (exists.length > 5 ? '\n…' : '')
      const ask = exists.length === 1 ? t('“{name}” is already there. Replace it?', { name: exists[0].rel }) : t('{n} files are already there. Replace them?', { n: exists.length }) + '\n\n' + names
      if (confirm(ask)) await run(exists, true)
    }
  } finally {
    removeEventListener('beforeunload', leave)
    set(null)
    changed.value++
  }
  if (failed.length) toast(t('Some files were not uploaded'), 'error', { detail: failed.slice(0, 5).join('\n') + (failed.length > 5 ? '\n…' : ''), ms: 10000 })
  else if (ok) toast(ok === 1 ? t('Uploaded 1 file') : t('Uploaded {n} files', { n: ok }))
}

/** The files (and the files in folders) dropped on the page. */
async function dropped(dt: DataTransfer): Promise<Job[]> {
  // Entries have to be taken while the drop event lasts.
  const entries = Array.from(dt.items)
    .filter((i) => i.kind === 'file')
    .map((i) => i.webkitGetAsEntry?.())
    .filter((e): e is FileSystemEntry => !!e)
  if (!entries.length) return Array.from(dt.files).map((file) => ({ file, rel: file.name }))
  const out: Job[] = []
  const walk = async (e: FileSystemEntry, prefix: string): Promise<void> => {
    if (e.isFile) {
      const file = await new Promise<File>((res, rej) => (e as FileSystemFileEntry).file(res, rej))
      out.push({ file, rel: prefix + e.name })
    } else if (e.isDirectory) {
      const reader = (e as FileSystemDirectoryEntry).createReader()
      for (;;) {
        const batch = await new Promise<FileSystemEntry[]>((res, rej) => reader.readEntries(res, rej))
        if (!batch.length) break
        for (const c of batch) await walk(c, prefix + e.name + '/')
      }
    }
  }
  for (const e of entries) await walk(e, '')
  return out
}

function picked(files: FileList | null): Job[] {
  return Array.from(files || []).map((file) => ({ file, rel: file.webkitRelativePath || file.name }))
}

function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.appendChild(a)
  a.click()
  a.remove()
}

/** Sends a file's content (a new file, an edited one). */
async function putFile(url: string, body: BodyInit, headers: Record<string, string> = {}): Promise<void> {
  const r = await fetch(url, { method: 'PUT', credentials: 'same-origin', headers: { [XHR]: 'XMLHttpRequest', 'Content-Type': 'application/octet-stream', ...headers }, body })
  if (r.ok) return
  const ctype = r.headers.get('Content-Type')
  if (r.status === 401 && !frontDoorExpired(r.status, ctype)) authed.value = false
  const data: { error?: string; code?: string } = await r.json().catch(() => ({}))
  throw new UploadError(data.error || uploadError(r.status, ctype) || r.statusText, r.status, data.code)
}

// ---------------------------------------------------------------- edits

/** A file being edited: what it says now, what it said when it was read
 *  (with its ETag then), and whether its lines ended in CRLF (a textarea
 *  has LF only). Kept when the file or the tab is left, until saved or
 *  dropped. By draftKey. */
type Draft = { text: string; orig: string; etag: string; crlf: boolean }
const drafts = new Map<string, Draft>()
/** Bumped when a draft comes, goes, or first differs from the file. */
const draftsChanged = signal(0)
const draftKey = (base: string, path: string) => `${base}\0${path}`
const unsaved = (d: Draft | undefined) => !!d && d.text !== d.orig
/** The path of a draft of base's, or null. */
const draftPath = (base: string, key: string) => (key.startsWith(base + '\0') ? key.slice(base.length + 1) : null)
/** A new file to open for editing. */
let editNext = ''

/** Leaving the page asks first while an edit isn't saved. */
const guard = (e: BeforeUnloadEvent) => e.preventDefault()
function draftsUpdated() {
  draftsChanged.value++
  if ([...drafts.values()].some(unsaved)) addEventListener('beforeunload', guard)
  else removeEventListener('beforeunload', guard)
}

/** Forgets what the tree knew of p and what is in it. */
function forget(tr: Tree, p: string) {
  for (const k of [...tr.nodes.keys()]) if (k && within(k, p)) tr.nodes.delete(k)
  for (const k of [...tr.open]) if (within(k, p)) tr.open.delete(k)
}

/** Leaves the file shown: beside the tree, its place empties; on a phone,
 *  back to the tree. */
function closeFile(hash: string) {
  if (splitQuery.matches) go(hash, { replace: true })
  else back(hash)
}

/** Deletes path (a folder, dir, with all it holds) once confirmed. */
async function removeEntry(base: string, hash: string, path: string, dir: boolean) {
  const name = baseName(path)
  const ask = dir ? t('Delete the folder “{name}” and everything in it? This can’t be undone.', { name }) : t('Delete “{name}”? This can’t be undone.', { name })
  if (!confirm(ask)) return
  try {
    await api('DELETE', `${base}?path=${q(path)}`)
  } catch (e) {
    toastError(e)
    return
  }
  const tr = treeOf(base)
  forget(tr, path)
  if (within(tr.selected, path)) {
    tr.selected = parentDir(path)
    tr.selectedDir = true
  }
  for (const k of [...drafts.keys()]) {
    const p = draftPath(base, k)
    if (p !== null && within(p, path)) drafts.delete(k)
  }
  draftsUpdated()
  const file = route.value.query.get('file')
  if (file && within(file, path)) closeFile(hash)
  toast(t('Deleted “{name}”', { name }))
  changed.value++
}

/** Renames path, or moves it with a name that has folders in it. */
async function renameEntry(base: string, hash: string, path: string) {
  const name = baseName(path)
  const to = prompt(t('New name for “{name}”', { name }), name)?.trim()
  if (!to || to === name) return
  const dest = joinPath(parentDir(path), to)
  if (!dest || dest.startsWith('..')) {
    toast(ts('not a path inside the folder'), 'error')
    return
  }
  try {
    await api('POST', `${base}/rename`, { from: path, to: dest })
  } catch (e) {
    toastError(e)
    return
  }
  const moved = (p: string) => dest + p.slice(path.length)
  const tr = treeOf(base)
  const open = [...tr.open].filter((k) => within(k, path))
  forget(tr, path)
  for (const k of open) tr.open.add(moved(k))
  for (const a of ancestors(dest)) tr.open.add(a)
  if (within(tr.selected, path)) tr.selected = moved(tr.selected)
  for (const [k, d] of [...drafts]) {
    const p = draftPath(base, k)
    if (p === null || !within(p, path)) continue
    drafts.delete(k)
    drafts.set(draftKey(base, moved(p)), d)
  }
  draftsUpdated()
  const file = route.value.query.get('file')
  if (file && within(file, path)) go(`${hash}?file=${q(moved(file))}`, { replace: true })
  changed.value++
}

/** What a row's menu offers. */
function entryItems(base: string, hash: string, path: string, kind: Entry['kind'], writable: boolean): MenuItem[] {
  const items: MenuItem[] = []
  if (kind === 'dir') items.push({ label: t('Download (.zip)'), icon: <IDownload size={14} />, onClick: () => zipFolder(base, path) })
  if (kind === 'file') items.push({ label: t('Download'), icon: <IDownload size={14} />, onClick: () => download(`${base}/download?path=${q(path)}`) })
  items.push({ label: t('Copy the path'), icon: <ICopy size={14} />, onClick: () => copyText(path).then((ok) => ok && toast(t('Copied the path'))) })
  // (git's own folder makes the folder a repository: the server keeps it.)
  return writable && baseName(path) !== '.git' ? [...items, ...changeItems(base, hash, path, kind === 'dir')] : items
}

/** Rename and Delete, for a row's menu and a file's. */
function changeItems(base: string, hash: string, path: string, dir: boolean): MenuItem[] {
  return [
    { label: t('Rename…'), icon: <IRename size={14} />, onClick: () => renameEntry(base, hash, path) },
    { label: t('Delete…'), icon: <ITrash size={14} />, danger: true, onClick: () => removeEntry(base, hash, path, dir) },
  ]
}

/** Downloads a folder as a zip. Checked first: a failed download wouldn't
 *  say why (too large, say). */
async function zipFolder(base: string, dir: string) {
  toast(t('Preparing the zip…'))
  try {
    await api('GET', `${base}/zip?check=1&path=${q(dir)}`)
    download(`${base}/zip?path=${q(dir)}`)
  } catch (e) {
    toastError(e)
  }
}

// ---------------------------------------------------------------- tree

/** A folder in the tree: its listing once loaded. */
type FolderNode = { listing?: Listing; error?: string; loading?: boolean }
/** One folder's tree, kept while the tab is left: the listings, the open
 *  folders, what was last chosen (a folder, or a file in one) and how far
 *  the list was scrolled. */
type Tree = { nodes: Map<string, FolderNode>; open: Set<string>; selected: string; selectedDir: boolean; scroll: number }
const trees = new Map<string, Tree>()

function treeOf(base: string): Tree {
  let tr = trees.get(base)
  if (!tr) {
    tr = { nodes: new Map(), open: new Set(), selected: '', selectedDir: true, scroll: 0 }
    trees.set(base, tr)
  }
  return tr
}

/** The folders a path is in, outermost first ("" excluded). */
function ancestors(p: string): string[] {
  const parts = p.split('/')
  return parts.slice(0, -1).map((_, i) => parts.slice(0, i + 1).join('/'))
}

/** Wide enough to show the tree and a file side by side. */
const splitQuery = matchMedia('(min-width: 1000px)')
function useSplit() {
  const [split, setSplit] = useState(splitQuery.matches)
  useEffect(() => {
    const on = () => setSplit(splitQuery.matches)
    splitQuery.addEventListener('change', on)
    return () => splitQuery.removeEventListener('change', on)
  }, [])
  return split
}

export function FilesView({ base, hash, refreshKey }: { base: string; hash: string; refreshKey?: unknown }) {
  const file = route.value.query.get('file')
  // A folder to choose (a link to one in a Markdown file).
  const dir = route.value.query.get('dir')
  const split = useSplit()
  const fileHash = (p: string) => `${hash}?file=${q(p)}`
  // On a phone a file is a screen of its own: Back returns to the tree as it was.
  if (file && !split) return <FilePreview key={file} base={base} hash={hash} path={file} onBack={() => back(hash)} />
  const tree = <TreeView key={base} base={base} hash={hash} file={file} dir={dir} split={split} fileHash={fileHash} refreshKey={refreshKey} />
  if (!split) return tree
  return (
    <div class="files-split">
      <div class="files-pane">{tree}</div>
      <div class="files-pane preview">{file ? <FilePreview key={file} base={base} hash={hash} path={file} /> : <div class="dim pad files-pick">{t('Choose a file to see it here.')}</div>}</div>
    </div>
  )
}

type Row = { kind: 'entry'; e: Entry; path: string; dir: string; depth: number } | { kind: 'note'; text: string; dir: string; depth: number; error?: boolean; loading?: boolean }

function TreeView({
  base,
  hash,
  file,
  dir,
  split,
  fileHash,
  refreshKey,
}: {
  base: string
  hash: string
  file: string | null
  dir: string | null
  split: boolean
  fileHash: (p: string) => string
  refreshKey?: unknown
}) {
  const tr = treeOf(base)
  const [, setVersion] = useState(0)
  const bump = () => setVersion((v) => v + 1)
  const [dropTo, setDropTo] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)
  const folderInput = useRef<HTMLInputElement>(null)
  const listEl = useRef<HTMLDivElement>(null)
  const crumbsEl = useRef<HTMLElement>(null)
  const upload = uploads.value.get(base)

  const load = async (dir: string) => {
    const n = tr.nodes.get(dir) || {}
    tr.nodes.set(dir, { ...n, loading: true })
    bump()
    try {
      tr.nodes.set(dir, { listing: await api<Listing>('GET', `${base}?path=${q(dir)}`) })
    } catch (e) {
      if (dir && e instanceof ApiError && e.status === 404) {
        // Gone since: close it.
        tr.nodes.delete(dir)
        tr.open.delete(dir)
      } else tr.nodes.set(dir, { listing: n.listing, error: e instanceof Error ? e.message : String(e) })
    }
    bump()
  }
  const refresh = async () => {
    setBusy(true)
    await Promise.all(['', ...tr.open].map(load))
    setBusy(false)
  }
  useEffect(() => {
    refresh()
  }, [refreshKey, changed.value])
  void draftsChanged.value

  // A file opened by its address (or from the preview): show it in the tree.
  useEffect(() => {
    if (!file) return
    for (const a of ancestors(file)) {
      if (!tr.open.has(a)) {
        tr.open.add(a)
        if (!tr.nodes.get(a)?.listing) load(a)
      }
    }
    tr.selected = file
    tr.selectedDir = false
    bump()
  }, [file])
  useEffect(() => {
    if (dir === null) return
    if (dir) tr.open.add(dir)
    choose(dir)
  }, [dir])

  // Coming back from a file on a phone: where the list was.
  useLayoutEffect(() => {
    const el = listEl.current?.closest('.tab-body, .files-pane')
    if (el) el.scrollTop = tr.scroll
    return () => {
      if (el) tr.scroll = el.scrollTop
    }
  }, [])

  const root = tr.nodes.get('')?.listing
  const writable = !!root?.writable
  // Where uploads, new folders and the zip go: the folder chosen last, or the one of the file chosen.
  const target = tr.selectedDir ? tr.selected : parentDir(tr.selected)
  const crumbs = target ? target.split('/') : []
  useEffect(() => {
    const el = crumbsEl.current
    if (el) el.scrollLeft = el.scrollWidth
  }, [target])

  const select = (p: string, dir: boolean) => {
    tr.selected = p
    tr.selectedDir = dir
    bump()
  }
  // As in an editor: a tap opens or closes a folder, and chooses it.
  const toggle = (p: string) => {
    if (tr.open.has(p)) tr.open.delete(p)
    else {
      tr.open.add(p)
      load(p)
    }
    select(p, true)
  }
  const choose = (p: string) => {
    for (const a of ['', ...ancestors(p)]) if (a) tr.open.add(a)
    select(p, true)
    if (p) load(p)
  }
  const openFile = (e: MouseEvent, p: string) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    select(p, false)
    // Side by side, the file takes the place of the last one; on a phone it's a screen deeper in.
    go(fileHash(p), { replace: split })
  }
  const add = (dir: string, jobs: Job[]) => {
    if (!jobs.length) return
    if (dir) tr.open.add(dir)
    startUpload(base, dir, jobs).catch(toastError)
  }
  const newFile = async () => {
    const name = prompt(t('Name of the new file'))?.trim()
    if (!name) return
    const p = joinPath(target, name)
    if (!p || p.startsWith('..')) {
      toast(ts('not a path inside the folder'), 'error')
      return
    }
    try {
      await putFile(`${base}?path=${q(p)}`, new Uint8Array())
    } catch (e) {
      toastError(e)
      return
    }
    for (const a of ancestors(p)) tr.open.add(a)
    changed.value++
    editNext = draftKey(base, p)
    select(p, false)
    go(fileHash(p), { replace: split })
  }
  const newFolder = async () => {
    const name = prompt(t('Name of the new folder'))?.trim()
    if (!name) return
    try {
      await api('POST', `${base}/folder`, { path: join(target, name) })
      if (target) tr.open.add(target)
      await load(target)
      choose(join(target, name))
    } catch (e) {
      toastError(e)
    }
  }
  const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')
  // The folder of the row under the pointer, or the top folder.
  const dropDir = (e: DragEvent) => ((e.target as Element).closest?.('[data-dir]') as HTMLElement | null)?.dataset.dir ?? ''

  const rows: Row[] = []
  const walk = (dir: string, depth: number) => {
    const n = tr.nodes.get(dir)
    if (n?.error) rows.push({ kind: 'note', text: ts(n.error), dir, depth, error: true })
    if (!n?.listing) {
      if (!n?.error) rows.push({ kind: 'note', text: '', dir, depth, loading: true })
      return
    }
    if (!n.listing.entries.length) rows.push({ kind: 'note', text: t('This folder is empty.'), dir, depth })
    for (const e of n.listing.entries) {
      const path = join(dir, e.name)
      rows.push({ kind: 'entry', e, path, dir, depth })
      if (e.kind === 'dir' && tr.open.has(path)) walk(path, depth + 1)
    }
    if (n.listing.truncated) rows.push({ kind: 'note', text: t('Only the first {n} entries are shown.', { n: n.listing.entries.length }), dir, depth })
  }
  if (root || tr.nodes.get('')?.error) walk('', 0)
  const inDrop = (dir: string) => dropTo !== null && (dir === dropTo || dir.startsWith(dropTo ? dropTo + '/' : ''))
  const pad = (depth: number) => ({ paddingLeft: `${6 + depth * 14}px` })

  return (
    <div
      class="files"
      ref={listEl}
      // Files dropped here never open in the browser in Collie's place.
      onDragOver={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        e.dataTransfer!.dropEffect = writable ? 'copy' : 'none'
        const d = writable ? dropDir(e) : null
        if (d !== dropTo) setDropTo(d)
      }}
      onDragLeave={(e) => {
        if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setDropTo(null)
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        setDropTo(null)
        if (!writable) {
          if (root?.readOnly) toast(ts(root.readOnly), 'error')
          return
        }
        const dir = dropDir(e)
        dropped(e.dataTransfer!).then((jobs) => add(dir, jobs), toastError)
      }}
    >
      <div class="files-head">
        <nav class="crumbs" ref={crumbsEl} aria-label={t('Folder')} title={t('Uploads, new folders and the zip go to this folder')}>
          <button class={cls('crumb', !crumbs.length && 'here')} onClick={() => choose('')}>
            {root?.name || t('Files')}
          </button>
          {crumbs.map((c, i) => (
            <Fragment key={i}>
              <IChevron size={12} class="crumb-sep" />
              <button class={cls('crumb', i === crumbs.length - 1 && 'here')} onClick={() => choose(crumbs.slice(0, i + 1).join('/'))}>
                {c}
              </button>
            </Fragment>
          ))}
        </nav>
        <div class="files-actions">
          <button class="icon-btn" onClick={refresh} disabled={busy} aria-label={t('Refresh')} title={t('Refresh')}>
            {busy ? <Spinner size={14} /> : <IRefresh size={16} />}
          </button>
          {writable && (
            <button class="btn small primary" onClick={() => fileInput.current?.click()} disabled={!!upload} title={t('Upload to {folder}', { folder: target || root?.name || '' })}>
              <IUpload size={14} /> {t('Upload')}
            </button>
          )}
          <Menu
            align="right"
            label={t('More')}
            trigger={<IMore size={18} />}
            items={[
              ...(writable
                ? [
                    { label: t('New file…'), icon: <IFilePlus size={14} />, onClick: newFile },
                    { label: t('New folder…'), icon: <IFolderPlus size={14} />, onClick: newFolder },
                    // Phones' pickers choose files only.
                    ...(isTouch ? [] : [{ label: t('Upload a folder…'), icon: <IUpload size={14} />, onClick: () => folderInput.current?.click() }]),
                  ]
                : []),
              { label: t('Download this folder (.zip)'), icon: <IDownload size={14} />, onClick: () => zipFolder(base, target) },
            ]}
          />
        </div>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            const el = e.currentTarget
            add(target, picked(el.files))
            el.value = ''
          }}
        />
        <input
          ref={folderInput}
          type="file"
          multiple
          hidden
          // A property: Preact would set the attribute's "" as false.
          {...{ webkitdirectory: true }}
          onChange={(e) => {
            const el = e.currentTarget
            add(target, picked(el.files))
            el.value = ''
          }}
        />
      </div>
      {upload && (
        <div class="files-upload" role="status">
          <div class="files-upload-text">
            <Spinner size={13} />
            <span class="grow minw0 ellipsis">{upload.n > 1 ? t('Uploading {i} of {n}: {name}', { i: upload.i, n: upload.n, name: upload.name }) : t('Uploading {name}', { name: upload.name })}</span>
            <span class="dim small">{upload.total ? Math.floor((upload.sent / upload.total) * 100) : 0}%</span>
            <button class="btn small ghost" onClick={() => upload.stop.abort()}>
              {t('Cancel')}
            </button>
          </div>
          <progress max={upload.total || 1} value={upload.sent} />
        </div>
      )}
      {!rows.length ? (
        <div class="center pad">
          <Spinner />
        </div>
      ) : (
        <ul class={cls('tree', dropTo === '' && 'drop')} role="tree" aria-label={root?.name}>
          {rows.map((r) =>
            r.kind === 'note' ? (
              <li key={`${r.dir}\0note`} class={cls('tree-note', r.error && 'err')} style={pad(r.depth + 1)} data-dir={r.dir}>
                {r.loading ? <Spinner size={12} /> : r.text}
              </li>
            ) : (
              <TreeRow
                key={r.path}
                r={r}
                open={tr.open.has(r.path)}
                selected={tr.selected === r.path}
                drop={inDrop(r.e.kind === 'dir' ? r.path : r.dir)}
                loading={!!tr.nodes.get(r.path)?.loading}
                style={pad(r.depth)}
                href={fileHash(r.path)}
                edited={unsaved(drafts.get(draftKey(base, r.path)))}
                menu={() => entryItems(base, hash, r.path, r.e.kind, writable)}
                onToggle={() => toggle(r.path)}
                onFile={(e) => openFile(e, r.path)}
              />
            ),
          )}
        </ul>
      )}
      {root &&
        (writable
          ? !isTouch && <p class="dim small files-hint">{t('Drop files or folders on a folder to upload them there. A row’s ⋯ renames or deletes it.')}</p>
          : root.readOnly && <p class="dim small files-hint">{ts(root.readOnly)}</p>)}
      {dropTo !== null && <div class="files-drop-hint">{t('Drop to upload to {folder}', { folder: dropTo || root?.name || '' })}</div>}
    </div>
  )
}

function TreeRow({
  r,
  open,
  selected,
  drop,
  loading,
  style,
  href,
  edited,
  menu,
  onToggle,
  onFile,
}: {
  r: { e: Entry; path: string; dir: string; depth: number }
  open: boolean
  selected: boolean
  drop: boolean
  loading: boolean
  style: Record<string, string>
  href: string
  edited: boolean
  menu: () => MenuItem[]
  onToggle: () => void
  onFile: (e: MouseEvent) => void
}) {
  const { e } = r
  const name = (
    <span class="tree-name">
      {e.name}
      {e.link && <ILink size={11} class="file-link" />}
    </span>
  )
  const rowCls = cls('tree-row', selected && 'sel', drop && 'drop', e.kind === 'other' && 'other')
  const more = (
    <div class="tree-more">
      <Menu align="right" label={t('Actions for {name}', { name: e.name })} trigger={<IMore size={16} />} items={menu} />
    </div>
  )
  if (e.kind === 'dir') {
    return (
      <li class={rowCls} data-dir={r.path} role="treeitem" aria-expanded={open} aria-selected={selected}>
        <button class="tree-btn" style={style} onClick={onToggle}>
          {loading && open ? <Spinner size={12} /> : <IChevron size={12} class={cls('tree-chev', open && 'open')} />}
          <IFolder size={15} class="file-icon dir" />
          {name}
        </button>
        {more}
      </li>
    )
  }
  if (e.kind === 'other') {
    return (
      <li class={rowCls} data-dir={r.dir} role="treeitem" title={e.link ? t('A link that leads outside this folder, or nowhere') : t('Not a regular file')}>
        <span class="tree-btn" style={style}>
          <span class="tree-chev-space" />
          <IFile size={15} class="file-icon" />
          {name}
        </span>
        {more}
      </li>
    )
  }
  return (
    <li class={rowCls} data-dir={r.dir} role="treeitem" aria-selected={selected}>
      <a class="tree-btn" style={style} href={href} onClick={onFile} title={`${fileSize(e.size)} · ${ago(e.mtime)}`}>
        <span class="tree-chev-space" />
        {IMAGE.has(ext(e.name)) ? <IImage size={15} class="file-icon" /> : <IFile size={15} class="file-icon" />}
        {name}
        {edited && <span class="tree-edited" title={t('Not saved yet')} />}
        <span class="tree-meta">{fileSize(e.size)}</span>
      </a>
      {more}
    </li>
  )
}

type Text = { text: string; cut: boolean; utf8: boolean } | 'binary'

/** Decodes the start of a file: UTF-8, else Shift_JIS (spreadsheets saved
 *  on Japanese Windows), else UTF-8 with replacement characters. */
function decode(b: Uint8Array, cut: boolean): Text {
  if (b.subarray(0, 8000).includes(0)) return 'binary'
  for (const enc of ['utf-8', 'shift_jis']) {
    try {
      return { text: new TextDecoder(enc, { fatal: true }).decode(b, { stream: cut }), cut, utf8: enc === 'utf-8' }
    } catch {
      /* the next one */
    }
  }
  return { text: new TextDecoder().decode(b), cut, utf8: false }
}

/** A whole file as UTF-8 text (a BOM kept as it is), or null if it isn't. */
function utf8(b: Uint8Array): string | null {
  if (b.subarray(0, 8000).includes(0)) return null
  try {
    return new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(b)
  } catch {
    return null
  }
}

/** The top folder's listing (it says whether files can be changed here),
 *  loaded for a file opened without the tree. */
function useRootListing(base: string): Listing | undefined {
  const tr = treeOf(base)
  const [, setVersion] = useState(0)
  useEffect(() => {
    if (tr.nodes.get('')?.listing) return
    let live = true
    api<Listing>('GET', `${base}?path=`)
      .then((l) => {
        if (!tr.nodes.get('')?.listing) tr.nodes.set('', { listing: l })
        if (live) setVersion((v) => v + 1)
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [base])
  return tr.nodes.get('')?.listing
}

/** Markdown files show as a page, or as their text (remembered). */
let mdSource = false

/** A file: its name, where it is, and what it holds. onBack: a screen of its own (on a phone). */
function FilePreview({ base, hash, path, onBack }: { base: string; hash: string; path: string; onBack?: () => void }) {
  const name = baseName(path)
  const url = `${base}/download?path=${q(path)}`
  const e = ext(name)
  const kind = IMAGE.has(e) ? 'image' : VIDEO.has(e) ? 'video' : e === 'pdf' ? 'pdf' : BINARY.has(e) ? 'binary' : 'text'
  const markdown = kind === 'text' && MARKDOWN.has(e)
  const key = draftKey(base, path)
  const root = useRootListing(base)
  const writable = !!root?.writable
  const isLink = !!treeOf(base)
    .nodes.get(parentDir(path))
    ?.listing?.entries.find((x) => x.name === name)?.link
  const [info, setInfo] = useState<{ size: number; mtime: number } | null>(null)
  const [err, setErr] = useState('')
  const [text, setText] = useState<Text | null>(null)
  const [broken, setBroken] = useState(false)
  const [pdfErr, setPdfErr] = useState('')
  const [reload, setReload] = useState(0)
  const [source, setSource] = useState(mdSource)
  const [draft, setDraft] = useState<Draft | null>(() => drafts.get(key) || null)
  const [busy, setBusy] = useState(false)
  // The text highlighted, once highlight.js (loaded with the first file) is done; plain until then.
  const [lines, setLines] = useState<Line[] | null>(null)
  const showCode = kind === 'text' && !draft && (!markdown || source)
  useEffect(() => {
    setLines(null)
    if (!text || text === 'binary' || !showCode) return
    const lang = languageOf(name, text.text)
    if (!lang) return
    let stop = false
    highlightLines(text.text, lang)
      .then((l) => !stop && setLines(l))
      .catch(() => {})
    return () => {
      stop = true
    }
  }, [text, showCode])

  useEffect(() => {
    let stop = false
    setErr('')
    setBroken(false)
    ;(async () => {
      try {
        // Never from the browser's cache, which can't tell two versions
        // written in the same second apart (Last-Modified).
        const r = await fetch(url, kind === 'text' ? { headers: { Range: `bytes=0-${PREVIEW_BYTES - 1}` }, cache: 'no-store' } : { method: 'HEAD', cache: 'no-store' })
        if (r.status === 401) authed.value = false
        // A folder (a link to one in a Markdown file): show it in the tree.
        if (r.status === 409 && !stop) {
          go(`${hash}?dir=${q(path)}`, { replace: true })
          return
        }
        // An empty file has no bytes to give.
        if (!r.ok && r.status !== 416) {
          const data = await r.json().catch(() => ({}))
          throw new Error(data.error || r.statusText)
        }
        const range = /\/(\d+)$/.exec(r.headers.get('Content-Range') || '')
        const size = range ? Number(range[1]) : Number(r.headers.get('Content-Length') || 0)
        const mtime = Date.parse(r.headers.get('Last-Modified') || '')
        if (stop) return
        setInfo({ size, mtime })
        if (kind === 'text') {
          const b = r.status === 416 ? new Uint8Array() : new Uint8Array(await r.arrayBuffer())
          if (!stop) setText(decode(b, size > b.length))
        }
      } catch (e) {
        if (!stop) setErr(e instanceof Error ? e.message : String(e))
      }
    })()
    return () => {
      stop = true
    }
  }, [url, reload])

  // Reads the whole file afresh, with its ETag, to edit it.
  const edit = async () => {
    setBusy(true)
    try {
      const r = await fetch(url, { headers: { [XHR]: 'XMLHttpRequest' }, cache: 'no-store' })
      if (r.status === 401) authed.value = false
      if (!r.ok) {
        const data = await r.json().catch(() => ({}))
        throw new Error(data.error || r.statusText)
      }
      const b = new Uint8Array(await r.arrayBuffer())
      if (b.length > EDIT_BYTES) throw new Error(t('Files over 1 MB can’t be edited here.'))
      let s = utf8(b)
      if (s === null) throw new Error(t('Only UTF-8 text files can be edited here.'))
      const crlf = s.includes('\r\n')
      if (crlf) s = s.replace(/\r\n/g, '\n')
      const d: Draft = { text: s, orig: s, etag: r.headers.get('ETag') || '', crlf }
      drafts.set(key, d)
      draftsUpdated()
      setDraft(d)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  // A new file opens to be written.
  useEffect(() => {
    if (editNext === key && info && !draft) {
      editNext = ''
      edit()
    }
  }, [info])

  const save = async (d: Draft, over = false) => {
    setBusy(true)
    try {
      const body = new TextEncoder().encode(d.crlf ? d.text.replace(/\n/g, '\r\n') : d.text)
      await putFile(`${base}?edit=1&path=${q(path)}`, body, over || !d.etag ? {} : { 'If-Match': d.etag })
    } catch (e) {
      setBusy(false)
      if (e instanceof UploadError && e.code === 'changed') {
        if (confirm(t('“{name}” changed since you started editing it (the agent may have written to it). Save your version over it?', { name }))) save(d, true)
        return
      }
      toastError(e)
      return
    }
    setBusy(false)
    drafts.delete(key)
    draftsUpdated()
    setDraft(null)
    setReload((n) => n + 1)
    changed.value++
    toast(t('Saved “{name}”', { name }))
  }
  const cancel = (d: Draft) => {
    if (unsaved(d) && !confirm(t('Discard your changes to “{name}”?', { name }))) return
    drafts.delete(key)
    draftsUpdated()
    setDraft(null)
  }

  const copy = async () => {
    if (await copyText(path)) toast(t('Copied the path'))
  }
  const none = <div class="dim pad file-none">{t('No preview for this file. Download it to open it.')}</div>
  const editable = writable && kind === 'text' && !!text && text !== 'binary' && !isLink
  const whyNot = !editable ? '' : !text.utf8 ? t('Only UTF-8 text files can be edited here.') : info && info.size > EDIT_BYTES ? t('Files over 1 MB can’t be edited here.') : ''
  const setMd = (v: boolean) => {
    mdSource = v
    setSource(v)
  }
  return (
    <div class={cls('file-view', onBack && 'page-pad')}>
      <div class="files-head file-head">
        {onBack && (
          <button class="icon-btn" onClick={onBack} aria-label={t('Back to the folder')}>
            <IBack size={18} />
          </button>
        )}
        <div class="file-title minw0">
          <div class="file-name-big ellipsis">{name}</div>
          <div class="dim small ellipsis">
            {[parentDir(path), info && fileSize(info.size)].filter(Boolean).join(' · ')}
            {info && !Number.isNaN(info.mtime) && <Ago at={info.mtime} says={(time) => ' · ' + time} />}
          </div>
        </div>
        <button class="icon-btn" onClick={copy} aria-label={t('Copy the path')} title={t('Copy the path')}>
          <ICopy size={16} />
        </button>
        <a class="btn small primary" href={url} download>
          <IDownload size={14} /> {t('Download')}
        </a>
        {writable && (
          <Menu
            align="right"
            label={t('More')}
            trigger={<IMore size={18} />}
            items={() => changeItems(base, hash, path, false)}
          />
        )}
      </div>
      {err ? (
        <div class="error-box">{ts(err)}</div>
      ) : kind === 'image' ? (
        broken ? (
          none
        ) : (
          <button class="file-media checker" onClick={() => openViewer([{ id: path, src: `${url}&inline=1`, mime: 'image/*', name }], 0)} aria-label={t('Full screen')} title={t('Full screen')}>
            <img src={`${url}&inline=1`} alt={name} onError={() => setBroken(true)} />
          </button>
        )
      ) : kind === 'video' ? (
        broken ? (
          none
        ) : (
          <div class="file-media">
            <video src={`${url}&inline=1`} controls playsInline preload="metadata" onError={() => setBroken(true)} />
          </div>
        )
      ) : kind === 'pdf' ? (
        pdfErr ? (
          <div class="dim pad file-none">{pdfErr}</div>
        ) : (
          <PdfView key={reload} url={url} onFail={setPdfErr} />
        )
      ) : kind === 'binary' || text === 'binary' ? (
        none
      ) : !text ? (
        <div class="center pad">
          <Spinner />
        </div>
      ) : draft ? (
        <Editor d={draft} name={name} busy={busy} onSave={() => save(draft)} onCancel={() => cancel(draft)} />
      ) : (
        <>
          {(markdown || editable) && (
            <div class="file-bar">
              {markdown && (
                <div class="seg file-seg">
                  <button type="button" class={cls('seg-btn', !source && 'on')} onClick={() => setMd(false)}>
                    <IEye size={13} /> {t('Preview')}
                  </button>
                  <button type="button" class={cls('seg-btn', source && 'on')} onClick={() => setMd(true)}>
                    <ICode size={13} /> {t('Source')}
                  </button>
                </div>
              )}
              <span class="grow" />
              {editable && (
                <button class="btn small" onClick={edit} disabled={busy || !!whyNot} title={whyNot || undefined}>
                  {busy ? <Spinner size={13} /> : <IEdit size={14} />} {t('Edit')}
                </button>
              )}
            </div>
          )}
          {text.cut && info && <p class="dim small">{t('Showing the first {shown} of {size}.', { shown: fileSize(PREVIEW_BYTES), size: fileSize(info.size) })}</p>}
          {text.text === '' ? (
            <div class="dim pad">{t('This file is empty.')}</div>
          ) : markdown && !source ? (
            <MarkdownView base={base} hash={hash} path={path} text={text.text} />
          ) : (
            <div class="file-text mono">
              {(lines || text.text.split('\n')).map((l, i, all) =>
                i === all.length - 1 && !l.length ? null : (
                  <div key={i} class="fl">
                    {typeof l === 'string' ? l || ' ' : l.length ? l.map((r) => (r.cls ? <span class={r.cls}>{r.text}</span> : r.text)) : ' '}
                  </div>
                ),
              )}
            </div>
          )}
        </>
      )}
    </div>
  )
}

/** A text file being edited. Ctrl+S (⌘S) saves; Tab indents (Esc, then
 *  Tab, leaves the box). */
function Editor({ d, name, busy, onSave, onCancel }: { d: Draft; name: string; busy: boolean; onSave: () => void; onCancel: () => void }) {
  const box = useRef<HTMLTextAreaElement>(null)
  const [dirty, setDirty] = useState(unsaved(d))
  const tabs = useRef(false)
  // The indent the file uses: tabs, else spaces (four if it has no two).
  const indent = useMemo(() => (/^\t/m.test(d.orig) ? '\t' : /^ {4}\S/m.test(d.orig) && !/^ {2}\S/m.test(d.orig) ? '    ' : '  '), [d])
  useEffect(() => {
    const el = box.current
    if (!el) return
    el.value = d.text
    // (On a phone, the keyboard would cover the file: a tap puts the caret.)
    if (!isTouch) {
      el.focus({ preventScroll: true })
      el.setSelectionRange(0, 0)
    }
  }, [d])
  const onKeyDown = (e: KeyboardEvent) => {
    const el = e.currentTarget as HTMLTextAreaElement
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 's') {
      e.preventDefault()
      if (!busy) onSave()
    } else if (e.key === 'Escape') {
      tabs.current = true
    } else if (e.key === 'Tab' && !e.metaKey && !e.ctrlKey && !e.altKey && !tabs.current) {
      e.preventDefault()
      if (e.shiftKey) return
      // As typed: undo takes it back.
      if (!document.execCommand('insertText', false, indent)) el.setRangeText(indent, el.selectionStart, el.selectionEnd, 'end')
      d.text = el.value
    }
  }
  return (
    <>
      <div class="file-bar">
        <span class={cls('small', dirty ? 'file-dirty' : 'dim')}>{dirty ? t('Not saved yet') : t('Editing')}</span>
        <span class="grow" />
        <button class="btn small ghost" onClick={onCancel} disabled={busy}>
          {t('Cancel')}
        </button>
        <button class="btn small primary" onClick={onSave} disabled={busy}>
          {busy ? <Spinner size={13} /> : null} {t('Save')}
        </button>
      </div>
      <textarea
        ref={box}
        class="file-editor mono"
        aria-label={t('Contents of {name}', { name })}
        spellcheck={false}
        autocomplete="off"
        autocapitalize="off"
        {...{ autocorrect: 'off' }}
        onInput={(e) => {
          d.text = e.currentTarget.value
          const now = unsaved(d)
          if (now !== dirty) {
            setDirty(now)
            draftsUpdated()
          }
        }}
        onKeyDown={onKeyDown}
        onFocus={() => (tabs.current = false)}
      />
    </>
  )
}

/** Inside a Markdown file's page, ids start so (see DocOptions.idPrefix). */
const MD_ID = 'md-'

/** A Markdown file as a page: links to the folder's files open them here,
 *  its images show from the folder, and nothing is fetched from elsewhere
 *  (other images show as their text). Math as in the chat, and Mermaid's
 *  diagrams drawn. */
function MarkdownView({ base, hash, path, text }: { base: string; hash: string; path: string; text: string }) {
  const dir = parentDir(path)
  void mathReady.value
  void diagramsDrawn.value
  void shownTheme.value
  const html = useMemo(() => {
    // From the file's folder, or the top one for /…; null when outside it.
    const inside = (href: string) => {
      const p = href.startsWith('/') ? joinPath('', href.slice(1)) : joinPath(dir, href)
      return p.startsWith('..') ? null : p
    }
    const decoded = (s: string) => {
      try {
        return decodeURIComponent(s)
      } catch {
        return s
      }
    }
    const o: DocOptions = {
      html: false,
      copy: t('Copy'),
      idPrefix: MD_ID,
      extensions: mathExtensions,
      fence: (lang, code) => (lang === 'mermaid' ? diagramBlock(code).html : null),
      callouts: { note: t('Note'), tip: t('Tip'), important: t('Important'), warning: t('Warning'), caution: t('Caution') },
      image(src) {
        if (/^[a-z][a-z0-9+.-]*:/i.test(src) || src.startsWith('//')) return null
        const p = inside(decoded(src.split(/[?#]/)[0]))
        return p ? `${base}/download?path=${q(p)}&inline=1` : null
      },
      link(href) {
        if (/^(https?:|mailto:)/i.test(href)) return { href, external: true }
        if (/^[a-z][a-z0-9+.-]*:/i.test(href) || href.startsWith('//')) return null
        if (href.startsWith('#')) return { href }
        const [f] = href.split(/[?#]/)
        const p = inside(decoded(f))
        if (p === null) return null
        return { href: f.endsWith('/') || !p ? `${hash}?dir=${q(p)}` : `${hash}?file=${q(p)}` }
      },
    }
    return renderDoc(text, o)
  }, [text, base, path, mathReady.value, diagramsDrawn.value, shownTheme.value, lang.value])
  // Its code gets its colors in place, as they come (a long page isn't
  // drawn again for each). The last asked for comes first: the page's top.
  const page = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const code = Array.from(page.current!.querySelectorAll<HTMLElement>('.code:not(.md-diagram) code[class^="language-"]')).reverse()
    const stops = code.map((el) => {
      const [text, lang] = [el.textContent || '', el.className.slice('language-'.length)]
      return effect(() => {
        const html = coloredCode(text, lang)
        if (html) el.innerHTML = html
      })
    })
    return () => stops.forEach((stop) => stop())
  }, [html])
  const onClick = (e: MouseEvent) => {
    const el = e.target as HTMLElement
    if (el.dataset && 'copy' in el.dataset) {
      const code = el.closest('.code')?.querySelector('code')?.textContent || ''
      copyText(code).then((ok) => {
        el.textContent = ok ? t('Copied') : t('Failed')
        setTimeout(() => (el.textContent = t('Copy')), 1200)
      })
      return
    }
    openImageOf(e)
    // A section of the page: scrolled to, as the address is the app's.
    const a = el.closest('a')
    const href = a?.getAttribute('href') || ''
    if (href.startsWith('#') && !href.startsWith('#/')) {
      e.preventDefault()
      let id = href.slice(1)
      try {
        id = decodeURIComponent(id)
      } catch {
        /* as it is */
      }
      ;(e.currentTarget as HTMLElement).querySelector(`[id="${CSS.escape(MD_ID + id)}"]`)?.scrollIntoView({ block: 'start', behavior: 'smooth' })
    }
  }
  return <div ref={page} class="md doc file-md" dangerouslySetInnerHTML={{ __html: html }} onClick={onClick} />
}
