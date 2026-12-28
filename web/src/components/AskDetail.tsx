import { useEffect, useMemo, useState } from 'preact/hooks'
import type { Ask, Item } from '../types'
import { api } from '../api'
import { bits, fold, headText, hiddenParts, MASK, restArgs, seen } from '../asked'
import { parseDiff, snippetDiff, type DiffLine } from '../diff'
import { me, toastError, userName } from '../store'
import { t } from '../i18n'
import { DiffView, Markdown } from './Timeline'
import { IEye, ILock, Spinner } from './icons'

// What an approval or a question asks, in full: every argument, long ones
// folded with how much is left, characters one can't see by their code
// point, and what is masked marked. The session's owner can have the masked
// parts, fetched as they ask for them and kept only while the card shows them.

/** Text of a request. marks: the parts of it to point out. */
export function Seen({ text, marks }: { text: string; marks?: readonly string[] }) {
  const list = useMemo(() => bits(text, marks), [text, marks])
  if (list.length === 1 && !list[0].k) return <>{text}</>
  return (
    <>
      {list.map((b, i) =>
        b.k === 'code' ? (
          <span key={i} class="unseen" title={t('A character you can’t see')}>
            {b.t}
          </span>
        ) : b.k === 'mark' ? (
          <mark key={i} class="masked">
            {b.t}
          </mark>
        ) : (
          b.t
        ),
      )}
    </>
  )
}

function More({ lines, chars, onClick }: { lines?: number; chars?: number; onClick: () => void }) {
  return (
    <button class="btn small show-all" onClick={onClick}>
      {lines ? t('Show the other {n} lines', { n: lines }) : t('Show the other {n} characters', { n: chars! })}
    </button>
  )
}

function Block({ text, marks, class: c = '' }: { text: string; marks: readonly string[]; class?: string }) {
  const [all, setAll] = useState(false)
  const { head, lines, chars } = useMemo(() => fold(text), [text])
  const cut = !all && head.length < text.length && (lines || chars)
  return (
    <>
      <pre class={'out fold ' + c}>
        <Seen text={cut ? head : text} marks={marks} />
      </pre>
      {cut && <More lines={lines} chars={chars} onClick={() => setAll(true)} />}
    </>
  )
}

/** The request as its owner may see it: with what is masked, once they ask
 *  for it. Never put into the timeline, and gone when the request changes. */
export function useAsWritten(sid: string, item: Item) {
  const [got, setGot] = useState<{ of: Ask; ask: Ask } | null>(null)
  const [busy, setBusy] = useState(false)
  const of = item.ask!
  const own = got?.of === of && of.state === 'pending' ? got.ask : null
  useEffect(() => setGot(null), [of])
  const marks = useMemo(() => (own ? hiddenParts(of, own) : of.masked ? [MASK] : []), [of, own])
  const toggle = async () => {
    if (own) return setGot(null)
    if (busy) return // (not disabled meanwhile: it keeps the focus)
    setBusy(true)
    try {
      const ask = await api<Ask>('GET', `/api/sessions/${sid}/asks/${item.id}`)
      setGot({ of, ask })
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return { ask: own || of, marks, busy, toggle, open: !!own, unseen: !!of.masked && !own }
}
export type AsWritten = ReturnType<typeof useAsWritten>

/** That a part of the request is masked, with a way to see it for its owner. */
export function MaskedNote({ w, owner, question }: { w: AsWritten; owner?: string; question?: boolean }) {
  if (!w.unseen && !w.open) return null
  const mine = !owner || owner === me.value?.id
  return (
    <div class="ask-masked" role="note">
      <ILock size={15} />
      <div>
        <b>{w.open ? t('You see the hidden part') : t('A part of this is hidden')}</b>
        <span>
          {!mine
            ? t('It looks like a secret, such as a key. Only {name} can see it.', { name: userName(owner) })
            : w.open
              ? t('Only you see it, and only here.')
              : question
                ? t('It looks like a secret, such as a key.')
                : t('It looks like a secret, such as a key. If you allow this, the hidden part goes with it: look at it first.')}
        </span>
      </div>
      {mine && (
        <button class={w.open || question ? 'btn small' : 'btn small primary'} aria-busy={w.busy} onClick={w.toggle}>
          {w.busy ? <Spinner size={12} /> : <IEye size={13} />}
          {w.open ? t('Hide it again') : t('Show the hidden part')}
        </button>
      )}
    </div>
  )
}

/** A tool's change to a file as a diff, from its input. */
export function editLines(name: string, input: any): DiffLine[] | null {
  if (!input) return null
  if (name === 'Edit') return snippetDiff(input.old_string ?? '', input.new_string ?? '')
  if (name === 'MultiEdit' && Array.isArray(input.edits)) {
    const out: DiffLine[] = []
    input.edits.forEach((e: any, i: number) => {
      if (i || e.replace_all) out.push({ k: 'hunk', t: e.replace_all ? '⋯ replace_all' : '⋯' })
      out.push(...snippetDiff(e.old_string ?? '', e.new_string ?? ''))
    })
    return out
  }
  if (name === 'Write' && typeof input.content === 'string') {
    return input.content.split('\n').map((t: string) => ({ k: 'add' as const, t: '+' + t }))
  }
  return null
}

const obj = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {})

/** What the card's heading says after the tool's name. */
export const askHead = (ask: Ask, cwd: string) => headText(ask.tool || '', obj(ask.input), cwd)

/** All a request has besides its heading and its purpose. */
export function AskDetail({ ask, cwd, marks, purpose }: { ask: Ask; cwd: string; marks: readonly string[]; purpose?: string }) {
  const lines = useMemo(() => {
    if (ask.bodyKind === 'diff' && ask.body) return parseDiff(ask.body)
    return editLines(ask.tool || '', ask.input)
  }, [ask.body, ask.bodyKind, ask.tool, ask.input])
  const cmd = ask.tool === 'Bash' && obj(ask.input).command
  const rest = restArgs(ask.tool || '', ask.input, { cwd, diff: !!lines, purpose })
  return (
    <>
      {typeof cmd === 'string' && <Block class="cmd" text={'$ ' + cmd} marks={marks} />}
      {ask.bodyKind === 'md' && ask.body && <Markdown text={seen(ask.body)} class="plan-body" />}
      {ask.bodyKind !== 'md' && ask.bodyKind !== 'diff' && ask.body && <Block text={ask.body} marks={marks} />}
      {lines && lines.length > 0 && <DiffView lines={lines} max={Infinity} fold={40} rest show={(s) => <Seen text={s} marks={marks} />} />}
      {rest.length > 0 && (
        <dl class="ask-args">
          {rest.map(([k, v]) => {
            const text = typeof v === 'string' ? v : JSON.stringify(v, null, 2)
            const short = text.length <= 120 && !text.includes('\n')
            return (
              <div key={k} class={short ? 'short' : ''}>
                {k && (
                  <dt>
                    <Seen text={k} marks={marks} />
                  </dt>
                )}
                <dd>{short ? text === '' ? <i>{t('(empty)')}</i> : <Seen text={text} marks={marks} /> : <Block text={text} marks={marks} />}</dd>
              </div>
            )
          })}
        </dl>
      )}
    </>
  )
}
