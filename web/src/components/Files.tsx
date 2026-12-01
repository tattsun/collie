import { signal } from '@preact/signals'
import { Fragment, type ComponentChildren } from 'preact'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { authed, back, go, route, toast, toastError } from '../store'
import { t, ts } from '../i18n'
import { ago, copyText, isTouch } from '../util'
import { fileSize } from './attach'
import { Menu } from './ui'
import { IBack, IChevron, ICopy, IDownload, IFile, IFolder, IFolderPlus, IImage, ILink, IMore, IRefresh, IUpload, Spinner } from './icons'

/** The Files tab: the folder a session works in (or a project's folder),
 *  to look around in, download from and upload to. Folders and files are
 *  screens of their own (?path=, ?file=), so Back goes up again. */

type Entry = { name: string; kind: 'dir' | 'file' | 'other'; link?: boolean; size: number; mtime: number }
type Listing = { name: string; path: string; entries: Entry[]; truncated?: boolean; writable: boolean; readOnly?: string }

/** The server's limit for one uploaded file. */
const MAX_UPLOAD = 2 * 1024 ** 3
/** How much of a text file the preview shows. */
const PREVIEW_BYTES = 256 * 1024

const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name)
const parentDir = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '')
const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1)
const q = encodeURIComponent

function ext(name: string) {
  const i = name.lastIndexOf('.')
  return i > 0 ? name.slice(i + 1).toLowerCase() : ''
}
const IMAGE = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'ico', 'svg'])
const VIDEO = new Set(['mp4', 'webm'])
/** Files not worth reading as text. */
const BINARY = new Set(
  [
    'zip gz tgz bz2 xz zst 7z rar tar jar war whl pdf doc docx xls xlsx ppt pptx odt ods odp key numbers pages mov avi mkv mp3 m4a wav flac ogg aac heic',
    'avif tif tiff psd exe dll so dylib o a class pyc wasm bin iso dmg woff woff2 ttf otf sqlite db',
  ]
    .join(' ')
    .split(' '),
)

// ---------------------------------------------------------------- uploads

type Job = { file: File; rel: string }
type Upload = { n: number; i: number; name: string; sent: number; total: number }

/** Uploads under way, by folder API: they carry on when the tab is left. */
const uploads = signal<Record<string, Upload>>({})
const cancels: Record<string, () => void> = {}
/** Bumped when an upload batch ends, to list the folder again. */
const uploadsDone = signal(0)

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
    x.upload.onprogress = (e) => onProgress(e.loaded)
    x.onload = () => {
      if (x.status >= 200 && x.status < 300) return resolve()
      if (x.status === 401) authed.value = false
      let data: { error?: string; code?: string } = {}
      try {
        data = JSON.parse(x.responseText)
      } catch {
        /* not JSON */
      }
      reject(new UploadError(data.error || x.statusText || t('Upload failed'), x.status, data.code))
    }
    x.onerror = () => reject(new UploadError(t('Upload failed'), 0))
    x.onabort = () => reject(new UploadError('aborted', 0, 'aborted'))
    setAbort(() => x.abort())
    x.send(file)
  })
}

