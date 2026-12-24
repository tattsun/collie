import { useEffect, useMemo, useState } from 'preact/hooks'
import { signal } from '@preact/signals'
import type { ModelOpt } from '../types'
import { api } from '../api'
import { t } from '../i18n'
import { searchModels } from '../modelSearch'
import { Finder, Found, type FinderRow } from './Finder'
import { ICheck } from './icons'

// Choosing one of the model providers OpenCode knows, some 340 (server:
// sandbox/opencode_providers.go), to give it a key.

export interface OpenCodeProviderInfo {
  id: string
  name: string
  /** It takes an API key; signIn: OpenCode can sign in to it instead. */
  key?: boolean
  signIn?: boolean
  /** What it takes with a key. */
  fields?: { key: string; title: string; hint?: string; placeholder?: string; required?: boolean }[]
  /** Environment variables it needs besides. */
  vars?: string[]
}

/** The ones most people look for, first in the list. */
const WELL_KNOWN = ['anthropic', 'openai', 'google', 'openrouter', 'opencode', 'deepinfra', 'deepseek', 'xai', 'groq', 'mistral', 'fireworks-ai', 'togetherai']
/** Their names, until the list is here. */
const NAMES: Record<string, string> = { anthropic: 'Anthropic', openai: 'OpenAI', google: 'Google', openrouter: 'OpenRouter', opencode: 'OpenCode', deepinfra: 'Deep Infra', deepseek: 'DeepSeek', xai: 'xAI', groq: 'Groq', mistral: 'Mistral', 'fireworks-ai': 'Fireworks AI', togetherai: 'Together AI' }

const known = signal<OpenCodeProviderInfo[]>([])

/** The providers OpenCode knows (fetched once more each time a place that needs them opens). */
export function useProviders(on: boolean): OpenCodeProviderInfo[] {
  useEffect(() => {
    if (on) api<OpenCodeProviderInfo[]>('GET', '/api/opencode/providers').then((l) => (known.value = l), () => {})
  }, [on])
  return known.value
}

export const providerName = (id: string, providers: OpenCodeProviderInfo[]) => providers.find((p) => p.id === id)?.name || NAMES[id] || id

function ProviderFinder(p: { value: string; providers: OpenCodeProviderInfo[]; has: string[]; onPick: (id: string) => void; onClose: () => void }) {
  const [q, setQ] = useState('')
  // (Searched like models, by name and ID.)
  const all = useMemo<ModelOpt[]>(() => (p.providers.length ? p.providers : Object.entries(NAMES).map(([id, name]) => ({ id, name }))).map((x) => ({ id: x.id, label: x.name })), [p.providers])
  const rows = useMemo(() => {
    const out: FinderRow[] = []
    const row = (m: ModelOpt, under: string) => {
      const info = p.providers.find((x) => x.id === m.id)
      const note = p.has.includes(m.id) ? t('has a key') : info && !info.key ? t('sign-in only') : ''
      out.push({
        key: under + m.id,
        on: m.id === p.value,
        content: (
          <>
            <span class="fm-main">
              <span class="fm-name">
                <Found text={m.label} q={q} />
              </span>
              <span class="fm-id mono">
                <Found text={m.id} q={q} />
              </span>
            </span>
            {note && <span class="fm-count">{note}</span>}
            {m.id === p.value && <ICheck size={14} class="fm-on" />}
          </>
        ),
        act: () => p.onPick(m.id),
      })
    }
    if (q.trim()) {
      for (const m of searchModels(all, q, WELL_KNOWN)) row(m, 'p:')
      const id = q.trim().toLowerCase()
      if (/^[a-z0-9][a-z0-9._-]*$/.test(id) && !all.some((m) => m.id === id)) {
        out.push({
          key: 'typed',
          content: (
            <span class="fm-main">
              <span class="fm-name">{t('Use “{id}”', { id })}</span>
              <span class="fm-id">{t('As a provider’s ID, one of your own settings of OpenCode, say.')}</span>
            </span>
          ),
          act: () => p.onPick(id),
        })
      }
      return out
    }
    out.push({ key: 'h:known', head: t('Well known') })
    for (const id of WELL_KNOWN) {
      const m = all.find((x) => x.id === id)
      if (m) row(m, 'k:')
    }
    const rest = all.filter((m) => !WELL_KNOWN.includes(m.id)).sort((a, b) => a.label.localeCompare(b.label))
    if (rest.length) out.push({ key: 'h:all', head: t('All the others') })
    for (const m of rest) row(m, 'p:')
    return out
  }, [q, all, p.value, p.has.join()])
  return (
    <Finder
      label={t('Choose a provider')}
      placeholder={t('Name or ID')}
      q={q}
      onQ={setQ}
      rows={rows}
      start={(WELL_KNOWN.includes(p.value) ? 'k:' : 'p:') + p.value}
      none={t('No providers match.')}
      onClose={p.onClose}
    />
  )
}

/** The provider chosen, as a field like a select, and the list it opens. has: those with a key already. */
export function ProviderPicker(p: { value: string; providers: OpenCodeProviderInfo[]; has: string[]; onChange: (id: string) => void }) {
  const [open, setOpen] = useState(false)
  const name = providerName(p.value, p.providers)
  return (
    <>
      <button type="button" class="select pick-btn" aria-haspopup="dialog" aria-expanded={open} aria-label={t('Provider') + ': ' + name} onClick={() => setOpen(true)}>
        <span class="pick-name">{name}</span>
        {name !== p.value && <span class="pick-group">{p.value}</span>}
      </button>
      {open && (
        <ProviderFinder
          value={p.value}
          providers={p.providers}
          has={p.has}
          onClose={() => setOpen(false)}
          onPick={(id) => {
            setOpen(false)
            if (id !== p.value) p.onChange(id)
          }}
        />
      )}
    </>
  )
}
