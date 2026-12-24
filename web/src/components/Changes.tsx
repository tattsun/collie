import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { Changes, FileChange } from '../types'
import { api } from '../api'
import { parseDiff } from '../diff'
import { placeOf, rowsOf, type DiffComment } from '../diffComments'
import { CommentLines, diffComments, LostComments, SendBar, settleComments, writing } from './DiffComments'
import { DiffView } from './Timeline'
import { IBranch, IChevron, IComment, IRefresh, Spinner } from './icons'
import { cls } from '../util'
import { t, ts } from '../i18n'

const statusName: Record<string, string> = { M: 'modified', A: 'added', D: 'deleted', R: 'renamed', '?': 'new', C: 'copied', U: 'conflict' }

const NONE: DiffComment[] = []

/** sid: the session whose agent gets comments on its lines, if they can be made. */
function FileRow({ f, sid }: { f: FileChange; sid?: string }) {
  const mine = sid ? diffComments(sid).value.filter((c) => c.path === f.path) : NONE
  const [open, setOpen] = useState(mine.length > 0)
  const lines = useMemo(() => (open ? parseDiff(f.diff) : []), [open, f.diff])
  const rows = useMemo(() => (sid && !f.binary ? rowsOf(lines) : []), [lines, sid, f.binary])
  const at = open ? mine.map((c) => ({ c, place: placeOf(c, rows) })) : []
  const lost = at.filter((x) => !x.place).map((x) => x.c)
  const { add, del } = useMemo(() => {
    let add = 0
    let del = 0
    for (const l of f.diff.split('\n')) {
      if (l.startsWith('+') && !l.startsWith('+++')) add++
      else if (l.startsWith('-') && !l.startsWith('---')) del++
    }
    return { add, del }
  }, [f.diff])
  const code = f.status[0] || 'M'
  return (
    <div class={cls('cfile', open && 'open')}>
      <button class="row-btn" onClick={() => setOpen(!open)} aria-expanded={open}>
        {/* The word, not just its letter: a phone has no tooltips. */}
        <span class={cls('fstat', 's' + (code === '?' ? 'N' : code))} title={f.status}>
          {statusName[code] ? t(statusName[code]) : code}
        </span>
        <span class="detail mono">{f.path}</span>
        {mine.length > 0 && (
          <span class="dc-count" title={mine.length === 1 ? t('1 comment') : t('{n} comments', { n: mine.length })}>
            <IComment size={12} /> {mine.length}
          </span>
        )}
        <span class="stats">
          {add > 0 && <span class="add">+{add}</span>}
          {del > 0 && <span class="del">−{del}</span>}
        </span>
        <IChevron size={12} class="chev" />
      </button>
      {lost.length > 0 && <LostComments sid={sid!} list={lost} />}
      {open &&
        (f.binary ? (
          <div class="dim small pad">{t('Binary file')}</div>
        ) : sid && rows.length > 0 ? (
          <CommentLines sid={sid} path={f.path} lines={lines} rows={rows} placed={at.flatMap(({ c, place }) => (place ? [{ c, place }] : []))} />
        ) : f.diff ? (
          <DiffView lines={lines} flat />
        ) : (
          <div class="dim small pad">{t('No textual changes')}</div>
        ))}
    </div>
  )
}

const sameDiff = (a: Changes, b: Changes) =>
  a.branch === b.branch && a.commits?.join('\n') === b.commits?.join('\n') && a.files.length === b.files.length && a.files.every((f, i) => f.path === b.files[i].path && f.status === b.files[i].status && f.diff === b.files[i].diff)

/** commentsFor: the session of mine whose agent gets comments on the lines. */
export function ChangesView({ url, refreshKey, commentsFor: sid }: { url: string; refreshKey?: unknown; commentsFor?: string }) {
  const [data, setData] = useState<Changes | null>(null)
  // A newer diff, held back while a comment is being written on this one.
  const [next, setNext] = useState<Changes | null>(null)
  const shown = useRef<Changes | null>(null)
  const show = (d: Changes) => {
    if (sid) settleComments(sid, d.files)
    shown.current = d
    setData(d)
    setNext(null)
  }
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(false)
  const load = async (asked?: boolean) => {
    setLoading(true)
    try {
      const d = await api<Changes>('GET', url)
      if (asked || !sid || !shown.current || !writing(sid)) show(d)
      else setNext(sameDiff(d, shown.current) ? null : d)
      setErr('')
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    load()
  }, [url, refreshKey])

  // Comments on files that aren't in the changes anymore.
  const astray = sid && data ? diffComments(sid).value.filter((c) => !data.files.some((f) => f.path === c.path)) : NONE
  return (
    <div class="changes page-pad">
      <div class="changes-head">
        {data?.branch && (
          <span class="chip">
            <IBranch size={12} /> {data.branch}
          </span>
        )}
        {data && <span class="dim small">{data.files.length === 1 ? t('1 changed file') : t('{n} changed files', { n: data.files.length })}</span>}
        <span class="grow" />
        <button class="btn small" onClick={() => load(true)} disabled={loading}>
          {loading ? <Spinner size={12} /> : <IRefresh size={14} />} {t('Refresh')}
        </button>
      </div>
      {err && <div class="error-box">{ts(err)}</div>}
      {data && !data.repo && <div class="dim pad">{t('Not a git repository.')}</div>}
      {data?.movedFrom && data.upstream && (
        <div class="dim small pad">{t('Compared from where it meets {ref}, as a pull request would be. Commits {ref} already has are left out.', { ref: data.upstream })}</div>
      )}
      {data?.commits && data.commits.length > 0 && (
        <div class="commits">
          <div class="group-h">{data.since === 'start' ? t('Commits since this session started') : t('Commits on this branch')}</div>
          {data.commits.map((c) => (
            <div key={c} class="commit mono small">
              {c}
            </div>
          ))}
          {data.moreCommits && <div class="dim small">{t('… and older ones')}</div>}
        </div>
      )}
      {data?.repo && data.files.length === 0 && <div class="dim pad">{t('Working tree clean.')}</div>}
      {astray.length > 0 && (
        <div class="cfile">
          <LostComments sid={sid!} list={astray} path />
        </div>
      )}
      {data?.files.map((f) => <FileRow key={f.path} f={f} sid={sid} />)}
      {sid && <SendBar sid={sid} stale={!!next} onShow={() => next && show(next)} />}
    </div>
  )
}