async function startUpload(base: string, dir: string, jobs: Job[]) {
  if (uploads.value[base]) {
    toast(t('Wait for the current upload to finish.'), 'error')
    return
  }
  const tooBig = jobs.filter((j) => j.file.size > MAX_UPLOAD)
  jobs = jobs.filter((j) => j.file.size <= MAX_UPLOAD)
  const failed = tooBig.map((j) => t('{name} is larger than 2 GB', { name: j.rel }))
  let cancelled = false
  let abort = () => {}
  cancels[base] = () => {
    cancelled = true
    abort()
  }
  const set = (u: Upload | null) => {
    const next = { ...uploads.value }
    if (u) next[base] = u
    else delete next[base]
    uploads.value = next
  }
  let ok = 0
  const exists: Job[] = []
  const run = async (list: Job[], replace: boolean) => {
    const total = list.reduce((a, j) => a + j.file.size, 0)
    let sent = 0
    for (const [i, j] of list.entries()) {
      if (cancelled) return
      set({ n: list.length, i: i + 1, name: j.rel, sent, total })
      const before = sent
      try {
        await put(
          `${base}?path=${q(join(dir, j.rel))}${replace ? '&replace=1' : ''}`,
          j.file,
          (loaded) => set({ ...uploads.value[base], sent: before + loaded }),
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
    delete cancels[base]
    set(null)
    uploadsDone.value++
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

// ---------------------------------------------------------------- views

/** A link to a screen deeper in (a folder, a file): a new history entry. */
function Deeper({ href, class: c, children, label }: { href: string; class?: string; children: ComponentChildren; label?: string }) {
  return (
    <a
      href={href}
      class={c}
      aria-label={label}
      onClick={(e) => {
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        go(href)
      }}
    >
      {children}
    </a>
  )
}

export function FilesView({ base, hash, refreshKey }: { base: string; hash: string; refreshKey?: unknown }) {
  const query = route.value.query
  const file = query.get('file')
  const dirHash = (p: string) => (p ? `${hash}?path=${q(p)}` : hash)
  const fileHash = (p: string) => `${hash}?file=${q(p)}`
  if (file) return <FilePreview base={base} path={file} up={dirHash(parentDir(file))} />
  // Another session's (or project's) folder starts afresh, not from what this one showed.
  return <FolderView key={base} base={base} dir={query.get('path') || ''} dirHash={dirHash} fileHash={fileHash} refreshKey={refreshKey} />
}

function FolderView({ base, dir, dirHash, fileHash, refreshKey }: { base: string; dir: string; dirHash: (p: string) => string; fileHash: (p: string) => string; refreshKey?: unknown }) {
  const [data, setData] = useState<Listing | null>(null)
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(false)
  const [drag, setDrag] = useState(false)
  const seq = useRef(0)
  const fileInput = useRef<HTMLInputElement>(null)
  const folderInput = useRef<HTMLInputElement>(null)
  const crumbsEl = useRef<HTMLElement>(null)
  const upload = uploads.value[base]

  const load = async () => {
    const my = ++seq.current
    setLoading(true)
    try {
      const d = await api<Listing>('GET', `${base}?path=${q(dir)}`)
      if (my !== seq.current) return
      setData(d)
      setErr('')
    } catch (e) {
      if (my !== seq.current) return
      setData(null)
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      if (my === seq.current) setLoading(false)
    }
  }
  useEffect(() => {
    if (data && data.path !== dir) setData(null)
    load()
  }, [base, dir, refreshKey, uploadsDone.value])

  const writable = !!data?.writable
  const add = (jobs: Job[]) => {
    if (jobs.length) startUpload(base, dir, jobs).catch(toastError)
  }
  const newFolder = async () => {
    const name = prompt(t('Name of the new folder'))?.trim()
    if (!name) return
    try {
      await api('POST', `${base}/folder`, { path: join(dir, name) })
      go(dirHash(join(dir, name)))
    } catch (e) {
      toastError(e)
    }
  }
  // Checked first: a failed download wouldn't say why (too large, say).
  const zip = async () => {
    toast(t('Preparing the zip…'))
    try {
      await api('GET', `${base}/zip?check=1&path=${q(dir)}`)
      download(`${base}/zip?path=${q(dir)}`)
    } catch (e) {
      toastError(e)
    }
  }
  const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')

  const crumbs = dir ? dir.split('/') : []
  const entries = data?.path === dir ? data.entries : []
  // A deep folder's path is wider than a phone: keep where you are in view.
  useEffect(() => {
    const el = crumbsEl.current
    if (el) el.scrollLeft = el.scrollWidth
  }, [dir, data?.name])
  return (
    <div
      class="files page-pad"
      // Files dropped here never open in the browser in Collie's place.
      onDragOver={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        e.dataTransfer!.dropEffect = writable ? 'copy' : 'none'
        setDrag(writable)
      }}
      onDragLeave={(e) => {
        if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node)) setDrag(false)
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return
        e.preventDefault()
        setDrag(false)
        if (!writable) {
          if (data?.readOnly) toast(ts(data.readOnly), 'error')
          return
        }
        dropped(e.dataTransfer!).then(add, toastError)
      }}
    >
      <div class="files-head">
        <nav class="crumbs" ref={crumbsEl} aria-label={t('Folder')}>
          {crumbs.length ? (
            <Deeper href={dirHash('')} class="crumb">
              {data?.name || t('Files')}
            </Deeper>
          ) : (
            <span class="crumb here">{data?.name || t('Files')}</span>
          )}
          {crumbs.map((c, i) => (
            <Fragment key={i}>
              <IChevron size={12} class="crumb-sep" />
              {i < crumbs.length - 1 ? (
                <Deeper href={dirHash(crumbs.slice(0, i + 1).join('/'))} class="crumb">
                  {c}
                </Deeper>
              ) : (
                <span class="crumb here">{c}</span>
              )}
            </Fragment>
          ))}
        </nav>
        <div class="files-actions">
          <button class="icon-btn" onClick={load} disabled={loading} aria-label={t('Refresh')} title={t('Refresh')}>
            {loading ? <Spinner size={14} /> : <IRefresh size={16} />}
          </button>
          {writable && (
            <button class="btn small primary" onClick={() => fileInput.current?.click()} disabled={!!upload}>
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
                    { label: t('New folder…'), icon: <IFolderPlus size={14} />, onClick: newFolder },
                    // Phones' pickers choose files only.
                    ...(isTouch ? [] : [{ label: t('Upload a folder…'), icon: <IUpload size={14} />, onClick: () => folderInput.current?.click() }]),
                  ]
                : []),
              { label: t('Download this folder (.zip)'), icon: <IDownload size={14} />, onClick: zip },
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
            add(picked(el.files))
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
            add(picked(el.files))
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
            <button class="btn small ghost" onClick={() => cancels[base]?.()}>
              {t('Cancel')}
            </button>
          </div>
          <progress max={upload.total || 1} value={upload.sent} />
        </div>
      )}
      {err && <div class="error-box">{ts(err)}</div>}
      {!data && !err && (
        <div class="center pad">
          <Spinner />
        </div>
      )}
      {data && data.path === dir && (
        <>
          {entries.length === 0 ? (
            <div class="dim pad">{t('This folder is empty.')}</div>
          ) : (
            <ul class="files-list">
              {entries.map((e) => (
                <EntryRow key={e.name} e={e} path={join(dir, e.name)} base={base} dirHash={dirHash} fileHash={fileHash} />
              ))}
            </ul>
          )}
          {data.truncated && <p class="dim small">{t('Only the first {n} entries are shown.', { n: entries.length })}</p>}
          {writable
            ? !isTouch && <p class="dim small files-hint">{t('Drop files or folders here to upload them to this folder.')}</p>
            : data.readOnly && <p class="dim small files-hint">{ts(data.readOnly)}</p>}
        </>
      )}
      {drag && (
        <div class="files-drop">
          <IUpload size={22} />
          <span>{t('Drop to upload to {folder}', { folder: crumbs[crumbs.length - 1] || data?.name || '' })}</span>
        </div>
      )}
    </div>
  )
}

