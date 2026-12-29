import { useMemo, useState } from 'preact/hooks'
import type { Agent, ModelOpt } from '../types'
import { mine, sessions } from '../store'
import { t } from '../i18n'
import { agentName, cls } from '../util'
import { byProvider, priceText, recentModels, searchModels, tokens, typedModel, usd } from '../modelSearch'
import type { AgentModels } from '../openCodeModels'
import { Ago } from './Ago'
import { Finder, Found, type FinderRow } from './Finder'
import { ICheck, Spinner } from './icons'

// Choosing one of an agent's models where there may be thousands (OpenCode's
// providers): by typing, or in the lists of the providers, those I used last
// first.

/** From this many models, the providers' lists start folded. */
const FOLD_FROM = 40

/** A choice before the models: Default…. */
export interface Lead {
  value: string
  label: string
}

function ModelRow({ m, q, provider, on }: { m: ModelOpt; q: string; provider?: boolean; on: boolean }) {
  const price = priceText(m)
  return (
    <>
      <span class="fm-main">
        <span class="fm-name">
          <Found text={m.label || m.id} q={q} />
        </span>
        <span class="fm-id">
          {provider && m.provider && (
            <span class="fm-by">
              <Found text={m.provider} q={q} />
            </span>
          )}
          <span class="mono">
            <Found text={m.id} q={q} />
          </span>
        </span>
      </span>
      {(price || !!m.context) && (
        <span class="fm-meta">
          {price && <span title={t('{in} in, {out} out, for a million tokens', { in: usd(m.price!.in), out: usd(m.price!.out) })}>{price}</span>}
          {!!m.context && <span title={t('Context length: {n} tokens', { n: m.context.toLocaleString() })}>{tokens(m.context)}</span>}
        </span>
      )}
      {on && <ICheck size={14} class="fm-on" />}
    </>
  )
}

/** How the list stands, and asking for it again. */
function ListFoot({ from, shown, q }: { from: AgentModels; shown: number; q: string }) {
  const l = from.list
  if (!from.openCode) return null
  const n = l?.models.length || 0
  return (
    <>
      {!!l?.cut && <p>{t('OpenCode has {n} more models that Collie doesn’t list. To use one, type its ID.', { n: l.cut.toLocaleString() })}</p>}
      {!!l && !l.asking && l.error && <p class="warn">{n ? t('OpenCode couldn’t be asked just now, so this is the list from before. ({why})', { why: l.error }) : t('OpenCode couldn’t be asked for its models. You can still type a model’s ID. ({why})', { why: l.error })}</p>}
      {!!l && !l.asking && l.v1 && <p>{t('This is OpenCode 1, which lists its models only once a session runs.')}</p>}
      {!!l?.stand && n > 0 && <p>{t('This is the list from another project of yours, until OpenCode has answered for this one.')}</p>}
      <div class="row gap">
        <span class="grow">
          <span role="status">
            {n > 0 && (q.trim() ? t('{n} of {all} models', { n: shown.toLocaleString(), all: n.toLocaleString() }) : n === 1 ? t('1 model') : t('{n} models', { n: n.toLocaleString() }))}
            {(!l || l.asking) && (
              <>
                {n > 0 && ' · '}
                <span class="fm-asking">
                  <Spinner size={11} /> {t('Asking OpenCode for its models…')}
                </span>
              </>
            )}
          </span>
          {/* (Outside of what is read out as it changes: this goes on by itself.) */}
          {n > 0 && !!l?.listed && !l.asking && !q.trim() && <Ago at={l.listed} says={(when) => ' · ' + t('updated {when}', { when })} />}
        </span>
        <button type="button" class="btn small" disabled={!l || l.asking} onClick={from.refresh}>
          {t('Refresh')}
        </button>
      </div>
      {l?.models.some((m) => m.price || m.context) && <p>{t('Prices are US dollars for a million tokens, in / out. Below them is the context length, in tokens.')}</p>}
    </>
  )
}

