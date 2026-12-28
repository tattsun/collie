import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t } from '../i18n'
import { draftOver, dropDrafts, hasDraft, same, type DraftOver } from '../settingsDrafts'
import { toast, toastError, varsSaved } from '../store'
import type { ProfileFile } from '../types'
import { cls } from '../util'
import { IAlert, IEdit, IFile, IFolder, IPlus, ITrash } from './icons'
import { ChangedElsewhere, SaveBar } from './SettingRow'

// What looks like one person's own credentials (a group project's secrets
// reach every member's agents, in place of their own).
// (Agent account keys such as ANTHROPIC_API_KEY are refused there outright.)
const PERSONAL_NAME = /^(GH_TOKEN|GITHUB_TOKEN|GH_ENTERPRISE_TOKEN|GITHUB_PAT|AWS_(?!REGION$|DEFAULT_REGION$)\w+)$/
const PERSONAL_VALUE = /(^|[^A-Za-z0-9])(ghp_|gho_|ghu_|github_pat_|sk-ant-)[A-Za-z0-9_]|(^|[^A-Z0-9])(AKIA|ASIA)[0-9A-Z]{16}/

/** The names in KEY=VALUE lines whose name or value looks like a personal credential. */
export function personalCredentials(env: string): string[] {
  const out: string[] = []
  for (const raw of env.split('\n')) {
    const line = raw.trim().replace(/^export\s+/, '')
    const i = line.indexOf('=')
    if (line.startsWith('#') || i <= 0) continue
    const key = line.slice(0, i).trim()
    const value = line.slice(i + 1).trim()
    if (value && value !== '""' && value !== "''" && (PERSONAL_NAME.test(key) || PERSONAL_VALUE.test(value)) && !out.includes(key)) out.push(key)
  }
  return out
}

/** What is typed into an editor: with a key it is one of Settings' drafts,
 *  which stay when the editor is left (settingsDrafts.ts); without, it goes
 *  with the editor. */
export function useDraft<T>(key: string | undefined, saved: T): DraftOver<T> {
  const [own, setOwn] = useState<{ v: T } | null>(null)
  if (key) return draftOver(key, saved)
  const dirty = !!own && !same(own.v, saved)
  return { value: dirty ? own.v : saved, set: (v) => setOwn({ v }), dirty, drop: () => setOwn(null), done: (v) => setOwn((o) => (o && same(o.v, v) ? null : o)), was: saved, changed: false, over: () => {} }
}

/** KEY=VALUE editor backed by GET/PUT {url} → {env}. With everyone, the
 *  values reach every member's agents: it warns about personal credentials.
 *  draft: the key of what is typed among Settings' drafts. was: the server
 *  is told what it was typed over, and saves nothing over anything else. */
export function EnvEditor({ url, draft: key, was: told, label, placeholder, note, everyone, onSaved }: { url: string; draft?: string; was?: boolean; label?: string; placeholder?: string; note?: string; everyone?: boolean; onSaved?: () => void }) {
  const [saved, setSaved] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  // Keys the server leaves out (project secrets that an older version let in).
  const [ignored, setIgnored] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  // (Until it is known what is saved, nothing typed can be told from it.)
  const draft = useDraft(saved === null ? undefined : key, saved ?? '')
  const env = draft.value
  const personal = useMemo(() => (everyone && env ? personalCredentials(env) : []), [everyone, env])
  const load = () => {
    setFailed(false)
    api<{ env: string; ignored?: string[] }>('GET', url)
      .then((r) => {
        setSaved(r.env || '')
        setIgnored(r.ignored || [])
      })
      .catch(() => setFailed(true))
  }
  useEffect(load, [url])
  const save = async (was = draft.was) => {
    setBusy(true)
    try {
      await api('PUT', url, told ? { env, was } : { env })
      setSaved(env)
      draft.done(env)
      setIgnored([])
      varsSaved.value++
      if (personal.length) toast(t('Saved — every member’s agents in this project now use {names}', { names: personal.join(', ') }), 'error')
      else toast(note || t('Saved'))
      onSaved?.()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.data?.now) setSaved(e.data.now.env || '')
      else toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
    >
      <textarea class="input mono env-edit" rows={5} spellcheck={false} autocomplete="off" autocapitalize="off" autocorrect="off" aria-label={label} disabled={saved === null} value={env} placeholder={placeholder} onInput={(e) => draft.set((e.target as HTMLTextAreaElement).value)} />
      {failed && (
        <p class="warn small" role="alert">
          <IAlert size={12} /> {t('This can’t be read right now.')}{' '}
          <button type="button" class="link-btn" onClick={load}>
            {t('Try again')}
          </button>
        </p>
      )}
      {ignored.length > 0 && (
        <p class="warn small">
          <IAlert size={12} />{' '}
          {t('Ignored: {names}. Project secrets can’t set an agent’s account, proxy, certificates or startup code; remove them to save.', { names: ignored.join(', ') })}
        </p>
      )}
      {personal.length > 0 && (
        <p class="warn small">
          <IAlert size={12} />{' '}
          {t('{names} looks like a personal credential. Every member’s agents in this project would use it, in place of their own, and could reveal it. Each member can set their own in Settings → Environment and secrets instead.', { names: personal.join(', ') })}
        </p>
      )}
      {draft.changed && !busy ? <ChangedElsewhere now={<span class="mono">{saved || t('Empty')}</span>} busy={busy} onTake={draft.drop} onSave={() => void save(saved ?? '')} /> : <SaveBar dirty={draft.dirty} busy={busy} onDrop={draft.drop} />}
    </form>
  )
}

