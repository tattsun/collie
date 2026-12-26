// Help: Collie's user manual and docs, in the UI's language (the other one
// when a page has only that). Pages are #/help/<path> ("manual/sessions"),
// with ?s=<anchor> for a section; the build's own pages, if any, sit in a
// folder of their own next to the manual. A page lists its sections at the
// top, its diagrams (SVG) are put into it so that they take the theme's
// colors, and Ask Home starts a Home conversation about the page.
import { signal } from '@preact/signals'
import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { dirOf, isDiagram, joinPath, languageLine, renderDoc, type DocOptions } from '../docmd'
import { XHR } from '../frontdoor'
import { lang, t, type Lang } from '../i18n'
import { back, go, homeProject } from '../store'
import { copyText } from '../util'
import { IBack, IChevron, IHome, IList, Spinner } from './icons'
import { openImageOf } from './Media'
import { NOTES_PAGE } from '../relnotes'
import { NotesRow, ReleaseNotes } from './ReleaseNotes'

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
/** Loads the list of pages (once). */
export function loadIndex() {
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

/** A page's title in the UI's language ('' while the list of pages loads,
 *  or for no such page). */
export function helpTitle(page: string): string {
  return titleOf(index.value?.pages.find((p) => p.path === page), lang.value)
}

/** The address that starts a Home conversation about a page of Help (and
 *  a section of it, with its heading). */
export function askHomeHash(homeId: string, page: string, section?: { id: string; title: string }): string {
  const q = new URLSearchParams({ project: homeId, help: page })
  if (section) {
    q.set('s', section.id)
    q.set('st', section.title)
  }
  return '#/new?' + q.toString()
}

const isURL = (s: string) => /^[a-z][a-z0-9+.-]*:/i.test(s)

/** How links and images of file are shown. */
export function docOptions(file: string): DocOptions {
  const dir = dirOf(file)
  return {
    html: false,
    copy: t('Copy'),
    // The manual's contents page is a list of chapters already.
    toc: pageOf(file) === CONTENTS ? undefined : t('On this page'),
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
  return fetchHelp('/api/help/' + file.split('/').map(encodeURIComponent).join('/'))
}

async function fetchHelp(url: string): Promise<string> {
  const r = await fetch(url, {
    credentials: 'same-origin',
    headers: { [XHR]: 'XMLHttpRequest' },
  })
  if (!r.ok) throw new Error(r.status === 404 ? t('This page isn’t in the manual.') : r.statusText || String(r.status))
  return r.text()
}

/** The diagrams fetched so far, by address. */
const diagrams = new Map<string, Promise<string>>()

/**
 * An SVG diagram as an element to put into the page, or null if it isn't
 * one. The docs come with Collie, but what goes into the page is still
 * only drawing: no scripts, event handlers, foreign content or links out.
 */
function diagramElement(text: string, alt: string): SVGSVGElement | null {
  const doc = new DOMParser().parseFromString(text, 'image/svg+xml')
  const svg = doc.documentElement
  if (!(svg instanceof SVGSVGElement) || doc.querySelector('parsererror')) return null
  svg.querySelectorAll('script, foreignObject, iframe, image, use, a, animate, set').forEach((el) => el.remove())
  for (const el of [svg, ...svg.querySelectorAll('*')]) {
    for (const a of [...el.attributes]) if (/^on/i.test(a.name) || /href$/i.test(a.name)) el.removeAttribute(a.name)
  }
  // Its <title> would show as a tooltip over the whole diagram.
  svg.querySelector(':scope > title')?.remove()
  if (alt) svg.setAttribute('aria-label', alt)
  svg.setAttribute('role', 'img')
  const w = Number(svg.getAttribute('width')) || 360
  svg.style.maxWidth = `${Math.round(w * 1.25)}px`
  svg.removeAttribute('width')
  svg.removeAttribute('height')
  return document.importNode(svg, true)
}

/** Puts the page's diagrams in place of their images; done once they all are. */
function placeDiagrams(root: HTMLElement): Promise<unknown> {
  const placing: Promise<void>[] = []
  for (const img of root.querySelectorAll<HTMLImageElement>('img.diagram')) {
    const src = img.getAttribute('src') || ''
    if (!isDiagram(src) || !src.startsWith('/api/help/')) continue
    let p = diagrams.get(src)
    if (!p) {
      p = fetchHelp(src)
      diagrams.set(src, p)
      p.catch(() => diagrams.delete(src))
    }
    placing.push(
      p
        .then((text) => {
          if (!img.isConnected) return
          const svg = diagramElement(text, img.alt)
          if (svg) img.replaceWith(svg)
        })
        .catch(() => {
          /* the image stays */
        }),
    )
  }
  return Promise.all(placing)
}

/** The section the reader is at: the last heading above the top of the
 *  screen's upper part (none at the top of the page). */
function sectionInView(root: HTMLElement): { id: string; title: string } | undefined {
  const page = root.closest('.page')
  const top = (page?.getBoundingClientRect().top ?? 0) + 96
  let at: HTMLElement | undefined
  for (const h of root.querySelectorAll<HTMLElement>('h2[id], h3[id]')) {
    if (h.getBoundingClientRect().top > top) break
    at = h
  }
  return at ? { id: at.id, title: (at.textContent || '').trim() } : undefined
}

function onDocClick(e: MouseEvent) {
  const el = e.target as HTMLElement
  if (el.dataset && 'copy' in el.dataset) {
    const code = el.closest('.code')?.querySelector('code')?.textContent || ''
    copyText(code).then((ok) => {
      el.textContent = ok ? t('Copied') : t('Failed')
      setTimeout(() => (el.textContent = t('Copy')), 1200)
    })
  } else openImageOf(e)
}

export function HelpPage({ page, section }: { page: string; section: string | null }) {
  useEffect(loadIndex, [])
  const idx = index.value
  const l = lang.value
  const asked = page.replace(/\/+$/, '') || CONTENTS
  // The release notes: a page of their own (ReleaseNotes.tsx), at
  // #/help/releases too.
  const notes = asked === 'releases' || asked === NOTES_PAGE
  const path = notes ? NOTES_PAGE : asked
  const info = idx?.pages.find((p) => p.path === path)
  const file = info && !notes ? fileOf(info, l) : null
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
  const html = useMemo(() => (shown ? renderDoc(shown.text.replace(languageLine, ''), docOptions(shown.file)) : ''), [shown, l])

  // To the section asked for, or to the top of a page just opened; and to
  // the section again once the diagrams above it are in place.
  const ref = useRef<HTMLDivElement>(null)
  const placed = useRef<Promise<unknown>>(Promise.resolve())
  useEffect(() => {
    if (html && ref.current) placed.current = placeDiagrams(ref.current)
  }, [html])
  useEffect(() => {
    const root = ref.current
    if (!html || !root) return
    const el = section ? root.querySelector(`[id="${CSS.escape(section)}"]`) : null
    if (!el) {
      root.closest('.page')?.scrollTo({ top: 0 })
      return
    }
    el.scrollIntoView({ block: 'start' })
    let live = true
    placed.current.then(() => live && el.isConnected && el.scrollIntoView({ block: 'start' }))
    return () => {
      live = false
    }
  }, [html, section])

  const extra = idx?.extra ? idx.pages.find((p) => p.path === `${idx.extra}/README`) : undefined
  const missing = idx && !info
  const home = homeProject.value
  // About this page: from the head, about the section being read.
  const askHome =
    home && info ? (here: boolean) => go(askHomeHash(home.id, path, here && ref.current ? sectionInView(ref.current) : undefined)) : null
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
        {askHome && (
          <button class="btn small" onClick={() => askHome(true)} title={t('Ask your Home agent about this page')}>
            <IHome size={15} /> {t('Ask Home')}
          </button>
        )}
      </div>
      {path === CONTENTS && extra && (
        <a class="help-extra" href={helpHash(extra.path)}>
          <span>{titleOf(extra, l)}</span>
          <IChevron size={16} />
        </a>
      )}
      {path === CONTENTS && idx?.pages.some((p) => p.path === NOTES_PAGE) && <NotesRow class="help-extra help-notes" />}
      {notes ? (
        <ReleaseNotes section={section} />
      ) : indexError.value && !idx ? (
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
        <>
          <div ref={ref} class="md doc" dangerouslySetInnerHTML={{ __html: html }} onClick={onDocClick} />
          {askHome && (
            <div class="help-ask">
              <IHome size={18} />
              <p>{t('Still unsure? Your Home agent reads this page and can look at your sessions too.')}</p>
              <button class="btn small primary" onClick={() => askHome(false)}>
                {t('Ask Home')}
              </button>
            </div>
          )}
        </>
      )}
    </div>
  )
}