function ModelFinder(p: { agent: Agent; value: string; onPick: (v: string) => void; lead: Lead[]; from: AgentModels; onClose: () => void }) {
  const [q, setQ] = useState('')
  const models = useMemo(() => p.from.models.filter((m) => m.id !== 'default'), [p.from.models])
  const used = useMemo(() => recentModels(sessions.value.filter(mine), p.agent, models), [p.agent, models])
  const groups = useMemo(() => byProvider(models), [models])
  const folds = groups.length > 1 && models.length >= FOLD_FROM
  const inRecent = used.some((m) => m.id === p.value)
  const [open, setOpen] = useState<Record<string, boolean>>(() => (p.value.includes('/') && !inRecent ? { [p.value.split('/')[0]]: true } : {}))
  const found = useMemo(() => (q.trim() ? searchModels(models, q, used.map((m) => m.id)) : []), [q, models, used])

  const rows = useMemo(() => {
    const out: FinderRow[] = []
    const model = (m: ModelOpt, under: string, provider: boolean, inner: boolean) =>
      out.push({ key: under + m.id, on: m.id === p.value, inner, content: <ModelRow m={m} q={q} provider={provider} on={m.id === p.value} />, act: () => p.onPick(m.id) })
    if (q.trim()) {
      for (const m of found) model(m, 'm:', true, false)
      const id = typedModel(q, models, p.agent === 'opencode')
      if (id) {
        out.push({
          key: 'typed',
          content: (
            <span class="fm-main">
              <span class="fm-name">{t('Use “{id}”', { id })}</span>
              <span class="fm-id">{t('{agent} uses it only if it offers that model; otherwise it starts with its own default.', { agent: agentName(p.agent) })}</span>
            </span>
          ),
          act: () => p.onPick(id),
        })
      }
      return out
    }
    for (const l of p.lead) {
      out.push({
        key: 'lead:' + l.value,
        on: p.value === l.value,
        content: (
          <>
            <span class="fm-main">
              <span class="fm-name">{l.label}</span>
            </span>
            {p.value === l.value && <ICheck size={14} class="fm-on" />}
          </>
        ),
        act: () => p.onPick(l.value),
      })
    }
    if (used.length && folds) {
      out.push({ key: 'h:recent', head: t('Recent') })
      for (const m of used) model(m, 'r:', true, false)
    }
    if (folds) out.push({ key: 'h:all', head: t('Providers') })
    for (const g of groups) {
      if (!folds) out.push({ key: 'g:' + g.id, head: g.name })
      else {
        const has = g.models.some((m) => m.id === p.value)
        out.push({
          key: 'g:' + g.id,
          open: !!open[g.id],
          content: (
            <>
              <span class={cls('fm-group', has && 'has')}>{g.name}</span>
              <span class="fm-count">{g.models.length.toLocaleString()}</span>
            </>
          ),
          act: () => setOpen((o) => ({ ...o, [g.id]: !o[g.id] })),
        })
        if (!open[g.id]) continue
      }
      for (const m of g.models) model(m, 'm:', false, folds)
    }
    return out
  }, [q, found, models, groups, open, used, p.value, p.lead])

  const start = p.lead.some((l) => l.value === p.value) ? 'lead:' + p.value : (inRecent && folds ? 'r:' : 'm:') + p.value
  const waiting = p.from.openCode && !models.length && (!p.from.list || p.from.list.asking)
  return (
    <Finder
      label={t('Choose a model')}
      placeholder={t('Name, provider or ID')}
      q={q}
      onQ={setQ}
      rows={rows}
      start={start}
      none={
        waiting ? (
          t('The models show here as soon as OpenCode has answered.')
        ) : (
          <>
            {t('No models match.')} {p.agent === 'opencode' && t('To use one that isn’t listed, type its ID: provider/model.')}
          </>
        )
      }
      foot={<ListFoot from={p.from} shown={found.length} q={q} />}
      onClose={p.onClose}
    />
  )
}

/** The model chosen, as a field like a select, and the list it opens. lead are the choices before the models. */
export function ModelPicker(p: { agent: Agent; value: string; onChange: (v: string) => void; lead: Lead[]; from: AgentModels; label?: string }) {
  const [open, setOpen] = useState(false)
  const m = p.from.models.find((x) => x.id === p.value)
  const lead = p.lead.find((l) => l.value === p.value)
  const name = lead?.label || m?.label || p.value
  const by = lead ? '' : m?.provider || ''
  return (
    <>
      <button
        type="button"
        class="select pick-btn fm-btn"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={[(p.label || t('Model')) + ': ' + name, by].filter(Boolean).join(' · ')}
        title={lead ? undefined : p.value}
        onClick={() => {
          p.from.ask()
          setOpen(true)
        }}
      >
        <span class="pick-name">{name}</span>
        {by && <span class="pick-group">{by}</span>}
      </button>
      {open && (
        <ModelFinder
          agent={p.agent}
          value={p.value}
          lead={p.lead}
          from={p.from}
          onClose={() => setOpen(false)}
          onPick={(v) => {
            setOpen(false)
            if (v !== p.value) p.onChange(v)
          }}
        />
      )}
    </>
  )
}