function EntryRow({ e, path, base, dirHash, fileHash }: { e: Entry; path: string; base: string; dirHash: (p: string) => string; fileHash: (p: string) => string }) {
  const meta = e.kind === 'file' ? `${fileSize(e.size)} · ${ago(e.mtime)}` : e.kind === 'dir' ? ago(e.mtime) : ''
  const name = (
    <span class="file-main">
      <span class="file-name">
        {e.name}
        {e.link && <ILink size={11} class="file-link" />}
      </span>
      {meta && <span class="file-meta">{meta}</span>}
    </span>
  )
  if (e.kind === 'other') {
    return (
      <li class="file-item">
        <span class="file-row other" title={e.link ? t('A link that leads outside this folder, or nowhere') : t('Not a regular file')}>
          <IFile size={16} class="file-icon" />
          {name}
        </span>
      </li>
    )
  }
  if (e.kind === 'dir') {
    return (
      <li class="file-item">
        <Deeper href={dirHash(path)} class="file-row">
          <IFolder size={16} class="file-icon dir" />
          {name}
          <IChevron size={14} class="file-chev" />
        </Deeper>
      </li>
    )
  }
  return (
    <li class="file-item">
      <Deeper href={fileHash(path)} class="file-row">
        {IMAGE.has(ext(e.name)) ? <IImage size={16} class="file-icon" /> : <IFile size={16} class="file-icon" />}
        {name}
      </Deeper>
      <a class="icon-btn file-dl" href={`${base}/download?path=${q(path)}`} download aria-label={t('Download {name}', { name: e.name })} title={t('Download')}>
        <IDownload size={16} />
      </a>
    </li>
  )
}