// Labels stay in English here and are translated where rendered.
const QUICK: { path: string; label: string }[] = [
  { path: 'claude/CLAUDE.md', label: 'Claude instructions' },
  { path: 'claude/mcp.json', label: 'Claude MCP servers' },
  { path: 'claude/settings.json', label: 'Claude settings' },
  { path: 'codex/AGENTS.md', label: 'Codex instructions' },
  { path: 'codex/config.toml', label: 'Codex config (MCP…)' },
  { path: 'gitconfig', label: 'gitconfig' },
]

const SKILL_TEMPLATE = (name: string) => `---
name: ${name}
description: What this skill does and when to use it.
---

# ${name}

Instructions for the agent…
`

/** Edits a profile (global = admins, me = personal) file by file. draft: the
 *  key of what is typed among Settings' drafts, one for each file: another
 *  file can be looked at in between. */
export function ProfileEditor({ scope, draft: key, onSaved }: { scope: 'global' | 'me'; draft: string; onSaved?: () => void }) {
  const [files, setFiles] = useState<ProfileFile[] | null>(null)
  const [file, setFile] = useState<{ path: string; content: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const base = `/api/profile/${scope}`
  const open = file?.path
  const draft = useDraft(file ? `${key}/${file.path}` : undefined, file?.content ?? '')

  // (On a phone it is below the files.)
  const main = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (open) main.current?.scrollIntoView({ block: 'nearest' })
  }, [open])

  const reload = () => api<ProfileFile[]>('GET', `${base}/files`).then(setFiles).catch(toastError)
  useEffect(() => {
    reload()
  }, [scope])

  const openFile = async (path: string) => {
    try {
      const r = await api<{ content: string }>('GET', `${base}/file?path=${encodeURIComponent(path)}`)
      setFile({ path, content: r.content })
    } catch (e) {
      toastError(e)
    }
  }
  const save = async () => {
    if (!file) return
    const content = draft.value
    setBusy(true)
    try {
      await api('PUT', `${base}/file?path=${encodeURIComponent(file.path)}`, { content })
      setFile((f) => (f?.path === file.path ? { ...f, content } : f))
      draft.done(content)
      toast(t('Saved — applies the next time an agent starts'))
      reload()
      onSaved?.()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  const remove = async (path: string) => {
    if (!confirm(t('Delete {path}?', { path }))) return
    try {
      await api('DELETE', `${base}/file?path=${encodeURIComponent(path)}`)
      if (open === path || open?.startsWith(path + '/')) setFile(null)
      dropDrafts(`${key}/${path}`)
      reload()
      onSaved?.()
    } catch (e) {
      toastError(e)
    }
  }
  const newSkill = async (agent: 'claude' | 'codex') => {
    const name = prompt(t('Skill name (a-z, 0-9, -)'))?.trim().toLowerCase()
    if (!name || !/^[a-z0-9][a-z0-9-]*$/.test(name)) return
    const path = `${agent}/skills/${name}/SKILL.md`
    try {
      await api('PUT', `${base}/file?path=${encodeURIComponent(path)}`, { content: SKILL_TEMPLATE(name) })
      await reload()
      onSaved?.()
      openFile(path)
    } catch (e) {
      toastError(e)
    }
  }
  const newFile = async () => {
    const path = prompt(t('Path inside the profile (e.g. claude/agents/reviewer.md)'))?.trim()
    if (!path) return
    try {
      await api('PUT', `${base}/file?path=${encodeURIComponent(path)}`, { content: '' })
      await reload()
      onSaved?.()
      openFile(path)
    } catch (e) {
      toastError(e)
    }
  }

  const tree = useMemo(() => (files || []).filter((f) => f.path !== 'README.md'), [files])
  const skills = tree.filter((f) => f.dir && /^(claude|codex)\/skills\/[^/]+$/.test(f.path))
  const others = tree.filter((f) => !f.dir && f.path !== 'claude/plugins.json' && !QUICK.some((q) => q.path === f.path) && !/^(claude|codex)\/skills\//.test(f.path))

  /** Something typed in it, or in the folder, isn't saved. */
  const unsaved = (path: string) =>
    hasDraft(`${key}/${path}`) && (
      <span class="pe-unsaved" role="img" aria-label={t('Not saved yet')} title={t('Not saved yet')}>
        <IEdit size={12} />
      </span>
    )

  return (
    <div class="profile-editor">
      <div class="pe-side">
        <div class="group-h">{t('Settings')}</div>
        {QUICK.map((q) => (
          <button key={q.path} class={cls('pe-item', open === q.path && 'on')} onClick={() => openFile(q.path)}>
            <IFile size={13} /> {t(q.label)} {unsaved(q.path)}
          </button>
        ))}
        <div class="group-h row">
          <span class="grow">{t('Skills')}</span>
          <button class="link-btn" onClick={() => newSkill('claude')} title={t('New Claude skill')}>
            <IPlus size={12} /> Claude
          </button>
          <button class="link-btn" onClick={() => newSkill('codex')} title={t('New Codex skill')}>
            <IPlus size={12} /> Codex
          </button>
        </div>
        {skills.length === 0 && <div class="dim small pad-s">{t('No skills yet.')}</div>}
        {skills.map((sk) => (
          <div key={sk.path} class="pe-row">
            <button class={cls('pe-item', open?.startsWith(sk.path + '/') && 'on')} onClick={() => openFile(sk.path + '/SKILL.md')}>
              <IFolder size={13} /> {sk.path.split('/')[0]}: {sk.path.split('/').pop()} {unsaved(sk.path)}
            </button>
            <button class="icon-btn tiny" onClick={() => remove(sk.path)} aria-label={t('Delete skill')}>
              <ITrash size={13} />
            </button>
          </div>
        ))}
        <div class="group-h row">
          <span class="grow">{t('Other files')}</span>
          <button class="link-btn" onClick={newFile}>
            <IPlus size={12} /> {t('File')}
          </button>
        </div>
        {others.map((f) => (
          <div key={f.path} class="pe-row">
            <button class={cls('pe-item', open === f.path && 'on')} onClick={() => openFile(f.path)}>
              <IFile size={13} /> <span class="mono small">{f.path}</span> {unsaved(f.path)}
            </button>
            <button class="icon-btn tiny" onClick={() => remove(f.path)} aria-label={t('Delete')}>
              <ITrash size={13} />
            </button>
          </div>
        ))}
      </div>
      <div ref={main} class="pe-main">
        {open ? (
          <form
            class="pe-form"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            <span class="mono small">{open}</span>
            <textarea class="input mono pe-text" spellcheck={false} autocomplete="off" autocapitalize="off" autocorrect="off" aria-label={open} value={draft.value} onInput={(e) => draft.set((e.target as HTMLTextAreaElement).value)} />
            <SaveBar dirty={draft.dirty} busy={busy} onDrop={draft.drop} />
          </form>
        ) : (
          <div class="dim small pad">
            {t('Choose a file to read or change it.')} {scope === 'me' && t('MCP servers and settings are put together with the server’s, and your instructions come after its.')}
          </div>
        )}
      </div>
    </div>
  )
}
