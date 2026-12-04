// Help: Collie's user manual and docs, in the UI's language (the other one
// when a page has only that). Pages are #/help/<path> ("manual/sessions"),
// with ?s=<anchor> for a section; the build's own pages, if any, sit in a
// folder of their own next to the manual.
import { signal } from '@preact/signals'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { dirOf, joinPath, languageLine, renderDoc, type DocOptions } from '../docmd'
import { XHR } from '../frontdoor'
import { lang, t, type Lang } from '../i18n'
import { back, go } from '../store'
import { copyText } from '../util'
import { IBack, IChevron, IList, Spinner } from './icons'

interface HelpPageInfo {
  path: string
  /** By language: the languages the page is written in. */
  title: Partial<Record<Lang, string>>
}
interface HelpIndex {
  pages: HelpPageInfo[]
  extra?: string
}

/** The manual's contents: Help's first page. */
const CONTENTS = 'manual/README'
/** Where links that leave the docs lead (to the repository's other files). */
const REPO = 'https://github.com/tattsun/collie/blob/main/'

const index = signal<HelpIndex | null>(null)
const indexError = signal('')
let loading: Promise<void> | null = null
function loadIndex() {
  loading ??= api<HelpIndex>('GET', '/api/help')
    .then((x) => {
      index.value = x
      indexError.value = ''
    })
    .catch((e) => {
      loading = null
      indexError.value = e.message || String(e)
    })
}

/** The address of a page (and a section of it) under Help. */
export function helpHash(page: string, section?: string): string {
  return `#/help/${page === CONTENTS ? '' : page}${section ? `?s=${encodeURIComponent(section)}` : ''}`
}

/** A Markdown file's page: its path without .md or .ja.md. */
const pageOf = (file: string) => file.replace(/(\.ja)?\.md$/, '')

/** The file a page is read from in language l. */
function fileOf(p: HelpPageInfo, l: Lang): string {
  const shown = p.title[l] !== undefined ? l : p.title.en !== undefined ? 'en' : 'ja'
  return p.path + (shown === 'ja' ? '.ja.md' : '.md')
}

const titleOf = (p: HelpPageInfo | undefined, l: Lang) => (p ? (p.title[l] ?? p.title.en ?? p.title.ja ?? p.path) : '')

const isURL = (s: string) => /^[a-z][a-z0-9+.-]*:/i.test(s)

/** How links and images of file are shown. */
function options(file: string): DocOptions {
  const dir = dirOf(file)
  return {
    html: false,
    copy: t('Copy'),
    callouts: { note: t('Note'), tip: t('Tip'), important: t('Important'), warning: t('Warning'), caution: t('Caution') },
    image(src) {
      const p = joinPath(dir, src.split('#')[0])
      return isURL(src) || src.startsWith('/') || p.startsWith('..') ? null : '/api/help/' + p
    },
    link(href) {
      if (/^(https?:|mailto:)/i.test(href)) return { href, external: true }
      if (isURL(href)) return null
      const [f, frag] = href.split('#', 2)
      const section = frag ? decodeURIComponent(frag) : undefined
      if (!f) return { href: helpHash(pageOf(file), section) }
      const p = joinPath(dir, f)
      if (p.startsWith('..')) {
        // Another file of the repository (the README, SECURITY.md …).
        const inRepo = joinPath('docs', p)
        return inRepo.startsWith('..') ? null : { href: REPO + inRepo + (frag ? '#' + frag : ''), external: true }
      }
      if (p.endsWith('.md')) return { href: helpHash(pageOf(p), section) }
      return { href: '/api/help/' + p, external: true }
    },
  }
}

async function fetchPage(file: string): Promise<string> {
  const r = await fetch('/api/help/' + file.split('/').map(encodeURIComponent).join('/'), {
    credentials: 'same-origin',
    headers: { [XHR]: 'XMLHttpRequest' },
  })
  if (!r.ok) throw new Error(r.status === 404 ? t('This page isn’t in the manual.') : r.statusText || String(r.status))
  return r.text()
}

function onDocClick(e: MouseEvent) {
  const el = e.target as HTMLElement
  if (el.dataset && 'copy' in el.dataset) {
    const code = el.closest('.code')?.querySelector('code')?.textContent || ''
    copyText(code).then((ok) => {
      el.textContent = ok ? t('Copied') : t('Failed')
      setTimeout(() => (el.textContent = t('Copy')), 1200)
    })
  }
}

export function HelpPage({ page, section }: { page: string; section: string | null }) {
  useEffect(loadIndex, [])
  const idx = index.value
  const l = lang.value
  const path = page.replace(/\/+$/, '') || CONTENTS
  const info = idx?.pages.find((p) => p.path === path)
  const file = info ? fileOf(info, l) : null
  const [doc, setDoc] = useState<{ file: string; text: string } | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!file) return
    let live = true
    setErr('')
    fetchPage(file)
      .then((text) => live && setDoc({ file, text }))
      .catch((e) => live && setErr(e.message || String(e)))
    return () => {
      live = false
    }
  }, [file])
  const shown = doc && doc.file === file ? doc : null
  const html = useMemo(() => (shown ? renderDoc(shown.text.replace(languageLine, ''), options(shown.file)) : ''), [shown, l])

  // To the section asked for, or to the top of a page just opened.
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!html || !ref.current) return
    const el = section ? ref.current.querySelector(`[id="${CSS.escape(section)}"]`) : null
    if (el) el.scrollIntoView({ block: 'start' })
    else ref.current.closest('.page')?.scrollTo({ top: 0 })
  }, [html, section])

  const extra = idx?.extra ? idx.pages.find((p) => p.path === `${idx.extra}/README`) : undefined
  const missing = idx && !info
  return (
    <div class="page page-pad narrow help-page">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('Help')}</h1>
        <span class="grow" />
        {path !== CONTENTS && (
          <button class="btn small" onClick={() => go(helpHash(CONTENTS))}>
            <IList size={15} /> {t('Contents')}
          </button>
        )}
      </div>
      {path === CONTENTS && extra && (
        <a class="help-extra" href={helpHash(extra.path)}>
          <span>{titleOf(extra, l)}</span>
          <IChevron size={16} />
        </a>
      )}
      {indexError.value && !idx ? (
        <p class="error">{indexError.value}</p>
      ) : missing ? (
        <p class="dim">
          {t('This page isn’t in the manual.')} <a href={helpHash(CONTENTS)}>{t('Contents')}</a>
        </p>
      ) : err ? (
        <p class="error">{err}</p>
      ) : !html ? (
        <div class="center pad">
          <Spinner />
        </div>
      ) : (
        <div ref={ref} class="md doc" dangerouslySetInnerHTML={{ __html: html }} onClick={onDocClick} />
      )}
    </div>
  )
}