type Text = { text: string; cut: boolean } | 'binary'

/** Decodes the start of a file: UTF-8, else Shift_JIS (spreadsheets saved
 *  on Japanese Windows), else UTF-8 with replacement characters. */
function decode(b: Uint8Array, cut: boolean): Text {
  if (b.subarray(0, 8000).includes(0)) return 'binary'
  for (const enc of ['utf-8', 'shift_jis']) {
    try {
      return { text: new TextDecoder(enc, { fatal: true }).decode(b, { stream: cut }), cut }
    } catch {
      /* the next one */
    }
  }
  return { text: new TextDecoder().decode(b), cut }
}

function FilePreview({ base, path, up }: { base: string; path: string; up: string }) {
  const name = baseName(path)
  const url = `${base}/download?path=${q(path)}`
  const kind = IMAGE.has(ext(name)) ? 'image' : VIDEO.has(ext(name)) ? 'video' : BINARY.has(ext(name)) ? 'binary' : 'text'
  const [info, setInfo] = useState<{ size: number; mtime: number } | null>(null)
  const [err, setErr] = useState('')
  const [text, setText] = useState<Text | null>(null)
  const [broken, setBroken] = useState(false)

  useEffect(() => {
    let stop = false
    setInfo(null)
    setErr('')
    setText(null)
    setBroken(false)
    ;(async () => {
      try {
        const r = await fetch(url, kind === 'text' ? { headers: { Range: `bytes=0-${PREVIEW_BYTES - 1}` } } : { method: 'HEAD' })
        if (r.status === 401) authed.value = false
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
  }, [url])

  const copy = async () => {
    if (await copyText(path)) toast(t('Copied the path'))
  }
  const none = <div class="dim pad file-none">{t('No preview for this file. Download it to open it.')}</div>
  return (
    <div class="files page-pad">
      <div class="files-head file-head">
        <button class="icon-btn" onClick={() => back(up)} aria-label={t('Back to the folder')}>
          <IBack size={18} />
        </button>
        <div class="file-title minw0">
          <div class="file-name-big ellipsis">{name}</div>
          <div class="dim small ellipsis">
            {parentDir(path) || '.'}
            {info && ` · ${fileSize(info.size)}`}
            {info && !Number.isNaN(info.mtime) && ` · ${ago(info.mtime)}`}
          </div>
        </div>
        <button class="icon-btn" onClick={copy} aria-label={t('Copy the path')} title={t('Copy the path')}>
          <ICopy size={16} />
        </button>
        <a class="btn small primary" href={url} download>
          <IDownload size={14} /> {t('Download')}
        </a>
      </div>
      {err ? (
        <div class="error-box">{ts(err)}</div>
      ) : kind === 'image' ? (
        broken ? (
          none
        ) : (
          <div class="file-media checker">
            <img src={`${url}&inline=1`} alt={name} onError={() => setBroken(true)} />
          </div>
        )
      ) : kind === 'video' ? (
        broken ? (
          none
        ) : (
          <div class="file-media">
            <video src={`${url}&inline=1`} controls playsInline preload="metadata" onError={() => setBroken(true)} />
          </div>
        )
      ) : kind === 'binary' || text === 'binary' ? (
        none
      ) : !text ? (
        <div class="center pad">
          <Spinner />
        </div>
      ) : (
        <>
          {text.cut && info && <p class="dim small">{t('Showing the first {shown} of {size}.', { shown: fileSize(PREVIEW_BYTES), size: fileSize(info.size) })}</p>}
          {text.text === '' ? (
            <div class="dim pad">{t('This file is empty.')}</div>
          ) : (
            <div class="file-text mono">
              {text.text.split('\n').map((l, i, all) =>
                i === all.length - 1 && l === '' ? null : (
                  <div key={i} class="fl">
                    {l || ' '}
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
